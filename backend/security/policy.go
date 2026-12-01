package security

import (
	"encoding/json"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
)

// SecurityPolicy 安全防护中心检测阈值与实时报警策略。
type SecurityPolicy struct {
	Enabled                     bool    `json:"enabled"`
	AutoNotify                  bool    `json:"auto_notify"`
	NotifyMinSeverity           string  `json:"notify_min_severity"` // critical | high | warning
	CooldownMinutes             int     `json:"cooldown_minutes"`
	CPUPercentThreshold         float64 `json:"cpu_percent_threshold"`
	MemoryPercentThreshold      float64 `json:"memory_percent_threshold"`
	QueueDepthThreshold         int     `json:"queue_depth_threshold"`
	DBWaitingThreshold          int     `json:"db_waiting_threshold"`
	BruteForce401Threshold      int64   `json:"brute_force_401_threshold"`
	InvalidKeyRejectThreshold   int64   `json:"invalid_key_reject_threshold"`
	IPBurstRequestsThreshold    int64   `json:"ip_burst_requests_threshold"`
	QPSAnomalyThreshold         float64 `json:"qps_anomaly_threshold"`
	BulkRegisterDomainThreshold int64   `json:"bulk_register_domain_threshold"`
	BulkRegisterPrefixThreshold int64   `json:"bulk_register_prefix_threshold"`
	HighCostUserUSDThreshold    float64 `json:"high_cost_user_usd_threshold"`
	HighValueRedeemUSDThreshold float64 `json:"high_value_redeem_usd_threshold"`
	PaymentCancelBurstThreshold int64   `json:"payment_cancel_burst_threshold"`
	LargePaymentUSDThreshold    float64 `json:"large_payment_usd_threshold"`
	KeyMultiIPThreshold         int64   `json:"key_multi_ip_threshold"`
	OPSBlockedLoginThreshold    int     `json:"ops_blocked_login_threshold"`
	RetainDays                  int     `json:"retain_days"`
}

func DefaultPolicy() SecurityPolicy {
	return SecurityPolicy{
		Enabled:                     true,
		AutoNotify:                  true,
		NotifyMinSeverity:           SeverityHigh,
		CooldownMinutes:             15,
		CPUPercentThreshold:         85,
		MemoryPercentThreshold:      88,
		QueueDepthThreshold:         40,
		DBWaitingThreshold:          5,
		BruteForce401Threshold:      60,
		InvalidKeyRejectThreshold:   80,
		IPBurstRequestsThreshold:    600,
		QPSAnomalyThreshold:         80,
		BulkRegisterDomainThreshold: 5,
		BulkRegisterPrefixThreshold: 4,
		HighCostUserUSDThreshold:    50,
		HighValueRedeemUSDThreshold: 100,
		PaymentCancelBurstThreshold: 5,
		LargePaymentUSDThreshold:    500,
		KeyMultiIPThreshold:         5,
		OPSBlockedLoginThreshold:    5,
		RetainDays:                  30,
	}
}

func (p SecurityPolicy) WithDefaults() SecurityPolicy {
	d := DefaultPolicy()
	p.NotifyMinSeverity = strings.ToLower(strings.TrimSpace(p.NotifyMinSeverity))
	switch p.NotifyMinSeverity {
	case SeverityCritical, SeverityHigh, SeverityWarning:
	default:
		p.NotifyMinSeverity = d.NotifyMinSeverity
	}
	if p.CooldownMinutes <= 0 {
		p.CooldownMinutes = d.CooldownMinutes
	}
	if p.CPUPercentThreshold <= 0 || p.CPUPercentThreshold > 100 {
		p.CPUPercentThreshold = d.CPUPercentThreshold
	}
	if p.MemoryPercentThreshold <= 0 || p.MemoryPercentThreshold > 100 {
		p.MemoryPercentThreshold = d.MemoryPercentThreshold
	}
	if p.QueueDepthThreshold <= 0 {
		p.QueueDepthThreshold = d.QueueDepthThreshold
	}
	if p.DBWaitingThreshold <= 0 {
		p.DBWaitingThreshold = d.DBWaitingThreshold
	}
	if p.BruteForce401Threshold <= 0 {
		p.BruteForce401Threshold = d.BruteForce401Threshold
	}
	if p.InvalidKeyRejectThreshold <= 0 {
		p.InvalidKeyRejectThreshold = d.InvalidKeyRejectThreshold
	}
	if p.IPBurstRequestsThreshold <= 0 {
		p.IPBurstRequestsThreshold = d.IPBurstRequestsThreshold
	}
	if p.QPSAnomalyThreshold <= 0 {
		p.QPSAnomalyThreshold = d.QPSAnomalyThreshold
	}
	if p.BulkRegisterDomainThreshold <= 1 {
		p.BulkRegisterDomainThreshold = d.BulkRegisterDomainThreshold
	}
	if p.BulkRegisterPrefixThreshold <= 1 {
		p.BulkRegisterPrefixThreshold = d.BulkRegisterPrefixThreshold
	}
	if p.HighCostUserUSDThreshold <= 0 {
		p.HighCostUserUSDThreshold = d.HighCostUserUSDThreshold
	}
	if p.HighValueRedeemUSDThreshold <= 0 {
		p.HighValueRedeemUSDThreshold = d.HighValueRedeemUSDThreshold
	}
	if p.PaymentCancelBurstThreshold <= 1 {
		p.PaymentCancelBurstThreshold = d.PaymentCancelBurstThreshold
	}
	if p.LargePaymentUSDThreshold <= 0 {
		p.LargePaymentUSDThreshold = d.LargePaymentUSDThreshold
	}
	if p.KeyMultiIPThreshold <= 1 {
		p.KeyMultiIPThreshold = d.KeyMultiIPThreshold
	}
	if p.OPSBlockedLoginThreshold <= 0 {
		p.OPSBlockedLoginThreshold = d.OPSBlockedLoginThreshold
	}
	if p.RetainDays <= 0 {
		p.RetainDays = d.RetainDays
	}
	return p
}

func LoadPolicy(store *storage.SecurityStore) SecurityPolicy {
	if store == nil {
		return DefaultPolicy()
	}
	raw, err := store.GetPolicyJSON()
	if err != nil || strings.TrimSpace(raw) == "" {
		return DefaultPolicy()
	}
	var out SecurityPolicy
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return DefaultPolicy()
	}
	return out.WithDefaults()
}

func SavePolicy(store *storage.SecurityStore, in SecurityPolicy) (SecurityPolicy, error) {
	cleaned := in.WithDefaults()
	if store == nil {
		return cleaned, nil
	}
	buf, err := json.Marshal(cleaned)
	if err != nil {
		return cleaned, err
	}
	return cleaned, store.SavePolicyJSON(string(buf))
}

func severityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case SeverityCritical:
		return 4
	case SeverityHigh:
		return 3
	case SeverityWarning:
		return 2
	default:
		return 1
	}
}

func severityMeetsMin(sev, minSev string) bool {
	return severityRank(sev) >= severityRank(minSev)
}

func EventForCategory(category string) storage.NotificationEvent {
	switch category {
	case CategoryFundAnomaly, CategoryPaymentAnomaly:
		return storage.EventSecurityFundAnomaly
	case CategoryDDoSFlood, CategoryBruteForce, CategoryScannerProbe:
		return storage.EventSecurityTrafficAttack
	default:
		return storage.EventSecurityAlert
	}
}

func CategoryLabel(category string) string {
	switch category {
	case CategoryServerAnomaly:
		return "服务器异常"
	case CategoryDDoSFlood:
		return "DDoS / 疯狂请求"
	case CategoryBruteForce:
		return "字典爆破"
	case CategoryBulkRegister:
		return "恶意 / 批量注册"
	case CategoryFundAnomaly:
		return "资金异常变动"
	case CategoryPaymentAnomaly:
		return "支付回调异常"
	case CategoryKeyAbuse:
		return "Key 盗刷复用"
	case CategoryAdminAudit:
		return "高危管理审计"
	case CategoryScannerProbe:
		return "扫描探针撞库"
	default:
		return "安全风险"
	}
}
