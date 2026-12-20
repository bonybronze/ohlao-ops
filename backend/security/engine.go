package security

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/lib/pq"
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

	// 1. 检查 OPS 本身后台登录限流爆破与上游渠道资金风险
	e.collectOPSLOCALRisks(policy, now, isTrustedIP, getIP, addIPReason, appendAlert, &resp.FundAnomalies)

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
	for i := range resolvedEvents {
		ev := &resolvedEvents[i]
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

func (e *Engine) collectOPSLOCALRisks(
	policy SecurityPolicy,
	now time.Time,
	isTrustedIP func(string) bool,
	getIP func(string) *SuspiciousIPItem,
	addIPReason func(*SuspiciousIPItem, string),
	appendAlert func(ThreatAlert),
	fundList *[]FundAnomalyItem,
) {
	if e.loginLimiter != nil {
		for _, stat := range e.loginLimiter.Snapshot() {
			if stat.FailureCount < policy.OPSBlockedLoginThreshold && !stat.Blocked {
				continue
			}
			if isTrustedIP != nil && isTrustedIP(stat.ClientIP) {
				continue
			}
			ipItem := getIP(stat.ClientIP)
			if ipItem != nil {
				ipItem.OPSLoginFailures = stat.FailureCount
				ipItem.OPSBlocked = stat.Blocked
				if stat.LastFailedAt.After(ipItem.LastSeenAt) {
					ipItem.LastSeenAt = stat.LastFailedAt
				}
				addIPReason(ipItem, fmt.Sprintf("OPS 管理后台登录失败 %d 次", stat.FailureCount))
			}
			sev := SeverityHigh
			if stat.Blocked {
				sev = SeverityCritical
			}
			appendAlert(ThreatAlert{
				Fingerprint:  "ops_login_brute:" + stat.ClientIP,
				Category:     CategoryBruteForce,
				Severity:     sev,
				Title:        fmt.Sprintf("有人正在暴力试探管理后台密码（来源 %s）", stat.ClientIP),
				Summary:      fmt.Sprintf("IP %s 在 10 分钟内连续登录失败 %d 次（已触发防爆破拦截：%v）。", stat.ClientIP, stat.FailureCount, stat.Blocked),
				PlainExplain: "通俗讲就是有人或脚本在不断猜你的运维后台登录密码。只要触发拦截，后台就会直接返回 429 拒绝它的登录请求。",
				ActionGuide:  fmt.Sprintf("1. 确认密码复杂度足够高（16 位以上随机字符）；2. 建议在 Nginx/Cloudflare 对该 IP 执行封禁：deny %s;。", stat.ClientIP),
				Target:       stat.ClientIP,
				MetricValue:  float64(stat.FailureCount),
				Threshold:    float64(policy.OPSBlockedLoginThreshold),
				LastSeenAt:   stat.LastFailedAt,
			})
		}
	}

	if e.channels != nil {
		list, err := e.channels.List()
		if err == nil {
			exhausted := 0
			failed := 0
			var exhaustedNames, failedNames []string
			for _, ch := range list {
				if !ch.MonitorEnabled {
					continue
				}
				if ch.LastBalance != nil && *ch.LastBalance <= 0 {
					exhausted++
					exhaustedNames = append(exhaustedNames, ch.Name)
					*fundList = append(*fundList, FundAnomalyItem{
						Source:       "upstream_channel",
						Kind:         "balance_exhausted",
						Subject:      ch.Name,
						AmountUSD:    *ch.LastBalance,
						Detail:       fmt.Sprintf("上游渠道 %s 当前余额为 $%.2f（已耗尽或透支）", ch.Name, *ch.LastBalance),
						PlainExplain: "渠道里没钱了，Sub2API 继续把用户请求路由到这个渠道会立刻报错失败。",
						Severity:     SeverityCritical,
						OccurredAt:   now,
					})
				}
				if strings.TrimSpace(ch.LastError) != "" {
					failed++
					failedNames = append(failedNames, ch.Name)
				}
			}
			if exhausted > 0 {
				appendAlert(ThreatAlert{
					Fingerprint:  "ops_channels_exhausted",
					Category:     CategoryFundAnomaly,
					Severity:     SeverityCritical,
					Title:        fmt.Sprintf("%d 个上游渠道可用余额已归零或欠费", exhausted),
					Summary:      fmt.Sprintf("受影响渠道：%s。", strings.Join(limitStrings(exhaustedNames, 4), "、")),
					PlainExplain: "这些上游供货商的钱包余额见底了，如果不及时充值或者在调度里降权，用户提问会频繁出现上游扣费失败报错。",
					ActionGuide:  "前往「渠道管理」点击「打开充值」使用站内支付或外部充值/买卡密入口补充额度，或在 Sub2API 中暂时暂停该渠道对应分组账号。",
					Target:       strings.Join(limitStrings(exhaustedNames, 3), ", "),
					MetricValue:  float64(exhausted),
					Threshold:    1,
					LastSeenAt:   now,
				})
			}
			if failed >= 2 {
				appendAlert(ThreatAlert{
					Fingerprint:  "ops_channels_sync_failed",
					Category:     CategoryServerAnomaly,
					Severity:     SeverityWarning,
					Title:        fmt.Sprintf("%d 个上游渠道采集连接失败", failed),
					Summary:      fmt.Sprintf("异常渠道：%s。", strings.Join(limitStrings(failedNames, 4), "、")),
					PlainExplain: "OPS 去查询这些上游站点的余额和倍率时网络超时或被对方拦截（常见于代理失效、Cookie 过期或上游宕机）。",
					ActionGuide:  "打开「渠道管理」查看具体报错，检查出口代理是否可用，或改用 API Key 免登录直连方式。",
					Target:       strings.Join(limitStrings(failedNames, 3), ", "),
					MetricValue:  float64(failed),
					Threshold:    2,
					LastSeenAt:   now,
				})
			}
		}
	}
}

func (e *Engine) collectSub2Risks(
	ctx context.Context,
	db *sql.DB,
	since, now time.Time,
	dur time.Duration,
	policy SecurityPolicy,
	resp *OverviewResponse,
	isTrustedIP func(string) bool,
	getIP func(string) *SuspiciousIPItem,
	addIPReason func(*SuspiciousIPItem, string),
	appendAlert func(ThreatAlert),
) {
	checkTables := []string{
		"ops_system_metrics",
		"ops_ingress_reject_aggregates",
		"audit_logs",
		"users",
		"api_keys",
		"redeem_codes",
		"payment_orders",
		"payment_audit_logs",
		"usage_logs",
	}
	qTimeout := sub2QueryTimeout(dur)
	has := resolveSub2Tables(ctx, db, checkTables)
	for _, tbl := range checkTables {
		if has[tbl] {
			resp.Capabilities.AvailableTables = append(resp.Capabilities.AvailableTables, tbl)
		} else {
			resp.Capabilities.MissingTables = append(resp.Capabilities.MissingTables, tbl)
		}
	}

	// A. 服务器资源与基础设施异常 (ops_system_metrics)
	if has["ops_system_metrics"] {
		var sampledAt sql.NullTime
		var cpu, mem, qps sql.NullFloat64
		var dbOK, redisOK sql.NullBool
		var dbWait, qDepth, goroutines sql.NullInt64
		var u429, u529 sql.NullInt64

		err := queryRowTimeout(ctx, db, `
			SELECT created_at, cpu_usage_percent, memory_usage_percent, db_ok, redis_ok,
			       db_conn_waiting, concurrency_queue_depth, goroutine_count, qps,
			       upstream_429_count, upstream_529_count
			FROM ops_system_metrics
			WHERE created_at >= $1
			ORDER BY created_at DESC
			LIMIT 1`,
			[]any{now.Add(-5 * time.Minute)},
			&sampledAt, &cpu, &mem, &dbOK, &redisOK, &dbWait, &qDepth, &goroutines, &qps, &u429, &u529,
		)
		if err == nil && sampledAt.Valid {
			t := sampledAt.Time
			resp.ServerHealth.SampledAt = &t
			resp.ServerHealth.CPUUsagePercent = cpu.Float64
			resp.ServerHealth.MemoryUsagePercent = mem.Float64
			resp.ServerHealth.DBOK = !dbOK.Valid || dbOK.Bool
			resp.ServerHealth.RedisOK = !redisOK.Valid || redisOK.Bool
			resp.ServerHealth.DBConnWaiting = int(dbWait.Int64)
			resp.ServerHealth.ConcurrencyQueueDepth = int(qDepth.Int64)
			resp.ServerHealth.GoroutineCount = int(goroutines.Int64)
			resp.ServerHealth.QPS = qps.Float64
			resp.ServerHealth.Upstream429Count = u429.Int64
			resp.ServerHealth.Upstream529Count = u529.Int64
			resp.ServerHealth.Healthy = resp.ServerHealth.DBOK && resp.ServerHealth.RedisOK &&
				cpu.Float64 < policy.CPUPercentThreshold && mem.Float64 < policy.MemoryPercentThreshold

			if !resp.ServerHealth.DBOK || !resp.ServerHealth.RedisOK {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_infra_down",
					Category:     CategoryServerAnomaly,
					Severity:     SeverityCritical,
					Title:        "Sub2API 数据库或 Redis 健康异常",
					Summary:      fmt.Sprintf("db_ok=%v, redis_ok=%v", resp.ServerHealth.DBOK, resp.ServerHealth.RedisOK),
					PlainExplain: "数据库或 Redis 缓存掉线/卡顿，这会直接导致全站登录失效、无法扣费、所有 API 请求返回 500。",
					ActionGuide:  "立即 SSH 到主站服务器执行 docker ps 与 docker logs 检查 PostgreSQL 和 Redis 容器状态及磁盘空间。",
					Target:       "Sub2API Core",
					MetricValue:  1,
					Threshold:    1,
					LastSeenAt:   t,
				})
			}
			if cpu.Float64 >= policy.CPUPercentThreshold {
				sev := SeverityHigh
				if cpu.Float64 >= 95 {
					sev = SeverityCritical
				}
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_cpu_high",
					Category:     CategoryServerAnomaly,
					Severity:     sev,
					Title:        fmt.Sprintf("服务器 CPU 持续飙高 (%.1f%%)", cpu.Float64),
					Summary:      fmt.Sprintf("当前 CPU 使用率 %.1f%%，超过警戒阈值 %.1f%%。", cpu.Float64, policy.CPUPercentThreshold),
					PlainExplain: "CPU 跑满通常要么是遭到高频 CC 洪水攻击，要么是并发流式转发太多、数据库慢查询拖垮了机器。",
					ActionGuide:  "查看本页「可疑攻击 IP 榜」确认是否被刷流量，必要时开启 Cloudflare 质询 / 五秒盾。",
					Target:       "CPU",
					MetricValue:  cpu.Float64,
					Threshold:    policy.CPUPercentThreshold,
					LastSeenAt:   t,
				})
			}
			if mem.Float64 >= policy.MemoryPercentThreshold {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_mem_high",
					Category:     CategoryServerAnomaly,
					Severity:     SeverityHigh,
					Title:        fmt.Sprintf("服务器内存占用过高 (%.1f%%)", mem.Float64),
					Summary:      fmt.Sprintf("当前内存 %.1f%%（阈值 %.1f%%），存在 OOM 强杀风险。", mem.Float64, policy.MemoryPercentThreshold),
					PlainExplain: "内存快耗尽时 Linux 系统会直接杀掉最耗内存的容器（通常是数据库或 Sub2API），导致整站闪断重启。",
					ActionGuide:  "检查是否有超长上下文流式堆积或日志未限制大小，必要时适当扩容内存或重启释放内存泄漏。",
					Target:       "Memory",
					MetricValue:  mem.Float64,
					Threshold:    policy.MemoryPercentThreshold,
					LastSeenAt:   t,
				})
			}
			if int(qDepth.Int64) >= policy.QueueDepthThreshold || int(dbWait.Int64) >= policy.DBWaitingThreshold {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_queue_congestion",
					Category:     CategoryServerAnomaly,
					Severity:     SeverityWarning,
					Title:        fmt.Sprintf("请求并发排队/数据库连接阻塞 (队列 %d, DB等待 %d)", qDepth.Int64, dbWait.Int64),
					Summary:      "主站处理池出现积压，用户端会感到首字极慢甚至 504 超时。",
					PlainExplain: "大白话就是同时进来太多请求，账号并发坑位或数据库连接不够用了，请求只能在门口排队等待。",
					ActionGuide:  "检查是否遭遇单一 IP 疯狂刷接口，或查看上游账号池是不是大量被 429 冷却导致坑位变少。",
					Target:       "Concurrency Queue",
					MetricValue:  float64(qDepth.Int64),
					Threshold:    float64(policy.QueueDepthThreshold),
					LastSeenAt:   t,
				})
			}
			if qps.Float64 >= policy.QPSAnomalyThreshold {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_qps_spike",
					Category:     CategoryDDoSFlood,
					Severity:     SeverityHigh,
					Title:        fmt.Sprintf("检测到高并发流量冲击 (当前 QPS %.1f)", qps.Float64),
					Summary:      fmt.Sprintf("瞬时每秒请求 %.1f 次（阈值 %.1f），伴随上游 429:%d / 529:%d。", qps.Float64, policy.QPSAnomalyThreshold, u429.Int64, u529.Int64),
					PlainExplain: "每秒请求量突然高于平时正常水位，可能是有人在用脚本高并发压测你的站、或者大客户突发跑批。",
					ActionGuide:  "去下方「可疑攻击 IP 榜」和「Key 盗刷复用」确认是否为异常脚本，可针对高频 IP 限流或临时停用异常 Key。",
					Target:       "Gateway QPS",
					MetricValue:  qps.Float64,
					Threshold:    policy.QPSAnomalyThreshold,
					LastSeenAt:   t,
				})
			}
		}
	}

	// B. 入口拒绝聚合：DDoS 洪水 / 无效 Key 探测 / 停用 Key / 无鉴权探活 / 删除资源撞库 (ops_ingress_reject_aggregates)
	if has["ops_ingress_reject_aggregates"] {
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, `
			SELECT COALESCE(host(client_ip)::text, ''),
			       COALESCE(reject_reason, ''),
			       COALESCE(route_family, ''),
			       SUM(request_count)::bigint AS cnt,
			       COUNT(DISTINCT bucket_start)::bigint AS active_mins,
			       MAX(request_count)::bigint AS max_bucket_cnt,
			       COUNT(DISTINCT NULLIF(api_key_id, 0))::bigint AS distinct_keys,
			       COUNT(DISTINCT NULLIF(user_id, 0))::bigint AS distinct_users,
			       MAX(last_seen) AS latest
			FROM ops_ingress_reject_aggregates
			WHERE bucket_start >= $1 AND client_ip IS NOT NULL
			GROUP BY 1, 2, 3
			ORDER BY cnt DESC
			LIMIT 120`, since)
		if err == nil {
			type ipRejectStat struct {
				total           int64
				invalidKey      int64
				onlyInvalid     int64
				disabledKey     int64
				missingKey      int64
				deletedGrp      int64
				groupDeleted    int64
				modelNotAllowed int64
				activeMins      int64
				peakPerMin      int64
				distinctKeys    int64
				distinctUsers   int64
				routeSet        map[string]bool
				lastSeen        time.Time
			}
			perIP := map[string]*ipRejectStat{}
			var deletedProbeTotal int64
			for rows.Next() {
				var ip, reason, family string
				var cnt, activeMins, maxBucket, distinctKeys, distinctUsers int64
				var latest sql.NullTime
				if err := rows.Scan(&ip, &reason, &family, &cnt, &activeMins, &maxBucket, &distinctKeys, &distinctUsers, &latest); err != nil {
					continue
				}
				st := perIP[ip]
				if st == nil {
					st = &ipRejectStat{routeSet: map[string]bool{}}
					perIP[ip] = st
				}
				st.total += cnt
				if activeMins > st.activeMins {
					st.activeMins = activeMins
				}
				if maxBucket > st.peakPerMin {
					st.peakPerMin = maxBucket
				}
				if distinctKeys > st.distinctKeys {
					st.distinctKeys = distinctKeys
				}
				if distinctUsers > st.distinctUsers {
					st.distinctUsers = distinctUsers
				}
				if trimmedFam := strings.TrimSpace(family); trimmedFam != "" {
					st.routeSet[trimmedFam] = true
				}
				if latest.Valid && latest.Time.After(st.lastSeen) {
					st.lastSeen = latest.Time
				}
				switch reason {
				case "invalid_api_key":
					st.invalidKey += cnt
					st.onlyInvalid += cnt
				case "api_key_disabled":
					st.invalidKey += cnt
					st.disabledKey += cnt
				case "api_key_required":
					st.invalidKey += cnt
					st.missingKey += cnt
				case "group_deleted":
					st.deletedGrp += cnt
					st.groupDeleted += cnt
					deletedProbeTotal += cnt
				case "model_not_allowed":
					st.deletedGrp += cnt
					st.modelNotAllowed += cnt
					deletedProbeTotal += cnt
				}
			}
			rowsErr := rows.Err()
			rows.Close()
			cancel()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query ops_ingress_reject_aggregates rows", "err", rowsErr)
				}
			} else {
				candidateIPs := make([]string, 0, len(perIP))
				for ip, st := range perIP {
					if (st.total < 20 && st.invalidKey < 15) || (isTrustedIP != nil && isTrustedIP(ip)) {
						continue
					}
					candidateIPs = append(candidateIPs, ip)
				}
				// 精确计算候选 IP 在所有路径族合并后的单分钟真实峰值与活跃分钟数
				if len(candidateIPs) > 0 {
					enrichIngressBucketPeaks(ctx, db, since, qTimeout, candidateIPs, func(ip string, activeMins, peakPerMin int64) {
						if st := perIP[ip]; st != nil {
							if activeMins > 0 {
								st.activeMins = activeMins
							}
							if peakPerMin > 0 {
								st.peakPerMin = peakPerMin
							}
						}
					})
				}
				// 批量补充当前窗口与近 30 天历史正常调用记录及 ops_error_logs 的 Key 前缀/已删 Key 归属
				windowUsageByIP := map[string]int64{}
				histUsageByIP := map[string]int64{}
				if has["usage_logs"] && len(candidateIPs) > 0 {
					windowUsageByIP = fetchHistoricalUsageByIPs(ctx, db, since, qTimeout, candidateIPs)
					if dur >= 30*24*time.Hour {
						histUsageByIP = windowUsageByIP
					} else {
						histUsageByIP = fetchHistoricalUsageByIPs(ctx, db, now.Add(-30*24*time.Hour), qTimeout, candidateIPs)
					}
				}
				keyEvidenceByIP := map[string]ipKeyErrorEvidence{}
				if len(candidateIPs) > 0 {
					keyEvidenceByIP = fetchKeyErrorEvidenceByIPs(ctx, db, since, qTimeout, candidateIPs)
				}
				rejectAccountsByIP := map[string][]string{}
				if len(candidateIPs) > 0 {
					rejectAccountsByIP = fetchIngressRejectAccountsByIPs(ctx, db, since, qTimeout, candidateIPs, has["users"], has["api_keys"])
				}
				auditUsersByIP := map[string]ipAuditUserEvidence{}
				if has["audit_logs"] && len(candidateIPs) > 0 {
					auditUsersByIP = fetchKnownAuditUsersByIPs(ctx, db, qTimeout, candidateIPs, has["users"])
				}

				invalidThresh := scaleThresholdInt(policy.InvalidKeyRejectThreshold, dur)
				burstThresh := scaleThresholdInt(policy.IPBurstRequestsThreshold, dur)
				deletedProbeThresh := scaleThresholdInt(200, dur)
				deletedProbeTotal = 0

				for ip, st := range perIP {
					if st.total < 20 && st.invalidKey < 15 {
						continue
					}
					if isTrustedIP != nil && isTrustedIP(ip) {
						continue
					}
					routes := make([]string, 0, len(st.routeSet))
					for r := range st.routeSet {
						routes = append(routes, r)
					}
					sort.Strings(routes)
					winUsage := windowUsageByIP[ip]
					histUsage := histUsageByIP[ip]
					keyEv := keyEvidenceByIP[ip]
					auditEv := auditUsersByIP[ip]
					distinctKeys := st.distinctKeys
					if keyEv.distinctKeyPrefixes > distinctKeys {
						distinctKeys = keyEv.distinctKeyPrefixes
					}

					// 已验证的正常付费/活跃老客户偶发少量配置偏差（如缺 Key、旧分组、失效旧设备）不报攻击也不入可疑榜
					if isBenignRegularClientReject(st.total, st.peakPerMin, distinctKeys, winUsage, histUsage, burstThresh) {
						continue
					}

					probeItem := &SuspiciousIPItem{
						ClientIP:            ip,
						RejectHits:          st.total,
						InvalidKeyHits:      st.invalidKey,
						DisabledKeyHits:     st.disabledKey,
						MissingKeyHits:      st.missingKey,
						DistinctKeyCount:    distinctKeys,
						DistinctUserCount:   st.distinctUsers,
						DeletedKeyHits:      keyEv.deletedKeyHits,
						ActiveMinutes:       st.activeMins,
						PeakHitsPerMin:      st.peakPerMin,
						HistoricalUsage30d:  histUsage,
						UsageRequests:       winUsage,
						RouteFamilies:       routes,
						KnownAuditUsers:     auditEv.activeUsers,
						GroupDeletedHits:    st.groupDeleted,
						ModelNotAllowedHits: st.modelNotAllowed,
						LastSeenAt:          st.lastSeen,
					}
					verdictKind, verdictLabel, verdictHint := buildIPSuspicionVerdict(probeItem)

					// 仅真正具备爆发速率或多 Key 枚举的恶意行为才触发爆破/洪水告警；
					// 若 IP 在 audit_logs 有活跃老客户后台登录记录，高频突刺单独标为「关联老客户 IP 高频报错（慎封）」，避免误封；
					// 低速匀速失效脚本（1-4 次/分）高累计时仅收入可疑 IP 榜作降噪参考，不误报爆破或严重 DDoS。
					isRealKeyBrute := verdictKind == "key_brute_force" && st.invalidKey >= policy.InvalidKeyRejectThreshold
					isKnownClientBurst := verdictKind == "old_client_burst" && st.invalidKey >= policy.InvalidKeyRejectThreshold
					isRealFlood := st.total >= burstThresh && st.peakPerMin >= 30
					isModelEnum := st.modelNotAllowed >= 30 || (st.groupDeleted >= invalidThresh && winUsage == 0 && histUsage == 0 && st.peakPerMin >= 10)
					isNotableNoise := st.total >= invalidThresh

					if st.modelNotAllowed > 0 {
						deletedProbeTotal += st.modelNotAllowed
					}
					if st.groupDeleted > 0 && winUsage == 0 && histUsage == 0 && (st.peakPerMin >= 10 || st.groupDeleted >= invalidThresh) {
						deletedProbeTotal += st.groupDeleted
					}

					if !isRealKeyBrute && !isKnownClientBurst && !isRealFlood && !isModelEnum && !isNotableNoise {
						continue
					}

					item := getIP(ip)
					if item != nil {
						item.RejectHits += st.total
						item.InvalidKeyHits += st.invalidKey
						item.DisabledKeyHits += st.disabledKey
						item.MissingKeyHits += st.missingKey
						if distinctKeys > item.DistinctKeyCount {
							item.DistinctKeyCount = distinctKeys
						}
						if st.distinctUsers > item.DistinctUserCount {
							item.DistinctUserCount = st.distinctUsers
						}
						item.DeletedKeyHits += keyEv.deletedKeyHits
						if st.activeMins > item.ActiveMinutes {
							item.ActiveMinutes = st.activeMins
						}
						if st.peakPerMin > item.PeakHitsPerMin {
							item.PeakHitsPerMin = st.peakPerMin
						}
						if winUsage > item.UsageRequests {
							item.UsageRequests = winUsage
						}
						if histUsage > item.HistoricalUsage30d {
							item.HistoricalUsage30d = histUsage
						}
						if len(routes) > 0 {
							item.RouteFamilies = mergeUniqueStrings(item.RouteFamilies, routes)
						}
						if accs := rejectAccountsByIP[ip]; len(accs) > 0 {
							item.TargetAccounts = mergeUniqueStrings(item.TargetAccounts, accs)
						}
						if len(keyEv.sampleTargets) > 0 {
							item.TargetAccounts = mergeUniqueStrings(item.TargetAccounts, keyEv.sampleTargets)
						}
						if len(auditEv.disabledUsers) > 0 {
							item.TargetAccounts = mergeUniqueStrings(item.TargetAccounts, auditEv.disabledUsers)
						}
						if len(auditEv.activeUsers) > 0 {
							item.KnownAuditUsers = mergeUniqueStrings(item.KnownAuditUsers, auditEv.activeUsers)
						}
						if item.SamplePath == "" && keyEv.samplePath != "" {
							item.SamplePath = keyEv.samplePath
						}
						if item.SampleUserAgent == "" && keyEv.sampleUA != "" {
							item.SampleUserAgent = keyEv.sampleUA
						}
						item.GroupDeletedHits += st.groupDeleted
						item.ModelNotAllowedHits += st.modelNotAllowed
						if st.lastSeen.After(item.LastSeenAt) {
							item.LastSeenAt = st.lastSeen
						}
						if st.onlyInvalid >= invalidThresh || isRealKeyBrute || isKnownClientBurst {
							addIPReason(item, fmt.Sprintf("无效 Key 请求 %d 次（峰值 %d/分）", st.onlyInvalid, st.peakPerMin))
						} else if st.invalidKey >= invalidThresh {
							switch {
							case st.disabledKey >= st.missingKey && st.disabledKey > 0:
								addIPReason(item, fmt.Sprintf("已停用 Key 请求 %d 次", st.disabledKey))
							case st.missingKey > 0 && st.onlyInvalid == 0 && st.disabledKey == 0:
								addIPReason(item, fmt.Sprintf("未携带 Key 请求 %d 次", st.missingKey))
							default:
								addIPReason(item, fmt.Sprintf("无效/停用 Key 请求 %d 次", st.invalidKey))
							}
						}
						if isRealFlood {
							addIPReason(item, fmt.Sprintf("网关拒绝洪水 %d 次（峰值 %d/分）", st.total, st.peakPerMin))
						}
						if isModelEnum {
							addIPReason(item, fmt.Sprintf("废弃分组/非法模型探测 %d 次", st.deletedGrp))
						}
					}
					if isRealKeyBrute {
						sev := SeverityHigh
						if st.peakPerMin >= 40 || st.invalidKey >= policy.InvalidKeyRejectThreshold*3 {
							sev = SeverityCritical
						}
						title := fmt.Sprintf("%s（%s）", verdictLabel, ip)
						actionGuide := fmt.Sprintf("该来源表现为短时高频爆发或尝试多个不同 Key，建议立即在 Nginx/Cloudflare 封禁：deny %s;。", ip)
						samplePath := keyEv.samplePath
						if samplePath == "" && len(routes) > 0 {
							samplePath = strings.Join(routes, "/")
						}
						appendAlert(ThreatAlert{
							Fingerprint:      "sub2_invalid_key_brute:" + ip,
							Category:         CategoryBruteForce,
							Severity:         sev,
							Title:            title,
							Summary:          fmt.Sprintf("窗口内累计鉴权拒绝 %d 次（峰值 %d 次/分，活跃 %d 分钟，30天历史正常调用 %d 次）。", st.invalidKey, st.peakPerMin, st.activeMins, histUsage),
							PlainExplain:     verdictHint,
							ActionGuide:      actionGuide,
							Target:           ip,
							TargetAccounts:   mergeUniqueStrings(mergeUniqueStrings(rejectAccountsByIP[ip], keyEv.sampleTargets), auditEv.disabledUsers),
							SourceIPs:        []string{fmt.Sprintf("%s (×%d)", ip, st.invalidKey)},
							SamplePath:       samplePath,
							SampleUserAgent:  keyEv.sampleUA,
							NginxDenySnippet: fmt.Sprintf("deny %s;", ip),
							MetricValue:      float64(st.invalidKey),
							Threshold:        float64(policy.InvalidKeyRejectThreshold),
							LastSeenAt:       st.lastSeen,
						})
					} else if isKnownClientBurst {
						sev := SeverityInfo
						activeNow := !st.lastSeen.IsZero() && now.Sub(st.lastSeen) <= 2*time.Hour
						if activeNow {
							sev = SeverityWarning
						}
						samplePath := keyEv.samplePath
						if samplePath == "" && len(routes) > 0 {
							samplePath = strings.Join(routes, "/")
						}
						knownLabel := strings.Join(auditEv.activeUsers, "、")
						appendAlert(ThreatAlert{
							Fingerprint:      "sub2_known_client_key_burst:" + ip,
							Category:         CategoryBruteForce,
							Severity:         sev,
							Title:            fmt.Sprintf("关联老客户 IP 高频失效 Key 报错（%s · 慎封）", ip),
							Summary:          fmt.Sprintf("窗口内累计鉴权拒绝 %d 次（峰值 %d 次/分，活跃 %d 分钟）；该 IP 在审计日志中曾关联活跃用户：%s。", st.invalidKey, st.peakPerMin, st.activeMins, knownLabel),
							PlainExplain:     verdictHint,
							ActionGuide:      fmt.Sprintf("请勿直接盲封，先核实 %s 是否填错 Key 并发重试或与他人共用代理节点；确认异常后再执行 deny %s;。", knownLabel, ip),
							Target:           ip,
							TargetAccounts:   mergeUniqueStrings(auditEv.activeUsers, auditEv.disabledUsers),
							SourceIPs:        []string{fmt.Sprintf("%s (×%d)", ip, st.invalidKey)},
							SamplePath:       samplePath,
							SampleUserAgent:  keyEv.sampleUA,
							NginxDenySnippet: fmt.Sprintf("deny %s;", ip),
							MetricValue:      float64(st.invalidKey),
							Threshold:        float64(policy.InvalidKeyRejectThreshold),
							LastSeenAt:       st.lastSeen,
						})
					}
					if isRealFlood {
						samplePath := keyEv.samplePath
						if samplePath == "" && len(routes) > 0 {
							samplePath = strings.Join(routes, "/")
						}
						appendAlert(ThreatAlert{
							Fingerprint:      "sub2_cc_reject_flood:" + ip,
							Category:         CategoryDDoSFlood,
							Severity:         SeverityCritical,
							Title:            fmt.Sprintf("检测到单 IP 高频无效请求洪水攻击 (%s)", ip),
							Summary:          fmt.Sprintf("该 IP 被入口拦截高达 %d 次（阈值 %d，单分钟峰值 %d 次/分）。", st.total, burstThresh, st.peakPerMin),
							PlainExplain:     "典型的应用层 CC/DDoS 攻击或失控机器人，以高并发速率持续撞击入口防火墙。",
							ActionGuide:      fmt.Sprintf("建议立即在 Nginx 或 Cloudflare WAF 封堵 IP：deny %s;。", ip),
							Target:           ip,
							TargetAccounts:   mergeUniqueStrings(rejectAccountsByIP[ip], keyEv.sampleTargets),
							SourceIPs:        []string{fmt.Sprintf("%s (×%d)", ip, st.total)},
							SamplePath:       samplePath,
							SampleUserAgent:  keyEv.sampleUA,
							NginxDenySnippet: fmt.Sprintf("deny %s;", ip),
							MetricValue:      float64(st.total),
							Threshold:        float64(burstThresh),
							LastSeenAt:       st.lastSeen,
						})
					}
				}
				if deletedProbeTotal >= deletedProbeThresh {
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_scanner_deleted_probe",
						Category:     CategoryScannerProbe,
						Severity:     SeverityWarning,
						Title:        fmt.Sprintf("陌生来源非法模型/废弃分组探测累计 %d 次", deletedProbeTotal),
						Summary:      "大量陌生来源请求指向未授权模型（model_not_allowed）或高频探测已删除分组（group_deleted）。",
						PlainExplain: "说明外界有人在用字典枚举你站里隐藏的模型名/分组（已自动过滤老客户端低频残余请求）。",
						ActionGuide:  "对照可疑 IP 榜排查来源，如为匿名扫描请开启 Cloudflare 拦截。",
						Target:       "Ingress Scanner",
						MetricValue:  float64(deletedProbeTotal),
						Threshold:    float64(deletedProbeThresh),
						LastSeenAt:   now,
					})
				}
			}
		} else {
			cancel()
		}
	}

	// C. 审计日志：精确提取登录撞库目标账号（request_body.email + 联动 users 判定真实账号 vs 不存在默认邮箱）、
	//    命中路径、客户端 UA、成功次数，并将多 IP 盲扫不存在账号聚合成单条汇总避免刷屏；同时拆分 auth.token.refresh。
	if has["audit_logs"] {
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		authSQL := `
			WITH agg AS (
				SELECT
					COALESCE(a.client_ip, '') AS client_ip,
					CASE
						WHEN a.action IN ('auth.login', 'auth.login.2fa') THEN COALESCE(
							NULLIF(LOWER(TRIM(a.actor_email)), ''),
							NULLIF(LOWER(TRIM((regexp_match(a.request_body, '"(?:email|username|account)"\s*:\s*"([^"]{1,160})"'))[1])), ''),
							''
						)
						ELSE ''
					END AS target_email,
					COALESCE(MAX(NULLIF(TRIM(a.path), '')) FILTER (WHERE a.status_code IN (401, 403, 429)), '/api/v1/auth/login') AS sample_path,
					COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code IN (401, 403, 429))::bigint AS login_fails,
					COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code = 200)::bigint AS login_ok,
					COUNT(*) FILTER (WHERE a.action = 'auth.token.refresh' AND a.status_code IN (401, 403, 429))::bigint AS refresh_fails,
					COUNT(DISTINCT date_trunc('minute', a.created_at)) FILTER (WHERE a.status_code IN (401, 403, 429))::bigint AS active_mins,
					COALESCE(MAX(NULLIF(LEFT(TRIM(a.user_agent), 160), '')) FILTER (WHERE a.status_code IN (401, 403, 429)), '') AS sample_ua,
					MAX(a.created_at) FILTER (WHERE a.status_code IN (401, 403, 429)) AS last_fail_at
				FROM audit_logs a
				WHERE a.created_at >= $1
				  AND a.action IN ('auth.login', 'auth.login.2fa', 'auth.token.refresh')
				  AND a.status_code IN (200, 401, 403, 429)
				  AND COALESCE(a.client_ip, '') <> ''
				GROUP BY 1, 2
				HAVING COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code IN (401, 403, 429)) >= 2
				    OR COUNT(*) FILTER (WHERE a.action = 'auth.token.refresh' AND a.status_code IN (401, 403, 429)) >= 60
				ORDER BY login_fails DESC, refresh_fails DESC
				LIMIT 300
			)
			SELECT agg.client_ip, agg.target_email, 0::bigint, '', '', false, agg.sample_path,
			       agg.login_fails, agg.login_ok, agg.refresh_fails, agg.active_mins, agg.sample_ua, agg.last_fail_at
			FROM agg`
		if has["users"] {
			userCols := sub2TableColumns(ctx, db, "users", []string{"subsite_id"})
			userOrderClause := "(u.deleted_at IS NULL) DESC, (LOWER(TRIM(COALESCE(u.status, ''))) = 'active') DESC, u.id ASC"
			if userCols["subsite_id"] {
				userOrderClause = "(u.deleted_at IS NULL) DESC, (LOWER(TRIM(COALESCE(u.status, ''))) = 'active') DESC, (COALESCE(u.subsite_id, 0) = 0) DESC, u.id ASC"
			}
			authSQL = buildSecurityAuthAttemptSQL(userOrderClause)
		}
		rows, err := db.QueryContext(qCtx, authSQL, since)
		if err == nil {
			type authAttemptRow struct {
				ip           string
				email        string
				userID       int64
				role         string
				status       string
				deleted      bool
				path         string
				loginFails   int64
				loginOK      int64
				refreshFails int64
				activeMins   int64
				ua           string
				lastFail     time.Time
			}
			type accountAgg struct {
				email            string
				userID           int64
				role             string
				status           string
				deleted          bool
				totalFails       int64
				totalOK          int64
				activeMins       int64
				ipFails          map[string]int64
				ipOK             map[string]int64
				uas              map[string]struct{}
				samplePath       string
				lastFail         time.Time
				suspiciousWinIPs []string
				hasNonBrowserUA  bool
			}
			type ipAuthAgg struct {
				ip                string
				loginFails        int64
				loginOK           int64
				refreshFails      int64
				activeMins        int64
				refreshActiveMins int64
				samplePath        string
				sampleUA          string
				lastFail          time.Time
				matchedUsers      map[string]int64
				disabledUsers     map[string]int64
				targetDetails     []authAttemptRow
				nonExistentFails  int64
			}

			byAccount := map[string]*accountAgg{}
			byIP := map[string]*ipAuthAgg{}
			for rows.Next() {
				var r authAttemptRow
				var latest sql.NullTime
				if err := rows.Scan(&r.ip, &r.email, &r.userID, &r.role, &r.status, &r.deleted, &r.path, &r.loginFails, &r.loginOK, &r.refreshFails, &r.activeMins, &r.ua, &latest); err != nil {
					continue
				}
				r.ip = strings.TrimSpace(r.ip)
				r.email = strings.TrimSpace(strings.ToLower(r.email))
				r.role = strings.TrimSpace(strings.ToLower(r.role))
				r.status = strings.TrimSpace(strings.ToLower(r.status))
				r.path = strings.TrimSpace(r.path)
				r.ua = strings.TrimSpace(r.ua)
				if latest.Valid {
					r.lastFail = latest.Time
				}
				if r.ip == "" || (isTrustedIP != nil && isTrustedIP(r.ip)) {
					continue
				}
				isRowInactive := isUserAccountInactive(r.status, r.deleted)
				ipSt := byIP[r.ip]
				if ipSt == nil {
					ipSt = &ipAuthAgg{
						ip:            r.ip,
						matchedUsers:  map[string]int64{},
						disabledUsers: map[string]int64{},
					}
					byIP[r.ip] = ipSt
				}
				ipSt.loginFails += r.loginFails
				ipSt.loginOK += r.loginOK
				ipSt.refreshFails += r.refreshFails
				if r.loginFails > 0 {
					ipSt.activeMins += r.activeMins
					ipSt.targetDetails = append(ipSt.targetDetails, r)
					if r.userID > 0 {
						ipSt.matchedUsers[r.email] = r.userID
						if isRowInactive {
							ipSt.disabledUsers[r.email] = r.userID
						}
					} else {
						ipSt.nonExistentFails += r.loginFails
					}
				}
				if r.refreshFails > 0 && r.activeMins > ipSt.refreshActiveMins {
					ipSt.refreshActiveMins = r.activeMins
				}
				if ipSt.samplePath == "" && r.path != "" {
					ipSt.samplePath = r.path
				}
				if r.ua != "" && (ipSt.sampleUA == "" || (!isLikelyBrowserUA(r.ua) && isLikelyBrowserUA(ipSt.sampleUA))) {
					ipSt.sampleUA = r.ua
				}
				if r.lastFail.After(ipSt.lastFail) {
					ipSt.lastFail = r.lastFail
				}

				if r.loginFails > 0 {
					accKey := r.email
					if accKey == "" {
						accKey = "(空邮箱/格式错误)"
					}
					acc := byAccount[accKey]
					if acc == nil {
						acc = &accountAgg{
							email:      accKey,
							userID:     r.userID,
							role:       r.role,
							status:     r.status,
							deleted:    r.deleted,
							ipFails:    map[string]int64{},
							ipOK:       map[string]int64{},
							uas:        map[string]struct{}{},
							samplePath: r.path,
						}
						byAccount[accKey] = acc
					}
					if r.userID > 0 && (acc.userID == 0 || (isUserAccountInactive(acc.status, acc.deleted) && !isRowInactive)) {
						acc.userID = r.userID
						acc.role = r.role
						acc.status = r.status
						acc.deleted = r.deleted
					}
					acc.totalFails += r.loginFails
					acc.totalOK += r.loginOK
					acc.activeMins += r.activeMins
					acc.ipFails[r.ip] += r.loginFails
					acc.ipOK[r.ip] += r.loginOK
					if r.ua != "" {
						acc.uas[shortUALabel(r.ua)] = struct{}{}
						if !isLikelyBrowserUA(r.ua) {
							acc.hasNonBrowserUA = true
						}
					}
					if r.lastFail.After(acc.lastFail) {
						acc.lastFail = r.lastFail
					}
					// 非浏览器脚本失败 >=8 且成功 >=1 判疑似撞破；正常浏览器 UA 需失败显著高于成功（>=12 且 >2×成功）避免把反复输错密码后正常登录的本人误判
					if r.loginOK > 0 && ((!isLikelyBrowserUA(r.ua) && r.loginFails >= 8) || (r.loginFails >= 12 && r.loginFails > r.loginOK*2)) {
						acc.suspiciousWinIPs = append(acc.suspiciousWinIPs, r.ip)
					}
				}
			}
			rowsErr := rows.Err()
			rows.Close()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query audit_logs auth rows", "err", rowsErr)
				}
			} else {
				// 1) 真实站内账号遭撞库：按目标账号聚合并标明站内用户 ID / 角色 / 是否撞破
				var nonExistTotalFails int64
				nonExistIPFails := map[string]int64{}
				nonExistAccFails := map[string]int64{}
				nonExistUAs := map[string]struct{}{}
				var nonExistLastSeen time.Time
				nonExistPath := "/api/v1/auth/login"

				realAccs := make([]*accountAgg, 0, len(byAccount))
				for _, acc := range byAccount {
					if acc.userID > 0 {
						realAccs = append(realAccs, acc)
					} else {
						nonExistTotalFails += acc.totalFails
						nonExistAccFails[acc.email] += acc.totalFails
						for ip, c := range acc.ipFails {
							nonExistIPFails[ip] += c
						}
						for ua := range acc.uas {
							nonExistUAs[ua] = struct{}{}
						}
						if acc.lastFail.After(nonExistLastSeen) {
							nonExistLastSeen = acc.lastFail
						}
						if acc.samplePath != "" {
							nonExistPath = acc.samplePath
						}
					}
				}
				sort.Slice(realAccs, func(i, j int) bool {
					if (realAccs[i].role == "admin") != (realAccs[j].role == "admin") {
						return realAccs[i].role == "admin"
					}
					return realAccs[i].totalFails > realAccs[j].totalFails
				})

				for _, acc := range realAccs {
					isAdmin := acc.role == "admin"
					isInactive := isUserAccountInactive(acc.status, acc.deleted)
					statusLabel := userAccountStatusLabel(acc.status, acc.deleted)
					// 跳过普通活跃用户浏览器偶发输错密码后多次正常登录的情况（如自动填表/切代理反复登录）
					if !isAdmin && !isInactive && !acc.hasNonBrowserUA && len(acc.suspiciousWinIPs) == 0 && (acc.totalOK >= 2 || (acc.totalFails < 15 && len(acc.ipFails) <= 1)) {
						continue
					}
					realThresh := int64(10)
					if isAdmin {
						realThresh = 5
					}
					if acc.totalFails < realThresh {
						continue
					}

					topIPs, rawIPs := formatTopCountEntries(acc.ipFails, 6)
					uaList := sortedMapKeys(acc.uas, 4)
					uaSummary := strings.Join(uaList, "、")
					if uaSummary == "" {
						uaSummary = "未知客户端"
					}
					roleText := acc.role
					if roleText == "" {
						roleText = "user"
					}
					suspectedCompromised := len(acc.suspiciousWinIPs) > 0
					sev := SeverityWarning
					if isInactive && !isAdmin {
						sev = SeverityInfo
					} else if suspectedCompromised || (isAdmin && (acc.totalOK > 0 || acc.totalFails >= 15)) {
						sev = SeverityCritical
					} else if isAdmin || acc.totalFails >= 20 || len(acc.ipFails) >= 3 || acc.hasNonBrowserUA {
						sev = SeverityHigh
					}

					titlePrefix := "真实账号登录撞库"
					if isAdmin {
						titlePrefix = "真实管理员账号撞库"
					} else if isInactive {
						titlePrefix = "已禁用账号登录异常"
						if acc.deleted {
							titlePrefix = "已删除账号登录异常"
						}
					}
					statusSuffix := ""
					if statusLabel != "" {
						statusSuffix = " · " + statusLabel
					}
					title := fmt.Sprintf("%s：%s（#%d · %s%s）", titlePrefix, acc.email, acc.userID, roleText, statusSuffix)
					if isInactive && !isAdmin {
						title += fmt.Sprintf("【%s】", statusLabel)
					} else if suspectedCompromised {
						title += "【疑似已撞破】"
					}
					targetTag := fmt.Sprintf("%s (用户 #%d · %s%s · 失败 %d / 成功 %d)", acc.email, acc.userID, roleText, statusSuffix, acc.totalFails, acc.totalOK)
					denySnippet := buildNginxDenySnippet(rawIPs)
					summary := fmt.Sprintf(
						"共 %d 个来源 IP 对 %s 发起 %d 次失败登录（同期成功 %d 次，活跃 %d 分钟）；目标为本站账号 #%d（%s%s）；主要客户端：%s。",
						len(acc.ipFails), acc.samplePath, acc.totalFails, acc.totalOK, acc.activeMins, acc.userID, roleText, statusSuffix, uaSummary,
					)
					plainExplain := fmt.Sprintf("攻击目标 %s 是本站%s账号（User #%d）。", acc.email, roleText, acc.userID)
					if isInactive {
						if suspectedCompromised {
							plainExplain += fmt.Sprintf("该账号当前已处于「%s」状态（无法继续登录）；历史上同 IP（%s）曾在多次失败后出现 200 成功登录，已自动降级为提示留档。", statusLabel, strings.Join(acc.suspiciousWinIPs, ", "))
						} else {
							plainExplain += fmt.Sprintf("该账号当前已处于「%s」状态，无法被继续登录，已自动降级为提示留档。", statusLabel)
						}
					} else if suspectedCompromised {
						plainExplain += fmt.Sprintf("同一来源 IP（%s）在多次密码失败后出现 200 登录成功，存在极高撞破风险！", strings.Join(acc.suspiciousWinIPs, ", "))
					} else {
						plainExplain += "暂未观测到攻击 IP 撞破成功，但目标账号已暴露在撞库名单中。"
					}
					actionGuide := fmt.Sprintf("立即核查用户 #%d（%s）的近期登录记录与余额/Key 变动，强制改密并开启 2FA；封禁来源：%s", acc.userID, acc.email, denySnippet)
					if isInactive {
						actionGuide = fmt.Sprintf("账号 #%d 已%s；如尚未拉黑来源 IP，可按需封禁以防换号再试：%s", acc.userID, statusLabel, denySnippet)
					}
					appendAlert(ThreatAlert{
						Fingerprint:      "sub2_auth_real_account:" + acc.email,
						Category:         CategoryBruteForce,
						Severity:         sev,
						Title:            title,
						Summary:          summary,
						PlainExplain:     plainExplain,
						ActionGuide:      actionGuide,
						Target:           acc.email,
						TargetAccounts:   []string{targetTag},
						SourceIPs:        topIPs,
						SamplePath:       acc.samplePath,
						SampleUserAgent:  uaSummary,
						NginxDenySnippet: denySnippet,
						MetricValue:      float64(acc.totalFails),
						Threshold:        float64(realThresh),
						LastSeenAt:       acc.lastFail,
					})
				}

				// 2) 不存在的默认/字典账号盲扫（如 admin@sub2api.local / admin@example.com）：全部聚合成 1 张清晰总览卡，绝不逐 IP 刷屏
				if nonExistTotalFails >= 20 {
					topAccs, rawAccs := formatTopCountEntries(nonExistAccFails, 6)
					targetTags := make([]string, 0, len(topAccs))
					for idx, accName := range rawAccs {
						if idx >= 6 {
							break
						}
						targetTags = append(targetTags, fmt.Sprintf("%s (不存在 ×%d)", accName, nonExistAccFails[accName]))
					}
					topIPs, rawIPs := formatTopCountEntries(nonExistIPFails, 6)
					uaList := sortedMapKeys(nonExistUAs, 4)
					uaSummary := strings.Join(uaList, "、")
					if uaSummary == "" {
						uaSummary = "未知客户端"
					}
					denySnippet := buildNginxDenySnippet(rawIPs)
					leadEmail := "默认邮箱"
					if len(rawAccs) > 0 {
						leadEmail = rawAccs[0]
					}
					sev := SeverityInfo
					activeNow := !nonExistLastSeen.IsZero() && now.Sub(nonExistLastSeen) <= 2*time.Hour
					if activeNow && nonExistTotalFails >= 100 {
						sev = SeverityWarning
					}
					statusNote := ""
					if !activeNow && dur > 2*time.Hour {
						statusNote = "（已平息超 2 小时）"
					}
					title := fmt.Sprintf("不存在账号撞库盲扫（%s 等 %d 个目标 · %d 个来源 IP）", leadEmail, len(nonExistAccFails), len(nonExistIPFails))
					summary := fmt.Sprintf(
						"%s内共 %d 个来源 IP 对 %s 发起 %d 次失败登录，所撞账号均不存在于本站（成功 0 次）%s；Top 目标：%s；客户端：%s。",
						resp.WindowLabel, len(nonExistIPFails), nonExistPath, nonExistTotalFails, statusNote,
						strings.Join(topAccs[:minInt(len(topAccs), 3)], "、"), uaSummary,
					)
					appendAlert(ThreatAlert{
						Fingerprint:      "sub2_auth_nonexistent_spray",
						Category:         CategoryBruteForce,
						Severity:         sev,
						Title:            title,
						Summary:          summary,
						PlainExplain:     "公网自动化脚本正在盲猜默认管理员/常见邮箱字典（如 admin@sub2api.local），这些账号在本站均不存在，实际不可能撞破登录，无真实入侵风险；已聚合展示避免逐 IP 刷屏。",
						ActionGuide:      fmt.Sprintf("无需恐慌；如需减少日志开销，可在 Nginx/Cloudflare 封禁主要来源网段：%s（完整 IP 见「可疑攻击 IP 榜」）。", denySnippet),
						Target:           leadEmail,
						TargetAccounts:   targetTags,
						SourceIPs:        topIPs,
						SamplePath:       nonExistPath,
						SampleUserAgent:  uaSummary,
						NginxDenySnippet: denySnippet,
						MetricValue:      float64(nonExistTotalFails),
						Threshold:        20,
						LastSeenAt:       nonExistLastSeen,
					})
				}

				// 3) 写入可疑 IP 榜（每 IP 带精确撞击账号、真实命中数、路径与客户端 UA）& 检测令牌刷新洪水
				refreshFloodThresh := scaleThresholdInt(policy.BruteForce401Threshold*4, dur)
				ipList := make([]*ipAuthAgg, 0, len(byIP))
				for _, ipSt := range byIP {
					ipList = append(ipList, ipSt)
				}
				sort.Slice(ipList, func(i, j int) bool {
					if len(ipList[i].matchedUsers) != len(ipList[j].matchedUsers) {
						return len(ipList[i].matchedUsers) > len(ipList[j].matchedUsers)
					}
					return ipList[i].loginFails > ipList[j].loginFails
				})

				for _, ipSt := range ipList {
					refreshAvgPerMin := float64(ipSt.refreshFails)
					if ipSt.refreshActiveMins > 0 {
						refreshAvgPerMin = float64(ipSt.refreshFails) / float64(ipSt.refreshActiveMins)
					}
					isRefreshFlood := ipSt.refreshFails >= refreshFloodThresh && refreshAvgPerMin >= 10
					hitsReal := len(ipSt.matchedUsers) > 0
					isNotableRealIP := hitsReal && ((!isLikelyBrowserUA(ipSt.sampleUA) && ipSt.loginFails >= 5) || (ipSt.loginFails >= 12 && ipSt.loginFails > ipSt.loginOK*2) || (ipSt.loginFails >= 8 && ipSt.loginOK == 0))
					isNotableSprayIP := !hitsReal && ipSt.loginFails >= 15
					if !isRefreshFlood && !isNotableRealIP && !isNotableSprayIP {
						continue
					}

					// 为每个 IP 生成清晰的目标账号摘要（最多 5 个）
					sort.Slice(ipSt.targetDetails, func(i, j int) bool {
						if (ipSt.targetDetails[i].userID > 0) != (ipSt.targetDetails[j].userID > 0) {
							return ipSt.targetDetails[i].userID > 0
						}
						return ipSt.targetDetails[i].loginFails > ipSt.targetDetails[j].loginFails
					})
					accTags := make([]string, 0, minInt(len(ipSt.targetDetails), 5))
					for idx, td := range ipSt.targetDetails {
						if idx >= 5 {
							break
						}
						em := td.email
						if em == "" {
							em = "(空邮箱)"
						}
						if td.userID > 0 {
							roleTag := td.role
							if roleTag == "" {
								roleTag = "user"
							}
							stTag := userAccountStatusLabel(td.status, td.deleted)
							if stTag != "" {
								roleTag += "·" + stTag
							}
							if td.loginOK > 0 {
								accTags = append(accTags, fmt.Sprintf("%s (#%d·%s 败%d/成%d)", em, td.userID, roleTag, td.loginFails, td.loginOK))
							} else {
								accTags = append(accTags, fmt.Sprintf("%s (#%d·%s ×%d)", em, td.userID, roleTag, td.loginFails))
							}
						} else {
							accTags = append(accTags, fmt.Sprintf("%s (不存在 ×%d)", em, td.loginFails))
						}
					}

					item := getIP(ipSt.ip)
					if item != nil {
						if isNotableRealIP || isNotableSprayIP {
							item.Auth401Hits += ipSt.loginFails
							item.LoginSuccessHits += ipSt.loginOK
							item.MatchedUserCount += int64(len(ipSt.matchedUsers))
							item.DisabledTargetCount += int64(len(ipSt.disabledUsers))
							item.TargetAccounts = mergeUniqueStrings(item.TargetAccounts, accTags)
							if ipSt.activeMins > item.ActiveMinutes {
								item.ActiveMinutes = ipSt.activeMins
							}
							if item.SamplePath == "" {
								item.SamplePath = ipSt.samplePath
							}
							if item.SampleUserAgent == "" {
								item.SampleUserAgent = shortUALabel(ipSt.sampleUA)
							}
							if hitsReal {
								addIPReason(item, fmt.Sprintf("撞击站内真实账号 %d 个（失败 %d 次）", len(ipSt.matchedUsers), ipSt.loginFails))
							} else {
								addIPReason(item, fmt.Sprintf("盲扫不存在账号 %d 次 (%s)", ipSt.loginFails, shortUALabel(ipSt.sampleUA)))
							}
						}
						if isRefreshFlood {
							item.Auth401Hits += ipSt.refreshFails
							addIPReason(item, fmt.Sprintf("令牌刷新接口高频失败 %d 次（均值 %.1f 次/分）", ipSt.refreshFails, refreshAvgPerMin))
						}
						if ipSt.lastFail.After(item.LastSeenAt) {
							item.LastSeenAt = ipSt.lastFail
						}
					}

					if isRefreshFlood {
						appendAlert(ThreatAlert{
							Fingerprint:      "sub2_refresh_flood:" + ipSt.ip,
							Category:         CategoryBruteForce,
							Severity:         SeverityWarning,
							Title:            fmt.Sprintf("令牌刷新接口异常洪水 (%s)", ipSt.ip),
							Summary:          fmt.Sprintf("IP %s 触发 auth.token.refresh 失败 %d 次（均值 %.1f 次/分，阈值 %d）。", ipSt.ip, ipSt.refreshFails, refreshAvgPerMin, refreshFloodThresh),
							PlainExplain:     "某客户端或脚本卡死在高频死循环刷新失效令牌，可能消耗认证入口资源。",
							ActionGuide:      fmt.Sprintf("如非已知客户端异常，建议临时限流或封禁 %s。", ipSt.ip),
							Target:           ipSt.ip,
							SourceIPs:        []string{fmt.Sprintf("%s (×%d)", ipSt.ip, ipSt.refreshFails)},
							SamplePath:       "/api/v1/auth/refresh",
							SampleUserAgent:  shortUALabel(ipSt.sampleUA),
							NginxDenySnippet: fmt.Sprintf("deny %s;", ipSt.ip),
							MetricValue:      float64(ipSt.refreshFails),
							Threshold:        float64(refreshFloodThresh),
							LastSeenAt:       ipSt.lastFail,
						})
					}
				}
			}
		}
		cancel()

		// 最近后台高危管理操作
		qCtx2, cancel2 := context.WithTimeout(ctx, qTimeout)
		arows, err2 := db.QueryContext(qCtx2, `
			SELECT COALESCE(actor_email, ''), COALESCE(action, ''), COALESCE(path, ''),
			       COALESCE(client_ip, ''), COALESCE(status_code, 0), created_at
			FROM audit_logs
			WHERE created_at >= $1
			  AND (action LIKE 'admin.%' OR action = 'keys.delete')
			ORDER BY created_at DESC
			LIMIT 25`, since)
		if err2 == nil {
			var deleteCount int64
			for arows.Next() {
				var actor, action, path, ip string
				var code int
				var created time.Time
				if err := arows.Scan(&actor, &action, &path, &ip, &code, &created); err != nil {
					continue
				}
				if action == "keys.delete" {
					deleteCount++
				}
				resp.AdminAudits = append(resp.AdminAudits, AdminAuditItem{
					ActorMasked: maskEmail(actor),
					Action:      action,
					Path:        path,
					ClientIP:    ip,
					StatusCode:  code,
					PlainLabel:  explainAuditAction(action),
					CreatedAt:   created,
				})
			}
			arowsErr := arows.Err()
			arows.Close()
			if arowsErr != nil {
				if e.log != nil {
					e.log.Warn("query audit_logs admin rows", "err", arowsErr)
				}
			} else if deleteCount >= 20 && dur <= 24*time.Hour {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_mass_key_delete",
					Category:     CategoryAdminAudit,
					Severity:     SeverityWarning,
					Title:        fmt.Sprintf("窗口内高频删除 API Key (%d 次)", deleteCount),
					Summary:      "短时间内发生大量 keys.delete 动作，需核对是否为脚本自动化操作或账号被盗删 Key。",
					PlainExplain: "正常个人用户很少一小时删几十个 Key；如果数量暴增，可能是有人盗号清理现场或客户端故障。",
					ActionGuide:  "在下方「后台高危审计」确认操作人与来源 IP 是否可信。",
					Target:       "keys.delete",
					MetricValue:  float64(deleteCount),
					Threshold:    20,
					LastSeenAt:   now,
				})
			}
		}
		cancel2()
	}

	// D. 恶意注册与批量小号注册 (users)
	if has["users"] {
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, `
			SELECT COALESCE(email, ''), created_at
			FROM users
			WHERE created_at >= $1 AND deleted_at IS NULL
			ORDER BY created_at DESC
			LIMIT 500`, since)
		if err == nil {
			domainGroups := map[string][]struct {
				masked string
				at     time.Time
			}{}
			prefixGroups := map[string][]struct {
				masked string
				at     time.Time
			}{}
			var totalNew int64
			for rows.Next() {
				var email string
				var created time.Time
				if err := rows.Scan(&email, &created); err != nil {
					continue
				}
				totalNew++
				parts := strings.Split(strings.ToLower(strings.TrimSpace(email)), "@")
				if len(parts) != 2 {
					continue
				}
				local, domain := parts[0], parts[1]
				masked := maskEmail(email)
				domainGroups[domain] = append(domainGroups[domain], struct {
					masked string
					at     time.Time
				}{masked: masked, at: created})
				prefix := normalizeRegistrationPrefix(local)
				if len(prefix) >= 4 {
					prefixGroups[prefix] = append(prefixGroups[prefix], struct {
						masked string
						at     time.Time
					}{masked: masked, at: created})
				}
			}
			rowsErr := rows.Err()
			rows.Close()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query users registration rows", "err", rowsErr)
				}
			} else {
				commonDomainThresh := policy.BulkRegisterDomainThreshold * 2
				customDomainThresh := policy.BulkRegisterDomainThreshold
				prefixThresh := policy.BulkRegisterPrefixThreshold
				switch {
				case dur > 7*24*time.Hour:
					commonDomainThresh = maxInt64(commonDomainThresh*20, 200)
					customDomainThresh = maxInt64(customDomainThresh*5, 25)
					prefixThresh = maxInt64(prefixThresh*3, 12)
				case dur > 24*time.Hour:
					commonDomainThresh = maxInt64(commonDomainThresh*8, 80)
					customDomainThresh = maxInt64(customDomainThresh*3, 15)
					prefixThresh = maxInt64(prefixThresh*2, 8)
				case dur > 6*time.Hour:
					commonDomainThresh = maxInt64(commonDomainThresh*3, 30)
					customDomainThresh = maxInt64(customDomainThresh+3, 8)
					prefixThresh = maxInt64(prefixThresh+2, 6)
				}
				for domain, members := range domainGroups {
					effectiveThresh := customDomainThresh
					if isCommonMailProvider(domain) {
						effectiveThresh = commonDomainThresh
					}
					if int64(len(members)) < effectiveThresh {
						continue
					}
					samples := make([]string, 0, 4)
					for i := 0; i < len(members) && i < 4; i++ {
						samples = append(samples, members[i].masked)
					}
					latest := members[0].at
					resp.BulkRegistrations = append(resp.BulkRegistrations, BulkRegisterCluster{
						ClusterType:  "domain",
						Pattern:      "@" + domain,
						AccountCount: int64(len(members)),
						SampleEmails: samples,
						PlainExplain: fmt.Sprintf("同一邮箱域名 @%s 在%s内集中注册了 %d 个新账号，极可能是脚本接码/自建域名批量薅注册赠金。", domain, resp.WindowLabel, len(members)),
						Severity:     SeverityHigh,
						LatestAt:     latest,
					})
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_bulk_reg_domain:" + domain,
						Category:     CategoryBulkRegister,
						Severity:     SeverityHigh,
						Title:        fmt.Sprintf("疑似同域批量注册薅羊毛 (@%s · %d 个)", domain, len(members)),
						Summary:      fmt.Sprintf("域名 @%s 在 %s 内批量注册 %d 个新号（阈值 %d）。", domain, resp.WindowLabel, len(members), effectiveThresh),
						PlainExplain: "黑产喜欢自己解析一个域名生成无限个别名邮箱（xxx@abc.xyz），写脚本批量注册领免费试用额度。",
						ActionGuide:  "在 Sub2API 开启注册邮箱白名单或人机验证（Turnstile），并核查这批账号的赠金余额。",
						Target:       "@" + domain,
						MetricValue:  float64(len(members)),
						Threshold:    float64(effectiveThresh),
						LastSeenAt:   latest,
					})
				}

				for prefix, members := range prefixGroups {
					if int64(len(members)) < prefixThresh {
						continue
					}
					samples := make([]string, 0, 4)
					for i := 0; i < len(members) && i < 4; i++ {
						samples = append(samples, members[i].masked)
					}
					latest := members[0].at
					resp.BulkRegistrations = append(resp.BulkRegistrations, BulkRegisterCluster{
						ClusterType:  "prefix",
						Pattern:      prefix + "*",
						AccountCount: int64(len(members)),
						SampleEmails: samples,
						PlainExplain: fmt.Sprintf("发现高度相似前缀 %s*** 批量注册了 %d 个小号（典型机器递增编号注册特征）。", prefix, len(members)),
						Severity:     SeverityHigh,
						LatestAt:     latest,
					})
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_bulk_reg_prefix:" + prefix,
						Category:     CategoryBulkRegister,
						Severity:     SeverityHigh,
						Title:        fmt.Sprintf("发现递增前缀批量注册小号 (%s* · %d 个)", prefix, len(members)),
						Summary:      fmt.Sprintf("同规律前缀账号在 %s 内新增 %d 个（阈值 %d），疑似自动注册机。", resp.WindowLabel, len(members), prefixThresh),
						PlainExplain: "例如 bot001@、bot002@、bot003@... 这种规律性非常强的邮箱，几乎百分之百是自动注册机在刷号。",
						ActionGuide:  "立即在 Sub2API 注册设置中开启 Cloudflare Turnstile 验证码与同 IP 注册频率限制。",
						Target:       prefix + "*",
						MetricValue:  float64(len(members)),
						Threshold:    float64(prefixThresh),
						LastSeenAt:   latest,
					})
				}
			}
			_ = totalNew
		}
		cancel()
	}

	// E. 资金异常变动：手动加款 / 大额兑换码 / 单用户异常消耗
	if has["redeem_codes"] {
		poCols := map[string]bool{}
		if has["payment_orders"] {
			poCols = sub2TableColumns(ctx, db, "payment_orders", []string{"recharge_code", "user_id", "amount", "bonus_amount", "status"})
		}
		hasOrderCrossCheck := poCols["recharge_code"] && poCols["user_id"] && poCols["amount"] && poCols["status"]
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, buildRedeemAnomalyQuery(hasOrderCrossCheck, poCols["bonus_amount"]), since, policy.HighValueRedeemUSDThreshold)
		if err == nil {
			var adminAdjustCount int64
			var adminAdjustTotal float64
			for rows.Next() {
				var id, usedBy int64
				var code, rtype, status, notes string
				var val float64
				var at time.Time
				if err := rows.Scan(&id, &code, &rtype, &val, &status, &usedBy, &at, &notes); err != nil {
					continue
				}
				if rtype == "admin_balance" {
					adminAdjustCount++
					adminAdjustTotal += val
				}
				kind, sev, explain := classifyRedeemAnomaly(id, code, rtype, val, policy.HighValueRedeemUSDThreshold, hasOrderCrossCheck)
				resp.FundAnomalies = append(resp.FundAnomalies, FundAnomalyItem{
					Source:       "sub2api_redeem",
					Kind:         kind,
					Subject:      fmt.Sprintf("Redeem #%d (User #%d)", id, usedBy),
					AmountUSD:    val,
					Detail:       fmt.Sprintf("类型=%s 状态=%s 备注=%s", rtype, status, truncateRunes(notes, 48)),
					PlainExplain: explain,
					Severity:     sev,
					OccurredAt:   at,
				})
			}
			rowsErr := rows.Err()
			rows.Close()
			adminCountThresh := int64(20)
			switch {
			case dur <= 15*time.Minute:
				adminCountThresh = 3
			case dur <= time.Hour:
				adminCountThresh = 5
			case dur <= 6*time.Hour:
				adminCountThresh = 12
			case dur <= 24*time.Hour:
				adminCountThresh = 20
			case dur <= 7*24*time.Hour:
				adminCountThresh = 40
			default:
				adminCountThresh = 80
			}
			adminTotalThresh := scaleThresholdFloat(policy.HighValueRedeemUSDThreshold*5, dur)
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query redeem_codes rows", "err", rowsErr)
				}
			} else if adminAdjustCount >= adminCountThresh || adminAdjustTotal >= adminTotalThresh {
				sev := SeverityWarning
				if adminAdjustTotal >= adminTotalThresh*2 || adminAdjustCount >= adminCountThresh*2 {
					sev = SeverityHigh
				}
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_admin_balance_surge",
					Category:     CategoryFundAnomaly,
					Severity:     sev,
					Title:        fmt.Sprintf("窗口内高频/大额后台人工调账 (%d 笔 · 合计 $%.2f)", adminAdjustCount, adminAdjustTotal),
					Summary:      fmt.Sprintf("%s内存在 %d 笔 admin_balance 人工余额变动（合计 $%.2f，告警线 $%.0f）。", resp.WindowLabel, adminAdjustCount, adminAdjustTotal, adminTotalThresh),
					PlainExplain: "人工给用户加减余额是不经过支付网关直接发钱的高敏动作，需要确认是否为站长本人操作。",
					ActionGuide:  "核对「资金与支付异动」页签与 Sub2API 后台「用户管理 -> 余额记录」，如有非本人调账立即修改管理员密码。",
					Target:       "admin_balance",
					MetricValue:  adminAdjustTotal,
					Threshold:    adminTotalThresh,
					LastSeenAt:   now,
				})
			}
		}
		cancel()
	}

	// F. 支付回调与订单异常 (payment_orders & payment_audit_logs)
	if has["payment_orders"] {
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, `
			SELECT id, COALESCE(order_type, ''), COALESCE(payment_type, ''), COALESCE(status, ''),
			       COALESCE(amount, 0), COALESCE(refund_amount, 0), COALESCE(force_refund, false),
			       COALESCE(client_ip, ''), COALESCE(user_email, ''), COALESCE(failed_reason, ''), created_at
			FROM payment_orders
			WHERE created_at >= $1
			  AND (status = 'FAILED' OR refund_amount > 0 OR force_refund = true OR amount >= $2)
			ORDER BY created_at DESC
			LIMIT 25`, since, policy.LargePaymentUSDThreshold)
		if err == nil {
			var failedCount int64
			for rows.Next() {
				var id int64
				var oType, pType, status, ip, email, failReason string
				var amt, refund float64
				var forceRefund bool
				var created time.Time
				if err := rows.Scan(&id, &oType, &pType, &status, &amt, &refund, &forceRefund, &ip, &email, &failReason, &created); err != nil {
					continue
				}
				sev := SeverityWarning
				kind := "large_order"
				explain := fmt.Sprintf("检测到单笔大额订单 #%d（$%.2f），建议确认资金正常到账且无刷单欺诈。", id, amt)
				if status == "FAILED" {
					failedCount++
					kind = "callback_failed"
					sev = SeverityHigh
					explain = "支付网关或回调验证失败（常见原因：支付密钥配置错、回调验签未通过、网络超时或伪造假回调请求）。"
				} else if forceRefund || refund > 0 {
					kind = "order_refund"
					sev = SeverityHigh
					explain = fmt.Sprintf("发生订单退款或强制退款 ($%.2f)，需确认支付通道是否真的完成原路退回且未重复扣款。", refund)
				}
				resp.PaymentAnomalies = append(resp.PaymentAnomalies, PaymentAnomalyItem{
					OrderID:      id,
					Kind:         kind,
					Status:       status,
					PaymentType:  pType,
					ClientIP:     ip,
					UserMasked:   maskEmail(email),
					Amount:       amt,
					RefundAmount: refund,
					Detail:       truncateRunes(strings.TrimSpace(failReason), 80),
					PlainExplain: explain,
					Severity:     sev,
					OccurredAt:   created,
				})
			}
			rowsErr := rows.Err()
			rows.Close()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query payment_orders anomaly rows", "err", rowsErr)
				}
			} else if failedCount > 0 {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_payment_failed",
					Category:     CategoryPaymentAnomaly,
					Severity:     SeverityHigh,
					Title:        fmt.Sprintf("检测到 %d 笔支付回调/下单失败订单 (FAILED)", failedCount),
					Summary:      fmt.Sprintf("%s内共有 %d 笔支付订单处于 FAILED 状态，可能影响用户充值体验或存在异常回调。", resp.WindowLabel, failedCount),
					PlainExplain: "用户付了钱但系统没收到合法回调，或有人故意发假回调探测支付接口。",
					ActionGuide:  "去下方「资金与支付异动」查看具体订单号和 failed_reason，排查 AlimPay/Stripe/易支付异步通知地址是否通畅、签名密钥是否一致。",
					Target:       "payment_orders",
					MetricValue:  float64(failedCount),
					Threshold:    1,
					LastSeenAt:   now,
				})
			}
		}
		cancel()

		// 同 IP 恶意取消/超时刷单检测
		cancelBurstThresh := scaleThresholdInt(policy.PaymentCancelBurstThreshold, dur)
		if cancelBurstThresh < policy.PaymentCancelBurstThreshold {
			cancelBurstThresh = policy.PaymentCancelBurstThreshold
		}
		qCtx2, cancel2 := context.WithTimeout(ctx, qTimeout)
		crows, err2 := db.QueryContext(qCtx2, `
			SELECT COALESCE(client_ip, ''), COUNT(*)::bigint, MAX(created_at)
			FROM payment_orders
			WHERE created_at >= $1
			  AND status IN ('CANCELLED', 'EXPIRED')
			  AND COALESCE(client_ip, '') <> ''
			GROUP BY 1
			HAVING COUNT(*) >= $2
			ORDER BY 2 DESC
			LIMIT 15`, since, cancelBurstThresh)
		if err2 == nil {
			for crows.Next() {
				var ip string
				var cnt int64
				var latest time.Time
				if err := crows.Scan(&ip, &cnt, &latest); err != nil {
					continue
				}
				if isTrustedIP != nil && isTrustedIP(ip) {
					continue
				}
				item := getIP(ip)
				addIPReason(item, fmt.Sprintf("高频创建未支付/取消订单 (%d 笔)", cnt))
				resp.PaymentAnomalies = append(resp.PaymentAnomalies, PaymentAnomalyItem{
					Kind:         "cancel_burst",
					Status:       "CANCELLED/EXPIRED",
					ClientIP:     ip,
					Detail:       fmt.Sprintf("同一 IP 创建 %d 笔未完成订单", cnt),
					PlainExplain: "有人在反复拉起支付二维码又不付款，用来占满支付网关限流额度或恶意扫单。",
					Severity:     SeverityWarning,
					OccurredAt:   latest,
				})
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_payment_cancel_burst:" + ip,
					Category:     CategoryPaymentAnomaly,
					Severity:     SeverityWarning,
					Title:        fmt.Sprintf("同 IP 高频拉起支付未付款/取消 (%s · %d 笔)", ip, cnt),
					Summary:      fmt.Sprintf("IP %s 在 %s 内产生 %d 笔 CANCELLED/EXPIRED 订单。", ip, resp.WindowLabel, cnt),
					PlainExplain: "常见于脚本恶意占用支付二维码通道额度或试图寻找支付并发漏洞。",
					ActionGuide:  fmt.Sprintf("核查该 IP 用户行为，必要时在 Nginx 限流或封禁 %s。", ip),
					Target:       ip,
					MetricValue:  float64(cnt),
					Threshold:    float64(policy.PaymentCancelBurstThreshold),
					LastSeenAt:   latest,
				})
			}
			if crowsErr := crows.Err(); crowsErr != nil && e.log != nil {
				e.log.Warn("query payment_orders cancel burst rows", "err", crowsErr)
			}
			crows.Close()
		}
		cancel2()
	}

	// G. API Key 多 IP 并发盗刷 & 单用户高额消耗 (usage_logs)
	// 注：正常付费用户的纯放行调用不再无条件打入「可疑攻击 IP 榜」
	if has["usage_logs"] {
		// 1. Key 多 IP 盗刷：过滤 Cloudflare 边缘代理网段与白名单 IP，按 /24(/48) 独立网段评估真实泄漏风险
		effectiveKeyThresh := policy.KeyMultiIPThreshold
		switch {
		case dur > 7*24*time.Hour:
			effectiveKeyThresh = policy.KeyMultiIPThreshold * 6
		case dur > 24*time.Hour:
			effectiveKeyThresh = policy.KeyMultiIPThreshold * 4
		case dur > time.Hour:
			effectiveKeyThresh = policy.KeyMultiIPThreshold * 2
		}
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, `
			WITH cand AS (
				SELECT api_key_id, user_id
				FROM usage_logs
				WHERE created_at >= $1 AND api_key_id > 0 AND COALESCE(ip_address, '') <> ''
				GROUP BY api_key_id, user_id
				HAVING COUNT(DISTINCT ip_address) >= $2
				   AND COUNT(*) >= $3
				ORDER BY COUNT(DISTINCT ip_address) DESC
				LIMIT 25
			)
			SELECT u.api_key_id, u.user_id, u.ip_address,
			       COUNT(*)::bigint AS reqs,
			       COALESCE(SUM(u.actual_cost), 0) AS cost_usd,
			       MAX(u.created_at) AS latest
			FROM usage_logs u
			JOIN cand c ON c.api_key_id = u.api_key_id AND c.user_id = u.user_id
			WHERE u.created_at >= $1 AND COALESCE(u.ip_address, '') <> ''
			GROUP BY u.api_key_id, u.user_id, u.ip_address`, since, effectiveKeyThresh, effectiveKeyThresh*4)
		if err == nil {
			type keyIPAgg struct {
				keyID   int64
				userID  int64
				subnets map[string]struct{}
				reqs    int64
				costUSD float64
				latest  time.Time
			}
			perKey := map[int64]*keyIPAgg{}
			for rows.Next() {
				var keyID, userID, reqs int64
				var ip string
				var costUSD float64
				var latest time.Time
				if err := rows.Scan(&keyID, &userID, &ip, &reqs, &costUSD, &latest); err != nil {
					continue
				}
				if (isTrustedIP != nil && isTrustedIP(ip)) || IsCloudflareEdgeIP(ip) {
					continue
				}
				agg := perKey[keyID]
				if agg == nil {
					agg = &keyIPAgg{keyID: keyID, userID: userID, subnets: map[string]struct{}{}}
					perKey[keyID] = agg
				}
				agg.subnets[ipSubnetKey(ip)] = struct{}{}
				agg.reqs += reqs
				agg.costUSD += costUSD
				if latest.After(agg.latest) {
					agg.latest = latest
				}
			}
			rowsErr := rows.Err()
			rows.Close()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query usage_logs key multi-ip rows", "err", rowsErr)
				}
			} else {
				sortedKeys := make([]*keyIPAgg, 0, len(perKey))
				keyUserIDs := make([]int64, 0, len(perKey))
				keyIDs := make([]int64, 0, len(perKey))
				for _, agg := range perKey {
					sortedKeys = append(sortedKeys, agg)
					keyUserIDs = append(keyUserIDs, agg.userID)
					keyIDs = append(keyIDs, agg.keyID)
				}
				userEmails := map[int64]string{}
				if has["users"] && len(keyUserIDs) > 0 {
					userEmails = fetchUserEmailMap(ctx, db, qTimeout, keyUserIDs)
				}
				keyNames := map[int64]string{}
				if has["api_keys"] && len(keyIDs) > 0 {
					keyNames = fetchAPIKeyNameMap(ctx, db, qTimeout, keyIDs)
				}
				sort.Slice(sortedKeys, func(i, j int) bool {
					if len(sortedKeys[i].subnets) != len(sortedKeys[j].subnets) {
						return len(sortedKeys[i].subnets) > len(sortedKeys[j].subnets)
					}
					return sortedKeys[i].costUSD > sortedKeys[j].costUSD
				})
				for _, agg := range sortedKeys {
					distinctSubnets := int64(len(agg.subnets))
					if distinctSubnets < effectiveKeyThresh || agg.reqs < effectiveKeyThresh*4 {
						continue
					}
					// 低额代理节点切换（例如 24h 内仅花几毛钱）不误报盗刷，除非网段离散度极高
					if agg.costUSD < 2.0 && distinctSubnets < effectiveKeyThresh*2 {
						continue
					}
					uEmail := userEmails[agg.userID]
					kName := keyNames[agg.keyID]
					ownerLabel := fmt.Sprintf("用户 #%d", agg.userID)
					if uEmail != "" {
						ownerLabel = fmt.Sprintf("%s (#%d)", uEmail, agg.userID)
					}
					keyLabel := fmt.Sprintf("Key #%d", agg.keyID)
					if kName != "" {
						keyLabel = fmt.Sprintf("Key #%d (%s)", agg.keyID, kName)
					}
					resp.KeyAbuses = append(resp.KeyAbuses, KeyAbuseItem{
						APIKeyID:      agg.keyID,
						APIKeyName:    kName,
						UserID:        agg.userID,
						UserEmail:     uEmail,
						DistinctIPs:   distinctSubnets,
						Requests:      agg.reqs,
						ActualCostUSD: agg.costUSD,
						PlainExplain:  fmt.Sprintf("%s 的 %s 在%s内跨越 %d 个独立非 CDN 网段（已自动排除 Cloudflare 边缘轮换 IP）并发调用 %d 次、消耗 $%.2f，疑似泄漏或多人共享。", ownerLabel, keyLabel, resp.WindowLabel, distinctSubnets, agg.reqs, agg.costUSD),
						LastSeenAt:    agg.latest,
					})
					sev := SeverityWarning
					if distinctSubnets >= effectiveKeyThresh*2 || agg.costUSD >= scaleThresholdFloat(policy.HighCostUserUSDThreshold, dur) {
						sev = SeverityHigh
					}
					appendAlert(ThreatAlert{
						Fingerprint:    fmt.Sprintf("sub2_key_multi_ip:%d", agg.keyID),
						Category:       CategoryKeyAbuse,
						Severity:       sev,
						Title:          fmt.Sprintf("API %s 疑似泄漏或多人并发盗刷 (%d 个独立网段)", keyLabel, distinctSubnets),
						Summary:        fmt.Sprintf("%s 的 %s 在 %s 内跨越 %d 个独立非 CDN 网段，消耗 $%.2f（%d 次）。", ownerLabel, keyLabel, resp.WindowLabel, distinctSubnets, agg.costUSD, agg.reqs),
						PlainExplain:   "已剔除 Cloudflare 边缘代理轮换 IP 并按 /24 网段归并，仍出现大量分散出口并发扣费，通常是 Key 泄漏或被转卖共享。",
						ActionGuide:    "在 Sub2API 用户管理找到该用户与对应 Key ID，配置 IP 白名单或通知客户立即重置密钥。",
						Target:         fmt.Sprintf("%s · %s", keyLabel, ownerLabel),
						TargetAccounts: []string{fmt.Sprintf("%s · %s", ownerLabel, keyLabel)},
						MetricValue:    float64(distinctSubnets),
						Threshold:      float64(effectiveKeyThresh),
						LastSeenAt:     agg.latest,
					})
				}
			}
		}
		cancel()

		// 2. 单用户高额消耗异常 (资金异动，按窗口缩比避免大客户日常正常消费刷屏)
		highSpendThresh := scaleThresholdFloat(policy.HighCostUserUSDThreshold, dur)
		qCtx2, cancel2 := context.WithTimeout(ctx, qTimeout)
		urows, err2 := db.QueryContext(qCtx2, `
			SELECT user_id, COUNT(*)::bigint, COALESCE(SUM(actual_cost), 0), MAX(created_at)
			FROM usage_logs
			WHERE created_at >= $1
			GROUP BY user_id
			HAVING COALESCE(SUM(actual_cost), 0) >= $2
			ORDER BY 3 DESC
			LIMIT 15`, since, highSpendThresh)
		if err2 == nil {
			type spendRow struct {
				uid     int64
				reqs    int64
				costUSD float64
				latest  time.Time
			}
			var spendRows []spendRow
			var spendUIDs []int64
			for urows.Next() {
				var r spendRow
				if err := urows.Scan(&r.uid, &r.reqs, &r.costUSD, &r.latest); err != nil {
					continue
				}
				spendRows = append(spendRows, r)
				spendUIDs = append(spendUIDs, r.uid)
			}
			urowsErr := urows.Err()
			urows.Close()
			if urowsErr != nil {
				if e.log != nil {
					e.log.Warn("query usage_logs high-spend rows", "err", urowsErr)
				}
			} else {
				spendEmails := map[int64]string{}
				if has["users"] && len(spendUIDs) > 0 {
					spendEmails = fetchUserEmailMap(ctx, db, qTimeout, spendUIDs)
				}
				for _, r := range spendRows {
					subj := fmt.Sprintf("User #%d", r.uid)
					if em := spendEmails[r.uid]; em != "" {
						subj = fmt.Sprintf("User #%d (%s)", r.uid, em)
					}
					resp.FundAnomalies = append(resp.FundAnomalies, FundAnomalyItem{
						Source:       "sub2api_usage",
						Kind:         "high_spend_user",
						Subject:      subj,
						AmountUSD:    r.costUSD,
						Detail:       fmt.Sprintf("%s内消耗 $%.2f（共 %d 次请求，窗口参考线 $%.0f）", resp.WindowLabel, r.costUSD, r.reqs, highSpendThresh),
						PlainExplain: "单一用户在当前窗口内消费显著高于常规水平。如果是正常大客户请忽略；如果是优惠号或 Key 被盗刷需及时止损。",
						Severity:     SeverityWarning,
						OccurredAt:   r.latest,
					})
				}
			}
		}
		cancel2()
	}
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

const sub2TableCacheTTL = 5 * time.Minute

type sub2TableCacheEntry struct {
	expiresAt time.Time
	tables    map[string]bool
}

var (
	sub2TableCacheMu sync.Mutex
	sub2TableCache   = map[*sql.DB]sub2TableCacheEntry{}
)

// ClearSub2TableCache drops cached Sub2API table existence entries for db
// (or all cached DB pools when db is nil).
func ClearSub2TableCache(db *sql.DB) {
	sub2TableCacheMu.Lock()
	defer sub2TableCacheMu.Unlock()
	if db == nil {
		clear(sub2TableCache)
		return
	}
	delete(sub2TableCache, db)
}

func resolveSub2Tables(ctx context.Context, db *sql.DB, names []string) map[string]bool {
	now := time.Now()
	sub2TableCacheMu.Lock()
	if entry, ok := sub2TableCache[db]; ok && now.Before(entry.expiresAt) {
		allPresent := true
		out := make(map[string]bool, len(names))
		for _, name := range names {
			val, exists := entry.tables[name]
			if !exists {
				allPresent = false
				break
			}
			out[name] = val
		}
		if allPresent {
			sub2TableCacheMu.Unlock()
			return out
		}
	}
	sub2TableCacheMu.Unlock()

	has, ok := batchQuerySub2Tables(ctx, db, names)
	if !ok {
		has = make(map[string]bool, len(names))
		for _, tbl := range names {
			has[tbl] = sub2TableExists(ctx, db, tbl)
		}
	}

	copied := make(map[string]bool, len(has))
	for k, v := range has {
		copied[k] = v
	}
	sub2TableCacheMu.Lock()
	for cachedDB, entry := range sub2TableCache {
		if !now.Before(entry.expiresAt) {
			delete(sub2TableCache, cachedDB)
		}
	}
	sub2TableCache[db] = sub2TableCacheEntry{
		expiresAt: now.Add(sub2TableCacheTTL),
		tables:    copied,
	}
	sub2TableCacheMu.Unlock()
	return has
}

func isPaymentFulfillmentRedeemCode(code, rtype string) bool {
	return rtype == "balance" && strings.HasPrefix(strings.TrimSpace(code), "PAY-")
}

func classifyRedeemAnomaly(id int64, code, rtype string, val, threshold float64, hasOrderCrossCheck bool) (kind, sev, explain string) {
	if rtype == "admin_balance" {
		sev = SeverityWarning
		if val >= threshold || val < 0 {
			sev = SeverityHigh
		}
		return "admin_balance_adjust", sev, "管理员人工调整用户余额（非在线支付自动入账）。若非你本人操作，说明管理账号存在越权或盗用风险！"
	}
	if hasOrderCrossCheck && isPaymentFulfillmentRedeemCode(code, rtype) {
		return "unmatched_payment_redeem", SeverityHigh, fmt.Sprintf("监测到在线充值入账码 #%d（PAY-*，面值 $%.2f），但未匹配到同用户的已支付/已完成订单或金额不符，请核实是否存在异常补单或伪造入账！", id, val)
	}
	sev = SeverityWarning
	if val >= threshold*3 {
		sev = SeverityHigh
	}
	return "high_value_redeem", sev, fmt.Sprintf("监测到高额兑换码 #%d 变动（面值 $%.2f），请核实确系运营发卡活动。", id, val)
}

func buildRedeemAnomalyQuery(hasOrderCrossCheck, hasBonusAmount bool) string {
	// Sub2API writes internal PAY-* balance rows into redeem_codes when an online payment order
	// completes. Those are normal online recharges (already monitored via payment_orders), not
	// manual/CDK redeem codes. Cross-check against payment_orders when available so an orphan or
	// tampered PAY-* row without a matching paid/completed order is still flagged.
	excludePayClause := `AND NOT (rc.type = 'balance' AND COALESCE(rc.code, '') LIKE 'PAY-%' AND COALESCE(rc.status, '') = 'used')`
	if hasOrderCrossCheck {
		maxAllowedExpr := "COALESCE(po.amount, 0)"
		if hasBonusAmount {
			maxAllowedExpr = "COALESCE(po.amount, 0) + COALESCE(po.bonus_amount, 0)"
		}
		excludePayClause = fmt.Sprintf(`AND NOT (
				rc.type = 'balance'
				AND COALESCE(rc.code, '') LIKE 'PAY-%%'
				AND COALESCE(rc.status, '') = 'used'
				AND rc.used_by IS NOT NULL
				AND rc.used_by > 0
				AND EXISTS (
					SELECT 1
					FROM payment_orders po
					WHERE po.user_id = rc.used_by
					  AND po.recharge_code = rc.code
					  AND UPPER(COALESCE(po.status, '')) IN ('COMPLETED', 'PAID', 'REFUNDED')
					  AND rc.value <= %s + 0.01
				)
			)`, maxAllowedExpr)
	}
	return fmt.Sprintf(`
			SELECT rc.id, COALESCE(rc.code, ''), COALESCE(rc.type, ''), COALESCE(rc.value, 0),
			       COALESCE(rc.status, ''), COALESCE(rc.used_by, 0),
			       COALESCE(rc.used_at, rc.created_at), COALESCE(rc.notes, '')
			FROM redeem_codes rc
			WHERE rc.created_at >= $1
			  AND (rc.type = 'admin_balance' OR rc.value >= $2)
			  %s
			ORDER BY COALESCE(rc.used_at, rc.created_at) DESC
			LIMIT 25`, excludePayClause)
}

func sub2TableColumns(ctx context.Context, db *sql.DB, table string, cols []string) map[string]bool {
	out := map[string]bool{}
	if db == nil || table == "" || len(cols) == 0 {
		return out
	}
	placeholders := make([]string, len(cols))
	args := make([]any, 0, len(cols)+1)
	args = append(args, table)
	for i, col := range cols {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, col)
	}
	qCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	query := "SELECT column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name IN (" + strings.Join(placeholders, ", ") + ")"
	rows, err := db.QueryContext(qCtx, query, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var col string
		if rows.Scan(&col) == nil {
			out[col] = true
		}
	}
	return out
}

func batchQuerySub2Tables(ctx context.Context, db *sql.DB, names []string) (map[string]bool, bool) {
	if db == nil || len(names) == 0 {
		return nil, false
	}
	placeholders := make([]string, len(names))
	args := make([]any, len(names))
	for i, name := range names {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = name
	}
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	query := "SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_name IN (" + strings.Join(placeholders, ", ") + ")"
	rows, err := db.QueryContext(qCtx, query, args...)
	if err != nil {
		return nil, false
	}
	defer rows.Close()

	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = false
	}
	for rows.Next() {
		var tbl string
		if err := rows.Scan(&tbl); err == nil {
			out[tbl] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false
	}
	return out, true
}

func sub2TableExists(ctx context.Context, db *sql.DB, table string) bool {
	var exists bool
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := db.QueryRowContext(qCtx, "SELECT to_regclass('public.' || $1) IS NOT NULL", table).Scan(&exists); err != nil {
		return false
	}
	return exists
}

func queryRowTimeout(ctx context.Context, db *sql.DB, query string, args []any, dest ...any) error {
	qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	return db.QueryRowContext(qCtx, query, args...).Scan(dest...)
}

func computeSecurityScore(critical, high, warning int, sub2Connected bool) int {
	score := 100
	score -= critical * 22
	score -= high * 10
	score -= warning * 4
	if !sub2Connected && score > 85 {
		score = 85
	}
	if score < 0 {
		score = 0
	}
	return score
}

func buildDefenseCards(resp *OverviewResponse, alerts []ThreatAlert) []DefenseCard {
	countByCat := map[string]int{}
	infoByCat := map[string]int{}
	maxSevByCat := map[string]string{}
	for _, a := range alerts {
		if a.Acknowledged {
			continue
		}
		if a.Severity == SeverityInfo {
			infoByCat[a.Category]++
			continue
		}
		countByCat[a.Category]++
		if severityRank(a.Severity) > severityRank(maxSevByCat[a.Category]) {
			maxSevByCat[a.Category] = a.Severity
		}
	}

	statusOf := func(cat string, fallbackValue, subText, tip string) DefenseCard {
		cnt := countByCat[cat]
		status := "healthy"
		switch maxSevByCat[cat] {
		case SeverityCritical:
			status = SeverityCritical
		case SeverityHigh, SeverityWarning:
			status = SeverityWarning
		}
		return DefenseCard{
			Category:     cat,
			Label:        CategoryLabel(cat),
			Status:       status,
			AlertCount:   cnt,
			PrimaryValue: fallbackValue,
			SubText:      subText,
			PlainTip:     tip,
		}
	}

	serverVal := fmt.Sprintf("CPU %.0f%% · 内存 %.0f%%", resp.ServerHealth.CPUUsagePercent, resp.ServerHealth.MemoryUsagePercent)
	if !resp.Capabilities.Sub2APIConnected {
		serverVal = fmt.Sprintf("OPS 内存 %.1f MB", resp.ServerHealth.OPSMemAllocMB)
	}
	bruteSub := fmt.Sprintf("可疑来源 IP 榜共 %d 个", len(resp.SuspiciousIPs))
	if infoByCat[CategoryBruteForce] > 0 && countByCat[CategoryBruteForce] == 0 {
		bruteSub = fmt.Sprintf("%d 条低噪盲扫提示 · 可疑IP榜 %d 个", infoByCat[CategoryBruteForce], len(resp.SuspiciousIPs))
	}

	return []DefenseCard{
		statusOf(
			CategoryServerAnomaly,
			serverVal,
			fmt.Sprintf("DB=%v Redis=%v 队列=%d", resp.ServerHealth.DBOK, resp.ServerHealth.RedisOK, resp.ServerHealth.ConcurrencyQueueDepth),
			"监测 Sub2API 与 OPS 服务器的 CPU、内存、数据库/Redis 健康及排队积压，防止宕机。",
		),
		statusOf(
			CategoryDDoSFlood,
			fmt.Sprintf("%.1f QPS", resp.ServerHealth.QPS),
			fmt.Sprintf("429=%d · 529=%d · 可疑IP=%d", resp.ServerHealth.Upstream429Count, resp.ServerHealth.Upstream529Count, len(resp.SuspiciousIPs)),
			"捕捉高并发洪水、上游限流飙升及高频无效请求撞击，帮助第一时间决定是否开启 CF 五秒盾。",
		),
		statusOf(
			CategoryBruteForce,
			fmt.Sprintf("%d 个爆破警报", countByCat[CategoryBruteForce]),
			bruteSub,
			"识别真实账号登录撞库、无效 sk- Key 字典枚举以及 OPS 触发的 429 拦截，并自动归并无效默认邮箱盲扫。",
		),
		statusOf(
			CategoryBulkRegister,
			fmt.Sprintf("%d 组异常聚类", len(resp.BulkRegistrations)),
			"监测同邮箱域名/递增前缀小号",
			"抓出使用临时域名或 bot01/bot02 递增账号批量薅试用赠金的脚本军团。",
		),
		statusOf(
			CategoryFundAnomaly,
			fmt.Sprintf("%d 条资金异动", len(resp.FundAnomalies)),
			"覆盖人工调账、高额卡密与渠道归零",
			"盯住 admin_balance 后台改余额、大额兑换、单户暴刷扣费以及供货上游余额见底。",
		),
		statusOf(
			CategoryPaymentAnomaly,
			fmt.Sprintf("%d 条支付异动", len(resp.PaymentAnomalies)),
			"覆盖回调失败、退款与刷单取消",
			"发现网关验签失败导致的 FAILED 掉单、恶意狂刷未付款订单以及强制退款流水。",
		),
		statusOf(
			CategoryKeyAbuse,
			fmt.Sprintf("%d 把异常复用 Key", len(resp.KeyAbuses)),
			fmt.Sprintf("单 Key ≥%d 个不同 IP", resp.Policy.KeyMultiIPThreshold),
			"同一把 API Key 短时内多地多 IP 并发调用，常是客户 Key 泄露或被拿去非法共享。",
		),
		statusOf(
			CategoryAdminAudit,
			fmt.Sprintf("%d 条审计动作", len(resp.AdminAudits)),
			fmt.Sprintf("删Key/管理变更 · 探针预警=%d", countByCat[CategoryScannerProbe]),
			"透明回放 Sub2API 后台关键修改与删除动作，防止管理账号被盗或误操作无人察觉。",
		),
	}
}

func (e *Engine) buildPostureChecks(resp *OverviewResponse) []PostureCheck {
	authOn := true
	if e.authEnabled != nil {
		authOn = e.authEnabled()
	}
	schedMode := "observe"
	if e.schedMode != nil && strings.TrimSpace(e.schedMode()) != "" {
		schedMode = e.schedMode()
	}

	checks := []PostureCheck{
		{
			Key:         "ops_auth",
			Title:       "控制台管理员密码与登录限流",
			Status:      boolCheckStatus(authOn, "pass", "fail"),
			Summary:     boolCheckSummary(authOn, "已启用管理员 JWT 鉴权及 10 分钟 10 次失败自动 429 防爆破保护。", "警告：内置登录鉴权已关闭！任何访问到该地址的人均可直接操作控制台。"),
			BeginnerTip: "公网挂载务必保持 AUTH_ENABLED=true 并使用 16 位以上强密码，勿将管理端裸露在无保护的 HTTP 端口。",
		},
		{
			Key:         "sub2api_link",
			Title:       "Sub2API 主站只读安全观测联动",
			Status:      boolCheckStatus(resp.Capabilities.Sub2APIConnected, "pass", "warn"),
			Summary:     boolCheckSummary(resp.Capabilities.Sub2APIConnected, fmt.Sprintf("已接入主站安全遥测（可用关键表 %d/8 张，严格只读查询不改数据）。", len(resp.Capabilities.AvailableTables)), "尚未连接 Sub2API 数据库，目前仅启用本机与上游渠道风控；连接后即可监测 DDoS/注册/支付异常。"),
			BeginnerTip: "新站长只需给 OPS 分配 Sub2API PostgreSQL 只读账号即可安全观测，完全不怕误改主站数据。",
		},
		{
			Key:         "auto_notify",
			Title:       "实时威胁多渠道自动报警",
			Status:      boolCheckStatus(resp.Policy.AutoNotify && e.dispatcher != nil, "pass", "warn"),
			Summary:     boolCheckSummary(resp.Policy.AutoNotify, fmt.Sprintf("已开启自动报警（%s 及以上自动推送，冷却 %d 分钟防刷屏）。", resp.Policy.NotifyMinSeverity, resp.Policy.CooldownMinutes), "自动报警开关未打开，发现攻击时只能进控制台查看，无法主动发 TG/飞书通知。"),
			BeginnerTip: "建议在「系统设置 -> 通知渠道」配置 Telegram 或飞书机器人并勾选「安全防护告警」事件，遇事秒级通知手机。",
		},
		{
			Key:         "scheduler_mode",
			Title:       "调度器写库安全护栏",
			Status:      boolCheckStatus(schedMode == "observe", "pass", "warn"),
			Summary:     fmt.Sprintf("当前自适应调度档位为 %s（仅观察时对主站零写回）。", schedMode),
			BeginnerTip: "新手刚起步建议保持 observe 只观察模式熟悉流量与报错规律，确认无误后再按需开启 priority 调权。",
		},
		{
			Key:         "active_threats",
			Title:       "当前未处理高危/严重告警",
			Status:      countCheckStatus(resp.CriticalCount, resp.HighCount),
			Summary:     fmt.Sprintf("严重 %d 条、高危 %d 条、预警 %d 条。", resp.CriticalCount, resp.HighCount, resp.WarningCount),
			BeginnerTip: "看到严重或高危告警不要慌，先展开对应条目看「新手处置指南」，排查封 IP 或改密后点「已处理」。",
		},
	}
	return checks
}

// BuildGlossary 返回专为 Sub2API 站长编写的白话故障排查与安全术语百科（覆盖 HTTP 4xx/5xx、CDN 网关、AI 接口计费、调度及反代防御）。
func BuildGlossary() []GlossaryEntry {
	return []GlossaryEntry{
		// ===== 分类 1：HTTP 4xx 客户端与权限（11 条） =====
		{
			Term:        "400 Bad Request",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "请求参数、JSON 格式或协议不兼容",
			Explanation: "请求格式不符合接口要求，最常见原因：客户端传了损坏的 JSON、混用了 OpenAI（/v1/chat/completions）和 Claude（/v1/messages）或 Gemini 的请求路径、参数类型不对，或上传图片 base64 编码不完整。",
			ActionTip:   "核对客户端选择的「接口协议/格式」是否与模型分组一致；让用户把客户端升级到最新版后重试。",
		},
		{
			Term:        "401 Unauthorized",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "身份未认证、API Key 无效或令牌过期",
			Explanation: "服务端没有认出调用者身份：客户端漏带 Authorization: Bearer 请求头、sk- Key 拼写错或前后多复制了空格、Key 已被停用/过期，或管理后台登录令牌失效。",
			ActionTip:   "排查客户端填入的 API Key 是否完整有效；若发现单个 IP 每秒高频刷 401，大概率是脚本爆破。",
		},
		{
			Term:        "402 Payment Required",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "账户余额不足或订阅套餐额度已耗尽",
			Explanation: "明确要求付款或充值：可能是提问客户自身在本站的额度用完了，也可能是上游渠道/官方账号本身欠费、赠金过期触发了上游 402。",
			ActionTip:   "先查触发 402 的是「用户余额不足」还是上游渠道返回：上游 402 需立即给渠道充值或下线切换备用。",
		},
		{
			Term:        "403 Forbidden",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "身份已识别但权限不足、被 WAF 或地区封锁拦截",
			Explanation: "跟 401 不同，403 代表「服务器认识你是谁，但明确拒绝放行」：常见原因包括 ① Key 绑定的分组或白名单不允许访问该模型；② 出口/上游 IP 落在非支持地区（如香港直连 OpenAI/Claude）被官方直接 403；③ 触发了 Cloudflare 人机盾/WAF 规则或上游账号被风控封禁。",
			ActionTip:   "区分站内拦截与上游拒连：站内检查 Key 分组与 IP 白名单；上游 403 优先换合规地区代理出口或测试渠道可用性。",
		},
		{
			Term:        "404 Not Found",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "接口路径拼写错误或目标模型不存在",
			Explanation: "最常见原因是客户端 Base URL 末尾重复填了 /v1（最终拼成 /v1/v1/chat/completions），或填错模型名称（如把站点实际支持的模型ID写多写少字符），也可能是分组已被删除。",
			ActionTip:   "检查客户端 Base URL 是否按要求只填到域名或 /v1；并在模型广场对照准确模型 ID 名称。",
		},
		{
			Term:        "405 Method Not Allowed",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "HTTP 请求方法不被当前接口允许",
			Explanation: "路径存在但用错了请求动作（如接口只接收 POST 却发了 GET）。高频诱因：① 直接在浏览器地址栏打开 API 接口默认发送 GET 必报 405；② 客户端只填了站首页地址漏配路径；③ 反代或 CDN 将 http 301/302 重定向到 https 时把原本的 POST 请求意外降级成了 GET。",
			ActionTip:   "客户端务必填完整 https:// 地址避免 http 重定向丢掉 POST 方法；不要直接拿浏览器打开推理接口测试。",
		},
		{
			Term:        "408 Request Timeout",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "客户端发送完整请求包超时中断",
			Explanation: "请求到达网关后，客户端迟迟未能把完整请求体传完导致超时关闭。常见于弱网上传大图片/长上下文，或本地代理软件卡死断开。",
			ActionTip:   "提示用户检查本地网络代理，图片或长文本适当压缩后再发送；同步确认服务端反代 client_body_timeout 设置合理。",
		},
		{
			Term:        "413 Payload Too Large",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "单次请求体积过大超出网关上限",
			Explanation: "单次带了过多高清原图、超大 PDF 或几十万字上下文，请求体体积突破 Nginx 的 client_max_body_size 或后端单包 10MB 限制被网关直接拒绝。",
			ActionTip:   "精简历史对话或压缩上传图片；若业务需要传超大文件，可在 Nginx 适度调大 client_max_body_size。",
		},
		{
			Term:        "422 Unprocessable Entity",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "JSON 语法合法但字段校验未通过",
			Explanation: "FastAPI / Pydantic 或上游严格校验器返回：比如 temperature 超过范围、max_tokens 为负数、assistant/user 对话角色未交替，或工具调用 tool_call_id 缺少对应的 tool 响应消息。",
			ActionTip:   "多为第三方客户端插件或 Agent 截断历史记录导致，清理异常上下文开启新会话通常即可恢复。",
		},
		{
			Term:        "429 Too Many Requests",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "请求频率、并发或 TPM/RPM 触发限流",
			Explanation: "单位时间内发得太快或并发过高：可能是客户触发了你设置的 RPM/并发上限，也可能是上游渠道或官方账号本身吃满了速率上限（TPM/RPM）被暂时退避。",
			ActionTip:   "分清限流来源：上游 429 可在「动态调度」启用平滑降权并补充更多同组渠道分流；用户级 429 适当放宽限流阈值。",
		},
		{
			Term:        "499 Client Closed Request",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "客户端等不及响应主动断开连接",
			Explanation: "Nginx 特有日志状态码：说明上游或后端还在努力生成推理结果，但用户点击了「停止生成」、关掉了网页，或调用方设置了较短的请求超时先自己断了，并非你服务器宕机。",
			ActionTip:   "少量 499 属正常用户取消行为；若伴随耗时暴增大量出现，说明上游首字太慢导致客户等不及超时退出。",
		},

		// ===== 分类 2：HTTP 5xx 服务端与网关（8 条） =====
		{
			Term:        "500 Internal Server Error",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "服务端或上游内部发生未预期异常",
			Explanation: "既可能是上游算力节点内部报错、吐出残缺非标准 JSON、空响应体导致网关解析崩溃，也可能是极端边界下内部服务异常。",
			ActionTip:   "看报错里的 error_source 与 upstream_error_message：标注上游返回则重点排查该上游渠道或模型稳定性。",
		},
		{
			Term:        "502 Bad Gateway",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "反代无法连通后端服务或上游返回无效包",
			Explanation: "代理层拿不到后端或上游的正常响应：本地常见于 Sub2API 刚重启未就绪、端口不对或防火墙阻断；上游常见于对方站点宕机、TLS 握手断开或连接重置（connection reset）。",
			ActionTip:   "先看监控台「DB/进程」与容器状态确认主站存活；主站正常时的 502 基本都是上游网络或对端服务波动。",
		},
		{
			Term:        "503 Service Unavailable",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "暂无可用后端账号或服务暂不可用",
			Explanation: "中转站最常见的运维报警之一：目标分组下当前没有任何处于可调度状态的健康账号——全部账号要么被停用、欠费、处于 429/529 冷却期，要么被倍率守护临停或并发占满。",
			ActionTip:   "立刻查看「状态监控」或「异常与热态」，检查该分组下账号是否在冷却、欠费，并可在「自动调价」配后备渠道保供。",
		},
		{
			Term:        "504 Gateway Timeout",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "反代等待上游响应超过超时限制",
			Explanation: "Nginx 等反代已经把请求成功交给后端或上游，但对方一直没在 proxy_read_timeout 时间内回传首字节或下一个数据包，网关被迫掐断并返回 504。",
			ActionTip:   "推理类长思考模型首字耗时较长，建议 Nginx 反代将 proxy_read_timeout 设为 300s~600s；并排查是否被 CC 打满等锁。",
		},
		{
			Term:        "520 / 521 / 522 / 524 (Cloudflare)",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "Cloudflare CDN 回源异常或 100 秒超时",
			Explanation: "使用 Cloudflare（小黄云代理）时的专属报错：520 源站返回畸形包；521 源站拒绝连接（端口未放行或进程挂了）；522 源站 TCP 握手超时；524 最常见——源站超过 CF 免费版 100 秒硬上限仍未返回首字。",
			ActionTip:   "API 域名建议关闭 CF 小黄云走直连（DNS Only）或专线优化；开启 CF 时确保推理接口全部走 SSE 流式响应。",
		},
		{
			Term:        "529 Overloaded",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "上游官方服务器算力过载拥堵",
			Explanation: "Anthropic Claude 等官方系统高峰期专属状态码，表示官方机房当下算力爆满暂时拒接新推理。这不是你服务器被黑，也不是密码或 Key 配错。",
			ActionTip:   "开启备用渠道并配合动态调度避让故障节点；短暂退避几秒重试通常即可自动恢复。",
		},
		{
			Term:        "SSE Stream Interrupted / EOF",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "流式打字机输出中途意外断流",
			Explanation: "字吐到一半突然停止或报 unexpected EOF：原因包括 Nginx 未关 proxy_buffering off 导致流式攒包超时、上游生成长代码超过单请求生存时长被强制掐断，或用户端代理断开。",
			ActionTip:   "确认反代配置包含 proxy_buffering off 和 chunked_transfer_encoding on，并将长链路读取超时调至 300s 以上。",
		},
		{
			Term:        "TLS / SSL Handshake & CORS",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "HTTPS 证书握手失败或浏览器跨域拦截",
			Explanation: "桌面客户端常因代理中间人证书不信任、本机时间不准或网关 SSL 证书链不全报 TLS handshake error；网页聊天端直连 API 若未放行 OPTIONS 预检响应头，会报 CORS 跨域阻止。",
			ActionTip:   "证书需配置 fullchain 完整链；支持浏览器直连的接口需在网关正确配置 Access-Control-Allow-* 响应头并放行 OPTIONS。",
		},

		// ===== 分类 3：AI 接口与计费错误（6 条） =====
		{
			Term:        "context_length_exceeded",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "输入 Token 数超出模型最大上下文窗口",
			Explanation: "把过长的历史聊天、整库代码、超大附件或过多图片一次性塞给模型，总 Token 数（输入+预留输出）超过了模型上限，上游直接拦截拒绝。",
			ActionTip:   "提示用户开启新会话、精简附件，或切换到 200K/1M 大上下文模型及开启对话自动摘要压缩。",
		},
		{
			Term:        "insufficient_quota / balance_not_enough",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "客户余额不足或上游号池/官 Key 欠费",
			Explanation: "需看错误归属：如果是本站用户额度用光（business_limited），需要用户充值；如果是上游渠道返回的 insufficient_quota，代表你的上家或官方账号余额耗尽或信用卡扣费失败。",
			ActionTip:   "在「渠道管理」核查对应渠道余额和「今日成本」，及时充值或暂时禁用已耗尽账号以免连累分组成功率。",
		},
		{
			Term:        "content_policy_violation / safety_filter",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "提示词或生成图触发上游安全审查",
			Explanation: "请求的文本、图片或模型输出命中了上游官方的安全内容红线，导致拒答、400 或 finish_reason=content_filter 截断。",
			ActionTip:   "属上游官方策略拦截，通常不代表网关异常；提醒用户调整表述或改用策略更宽松的合规模型。",
		},
		{
			Term:        "model_not_found / no_available_channel",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "模型未挂载映射或分组无可用渠道",
			Explanation: "调用了本分组下未配置模型的名称、上游临时下架了该模型，或对应低价渠道被手动停用/被「倍率守护」因倒挂暂停。",
			ActionTip:   "检查账号凭据的 model_mapping 映射表是否完整，以及「倍率守护」和「自动调价」页面的分组状态。",
		},
		{
			Term:        "oauth_token_expired / invalid_grant",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "OAuth 账号授权凭证过期或被官方踢出",
			Explanation: "用于反代的 Claude/Codex/Gemini 等 OAuth 号池账号 Refresh Token 过期、密钥轮换失效或官方风控掉线，导致刷新 Token 失败。",
			ActionTip:   "在「号池管理」或对应号池面板排查 invalid_grant 账号，重新授权刷新凭证或切换新号补充。",
		},
		{
			Term:        "per_unit / long_context / fast_tier",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "按次生图、272K 长上下文与 Fast 极速计费",
			Explanation: "并非所有模型都按固定单价扣费：生图/视频类按张/按分辨率固定计次（per_unit）；部分旗舰模型单次输入超 272K/200K 上下文或开启 Fast/Priority 通道时，官方计费本身会触发阶梯翻倍。",
			ActionTip:   "在「渠道管理 → 上游倍率核验」里系统已自动剥离按次生图并兼容长上下文/Fast 容差，出现按次扣费请直接看分组明细。",
		},

		// ===== 分类 4：Sub2API 业务与调度（4 条） =====
		{
			Term:        "concurrency_queue_depth / db_conn_waiting",
			Category:    "Sub2API 业务与调度",
			PlainTitle:  "并发坑位排队与数据库等锁积压",
			Explanation: "说明 Sub2API 当前并发槽位全部占满或 PostgreSQL 连接数吃紧，新请求卡在队列里等待释放，持续升高会引发大面积 504 网关超时。",
			ActionTip:   "先查是否遭高频洪水攻击打满，再在「运行总览」查看是否因上游集体慢响应/429 拖垮了并发周转率。",
		},
		{
			Term:        "account_cooldown / rate_guard_paused",
			Category:    "Sub2API 业务与调度",
			PlainTitle:  "账号健康冷却避让与倍率倒挂保护停用",
			Explanation: "账号连续触发限流或异常时，调度系统会将其短暂放入冷却期避让；当「倍率守护」检测到上游悄悄涨价导致你售价低于采购成本（倒挂）时，也会主动暂停倒挂账号止损。",
			ActionTip:   "可在「状态监控」查看冷却倒计时，或在「渠道管理 → 自动调价」开启缺号保供以自动平滑跟价与恢复。",
		},
		{
			Term:        "group_deleted / model_not_allowed",
			Category:    "Sub2API 业务与调度",
			PlainTitle:  "访问已删除分组或未授权模型",
			Explanation: "有客户端仍在使用你已下线的旧分组配置，或外部脚本在批量探测、尝试越权调用未向当前 Key 开放的高价模型。",
			ActionTip:   "如果是老客户没改配置请通知替换；若检测到陌生 IP 短时间枚举大量未开模型名称，直接封禁。",
		},
		{
			Term:        "payment_orders: FAILED / ORDER_RECOVERED",
			Category:    "Sub2API 业务与调度",
			PlainTitle:  "支付订单失败、掉单与轮询补单恢复",
			Explanation: "FAILED 代表支付下单或收款回调彻底失败；ORDER_RECOVERED 表示异步回调未正常到达、靠后端主动查单追回入账。短时大量异常通常意味着支付网关网络故障、密钥误配或刷假单探路。",
			ActionTip:   "核对支付插件回调域名与签名密钥，并在「安全防护 → 资金与支付异动」查看高频撤单与大额订单记录。",
		},

		// ===== 分类 5：安全防护与反代（4 条） =====
		{
			Term:        "invalid_api_key / api_key_disabled",
			Category:    "安全防护与反代",
			PlainTitle:  "无效密钥或已停用密钥的持续访问",
			Explanation: "网关拦截了带着不存在 sk- Key 或已吊销 Key 的请求。零星几条属于用户配置错误或过期测试代码；短时间集中暴增则是自动脚本死循环或字典猜 Key。",
			ActionTip:   "在「可疑攻击 IP 榜」确认来源 IP：若单 IP 短时爆发数百上千次，直接复制一键封禁命令到 Nginx。",
		},
		{
			Term:        "auth.token.refresh / auth.login 401",
			Category:    "安全防护与反代",
			PlainTitle:  "后台与用户登录令牌高频爆破失败",
			Explanation: "审计日志捕捉到的登录或刷新令牌 401 失败尝试。正常人输错密码最多两三次，而自动化撞库字典会每秒几十次持续尝试密码。",
			ActionTip:   "确认 Nginx 已为认证路由开启 limit_req 限流，并对持续试错的攻击 IP 拉黑。",
		},
		{
			Term:        "admin_balance (redeem_codes)",
			Category:    "安全防护与反代",
			PlainTitle:  "后台人工直调余额审计记录",
			Explanation: "管理员在后台直接加扣用户额度的资金流水记录，不经过在线支付通道收银。若管理员凭据或签名密钥泄露，攻击者常利用此操作偷加巨额余额。",
			ActionTip:   "定期抽检「资金与支付异动」中的 admin_balance 流水；发现非本人操作立即重置密码并更换 APP_SECRET。",
		},
		{
			Term:        "Nginx 444 & limit_req",
			Category:    "安全防护与反代",
			PlainTitle:  "静默掐断恶意扫洞探针与接口限流",
			Explanation: "444 是 Nginx 独有防御状态码——面对扫描 .env、.git、wp-login 等敏感路径的爬虫时，直接断掉 TCP 连接、一字节都不返回，最大限度节省带宽并降低暴露面。",
			ActionTip:   "按仓库 docs/reverse-proxy.md 接入防护规则与认证限流配置，即可在网关最前线拦下绝大多数自动扫描器。",
		},
	}
}

func stableCooldownKey(fp string) uint {
	h := fnv.New32a()
	_, _ = h.Write([]byte(fp))
	return uint(0x80000000) | uint(h.Sum32()&0x7fffffff)
}

func maskEmail(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	parts := strings.Split(s, "@")
	if len(parts) != 2 {
		return truncateRunes(s, 6) + "***"
	}
	local, domain := []rune(parts[0]), parts[1]
	if len(local) <= 2 {
		return string(local[:1]) + "***@" + domain
	}
	return string(local[:2]) + "***" + string(local[len(local)-1:]) + "@" + domain
}

func normalizeRegistrationPrefix(local string) string {
	// 去除末尾纯数字和常见分隔符 (+别名按基础名算)，用于捕捉 bot001/bot002 批号
	if idx := strings.IndexByte(local, '+'); idx > 0 {
		local = local[:idx]
	}
	runes := []rune(strings.TrimSpace(local))
	end := len(runes)
	for end > 0 && (unicode.IsDigit(runes[end-1]) || runes[end-1] == '_' || runes[end-1] == '-' || runes[end-1] == '.') {
		end--
	}
	return string(runes[:end])
}

func isCommonMailProvider(domain string) bool {
	switch domain {
	case "gmail.com", "qq.com", "163.com", "126.com", "outlook.com", "hotmail.com", "icloud.com", "foxmail.com", "yahoo.com":
		return true
	default:
		return false
	}
}

func explainAuditAction(action string) string {
	switch action {
	case "keys.delete":
		return "删除用户 API Key"
	case "admin.accounts.update":
		return "管理员修改账号池配置"
	case "admin.accounts.bulk_update.create":
		return "管理员批量修改账号配置"
	case "admin.accounts.delete":
		return "管理员删除上游账号"
	case "admin.users.update":
		return "管理员修改用户资料/额度"
	case "admin.settings.update":
		return "管理员修改系统核心配置"
	default:
		return action
	}
}

func hasIPReasonPrefix(reasons []string, prefix string) bool {
	for _, reason := range reasons {
		if strings.HasPrefix(reason, prefix) {
			return true
		}
	}
	return false
}

type ipKeyErrorEvidence struct {
	distinctKeyPrefixes int64
	deletedKeyHits      int64
	sampleTargets       []string
	samplePath          string
	sampleUA            string
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func isLikelyBrowserUA(ua string) bool {
	low := strings.ToLower(strings.TrimSpace(ua))
	if low == "" {
		return false
	}
	for _, bot := range []string{"go-http-client", "curl/", "python-requests", "python-urllib", "httpx", "wget", "okhttp", "axios", "node-fetch", "undici", "scrapy"} {
		if strings.Contains(low, bot) {
			return false
		}
	}
	return strings.HasPrefix(low, "mozilla/5.0") && (strings.Contains(low, "chrome/") || strings.Contains(low, "safari/") || strings.Contains(low, "firefox/") || strings.Contains(low, "edg/"))
}

func shortUALabel(ua string) string {
	trimmed := strings.TrimSpace(ua)
	if trimmed == "" {
		return ""
	}
	low := strings.ToLower(trimmed)
	switch {
	case strings.Contains(low, "go-http-client"):
		return strings.SplitN(trimmed, " ", 2)[0]
	case strings.Contains(low, "curl/"):
		return strings.SplitN(trimmed, " ", 2)[0]
	case strings.Contains(low, "python-requests"):
		return strings.SplitN(trimmed, " ", 2)[0]
	case strings.Contains(low, "python-urllib"):
		return strings.SplitN(trimmed, " ", 2)[0]
	case isLikelyBrowserUA(trimmed):
		if strings.Contains(low, "edg/") {
			return "Edge 浏览器"
		}
		if strings.Contains(low, "chrome/") {
			return "Chrome 浏览器"
		}
		if strings.Contains(low, "firefox/") {
			return "Firefox 浏览器"
		}
		if strings.Contains(low, "safari/") {
			return "Safari 浏览器"
		}
		return "浏览器"
	default:
		return truncateRunes(trimmed, 36)
	}
}

func formatTopCountEntries(counts map[string]int64, limit int) (formatted []string, rawKeys []string) {
	type kv struct {
		k string
		v int64
	}
	items := make([]kv, 0, len(counts))
	for k, v := range counts {
		items = append(items, kv{k: k, v: v})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].v != items[j].v {
			return items[i].v > items[j].v
		}
		return items[i].k < items[j].k
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	formatted = make([]string, 0, len(items))
	rawKeys = make([]string, 0, len(items))
	for _, it := range items {
		formatted = append(formatted, fmt.Sprintf("%s (×%d)", it.k, it.v))
		rawKeys = append(rawKeys, it.k)
	}
	return formatted, rawKeys
}

func sortedMapKeys(m map[string]struct{}, limit int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// buildNginxDenySnippet 将同 /24 IPv4 网段 (>=3 个来源 IP) 自动归并为 CIDR 封禁规则，减少逐条复制噪音。
func buildNginxDenySnippet(ips []string) string {
	if len(ips) == 0 {
		return ""
	}
	subnetMembers := map[string][]string{}
	order := make([]string, 0, len(ips))
	seenIP := map[string]bool{}
	for _, raw := range ips {
		ip := strings.TrimSpace(raw)
		if ip == "" || seenIP[ip] {
			continue
		}
		seenIP[ip] = true
		order = append(order, ip)
		sub := ipSubnetKey(ip)
		if strings.HasSuffix(sub, "/24") {
			subnetMembers[sub] = append(subnetMembers[sub], ip)
		}
	}
	rules := make([]string, 0, 8)
	emittedSub := map[string]bool{}
	for _, ip := range order {
		if len(rules) >= 6 {
			break
		}
		sub := ipSubnetKey(ip)
		if len(subnetMembers[sub]) >= 3 {
			if !emittedSub[sub] {
				emittedSub[sub] = true
				rules = append(rules, fmt.Sprintf("deny %s;", sub))
			}
			continue
		}
		rules = append(rules, fmt.Sprintf("deny %s;", ip))
	}
	return strings.Join(rules, " ")
}

func buildSQLInPlaceholders(startIdx, count int) string {
	parts := make([]string, count)
	for i := 0; i < count; i++ {
		parts[i] = fmt.Sprintf("$%d", startIdx+i)
	}
	return strings.Join(parts, ",")
}

func mergeUniqueStrings(existing, extra []string) []string {
	seen := make(map[string]bool, len(existing)+len(extra))
	out := make([]string, 0, len(existing)+len(extra))
	for _, s := range existing {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range extra {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func buildSecurityAuthAttemptSQL(userOrderClause string) string {
	if strings.TrimSpace(userOrderClause) == "" {
		userOrderClause = "(u.deleted_at IS NULL) DESC, (LOWER(TRIM(COALESCE(u.status, ''))) = 'active') DESC, u.id ASC"
	}
	return fmt.Sprintf(`
			WITH agg AS (
				SELECT
					COALESCE(a.client_ip, '') AS client_ip,
					CASE
						WHEN a.action IN ('auth.login', 'auth.login.2fa') THEN COALESCE(
							NULLIF(LOWER(TRIM(a.actor_email)), ''),
							NULLIF(LOWER(TRIM((regexp_match(a.request_body, '"(?:email|username|account)"\s*:\s*"([^"]{1,160})"'))[1])), ''),
							''
						)
						ELSE ''
					END AS target_email,
					COALESCE(MAX(NULLIF(TRIM(a.path), '')) FILTER (WHERE a.status_code IN (401, 403, 429)), '/api/v1/auth/login') AS sample_path,
					COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code IN (401, 403, 429))::bigint AS login_fails,
					COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code = 200)::bigint AS login_ok,
					COUNT(*) FILTER (WHERE a.action = 'auth.token.refresh' AND a.status_code IN (401, 403, 429))::bigint AS refresh_fails,
					COUNT(DISTINCT date_trunc('minute', a.created_at)) FILTER (WHERE a.status_code IN (401, 403, 429))::bigint AS active_mins,
					COALESCE(MAX(NULLIF(LEFT(TRIM(a.user_agent), 160), '')) FILTER (WHERE a.status_code IN (401, 403, 429)), '') AS sample_ua,
					MAX(a.created_at) FILTER (WHERE a.status_code IN (401, 403, 429)) AS last_fail_at
				FROM audit_logs a
				WHERE a.created_at >= $1
				  AND a.action IN ('auth.login', 'auth.login.2fa', 'auth.token.refresh')
				  AND a.status_code IN (200, 401, 403, 429)
				  AND COALESCE(a.client_ip, '') <> ''
				GROUP BY 1, 2
				HAVING COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code IN (401, 403, 429)) >= 2
				    OR COUNT(*) FILTER (WHERE a.action = 'auth.token.refresh' AND a.status_code IN (401, 403, 429)) >= 60
				ORDER BY login_fails DESC, refresh_fails DESC
				LIMIT 300
			)
			SELECT agg.client_ip, agg.target_email,
			       COALESCE(u.id, 0)::bigint, COALESCE(u.role, ''),
			       COALESCE(LOWER(TRIM(u.status)), ''), COALESCE(u.is_deleted, false),
			       agg.sample_path, agg.login_fails, agg.login_ok, agg.refresh_fails,
			       agg.active_mins, agg.sample_ua, agg.last_fail_at
			FROM agg
			LEFT JOIN LATERAL (
				SELECT u.id, u.role, u.status, (u.deleted_at IS NOT NULL) AS is_deleted
				FROM users u
				WHERE agg.target_email <> '' AND LOWER(u.email) = agg.target_email
				ORDER BY %s
				LIMIT 1
			) u ON TRUE`, userOrderClause)
}

func normalizeValidIPStrings(ips []string, limit int) []string {
	if len(ips) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ips))
	out := make([]string, 0, len(ips))
	for _, raw := range ips {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || net.ParseIP(trimmed) == nil {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func enrichIngressBucketPeaks(ctx context.Context, db *sql.DB, since time.Time, timeout time.Duration, ips []string, apply func(ip string, activeMins, peakPerMin int64)) {
	if db == nil || len(ips) == 0 {
		return
	}
	validIPs := normalizeValidIPStrings(ips, 40)
	if len(validIPs) == 0 {
		return
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	const query = `
		SELECT ip, COUNT(*)::bigint AS active_mins, MAX(bucket_hits)::bigint AS peak_per_min
		FROM (
			SELECT host(client_ip)::text AS ip, bucket_start, SUM(request_count)::bigint AS bucket_hits
			FROM ops_ingress_reject_aggregates
			WHERE bucket_start >= $1 AND client_ip = ANY($2::inet[])
			GROUP BY 1, 2
		) t
		GROUP BY 1`
	rows, err := db.QueryContext(qCtx, query, since, pq.Array(validIPs))
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		var activeMins, peak int64
		if err := rows.Scan(&ip, &activeMins, &peak); err == nil {
			apply(ip, activeMins, peak)
		}
	}
}

func fetchHistoricalUsageByIPs(ctx context.Context, db *sql.DB, since time.Time, timeout time.Duration, ips []string) map[string]int64 {
	out := map[string]int64{}
	if db == nil || len(ips) == 0 {
		return out
	}
	if len(ips) > 40 {
		ips = ips[:40]
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := make([]any, 0, len(ips)+1)
	args = append(args, since)
	for _, ip := range ips {
		args = append(args, ip)
	}
	query := fmt.Sprintf(`
		SELECT COALESCE(ip_address, ''), COUNT(*)::bigint
		FROM usage_logs
		WHERE created_at >= $1 AND ip_address IN (%s)
		GROUP BY 1`, buildSQLInPlaceholders(2, len(ips)))
	rows, err := db.QueryContext(qCtx, query, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		var cnt int64
		if err := rows.Scan(&ip, &cnt); err == nil && ip != "" {
			out[ip] = cnt
		}
	}
	return out
}

type ipAuditUserEvidence struct {
	activeUsers   []string
	disabledUsers []string
	activeOKHits  int64
}

func isUserAccountInactive(status string, deleted bool) bool {
	if deleted {
		return true
	}
	s := strings.ToLower(strings.TrimSpace(status))
	return s != "" && s != "active"
}

func userAccountStatusLabel(status string, deleted bool) string {
	if deleted {
		return "已删除"
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "active":
		return ""
	case "disabled", "banned":
		return "已禁用"
	default:
		return strings.TrimSpace(status)
	}
}

func buildKnownAuditUsersByIPsSQL(ipCount int, hasUsers bool) string {
	placeholders := buildSQLInPlaceholders(2, ipCount)
	if hasUsers {
		return fmt.Sprintf(`
		SELECT COALESCE(a.client_ip, ''), a.actor_user_id::bigint,
		       COALESCE(NULLIF(TRIM(u.email), ''), NULLIF(TRIM(a.actor_email), ''), '') AS email,
		       COALESCE(LOWER(TRIM(u.status)), '') AS status,
		       (u.deleted_at IS NOT NULL) AS is_deleted,
		       COUNT(*)::bigint AS ok_cnt
		FROM audit_logs a
		LEFT JOIN users u ON u.id = a.actor_user_id
		WHERE a.created_at >= $1 AND a.client_ip IN (%s) AND a.status_code = 200 AND a.actor_user_id > 0
		GROUP BY 1, 2, 3, 4, 5
		ORDER BY 1, ok_cnt DESC`, placeholders)
	}
	return fmt.Sprintf(`
		SELECT COALESCE(a.client_ip, ''), a.actor_user_id::bigint,
		       COALESCE(NULLIF(TRIM(a.actor_email), ''), '') AS email,
		       'active' AS status, false AS is_deleted,
		       COUNT(*)::bigint AS ok_cnt
		FROM audit_logs a
		WHERE a.created_at >= $1 AND a.client_ip IN (%s) AND a.status_code = 200 AND a.actor_user_id > 0
		GROUP BY 1, 2, 3
		ORDER BY 1, ok_cnt DESC`, placeholders)
}

// fetchKnownAuditUsersByIPs 关联 audit_logs 中 status_code=200 的历史已认证操作记录与 users 状态，
// 区分活跃老客户 IP（防误封）与曾关联已禁用/已删除账号的 IP（绝不用于豁免）。
func fetchKnownAuditUsersByIPs(ctx context.Context, db *sql.DB, timeout time.Duration, ips []string, hasUsers bool) map[string]ipAuditUserEvidence {
	out := map[string]ipAuditUserEvidence{}
	if db == nil || len(ips) == 0 {
		return out
	}
	if len(ips) > 40 {
		ips = ips[:40]
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	args := make([]any, 0, len(ips)+1)
	args = append(args, cutoff)
	for _, ip := range ips {
		args = append(args, ip)
	}
	q := buildKnownAuditUsersByIPsSQL(len(ips), hasUsers)
	rows, err := db.QueryContext(qCtx, q, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ip, email, status string
		var uid, okCnt int64
		var deleted bool
		if rows.Scan(&ip, &uid, &email, &status, &deleted, &okCnt) != nil || ip == "" {
			continue
		}
		ev := out[ip]
		label := fmt.Sprintf("用户 #%d", uid)
		if email != "" {
			label = fmt.Sprintf("%s (#%d)", email, uid)
		}
		if isUserAccountInactive(status, deleted) {
			if stLabel := userAccountStatusLabel(status, deleted); stLabel != "" {
				label += " · " + stLabel
			}
			if len(ev.disabledUsers) < 4 {
				ev.disabledUsers = append(ev.disabledUsers, label)
			}
		} else {
			ev.activeOKHits += okCnt
			if len(ev.activeUsers) < 4 {
				ev.activeUsers = append(ev.activeUsers, label)
			}
		}
		out[ip] = ev
	}
	return out
}

func fetchUserEmailMap(ctx context.Context, db *sql.DB, timeout time.Duration, ids []int64) map[int64]string {
	out := map[int64]string{}
	if db == nil || len(ids) == 0 {
		return out
	}
	uniq := make([]any, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
			if len(uniq) >= 50 {
				break
			}
		}
	}
	if len(uniq) == 0 {
		return out
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	q := fmt.Sprintf("SELECT id, COALESCE(email, '') FROM users WHERE id IN (%s)", buildSQLInPlaceholders(1, len(uniq)))
	rows, err := db.QueryContext(qCtx, q, uniq...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var em string
		if rows.Scan(&id, &em) == nil && em != "" {
			out[id] = strings.TrimSpace(em)
		}
	}
	return out
}

func fetchAPIKeyNameMap(ctx context.Context, db *sql.DB, timeout time.Duration, ids []int64) map[int64]string {
	out := map[int64]string{}
	if db == nil || len(ids) == 0 {
		return out
	}
	uniq := make([]any, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
			if len(uniq) >= 50 {
				break
			}
		}
	}
	if len(uniq) == 0 {
		return out
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	q := fmt.Sprintf("SELECT id, COALESCE(name, '') FROM api_keys WHERE id IN (%s)", buildSQLInPlaceholders(1, len(uniq)))
	rows, err := db.QueryContext(qCtx, q, uniq...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if rows.Scan(&id, &name) == nil && strings.TrimSpace(name) != "" {
			out[id] = strings.TrimSpace(name)
		}
	}
	return out
}

func fetchIngressRejectAccountsByIPs(ctx context.Context, db *sql.DB, since time.Time, timeout time.Duration, ips []string, hasUsers, hasKeys bool) map[string][]string {
	out := map[string][]string{}
	if db == nil || len(ips) == 0 {
		return out
	}
	validIPs := normalizeValidIPStrings(ips, 40)
	if len(validIPs) == 0 {
		return out
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	const q = `
		SELECT host(client_ip)::text, COALESCE(user_id, 0)::bigint, COALESCE(api_key_id, 0)::bigint, SUM(request_count)::bigint
		FROM ops_ingress_reject_aggregates
		WHERE bucket_start >= $1 AND client_ip = ANY($2::inet[])
		  AND (COALESCE(user_id, 0) > 0 OR COALESCE(api_key_id, 0) > 0)
		GROUP BY 1, 2, 3
		ORDER BY 4 DESC
		LIMIT 60`
	rows, err := db.QueryContext(qCtx, q, since, pq.Array(validIPs))
	if err != nil {
		return out
	}
	type rowItem struct {
		ip    string
		uid   int64
		keyID int64
		cnt   int64
	}
	var items []rowItem
	var uids, kids []int64
	for rows.Next() {
		var it rowItem
		if rows.Scan(&it.ip, &it.uid, &it.keyID, &it.cnt) == nil && it.ip != "" {
			items = append(items, it)
			if it.uid > 0 {
				uids = append(uids, it.uid)
			}
			if it.keyID > 0 {
				kids = append(kids, it.keyID)
			}
		}
	}
	rows.Close()
	if len(items) == 0 {
		return out
	}
	emails := map[int64]string{}
	if hasUsers && len(uids) > 0 {
		emails = fetchUserEmailMap(ctx, db, timeout, uids)
	}
	knames := map[int64]string{}
	if hasKeys && len(kids) > 0 {
		knames = fetchAPIKeyNameMap(ctx, db, timeout, kids)
	}
	for _, it := range items {
		if len(out[it.ip]) >= 4 {
			continue
		}
		parts := []string{}
		if it.uid > 0 {
			if em := emails[it.uid]; em != "" {
				parts = append(parts, fmt.Sprintf("%s (#%d)", em, it.uid))
			} else {
				parts = append(parts, fmt.Sprintf("用户 #%d", it.uid))
			}
		}
		if it.keyID > 0 {
			if kn := knames[it.keyID]; kn != "" {
				parts = append(parts, fmt.Sprintf("Key #%d (%s)", it.keyID, kn))
			} else {
				parts = append(parts, fmt.Sprintf("Key #%d", it.keyID))
			}
		}
		if len(parts) > 0 {
			out[it.ip] = append(out[it.ip], fmt.Sprintf("%s ×%d", strings.Join(parts, " / "), it.cnt))
		}
	}
	return out
}

func fetchKeyErrorEvidenceByIPs(ctx context.Context, db *sql.DB, since time.Time, timeout time.Duration, ips []string) map[string]ipKeyErrorEvidence {
	out := map[string]ipKeyErrorEvidence{}
	if db == nil || len(ips) == 0 {
		return out
	}
	if len(ips) > 40 {
		ips = ips[:40]
	}
	colCtx, colCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	colRows, err := db.QueryContext(colCtx, `
		SELECT column_name
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'ops_error_logs'
		  AND column_name IN ('attempted_key_prefix', 'deleted_key_owner_user_id', 'deleted_key_name', 'request_path', 'user_agent')`)
	colCancel()
	if err != nil {
		return out
	}
	hasPrefix, hasDeletedOwner, hasDeletedName, hasPath, hasUA := false, false, false, false, false
	for colRows.Next() {
		var col string
		if colRows.Scan(&col) == nil {
			switch col {
			case "attempted_key_prefix":
				hasPrefix = true
			case "deleted_key_owner_user_id":
				hasDeletedOwner = true
			case "deleted_key_name":
				hasDeletedName = true
			case "request_path":
				hasPath = true
			case "user_agent":
				hasUA = true
			}
		}
	}
	colRows.Close()
	if !hasPrefix && !hasDeletedOwner {
		return out
	}

	prefixExpr := "0::bigint"
	samplePrefixExpr := "''"
	if hasPrefix {
		prefixExpr = "COUNT(DISTINCT NULLIF(attempted_key_prefix, ''))::bigint"
		samplePrefixExpr = "COALESCE(MAX(NULLIF(attempted_key_prefix, '')), '')"
	}
	deletedExpr := "0::bigint"
	if hasDeletedOwner {
		deletedExpr = "COUNT(*) FILTER (WHERE deleted_key_owner_user_id IS NOT NULL)::bigint"
	}
	deletedNameExpr := "''"
	if hasDeletedName {
		deletedNameExpr = "COALESCE(MAX(NULLIF(deleted_key_name, '')), '')"
	}
	pathExpr := "''"
	if hasPath {
		pathExpr = "COALESCE(MAX(NULLIF(request_path, '')), '')"
	}
	uaExpr := "''"
	if hasUA {
		uaExpr = "COALESCE(MAX(NULLIF(LEFT(TRIM(user_agent), 160), '')), '')"
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := make([]any, 0, len(ips)+1)
	args = append(args, since)
	for _, ip := range ips {
		args = append(args, ip)
	}
	query := fmt.Sprintf(`
		SELECT host(client_ip)::text, %s, %s, %s, %s, %s, %s
		FROM ops_error_logs
		WHERE created_at >= $1 AND client_ip IS NOT NULL AND host(client_ip)::text IN (%s)
		GROUP BY 1`, prefixExpr, deletedExpr, samplePrefixExpr, deletedNameExpr, pathExpr, uaExpr, buildSQLInPlaceholders(2, len(ips)))
	rows, err := db.QueryContext(qCtx, query, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ip, samplePrefix, deletedName, samplePath, sampleUA string
		var distinctPrefixes, deletedHits int64
		if rows.Scan(&ip, &distinctPrefixes, &deletedHits, &samplePrefix, &deletedName, &samplePath, &sampleUA) == nil && ip != "" {
			targets := []string{}
			if deletedName != "" {
				targets = append(targets, "已删 Key: "+deletedName)
			}
			if samplePrefix != "" {
				targets = append(targets, "试探 Key 前缀: "+samplePrefix)
			}
			out[ip] = ipKeyErrorEvidence{
				distinctKeyPrefixes: distinctPrefixes,
				deletedKeyHits:      deletedHits,
				sampleTargets:       targets,
				samplePath:          strings.TrimSpace(samplePath),
				sampleUA:            shortUALabel(sampleUA),
			}
		}
	}
	return out
}

// isBenignRegularClientReject 识别已验证的正常付费/老客户偶发少量配置拒绝（缺 Key、旧分组、失效旧设备），
// 避免把占比极低且无突发速率的正常客户噪声误报成攻击。
func isBenignRegularClientReject(totalRejects, peakPerMin, distinctKeys, windowUsage, histUsage30d, burstThresh int64) bool {
	if windowUsage < 50 && histUsage30d < 200 {
		return false
	}
	if peakPerMin >= 30 || distinctKeys >= 3 || totalRejects >= burstThresh {
		return false
	}
	if windowUsage > 0 && totalRejects*5 > windowUsage {
		return false
	}
	if histUsage30d > 0 && totalRejects*10 > histUsage30d {
		return false
	}
	return true
}

func classifySuspiciousIPRisk(item *SuspiciousIPItem, policy SecurityPolicy) string {
	return classifySuspiciousIPRiskForWindow(item, policy, time.Hour)
}

func classifySuspiciousIPRiskForWindow(item *SuspiciousIPItem, policy SecurityPolicy, dur time.Duration) string {
	if item == nil {
		return SeverityWarning
	}
	burstThresh := scaleThresholdInt(policy.IPBurstRequestsThreshold, dur)
	invalidThresh := scaleThresholdInt(policy.InvalidKeyRejectThreshold, dur)
	if item.VerdictKind == "auth_real_account_compromise" {
		return SeverityCritical
	}
	if item.VerdictKind == "nonexistent_account_spray" || item.VerdictKind == "auth_disabled_account" {
		if item.LastSeenAt.IsZero() || time.Since(item.LastSeenAt) > 2*time.Hour {
			return SeverityInfo
		}
		return SeverityWarning
	}
	if item.VerdictKind == "old_client_burst" {
		if item.LastSeenAt.IsZero() || time.Since(item.LastSeenAt) > 2*time.Hour {
			return SeverityInfo
		}
		return SeverityWarning
	}
	// 明确的高危/严重攻击：后台爆破已封锁、真实账号高强度登录密码爆破、高并发 CC 洪水、或已实证的高频 Key 爆破
	if item.OPSBlocked || (item.MatchedUserCount > 0 && item.Auth401Hits >= policy.BruteForce401Threshold) || (item.RejectHits >= burstThresh && item.PeakHitsPerMin >= 30) {
		return SeverityCritical
	}
	if item.VerdictKind == "auth_real_account_brute" {
		if item.Auth401Hits >= 20 {
			return SeverityHigh
		}
		return SeverityWarning
	}
	if item.VerdictKind == "key_brute_force" {
		if item.InvalidKeyHits >= policy.InvalidKeyRejectThreshold*2 || item.PeakHitsPerMin >= 40 {
			return SeverityCritical
		}
		return SeverityHigh
	}
	if item.Auth401Hits >= policy.BruteForce401Threshold && item.MatchedUserCount > 0 {
		return SeverityHigh
	}
	// 低速匀速重试、老客户失效 Key、无鉴权探活默认归为预警，绝不因正常付费调用量或长窗口慢速累积误标为高危/严重
	if item.VerdictKind == "steady_script_retry" || item.VerdictKind == "old_client_retry" || item.VerdictKind == "disabled_known_key" || item.VerdictKind == "missing_key_probe" {
		return SeverityWarning
	}
	if item.InvalidKeyHits >= invalidThresh*2 && item.PeakHitsPerMin >= 20 {
		return SeverityCritical
	}
	if item.InvalidKeyHits >= invalidThresh && item.PeakHitsPerMin >= 10 {
		return SeverityHigh
	}
	return SeverityWarning
}

func formatIPCadenceNote(item *SuspiciousIPItem, hits int64) string {
	parts := make([]string, 0, 4)
	if item.ActiveMinutes > 0 {
		avg := float64(hits) / float64(item.ActiveMinutes)
		if item.PeakHitsPerMin > 0 {
			parts = append(parts, fmt.Sprintf("分布在 %d 个分钟桶（峰值 %d 次/分，均值 %.1f 次/分）", item.ActiveMinutes, item.PeakHitsPerMin, avg))
		} else {
			parts = append(parts, fmt.Sprintf("分布在 %d 个分钟桶（均值 %.1f 次/分）", item.ActiveMinutes, avg))
		}
	} else if item.PeakHitsPerMin > 0 {
		parts = append(parts, fmt.Sprintf("单分钟峰值 %d 次", item.PeakHitsPerMin))
	}
	if len(item.RouteFamilies) > 0 {
		parts = append(parts, "路径 "+strings.Join(item.RouteFamilies, "/"))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "，")
}

// buildIPSuspicionVerdict 基于真实可核验字段（拒绝原因拆分、速率分布、30 天历史正常调用、Key 去重证据）给出确定性归因。
func buildIPSuspicionVerdict(item *SuspiciousIPItem) (kind, label, hint string) {
	if item == nil {
		return "observe", "待观察", ""
	}
	if hasIPReasonPrefix(item.Reasons, "高频创建未支付/取消订单") {
		return "unpaid_order_spam", "未支付订单刷单", "该 IP 在窗口内高频创建未支付或取消订单，疑似占用库存/刷单；建议限制下单频率或直接封禁。"
	}
	if item.OPSBlocked || item.OPSLoginFailures > 0 {
		if item.OPSBlocked {
			return "ops_login_brute", "OPS 后台登录爆破（已拦截）", fmt.Sprintf("该 IP 对 OPS 管理后台连续登录失败 %d 次，已触发自动 429 拦截；建议在 Nginx/Cloudflare 彻底封禁。", item.OPSLoginFailures)
		}
		return "ops_login_brute", "OPS 后台登录爆破", fmt.Sprintf("该 IP 对 OPS 管理后台连续登录失败 %d 次；建议确认密码强度并尽快封禁。", item.OPSLoginFailures)
	}
	if hasIPReasonPrefix(item.Reasons, "令牌刷新接口") {
		return "refresh_flood", "令牌刷新异常洪水", fmt.Sprintf("该 IP 令牌刷新接口返回 401/429 共 %d 次，正常 API 调用 %d 次；多为客户端或脚本卡死在死循环刷新失效令牌。", item.Auth401Hits, item.UsageRequests)
	}
	if hasIPReasonPrefix(item.Reasons, "撞击站内真实账号") || (item.Auth401Hits > 0 && item.MatchedUserCount > 0) {
		targetsNote := ""
		if len(item.TargetAccounts) > 0 {
			targetsNote = "，目标账号：" + strings.Join(item.TargetAccounts, "、")
		}
		uaNote := ""
		if item.SampleUserAgent != "" {
			uaNote = "，客户端 " + item.SampleUserAgent
		}
		if item.MatchedUserCount > 0 && item.DisabledTargetCount >= item.MatchedUserCount {
			return "auth_disabled_account", "已禁用账号历史异常", fmt.Sprintf("该 IP 曾对 %d 个现已禁用/删除的账号触发登录失败 %d 次（成功 %d 次）%s%s；目标账号已无法登录，可按需封禁来源 IP 防止换号再试。", item.MatchedUserCount, item.Auth401Hits, item.LoginSuccessHits, targetsNote, uaNote)
		}
		if item.LoginSuccessHits > 0 && item.Auth401Hits >= 8 {
			return "auth_real_account_compromise", "疑似撞破真实账号", fmt.Sprintf("该 IP 对站内 %d 个真实账号尝试登录失败 %d 次并出现 %d 次成功登录%s%s；存在极高被撞破风险，请立即核查账号安全！", item.MatchedUserCount, item.Auth401Hits, item.LoginSuccessHits, targetsNote, uaNote)
		}
		return "auth_real_account_brute", "真实账号撞库爆破", fmt.Sprintf("该 IP 对站内 %d 个真实账号连续尝试登录失败 %d 次（成功 %d 次）%s%s；建议尽快通知用户改密并封禁来源。", item.MatchedUserCount, item.Auth401Hits, item.LoginSuccessHits, targetsNote, uaNote)
	}
	if hasIPReasonPrefix(item.Reasons, "盲扫不存在账号") {
		targetsNote := ""
		if len(item.TargetAccounts) > 0 {
			targetsNote = "（试探：" + strings.Join(item.TargetAccounts, "、") + "）"
		}
		uaNote := ""
		if item.SampleUserAgent != "" {
			uaNote = "，客户端 " + item.SampleUserAgent
		}
		return "nonexistent_account_spray", "盲扫不存在账号", fmt.Sprintf("该 IP 发起 %d 次失败登录，所撞账号在本站均不存在%s%s，无实际撞破风险；如需降噪可直接封禁。", item.Auth401Hits, targetsNote, uaNote)
	}
	if hasIPReasonPrefix(item.Reasons, "登录密码接口") || hasIPReasonPrefix(item.Reasons, "登录/令牌接口") || item.Auth401Hits >= 15 {
		return "auth_brute", "登录密码撞库爆破", fmt.Sprintf("该 IP 登录密码接口返回 401/429 共 %d 次，正常 API 调用 %d 次；%s", item.Auth401Hits, item.UsageRequests, func() string {
			if item.UsageRequests == 0 && item.HistoricalUsage30d == 0 {
				return "近 30 天无任何正常调用，可判定为账号密码撞库爆破，建议直接封禁。"
			}
			return "该 IP 存在正常业务调用记录，可能是客户端登录凭据失效后循环重试，建议先核对用户再处理。"
		}())
	}
	groupHits := item.GroupDeletedHits + item.ModelNotAllowedHits
	invalid := item.InvalidKeyHits
	disabled := item.DisabledKeyHits
	missing := item.MissingKeyHits
	onlyInvalid := invalid - disabled - missing
	if onlyInvalid < 0 {
		onlyInvalid = 0
	}
	rejects := item.RejectHits
	usage := item.UsageRequests
	cadence := formatIPCadenceNote(item, invalid)
	switch {
	case rejects > 0 && invalid > 0 && groupHits > 0:
		kind = "mixed_probe"
		label = "混合型 Key/分组探测"
		if invalid >= groupHits*3 {
			label = "失效 Key 重试（含少量旧分组探测）"
		} else if groupHits >= invalid*3 {
			label = "旧分组/非法模型探测（含少量失效 Key）"
		}
		extra := ""
		if cadence != "" {
			extra = "，" + cadence
		}
		hint = fmt.Sprintf("网关拒绝 %d 次（无效/停用 Key %d 次、废弃分组 %d 次、非法模型 %d 次%s）；30 天正常调用 %d 次。建议结合历史调用决定通知客户或直接封禁。", rejects, invalid, item.GroupDeletedHits, item.ModelNotAllowedHits, extra, item.HistoricalUsage30d+usage)
	case rejects > 0 && missing > 0 && onlyInvalid == 0 && disabled == 0:
		kind = "missing_key_probe"
		label = "无鉴权裸请求/探活"
		extra := ""
		if cadence != "" {
			extra = "，" + cadence
		}
		hint = fmt.Sprintf("共 %d 次未携带 API Key 的请求被拒（api_key_required%s），并非 Key 字典爆破，通常为外部探活脚本、爬虫或忘记填 Key 的客户端。", missing, extra)
	case rejects > 0 && disabled > 0 && disabled >= onlyInvalid:
		kind = "disabled_known_key"
		label = "已停用 Key 持续调用"
		ownerNote := ""
		if item.DistinctKeyCount > 0 || item.DistinctUserCount > 0 {
			ownerNote = fmt.Sprintf("（命中站内 %d 个已停用 Key / %d 个用户）", item.DistinctKeyCount, item.DistinctUserCount)
		}
		extra := ""
		if cadence != "" {
			extra = "，" + cadence
		}
		hint = fmt.Sprintf("已确认为站内被停用的已知 Key 仍在调用%s：api_key_disabled %d 次%s。非外部字典扫描，建议通知对应用户更换 Key 或停掉旧进程。", ownerNote, disabled, extra)
	case rejects > 0 && invalid > 0:
		// 基于真实客观信号精准判定，不再给出模糊猜测：
		// 1) 历史/当前有正常调用或命中已删 Key 归属 -> 老客户/旧设备 Key 失效重试
		// 2) 短时高并发突刺（峰值 >= 20 次/分）或观测到 >= 3 个不同 Key 前缀 -> 高频 Key 爆破/字典扫描
		// 3) 陌生 IP + 低频匀速跨分钟桶 -> 失效脚本/旧客户端低速定时重试（非高频字典爆破）
		extra := ""
		if cadence != "" {
			extra = "，" + cadence
		}
		switch {
		case len(item.KnownAuditUsers) > 0 && (item.PeakHitsPerMin >= 60 || item.DistinctKeyCount >= 3):
			kind = "old_client_burst"
			label = "关联老客户 IP 高频报错（慎封）"
			hint = fmt.Sprintf("该 IP 在 audit_logs 中存在活跃用户正常登录/操作记录（%s），但窗口内短时爆发 invalid_api_key %d 次%s。可能是该老客户脚本填错 Key 并发重试，或与他人共用代理/机场节点，请先核实再决定是否封禁以免误伤。", strings.Join(item.KnownAuditUsers, "、"), invalid, extra)
		case item.HistoricalUsage30d > 0 || usage > 0 || item.DeletedKeyHits > 0 || len(item.KnownAuditUsers) > 0:
			kind = "old_client_retry"
			label = "老客户端失效 Key 重试"
			evidenceParts := make([]string, 0, 4)
			if usage > 0 {
				evidenceParts = append(evidenceParts, fmt.Sprintf("当前窗口正常调用 %d 次", usage))
			}
			if item.HistoricalUsage30d > 0 {
				evidenceParts = append(evidenceParts, fmt.Sprintf("近 30 天正常调用 %d 次", item.HistoricalUsage30d))
			}
			if len(item.KnownAuditUsers) > 0 {
				evidenceParts = append(evidenceParts, fmt.Sprintf("审计日志关联活跃用户：%s", strings.Join(item.KnownAuditUsers, "、")))
			}
			if item.DeletedKeyHits > 0 {
				evidenceParts = append(evidenceParts, fmt.Sprintf("命中已删 Key 记录 %d 次", item.DeletedKeyHits))
			}
			hint = fmt.Sprintf("已核实为历史正常来源（%s），当前触发 invalid_api_key %d 次%s。可判定为老客户旧设备/脚本拿着过期或已删 Key 循环重试，非外部字典扫描，请勿直接误封。", strings.Join(evidenceParts, "，"), invalid, extra)
		case item.DistinctKeyCount >= 3 || item.PeakHitsPerMin >= 20 || (item.ActiveMinutes > 0 && item.ActiveMinutes <= 3 && invalid >= 40):
			kind = "key_brute_force"
			label = "高频 Key 爆破/字典扫描"
			keyNote := ""
			if item.DistinctKeyCount >= 3 {
				keyNote = fmt.Sprintf("（捕获 %d 个不同 Key 前缀）", item.DistinctKeyCount)
			}
			hint = fmt.Sprintf("近 30 天无任何正常调用，窗口内短时集中爆发 invalid_api_key %d 次%s%s。具备明显高频爆破/扫 Key 特征，建议立即封禁。", invalid, keyNote, extra)
		default:
			kind = "steady_script_retry"
			label = "失效 Key 匀速重试（陌生 IP）"
			if item.ActiveMinutes > 0 {
				hint = fmt.Sprintf("近 30 天无正常调用，%d 次 invalid_api_key %s。速率平稳无高并发突刺，符合未停机脚本或失效客户端定时轮询，非高频字典爆破（入口聚合表不保存原始 Key，无法统计不同 Key 个数）；若确认非本人服务可直接封禁降噪。", invalid, cadence)
			} else {
				hint = fmt.Sprintf("近 30 天无正常调用，累计 invalid_api_key %d 次%s。无高频突刺特征，更接近失效客户端持续重试而非并发爆破；若非本人服务可直接封禁。", invalid, extra)
			}
		}
	case rejects > 0 && groupHits > 0:
		kind = "deleted_group_probe"
		label = "旧分组/非法模型探测"
		hint = fmt.Sprintf("网关拒绝 %d 次（废弃分组 %d 次、非法模型 %d 次），正常调用 %d 次，30 天历史正常调用 %d 次。该来源在持续请求已删除分组或未授权模型名，建议核对旧订阅配置或封禁。", rejects, item.GroupDeletedHits, item.ModelNotAllowedHits, usage, item.HistoricalUsage30d)
	case rejects > 0:
		kind = "gateway_reject_other"
		label = "网关拒绝（非 Key 原因）"
		extra := ""
		if cadence != "" {
			extra = "（" + cadence + "）"
		}
		hint = fmt.Sprintf("网关拒绝 %d 次%s，未归类为无效 Key、废弃分组或登录失败，多为限流、IP 限制或特定路由被拒。", rejects, extra)
	case usage > 0:
		kind = "high_usage"
		label = "高频 API 调用（已放行）"
		hint = fmt.Sprintf("该 IP 正常调用 API %d 次，网关拒绝 0 次，请求全部被放行；若非已知大客户共享出口，建议核对 Key 归属。", usage)
	default:
		kind = "observe"
		label = "待观察"
		hint = "该 IP 仅有少量异常记录，未命中明确的攻击特征；建议结合日志继续观察。"
	}
	return kind, label, hint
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
