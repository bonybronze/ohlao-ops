package api

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

var sub2APIEndpointOverride struct {
	sync.RWMutex
	dsn  string
	host string
	port int
}

var sub2APIAdminOverride struct {
	sync.RWMutex
	baseURL     string
	adminAPIKey string
}

var internalUserEmailsOverride struct {
	sync.RWMutex
	configured bool
	emails     []string
}

var quotaExchangeOverride struct {
	sync.RWMutex
	configured      bool
	defaultQuotaCNY float64
	localQuotaCNY   float64
	officialUSDCNY  float64
}

func configureQuotaExchangeRates(defaultQuotaCNY, localQuotaCNY, officialUSDCNY float64) {
	quotaExchangeOverride.Lock()
	quotaExchangeOverride.configured = true
	quotaExchangeOverride.defaultQuotaCNY = config.NormalizeQuotaCNYRate(defaultQuotaCNY, config.DefaultQuotaCNYRateDefault)
	quotaExchangeOverride.localQuotaCNY = config.NormalizeQuotaCNYRate(localQuotaCNY, config.LocalQuotaCNYRateDefault)
	quotaExchangeOverride.officialUSDCNY = config.NormalizeOfficialUSDCNYRate(officialUSDCNY)
	quotaExchangeOverride.Unlock()
}

func ohlaoQuotaExchangeRates() (defaultQuotaCNY, localQuotaCNY, officialUSDCNY float64) {
	quotaExchangeOverride.RLock()
	configured := quotaExchangeOverride.configured
	d := quotaExchangeOverride.defaultQuotaCNY
	l := quotaExchangeOverride.localQuotaCNY
	o := quotaExchangeOverride.officialUSDCNY
	quotaExchangeOverride.RUnlock()
	if configured {
		return config.NormalizeQuotaCNYRate(d, config.DefaultQuotaCNYRateDefault),
			config.NormalizeQuotaCNYRate(l, config.LocalQuotaCNYRateDefault),
			config.NormalizeOfficialUSDCNYRate(o)
	}
	return config.DefaultQuotaCNYRateDefault, config.LocalQuotaCNYRateDefault, config.OfficialUSDCNYRateDefault
}

func effectiveChannelBaseQuotaCNYRate(ch storage.Channel, defaultQuotaCNY float64) float64 {
	fallback := config.NormalizeQuotaCNYRate(defaultQuotaCNY, config.DefaultQuotaCNYRateDefault)
	if ch.QuotaCNYRate != nil && !math.IsNaN(*ch.QuotaCNYRate) && !math.IsInf(*ch.QuotaCNYRate, 0) && *ch.QuotaCNYRate > 0 {
		return config.NormalizeQuotaCNYRate(*ch.QuotaCNYRate, fallback)
	}
	return fallback
}

func effectiveChannelQuotaCNYRate(ch storage.Channel, defaultQuotaCNY float64) float64 {
	base := effectiveChannelBaseQuotaCNYRate(ch, defaultQuotaCNY)
	discount := effectiveChannelDiscountRate(ch.DiscountRate)
	return math.Round(base*discount*1_000_000) / 1_000_000
}

func channelQuotaCostFactor(ctx context.Context, d *Deps, ch storage.Channel) (float64, error) {
	if provider, ok := d.ChannelSvc.(interface {
		QuotaCostFactor(context.Context, uint) (float64, error)
	}); ok {
		return provider.QuotaCostFactor(ctx, ch.ID)
	}
	return connector.RechargeCostFactor(ch.RechargeMultiplier, ch.RechargeMultiplierMode), nil
}

func configureInternalUserEmails(emails []string, configured bool) {
	normalized := config.NormalizeInternalUserEmails(emails)
	isConfigured := configured || len(normalized) > 0
	internalUserEmailsOverride.Lock()
	internalUserEmailsOverride.configured = isConfigured
	if isConfigured {
		internalUserEmailsOverride.emails = normalized
	} else {
		internalUserEmailsOverride.emails = nil
	}
	internalUserEmailsOverride.Unlock()
}

func parseInternalUserEmailsEnv() []string {
	raw := strings.TrimSpace(os.Getenv("OHLAO_INTERNAL_USER_EMAILS"))
	if raw == "" {
		return nil
	}
	return config.NormalizeInternalUserEmails([]string{raw})
}

func effectiveInternalUserEmails(configured config.AccountingConfig) []string {
	if configured.InternalUserEmailsConfigured || len(configured.InternalUserEmails) > 0 {
		return config.NormalizeInternalUserEmails(configured.InternalUserEmails)
	}
	if fromEnv := parseInternalUserEmailsEnv(); len(fromEnv) > 0 {
		return fromEnv
	}
	return []string{}
}

func configureSub2APIEndpoint(host string, port int) {
	host = strings.TrimSpace(host)
	if host == "" || port <= 0 || port > 65535 {
		host = ""
		port = 0
	}
	sub2APIEndpointOverride.Lock()
	sub2APIEndpointOverride.host = host
	sub2APIEndpointOverride.port = port
	sub2APIEndpointOverride.Unlock()
}

func configureSub2APIDSN(dsn string) {
	sub2APIEndpointOverride.Lock()
	sub2APIEndpointOverride.dsn = strings.TrimSpace(dsn)
	sub2APIEndpointOverride.Unlock()
}

func configureSub2APIAdminCredentials(baseURL, adminAPIKey string) {
	sub2APIAdminOverride.Lock()
	sub2APIAdminOverride.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	sub2APIAdminOverride.adminAPIKey = strings.TrimSpace(adminAPIKey)
	sub2APIAdminOverride.Unlock()
}

func currentSub2APIAdminCredentials() (baseURL, adminAPIKey string) {
	sub2APIAdminOverride.RLock()
	baseURL, adminAPIKey = sub2APIAdminOverride.baseURL, sub2APIAdminOverride.adminAPIKey
	sub2APIAdminOverride.RUnlock()
	return baseURL, adminAPIKey
}

func effectiveSub2APIDSN() string {
	sub2APIEndpointOverride.RLock()
	uiDSN, host, port := sub2APIEndpointOverride.dsn, sub2APIEndpointOverride.host, sub2APIEndpointOverride.port
	sub2APIEndpointOverride.RUnlock()
	dsn := uiDSN
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("SUB2API_DATABASE_DSN"))
	}
	if dsn == "" || host == "" || port <= 0 {
		return dsn
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Hostname() == "" {
		return dsn
	}
	u.Host = net.JoinHostPort(host, strconv.Itoa(port))
	return u.String()
}

func accountingSourceFromDSN(dsn string) config.AccountingConfig {
	u, err := url.Parse(strings.TrimSpace(dsn))
	if err != nil || u.Hostname() == "" {
		return config.AccountingConfig{}
	}
	port := 5432
	if raw := u.Port(); raw != "" {
		if parsed, parseErr := strconv.Atoi(raw); parseErr == nil {
			port = parsed
		}
	}
	return config.AccountingConfig{Sub2APIHost: u.Hostname(), Sub2APIPort: port}
}

func effectiveAccountingSourceConfig(configured config.AccountingConfig) config.AccountingConfig {
	if strings.TrimSpace(configured.Sub2APIHost) != "" && configured.Sub2APIPort > 0 {
		return configured
	}
	return accountingSourceFromDSN(os.Getenv("SUB2API_DATABASE_DSN"))
}

func effectiveMainAccountingSourceConfig(cfg config.Config) config.AccountingConfig {
	emails := config.NormalizeInternalUserEmails(cfg.Accounting.InternalUserEmails)
	configured := cfg.Accounting.InternalUserEmailsConfigured || len(emails) > 0
	normalizedRates := cfg.Accounting.WithDefaults()
	main := cfg.Instances.Main
	if strings.TrimSpace(main.DatabaseHost) != "" && main.DatabasePort > 0 {
		return config.AccountingConfig{
			Sub2APIHost:                  main.DatabaseHost,
			Sub2APIPort:                  main.DatabasePort,
			InternalUserEmails:           emails,
			InternalUserEmailsConfigured: configured,
			DefaultQuotaCNYRate:          normalizedRates.DefaultQuotaCNYRate,
			LocalQuotaCNYRate:            normalizedRates.LocalQuotaCNYRate,
			OfficialUSDCNYRate:           normalizedRates.OfficialUSDCNYRate,
		}
	}
	out := effectiveAccountingSourceConfig(cfg.Accounting)
	out.InternalUserEmails = emails
	out.InternalUserEmailsConfigured = configured
	out.DefaultQuotaCNYRate = normalizedRates.DefaultQuotaCNYRate
	out.LocalQuotaCNYRate = normalizedRates.LocalQuotaCNYRate
	out.OfficialUSDCNYRate = normalizedRates.OfficialUSDCNYRate
	return out
}

type accountingSourceStatus struct {
	Connected     bool       `json:"connected"`
	Host          string     `json:"host"`
	Port          int        `json:"port"`
	Database      string     `json:"database"`
	LatestUsageAt *time.Time `json:"latest_usage_at,omitempty"`
	Error         string     `json:"error,omitempty"`
}

func loadAccountingSourceStatus(ctx context.Context) (accountingSourceStatus, error) {
	status := accountingSourceStatus{Database: "sub2api"}
	dsn := effectiveSub2APIDSN()
	source := accountingSourceFromDSN(dsn)
	status.Host = source.Sub2APIHost
	status.Port = source.Sub2APIPort
	if dsn == "" {
		return status, errors.New("SUB2API_DATABASE_DSN is not configured")
	}
	db, err := openSub2DB(ctx)
	if err != nil {
		return status, err
	}
	var latest time.Time
	if err := db.QueryRowContext(ctx, `
		select coalesce(max(created_at), now())
		from usage_logs
		where created_at >= (date_trunc('day', now() at time zone 'Asia/Shanghai') at time zone 'Asia/Shanghai')
	`).Scan(&latest); err != nil {
		return status, err
	}
	status.Connected = true
	status.LatestUsageAt = &latest
	return status, nil
}

func ohlaoAccountingSource(c *gin.Context, _ *Deps) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	status, err := loadAccountingSourceStatus(ctx)
	if err != nil {
		status.Error = err.Error()
		c.JSON(http.StatusServiceUnavailable, gin.H{"data": status})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": status})
}
