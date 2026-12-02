package security

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"log/slog"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

type Sub2DBOpener func(ctx context.Context) (*sql.DB, error)

// Engine 只读巡检 Sub2API 与 OHLao Ops 运行态，识别风险并驱动多渠道安全告警。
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
	case "6h":
		return "6h", "近 6 小时", 6 * time.Hour
	case "24h":
		return "24h", "近 24 小时", 24 * time.Hour
	default:
		return "1h", "近 1 小时", time.Hour
	}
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

	ipAgg := map[string]*SuspiciousIPItem{}
	getIP := func(ip string) *SuspiciousIPItem {
		ip = strings.TrimSpace(ip)
		if ip == "" {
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

	// 1. 检查 OHLao Ops 本身后台登录限流爆破与上游渠道资金风险
	e.collectOPSLOCALRisks(policy, now, getIP, addIPReason, appendAlert, &resp.FundAnomalies)

	// 2. 只读采集 Sub2API PostgreSQL 安全数据（任何缺表优雅降级）
	if e.openSub2DB != nil {
		subDB, err := e.openSub2DB(ctx)
		if err != nil {
			resp.Capabilities.Sub2APIConnected = false
			resp.Capabilities.Sub2APIError = err.Error()
		} else if subDB != nil {
			resp.Capabilities.Sub2APIConnected = true
			e.collectSub2Risks(ctx, subDB, since, now, policy, resp, getIP, addIPReason, appendAlert)
		}
	}

	// 3. 整理可疑 IP 列表（按总危险分排序）
	for _, item := range ipAgg {
		item.TotalHits = item.RejectHits + item.Auth401Hits + item.UsageRequests + int64(item.OPSLoginFailures)*10
		switch {
		case item.OPSBlocked || item.Auth401Hits >= policy.BruteForce401Threshold*2 || item.RejectHits >= policy.IPBurstRequestsThreshold || item.InvalidKeyHits >= policy.InvalidKeyRejectThreshold*2:
			item.RiskLevel = SeverityCritical
		case item.Auth401Hits >= policy.BruteForce401Threshold || item.InvalidKeyHits >= policy.InvalidKeyRejectThreshold || item.UsageRequests >= policy.IPBurstRequestsThreshold:
			item.RiskLevel = SeverityHigh
		default:
			item.RiskLevel = SeverityWarning
		}
		item.PlainHint = buildIPPlainHint(item)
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
	if e.store != nil {
		for i := range overview.Alerts {
			a := &overview.Alerts[i]
			saved, saveErr := e.store.UpsertEvent(storage.SecurityEvent{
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
			if saveErr == nil && saved != nil {
				a.ID = saved.ID
				a.OccurrenceCount = saved.OccurrenceCount
				a.Acknowledged = saved.Acknowledged
				a.NotifiedAt = saved.NotifiedAt
				a.FirstSeenAt = saved.FirstSeenAt
			}
		}
		_ = e.store.PruneOldEvents(overview.Policy.RetainDays)
	}

	if e.dispatcher == nil || (!overview.Policy.AutoNotify && !forceNotify) {
		return overview, nil
	}

	cooldownDur := time.Duration(overview.Policy.CooldownMinutes) * time.Minute
	for i := range overview.Alerts {
		a := &overview.Alerts[i]
		if a.Acknowledged && !forceNotify {
			continue
		}
		if !forceNotify && !severityMeetsMin(a.Severity, overview.Policy.NotifyMinSeverity) {
			continue
		}
		if !forceNotify && a.NotifiedAt != nil && now.Sub(*a.NotifiedAt) < cooldownDur {
			continue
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
		if err := e.dispatcher.Dispatch(ctx, msg); err != nil {
			if e.log != nil {
				e.log.Warn("dispatch security alert failed", "err", err, "fingerprint", a.Fingerprint)
			}
			continue
		}
		sentAt := time.Now()
		a.NotifiedAt = &sentAt
		if e.store != nil && a.ID > 0 {
			_ = e.store.MarkNotified(a.ID, sentAt)
		}
	}

	return overview, nil
}

func (e *Engine) collectOPSLOCALRisks(
	policy SecurityPolicy,
	now time.Time,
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
			ipItem := getIP(stat.ClientIP)
			if ipItem != nil {
				ipItem.OPSLoginFailures = stat.FailureCount
				ipItem.OPSBlocked = stat.Blocked
				if stat.LastFailedAt.After(ipItem.LastSeenAt) {
					ipItem.LastSeenAt = stat.LastFailedAt
				}
				addIPReason(ipItem, "爆破 OHLao Ops 管理登录")
			}
			sev := SeverityHigh
			if stat.Blocked {
				sev = SeverityCritical
			}
			appendAlert(ThreatAlert{
				Fingerprint: "ops_login_brute:" + stat.ClientIP,
				Category:    CategoryBruteForce,
				Severity:    sev,
				Title:       fmt.Sprintf("有人正在暴力试探管理后台密码（来源 %s）", stat.ClientIP),
				Summary:     fmt.Sprintf("IP %s 在 10 分钟内连续登录失败 %d 次（已触发防爆破拦截：%v）。", stat.ClientIP, stat.FailureCount, stat.Blocked),
				PlainExplain: "通俗讲就是有人或脚本在不断猜你的运维后台登录密码。只要触发拦截，后台就会直接返回 429 拒绝它的登录请求。",
				ActionGuide: fmt.Sprintf("1. 确认密码复杂度足够高（16 位以上随机字符）；2. 建议在 Nginx/Cloudflare 对该 IP 执行封禁：deny %s;。", stat.ClientIP),
				Target:      stat.ClientIP,
				MetricValue: float64(stat.FailureCount),
				Threshold:   float64(policy.OPSBlockedLoginThreshold),
				LastSeenAt:  stat.LastFailedAt,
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
					ActionGuide:  "前往「渠道管理」使用买卡密入口补充额度，或在 Sub2API 中暂时暂停该渠道对应分组账号。",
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
	policy SecurityPolicy,
	resp *OverviewResponse,
	getIP func(string) *SuspiciousIPItem,
	addIPReason func(*SuspiciousIPItem, string),
	appendAlert func(ThreatAlert),
) {
	checkTables := []string{
		"ops_system_metrics",
		"ops_ingress_reject_aggregates",
		"audit_logs",
		"users",
		"redeem_codes",
		"payment_orders",
		"payment_audit_logs",
		"usage_logs",
	}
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
			ORDER BY created_at DESC
			LIMIT 1`,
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

	// B. 入口拒绝聚合：DDoS 洪水 / 无效 Key 字典爆破 / 删除资源撞库 (ops_ingress_reject_aggregates)
	if has["ops_ingress_reject_aggregates"] {
		qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		rows, err := db.QueryContext(qCtx, `
			SELECT COALESCE(host(client_ip)::text, ''),
			       COALESCE(reject_reason, ''),
			       COALESCE(route_family, ''),
			       SUM(request_count)::bigint AS cnt,
			       MAX(last_seen) AS latest
			FROM ops_ingress_reject_aggregates
			WHERE bucket_start >= $1 AND client_ip IS NOT NULL
			GROUP BY 1, 2, 3
			ORDER BY cnt DESC
			LIMIT 80`, since)
		if err == nil {
			type ipRejectStat struct {
				total      int64
				invalidKey int64
				deletedGrp int64
				lastSeen   time.Time
			}
			perIP := map[string]*ipRejectStat{}
			var deletedProbeTotal int64
			for rows.Next() {
				var ip, reason, family string
				var cnt int64
				var latest sql.NullTime
				if err := rows.Scan(&ip, &reason, &family, &cnt, &latest); err != nil {
					continue
				}
				st := perIP[ip]
				if st == nil {
					st = &ipRejectStat{}
					perIP[ip] = st
				}
				st.total += cnt
				if latest.Valid && latest.Time.After(st.lastSeen) {
					st.lastSeen = latest.Time
				}
				switch reason {
				case "invalid_api_key", "api_key_disabled", "api_key_required":
					st.invalidKey += cnt
				case "group_deleted", "model_not_allowed":
					st.deletedGrp += cnt
					deletedProbeTotal += cnt
				}
			}
			rows.Close()
			cancel()

			for ip, st := range perIP {
				if st.total < 20 && st.invalidKey < 15 {
					continue
				}
				item := getIP(ip)
				if item != nil {
					item.RejectHits += st.total
					item.InvalidKeyHits += st.invalidKey
					if st.lastSeen.After(item.LastSeenAt) {
						item.LastSeenAt = st.lastSeen
					}
					if st.invalidKey >= policy.InvalidKeyRejectThreshold {
						addIPReason(item, "高频无效 Key / 停用 Key 字典爆破")
					}
					if st.total >= policy.IPBurstRequestsThreshold {
						addIPReason(item, "入口 CC 洪水攻击 (高频拒绝)")
					}
					if st.deletedGrp > 30 {
						addIPReason(item, "废弃分组 / 不允许模型反复撞库")
					}
				}
				if st.invalidKey >= policy.InvalidKeyRejectThreshold {
					sev := SeverityHigh
					if st.invalidKey >= policy.InvalidKeyRejectThreshold*3 {
						sev = SeverityCritical
					}
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_invalid_key_brute:" + ip,
						Category:     CategoryBruteForce,
						Severity:     sev,
						Title:        fmt.Sprintf("疑似 API Key 字典爆破 / 失效脚本死循环 (%s)", ip),
						Summary:      fmt.Sprintf("该 IP 在窗口内累计发送 %d 次无效或禁用 Key 请求（阈值 %d）。", st.invalidKey, policy.InvalidKeyRejectThreshold),
						PlainExplain: "有外部脚本在拿大量无效/已封禁的 sk- 密钥反复试探你的接口，或者老客户客户端卡死循环疯狂重试（极耗网关 CPU）。",
						ActionGuide:  fmt.Sprintf("检查该 IP 是恶意扫描还是老客户忘换 Key；若属恶意可直接封禁：deny %s;。", ip),
						Target:       ip,
						MetricValue:  float64(st.invalidKey),
						Threshold:    float64(policy.InvalidKeyRejectThreshold),
						LastSeenAt:   st.lastSeen,
					})
				}
				if st.total >= policy.IPBurstRequestsThreshold {
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_cc_reject_flood:" + ip,
						Category:     CategoryDDoSFlood,
						Severity:     SeverityCritical,
						Title:        fmt.Sprintf("检测到单 IP 高频无效请求洪水攻击 (%s)", ip),
						Summary:      fmt.Sprintf("该 IP 被入口拦截高达 %d 次（阈值 %d）。", st.total, policy.IPBurstRequestsThreshold),
						PlainExplain: "典型的应用层 CC/DDoS 攻击或失控机器人，大量垃圾请求撞击入口防火墙。",
						ActionGuide:  fmt.Sprintf("建议立即在 Nginx 或 Cloudflare WAF 封堵 IP：deny %s;。", ip),
						Target:       ip,
						MetricValue:  float64(st.total),
						Threshold:    float64(policy.IPBurstRequestsThreshold),
						LastSeenAt:   st.lastSeen,
					})
				}
			}
			if deletedProbeTotal >= 200 {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_scanner_deleted_probe",
					Category:     CategoryScannerProbe,
					Severity:     SeverityWarning,
					Title:        fmt.Sprintf("废弃分组与非法模型撞库累计 %d 次", deletedProbeTotal),
					Summary:      "大量请求指向已被删除的分组（group_deleted）或未授权模型（model_not_allowed）。",
					PlainExplain: "说明外界有人在用字典枚举你站里隐藏的模型名/分组，或曾下架的旧渠道仍有客户端未下线。",
					ActionGuide:  "对照可疑 IP 榜排查来源，如为匿名扫描请开启 Cloudflare 拦截。",
					Target:       "Ingress Scanner",
					MetricValue:  float64(deletedProbeTotal),
					Threshold:    200,
					LastSeenAt:   now,
				})
			}
		} else {
			cancel()
		}
	}

	// C. 审计日志：登录 401/403 爆破 & 后台高危操作 (audit_logs)
	if has["audit_logs"] {
		qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		rows, err := db.QueryContext(qCtx, `
			SELECT COALESCE(client_ip, ''), COUNT(*)::bigint, MAX(created_at)
			FROM audit_logs
			WHERE created_at >= $1
			  AND action IN ('auth.login', 'auth.token.refresh')
			  AND status_code IN (401, 403, 429)
			  AND COALESCE(client_ip, '') <> ''
			GROUP BY 1
			HAVING COUNT(*) >= 15
			ORDER BY 2 DESC
			LIMIT 20`, since)
		if err == nil {
			for rows.Next() {
				var ip string
				var cnt int64
				var latest sql.NullTime
				if err := rows.Scan(&ip, &cnt, &latest); err != nil {
					continue
				}
				item := getIP(ip)
				if item != nil {
					item.Auth401Hits += cnt
					if latest.Valid && latest.Time.After(item.LastSeenAt) {
						item.LastSeenAt = latest.Time
					}
					addIPReason(item, fmt.Sprintf("登录/令牌接口连续失败 %d 次 (401/429)", cnt))
				}
				if cnt >= policy.BruteForce401Threshold {
					sev := SeverityHigh
					if cnt >= policy.BruteForce401Threshold*3 {
						sev = SeverityCritical
					}
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_auth_brute:" + ip,
						Category:     CategoryBruteForce,
						Severity:     sev,
						Title:        fmt.Sprintf("Sub2API 账号密码 / Token 爆破攻击 (%s)", ip),
						Summary:      fmt.Sprintf("IP %s 触发登录或续期鉴权失败 %d 次（阈值 %d）。", ip, cnt, policy.BruteForce401Threshold),
						PlainExplain: "攻击者在高频撞库猜测用户邮箱和密码，或者某个旧前端标签页卡死在疯狂刷新失效 Token。",
						ActionGuide:  fmt.Sprintf("建议确认 Nginx 已挂载 sub2api-risk-guard 认证限流，并将异常高频攻击 IP 加入黑名单：deny %s;。", ip),
						Target:       ip,
						MetricValue:  float64(cnt),
						Threshold:    float64(policy.BruteForce401Threshold),
						LastSeenAt:   latest.Time,
					})
				}
			}
			rows.Close()
		}
		cancel()

		// 最近后台高危管理操作
		qCtx2, cancel2 := context.WithTimeout(ctx, 4*time.Second)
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
			arows.Close()
			if deleteCount >= 20 {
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
		qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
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
			rows.Close()

			for domain, members := range domainGroups {
				if int64(len(members)) < policy.BulkRegisterDomainThreshold {
					continue
				}
				// 常见个人主流邮箱放宽 2 倍阈值，避免正常自然增长误报
				effectiveThresh := policy.BulkRegisterDomainThreshold
				if isCommonMailProvider(domain) {
					effectiveThresh *= 2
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
				if int64(len(members)) < policy.BulkRegisterPrefixThreshold {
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
					Summary:      fmt.Sprintf("同规律前缀账号在 %s 内新增 %d 个，疑似自动注册机。", resp.WindowLabel, len(members)),
					PlainExplain: "例如 bot001@、bot002@、bot003@... 这种规律性非常强的邮箱，几乎百分之百是自动注册机在刷号。",
					ActionGuide:  "立即在 Sub2API 注册设置中开启 Cloudflare Turnstile 验证码与同 IP 注册频率限制。",
					Target:       prefix + "*",
					MetricValue:  float64(len(members)),
					Threshold:    float64(policy.BulkRegisterPrefixThreshold),
					LastSeenAt:   latest,
				})
			}
			_ = totalNew
		}
		cancel()
	}

	// E. 资金异常变动：手动加款 / 大额兑换码 / 单用户异常消耗
	if has["redeem_codes"] {
		qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		rows, err := db.QueryContext(qCtx, `
			SELECT id, COALESCE(type, ''), COALESCE(value, 0), COALESCE(status, ''), COALESCE(used_by, 0),
			       COALESCE(used_at, created_at), COALESCE(notes, '')
			FROM redeem_codes
			WHERE created_at >= $1
			  AND (type = 'admin_balance' OR value >= $2)
			ORDER BY COALESCE(used_at, created_at) DESC
			LIMIT 25`, since, policy.HighValueRedeemUSDThreshold)
		if err == nil {
			var adminAdjustCount int64
			var adminAdjustTotal float64
			for rows.Next() {
				var id, usedBy int64
				var rtype, status, notes string
				var val float64
				var at time.Time
				if err := rows.Scan(&id, &rtype, &val, &status, &usedBy, &at, &notes); err != nil {
					continue
				}
				sev := SeverityWarning
				kind := "high_value_redeem"
				explain := fmt.Sprintf("监测到高额兑换码 #%d 变动（面值 $%.2f），请核实确系运营发卡活动。", id, val)
				if rtype == "admin_balance" {
					adminAdjustCount++
					adminAdjustTotal += val
					kind = "admin_balance_adjust"
					explain = "管理员人工调整用户余额（非在线支付自动入账）。若非你本人操作，说明管理账号存在越权或盗用风险！"
					if val >= policy.HighValueRedeemUSDThreshold || val < 0 {
						sev = SeverityHigh
					}
				} else if val >= policy.HighValueRedeemUSDThreshold*3 {
					sev = SeverityHigh
				}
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
			rows.Close()
			if adminAdjustCount >= 5 || adminAdjustTotal >= policy.HighValueRedeemUSDThreshold*5 {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_admin_balance_surge",
					Category:     CategoryFundAnomaly,
					Severity:     SeverityHigh,
					Title:        fmt.Sprintf("窗口内高频/大额后台人工调账 (%d 笔 · 合计 $%.2f)", adminAdjustCount, adminAdjustTotal),
					Summary:      fmt.Sprintf("%s内存在多笔 admin_balance 人工余额变动。", resp.WindowLabel),
					PlainExplain: "人工给用户加减余额是不经过支付网关直接发钱的高敏动作，需要确认是否为站长本人操作。",
					ActionGuide:  "核对「资金与支付异动」页签与 Sub2API 后台「用户管理 -> 余额记录」，如有非本人调账立即修改管理员密码。",
					Target:       "admin_balance",
					MetricValue:  adminAdjustTotal,
					Threshold:    policy.HighValueRedeemUSDThreshold * 5,
					LastSeenAt:   now,
				})
			}
		}
		cancel()
	}

	// F. 支付回调与订单异常 (payment_orders & payment_audit_logs)
	if has["payment_orders"] {
		qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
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
				explain := fmt.Sprintf("检测到单笔大额订单 #$%.2f，建议确认资金正常到账且无刷单欺诈。", amt)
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
			rows.Close()
			if failedCount > 0 {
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
		qCtx2, cancel2 := context.WithTimeout(ctx, 4*time.Second)
		crows, err2 := db.QueryContext(qCtx2, `
			SELECT COALESCE(client_ip, ''), COUNT(*)::bigint, MAX(created_at)
			FROM payment_orders
			WHERE created_at >= $1
			  AND status IN ('CANCELLED', 'EXPIRED')
			  AND COALESCE(client_ip, '') <> ''
			GROUP BY 1
			HAVING COUNT(*) >= $2
			ORDER BY 2 DESC
			LIMIT 15`, since, policy.PaymentCancelBurstThreshold)
		if err2 == nil {
			for crows.Next() {
				var ip string
				var cnt int64
				var latest time.Time
				if err := crows.Scan(&ip, &cnt, &latest); err != nil {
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
			crows.Close()
		}
		cancel2()
	}

	// G. API Key 多 IP 并发盗刷 & 单 IP / 单用户高频消耗 (usage_logs)
	if has["usage_logs"] {
		// 1. Key 多 IP 盗刷
		qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		rows, err := db.QueryContext(qCtx, `
			SELECT api_key_id, user_id,
			       COUNT(DISTINCT NULLIF(ip_address, ''))::bigint AS distinct_ips,
			       COUNT(*)::bigint AS reqs,
			       COALESCE(SUM(actual_cost), 0) AS cost_usd,
			       MAX(created_at) AS latest
			FROM usage_logs
			WHERE created_at >= $1 AND api_key_id > 0
			GROUP BY api_key_id, user_id
			HAVING COUNT(DISTINCT NULLIF(ip_address, '')) >= $2
			ORDER BY distinct_ips DESC, reqs DESC
			LIMIT 20`, since, policy.KeyMultiIPThreshold)
		if err == nil {
			for rows.Next() {
				var keyID, userID, distinctIPs, reqs int64
				var costUSD float64
				var latest time.Time
				if err := rows.Scan(&keyID, &userID, &distinctIPs, &reqs, &costUSD, &latest); err != nil {
					continue
				}
				resp.KeyAbuses = append(resp.KeyAbuses, KeyAbuseItem{
					APIKeyID:      keyID,
					UserID:        userID,
					DistinctIPs:   distinctIPs,
					Requests:      reqs,
					ActualCostUSD: costUSD,
					PlainExplain:  fmt.Sprintf("同一把 API Key (#%d) 短时间内从 %d 个不同国家/地区 IP 同时发起请求，极大概率已经泄漏或被转卖多人共享。", keyID, distinctIPs),
					LastSeenAt:    latest,
				})
				sev := SeverityWarning
				if distinctIPs >= policy.KeyMultiIPThreshold*2 || costUSD >= policy.HighCostUserUSDThreshold {
					sev = SeverityHigh
				}
				appendAlert(ThreatAlert{
					Fingerprint:  fmt.Sprintf("sub2_key_multi_ip:%d", keyID),
					Category:     CategoryKeyAbuse,
					Severity:     sev,
					Title:        fmt.Sprintf("API Key #%d 疑似泄漏或多人并发盗刷 (%d 个 IP)", keyID, distinctIPs),
					Summary:      fmt.Sprintf("用户 #%d 的 Key #%d 在 %s 内跨越 %d 个不同 IP，消耗 $%.2f（%d 次）。", userID, keyID, resp.WindowLabel, distinctIPs, costUSD, reqs),
					PlainExplain: "一把正常的个人 Key 通常只有 1-2 个固定 IP。突然同时从几十个 IP 并发请求，通常是 Key 传上 GitHub 泄漏或被拿去当共享号池二道贩卖。",
					ActionGuide:  "在 Sub2API 用户管理找到该用户与对应 Key ID，配置 IP 白名单或通知客户立即重置密钥。",
					Target:       fmt.Sprintf("Key #%d (User #%d)", keyID, userID),
					MetricValue:  float64(distinctIPs),
					Threshold:    float64(policy.KeyMultiIPThreshold),
					LastSeenAt:   latest,
				})
			}
			rows.Close()
		}
		cancel()

		// 2. 单用户高额消耗异常 (资金异动)
		qCtx2, cancel2 := context.WithTimeout(ctx, 5*time.Second)
		urows, err2 := db.QueryContext(qCtx2, `
			SELECT user_id, COUNT(*)::bigint, COALESCE(SUM(actual_cost), 0), MAX(created_at)
			FROM usage_logs
			WHERE created_at >= $1
			GROUP BY user_id
			HAVING COALESCE(SUM(actual_cost), 0) >= $2
			ORDER BY 3 DESC
			LIMIT 15`, since, policy.HighCostUserUSDThreshold)
		if err2 == nil {
			for urows.Next() {
				var uid, reqs int64
				var costUSD float64
				var latest time.Time
				if err := urows.Scan(&uid, &reqs, &costUSD, &latest); err != nil {
					continue
				}
				resp.FundAnomalies = append(resp.FundAnomalies, FundAnomalyItem{
					Source:       "sub2api_usage",
					Kind:         "high_spend_user",
					Subject:      fmt.Sprintf("User #%d", uid),
					AmountUSD:    costUSD,
					Detail:       fmt.Sprintf("%s内消耗 $%.2f（共 %d 次请求）", resp.WindowLabel, costUSD, reqs),
					PlainExplain: "单一用户在短窗口内高速烧钱。如果是正常大客户请忽略；如果是 0 元购/优惠号或 Key 被盗刷需及时止损。",
					Severity:     SeverityWarning,
					OccurredAt:   latest,
				})
			}
			urows.Close()
		}
		cancel2()

		// 3. 单 IP 疯狂高频请求 (入榜可疑 IP)
		qCtx3, cancel3 := context.WithTimeout(ctx, 5*time.Second)
		iprows, err3 := db.QueryContext(qCtx3, `
			SELECT COALESCE(ip_address, ''), COUNT(*)::bigint, MAX(created_at)
			FROM usage_logs
			WHERE created_at >= $1 AND COALESCE(ip_address, '') <> ''
			GROUP BY 1
			HAVING COUNT(*) >= $2
			ORDER BY 2 DESC
			LIMIT 15`, since, policy.IPBurstRequestsThreshold)
		if err3 == nil {
			for iprows.Next() {
				var ip string
				var reqs int64
				var latest time.Time
				if err := iprows.Scan(&ip, &reqs, &latest); err != nil {
					continue
				}
				item := getIP(ip)
				if item != nil {
					item.UsageRequests = reqs
					if latest.After(item.LastSeenAt) {
						item.LastSeenAt = latest
					}
					addIPReason(item, fmt.Sprintf("高频接口请求 (%d 次)", reqs))
				}
			}
			iprows.Close()
		}
		cancel3()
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

func queryRowTimeout(ctx context.Context, db *sql.DB, query string, dest ...any) error {
	qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	return db.QueryRowContext(qCtx, query).Scan(dest...)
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
	maxSevByCat := map[string]string{}
	for _, a := range alerts {
		if a.Acknowledged {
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
			fmt.Sprintf("可疑来源 IP 榜共 %d 个", len(resp.SuspiciousIPs)),
			"识别管理后台/用户登录 401 撞库、无效 sk- Key 字典枚举以及 OPS 触发的 429 拦截。",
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

// BuildGlossary 返回专为 Sub2API 新手站长编写的白话技术词典。
func BuildGlossary() []GlossaryEntry {
	return []GlossaryEntry{
		{
			Term:        "invalid_api_key / api_key_disabled",
			Category:    "爆破与客户端",
			PlainTitle:  "无效或已被停用的密钥访问",
			Explanation: "入口网关拒绝了带着不存在的 sk- Key 或已被你封禁的 Key 的请求。少量属于用户粘贴错了；短时间成千上万次则是脚本死循环或字典猜 Key。",
			ActionTip:   "在「可疑攻击 IP 榜」看来源 IP：若单 IP 暴涨，直接复制到 Nginx 拦截即可。",
		},
		{
			Term:        "auth.token.refresh / auth.login 401",
			Category:    "账号密码爆破",
			PlainTitle:  "登录或刷新令牌鉴权失败",
			Explanation: "Sub2API 审计日志记录到的 401 未授权尝试。正常人输错密码也就两三次，但爆破工具会每秒几十次不断试密码。",
			ActionTip:   "确认 Nginx 已开启认证接口 limit_req 限流，并对持续 401 来源 IP 封禁。",
		},
		{
			Term:        "group_deleted / model_not_allowed",
			Category:    "扫库与模型越权",
			PlainTitle:  "请求已删除分组或未授权模型",
			Explanation: "有客户端在请求你早已下架的旧分组，或有恶意脚本在试探你的站里是否偷偷开了未公开的高价模型。",
			ActionTip:   "如果是老客户没更新配置，通知对方修改分组名；若是陌生 IP 批量枚举则直接拦截。",
		},
		{
			Term:        "admin_balance (redeem_codes)",
			Category:    "资金安全",
			PlainTitle:  "后台人工调整余额记录",
			Explanation: "这是管理员在后台手工直接给某个用户加钱或扣钱生成的记录，不经过第三方支付收钱。黑客盗取管理员权限后最常偷改这个字段给自己无限印钱。",
			ActionTip:   "定期核对资金异动页签的每一笔 admin_balance，如果不是你或合伙人操作，立刻改后台密码和 APP_SECRET。",
		},
		{
			Term:        "payment_orders: FAILED / ORDER_RECOVERED",
			Category:    "支付与对账",
			PlainTitle:  "支付掉单、验签失败或补单恢复",
			Explanation: "FAILED 代表下单或收款回调彻底失败；ORDER_RECOVERED 表示回调没及时通、靠系统轮询主动查单追回。大量出现说明支付对接网络或密钥出了问题，也有人在打假回调探路。",
			ActionTip:   "检查支付插件的回调域名和私钥配置，避免客户付完款没自动到账引发客诉。",
		},
		{
			Term:        "concurrency_queue_depth / db_conn_waiting",
			Category:    "服务器性能",
			PlainTitle:  "并发坑位排队与数据库等锁",
			Explanation: "说明 Sub2API 当前并发连接全部占满，后续请求和数据库读写卡在队列门口等着被服务，很快会导致全站变慢或 504 网关超时。",
			ActionTip:   "优先排查是不是被 CC 洪水打满，再检查上游账号池是不是集体被 429 限制导致可用并发掉零。",
		},
		{
			Term:        "upstream_429 / upstream_529",
			Category:    "上游稳定性",
			PlainTitle:  "上游限流与过载拥堵错误",
			Explanation: "429 是上游嫌你请求太快限流了（TPM/RPM 到顶），529 则是官方服务器自身拥堵过载。这并不是你的服务器被黑，而是上游供货商暂时吃不下了。",
			ActionTip:   "在调度中心配合 429 平滑降权或补充更多可用上游渠道分流。",
		},
		{
			Term:        "Nginx 444 & limit_req",
			Category:    "网关防线",
			PlainTitle:  "静默掐断扫描探针与频率限流",
			Explanation: "444 是 Nginx 独有防御状态码——遇到扫描 .env/.git/wp-login.php 的黑客爬虫时直接掐断 TCP 连接、连一个字节的错误页都不回，极其省带宽和防御扫洞。",
			ActionTip:   "按本项目 docs/reverse-proxy.md 配置好 sub2api-risk-guard.conf 即可自动享受到这层防护。",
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

func buildIPPlainHint(item *SuspiciousIPItem) string {
	if item.OPSBlocked {
		return "此 IP 已因爆破后台密码被 OPS 自动 429 封锁，请配合 Nginx 彻底拉黑。"
	}
	if item.RejectHits >= 300 || item.InvalidKeyHits >= 100 {
		return "大量无效/禁用 Key 或拒绝请求撞击网关，极大概率为脚本扫库或客户脚本死循环。"
	}
	if item.Auth401Hits >= 30 {
		return "多次登录或刷新 Token 返回 401，建议重点盯防字典爆破账号密码。"
	}
	return "存在异常请求或高频订单操作特征，建议结合近期日志核实。"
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
