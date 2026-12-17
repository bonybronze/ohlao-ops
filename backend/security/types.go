package security

import "time"

// 安全维度分类常量。
const (
	CategoryServerAnomaly  = "server_anomaly"
	CategoryDDoSFlood      = "ddos_flood"
	CategoryBruteForce     = "brute_force"
	CategoryBulkRegister   = "bulk_register"
	CategoryFundAnomaly    = "fund_anomaly"
	CategoryPaymentAnomaly = "payment_anomaly"
	CategoryKeyAbuse       = "key_abuse"
	CategoryAdminAudit     = "admin_audit"
	CategoryScannerProbe   = "scanner_probe"
)

// 威胁严重度常量（从高到低）。
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityWarning  = "warning"
	SeverityInfo     = "info"
)

type SourceCapabilities struct {
	Sub2APIConnected bool     `json:"sub2api_connected"`
	Sub2APIError     string   `json:"sub2api_error,omitempty"`
	AvailableTables  []string `json:"available_tables,omitempty"`
	MissingTables    []string `json:"missing_tables,omitempty"`
}

type DefenseCard struct {
	Category     string `json:"category"`
	Label        string `json:"label"`
	Status       string `json:"status"` // healthy | warning | critical | degraded
	AlertCount   int    `json:"alert_count"`
	PrimaryValue string `json:"primary_value"`
	SubText      string `json:"sub_text"`
	PlainTip     string `json:"plain_tip"`
}

type ThreatAlert struct {
	ID               uint       `json:"id,omitempty"`
	Fingerprint      string     `json:"fingerprint"`
	Category         string     `json:"category"`
	CategoryLabel    string     `json:"category_label"`
	Severity         string     `json:"severity"`
	Title            string     `json:"title"`
	Summary          string     `json:"summary"`
	PlainExplain     string     `json:"plain_explain"`
	ActionGuide      string     `json:"action_guide"`
	Target           string     `json:"target,omitempty"`
	TargetAccounts   []string   `json:"target_accounts,omitempty"`
	SourceIPs        []string   `json:"source_ips,omitempty"`
	SamplePath       string     `json:"sample_path,omitempty"`
	SampleUserAgent  string     `json:"sample_user_agent,omitempty"`
	NginxDenySnippet string     `json:"nginx_deny_snippet,omitempty"`
	MetricValue      float64    `json:"metric_value"`
	Threshold        float64    `json:"threshold"`
	OccurrenceCount  int64      `json:"occurrence_count"`
	Acknowledged     bool       `json:"acknowledged"`
	FirstSeenAt      time.Time  `json:"first_seen_at"`
	LastSeenAt       time.Time  `json:"last_seen_at"`
	NotifiedAt       *time.Time `json:"notified_at,omitempty"`
}

type SuspiciousIPItem struct {
	ClientIP            string    `json:"client_ip"`
	TotalHits           int64     `json:"total_hits"`
	RejectHits          int64     `json:"reject_hits"`
	Auth401Hits         int64     `json:"auth_401_hits"`
	LoginSuccessHits    int64     `json:"login_success_hits,omitempty"`
	InvalidKeyHits      int64     `json:"invalid_key_hits"`
	DisabledKeyHits     int64     `json:"disabled_key_hits,omitempty"`
	MissingKeyHits      int64     `json:"missing_key_hits,omitempty"`
	DistinctKeyCount    int64     `json:"distinct_key_count,omitempty"`
	DistinctUserCount   int64     `json:"distinct_user_count,omitempty"`
	MatchedUserCount    int64     `json:"matched_user_count,omitempty"`
	DisabledTargetCount int64     `json:"disabled_target_count,omitempty"`
	DeletedKeyHits      int64     `json:"deleted_key_hits,omitempty"`
	ActiveMinutes       int64     `json:"active_minutes,omitempty"`
	PeakHitsPerMin      int64     `json:"peak_hits_per_min,omitempty"`
	HistoricalUsage30d  int64     `json:"historical_usage_30d,omitempty"`
	RouteFamilies       []string  `json:"route_families,omitempty"`
	TargetAccounts      []string  `json:"target_accounts,omitempty"`
	KnownAuditUsers     []string  `json:"known_audit_users,omitempty"`
	SamplePath          string    `json:"sample_path,omitempty"`
	SampleUserAgent     string    `json:"sample_user_agent,omitempty"`
	GroupDeletedHits    int64     `json:"group_deleted_hits"`
	ModelNotAllowedHits int64     `json:"model_not_allowed_hits"`
	UsageRequests       int64     `json:"usage_requests"`
	OPSLoginFailures    int       `json:"ops_login_failures"`
	OPSBlocked          bool      `json:"ops_blocked"`
	RiskLevel           string    `json:"risk_level"`
	VerdictKind         string    `json:"verdict_kind,omitempty"`
	StatusLabel         string    `json:"status_label"`
	Reasons             []string  `json:"reasons"`
	PlainHint           string    `json:"plain_hint"`
	NginxDenySnippet    string    `json:"nginx_deny_snippet"`
	LastSeenAt          time.Time `json:"last_seen_at"`
}

type FundAnomalyItem struct {
	Source       string    `json:"source"`
	Kind         string    `json:"kind"`
	Subject      string    `json:"subject"`
	AmountUSD    float64   `json:"amount_usd"`
	Detail       string    `json:"detail"`
	PlainExplain string    `json:"plain_explain"`
	Severity     string    `json:"severity"`
	OccurredAt   time.Time `json:"occurred_at"`
}

type PaymentAnomalyItem struct {
	OrderID      int64     `json:"order_id,omitempty"`
	Kind         string    `json:"kind"`
	Status       string    `json:"status"`
	PaymentType  string    `json:"payment_type,omitempty"`
	ClientIP     string    `json:"client_ip,omitempty"`
	UserMasked   string    `json:"user_masked,omitempty"`
	Amount       float64   `json:"amount"`
	RefundAmount float64   `json:"refund_amount,omitempty"`
	Detail       string    `json:"detail"`
	PlainExplain string    `json:"plain_explain"`
	Severity     string    `json:"severity"`
	OccurredAt   time.Time `json:"occurred_at"`
}

type BulkRegisterCluster struct {
	ClusterType  string    `json:"cluster_type"` // domain | prefix | burst
	Pattern      string    `json:"pattern"`
	AccountCount int64     `json:"account_count"`
	SampleEmails []string  `json:"sample_emails,omitempty"`
	PlainExplain string    `json:"plain_explain"`
	Severity     string    `json:"severity"`
	LatestAt     time.Time `json:"latest_at"`
}

type AdminAuditItem struct {
	ActorMasked string    `json:"actor_masked"`
	Action      string    `json:"action"`
	Path        string    `json:"path"`
	ClientIP    string    `json:"client_ip"`
	StatusCode  int       `json:"status_code"`
	PlainLabel  string    `json:"plain_label"`
	CreatedAt   time.Time `json:"created_at"`
}

type KeyAbuseItem struct {
	APIKeyID      int64     `json:"api_key_id"`
	APIKeyName    string    `json:"api_key_name,omitempty"`
	UserID        int64     `json:"user_id"`
	UserEmail     string    `json:"user_email,omitempty"`
	DistinctIPs   int64     `json:"distinct_ips"`
	Requests      int64     `json:"requests"`
	ActualCostUSD float64   `json:"actual_cost_usd"`
	PlainExplain  string    `json:"plain_explain"`
	LastSeenAt    time.Time `json:"last_seen_at"`
}

type ServerHealthSnapshot struct {
	SampledAt             *time.Time `json:"sampled_at,omitempty"`
	Healthy               bool       `json:"healthy"`
	CPUUsagePercent       float64    `json:"cpu_usage_percent"`
	MemoryUsagePercent    float64    `json:"memory_usage_percent"`
	DBOK                  bool       `json:"db_ok"`
	RedisOK               bool       `json:"redis_ok"`
	DBConnWaiting         int        `json:"db_conn_waiting"`
	ConcurrencyQueueDepth int        `json:"concurrency_queue_depth"`
	GoroutineCount        int        `json:"goroutine_count"`
	QPS                   float64    `json:"qps"`
	Upstream429Count      int64      `json:"upstream_429_count"`
	Upstream529Count      int64      `json:"upstream_529_count"`
	OPSMemAllocMB         float64    `json:"ops_mem_alloc_mb"`
	OPSGoroutines         int        `json:"ops_goroutines"`
}

type PostureCheck struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Status      string `json:"status"` // pass | warn | fail
	Summary     string `json:"summary"`
	BeginnerTip string `json:"beginner_tip"`
}

type GlossaryEntry struct {
	Term        string `json:"term"`
	Category    string `json:"category"`
	PlainTitle  string `json:"plain_title"`
	Explanation string `json:"explanation"`
	ActionTip   string `json:"action_tip"`
}

type OverviewResponse struct {
	GeneratedAt       time.Time             `json:"generated_at"`
	Window            string                `json:"window"`
	WindowLabel       string                `json:"window_label"`
	Score             int                   `json:"score"`
	OverallStatus     string                `json:"overall_status"` // healthy | attention | critical
	CriticalCount     int                   `json:"critical_count"`
	HighCount         int                   `json:"high_count"`
	WarningCount      int                   `json:"warning_count"`
	ActiveAlertCount  int                   `json:"active_alert_count"`
	Capabilities      SourceCapabilities    `json:"capabilities"`
	Policy            SecurityPolicy        `json:"policy"`
	ServerHealth      ServerHealthSnapshot  `json:"server_health"`
	DefenseCards      []DefenseCard         `json:"defense_cards"`
	Alerts            []ThreatAlert         `json:"alerts"`
	SuspiciousIPs     []SuspiciousIPItem    `json:"suspicious_ips"`
	FundAnomalies     []FundAnomalyItem     `json:"fund_anomalies"`
	PaymentAnomalies  []PaymentAnomalyItem  `json:"payment_anomalies"`
	BulkRegistrations []BulkRegisterCluster `json:"bulk_registrations"`
	KeyAbuses         []KeyAbuseItem        `json:"key_abuses"`
	AdminAudits       []AdminAuditItem      `json:"admin_audits"`
	PostureChecks     []PostureCheck        `json:"posture_checks"`
	Glossary          []GlossaryEntry       `json:"glossary"`
}
