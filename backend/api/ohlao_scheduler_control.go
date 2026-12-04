package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

func ohlaoSchedulerAccounts(c *gin.Context, d *Deps) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	priorityPresets := ohlaoSchedulerPriorityPresets(d)

	db, err := openSub2DB(ctx)
	if err != nil {
		strategy := emptyOHLaoSchedulerStrategy()
		strategy.PriorityPresets = priorityPresets
		strategy.RateGuardCron = ohlaoSchedulerRateGuardCron(d)
		c.JSON(http.StatusOK, gin.H{"data": ohlaoSchedulerSnapshot{
			GeneratedAt: time.Now(),
			Source:      ohlaoSourceState{Connected: false, Error: err.Error()},
			Strategy:    strategy,
			Items:       []ohlaoSchedulerAccount{},
			Groups:      []ohlaoSchedulerGroup{},
		}})
		return
	}

	limit := clampInt(queryInt(c, "limit", 80), 20, 200)
	items, total, err := loadOHLaoSchedulerAccounts(ctx, db, strings.TrimSpace(c.Query("q")), limit)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	groups, err := loadOHLaoSchedulerGroups(ctx, db)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	var opsDB = func() *gorm.DB {
		if d != nil {
			return d.DB
		}
		return nil
	}()
	exemptAccounts, err := loadOHLaoRateGuardExemptAccountIDs(ctx, opsDB)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	for i := range items {
		items[i].RateGuardExempt = exemptAccounts[items[i].ID]
	}
	enrichSchedulerWithQuotaAndStates(ctx, db, opsDB, items, groups, time.Now())
	strategy, _ := loadOHLaoSchedulerStrategy(ctx, db)
	strategy.PriorityPresets = priorityPresets
	strategy.RateGuardCron = ohlaoSchedulerRateGuardCron(d)
	if items == nil {
		items = []ohlaoSchedulerAccount{}
	}
	if groups == nil {
		groups = []ohlaoSchedulerGroup{}
	}
	c.JSON(http.StatusOK, gin.H{"data": ohlaoSchedulerSnapshot{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		Total:       total,
		Strategy:    strategy,
		Items:       items,
		Groups:      groups,
		CanWrite:    !sub2api.IsSchedulerWriteDisabled(),
	}})
}

func ohlaoSchedulerPriorityPresets(d *Deps) []config.SchedulerPriorityPreset {
	var presets []config.SchedulerPriorityPreset
	if d == nil || d.Runtime == nil {
		presets = config.DefaultSchedulerPriorityPresets()
	} else if cfg, err := config.LoadFile(d.Runtime.ConfigPath()); err != nil {
		presets = config.DefaultSchedulerPriorityPresets()
	} else {
		presets = cfg.Scheduler.WithDefaults().PriorityPresets
	}
	if presets == nil {
		return []config.SchedulerPriorityPreset{}
	}
	return presets
}

func ohlaoSchedulerRateGuardCron(d *Deps) string {
	if d == nil || d.Runtime == nil {
		return config.SchedulerConfig{}.WithDefaults().RateGuardCron
	}
	cfg, err := config.LoadFile(d.Runtime.ConfigPath())
	if err != nil {
		return config.SchedulerConfig{}.WithDefaults().RateGuardCron
	}
	return cfg.Scheduler.WithDefaults().RateGuardCron
}

func ohlaoSetSchedulerStrategy(c *gin.Context) {
	if sub2api.IsSchedulerWriteDisabled() {
		fail(c, http.StatusForbidden, sub2api.ErrWriteDisabled)
		return
	}

	var raw map[string]json.RawMessage
	if err := c.ShouldBindJSON(&raw); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	settings, err := schedulerStrategySettingsFromPayload(raw)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if len(settings) == 0 {
		fail(c, http.StatusBadRequest, errors.New("no scheduler strategy settings provided"))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	if err := newSub2APIWriter().UpsertSchedulerSettings(ctx, settings, map[string]any{
		"source":       "ohlao-ops",
		"changed_keys": sortedSchedulerSettingKeys(settings),
	}); err != nil {
		mapSub2APIWriteError(c, err)
		return
	}

	db, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	strategy, err := loadOHLaoSchedulerStrategy(ctx, db)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": ohlaoSchedulerStrategyUpdateResult{
		Strategy: strategy,
		Updated:  sortedSchedulerSettingKeys(settings),
	}})
}

func mapSub2APIWriteError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, sub2api.ErrWriteDisabled):
		fail(c, http.StatusForbidden, err)
	case errors.Is(err, sub2api.ErrUnsupportedAPIMutation):
		fail(c, http.StatusNotImplemented, err)
	case errors.Is(err, sub2api.ErrNotFound):
		fail(c, http.StatusNotFound, err)
	case strings.Contains(err.Error(), "SUB2API_DATABASE_DSN"):
		fail(c, http.StatusServiceUnavailable, err)
	default:
		fail(c, http.StatusInternalServerError, err)
	}
}

func ohlaoSetAccountSchedulable(c *gin.Context, schedulable bool) {
	if sub2api.WriteDisabled() {
		fail(c, http.StatusForbidden, errors.New("scheduler write actions are disabled"))
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid account id"))
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&in)
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "manual action from OHLao Ops"
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	res, err := newSub2APIWriter().SetAccountSchedulable(ctx, id, schedulable, reason)
	if err != nil {
		mapSub2APIWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "id": res.ID, "schedulable": res.Schedulable})
}

func ohlaoSetAccountActive(c *gin.Context) {
	if sub2api.WriteDisabled() {
		fail(c, http.StatusForbidden, errors.New("scheduler write actions are disabled"))
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid account id"))
		return
	}
	var in struct {
		Active *bool  `json:"active"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.Active == nil {
		fail(c, http.StatusBadRequest, errors.New("active must be a boolean"))
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "manual account status update from OHLao Ops"
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	res, err := newSub2APIWriter().SetAccountActive(ctx, id, *in.Active, reason)
	if err != nil {
		mapSub2APIWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":          true,
		"id":          res.ID,
		"active":      res.Active,
		"status":      res.Status,
		"schedulable": res.Schedulable,
	})
}

func ohlaoSetAccountPriority(c *gin.Context) {
	if sub2api.WriteDisabled() {
		fail(c, http.StatusForbidden, errors.New("scheduler write actions are disabled"))
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid account id"))
		return
	}
	var in struct {
		Priority *int64 `json:"priority"`
		Reason   string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Priority == nil || *in.Priority < 0 || *in.Priority > 999 {
		fail(c, http.StatusBadRequest, errors.New("priority must be between 0 and 999"))
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "manual priority update from OHLao Ops"
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	res, err := newSub2APIWriter().SetAccountPriority(ctx, id, *in.Priority, reason)
	if err != nil {
		mapSub2APIWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "id": res.ID, "priority": res.Priority})
}

func ohlaoSetGroupRate(c *gin.Context) {
	if sub2api.WriteDisabled() {
		fail(c, http.StatusForbidden, errors.New("scheduler write actions are disabled"))
		return
	}
	var in struct {
		GroupName      string   `json:"group_name"`
		RateMultiplier *float64 `json:"rate_multiplier"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	groupName := strings.TrimSpace(in.GroupName)
	if groupName == "" {
		fail(c, http.StatusBadRequest, errors.New("group_name is required"))
		return
	}
	if in.RateMultiplier == nil || *in.RateMultiplier < 0 || math.IsNaN(*in.RateMultiplier) || math.IsInf(*in.RateMultiplier, 0) {
		fail(c, http.StatusBadRequest, errors.New("rate_multiplier must be >= 0"))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	res, err := newSub2APIWriter().SetGroupRate(ctx, groupName, *in.RateMultiplier)
	if err != nil {
		mapSub2APIWriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":              true,
		"id":              res.ID,
		"group_name":      res.GroupName,
		"rate_multiplier": res.RateMultiplier,
	})
}


func ohlaoSetAccountRateGuardExemption(c *gin.Context, d *Deps) {
	if sub2api.IsSchedulerWriteDisabled() {
		fail(c, http.StatusForbidden, sub2api.ErrWriteDisabled)
		return
	}
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("ops database is unavailable"))
		return
	}

	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid account id"))
		return
	}
	var in struct {
		Exempt *bool  `json:"exempt"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Exempt == nil {
		fail(c, http.StatusBadRequest, errors.New("exempt is required"))
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "manual rate guard exemption from OHLao Ops"
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	db, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if err := ensureOHLaoRateGuardLocalStorage(d.DB); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	accountName, restoredGroups, err := reconcileOHLaoRateGuardExemption(ctx, d.DB, db, newSub2APIWriter(), id, in.Exempt, reason)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, sub2api.ErrNotFound) {
			fail(c, http.StatusNotFound, errors.New("account not found"))
			return
		}
		mapSub2APIWriteError(c, err)
		return
	}

	if err := clearOHLaoRateMonitorCache(ctx, d.DB); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":              true,
		"id":              id,
		"name":            accountName,
		"exempt":          *in.Exempt,
		"restored_groups": restoredGroups,
	})
}


func loadOHLaoSchedulerAccounts(ctx context.Context, db *sql.DB, q string, limit int) ([]ohlaoSchedulerAccount, int64, error) {
	args := []any{}
	where := "a.deleted_at is null"
	if q != "" {
		args = append(args, "%"+q+"%")
		where += fmt.Sprintf(" and (a.name ilike $%d or a.platform ilike $%d or a.status ilike $%d or a.error_message ilike $%d)", len(args), len(args), len(args), len(args))
	}

	var total int64
	if err := db.QueryRowContext(ctx, "select count(*) from accounts a where "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, limit)
	limitRef := fmt.Sprintf("$%d", len(args))
	query := `
		with u as (
			select
				account_id,
				count(*) requests,
				count(*) filter (where coalesce(stream, false)) stream_requests,
				count(*) filter (where coalesce(stream, false) and first_token_ms >= 5000) slow_ttft,
				percentile_disc(0.5) within group (order by first_token_ms) filter (where first_token_ms is not null) p50_ttft,
				percentile_disc(0.9) within group (order by first_token_ms) filter (where first_token_ms is not null) p90_ttft
			from usage_logs
			where created_at > now() - interval '1 hour' and account_id is not null
			group by account_id
		),
		e as (
			select account_id, count(*) errors
			from ops_error_logs
			where created_at > now() - interval '1 hour' and account_id is not null
			group by account_id
		),
		le as (
			select distinct on (account_id)
				account_id,
				status_code,
				coalesce(error_type, '') error_type,
				left(coalesce(error_message, upstream_error_message, upstream_error_detail, error_body, ''), 220) message,
				created_at
			from ops_error_logs
			where created_at > now() - interval '1 hour' and account_id is not null
			order by account_id, created_at desc
		),
		aggs as (
			select
				a.id,
				string_agg(distinct g.name, ', ' order by g.name) groups,
				string_agg(distinct concat_ws(E'\t', g.name, coalesce(g.rate_multiplier::text, '')), E'\n') group_rates,
				string_agg(distinct c.name, ', ' order by c.name) channels
			from accounts a
			left join account_groups ag on ag.account_id = a.id
			left join groups g on g.id = ag.group_id
			left join channel_groups cg on cg.group_id = g.id
			left join channels c on c.id = cg.channel_id
			where ` + where + `
			group by a.id
		)
		select
			a.id,
			coalesce(a.name, '') as name,
			coalesce(a.platform, '') as platform,
			coalesce(a.credentials->>'base_url', '') as base_url,
			coalesce(a.status, '') as status,
			coalesce(a.schedulable, false) as schedulable,
			coalesce(a.concurrency, 0) as concurrency,
			coalesce(a.priority, 0) as priority,
			coalesce(a.error_message, '') as error_message,
			a.temp_unschedulable_until,
			coalesce(a.temp_unschedulable_reason, '') as temp_unschedulable_reason,
			a.rate_limit_reset_at,
			a.overload_until,
			coalesce(aggs.groups, '') as groups,
			coalesce(aggs.group_rates, '') as group_rates,
			coalesce(aggs.channels, '') as channels,
			coalesce(u.requests, 0) as requests_1h,
			coalesce(e.errors, 0) as errors_1h,
			coalesce(u.stream_requests, 0) as stream_requests_1h,
			coalesce(u.slow_ttft, 0) as slow_ttft_1h,
			u.p50_ttft,
			u.p90_ttft,
			le.status_code,
			coalesce(le.error_type, '') as latest_error_type,
			coalesce(le.message, '') as latest_error_message,
			le.created_at as latest_error_at,
			a.updated_at
		from accounts a
		left join aggs on aggs.id = a.id
		left join u on u.account_id = a.id
		left join e on e.account_id = a.id
		left join le on le.account_id = a.id
		where ` + where + `
		order by
			case when coalesce(u.stream_requests, 0) >= 3 and coalesce(u.p90_ttft, 0) >= 8000 then 0 else 1 end asc,
			coalesce(u.p90_ttft, 0) desc,
			coalesce(e.errors, 0) desc,
			case when coalesce(a.schedulable, false) then 1 else 0 end asc,
			a.updated_at desc
		limit ` + limitRef

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []ohlaoSchedulerAccount{}
	for rows.Next() {
		var item ohlaoSchedulerAccount
		var groups, groupRates, channels string
		var tempUntil, resetAt, overloadUntil, latestAt sql.NullTime
		var p50, p90, statusCode sql.NullInt64
		if err := rows.Scan(
			&item.ID,
			&item.Name,
			&item.Platform,
			&item.BaseURL,
			&item.Status,
			&item.Schedulable,
			&item.Concurrency,
			&item.Priority,
			&item.ErrorMessage,
			&tempUntil,
			&item.TempUnschedulableReason,
			&resetAt,
			&overloadUntil,
			&groups,
			&groupRates,
			&channels,
			&item.Requests1h,
			&item.Errors1h,
			&item.StreamRequests1h,
			&item.SlowTTFT1h,
			&p50,
			&p90,
			&statusCode,
			&item.LatestErrorType,
			&item.LatestErrorMessage,
			&latestAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		item.Groups = splitGroups(groups)
		item.GroupRates = splitGroupRates(groupRates)
		item.Channels = splitGroups(channels)
		item.TempUnschedulableUntil = nullTimePtr(tempUntil)
		item.RateLimitResetAt = nullTimePtr(resetAt)
		item.OverloadUntil = nullTimePtr(overloadUntil)
		item.LatestErrorAt = nullTimePtr(latestAt)
		item.TTFTP50Ms = nullIntPtr(p50)
		item.TTFTP90Ms = nullIntPtr(p90)
		item.LatestErrorStatus = nullIntPtr(statusCode)
		item.ErrorRate1h = rate(item.Errors1h, item.Requests1h+item.Errors1h)
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func loadOHLaoSchedulerGroups(ctx context.Context, db *sql.DB) ([]ohlaoSchedulerGroup, error) {
	rows, err := db.QueryContext(ctx, `
		select
			id,
			coalesce(name, ''),
			coalesce(platform, ''),
			coalesce(status, ''),
			coalesce(rate_multiplier, 0),
			coalesce(default_mapped_model, '')
		from groups
		where deleted_at is null and status = 'active'
		order by sort_order asc, id asc
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoSchedulerGroup{}
	for rows.Next() {
		var item ohlaoSchedulerGroup
		if err := rows.Scan(&item.ID, &item.Name, &item.Platform, &item.Status, &item.RateMultiplier, &item.DefaultMappedModel); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}


func emptyOHLaoSchedulerStrategy() ohlaoSchedulerStrategy {
	return ohlaoSchedulerStrategy{
		Weights:          []ohlaoSchedulerWeight{},
		PriorityPresets:  []config.SchedulerPriorityPreset{},
		OpenAIFastPolicy: parseOHLaoOpenAIFastPolicy(""),
	}
}

func loadOHLaoSchedulerStrategy(ctx context.Context, db *sql.DB) (ohlaoSchedulerStrategy, error) {
	keys := []string{
		"openai_advanced_scheduler_enabled",
		"openai_advanced_scheduler_sticky_weighted_enabled",
		"openai_advanced_scheduler_subscription_priority_enabled",
		"allow_ungrouped_key_scheduling",
		"default_concurrency",
		"openai_advanced_scheduler_lb_top_k",
		"openai_advanced_scheduler_weight_load",
		"openai_advanced_scheduler_weight_queue",
		"openai_advanced_scheduler_weight_ttft",
		"openai_advanced_scheduler_weight_error_rate",
		"openai_advanced_scheduler_weight_priority",
		"openai_advanced_scheduler_weight_previous_response",
		"openai_advanced_scheduler_weight_quota_headroom",
		"openai_advanced_scheduler_weight_reset",
		"openai_advanced_scheduler_weight_session_sticky",
		schedulerOpenAIFastPolicySettingKey,
	}
	rows, err := db.QueryContext(ctx, `
		select key, coalesce(value, '')
		from settings
		where key = any($1)
	`, pq.Array(keys))
	if err != nil {
		return emptyOHLaoSchedulerStrategy(), err
	}
	defer rows.Close()

	values := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return emptyOHLaoSchedulerStrategy(), err
		}
		values[key] = strings.TrimSpace(value)
	}
	if err := rows.Err(); err != nil {
		return emptyOHLaoSchedulerStrategy(), err
	}

	out := ohlaoSchedulerStrategy{
		AdvancedEnabled:             parseSchedulerBool(values["openai_advanced_scheduler_enabled"]),
		StickyWeightedEnabled:       parseSchedulerBool(values["openai_advanced_scheduler_sticky_weighted_enabled"]),
		SubscriptionPriorityEnabled: parseSchedulerBool(values["openai_advanced_scheduler_subscription_priority_enabled"]),
		AllowUngroupedKeyScheduling: parseSchedulerBool(values["allow_ungrouped_key_scheduling"]),
		DefaultConcurrency:          parseSchedulerInt(values["default_concurrency"]),
		LBTopK:                      parseSchedulerInt(values["openai_advanced_scheduler_lb_top_k"]),
		Weights: []ohlaoSchedulerWeight{
			{Key: "load", Label: "负载", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_load"])},
			{Key: "queue", Label: "排队", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_queue"])},
			{Key: "ttft", Label: "首Token", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_ttft"])},
			{Key: "error_rate", Label: "错误率", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_error_rate"])},
			{Key: "priority", Label: "优先级", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_priority"])},
			{Key: "previous_response", Label: "历史响应", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_previous_response"])},
			{Key: "quota_headroom", Label: "额度余量", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_quota_headroom"])},
			{Key: "reset", Label: "重置时间", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_reset"])},
			{Key: "session_sticky", Label: "会话粘性", Value: parseSchedulerFloat(values["openai_advanced_scheduler_weight_session_sticky"])},
		},
		OpenAIFastPolicy: parseOHLaoOpenAIFastPolicy(values[schedulerOpenAIFastPolicySettingKey]),
	}

	var latestOutbox sql.NullTime
	_ = db.QueryRowContext(ctx, `select count(*), max(created_at) from scheduler_outbox`).Scan(&out.OutboxBacklog, &latestOutbox)
	out.LatestOutboxAt = nullTimePtr(latestOutbox)

	var sampledAt sql.NullTime
	var queueDepth, switchCount sql.NullInt64
	_ = db.QueryRowContext(ctx, `
		select created_at, concurrency_queue_depth::bigint, account_switch_count::bigint
		from ops_system_metrics
		order by created_at desc
		limit 1
	`).Scan(&sampledAt, &queueDepth, &switchCount)
	out.Runtime.SampledAt = nullTimePtr(sampledAt)
	out.Runtime.ConcurrencyQueueDepth = nullIntPtr(queueDepth)
	out.Runtime.AccountSwitchCount = nullIntPtr(switchCount)

	return out, nil
}

func parseSchedulerBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "t", "true", "yes", "on", "enabled":
		return true
	default:
		return false
	}
}

func parseSchedulerInt(value string) *int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

func parseSchedulerFloat(value string) *float64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil
	}
	return &n
}

func parseOHLaoOpenAIFastPolicy(value string) ohlaoOpenAIFastPolicy {
	value = strings.TrimSpace(value)
	out := ohlaoOpenAIFastPolicy{
		Summary: "默认直通",
		Rules:   []ohlaoOpenAIFastPolicyRule{},
	}
	if value == "" {
		return out
	}

	var raw struct {
		Rules []ohlaoOpenAIFastPolicyRule `json:"rules"`
	}
	if err := json.Unmarshal([]byte(value), &raw); err != nil {
		out.Summary = "配置异常"
		out.Error = err.Error()
		return out
	}

	if raw.Rules == nil {
		raw.Rules = []ohlaoOpenAIFastPolicyRule{}
	}
	out.Rules = raw.Rules
	out.RuleCount = len(raw.Rules)
	out.Enabled = out.RuleCount > 0
	for _, rule := range raw.Rules {
		action := strings.ToLower(strings.TrimSpace(rule.Action))
		tier := strings.ToLower(strings.TrimSpace(rule.ServiceTier))
		if action == "force_priority" {
			out.ForcePriority = true
			if tier == "" || tier == "all" {
				out.Summary = "全部强制 priority"
				return out
			}
			out.Summary = "部分强制 priority"
		}
	}
	if out.Summary == "默认直通" && out.Enabled {
		out.Summary = fmt.Sprintf("%d 条规则", out.RuleCount)
	}
	return out
}

type schedulerIntSettingRule struct {
	Key string
	Min int64
	Max int64
}

const schedulerOpenAIFastPolicySettingKey = "openai_fast_policy_settings"

var schedulerBoolSettingFields = map[string]string{
	"advanced_enabled":               "openai_advanced_scheduler_enabled",
	"sticky_weighted_enabled":        "openai_advanced_scheduler_sticky_weighted_enabled",
	"subscription_priority_enabled":  "openai_advanced_scheduler_subscription_priority_enabled",
	"allow_ungrouped_key_scheduling": "allow_ungrouped_key_scheduling",
}

var schedulerIntSettingFields = map[string]schedulerIntSettingRule{
	"default_concurrency": {Key: "default_concurrency", Min: 1, Max: 10000},
	"lb_top_k":            {Key: "openai_advanced_scheduler_lb_top_k", Min: 1, Max: 100},
}

var schedulerWeightSettingFields = map[string]string{
	"load":              "openai_advanced_scheduler_weight_load",
	"queue":             "openai_advanced_scheduler_weight_queue",
	"ttft":              "openai_advanced_scheduler_weight_ttft",
	"error_rate":        "openai_advanced_scheduler_weight_error_rate",
	"priority":          "openai_advanced_scheduler_weight_priority",
	"previous_response": "openai_advanced_scheduler_weight_previous_response",
	"quota_headroom":    "openai_advanced_scheduler_weight_quota_headroom",
	"reset":             "openai_advanced_scheduler_weight_reset",
	"session_sticky":    "openai_advanced_scheduler_weight_session_sticky",
}

func schedulerStrategySettingsFromPayload(raw map[string]json.RawMessage) (map[string]string, error) {
	allowed := map[string]bool{
		"weights":                    true,
		"fast_policy_force_priority": true,
	}
	for field := range schedulerBoolSettingFields {
		allowed[field] = true
	}
	for field := range schedulerIntSettingFields {
		allowed[field] = true
	}
	for field := range raw {
		if !allowed[field] {
			return nil, fmt.Errorf("unsupported scheduler strategy field: %s", field)
		}
	}

	out := map[string]string{}
	for field, key := range schedulerBoolSettingFields {
		rawValue, ok := raw[field]
		if !ok {
			continue
		}
		value, err := decodeSchedulerBool(rawValue, field)
		if err != nil {
			return nil, err
		}
		out[key] = strconv.FormatBool(value)
	}
	for field, rule := range schedulerIntSettingFields {
		rawValue, ok := raw[field]
		if !ok {
			continue
		}
		value, err := decodeSchedulerNullableInt(rawValue, field, rule.Min, rule.Max)
		if err != nil {
			return nil, err
		}
		out[rule.Key] = value
	}
	if rawValue, ok := raw["fast_policy_force_priority"]; ok {
		value, err := decodeSchedulerBool(rawValue, "fast_policy_force_priority")
		if err != nil {
			return nil, err
		}
		out[schedulerOpenAIFastPolicySettingKey] = buildOHLaoOpenAIFastPolicySetting(value)
	}

	rawWeights, ok := raw["weights"]
	if !ok {
		return out, nil
	}
	if schedulerJSONIsNull(rawWeights) {
		for _, key := range schedulerWeightSettingFields {
			out[key] = ""
		}
		return out, nil
	}
	var weights map[string]json.RawMessage
	if err := json.Unmarshal(rawWeights, &weights); err != nil {
		return nil, fmt.Errorf("weights must be an object")
	}
	for weightKey, rawValue := range weights {
		settingKey, ok := schedulerWeightSettingFields[weightKey]
		if !ok {
			return nil, fmt.Errorf("unsupported scheduler weight: %s", weightKey)
		}
		value, err := decodeSchedulerNullableFloat(rawValue, "weights."+weightKey, 0, 100)
		if err != nil {
			return nil, err
		}
		out[settingKey] = value
	}
	return out, nil
}

func buildOHLaoOpenAIFastPolicySetting(forcePriority bool) string {
	action := "pass"
	tier := "priority"
	if forcePriority {
		action = "force_priority"
		tier = "all"
	}
	data := struct {
		Rules []ohlaoOpenAIFastPolicyRule `json:"rules"`
	}{
		Rules: []ohlaoOpenAIFastPolicyRule{{
			ServiceTier: tier,
			Action:      action,
			Scope:       "all",
		}},
	}
	encoded, _ := json.Marshal(data)
	return string(encoded)
}

func decodeSchedulerBool(raw json.RawMessage, field string) (bool, error) {
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, fmt.Errorf("%s must be a boolean", field)
	}
	return value, nil
}

func decodeSchedulerNullableInt(raw json.RawMessage, field string, min, max int64) (string, error) {
	if schedulerJSONIsNull(raw) {
		return "", nil
	}
	var value int64
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf("%s must be an integer", field)
	}
	if value < min || value > max {
		return "", fmt.Errorf("%s must be between %d and %d", field, min, max)
	}
	return strconv.FormatInt(value, 10), nil
}

func decodeSchedulerNullableFloat(raw json.RawMessage, field string, min, max float64) (string, error) {
	if schedulerJSONIsNull(raw) {
		return "", nil
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf("%s must be a number", field)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) || value < min || value > max {
		return "", fmt.Errorf("%s must be between %s and %s", field, formatWeightBound(min), formatWeightBound(max))
	}
	return strconv.FormatFloat(value, 'f', -1, 64), nil
}

func schedulerJSONIsNull(raw json.RawMessage) bool {
	value := strings.TrimSpace(string(raw))
	return value == "" || value == "null"
}

func sortedSchedulerSettingKeys(settings map[string]string) []string {
	keys := make([]string, 0, len(settings))
	for key := range settings {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

type ohlaoSQLExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func enqueueOHLaoSchedulerAccountChanged(ctx context.Context, exec ohlaoSQLExecer, accountID int64, payload any) error {
	return enqueueOHLaoSchedulerOutbox(ctx, exec, "account_changed", &accountID, nil, payload)
}

func enqueueOHLaoSchedulerFullRebuild(ctx context.Context, exec ohlaoSQLExecer, payload any) error {
	return enqueueOHLaoSchedulerOutbox(ctx, exec, "full_rebuild", nil, nil, payload)
}

func enqueueOHLaoSchedulerOutbox(ctx context.Context, exec ohlaoSQLExecer, eventType string, accountID *int64, groupID *int64, payload any) error {
	if exec == nil {
		return nil
	}
	var payloadArg any
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		payloadArg = encoded
	}
	_, err := exec.ExecContext(ctx, `
		insert into scheduler_outbox (event_type, account_id, group_id, payload)
		values ($1, $2, $3, $4)
	`, eventType, accountID, groupID, payloadArg)
	return err
}

func formatWeightBound(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
