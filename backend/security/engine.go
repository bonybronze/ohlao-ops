package security

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"log/slog"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"gorm.io/gorm"
)

type Sub2DBOpener func(ctx context.Context) (*sql.DB, error)

// Engine 只读巡检 Sub2API 与 OPS 运行态，识别风险并驱动多渠道安全告警。
type Engine struct {
	opsDB        *gorm.DB
	openSub2DB   Sub2DBOpener
	channels     *storage.Channels
	store        *storage.SecurityStore
	dispatcher   *notify.Dispatcher
	loginLimiter *auth.LoginRateLimiter
	authEnabled  func() bool
	schedMode    func() string
	log          *slog.Logger
}

func NewEngine(
	opsDB *gorm.DB,
	openSub2DB Sub2DBOpener,
	channels *storage.Channels,
	store *storage.SecurityStore,
	dispatcher *notify.Dispatcher,
	loginLimiter *auth.LoginRateLimiter,
	authEnabled func() bool,
	schedMode func() string,
	log *slog.Logger,
) *Engine {
	return &Engine{
		opsDB:        opsDB,
		openSub2DB:   openSub2DB,
		channels:     channels,
		store:        store,
		dispatcher:   dispatcher,
		loginLimiter: loginLimiter,
		authEnabled:  authEnabled,
		schedMode:    schedMode,
		log:          log,
	}
}

func ParseWindow(raw string) (string, string, time.Duration) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "15m":
		return "15m", "近 15 分钟", 15 * time.Minute
	case "1h":
		return "1h", "近 1 小时", time.Hour
	case "6h":
		return "6h", "近 6 小时", 6 * time.Hour
	case "7d":
		return "7d", "近 7 天", 7 * 24 * time.Hour
	case "30d":
		return "30d", "近 30 天", 30 * 24 * time.Hour
	default:
		return "24h", "近 24 小时", 24 * time.Hour
	}
}

func windowThresholdScale(dur time.Duration) float64 {
	switch {
	case dur <= 15*time.Minute:
		return 0.5
	case dur <= time.Hour:
		return 1.0
	case dur <= 6*time.Hour:
		return 3.0
	case dur <= 24*time.Hour:
		return 6.0
	case dur <= 7*24*time.Hour:
		return 20.0
	default:
		return 50.0
	}
}

func sub2QueryTimeout(dur time.Duration) time.Duration {
	switch {
	case dur > 7*24*time.Hour:
		return 12 * time.Second
	case dur > 24*time.Hour:
		return 8 * time.Second
	default:
		return 5 * time.Second
	}
}

func scaleThresholdInt(base int64, dur time.Duration) int64 {
	if base <= 1 {
		return base
	}
	scaled := int64(float64(base)*windowThresholdScale(dur) + 0.5)
	if scaled < 1 {
		return 1
	}
	return scaled
}

func scaleThresholdFloat(base float64, dur time.Duration) float64 {
	if base <= 0 {
		return base
	}
	return base * windowThresholdScale(dur)
}

func (e *Engine) Scan(ctx context.Context, windowRaw string) (*OverviewResponse, error) {
	now := time.Now()
	windowKey, windowLabel, dur := ParseWindow(windowRaw)
	since := now.Add(-dur)
	policy := LoadPolicy(e.store)

	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	resp := &OverviewResponse{
		GeneratedAt: now,
		Window:      windowKey,
		WindowLabel: windowLabel,
		Policy:      policy,
		ServerHealth: ServerHealthSnapshot{
			Healthy:       true,
			DBOK:          true,
			RedisOK:       true,
			OPSMemAllocMB: float64(memStats.Alloc) / (1024 * 1024),
			OPSGoroutines: runtime.NumGoroutine(),
		},
		DefenseCards:      []DefenseCard{},
		Alerts:            []ThreatAlert{},
		SuspiciousIPs:     []SuspiciousIPItem{},
		FundAnomalies:     []FundAnomalyItem{},
		PaymentAnomalies:  []PaymentAnomalyItem{},
		BulkRegistrations: []BulkRegisterCluster{},
		KeyAbuses:         []KeyAbuseItem{},
		AdminAudits:       []AdminAuditItem{},
		PostureChecks:     []PostureCheck{},
		Glossary:          BuildGlossary(),
	}

	trustedIPs := NewTrustedIPMatcher(policy.TrustedIPs, os.Getenv("OPS_SECURITY_TRUSTED_IPS"))
	isTrustedIP := func(ip string) bool {
		return trustedIPs.Match(ip)
	}

	ipAgg := map[string]*SuspiciousIPItem{}
	getIP := func(ip string) *SuspiciousIPItem {
		ip = strings.TrimSpace(ip)
		if ip == "" || isTrustedIP(ip) {
			return nil
		}
		item, ok := ipAgg[ip]
		if !ok {
			item = &SuspiciousIPItem{
				ClientIP:         ip,
				RiskLevel:        SeverityWarning,
				Reasons:          []string{},
				NginxDenySnippet: fmt.Sprintf("deny %s;", ip),
			}
			ipAgg[ip] = item
		}
		return item
	}
	addIPReason := func(item *SuspiciousIPItem, reason string) {
		if item == nil || reason == "" {
			return
		}
		for _, r := range item.Reasons {
			if r == reason {
				return
			}
		}
		item.Reasons = append(item.Reasons, reason)
	}

	alerts := make([]ThreatAlert, 0, 16)
	appendAlert := func(a ThreatAlert) {
		a.CategoryLabel = CategoryLabel(a.Category)
		if a.FirstSeenAt.IsZero() {
			a.FirstSeenAt = now
		}
		if a.LastSeenAt.IsZero() {
			a.LastSeenAt = now
		}
		if a.OccurrenceCount <= 0 {
			a.OccurrenceCount = 1
		}
		alerts = append(alerts, a)
	}

	// 1. 检查 OPS 本身后台登录限流爆破与上游采集连通状态
	e.collectOPSLOCALRisks(policy, now, isTrustedIP, getIP, addIPReason, appendAlert)

	// 2. 只读采集 Sub2API PostgreSQL 安全数据（任何缺表优雅降级）
	if e.openSub2DB != nil {
		subDB, err := e.openSub2DB(ctx)
		if err != nil {
			resp.Capabilities.Sub2APIConnected = false
			resp.Capabilities.Sub2APIError = err.Error()
		} else if subDB != nil {
			resp.Capabilities.Sub2APIConnected = true
			e.collectSub2Risks(ctx, subDB, since, now, dur, policy, resp, isTrustedIP, getIP, addIPReason, appendAlert)
		}
	}

	// 长窗口下（>2h）对已平息超过 2 小时的瞬时攻击类告警降级为历史预警，避免过时事件持续把当前安全分打成严重威胁
	if dur > 2*time.Hour {
		for i := range alerts {
			a := &alerts[i]
			if a.Category != CategoryDDoSFlood && a.Category != CategoryBruteForce && a.Category != CategoryScannerProbe {
				continue
			}
			if a.LastSeenAt.IsZero() || now.Sub(a.LastSeenAt) <= 2*time.Hour {
				continue
			}
			if a.Severity == SeverityCritical || a.Severity == SeverityHigh {
				a.Severity = SeverityWarning
				if !strings.Contains(a.Summary, "已平息") {
					a.Summary += "（最近命中已超过 2 小时，当前已平息）"
				}
			}
		}
	}

	// 3. 整理可疑 IP 列表（按证据分类与总危险分排序）
	for _, item := range ipAgg {
		item.TotalHits = item.RejectHits + item.Auth401Hits + item.UsageRequests + int64(item.OPSLoginFailures)*10
		item.VerdictKind, item.StatusLabel, item.PlainHint = buildIPSuspicionVerdict(item)
		item.RiskLevel = classifySuspiciousIPRiskForWindow(item, policy, dur)
		resp.SuspiciousIPs = append(resp.SuspiciousIPs, *item)
	}
	sort.Slice(resp.SuspiciousIPs, func(i, j int) bool {
		ri, rj := severityRank(resp.SuspiciousIPs[i].RiskLevel), severityRank(resp.SuspiciousIPs[j].RiskLevel)
		if ri != rj {
			return ri > rj
		}
		return resp.SuspiciousIPs[i].TotalHits > resp.SuspiciousIPs[j].TotalHits
	})
	if len(resp.SuspiciousIPs) > 25 {
		resp.SuspiciousIPs = resp.SuspiciousIPs[:25]
	}

	// 4. 如果之前持久化的安全事件已经被确认（Ack），同步当前扫描告警的 Ack 状态和历史次数
	e.hydratePersistedAlerts(alerts, now)

	sort.Slice(alerts, func(i, j int) bool {
		if alerts[i].Acknowledged != alerts[j].Acknowledged {
			return !alerts[i].Acknowledged
		}
		ri, rj := severityRank(alerts[i].Severity), severityRank(alerts[j].Severity)
		if ri != rj {
			return ri > rj
		}
		return alerts[i].MetricValue > alerts[j].MetricValue
	})
	resp.Alerts = alerts

	for _, a := range alerts {
		if a.Acknowledged {
			continue
		}
		resp.ActiveAlertCount++
		switch a.Severity {
		case SeverityCritical:
			resp.CriticalCount++
		case SeverityHigh:
			resp.HighCount++
		case SeverityWarning:
			resp.WarningCount++
		}
	}

	resp.Score = computeSecurityScore(resp.CriticalCount, resp.HighCount, resp.WarningCount, resp.Capabilities.Sub2APIConnected)
	switch {
	case resp.CriticalCount > 0:
		resp.OverallStatus = SeverityCritical
	case resp.HighCount > 0 || resp.WarningCount > 0:
		resp.OverallStatus = "attention"
	default:
		resp.OverallStatus = "healthy"
	}

	resp.DefenseCards = buildDefenseCards(resp, alerts)
	resp.PostureChecks = e.buildPostureChecks(resp)
	return resp, nil
}

// EvaluateAndNotify 执行安全扫描、持久化事件记录，并在配置开启且未在冷却期时发送多渠道报警通知。
func (e *Engine) EvaluateAndNotify(ctx context.Context, windowRaw string, forceNotify bool) (*OverviewResponse, error) {
	overview, err := e.Scan(ctx, windowRaw)
	if err != nil || overview == nil {
		return overview, err
	}
	if !overview.Policy.Enabled && !forceNotify {
		return overview, nil
	}

	now := time.Now()
	changes := make(map[string]storage.SecurityEventChange, len(overview.Alerts))
	var resolvedEvents []storage.SecurityEvent
	if e.store != nil {
		seen := make(map[string]struct{}, len(overview.Alerts))
		for i := range overview.Alerts {
			a := &overview.Alerts[i]
			saved, change, saveErr := e.store.UpsertEventWithChange(storage.SecurityEvent{
				Fingerprint:  a.Fingerprint,
				Category:     a.Category,
				Severity:     a.Severity,
				Title:        a.Title,
				Summary:      a.Summary,
				PlainExplain: a.PlainExplain,
				ActionGuide:  a.ActionGuide,
				Target:       a.Target,
				MetricValue:  a.MetricValue,
				Threshold:    a.Threshold,
				LastSeenAt:   now,
			})
			if saveErr != nil {
				if e.log != nil {
					e.log.Warn("upsert security event", "fingerprint", a.Fingerprint, "err", saveErr)
				}
			} else if saved != nil {
				a.ID = saved.ID
				a.OccurrenceCount = saved.OccurrenceCount
				a.Acknowledged = saved.Acknowledged
				a.NotifiedAt = saved.NotifiedAt
				a.FirstSeenAt = saved.FirstSeenAt
				changes[a.Fingerprint] = change
			}
			seen[a.Fingerprint] = struct{}{}
		}
		resolvePrefix := ""
		if !overview.Capabilities.Sub2APIConnected {
			resolvePrefix = "ops_"
		}
		if events, resErr := e.store.ResolveMissingEventsWithPrefix(seen, resolvePrefix, now); resErr != nil {
			if e.log != nil {
				e.log.Warn("resolve missing security events", "err", resErr)
			}
		} else {
			resolvedEvents = events
		}
		_ = e.store.PruneOldEvents(overview.Policy.RetainDays)
	}

	if e.dispatcher == nil || (!overview.Policy.AutoNotify && !forceNotify) {
		return overview, nil
	}

	cooldownDur := time.Duration(overview.Policy.CooldownMinutes) * time.Minute
	for i := range overview.Alerts {
		a := &overview.Alerts[i]
		change := changes[a.Fingerprint]
		if !forceNotify {
			if a.Acknowledged && !change.SeverityUpgraded {
				continue
			}
			if !severityMeetsMin(a.Severity, overview.Policy.NotifyMinSeverity) {
				continue
			}
			transitioned := change.Created || change.SeverityUpgraded || change.Reopened
			if !transitioned && a.NotifiedAt != nil {
				continue
			}
			if !change.SeverityUpgraded && a.NotifiedAt != nil && now.Sub(*a.NotifiedAt) < cooldownDur {
				continue
			}
		}
		eventType := EventForCategory(a.Category)
		msg := notify.Message{
			Event:       eventType,
			CooldownKey: stableCooldownKey(a.Fingerprint),
			ModelName:   "安全防护中心",
			Subject:     fmt.Sprintf("[%s] %s", strings.ToUpper(a.Severity), a.Title),
			Body: fmt.Sprintf(
				"【安全告警 · %s】\n威胁级别：%s\n问题概述：%s\n白话说明：%s\n新手处理建议：%s\n时间窗口：%s",
				a.CategoryLabel, strings.ToUpper(a.Severity), a.Summary, a.PlainExplain, a.ActionGuide, overview.WindowLabel,
			),
		}
		sent, err := e.dispatcher.DispatchWithStats(ctx, msg)
		if err != nil {
			if e.log != nil {
				e.log.Warn("dispatch security alert failed", "err", err, "fingerprint", a.Fingerprint)
			}
			continue
		}
		if sent <= 0 {
			continue
		}
		sentAt := time.Now()
		a.NotifiedAt = &sentAt
		if e.store != nil && a.ID > 0 {
			_ = e.store.MarkNotified(a.ID, sentAt)
		}
	}

	// 恢复通知：只有真正通知过的高危/严重事件在关闭时发一条，避免恢复动作本身变成噪音。
	// 已退役的渠道余额耗尽指纹静默关闭，不误发「已恢复」安全通知。
	for i := range resolvedEvents {
		ev := &resolvedEvents[i]
		if ev.Fingerprint == "ops_channels_exhausted" {
			continue
		}
		if !forceNotify && ev.NotifiedAt == nil {
			continue
		}
		if !severityMeetsMin(ev.Severity, overview.Policy.NotifyMinSeverity) {
			continue
		}
		msg := notify.Message{
			Event:       EventForCategory(ev.Category),
			CooldownKey: stableCooldownKey(ev.Fingerprint + ":resolved"),
			ModelName:   "安全防护中心",
			Subject:     fmt.Sprintf("[已恢复] %s", ev.Title),
			Body: fmt.Sprintf(
				"【安全告警恢复】\n原威胁级别：%s\n问题概述：%s\n状态：该条件在本轮扫描中已不再出现，事件已自动关闭。",
				strings.ToUpper(ev.Severity), ev.Summary,
			),
		}
		if _, err := e.dispatcher.DispatchWithStats(ctx, msg); err != nil {
			if e.log != nil {
				e.log.Warn("dispatch security recovery failed", "err", err, "fingerprint", ev.Fingerprint)
			}
			continue
		}
	}

	return overview, nil
}

func (e *Engine) hydratePersistedAlerts(alerts []ThreatAlert, now time.Time) {
	if e.store == nil || len(alerts) == 0 {
		return
	}
	stored, _, err := e.store.ListEvents(storage.SecurityEventFilter{Page: 1, PageSize: 200})
	if err != nil {
		return
	}
	byFP := make(map[string]storage.SecurityEvent, len(stored))
	for _, s := range stored {
		byFP[s.Fingerprint] = s
	}
	for i := range alerts {
		if s, ok := byFP[alerts[i].Fingerprint]; ok {
			alerts[i].ID = s.ID
			alerts[i].OccurrenceCount = s.OccurrenceCount
			alerts[i].Acknowledged = s.Acknowledged
			alerts[i].NotifiedAt = s.NotifiedAt
			if !s.FirstSeenAt.IsZero() {
				alerts[i].FirstSeenAt = s.FirstSeenAt
			}
			_ = now
		}
	}
}

// ClearSub2TableCache drops cached Sub2API table existence entries for db
// (or all cached DB pools when db is nil).
func ClearSub2TableCache(db *sql.DB) {
	sub2api.ClearTableCache(db)
}

func resolveSub2Tables(ctx context.Context, db *sql.DB, names []string) map[string]bool {
	return sub2api.ResolveTables(ctx, db, names)
}

func sub2TableColumns(ctx context.Context, db *sql.DB, table string, cols []string) map[string]bool {
	return sub2api.TableColumns(ctx, db, table, cols)
}

func queryRowTimeout(ctx context.Context, db *sql.DB, query string, args []any, dest ...any) error {
	qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	return db.QueryRowContext(qCtx, query, args...).Scan(dest...)
}

func stableCooldownKey(fp string) uint {
	h := fnv.New32a()
	_, _ = h.Write([]byte(fp))
	return uint(0x80000000) | uint(h.Sum32()&0x7fffffff)
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func limitStrings(in []string, max int) []string {
	if len(in) <= max {
		return in
	}
	return in[:max]
}

func boolCheckStatus(ok bool, t, f string) string {
	if ok {
		return t
	}
	return f
}

func boolCheckSummary(ok bool, t, f string) string {
	if ok {
		return t
	}
	return f
}

func countCheckStatus(critical, high int) string {
	if critical > 0 {
		return "fail"
	}
	if high > 0 {
		return "warn"
	}
	return "pass"
}
