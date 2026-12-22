package config

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

type Config struct {
	App           AppConfig           `mapstructure:"app" yaml:"app" json:"app"`
	Server        ServerConfig        `mapstructure:"server" yaml:"server" json:"server"`
	Database      DatabaseConfig      `mapstructure:"database" yaml:"database" json:"database"`
	Security      SecurityConfig      `mapstructure:"security" yaml:"security" json:"security"`
	Accounting    AccountingConfig    `mapstructure:"accounting" yaml:"accounting" json:"accounting"`
	Auth          AuthConfig          `mapstructure:"auth" yaml:"auth" json:"auth"`
	Scheduler     SchedulerConfig     `mapstructure:"scheduler" yaml:"scheduler" json:"scheduler"`
	Notifications NotificationsConfig `mapstructure:"notifications" yaml:"notifications" json:"notifications"`
	Proxy         ProxyConfig         `mapstructure:"proxy" yaml:"proxy" json:"proxy"`
	Upstream      UpstreamConfig      `mapstructure:"upstream" yaml:"upstream" json:"upstream"`
	Instances     InstancesConfig     `mapstructure:"instances" yaml:"instances" json:"-"`
	Backup        BackupConfig        `mapstructure:"backup" yaml:"backup" json:"backup"`
	Log           LogConfig           `mapstructure:"log" yaml:"log" json:"log"`
}

type AppConfig struct {
	ShowInstanceOverview bool   `mapstructure:"showInstanceOverview" yaml:"showInstanceOverview" json:"showInstanceOverview"`
	Title                string `mapstructure:"title" yaml:"title" json:"title"`
	NotificationPrefix   string `mapstructure:"notificationPrefix" yaml:"notificationPrefix" json:"notificationPrefix"`
	RepoURL              string `mapstructure:"repoURL" yaml:"repoURL" json:"repoURL"`
	LatestReleaseURL     string `mapstructure:"latestReleaseURL" yaml:"latestReleaseURL" json:"latestReleaseURL"`
}

type ServerConfig struct {
	Port           int      `mapstructure:"port" yaml:"port" json:"port"`
	Mode           string   `mapstructure:"mode" yaml:"mode" json:"mode"`
	TrustedProxies []string `mapstructure:"trustedProxies" yaml:"trustedProxies" json:"trustedProxies"`
	BaseURL        string   `mapstructure:"baseURL" yaml:"baseURL" json:"baseURL"`
}

type DatabaseConfig struct {
	Driver       string `mapstructure:"driver" yaml:"driver" json:"driver"`
	Path         string `mapstructure:"path" yaml:"path" json:"path"`
	Host         string `mapstructure:"host" yaml:"host" json:"host"`
	Port         int    `mapstructure:"port" yaml:"port" json:"port"`
	User         string `mapstructure:"user" yaml:"user" json:"user"`
	Password     string `mapstructure:"password" yaml:"password" json:"password"`
	Name         string `mapstructure:"name" yaml:"name" json:"name"`
	SSLMode      string `mapstructure:"sslMode" yaml:"sslMode" json:"sslMode"`
	MaxOpenConns int    `mapstructure:"maxOpenConns" yaml:"maxOpenConns" json:"maxOpenConns"`
	MaxIdleConns int    `mapstructure:"maxIdleConns" yaml:"maxIdleConns" json:"maxIdleConns"`
}

const (
	DefaultQuotaCNYRateDefault = 1.0
	LocalQuotaCNYRateDefault   = 1.0
	OfficialUSDCNYRateDefault  = 7.25
)

// AccountingConfig is the legacy fallback for the Sub2API billing source.
// New deployments keep the endpoint with the owning instance instead.
type AccountingConfig struct {
	Sub2APIHost                  string   `mapstructure:"sub2APIHost" yaml:"sub2APIHost" json:"sub2APIHost"`
	Sub2APIPort                  int      `mapstructure:"sub2APIPort" yaml:"sub2APIPort" json:"sub2APIPort"`
	InternalUserEmails           []string `mapstructure:"internalUserEmails" yaml:"internalUserEmails" json:"internalUserEmails"`
	InternalUserEmailsConfigured bool     `mapstructure:"internalUserEmailsConfigured" yaml:"internalUserEmailsConfigured,omitempty" json:"internalUserEmailsConfigured,omitempty"`
	DefaultQuotaCNYRate          float64  `mapstructure:"defaultQuotaCNYRate" yaml:"defaultQuotaCNYRate,omitempty" json:"defaultQuotaCNYRate"`
	LocalQuotaCNYRate            float64  `mapstructure:"localQuotaCNYRate" yaml:"localQuotaCNYRate,omitempty" json:"localQuotaCNYRate"`
	OfficialUSDCNYRate           float64  `mapstructure:"officialUSDCNYRate" yaml:"officialUSDCNYRate,omitempty" json:"officialUSDCNYRate"`
}

func NormalizeQuotaCNYRate(v, fallback float64) float64 {
	if math.IsNaN(fallback) || math.IsInf(fallback, 0) || fallback < 0.001 || fallback > 100 {
		fallback = DefaultQuotaCNYRateDefault
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return fallback
	}
	if v < 0.001 {
		return 0.001
	}
	if v > 100 {
		return 100
	}
	return math.Round(v*1_000_000) / 1_000_000
}

func NormalizeOfficialUSDCNYRate(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return OfficialUSDCNYRateDefault
	}
	if v < 1 {
		return 1
	}
	if v > 50 {
		return 50
	}
	return math.Round(v*1_000_000) / 1_000_000
}

func (a AccountingConfig) WithDefaults() AccountingConfig {
	a.DefaultQuotaCNYRate = NormalizeQuotaCNYRate(a.DefaultQuotaCNYRate, DefaultQuotaCNYRateDefault)
	a.LocalQuotaCNYRate = NormalizeQuotaCNYRate(a.LocalQuotaCNYRate, LocalQuotaCNYRateDefault)
	a.OfficialUSDCNYRate = NormalizeOfficialUSDCNYRate(a.OfficialUSDCNYRate)
	return a
}

// NormalizeInternalUserEmails splits delimiter-separated entries, lowercases, and deduplicates emails.
func NormalizeInternalUserEmails(inputs []string) []string {
	emails := []string{}
	seen := make(map[string]bool, len(inputs))
	for _, raw := range inputs {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t' || r == ' '
		}) {
			email := strings.ToLower(strings.TrimSpace(part))
			if email == "" || seen[email] {
				continue
			}
			seen[email] = true
			emails = append(emails, email)
		}
	}
	return emails
}

func (d DatabaseConfig) ToStorageConfig() storage.DBConfig {
	return storage.DBConfig{
		Driver:       storage.DBDriver(d.Driver),
		Path:         d.Path,
		Host:         d.Host,
		Port:         d.Port,
		User:         d.User,
		Password:     d.Password,
		Name:         d.Name,
		SSLMode:      d.SSLMode,
		MaxOpenConns: d.MaxOpenConns,
		MaxIdleConns: d.MaxIdleConns,
	}
}

type SecurityConfig struct {
	// AppSecret 主密钥，用于 AES-GCM。优先从 APP_SECRET 环境变量读取。
	AppSecret string `mapstructure:"appSecret" yaml:"appSecret" json:"appSecret"`
}

// AuthConfig 后台单用户登录配置。
//
// Enabled = true（默认）时整套后台接口都需要管理员 token；只有健康检查、版本和登录入口免鉴权。
// 只有明确处于 loopback / 已有反代鉴权的内部部署，才应显式关闭。
//
// Enabled=true 时 Username/Password 是写死的管理员凭据，TokenSecret 用于签发 HMAC token。
// 如果 TokenSecret 为空，会回退使用 Security.AppSecret，保证有合理默认。
type AuthConfig struct {
	Enabled               bool   `mapstructure:"enabled" yaml:"enabled" json:"enabled"`
	Username              string `mapstructure:"username" yaml:"username" json:"username"`
	Password              string `mapstructure:"password" yaml:"password" json:"password"`
	PasswordConfigured    bool   `mapstructure:"-" yaml:"-" json:"passwordConfigured,omitempty"`
	TokenSecret           string `mapstructure:"tokenSecret" yaml:"tokenSecret" json:"tokenSecret"`
	TokenSecretConfigured bool   `mapstructure:"-" yaml:"-" json:"tokenSecretConfigured,omitempty"`
	SessionTTLHours       int    `mapstructure:"sessionTTLHours" yaml:"sessionTTLHours" json:"sessionTTLHours"`
}

type SchedulerConfig struct {
	BalanceCron         string                    `mapstructure:"balanceCron" yaml:"balanceCron" json:"balanceCron"`
	RateCron            string                    `mapstructure:"rateCron" yaml:"rateCron" json:"rateCron"`
	RateGuardCron       string                    `mapstructure:"rateGuardCron" yaml:"rateGuardCron" json:"rateGuardCron"`
	ModelSyncCron       string                    `mapstructure:"modelSyncCron" yaml:"modelSyncCron" json:"modelSyncCron"`
	ModelPlazaCron      string                    `mapstructure:"modelPlazaCron" yaml:"modelPlazaCron" json:"modelPlazaCron"`
	DailyAccountingCron string                    `mapstructure:"dailyAccountingCron" yaml:"dailyAccountingCron" json:"dailyAccountingCron"`
	DailyReconcileCron  string                    `mapstructure:"dailyReconcileCron" yaml:"dailyReconcileCron" json:"dailyReconcileCron"`
	Concurrency         int                       `mapstructure:"concurrency" yaml:"concurrency" json:"concurrency"`
	PriorityPresets     []SchedulerPriorityPreset `mapstructure:"priorityPresets" yaml:"priorityPresets" json:"priorityPresets"`
	CPUGuard            CPUGuardConfig            `mapstructure:"cpuGuard" yaml:"cpuGuard" json:"cpuGuard"`
	Adaptive            AdaptiveDispatchConfig    `mapstructure:"adaptive" yaml:"adaptive" json:"adaptive"`
	Retention           RetentionConfig           `mapstructure:"retention" yaml:"retention" json:"retention"`
}

type CPUGuardConfig struct {
	Enabled         bool    `mapstructure:"enabled" yaml:"enabled" json:"enabled"`
	IntervalSeconds int     `mapstructure:"intervalSeconds" yaml:"intervalSeconds" json:"intervalSeconds"`
	CPUThreshold    float64 `mapstructure:"cpuThreshold" yaml:"cpuThreshold" json:"cpuThreshold"`
	LoadThreshold   float64 `mapstructure:"loadThreshold" yaml:"loadThreshold" json:"loadThreshold"`
	CooldownSeconds int     `mapstructure:"cooldownSeconds" yaml:"cooldownSeconds" json:"cooldownSeconds"`
	RetentionDays   int     `mapstructure:"retentionDays" yaml:"retentionDays" json:"retentionDays"`
}

func (c CPUGuardConfig) WithDefaults() CPUGuardConfig {
	if c.IntervalSeconds <= 0 {
		c.IntervalSeconds = 60
	}
	if c.CPUThreshold <= 0 || c.CPUThreshold > 100 {
		c.CPUThreshold = 85
	}
	if c.LoadThreshold <= 0 {
		c.LoadThreshold = 3.2
	}
	if c.CooldownSeconds <= 0 {
		c.CooldownSeconds = 300
	}
	if c.RetentionDays <= 0 {
		c.RetentionDays = 7
	}
	return c
}

type AdaptiveDispatchConfig struct {
	Enabled                bool    `mapstructure:"enabled" yaml:"enabled" json:"enabled"`
	Cron                   string  `mapstructure:"cron" yaml:"cron" json:"cron"`
	Mode                   string  `mapstructure:"mode" yaml:"mode" json:"mode"`
	Preset                 string  `mapstructure:"preset" yaml:"preset" json:"preset"`
	PriorityProfile        string  `mapstructure:"priorityProfile" yaml:"priorityProfile" json:"priorityProfile"`
	EnabledGroupIDs        []int64 `mapstructure:"enabledGroupIds" yaml:"enabledGroupIds" json:"enabled_group_ids"`
	AutoPriority           bool    `mapstructure:"autoPriority" yaml:"autoPriority" json:"autoPriority"`
	AutoPause              bool    `mapstructure:"autoPause" yaml:"autoPause" json:"autoPause"`
	AutoRecover            bool    `mapstructure:"autoRecover" yaml:"autoRecover" json:"autoRecover"`
	BalanceGuardEnabled    bool    `mapstructure:"balanceGuardEnabled" yaml:"balanceGuardEnabled" json:"balance_guard_enabled"`
	HalfOpenProbeEnabled   bool    `mapstructure:"halfOpenProbeEnabled" yaml:"halfOpenProbeEnabled" json:"half_open_probe_enabled"`
	EmergencyManual        bool    `mapstructure:"emergencyManual" yaml:"emergencyManual" json:"emergencyManual"`
	EmergencyAuto          bool    `mapstructure:"emergencyAuto" yaml:"emergencyAuto" json:"emergencyAuto"`
	MinAvailablePerGroup   int     `mapstructure:"minAvailablePerGroup" yaml:"minAvailablePerGroup" json:"minAvailablePerGroup"`
	QueueGuardEnabled      bool    `mapstructure:"queueGuardEnabled" yaml:"queueGuardEnabled" json:"queueGuardEnabled"`
	QueueDepthThreshold    int64   `mapstructure:"queueDepthThreshold" yaml:"queueDepthThreshold" json:"queueDepthThreshold"`
	MinRequests1m          int64   `mapstructure:"minRequests1m" yaml:"minRequests1m" json:"minRequests1m"`
	ObserveErrors1m        int64   `mapstructure:"observeErrors1m" yaml:"observeErrors1m" json:"observeErrors1m"`
	ObserveErrorRate       float64 `mapstructure:"observeErrorRate" yaml:"observeErrorRate" json:"observeErrorRate"`
	DegradeErrors1m        int64   `mapstructure:"degradeErrors1m" yaml:"degradeErrors1m" json:"degradeErrors1m"`
	DegradeErrorRate       float64 `mapstructure:"degradeErrorRate" yaml:"degradeErrorRate" json:"degradeErrorRate"`
	OpenErrors1m           int64   `mapstructure:"openErrors1m" yaml:"openErrors1m" json:"openErrors1m"`
	OpenErrorRate          float64 `mapstructure:"openErrorRate" yaml:"openErrorRate" json:"openErrorRate"`
	DegradeConsecutive     int     `mapstructure:"degradeConsecutive" yaml:"degradeConsecutive" json:"degradeConsecutive"`
	OpenConsecutive        int     `mapstructure:"openConsecutive" yaml:"openConsecutive" json:"openConsecutive"`
	ProbeSuccesses1m       int64   `mapstructure:"probeSuccesses1m" yaml:"probeSuccesses1m" json:"probeSuccesses1m"`
	StableSuccesses15m     int64   `mapstructure:"stableSuccesses15m" yaml:"stableSuccesses15m" json:"stableSuccesses15m"`
	RecoveryErrorRate15m   float64 `mapstructure:"recoveryErrorRate15m" yaml:"recoveryErrorRate15m" json:"recoveryErrorRate15m"`
	GuardRecoveryMargin    float64 `mapstructure:"rateGuardRecoveryMargin" yaml:"rateGuardRecoveryMargin" json:"rateGuardRecoveryMargin"`
	ShortSlowMinRequests1m int64   `mapstructure:"shortSlowMinRequests1m" yaml:"shortSlowMinRequests1m" json:"shortSlowMinRequests1m"`
	ShortSlowTTFTP90Ms     int64   `mapstructure:"shortSlowTTFTP90Ms" yaml:"shortSlowTTFTP90Ms" json:"shortSlowTTFTP90Ms"`
	LongSlowMinRequests15m int64   `mapstructure:"longSlowMinRequests15m" yaml:"longSlowMinRequests15m" json:"longSlowMinRequests15m"`
	LongSlowTTFTP90Ms      int64   `mapstructure:"longSlowTTFTP90Ms" yaml:"longSlowTTFTP90Ms" json:"longSlowTTFTP90Ms"`
	ConfirmationSeconds    int     `mapstructure:"confirmationSeconds" yaml:"confirmationSeconds" json:"confirmationSeconds"`
	CooldownSeconds        int     `mapstructure:"cooldownSeconds" yaml:"cooldownSeconds" json:"cooldownSeconds"`
	ObservePriority        int64   `mapstructure:"observePriority" yaml:"observePriority" json:"observePriority"`
	DegradedPriority       int64   `mapstructure:"degradedPriority" yaml:"degradedPriority" json:"degradedPriority"`
	OpenPriority           int64   `mapstructure:"openPriority" yaml:"openPriority" json:"openPriority"`
	RunTimeoutSeconds      int     `mapstructure:"runTimeoutSeconds" yaml:"runTimeoutSeconds" json:"runTimeoutSeconds"`
}

func DefaultAdaptiveDispatchConfig() AdaptiveDispatchConfig {
	return AdaptiveDispatchConfig{
		Enabled:              true,
		Preset:               "balanced",
		AutoPriority:         true,
		AutoPause:            true,
		AutoRecover:          true,
		BalanceGuardEnabled:  true,
		HalfOpenProbeEnabled: false,
		MinAvailablePerGroup: 2,
		QueueGuardEnabled:    true,
		QueueDepthThreshold:  100,
	}.WithDefaults()
}

type SchedulerPriorityPreset struct {
	Label    string `mapstructure:"label" yaml:"label" json:"label"`
	Priority int64  `mapstructure:"priority" yaml:"priority" json:"priority"`
}

func DefaultSchedulerPriorityPresets() []SchedulerPriorityPreset {
	return []SchedulerPriorityPreset{
		{Label: "保供", Priority: 1},
		{Label: "高优先", Priority: 20},
		{Label: "正常", Priority: 100},
		{Label: "观察", Priority: 300},
		{Label: "备用", Priority: 999},
	}
}

func (s SchedulerConfig) WithDefaults() SchedulerConfig {
	if strings.TrimSpace(s.RateGuardCron) == "" {
		s.RateGuardCron = "45 */1 * * * *"
	}
	// 模型广场默认每小时抓一次（由 setDefaults 提供）；显式置空字符串表示关闭自动抓取。
	s.ModelPlazaCron = strings.TrimSpace(s.ModelPlazaCron)
	// Sub2API 账号 model_mapping 全量同步默认每 6 小时一次；显式置空字符串可关闭。
	s.ModelSyncCron = strings.TrimSpace(s.ModelSyncCron)
	if strings.TrimSpace(s.DailyReconcileCron) == "" {
		s.DailyReconcileCron = "0 1 3 * * *"
	}
	if strings.TrimSpace(s.DailyAccountingCron) == "" {
		s.DailyAccountingCron = "0 1 0 * * *"
	}
	if strings.TrimSpace(s.Retention.UsageRecordsCleanupCron) == "" {
		s.Retention.UsageRecordsCleanupCron = "0 25 4 * * *"
	}
	if s.Retention.UsageRecordsDays <= 0 {
		s.Retention.UsageRecordsDays = 7
	}
	presets := make([]SchedulerPriorityPreset, 0, len(s.PriorityPresets))
	for _, item := range s.PriorityPresets {
		label := strings.TrimSpace(item.Label)
		if label == "" {
			continue
		}
		priority := item.Priority
		if priority < 0 {
			priority = 0
		}
		if priority > 999 {
			priority = 999
		}
		presets = append(presets, SchedulerPriorityPreset{
			Label:    label,
			Priority: priority,
		})
		if len(presets) >= 20 {
			break
		}
	}
	if len(presets) == 0 {
		presets = DefaultSchedulerPriorityPresets()
	}
	s.PriorityPresets = presets
	s.CPUGuard = s.CPUGuard.WithDefaults()
	s.Adaptive = s.Adaptive.WithDefaults()
	return s
}

func (a AdaptiveDispatchConfig) WithDefaults() AdaptiveDispatchConfig {
	a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
	if a.Mode != "observe" && a.Mode != "priority" && a.Mode != "full" {
		a.Mode = "observe"
	}
	a.Preset = strings.ToLower(strings.TrimSpace(a.Preset))
	switch a.Preset {
	case "conservative", "balanced", "aggressive", "custom":
	default:
		a.Preset = "balanced"
	}
	a.PriorityProfile = strings.ToLower(strings.TrimSpace(a.PriorityProfile))
	if a.PriorityProfile != "performance" && a.PriorityProfile != "balanced" && a.PriorityProfile != "profit" {
		a.PriorityProfile = "profit"
	}
	if len(a.EnabledGroupIDs) > 0 {
		seen := make(map[int64]struct{}, len(a.EnabledGroupIDs))
		cleaned := make([]int64, 0, len(a.EnabledGroupIDs))
		for _, id := range a.EnabledGroupIDs {
			if id <= 0 {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			cleaned = append(cleaned, id)
		}
		a.EnabledGroupIDs = cleaned
	}
	if strings.TrimSpace(a.Cron) == "" {
		a.Cron = "*/30 * * * * *"
	}
	if a.MinRequests1m <= 0 {
		a.MinRequests1m = 10
	}
	if a.ObserveErrors1m <= 0 {
		a.ObserveErrors1m = 3
	}
	if a.ObserveErrorRate <= 0 || a.ObserveErrorRate > 1 {
		a.ObserveErrorRate = 0.10
	}
	if a.DegradeErrors1m <= 0 {
		a.DegradeErrors1m = 5
	}
	if a.DegradeErrorRate <= 0 || a.DegradeErrorRate > 1 {
		a.DegradeErrorRate = 0.20
	}
	if a.OpenErrors1m <= 0 {
		a.OpenErrors1m = 10
	}
	if a.OpenErrorRate <= 0 || a.OpenErrorRate > 1 {
		a.OpenErrorRate = 0.50
	}
	if a.DegradeConsecutive <= 0 {
		a.DegradeConsecutive = 3
	}
	if a.OpenConsecutive <= 0 {
		a.OpenConsecutive = 8
	}
	if a.ProbeSuccesses1m <= 0 {
		a.ProbeSuccesses1m = 3
	}
	if a.StableSuccesses15m <= 0 {
		a.StableSuccesses15m = 10
	}
	if a.RecoveryErrorRate15m <= 0 || a.RecoveryErrorRate15m > 1 {
		a.RecoveryErrorRate15m = 0.05
	}
	if a.GuardRecoveryMargin <= 0 {
		a.GuardRecoveryMargin = 0.01
	}
	if a.GuardRecoveryMargin > 100 {
		a.GuardRecoveryMargin = 100
	}
	if a.ShortSlowMinRequests1m <= 0 {
		a.ShortSlowMinRequests1m = 3
	}
	if a.ShortSlowTTFTP90Ms <= 0 {
		a.ShortSlowTTFTP90Ms = 20_000
	}
	if a.LongSlowMinRequests15m <= 0 {
		a.LongSlowMinRequests15m = 5
	}
	if a.LongSlowTTFTP90Ms <= 0 {
		a.LongSlowTTFTP90Ms = 12_000
	}
	if a.ConfirmationSeconds <= 0 {
		a.ConfirmationSeconds = 60
	}
	if a.ConfirmationSeconds > 3600 {
		a.ConfirmationSeconds = 3600
	}
	if a.CooldownSeconds <= 0 {
		a.CooldownSeconds = 300
	}
	if a.CooldownSeconds > 24*60*60 {
		a.CooldownSeconds = 24 * 60 * 60
	}
	if a.MinAvailablePerGroup <= 0 {
		a.MinAvailablePerGroup = 2
	}
	if a.MinAvailablePerGroup > 100 {
		a.MinAvailablePerGroup = 100
	}
	if a.QueueDepthThreshold <= 0 {
		a.QueueDepthThreshold = 100
	}
	if a.QueueDepthThreshold > 1_000_000 {
		a.QueueDepthThreshold = 1_000_000
	}
	a.ObservePriority = clampSchedulerPriority(a.ObservePriority, 300)
	a.DegradedPriority = clampSchedulerPriority(a.DegradedPriority, 600)
	a.OpenPriority = clampSchedulerPriority(a.OpenPriority, 999)
	if a.RunTimeoutSeconds <= 0 {
		a.RunTimeoutSeconds = 25
	}
	return a
}

func clampSchedulerPriority(value, fallback int64) int64 {
	if value <= 0 {
		value = fallback
	}
	if value > 999 {
		return 999
	}
	return value
}

// RetentionConfig 历史数据保留策略。
//
// 字段为 0 表示该表不清理，永久保留（默认 rate_change_logs 永远保留，是核心业务数据）。
// Cron 为空时不启动清理任务。
type RetentionConfig struct {
	Cron                    string `mapstructure:"cron" yaml:"cron" json:"cron"`
	MonitorLogsDays         int    `mapstructure:"monitorLogsDays" yaml:"monitorLogsDays" json:"monitorLogsDays"`
	BalanceSnapshotsDays    int    `mapstructure:"balanceSnapshotsDays" yaml:"balanceSnapshotsDays" json:"balanceSnapshotsDays"`
	NotificationLogsDays    int    `mapstructure:"notificationLogsDays" yaml:"notificationLogsDays" json:"notificationLogsDays"`
	AnnouncementsDays       int    `mapstructure:"announcementsDays" yaml:"announcementsDays" json:"announcementsDays"`
	AIAdvisorRunsDays       int    `mapstructure:"aiAdvisorRunsDays" yaml:"aiAdvisorRunsDays" json:"aiAdvisorRunsDays"`
	DispatchEventsDays      int    `mapstructure:"dispatchEventsDays" yaml:"dispatchEventsDays" json:"dispatchEventsDays"`
	CaptchaSnapshotsDays    int    `mapstructure:"captchaSnapshotsDays" yaml:"captchaSnapshotsDays" json:"captchaSnapshotsDays"`
	UsageRecordsCleanupCron string `mapstructure:"usageRecordsCleanupCron" yaml:"usageRecordsCleanupCron" json:"usageRecordsCleanupCron"`
	UsageRecordsDays        int    `mapstructure:"usageRecordsDays" yaml:"usageRecordsDays" json:"usageRecordsDays"`
}

// NotificationsConfig 通知去抖策略。所有字段都是"少烦我"取向，默认不丢消息只合并。
//
//   - BatchRateChanges：同次扫描中将多个分组的变化合并成 1 条消息，避免上游一次大调价
//     瞬间发出 30+ 条通知刷屏。默认 true。
//   - MinChangePct：涨跌幅 < X% 的 rate_changed 跳过推送（仍会写入 rate_change_logs）。
//     0 = 全发，对应原始行为。
//   - BalanceLowCooldownMinutes：同一渠道的 balance_low 在 X 分钟内不重复推送。
//     0 = 不冷却（每次扫描发现仍 < 阈值都发）。冷却状态持久化在数据库的
//     notification_cooldowns 表，跨重启生效。
//   - SendMaxAttempts：单条通知发送失败时最多尝试次数（含首次）。
//     1 = 不重试。重试采用指数退避：1s / 2s / 4s …，上限 30s。
type NotificationsConfig struct {
	BatchRateChanges                         bool    `mapstructure:"batchRateChanges" yaml:"batchRateChanges" json:"batchRateChanges"`
	MinChangePct                             float64 `mapstructure:"minChangePct" yaml:"minChangePct" json:"minChangePct"`
	BalanceLowEnabled                        bool    `mapstructure:"balanceLowEnabled" yaml:"balanceLowEnabled" json:"balanceLowEnabled"`
	BalanceLowCooldownMinutes                int     `mapstructure:"balanceLowCooldownMinutes" yaml:"balanceLowCooldownMinutes" json:"balanceLowCooldownMinutes"`
	RateMarginInversionCooldownMinutes       int     `mapstructure:"rateMarginInversionCooldownMinutes" yaml:"rateMarginInversionCooldownMinutes" json:"rateMarginInversionCooldownMinutes"`
	BalanceBurnRateEnabled                   bool    `mapstructure:"balanceBurnRateEnabled" yaml:"balanceBurnRateEnabled" json:"balanceBurnRateEnabled"`
	BalanceBurnRateWindowMinutes             int     `mapstructure:"balanceBurnRateWindowMinutes" yaml:"balanceBurnRateWindowMinutes" json:"balanceBurnRateWindowMinutes"`
	BalanceBurnRateMinDrop                   float64 `mapstructure:"balanceBurnRateMinDrop" yaml:"balanceBurnRateMinDrop" json:"balanceBurnRateMinDrop"`
	BalanceBurnRateMaxHours                  int     `mapstructure:"balanceBurnRateMaxHours" yaml:"balanceBurnRateMaxHours" json:"balanceBurnRateMaxHours"`
	ActiveGroupBalanceRiskEnabled            bool    `mapstructure:"activeGroupBalanceRiskEnabled" yaml:"activeGroupBalanceRiskEnabled" json:"activeGroupBalanceRiskEnabled"`
	ActiveGroupRemainingThresholdPct         float64 `mapstructure:"activeGroupRemainingThresholdPct" yaml:"activeGroupRemainingThresholdPct" json:"activeGroupRemainingThresholdPct"`
	SubscriptionDailyRemainingThresholdPct   float64 `mapstructure:"subscriptionDailyRemainingThresholdPct" yaml:"subscriptionDailyRemainingThresholdPct" json:"subscriptionDailyRemainingThresholdPct"`
	SubscriptionWeeklyRemainingThresholdPct  float64 `mapstructure:"subscriptionWeeklyRemainingThresholdPct" yaml:"subscriptionWeeklyRemainingThresholdPct" json:"subscriptionWeeklyRemainingThresholdPct"`
	SubscriptionMonthlyRemainingThresholdPct float64 `mapstructure:"subscriptionMonthlyRemainingThresholdPct" yaml:"subscriptionMonthlyRemainingThresholdPct" json:"subscriptionMonthlyRemainingThresholdPct"`
	SubscriptionExpiryThresholdHours         int     `mapstructure:"subscriptionExpiryThresholdHours" yaml:"subscriptionExpiryThresholdHours" json:"subscriptionExpiryThresholdHours"`
	SubscriptionAlertCooldownMinutes         int     `mapstructure:"subscriptionAlertCooldownMinutes" yaml:"subscriptionAlertCooldownMinutes" json:"subscriptionAlertCooldownMinutes"`
	SchedulerKeyErrorRateThresholdPct        float64 `mapstructure:"schedulerKeyErrorRateThresholdPct" yaml:"schedulerKeyErrorRateThresholdPct" json:"schedulerKeyErrorRateThresholdPct"`
	SchedulerKeyErrorMinRequests1m           int     `mapstructure:"schedulerKeyErrorMinRequests1m" yaml:"schedulerKeyErrorMinRequests1m" json:"schedulerKeyErrorMinRequests1m"`
	SchedulerKeyAlertCooldownMinutes         int     `mapstructure:"schedulerKeyAlertCooldownMinutes" yaml:"schedulerKeyAlertCooldownMinutes" json:"schedulerKeyAlertCooldownMinutes"`
	SecurityAlertCooldownMinutes             int     `mapstructure:"securityAlertCooldownMinutes" yaml:"securityAlertCooldownMinutes" json:"securityAlertCooldownMinutes"`
	QuietHoursEnabled                        bool    `mapstructure:"quietHoursEnabled" yaml:"quietHoursEnabled" json:"quietHoursEnabled"`
	QuietHoursStart                          string  `mapstructure:"quietHoursStart" yaml:"quietHoursStart" json:"quietHoursStart"`
	QuietHoursEnd                            string  `mapstructure:"quietHoursEnd" yaml:"quietHoursEnd" json:"quietHoursEnd"`
	RelevanceFilterEnabled                   bool    `mapstructure:"relevanceFilterEnabled" yaml:"relevanceFilterEnabled" json:"relevanceFilterEnabled"`
	AutopilotAlertCooldownMinutes            int     `mapstructure:"autopilotAlertCooldownMinutes" yaml:"autopilotAlertCooldownMinutes" json:"autopilotAlertCooldownMinutes"`
	MorningDigestCron                        string  `mapstructure:"morningDigestCron" yaml:"morningDigestCron" json:"morningDigestCron"`
	EveningDigestCron                        string  `mapstructure:"eveningDigestCron" yaml:"eveningDigestCron" json:"eveningDigestCron"`
	SendMaxAttempts                          int     `mapstructure:"sendMaxAttempts" yaml:"sendMaxAttempts" json:"sendMaxAttempts"`
}

type ProxyConfig struct {
	Enabled             bool   `mapstructure:"enabled" yaml:"enabled" json:"enabled"`
	VersionCheckEnabled bool   `mapstructure:"versionCheckEnabled" yaml:"versionCheckEnabled" json:"versionCheckEnabled"`
	Protocol            string `mapstructure:"protocol" yaml:"protocol" json:"protocol"`
	Host                string `mapstructure:"host" yaml:"host" json:"host"`
	Port                int    `mapstructure:"port" yaml:"port" json:"port"`
	Username            string `mapstructure:"username" yaml:"username" json:"username"`
	Password            string `mapstructure:"password" yaml:"password" json:"password"`
	PasswordConfigured  bool   `mapstructure:"-" yaml:"-" json:"passwordConfigured,omitempty"`
}

const (
	DefaultUpstreamTimeoutSeconds = 30
	DefaultUpstreamUserAgent      = "upstream-ops/0.1"
)

type UpstreamConfig struct {
	TimeoutSeconds                 int    `mapstructure:"timeoutSeconds" yaml:"timeoutSeconds" json:"timeoutSeconds"`
	UserAgent                      string `mapstructure:"userAgent" yaml:"userAgent" json:"userAgent"`
	MultiInstanceMonitoringEnabled bool   `mapstructure:"multiInstanceMonitoringEnabled" yaml:"multiInstanceMonitoringEnabled" json:"multiInstanceMonitoringEnabled"`
	CollectorRequireSecureLink     bool   `mapstructure:"collectorRequireSecureLink" yaml:"collectorRequireSecureLink" json:"collectorRequireSecureLink"`
}

// InstancesConfig stores credentials that belong to a platform instance rather
// than to the OPS accounting database connection.
type InstancesConfig struct {
	Main InstanceConfig `mapstructure:"main" yaml:"main" json:"-"`
}

type InstanceConfig struct {
	APIBaseURL   string `mapstructure:"apiBaseURL" yaml:"apiBaseURL" json:"-"`
	AdminAPIKey  string `mapstructure:"adminAPIKey" yaml:"adminAPIKey" json:"-"`
	DatabaseHost string `mapstructure:"databaseHost" yaml:"databaseHost" json:"-"`
	DatabasePort int    `mapstructure:"databasePort" yaml:"databasePort" json:"-"`
}

func (u UpstreamConfig) WithDefaults() UpstreamConfig {
	if u.TimeoutSeconds <= 0 {
		u.TimeoutSeconds = DefaultUpstreamTimeoutSeconds
	}
	if strings.TrimSpace(u.UserAgent) == "" {
		u.UserAgent = DefaultUpstreamUserAgent
	}
	return u
}

const (
	DefaultBackupObjectLine = "ops-self"
	DefaultBackupRemoteType = "r2"
	DefaultBackupRegion     = "auto"
	DefaultBackupPrefix     = "backups/ops-self"
)

type BackupConfig struct {
	ObjectLine string             `mapstructure:"objectLine" yaml:"objectLine" json:"objectLine"`
	Remote     BackupRemoteConfig `mapstructure:"remote" yaml:"remote" json:"remote"`
}

type BackupRemoteConfig struct {
	Enabled                   bool   `mapstructure:"enabled" yaml:"enabled" json:"enabled"`
	Provider                  string `mapstructure:"provider" yaml:"provider" json:"provider"`
	Endpoint                  string `mapstructure:"endpoint" yaml:"endpoint" json:"endpoint"`
	Region                    string `mapstructure:"region" yaml:"region" json:"region"`
	Bucket                    string `mapstructure:"bucket" yaml:"bucket" json:"bucket"`
	Prefix                    string `mapstructure:"prefix" yaml:"prefix" json:"prefix"`
	AccessKeyID               string `mapstructure:"accessKeyID" yaml:"accessKeyID" json:"accessKeyID"`
	SecretAccessKey           string `mapstructure:"secretAccessKey" yaml:"secretAccessKey" json:"secretAccessKey"`
	SecretAccessKeyConfigured bool   `mapstructure:"-" yaml:"-" json:"secretAccessKeyConfigured,omitempty"`
}

func (b BackupConfig) WithDefaults() BackupConfig {
	if strings.TrimSpace(b.ObjectLine) == "" {
		b.ObjectLine = DefaultBackupObjectLine
	}
	b.Remote = b.Remote.WithDefaults()
	return b
}

func (r BackupRemoteConfig) WithDefaults() BackupRemoteConfig {
	if strings.TrimSpace(r.Provider) == "" {
		r.Provider = DefaultBackupRemoteType
	}
	if strings.TrimSpace(r.Region) == "" {
		r.Region = DefaultBackupRegion
	}
	if strings.TrimSpace(r.Prefix) == "" {
		r.Prefix = DefaultBackupPrefix
	}
	return r
}

type LogConfig struct {
	Level  string `mapstructure:"level" yaml:"level" json:"level"`
	Format string `mapstructure:"format" yaml:"format" json:"format"`
}

// Load 读取 config.yaml（可选）+ APP_SECRET / * 环境变量覆盖。
//
// 关键映射：
//
//	APP_SECRET                       -> security.appSecret
//	DATABASE_DRIVER      -> database.driver
//	DATABASE_PATH        -> database.path
//	DATABASE_HOST        -> database.host
//	SERVER_PORT          -> server.port
//	SCHEDULER_BALANCECRON-> scheduler.balanceCron
func Load(path string) (*Config, error) {
	cfg, _, err := load(path, true, true)
	return cfg, err
}

func LoadWithPath(path string) (*Config, string, error) {
	return load(path, true, true)
}

func LoadFile(path string) (*Config, error) {
	cfg, _, err := load(path, false, false)
	return cfg, err
}

// LoadRuntime keeps editable settings file-owned, while authentication always
// follows the same environment overrides as startup. Never save this view.
func LoadRuntime(path string) (*Config, error) {
	cfg, _, err := load(path, false, true)
	return cfg, err
}

// AuthEnvironmentOverrides reports field ownership without exposing values.
// AutomaticEnv aliases retain their existing precedence over explicit bindings.
func AuthEnvironmentOverrides() map[string]string {
	fields := map[string][]string{
		"enabled":         {"AUTH_ENABLED"},
		"username":        {"AUTH_USERNAME", "ADMIN_USERNAME"},
		"password":        {"AUTH_PASSWORD", "ADMIN_PASSWORD"},
		"tokenSecret":     {"AUTH_TOKENSECRET", "AUTH_TOKEN_SECRET"},
		"sessionTTLHours": {"AUTH_SESSIONTTLHOURS"},
	}
	overrides := make(map[string]string)
	for field, names := range fields {
		for _, name := range names {
			if os.Getenv(name) != "" {
				overrides[field] = name
				break
			}
		}
	}
	return overrides
}

func load(path string, withEnv, withAuthEnv bool) (*Config, string, error) {
	v := viper.New()
	v.SetConfigType("yaml")

	if path != "" {
		v.SetConfigFile(path)
	} else {
		v.SetConfigName("config")
		for _, p := range configSearchPaths() {
			v.AddConfigPath(p)
		}
		v.AddConfigPath("/etc/upstream-ops")
	}

	setDefaults(v)

	if withEnv {
		v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
		v.AutomaticEnv()
		_ = v.BindEnv("app.title", "APP_TITLE")
		// APP_SECRET 是独立约定的环境变量名，不带前缀。
		_ = v.BindEnv("security.appSecret", "APP_SECRET")
		// Viper 坑：AutomaticEnv 只对已通过 SetDefault / BindEnv / 配置文件注册过的 key 生效；
		// 数据库的 user/password 没有合理的默认值（拒绝写"change-me"作默认），
		// 因此显式 BindEnv 以确保从环境变量读取。
		_ = v.BindEnv("database.driver", "DATABASE_DRIVER")
		_ = v.BindEnv("database.path", "DATABASE_PATH")
		_ = v.BindEnv("database.host", "DATABASE_HOST")
		_ = v.BindEnv("database.port", "DATABASE_PORT")
		_ = v.BindEnv("database.user", "DATABASE_USER")
		_ = v.BindEnv("database.password", "DATABASE_PASSWORD")
		_ = v.BindEnv("database.name", "DATABASE_NAME")
		_ = v.BindEnv("database.sslMode", "DATABASE_SSLMODE")
		_ = v.BindEnv("database.maxOpenConns", "DATABASE_MAX_OPEN_CONNS")
		_ = v.BindEnv("database.maxIdleConns", "DATABASE_MAX_IDLE_CONNS")
		_ = v.BindEnv("server.port", "SERVER_PORT")
		_ = v.BindEnv("server.mode", "SERVER_MODE")
		_ = v.BindEnv("backup.remote.enabled", "BACKUP_REMOTE_ENABLED")
		_ = v.BindEnv("backup.remote.provider", "BACKUP_REMOTE_PROVIDER")
		_ = v.BindEnv("backup.remote.endpoint", "BACKUP_REMOTE_ENDPOINT")
		_ = v.BindEnv("backup.remote.region", "BACKUP_REMOTE_REGION")
		_ = v.BindEnv("backup.remote.bucket", "BACKUP_REMOTE_BUCKET")
		_ = v.BindEnv("backup.remote.prefix", "BACKUP_REMOTE_PREFIX")
		_ = v.BindEnv("backup.remote.accessKeyID", "BACKUP_REMOTE_ACCESS_KEY_ID")
		_ = v.BindEnv("backup.remote.secretAccessKey", "BACKUP_REMOTE_SECRET_ACCESS_KEY")
		_ = v.BindEnv("log.level", "LOG_LEVEL")
	}
	if withAuthEnv {
		for field, name := range AuthEnvironmentOverrides() {
			v.Set("auth."+field, os.Getenv(name))
		}
	}

	if err := v.ReadInConfig(); err != nil {
		if path != "" {
			if !os.IsNotExist(err) {
				return nil, "", fmt.Errorf("read config: %w", err)
			}
		} else {
			if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
				return nil, "", fmt.Errorf("read config: %w", err)
			}
		}
	}

	cfg := &Config{}
	if err := v.Unmarshal(cfg); err != nil {
		return nil, "", fmt.Errorf("unmarshal config: %w", err)
	}
	cfg.Accounting = cfg.Accounting.WithDefaults()
	cfg.Scheduler = cfg.Scheduler.WithDefaults()
	cfg.Upstream = cfg.Upstream.WithDefaults()
	cfg.Backup = cfg.Backup.WithDefaults()
	return cfg, v.ConfigFileUsed(), nil
}

func Save(path string, cfg *Config) error {
	if path == "" {
		return fmt.Errorf("config path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("mkdir config dir: %w", err)
	}
	body, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func ResolvePath(requested, used string) string {
	if requested != "" {
		return requested
	}
	if used != "" {
		return used
	}
	for _, candidate := range configSearchPaths() {
		candidate = filepath.Join(candidate, "config.yaml")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if wd, err := os.Getwd(); err == nil && filepath.Base(wd) == "backend" {
		return "../config.yaml"
	}
	return "config.yaml"
}

func configSearchPaths() []string {
	if wd, err := os.Getwd(); err == nil && filepath.Base(wd) == "backend" {
		return []string{"..", "."}
	}
	return []string{"."}
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("app.title", "OPS")
	v.SetDefault("app.showInstanceOverview", false)
	v.SetDefault("app.notificationPrefix", "[AI 聚合监控] ")
	v.SetDefault("app.repoURL", "https://github.com/margetrp-hub/ohlao-ops")
	v.SetDefault("app.latestReleaseURL", "https://api.github.com/repos/margetrp-hub/ohlao-ops/releases/latest")

	v.SetDefault("server.port", 8418)
	v.SetDefault("server.mode", "debug")
	v.SetDefault("server.baseURL", "http://localhost:8418")

	v.SetDefault("database.driver", "postgres")
	v.SetDefault("database.path", "")
	v.SetDefault("database.host", "localhost")
	v.SetDefault("database.port", 5432)
	v.SetDefault("database.name", "ohlao_ops")
	v.SetDefault("database.sslMode", "disable")
	v.SetDefault("database.maxOpenConns", 20)
	v.SetDefault("database.maxIdleConns", 5)

	v.SetDefault("accounting.defaultQuotaCNYRate", DefaultQuotaCNYRateDefault)
	v.SetDefault("accounting.localQuotaCNYRate", LocalQuotaCNYRateDefault)
	v.SetDefault("accounting.officialUSDCNYRate", OfficialUSDCNYRateDefault)

	// CLAUDE.md 默认建议：余额 15 分钟，倍率 30 分钟。
	v.SetDefault("scheduler.balanceCron", "37 */15 * * * *")
	v.SetDefault("scheduler.rateCron", "13 */30 * * * *")
	v.SetDefault("scheduler.modelSyncCron", "0 23 */6 * * *")
	v.SetDefault("scheduler.modelPlazaCron", "0 41 * * * *")
	v.SetDefault("scheduler.dailyAccountingCron", "0 1 0 * * *")
	v.SetDefault("scheduler.dailyReconcileCron", "0 1 3 * * *")
	v.SetDefault("scheduler.concurrency", 4)
	v.SetDefault("scheduler.cpuGuard.enabled", true)
	v.SetDefault("scheduler.cpuGuard.intervalSeconds", 60)
	v.SetDefault("scheduler.cpuGuard.cpuThreshold", 85)
	v.SetDefault("scheduler.cpuGuard.loadThreshold", 3.2)
	v.SetDefault("scheduler.cpuGuard.cooldownSeconds", 300)
	v.SetDefault("scheduler.cpuGuard.retentionDays", 7)
	v.SetDefault("scheduler.adaptive.enabled", true)
	v.SetDefault("scheduler.adaptive.cron", "*/30 * * * * *")
	v.SetDefault("scheduler.adaptive.mode", "observe")
	v.SetDefault("scheduler.adaptive.preset", "balanced")
	v.SetDefault("scheduler.adaptive.priorityProfile", "profit")
	v.SetDefault("scheduler.adaptive.autoPriority", true)
	v.SetDefault("scheduler.adaptive.autoPause", true)
	v.SetDefault("scheduler.adaptive.autoRecover", true)
	v.SetDefault("scheduler.adaptive.balanceGuardEnabled", true)
	v.SetDefault("scheduler.adaptive.halfOpenProbeEnabled", false)
	v.SetDefault("scheduler.adaptive.emergencyManual", false)
	v.SetDefault("scheduler.adaptive.emergencyAuto", false)
	v.SetDefault("scheduler.adaptive.minAvailablePerGroup", 2)
	v.SetDefault("scheduler.adaptive.queueGuardEnabled", true)
	v.SetDefault("scheduler.adaptive.queueDepthThreshold", 100)
	v.SetDefault("scheduler.adaptive.minRequests1m", 10)
	v.SetDefault("scheduler.adaptive.observeErrors1m", 3)
	v.SetDefault("scheduler.adaptive.observeErrorRate", 0.10)
	v.SetDefault("scheduler.adaptive.degradeErrors1m", 5)
	v.SetDefault("scheduler.adaptive.degradeErrorRate", 0.20)
	v.SetDefault("scheduler.adaptive.openErrors1m", 10)
	v.SetDefault("scheduler.adaptive.openErrorRate", 0.50)
	v.SetDefault("scheduler.adaptive.degradeConsecutive", 3)
	v.SetDefault("scheduler.adaptive.openConsecutive", 8)
	v.SetDefault("scheduler.adaptive.probeSuccesses1m", 3)
	v.SetDefault("scheduler.adaptive.stableSuccesses15m", 10)
	v.SetDefault("scheduler.adaptive.recoveryErrorRate15m", 0.05)
	v.SetDefault("scheduler.adaptive.rateGuardRecoveryMargin", 0.01)
	v.SetDefault("scheduler.adaptive.shortSlowMinRequests1m", 3)
	v.SetDefault("scheduler.adaptive.shortSlowTTFTP90Ms", 20000)
	v.SetDefault("scheduler.adaptive.longSlowMinRequests15m", 5)
	v.SetDefault("scheduler.adaptive.longSlowTTFTP90Ms", 12000)
	v.SetDefault("scheduler.adaptive.confirmationSeconds", 60)
	v.SetDefault("scheduler.adaptive.cooldownSeconds", 300)
	v.SetDefault("scheduler.adaptive.observePriority", 300)
	v.SetDefault("scheduler.adaptive.degradedPriority", 600)
	v.SetDefault("scheduler.adaptive.openPriority", 999)
	v.SetDefault("scheduler.adaptive.runTimeoutSeconds", 8)

	// 历史清理：每天凌晨 3:17 跑一次（6 字段 cron 含秒），
	// 控制日志与快照体量，rate_change_logs 与已确认日账永久保留。
	v.SetDefault("scheduler.retention.cron", "0 17 3 * * *")
	v.SetDefault("scheduler.retention.monitorLogsDays", 14)
	v.SetDefault("scheduler.retention.balanceSnapshotsDays", 30)
	v.SetDefault("scheduler.retention.notificationLogsDays", 30)
	v.SetDefault("scheduler.retention.announcementsDays", 30)
	v.SetDefault("scheduler.retention.aiAdvisorRunsDays", 14)
	v.SetDefault("scheduler.retention.dispatchEventsDays", 14)
	v.SetDefault("scheduler.retention.captchaSnapshotsDays", 30)
	// 上游明细只在对应日账已确认且超过 7 天后清理；每日执行一次。
	v.SetDefault("scheduler.retention.usageRecordsCleanupCron", "0 25 4 * * *")
	v.SetDefault("scheduler.retention.usageRecordsDays", 7)

	v.SetDefault("auth.enabled", true)
	v.SetDefault("auth.username", "admin")
	v.SetDefault("auth.sessionTTLHours", 168) // 7 天

	// 通知去抖：默认开合并、不过滤涨跌幅、balance_low 1h 内不重复、失败重试 3 次。
	// 即"默认行为是合并刷屏 + 不重复 balance_low + 抗短时网络抖动"，不丢任何 rate_changed 事件。
	v.SetDefault("notifications.batchRateChanges", true)
	v.SetDefault("notifications.minChangePct", 0)
	v.SetDefault("notifications.balanceLowEnabled", true)
	v.SetDefault("notifications.balanceLowCooldownMinutes", 60)
	v.SetDefault("notifications.rateMarginInversionCooldownMinutes", 10)
	v.SetDefault("notifications.balanceBurnRateEnabled", false)
	v.SetDefault("notifications.balanceBurnRateWindowMinutes", 30)
	v.SetDefault("notifications.balanceBurnRateMinDrop", 0)
	v.SetDefault("notifications.balanceBurnRateMaxHours", 0)
	v.SetDefault("notifications.activeGroupBalanceRiskEnabled", false)
	v.SetDefault("notifications.activeGroupRemainingThresholdPct", 0)
	v.SetDefault("notifications.subscriptionDailyRemainingThresholdPct", 0)
	v.SetDefault("notifications.subscriptionWeeklyRemainingThresholdPct", 0)
	v.SetDefault("notifications.subscriptionMonthlyRemainingThresholdPct", 0)
	v.SetDefault("notifications.subscriptionExpiryThresholdHours", 0)
	v.SetDefault("notifications.subscriptionAlertCooldownMinutes", 1440)
	v.SetDefault("notifications.schedulerKeyErrorRateThresholdPct", 0)
	v.SetDefault("notifications.schedulerKeyErrorMinRequests1m", 10)
	v.SetDefault("notifications.schedulerKeyAlertCooldownMinutes", 30)
	v.SetDefault("notifications.securityAlertCooldownMinutes", 15)
	v.SetDefault("notifications.quietHoursEnabled", false)
	v.SetDefault("notifications.quietHoursStart", "23:30")
	v.SetDefault("notifications.quietHoursEnd", "08:30")
	v.SetDefault("notifications.relevanceFilterEnabled", false)
	v.SetDefault("notifications.autopilotAlertCooldownMinutes", 15)
	v.SetDefault("notifications.morningDigestCron", "0 0 9 * * *")
	v.SetDefault("notifications.eveningDigestCron", "0 0 22 * * *")
	v.SetDefault("notifications.sendMaxAttempts", 3)

	v.SetDefault("proxy.protocol", "http")
	v.SetDefault("proxy.port", 0)
	v.SetDefault("proxy.enabled", false)
	v.SetDefault("proxy.versionCheckEnabled", false)

	v.SetDefault("upstream.timeoutSeconds", DefaultUpstreamTimeoutSeconds)
	v.SetDefault("upstream.userAgent", DefaultUpstreamUserAgent)
	v.SetDefault("upstream.multiInstanceMonitoringEnabled", false)
	v.SetDefault("upstream.collectorRequireSecureLink", true)

	v.SetDefault("backup.objectLine", DefaultBackupObjectLine)
	v.SetDefault("backup.remote.enabled", false)
	v.SetDefault("backup.remote.provider", DefaultBackupRemoteType)
	v.SetDefault("backup.remote.region", DefaultBackupRegion)
	v.SetDefault("backup.remote.prefix", DefaultBackupPrefix)

	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "text")
}
