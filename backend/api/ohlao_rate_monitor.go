package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

func collectOHLaoRateMonitorSnapshot(ctx context.Context, d *Deps, channelIDs map[uint]bool, billingRange ohlaoBillingRange, ratesOnly, forceRefresh bool) (ohlaoRateMonitorSnapshot, error) {
	db, err := openSub2DB(ctx)
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	if d.Channels == nil || d.ChannelSvc == nil {
		return ohlaoRateMonitorSnapshot{}, errors.New("channels service is not configured")
	}

	accounts, err := loadOHLaoAccountKeyBaselines(ctx, db)
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	exemptAccounts, err := loadOHLaoRateGuardExemptAccountIDs(ctx, d.DB)
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	markOHLaoRateGuardExemptions(accounts, exemptAccounts)
	channels, err := d.Channels.ForInstance("main").List()
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	if !ratesOnly && forceRefresh && billingRange.Key != "total" {
		monitored := make([]storage.Channel, 0, len(channels))
		for _, channel := range channels {
			if channel.MonitorEnabled {
				monitored = append(monitored, channel)
			}
		}
		_, _ = syncOHLaoChannelCostHistory(ctx, d, billingRange, monitored, channelIDs)
	}

	items, itemErrors := buildOHLaoRateMonitorItems(ctx, d, channels, accounts, channelIDs)
	// The live rate comparison does not depend on usage accounting or cost
	// reconciliation. Those remain owned by the full accounting view below.
	if ratesOnly {
		if items == nil {
			items = []ohlaoRateMonitorItem{}
		}
		return ohlaoRateMonitorSnapshot{
			GeneratedAt:      time.Now(),
			Source:           ohlaoSourceState{Connected: true},
			Business:         []ohlaoBusinessAnalysis{},
			BusinessChannels: []ohlaoBusinessAnalysis{},
			Items:            items,
			Errors:           itemErrors,
		}, nil
	}
	ignoredAccountIDs, err := ignoredOHLaoBusinessAccountIDs(ctx, d)
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	accountMeta := scopedRateMonitorAccountMetaFromItems(items, channels, accounts, channelIDs)
	channelCosts, err := loadOHLaoChannelCostsForBusiness(ctx, d, billingRange, channels, channelIDs)
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	billing, err := loadOHLaoRateMonitorBilling(ctx, db, billingRange, ignoredAccountIDs)
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	applyOHLaoBillingChannelCosts(&billing, channelCosts)
	business, err := loadOHLaoBusinessAnalysis(ctx, db, accountMeta, billingRange, channelCosts)
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	if err := applyOHLaoBusinessAttributions(ctx, d.DB, business, channels); err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	applyChannelCostToBusiness(business, channelCosts)
	if billingRange.Key == "today" {
		if err := syncOHLaoAdaptiveAccountCostDaily(ctx, d.DB, billingRange, business); err != nil && d.Log != nil {
			d.Log.Warn("sync adaptive account cost ledger", "err", err)
		}
	}
	businessChannels := buildOHLaoBusinessChannelAnalysis(business, channelCosts, channels, channelIDs)
	reconciliations, err := loadOHLaoChannelProfitReconciliations(ctx, d.DB, billingRange, channelIDs)
	if err != nil {
		return ohlaoRateMonitorSnapshot{}, err
	}
	applyOHLaoChannelProfitReconciliations(businessChannels, reconciliations)
	applyOHLaoBillingBusinessChannelCosts(&billing, businessChannels)
	for _, row := range businessChannels {
		if row.ReconciliationID == nil && (!row.ProfitComparable || row.CostDisputed || (row.CostCoverageIncomplete && row.Requests > 0)) {
			billing.UnverifiedCostChannels++
			billing.ProfitVerified = false
		}
	}
	if !billing.ProfitVerified {
		billing.TodayProfitRate = nil
		billing.TotalProfitRate = nil
		billing.RangeProfitRate = nil
	}
	snapshot := ohlaoRateMonitorSnapshot{
		GeneratedAt:      time.Now(),
		Source:           ohlaoSourceState{Connected: true},
		Billing:          billing,
		Business:         business,
		BusinessChannels: businessChannels,
		Items:            items,
		Errors:           itemErrors,
		CanWrite:         !sub2api.IsSchedulerWriteDisabled(),
	}
	if billingRange.Key == "today" {
		dispatchOHLaoRateMarginAlerts(d, items)
	}
	return snapshot, nil
}

// SyncOHLaoAdaptiveAccountCostLedger refreshes today's OPS-only account cost
// ledger from the actual channel balance deduction. It intentionally does not
// use Sub2API's account_stats_cost or standard cost fields.
func SyncOHLaoAdaptiveAccountCostLedger(ctx context.Context, d *Deps) error {
	if d == nil || d.DB == nil || d.Channels == nil || d.ChannelSvc == nil {
		return errors.New("adaptive account cost ledger dependencies are unavailable")
	}
	db, err := openSub2DB(ctx)
	if err != nil {
		return err
	}
	accounts, err := loadOHLaoAccountKeyBaselines(ctx, db)
	if err != nil {
		return err
	}
	channels, err := d.Channels.ForInstance("main").List()
	if err != nil {
		return err
	}
	billingRange := ohlaoTodayBillingRange()
	items, _ := buildOHLaoRateMonitorItems(ctx, d, channels, accounts, nil)
	accountMeta := scopedRateMonitorAccountMetaFromItems(items, channels, accounts, nil)
	channelCosts, err := loadOHLaoChannelCostsForBusiness(ctx, d, billingRange, channels, nil)
	if err != nil {
		return err
	}
	business, err := loadOHLaoBusinessAnalysis(ctx, db, accountMeta, billingRange, channelCosts)
	if err != nil {
		return err
	}
	if err := applyOHLaoBusinessAttributions(ctx, d.DB, business, channels); err != nil {
		return err
	}
	applyChannelCostToBusiness(business, channelCosts)
	return syncOHLaoAdaptiveAccountCostDaily(ctx, d.DB, billingRange, business)
}

func ohlaoTodayBillingRange() ohlaoBillingRange {
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	return ohlaoBillingRange{
		Key:        "today",
		Label:      "今日",
		Start:      start,
		End:        now,
		StartLabel: start.Format("2006-01-02"),
		EndLabel:   now.Format("2006-01-02"),
	}
}

type ohlaoAdaptiveAccountCostAggregate struct {
	accountID        int64
	channelID        uint
	billed           float64
	cost             float64
	requests         int64
	costSource       string
	coverageComplete bool
}

func syncOHLaoAdaptiveAccountCostDaily(ctx context.Context, opsDB *gorm.DB, r ohlaoBillingRange, business []ohlaoBusinessAnalysis) error {
	if opsDB == nil || r.Key != "today" {
		return nil
	}
	byAccount := map[int64]*ohlaoAdaptiveAccountCostAggregate{}
	for _, item := range business {
		if item.AccountID <= 0 || item.ChannelID == 0 || item.InternalUser || item.Unclassified || item.BilledCost <= 0 {
			continue
		}
		row := byAccount[item.AccountID]
		if row == nil {
			row = &ohlaoAdaptiveAccountCostAggregate{
				accountID:        item.AccountID,
				channelID:        item.ChannelID,
				coverageComplete: item.CostAllocated && !item.CostCoverageIncomplete,
			}
			byAccount[item.AccountID] = row
		}
		if row.channelID != item.ChannelID {
			row.channelID = 0
		}
		row.billed += item.BilledCost
		row.cost += item.ActualCost
		row.requests += item.Requests
		row.coverageComplete = row.coverageComplete && item.CostAllocated && !item.CostCoverageIncomplete
		if source := strings.TrimSpace(item.CostSource); source != "" && !strings.Contains(row.costSource, source) {
			if row.costSource != "" {
				row.costSource += "+"
			}
			row.costSource += source
		}
	}

	now := time.Now()
	return opsDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range byAccount {
			row := storage.OHLaoAdaptiveAccountCostDaily{
				CostDate:           r.StartLabel,
				AccountID:          item.accountID,
				ChannelID:          item.channelID,
				CustomerBilled:     item.billed,
				ChannelBalanceCost: item.cost,
				RequestCount:       item.requests,
				CostSource:         item.costSource,
				CoverageComplete:   item.coverageComplete,
				SyncedAt:           now,
			}
			var existing storage.OHLaoAdaptiveAccountCostDaily
			err := tx.Where("cost_date = ? AND account_id = ?", row.CostDate, row.AccountID).First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			row.ID = existing.ID
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func ohlaoRateMonitorCacheTTL(r ohlaoBillingRange) time.Duration {
	if r.Key == "today" {
		return ohlaoRateMonitorTodayCacheTTL
	}
	if r.Key == "month" {
		return ohlaoRateMonitorMonthCacheTTL
	}
	return ohlaoRateMonitorHistoricalCacheTTL
}

func ohlaoRateMonitorForceRefresh(c *gin.Context) bool {
	switch strings.ToLower(strings.TrimSpace(c.Query("force"))) {
	case "1", "true", "yes", "y":
		return true
	default:
		return false
	}
}

func ohlaoRateMonitorRecompute(c *gin.Context) bool {
	switch strings.ToLower(strings.TrimSpace(c.Query("recompute"))) {
	case "1", "true", "yes", "y":
		return true
	default:
		return false
	}
}

func ohlaoRateMonitorChannelKey(channelIDs map[uint]bool) string {
	if len(channelIDs) == 0 {
		return "all"
	}
	ids := make([]int, 0, len(channelIDs))
	for id := range channelIDs {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.Itoa(id))
	}
	return strings.Join(parts, ",")
}

func ohlaoRateMonitorCacheKey(r ohlaoBillingRange, channelKey string) string {
	return fmt.Sprintf("ohlao-rate-monitor:v6:%s:%s:%s:%s", r.Key, r.StartLabel, r.EndLabel, channelKey)
}

func loadOHLaoRateMonitorCache(ctx context.Context, opsDB *gorm.DB, cacheKey string, ttl time.Duration) (ohlaoRateMonitorSnapshot, time.Time, bool, error) {
	var snapshot ohlaoRateMonitorSnapshot
	var row storage.OHLaoRateMonitorCache
	if opsDB == nil {
		return snapshot, time.Time{}, false, nil
	}
	err := opsDB.WithContext(ctx).First(&row, "cache_key = ?", cacheKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return snapshot, time.Time{}, false, nil
	}
	if err != nil {
		return snapshot, time.Time{}, false, err
	}
	if ttl == 0 || (ttl > 0 && row.UpdatedAt.Add(ttl).Before(time.Now())) {
		return snapshot, row.UpdatedAt, false, nil
	}
	if err := json.Unmarshal([]byte(row.PayloadJSON), &snapshot); err != nil {
		return snapshot, time.Time{}, false, err
	}
	if snapshot.Business == nil {
		snapshot.Business = []ohlaoBusinessAnalysis{}
	}
	if snapshot.BusinessChannels == nil {
		snapshot.BusinessChannels = []ohlaoBusinessAnalysis{}
	}
	if snapshot.Items == nil {
		snapshot.Items = []ohlaoRateMonitorItem{}
	}
	return snapshot, row.UpdatedAt, true, nil
}

func saveOHLaoRateMonitorCache(ctx context.Context, opsDB *gorm.DB, cacheKey string, r ohlaoBillingRange, channelKey string, snapshot ohlaoRateMonitorSnapshot) error {
	if opsDB == nil {
		return nil
	}
	stored := snapshot
	stored.CacheStatus = ""
	stored.CachedAt = nil
	payload, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	next := storage.OHLaoRateMonitorCache{
		CacheKey:    cacheKey,
		RangeKey:    r.Key,
		RangeStart:  r.StartLabel,
		RangeEnd:    r.EndLabel,
		ChannelKey:  channelKey,
		PayloadJSON: string(payload),
	}
	tx := opsDB.WithContext(ctx)
	var existing storage.OHLaoRateMonitorCache
	err = tx.First(&existing, "cache_key = ?", cacheKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return tx.Create(&next).Error
	}
	if err != nil {
		return err
	}
	existing.RangeKey = next.RangeKey
	existing.RangeStart = next.RangeStart
	existing.RangeEnd = next.RangeEnd
	existing.ChannelKey = next.ChannelKey
	existing.PayloadJSON = next.PayloadJSON
	return tx.Save(&existing).Error
}

func buildOHLaoReconcileDiff(previous ohlaoRateMonitorSnapshot, current ohlaoRateMonitorSnapshot, previousCachedAt *time.Time) *ohlaoReconcileDiff {
	return &ohlaoReconcileDiff{
		PreviousCachedAt:      previousCachedAt,
		UserBilledDelta:       current.Billing.TotalUserBilledCost - previous.Billing.TotalUserBilledCost,
		ChannelCostDelta:      current.Billing.TotalUpstreamCost - previous.Billing.TotalUpstreamCost,
		LocalPoolBilledDelta:  current.Billing.TotalLocalPoolBilledCost - previous.Billing.TotalLocalPoolBilledCost,
		RequestsDelta:         current.Billing.TotalRequests - previous.Billing.TotalRequests,
		BusinessRowsDelta:     len(current.Business) - len(previous.Business),
		BusinessChannelsDelta: len(current.BusinessChannels) - len(previous.BusinessChannels),
	}
}

func loadOHLaoAccountKeyBaselines(ctx context.Context, db *sql.DB) ([]ohlaoAccountKeyBaseline, error) {
	rows, err := db.QueryContext(ctx, `
		with aggs as (
			select
				a.id,
				string_agg(distinct concat_ws(E'\t', g.id::text, g.name, coalesce(g.rate_multiplier::text, '')), E'\n') group_rates
			from accounts a
			left join account_groups ag on ag.account_id = a.id
			left join groups g on g.id = ag.group_id and g.deleted_at is null
			where a.deleted_at is null
			group by a.id
		)
		select
			a.id,
			coalesce(a.name, '') as name,
			coalesce(a.platform, '') as platform,
			coalesce(a.credentials->>'base_url', '') as base_url,
			coalesce(a.credentials->>'api_key', '') as api_key,
			coalesce(a.status, '') as status,
			coalesce(a.schedulable, false) as schedulable,
			coalesce(aggs.group_rates, '') as group_rates
		from accounts a
		left join aggs on aggs.id = a.id
		where a.deleted_at is null and coalesce(a.credentials->>'api_key', '') <> ''
		order by a.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoAccountKeyBaseline{}
	for rows.Next() {
		var item ohlaoAccountKeyBaseline
		var groupRates string
		if err := rows.Scan(&item.ID, &item.Name, &item.Platform, &item.BaseURL, &item.APIKey, &item.Status, &item.Schedulable, &groupRates); err != nil {
			return nil, err
		}
		item.APIKey = strings.TrimSpace(item.APIKey)
		item.GroupRates = splitGroupRates(groupRates)
		items = append(items, item)
	}
	return items, rows.Err()
}

func scopedRateMonitorAccountMetaFromItems(items []ohlaoRateMonitorItem, channels []storage.Channel, accounts []ohlaoAccountKeyBaseline, channelIDs map[uint]bool) map[int64]ohlaoBusinessAccountMeta {
	meta := scopedRateMonitorAccountMeta(channels, accounts, channelIDs)
	accountByID := make(map[int64]ohlaoAccountKeyBaseline, len(accounts))
	for _, account := range accounts {
		accountByID[account.ID] = account
	}
	channelByID := make(map[uint]storage.Channel, len(channels))
	for _, channel := range channels {
		channelByID[channel.ID] = channel
	}

	for _, item := range items {
		if !item.Matched {
			continue
		}
		account, ok := accountByID[item.AccountID]
		if !ok {
			continue
		}
		channel, ok := channelByID[item.ChannelID]
		if !ok {
			continue
		}
		meta[item.AccountID] = ohlaoBusinessAccountMeta{
			ChannelID:   channel.ID,
			ChannelName: channel.Name,
			ChannelType: string(channel.Type),
			Account:     account,
		}
	}
	return meta
}

func scopedRateMonitorAccountMeta(channels []storage.Channel, accounts []ohlaoAccountKeyBaseline, channelIDs map[uint]bool) map[int64]ohlaoBusinessAccountMeta {
	seen := map[int64]bool{}
	meta := map[int64]ohlaoBusinessAccountMeta{}
	for _, channel := range channels {
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		for _, account := range accounts {
			if accountKeyMatchesChannel(channel, account) {
				if !seen[account.ID] {
					meta[account.ID] = ohlaoBusinessAccountMeta{
						ChannelID:   channel.ID,
						ChannelName: channel.Name,
						ChannelType: string(channel.Type),
						Account:     account,
					}
				}
				seen[account.ID] = true
			}
		}
	}
	return meta
}

func ohlaoInternalUserEmails() []string {
	internalUserEmailsOverride.RLock()
	configured := internalUserEmailsOverride.configured
	override := append([]string(nil), internalUserEmailsOverride.emails...)
	internalUserEmailsOverride.RUnlock()
	if configured {
		if override == nil {
			return []string{}
		}
		return override
	}
	if fromEnv := parseInternalUserEmailsEnv(); len(fromEnv) > 0 {
		return fromEnv
	}
	return []string{}
}

func isOHLaoLocalPoolBaseURL(raw string) bool {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return false
	}
	return strings.HasPrefix(value, "http://10.") ||
		strings.HasPrefix(value, "http://172.") ||
		strings.HasPrefix(value, "http://192.168.") ||
		strings.HasPrefix(value, "http://127.") ||
		strings.HasPrefix(value, "http://localhost") ||
		strings.HasPrefix(value, "http://cli-proxy-api:") ||
		strings.HasPrefix(value, "http://cpa-openai-compat:") ||
		strings.HasPrefix(value, "http://glm-anthropic-adapter:")
}

func isOHLaoOwnedPoolAccount(accountType, baseURL string) bool {
	return strings.EqualFold(strings.TrimSpace(accountType), "oauth") || isOHLaoLocalPoolBaseURL(baseURL)
}

func sortedRateMonitorAccountIDs(meta map[int64]ohlaoBusinessAccountMeta) []int64 {
	ids := make([]int64, 0, len(meta))
	for id := range meta {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func ohlaoBillingRangeFromQuery(c *gin.Context) ohlaoBillingRange {
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	key := strings.ToLower(strings.TrimSpace(c.DefaultQuery("range", "today")))
	r := ohlaoBillingRange{
		Key:   "today",
		Label: "今日",
		Start: dayStart,
		End:   now,
	}
	switch key {
	case "yesterday":
		start := dayStart.AddDate(0, 0, -1)
		r = ohlaoBillingRange{Key: key, Label: "昨日", Start: start, End: dayStart}
	case "month":
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
		if selected, err := time.ParseInLocation("2006-01", strings.TrimSpace(c.Query("month")), loc); err == nil {
			monthStart = selected
		}
		monthEnd := monthStart.AddDate(0, 1, 0)
		label := "本月"
		if c.Query("month") != "" {
			label = monthStart.Format("2006年01月")
		}
		end := monthEnd
		if end.After(now) {
			end = now
		}
		r = ohlaoBillingRange{Key: key, Label: label, Start: monthStart, End: end}
	case "last_month":
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
		lastMonthStart := monthStart.AddDate(0, -1, 0)
		r = ohlaoBillingRange{Key: key, Label: "上月", Start: lastMonthStart, End: monthStart}
	case "total":
		start := time.Date(2000, 1, 1, 0, 0, 0, 0, loc)
		r = ohlaoBillingRange{Key: key, Label: "累计", Start: start, End: now}
	case "7d":
		r = ohlaoBillingRange{Key: key, Label: "近7天", Start: dayStart.AddDate(0, 0, -7), End: dayStart}
	case "30d":
		r = ohlaoBillingRange{Key: key, Label: "近30天", Start: dayStart.AddDate(0, 0, -30), End: dayStart}
	case "custom":
		start, startOK := parseOHLaoBillingDate(c.Query("start"), loc)
		end, endOK := parseOHLaoBillingDate(c.Query("end"), loc)
		if startOK && endOK && !end.Before(start) {
			r = ohlaoBillingRange{Key: key, Label: "自定义", Start: start, End: end.AddDate(0, 0, 1)}
		}
	}
	r.StartLabel = r.Start.Format("2006-01-02")
	if r.End.Hour() == 0 && r.End.Minute() == 0 && r.End.Second() == 0 && r.End.Nanosecond() == 0 {
		r.EndLabel = r.End.AddDate(0, 0, -1).Format("2006-01-02")
	} else {
		r.EndLabel = r.End.Format("2006-01-02")
	}
	return r
}

func ohlaoBillingLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err == nil {
		return loc
	}
	return time.FixedZone("Asia/Shanghai", 8*60*60)
}

func parseOHLaoBillingDate(raw string, loc *time.Location) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02", raw, loc)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func isClosedOHLaoCalendarMonth(r ohlaoBillingRange) bool {
	if r.Start.IsZero() || r.End.IsZero() || r.Start.Day() != 1 {
		return false
	}
	if r.Start.Hour() != 0 || r.Start.Minute() != 0 || r.Start.Second() != 0 || r.Start.Nanosecond() != 0 {
		return false
	}
	if !r.End.Equal(r.Start.AddDate(0, 1, 0)) {
		return false
	}
	now := time.Now().In(r.Start.Location())
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, r.Start.Location())
	return !r.End.After(todayStart)
}

func loadOHLaoRateMonitorBilling(ctx context.Context, db *sql.DB, r ohlaoBillingRange, ignoredAccountIDs []int64) (ohlaoRateMonitorBilling, error) {
	out := ohlaoRateMonitorBilling{}
	out.RangeKey = r.Key
	out.RangeLabel = r.Label
	out.RangeStart = r.StartLabel
	out.RangeEnd = r.EndLabel
	internalEmails := ohlaoInternalUserEmails()
	row := db.QueryRowContext(ctx, `
		with scoped as (
			select
				u.*,
				coalesce(u.account_stats_cost, u.total_cost) * coalesce(u.account_rate_multiplier, 1) as account_cost,
				case
					when lower(coalesce(a.type, '')) = 'oauth' then true
					when lower(coalesce(a.credentials->>'base_url', '')) like 'http://10.%' then true
					when lower(coalesce(a.credentials->>'base_url', '')) like 'http://172.%' then true
					when lower(coalesce(a.credentials->>'base_url', '')) like 'http://192.168.%' then true
					when lower(coalesce(a.credentials->>'base_url', '')) like 'http://127.%' then true
					when lower(coalesce(a.credentials->>'base_url', '')) like 'http://localhost%' then true
					when lower(coalesce(a.credentials->>'base_url', '')) like 'http://cli-proxy-api:%' then true
					when lower(coalesce(a.credentials->>'base_url', '')) like 'http://cpa-openai-compat:%' then true
					when lower(coalesce(a.credentials->>'base_url', '')) like 'http://glm-anthropic-adapter:%' then true
					else false
				end as is_local_pool,
				(lower(coalesce(u2.email, '')) = any($3)) as is_internal_user,
				(
					not (lower(coalesce(u2.email, '')) = any($3))
					and not (coalesce(u.account_id, 0) = any($4))
				) as is_business_customer
			from usage_logs u
			left join accounts a on a.id = u.account_id
			left join users u2 on u2.id = u.user_id
			where u.created_at >= $1 and u.created_at < $2
			  and (u.subscription_id is null or lower(coalesce(u2.email, '')) = any($3))
		)
		select
			coalesce(sum(account_cost), 0) as today_actual_cost,
			coalesce(sum(actual_cost), 0) as today_billed_cost,
			coalesce(sum(total_cost), 0) as today_standard_cost,
			coalesce(sum(actual_cost) filter (where is_business_customer), 0) as today_user_billed_cost,
			coalesce(sum(actual_cost) filter (where is_internal_user), 0) as today_internal_billed_cost,
			coalesce(sum(account_cost), 0) as today_upstream_cost,
			coalesce(sum(account_cost) filter (where not is_local_pool), 0) as today_external_cost,
			coalesce(sum(actual_cost) filter (where is_local_pool), 0) as today_local_pool_billed_cost,
			coalesce(sum(account_cost) filter (where is_local_pool), 0) as today_local_pool_cost,
			coalesce(count(*) filter (where is_local_pool), 0) as today_local_pool_requests,
			coalesce(count(*), 0) as today_requests,
			coalesce(sum(account_cost), 0) as total_actual_cost,
			coalesce(sum(actual_cost), 0) as total_billed_cost,
			coalesce(sum(total_cost), 0) as total_standard_cost,
			coalesce(sum(actual_cost) filter (where is_business_customer), 0) as total_user_billed_cost,
			coalesce(sum(actual_cost) filter (where is_internal_user), 0) as total_internal_billed_cost,
			coalesce(sum(account_cost), 0) as total_upstream_cost,
			coalesce(sum(account_cost) filter (where not is_local_pool), 0) as total_external_cost,
			coalesce(sum(actual_cost) filter (where is_local_pool), 0) as total_local_pool_billed_cost,
			coalesce(sum(account_cost) filter (where is_local_pool), 0) as total_local_pool_cost,
			coalesce(count(*) filter (where is_local_pool), 0) as total_local_pool_requests,
			count(*) as total_requests
		from scoped
	`, r.Start, r.End, pq.Array(internalEmails), pq.Array(ignoredAccountIDs))
	if err := row.Scan(
		&out.TodayActualCost,
		&out.TodayBilledCost,
		&out.TodayStandardCost,
		&out.TodayUserBilledCost,
		&out.TodayInternalBilledCost,
		&out.TodayUpstreamCost,
		&out.TodayExternalCost,
		&out.TodayLocalPoolBilledCost,
		&out.TodayLocalPoolCost,
		&out.TodayLocalPoolRequests,
		&out.TodayRequests,
		&out.TotalActualCost,
		&out.TotalBilledCost,
		&out.TotalStandardCost,
		&out.TotalUserBilledCost,
		&out.TotalInternalBilledCost,
		&out.TotalUpstreamCost,
		&out.TotalExternalCost,
		&out.TotalLocalPoolBilledCost,
		&out.TotalLocalPoolCost,
		&out.TotalLocalPoolRequests,
		&out.TotalRequests,
	); err != nil {
		return out, err
	}
	out.TodayProfit = out.TodayUserBilledCost - out.TodayUpstreamCost
	out.TotalProfit = out.TotalUserBilledCost - out.TotalUpstreamCost
	out.TodayProfitRate = profitRate(out.TodayProfit, out.TodayUserBilledCost)
	out.TotalProfitRate = profitRate(out.TotalProfit, out.TotalUserBilledCost)
	finalizeOHLaoBillingRange(&out)
	return out, nil
}

func applyOHLaoBillingChannelCosts(billing *ohlaoRateMonitorBilling, channelCosts map[uint]ohlaoChannelCostResult) {
	total := 0.0
	for _, item := range channelCosts {
		total += item.Cost
	}
	applyOHLaoBillingOperatingCost(billing, total)
}

// applyOHLaoBillingBusinessChannelCosts reapplies the channel total after a
// saved reconciliation has replaced a channel's operating cost for this range.
func applyOHLaoBillingBusinessChannelCosts(billing *ohlaoRateMonitorBilling, channels []ohlaoBusinessAnalysis) {
	total := 0.0
	for _, channel := range channels {
		total += channel.ActualCost
	}
	applyOHLaoBillingOperatingCost(billing, total)
}

// The historic multiplier is read from each usage log. Sub2API 0.1.170 may
// update accounts.rate_multiplier for future requests, but must never restate
// an already recorded accounting period.
func applyOHLaoBillingOperatingCost(billing *ohlaoRateMonitorBilling, total float64) {
	if billing == nil {
		return
	}
	billing.TodayActualCost = total
	billing.TodayUpstreamCost = total
	billing.TotalActualCost = total
	billing.TotalUpstreamCost = total
	billing.TodayProfit = billing.TodayUserBilledCost - total
	billing.TotalProfit = billing.TotalUserBilledCost - total
	billing.TodayProfitRate = profitRate(billing.TodayProfit, billing.TodayUserBilledCost)
	billing.TotalProfitRate = profitRate(billing.TotalProfit, billing.TotalUserBilledCost)
	billing.ProfitVerified = true
	finalizeOHLaoBillingRange(billing)
}

func finalizeOHLaoBillingRange(billing *ohlaoRateMonitorBilling) {
	if billing == nil {
		return
	}
	billing.RangeUserBilledCost = billing.TotalUserBilledCost
	billing.RangeChannelBalanceCost = billing.TotalUpstreamCost
	billing.RangeLocalPoolBilledCost = billing.TotalLocalPoolBilledCost
	billing.RangeProfit = billing.TotalProfit
	billing.RangeProfitRate = billing.TotalProfitRate
	billing.RangeRequests = billing.TotalRequests
}
