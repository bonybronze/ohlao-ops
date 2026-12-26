package config

import (
	"os"
	"strconv"
	"strings"
)

// RedisHotStateEnvConfig captures runtime environment configuration for the
// Redis hot-state cache and background warm-up collector.
type RedisHotStateEnvConfig struct {
	Enabled                  bool
	Addr                     string
	Password                 string
	DB                       int
	KeyPrefix                string
	TTLSeconds               int
	StaleSeconds             int
	LocalCacheSeconds        int
	CollectorEnabled         bool
	CollectorIntervalSeconds int
	CollectorLimit           int
	WindowsRaw               string
}

// EnvBool parses a truthy environment flag ("1", "true", "yes", "on").
func EnvBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// EnvBoolDefault parses a boolean environment flag with an explicit fallback when unset.
func EnvBoolDefault(name string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

// EnvInt parses an integer environment variable with an explicit fallback.
func EnvInt(name string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

func Sub2APIDatabaseDSNEnv() string {
	return strings.TrimSpace(os.Getenv("SUB2API_DATABASE_DSN"))
}

func Sub2APIAdminBaseURLEnv() string {
	if u := strings.TrimSpace(os.Getenv("SUB2API_ADMIN_URL")); u != "" {
		return u
	}
	return strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL"))
}

func Sub2APIAdminAPIKeyEnv() string {
	return strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY"))
}

func Sub2APIWriteModeEnv() string {
	return strings.TrimSpace(os.Getenv("SUB2API_WRITE_MODE"))
}

func Sub2APISchedulerWriteDisabledEnv() bool {
	return EnvBool("SUB2API_SCHEDULER_WRITE_DISABLED")
}

func Sub2APISchedulerWriteScopesEnv() []string {
	raw := os.Getenv("SUB2API_SCHEDULER_WRITE_SCOPES")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, scope := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(scope); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func NewAPIDatabaseDSNEnv() string {
	return strings.TrimSpace(os.Getenv("NEWAPI_DATABASE_DSN"))
}

func InternalUserEmailsEnv() []string {
	raw := strings.TrimSpace(os.Getenv("OHLAO_INTERNAL_USER_EMAILS"))
	if raw == "" {
		return nil
	}
	return NormalizeInternalUserEmails([]string{raw})
}

func OpsBasePathEnv() string {
	return strings.TrimSpace(os.Getenv("OPS_BASE_PATH"))
}

func ServerBaseURLEnv() string {
	return strings.TrimSpace(os.Getenv("SERVER_BASE_URL"))
}

func OpsAffiliateTokenEnv() string {
	return strings.TrimSpace(os.Getenv("OPS_AFFILIATE_TOKEN"))
}

func OpsStatusTokensEnv() []string {
	var out []string
	for _, key := range []string{"OPS_STATUS_TOKEN", "OPS_AFFILIATE_TOKEN"} {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" {
			out = append(out, val)
		}
	}
	return out
}

func OpsCPAExtraBaseURLsEnv() []string {
	raw := strings.TrimSpace(os.Getenv("OPS_CPA_EXTRA_BASE_URLS"))
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimRight(strings.TrimSpace(part), "/"); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func OpsGitHubTokenEnv(primaryEnv string) string {
	for _, key := range []string{primaryEnv, "GITHUB_TOKEN"} {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if token := strings.TrimSpace(os.Getenv(key)); token != "" {
			return token
		}
	}
	return ""
}

func RedisHotStateEnv() RedisHotStateEnvConfig {
	addr := strings.TrimSpace(os.Getenv("SUB2API_REDIS_ADDR"))
	if addr == "" {
		addr = "redis:6379"
	}
	prefix := strings.TrimSpace(os.Getenv("OPS_REDIS_HOT_STATE_KEY_PREFIX"))
	if prefix == "" {
		prefix = "ops:runtime_hot_state"
	}
	windows := strings.TrimSpace(os.Getenv("OPS_REDIS_HOT_STATE_WINDOWS"))
	if windows == "" {
		windows = "1m,5m,15m"
	}
	return RedisHotStateEnvConfig{
		Enabled:                  EnvBool("OPS_REDIS_HOT_STATE_ENABLED"),
		Addr:                     addr,
		Password:                 os.Getenv("SUB2API_REDIS_PASSWORD"),
		DB:                       EnvInt("SUB2API_REDIS_DB", 0),
		KeyPrefix:                strings.TrimSuffix(prefix, ":"),
		TTLSeconds:               EnvInt("OPS_REDIS_HOT_STATE_TTL_SECONDS", 180),
		StaleSeconds:             EnvInt("OPS_REDIS_HOT_STATE_STALE_SECONDS", 90),
		LocalCacheSeconds:        EnvInt("OPS_HOT_STATE_LOCAL_CACHE_SECONDS", 8),
		CollectorEnabled:         EnvBoolDefault("OPS_REDIS_HOT_STATE_COLLECTOR_ENABLED", true),
		CollectorIntervalSeconds: EnvInt("OPS_REDIS_HOT_STATE_COLLECTOR_INTERVAL_SECONDS", 30),
		CollectorLimit:           EnvInt("OPS_REDIS_HOT_STATE_LIMIT", 12),
		WindowsRaw:               windows,
	}
}
