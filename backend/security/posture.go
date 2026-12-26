package security

import (
	"fmt"
	"strings"
)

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
			"覆盖人工调账、高额卡密与异常高耗",
			"盯住 admin_balance 后台改余额、大额兑换与单户短时暴刷扣费等资金安全风险。",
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
			Summary:     boolCheckSummary(resp.Capabilities.Sub2APIConnected, fmt.Sprintf("已接入主站安全遥测（可用关键表 %d/8 张，严格只读查询不改数据）。", len(resp.Capabilities.AvailableTables)), "尚未连接 Sub2API 数据库，目前仅启用本机后台登录防护与采集连通检测；连接后即可监测 DDoS/注册/支付异常。"),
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
