package dispatch

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

func tryAdvisoryLock(ctx context.Context, conn *sql.Conn) (bool, error) {
	var locked bool
	if err := conn.QueryRowContext(ctx, "select pg_try_advisory_lock($1)", advisoryLockKey).Scan(&locked); err != nil {
		return false, err
	}
	return locked, nil
}

func adaptiveWritesEnabled() bool {
	return !sub2api.IsSchedulerWriteDisabled()
}

type accountSnapshot struct {
	ID                 int64
	Name               string
	Platform           string
	BaseURL            string
	Status             string
	Schedulable        bool
	Priority           int64
	ChannelID          int64
	GroupIDs           []int64
	TempUntil          *time.Time
	TempReason         string
	RateLimitResetAt   *time.Time
	OverloadUntil      *time.Time
	ExpiresAt          *time.Time
	AutoPauseOnExpired bool
	SessionWindowEnd   *time.Time
	ExtraJSON          string
	ChannelKey         string
}

func loadAccounts(ctx context.Context, conn *sql.Conn) ([]accountSnapshot, error) {
	rows, err := conn.QueryContext(ctx, `
		select a.id, coalesce(a.name, ''), coalesce(a.platform, ''),
		       coalesce(a.credentials->>'base_url', ''),
		       coalesce(a.status, ''),
		       coalesce(a.schedulable, false), coalesce(a.priority, 0),
		       case
		         when coalesce(a.extra->'ohlao_upstream_binding'->>'channel_id', '') ~ '^[0-9]+$'
		         then (a.extra->'ohlao_upstream_binding'->>'channel_id')::bigint
		         else 0
		       end,
		       a.temp_unschedulable_until, coalesce(a.temp_unschedulable_reason, ''),
		       a.rate_limit_reset_at, a.overload_until, a.expires_at,
		       coalesce(a.auto_pause_on_expired, false), a.session_window_end,
		       coalesce(a.extra, '{}'::jsonb)::text,
		       coalesce(array_agg(ag.group_id order by ag.group_id) filter (where ag.group_id is not null), '{}')
		from accounts a
		left join account_groups ag on ag.account_id = a.id
		where a.deleted_at is null
		group by a.id
		order by a.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	accounts := []accountSnapshot{}
	for rows.Next() {
		var account accountSnapshot
		var groups pq.Int64Array
		if err := rows.Scan(
			&account.ID, &account.Name, &account.Platform, &account.BaseURL, &account.Status,
			&account.Schedulable, &account.Priority, &account.ChannelID,
			&account.TempUntil, &account.TempReason,
			&account.RateLimitResetAt, &account.OverloadUntil, &account.ExpiresAt,
			&account.AutoPauseOnExpired, &account.SessionWindowEnd, &account.ExtraJSON,
			&groups,
		); err != nil {
			return nil, err
		}
		account.GroupIDs = append([]int64(nil), groups...)
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func loadGroupNames(ctx context.Context, conn *sql.Conn) (map[int64]string, error) {
	rows, err := conn.QueryContext(ctx, `select id, coalesce(name, '') from groups where deleted_at is null`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

func loadLatestQueueDepth(ctx context.Context, conn *sql.Conn) (int64, time.Time, bool, error) {
	var sampledAt sql.NullTime
	var queueDepth sql.NullInt64
	err := conn.QueryRowContext(ctx, `
		select created_at, concurrency_queue_depth::bigint
		from ops_system_metrics
		order by created_at desc
		limit 1
	`).Scan(&sampledAt, &queueDepth)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, false, nil
	}
	if err != nil {
		return 0, time.Time{}, false, err
	}
	if !sampledAt.Valid || !queueDepth.Valid || queueDepth.Int64 < 0 {
		return 0, time.Time{}, false, nil
	}
	return queueDepth.Int64, sampledAt.Time, true, nil
}

type usageMetric struct {
	Successes1m    int64
	Successes15m   int64
	Successes1h    int64
	CostRows1h     int64
	Revenue1h      sql.NullFloat64
	UpstreamCost1h sql.NullFloat64
	P901m          sql.NullInt64
	P9015m         sql.NullInt64
	LastSuccess    sql.NullTime
}

type errorMetric struct {
	AccountID int64
	CreatedAt time.Time
	Class     ErrorClass
}

func loadMetrics(ctx context.Context, conn *sql.Conn, accounts []accountSnapshot, cfg config.AdaptiveDispatchConfig, econSignals economicSignals, shortWindowSec int) (map[int64]Metrics, error) {
	ids := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		ids = append(ids, account.ID)
	}
	result := make(map[int64]Metrics, len(accounts))
	if len(ids) == 0 {
		return result, nil
	}
	usage, err := loadUsageMetrics(ctx, conn, ids, shortWindowSec)
	if err != nil {
		return nil, err
	}
	errorLookbackSec := max(900, shortWindowSec)
	errorsByAccount, err := loadErrorMetrics(ctx, conn, ids, errorLookbackSec)
	if err != nil {
		return nil, err
	}
	cutoffShort := time.Now().Add(-time.Duration(shortWindowSec) * time.Second)
	for _, account := range accounts {
		u := usage[account.ID]
		m := Metrics{
			Successes1m:     u.Successes1m,
			Successes15m:    u.Successes15m,
			Attempts1m:      u.Successes1m,
			Attempts15m:     u.Successes15m,
			ProfitSamples1h: u.Successes1h,
		}
		applyAccountEconomicSignal(&m, account.ID, u, econSignals)
		if u.P901m.Valid {
			m.ShortTTFTP90Ms = u.P901m.Int64
			m.ShortSlow = u.Successes1m >= cfg.ShortSlowMinRequests1m && u.P901m.Int64 >= cfg.ShortSlowTTFTP90Ms
		}
		if u.P9015m.Valid {
			m.LongTTFTP90Ms = u.P9015m.Int64
			m.LongSlow = u.Successes15m >= cfg.LongSlowMinRequests15m && u.P9015m.Int64 >= cfg.LongSlowTTFTP90Ms
		}
		lastSuccess := time.Time{}
		if u.LastSuccess.Valid {
			lastSuccess = u.LastSuccess.Time
		}
		for _, item := range errorsByAccount[account.ID] {
			if item.Class == ErrorModelOnly {
				if item.CreatedAt.After(cutoffShort) {
					m.ModelErrors1m++
				}
				continue
			}
			if item.Class == ErrorIgnored {
				continue
			}
			withinShort := item.CreatedAt.After(cutoffShort)
			switch item.Class {
			case ErrorSourceHard:
				m.Attempts15m++
				m.SourceErrors15m++
				if item.CreatedAt.After(lastSuccess) {
					m.ConsecutiveFailures++
					m.ConsecutiveHard++
				}
				if withinShort {
					m.HardErrors1m++
				}
			case ErrorSourceSoft:
				m.Attempts15m++
				m.SourceErrors15m++
				if item.CreatedAt.After(lastSuccess) {
					m.ConsecutiveFailures++
				}
				if withinShort {
					m.SoftErrors1m++
				}
			case ErrorRateLimit:
				m.Attempts15m++
				m.RateLimitErrors15m++
				if withinShort {
					m.RateLimitErrors1m++
				}
			}
		}
		m.SourceErrorRate1m = sourceErrorRate(m.Successes1m, m.HardErrors1m, m.SoftErrors1m, m.RateLimitErrors1m)
		m.SourceErrorRate15m = sourceErrorRate(m.Successes15m, m.SourceErrors15m, 0, m.RateLimitErrors15m)
		m.Attempts1m += m.HardErrors1m + m.SoftErrors1m + m.RateLimitErrors1m
		result[account.ID] = m
	}
	return result, nil
}

type ledgerCostSignal struct {
	CostRate     float64
	DiscountRate float64
}

type contractCostSignal struct {
	CostRate     float64
	DiscountRate float64
}

type economicSignals struct {
	AccountDiscounts map[int64]float64
	LedgerRates      map[int64]ledgerCostSignal
	ContractRates    map[int64]contractCostSignal
}

func loadEconomicSignals(ctx context.Context, opsDB *gorm.DB, accounts []accountSnapshot, at time.Time) (economicSignals, error) {
	signals := economicSignals{
		AccountDiscounts: map[int64]float64{},
		LedgerRates:      map[int64]ledgerCostSignal{},
		ContractRates:    map[int64]contractCostSignal{},
	}
	if opsDB == nil {
		return signals, nil
	}

	var channels []storage.Channel
	if err := opsDB.WithContext(ctx).Where("instance_id = ? AND archived_at IS NULL", "main").Find(&channels).Error; err != nil {
		return signals, err
	}
	discountByChannelID := make(map[uint]float64, len(channels))
	discountByHost := map[string]float64{}
	for _, ch := range channels {
		d := effectiveDiscountRate(ch.DiscountRate)
		discountByChannelID[ch.ID] = d
		if host := normalizeURLHostKey(ch.SiteURL); host != "" {
			discountByHost[host] = d
		}
		if strings.TrimSpace(ch.URLAliasesJSON) != "" {
			var aliases []string
			if json.Unmarshal([]byte(ch.URLAliasesJSON), &aliases) == nil {
				for _, alias := range aliases {
					if host := normalizeURLHostKey(alias); host != "" {
						discountByHost[host] = d
					}
				}
			}
		}
	}
	for _, account := range accounts {
		d := 1.0
		if account.ChannelID > 0 {
			if cd, ok := discountByChannelID[uint(account.ChannelID)]; ok {
				d = cd
			}
		} else if host := normalizeURLHostKey(account.BaseURL); host != "" {
			if hd, ok := discountByHost[host]; ok {
				d = hd
			}
		}
		signals.AccountDiscounts[account.ID] = d
	}

	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	date := at.In(loc).Format("2006-01-02")
	freshAfter := at.Add(-4 * time.Hour)
	var ledgerRows []storage.OHLaoAdaptiveAccountCostDaily
	if err := opsDB.WithContext(ctx).
		Where("cost_date = ? AND customer_billed > 0 AND channel_balance_cost > 0 AND synced_at >= ?", date, freshAfter).
		Order("synced_at desc").
		Find(&ledgerRows).Error; err != nil {
		return signals, err
	}
	for _, row := range ledgerRows {
		if row.AccountID <= 0 {
			continue
		}
		if _, exists := signals.LedgerRates[row.AccountID]; exists {
			continue
		}
		discountRate := 1.0
		if row.ChannelID > 0 {
			if cd, ok := discountByChannelID[row.ChannelID]; ok {
				discountRate = cd
			}
		} else if ad, ok := signals.AccountDiscounts[row.AccountID]; ok {
			discountRate = ad
		}
		rawRate := row.ChannelBalanceCost / row.CustomerBilled
		costRate := rawRate * discountRate
		if math.IsNaN(costRate) || math.IsInf(costRate, 0) || costRate < 0 {
			continue
		}
		signals.LedgerRates[row.AccountID] = ledgerCostSignal{
			CostRate:     costRate,
			DiscountRate: discountRate,
		}
	}

	var cacheRow storage.OHLaoRateMonitorCache
	cacheErr := opsDB.WithContext(ctx).
		Where("range_key = ?", "today").
		Order("updated_at desc").
		First(&cacheRow).Error
	if errors.Is(cacheErr, gorm.ErrRecordNotFound) {
		cacheErr = opsDB.WithContext(ctx).
			Order("updated_at desc").
			First(&cacheRow).Error
	}
	if cacheErr == nil && strings.TrimSpace(cacheRow.PayloadJSON) != "" {
		var payload struct {
			Items []struct {
				AccountID              int64    `json:"account_id"`
				LocalRatio             float64  `json:"local_ratio"`
				UpstreamRatio          *float64 `json:"upstream_ratio"`
				EffectiveUpstreamRatio *float64 `json:"effective_upstream_ratio"`
				ChannelDiscountRate    float64  `json:"channel_discount_rate"`
			} `json:"items"`
		}
		if json.Unmarshal([]byte(cacheRow.PayloadJSON), &payload) == nil {
			for _, item := range payload.Items {
				if item.AccountID <= 0 || item.LocalRatio <= 0 {
					continue
				}
				discountRate := 1.0
				if item.ChannelDiscountRate > 0 && !math.IsNaN(item.ChannelDiscountRate) && !math.IsInf(item.ChannelDiscountRate, 0) {
					discountRate = item.ChannelDiscountRate
				} else if ad, ok := signals.AccountDiscounts[item.AccountID]; ok {
					discountRate = ad
				}
				effRatio := 0.0
				if item.EffectiveUpstreamRatio != nil && *item.EffectiveUpstreamRatio > 0 {
					effRatio = *item.EffectiveUpstreamRatio
				} else if item.UpstreamRatio != nil && *item.UpstreamRatio > 0 {
					effRatio = *item.UpstreamRatio * discountRate
				}
				if effRatio <= 0 {
					continue
				}
				costRate := effRatio / item.LocalRatio
				if math.IsNaN(costRate) || math.IsInf(costRate, 0) || costRate < 0 {
					continue
				}
				if existing, ok := signals.ContractRates[item.AccountID]; ok && existing.CostRate >= costRate {
					continue
				}
				signals.ContractRates[item.AccountID] = contractCostSignal{
					CostRate:     costRate,
					DiscountRate: discountRate,
				}
			}
		}
	}

	return signals, nil
}

const adaptiveUsageMetricsSQL = `
	select account_id,
	       count(*) filter (where created_at > now() - make_interval(secs => $2)),
	       count(*) filter (where created_at > now() - interval '15 minutes'),
	       count(*),
	       count(*) filter (where coalesce(account_stats_cost, total_cost) is not null),
	       sum(actual_cost)::double precision,
	       (sum(coalesce(account_stats_cost, total_cost) * coalesce(account_rate_multiplier, 1)) filter (where coalesce(account_stats_cost, total_cost) is not null))::double precision,
	       percentile_disc(0.9) within group (order by first_token_ms)
	         filter (where created_at > now() - make_interval(secs => $2) and first_token_ms is not null),
	       percentile_disc(0.9) within group (order by first_token_ms)
	         filter (where created_at > now() - interval '15 minutes' and first_token_ms is not null),
	       max(created_at)
	from usage_logs
	where account_id = any($1) and created_at > now() - interval '1 hour'
	group by account_id
`

func loadUsageMetrics(ctx context.Context, conn *sql.Conn, ids []int64, shortWindowSec int) (map[int64]usageMetric, error) {
	rows, err := conn.QueryContext(ctx, adaptiveUsageMetricsSQL, pq.Array(ids), shortWindowSec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]usageMetric{}
	for rows.Next() {
		var id int64
		var metric usageMetric
		if err := rows.Scan(&id, &metric.Successes1m, &metric.Successes15m, &metric.Successes1h, &metric.CostRows1h, &metric.Revenue1h, &metric.UpstreamCost1h, &metric.P901m, &metric.P9015m, &metric.LastSuccess); err != nil {
			return nil, err
		}
		result[id] = metric
	}
	return result, rows.Err()
}

func loadErrorMetrics(ctx context.Context, conn *sql.Conn, ids []int64, lookbackSec int) (map[int64][]errorMetric, error) {
	rows, err := conn.QueryContext(ctx, `
		select account_id, created_at, status_code, upstream_status_code,
		       coalesce(error_owner, ''), coalesce(error_source, ''), coalesce(error_type, ''),
		       coalesce(provider_error_code, ''), coalesce(network_error_type, ''),
		       left(coalesce(error_message, upstream_error_message, upstream_error_detail, error_body, ''), 1000)
		from ops_error_logs
		where account_id = any($1) and created_at > now() - make_interval(secs => $2)
		order by account_id, created_at asc
	`, pq.Array(ids), lookbackSec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64][]errorMetric{}
	for rows.Next() {
		var id int64
		var created time.Time
		var status, upstream sql.NullInt64
		var sample ErrorSample
		if err := rows.Scan(&id, &created, &status, &upstream, &sample.ErrorOwner, &sample.ErrorSource, &sample.ErrorType, &sample.ProviderErrorCode, &sample.NetworkErrorType, &sample.Message); err != nil {
			return nil, err
		}
		if status.Valid {
			sample.StatusCode = int(status.Int64)
		}
		if upstream.Valid {
			sample.UpstreamStatusCode = int(upstream.Int64)
		}
		result[id] = append(result[id], errorMetric{AccountID: id, CreatedAt: created, Class: ClassifyError(sample)})
	}
	return result, rows.Err()
}

// shortMetricWindowSeconds aligns the short metrics window with twice the
// scheduler period (clamped to [60, 600]) so faults are never missed between runs.

func loadOpenAIWeightedLBEnabled(ctx context.Context, conn *sql.Conn) bool {
	if conn == nil {
		return false
	}
	rows, err := conn.QueryContext(ctx, `
		select coalesce(value, '')
		from settings
		where key in ('openai_weighted_lb_enabled', 'weighted_load_balancing_enabled', 'gateway_weighted_lb_enabled')
	`)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			continue
		}
		trimmed := strings.ToLower(strings.TrimSpace(raw))
		if trimmed == "true" || trimmed == "1" || trimmed == "yes" || trimmed == "enabled" {
			return true
		}
	}
	return false
}
