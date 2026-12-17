package security

import (
	"encoding/json"
	"net"
	"net/netip"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
)

// SecurityPolicy 安全防护中心检测阈值与实时报警策略。
type SecurityPolicy struct {
	Enabled                     bool     `json:"enabled"`
	AutoNotify                  bool     `json:"auto_notify"`
	NotifyMinSeverity           string   `json:"notify_min_severity"` // critical | high | warning
	CooldownMinutes             int      `json:"cooldown_minutes"`
	CPUPercentThreshold         float64  `json:"cpu_percent_threshold"`
	MemoryPercentThreshold      float64  `json:"memory_percent_threshold"`
	QueueDepthThreshold         int      `json:"queue_depth_threshold"`
	DBWaitingThreshold          int      `json:"db_waiting_threshold"`
	BruteForce401Threshold      int64    `json:"brute_force_401_threshold"`
	InvalidKeyRejectThreshold   int64    `json:"invalid_key_reject_threshold"`
	IPBurstRequestsThreshold    int64    `json:"ip_burst_requests_threshold"`
	QPSAnomalyThreshold         float64  `json:"qps_anomaly_threshold"`
	BulkRegisterDomainThreshold int64    `json:"bulk_register_domain_threshold"`
	BulkRegisterPrefixThreshold int64    `json:"bulk_register_prefix_threshold"`
	HighCostUserUSDThreshold    float64  `json:"high_cost_user_usd_threshold"`
	HighValueRedeemUSDThreshold float64  `json:"high_value_redeem_usd_threshold"`
	PaymentCancelBurstThreshold int64    `json:"payment_cancel_burst_threshold"`
	LargePaymentUSDThreshold    float64  `json:"large_payment_usd_threshold"`
	KeyMultiIPThreshold         int64    `json:"key_multi_ip_threshold"`
	OPSBlockedLoginThreshold    int      `json:"ops_blocked_login_threshold"`
	RetainDays                  int      `json:"retain_days"`
	TrustedIPs                  []string `json:"trusted_ips"`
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
		KeyMultiIPThreshold:         8,
		OPSBlockedLoginThreshold:    5,
		RetainDays:                  30,
		TrustedIPs:                  []string{},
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
	p.TrustedIPs = NormalizeTrustedIPs(p.TrustedIPs)
	return p
}

// NormalizeTrustedIPs 规范化并验证可信 IP / CIDR 白名单条目，始终返回非 nil 切片。
func NormalizeTrustedIPs(raw []string) []string {
	out := []string{}
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		tokens := strings.FieldsFunc(entry, func(r rune) bool {
			return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t' || r == ' '
		})
		for _, tok := range tokens {
			norm := normalizeSingleTrustedEntry(tok)
			if norm == "" {
				continue
			}
			if _, exists := seen[norm]; exists {
				continue
			}
			seen[norm] = struct{}{}
			out = append(out, norm)
		}
	}
	return out
}

func normalizeSingleTrustedEntry(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "/") {
		if pfx, err := netip.ParsePrefix(s); err == nil {
			masked := pfx.Masked()
			if masked.Addr().Is4In6() {
				unmapped := masked.Addr().Unmap()
				bits := masked.Bits() - 96
				if bits >= 0 && bits <= 32 {
					return netip.PrefixFrom(unmapped, bits).Masked().String()
				}
			}
			return masked.String()
		}
		return ""
	}
	if addr, ok := parseSecurityIP(s); ok {
		return addr.String()
	}
	return ""
}

func parseSecurityIP(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, false
	}
	if idx := strings.IndexByte(s, '/'); idx > 0 {
		if pfx, err := netip.ParsePrefix(s); err == nil {
			return pfx.Addr().Unmap(), true
		}
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap(), true
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		if addr, err2 := netip.ParseAddr(host); err2 == nil {
			return addr.Unmap(), true
		}
	}
	return netip.Addr{}, false
}

// cloudflareEdgePrefixes lists official Cloudflare IPv4/IPv6 edge egress/proxy ranges
// used to avoid mistaking CF Worker / CDN IP rotation for multi-user API key leakage.
var cloudflareEdgePrefixes = mustParsePrefixes([]string{
	"173.245.48.0/20",
	"103.21.244.0/22",
	"103.22.200.0/22",
	"103.31.4.0/22",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"162.158.0.0/15",
	"104.16.0.0/12",
	"172.64.0.0/13",
	"131.0.72.0/22",
	"2400:cb00::/32",
	"2606:4700::/32",
	"2803:f800::/32",
	"2405:b500::/32",
	"2405:8100::/32",
	"2a06:98c0::/29",
	"2c0f:f248::/32",
})

func mustParsePrefixes(cidrs []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		if pfx, err := netip.ParsePrefix(c); err == nil {
			out = append(out, pfx.Masked())
		}
	}
	return out
}

// IsCloudflareEdgeIP reports whether rawIP falls inside official Cloudflare edge ranges.
func IsCloudflareEdgeIP(rawIP string) bool {
	addr, ok := parseSecurityIP(rawIP)
	if !ok {
		return false
	}
	for _, pfx := range cloudflareEdgePrefixes {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}

// ipSubnetKey groups IPs into /24 (IPv4) or /48 (IPv6) buckets so dynamic residential/mobile
// IP rotation within the same local ISP block is not over-counted as distinct leaked locations.
func ipSubnetKey(rawIP string) string {
	addr, ok := parseSecurityIP(rawIP)
	if !ok {
		return strings.TrimSpace(rawIP)
	}
	if addr.Is4() {
		return netip.PrefixFrom(addr, 24).Masked().String()
	}
	return netip.PrefixFrom(addr, 48).Masked().String()
}

// TrustedIPMatcher 判定请求 IP 是否属于本机环回或已配置的可信白名单（单 IP / CIDR）。
type TrustedIPMatcher struct {
	addrs    map[netip.Addr]struct{}
	prefixes []netip.Prefix
}

// NewTrustedIPMatcher 合并策略与环境变量 OPS_SECURITY_TRUSTED_IPS 构建只读白名单匹配器。
func NewTrustedIPMatcher(policyIPs []string, envRaw string) *TrustedIPMatcher {
	m := &TrustedIPMatcher{
		addrs: make(map[netip.Addr]struct{}),
	}
	combined := NormalizeTrustedIPs(append(append([]string(nil), policyIPs...), envRaw))
	for _, entry := range combined {
		if strings.Contains(entry, "/") {
			if pfx, err := netip.ParsePrefix(entry); err == nil {
				m.prefixes = append(m.prefixes, pfx.Masked())
			}
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil {
			m.addrs[addr.Unmap()] = struct{}{}
		}
	}
	return m
}

// Match 当 IP 为本机环回地址或命中白名单单 IP / CIDR 时返回 true。
func (m *TrustedIPMatcher) Match(rawIP string) bool {
	addr, ok := parseSecurityIP(rawIP)
	if !ok {
		return false
	}
	if addr.IsLoopback() {
		return true
	}
	if m == nil {
		return false
	}
	if _, ok := m.addrs[addr]; ok {
		return true
	}
	for _, pfx := range m.prefixes {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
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
