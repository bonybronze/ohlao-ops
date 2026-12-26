package security

import (
	"fmt"
	"strings"
	"time"
)

func (e *Engine) collectOPSLOCALRisks(
	policy SecurityPolicy,
	now time.Time,
	isTrustedIP func(string) bool,
	getIP func(string) *SuspiciousIPItem,
	addIPReason func(*SuspiciousIPItem, string),
	appendAlert func(ThreatAlert),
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
			failed := 0
			var failedNames []string
			for _, ch := range list {
				if !ch.MonitorEnabled {
					continue
				}
				if strings.TrimSpace(ch.LastError) != "" {
					failed++
					failedNames = append(failedNames, ch.Name)
				}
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
