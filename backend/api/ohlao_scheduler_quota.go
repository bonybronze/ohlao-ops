package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/dispatch"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

type schedulerQuotaAccount struct {
	ID               int64
	Status           string
	Schedulable      bool
	Priority         int64
	BaseURL          string
	ExtraJSON        string
	SessionWindowEnd *time.Time
	GroupIDs         []int64
}

type groupQuotaSummary struct {
	AvailableBalanceUSD    *float64
	BalanceChannelCount    int
	LowBalanceChannelCount int
	QuotaAccountCount      int
	AvgQuotaRemainingPct   *float64
	PriorityMin            *int64
	PriorityMax            *int64
	SchedulingMode         string
}

func enrichSchedulerWithQuotaAndStates(
	ctx context.Context,
	sub2DB *sql.DB,
	opsDB *gorm.DB,
	items []ohlaoSchedulerAccount,
	groups []ohlaoSchedulerGroup,
	now time.Time,
) {
	if sub2DB == nil || (len(items) == 0 && len(groups) == 0) {
		return
	}
	opsStates := loadAdaptiveStateMap(ctx, opsDB)
	for i := range items {
		if st, ok := opsStates[items[i].ID]; ok {
			items[i].EWMAErrorRate = st.EWMAErrorRate
			items[i].EWMATTFTMs = st.EWMATTFTMs
			items[i].NativeCooldownUntil = st.NativeCooldownUntil
			items[i].NativeCooldownReason = st.NativeCooldownReason
			items[i].GroupTTFTBaselineMs = st.GroupTTFTBaselineMs
			items[i].QuotaRemainingPct = st.QuotaRemainingPct
			items[i].QuotaResetAt = st.QuotaResetAt
			items[i].ChannelKey = st.ChannelKey
			items[i].ChannelDegraded = st.ChannelDegraded
		}
	}
	if len(groups) == 0 {
		return
	}
	summaries, ok := loadOHLaoGroupQuotaSummaries(ctx, sub2DB, opsDB, opsStates, now)
	if !ok {
		return
	}
	for i := range groups {
		s, exists := summaries[groups[i].ID]
		if !exists {
			continue
		}
		groups[i].AvailableBalanceUSD = s.AvailableBalanceUSD
		groups[i].BalanceChannelCount = s.BalanceChannelCount
		groups[i].LowBalanceChannelCount = s.LowBalanceChannelCount
		groups[i].QuotaAccountCount = s.QuotaAccountCount
		groups[i].AvgQuotaRemainingPct = s.AvgQuotaRemainingPct
		groups[i].PriorityMin = s.PriorityMin
		groups[i].PriorityMax = s.PriorityMax
		groups[i].SchedulingMode = s.SchedulingMode
	}
}

func enrichGroupStatusesWithQuota(
	ctx context.Context,
	sub2DB *sql.DB,
	opsDB *gorm.DB,
	items []ohlaoGroupStatus,
	now time.Time,
) {
	if sub2DB == nil || opsDB == nil || len(items) == 0 {
		return
	}
	opsStates := loadAdaptiveStateMap(ctx, opsDB)
	summaries, ok := loadOHLaoGroupQuotaSummaries(ctx, sub2DB, opsDB, opsStates, now)
	if !ok {
		return
	}
	for i := range items {
		s, exists := summaries[items[i].GroupID]
		if !exists {
			continue
		}
		items[i].AvailableBalanceUSD = s.AvailableBalanceUSD
		items[i].BalanceChannelCount = s.BalanceChannelCount
		items[i].LowBalanceChannelCount = s.LowBalanceChannelCount
		items[i].QuotaAccountCount = s.QuotaAccountCount
		items[i].AvgQuotaRemainingPct = s.AvgQuotaRemainingPct
	}
}

func loadAdaptiveStateMap(ctx context.Context, opsDB *gorm.DB) map[int64]storage.AdaptiveDispatchState {
	out := map[int64]storage.AdaptiveDispatchState{}
	if opsDB == nil {
		return out
	}
	rows, err := storage.NewAdaptiveDispatchStates(opsDB).List(ctx)
	if err != nil {
		return out
	}
	for _, r := range rows {
		out[r.AccountID] = r
	}
	return out
}

func loadOHLaoGroupQuotaSummaries(
	ctx context.Context,
	sub2DB *sql.DB,
	opsDB *gorm.DB,
	opsStates map[int64]storage.AdaptiveDispatchState,
	now time.Time,
) (map[int64]groupQuotaSummary, bool) {
	channels := []storage.Channel{}
	if opsDB != nil {
		var err error
		channels, err = storage.NewChannels(opsDB).List()
		if err != nil {
			channels = []storage.Channel{}
		}
	}

	rows, err := sub2DB.QueryContext(ctx, `
		select
			a.id,
			coalesce(a.status, ''),
			coalesce(a.schedulable, false),
			coalesce(a.priority, 0),
			coalesce(a.credentials->>'base_url', ''),
			coalesce(a.extra, '{}'::jsonb)::text,
			a.session_window_end,
			ag.group_id
		from accounts a
		join account_groups ag on ag.account_id = a.id
		where a.deleted_at is null
		order by a.id, ag.group_id
	`)
	if err != nil {
		return nil, false
	}
	defer rows.Close()

	byAccount := map[int64]*schedulerQuotaAccount{}
	orderedIDs := []int64{}
	for rows.Next() {
		var (
			id          int64
			status      string
			schedulable bool
			priority    int64
			baseURL     string
			extraJSON   string
			winEnd      sql.NullTime
			groupID     int64
		)
		if scanErr := rows.Scan(&id, &status, &schedulable, &priority, &baseURL, &extraJSON, &winEnd, &groupID); scanErr != nil {
			return nil, false
		}
		acc, ok := byAccount[id]
		if !ok {
			var sessionEnd *time.Time
			if winEnd.Valid {
				t := winEnd.Time
				sessionEnd = &t
			}
			acc = &schedulerQuotaAccount{
				ID:               id,
				Status:           status,
				Schedulable:      schedulable,
				Priority:         priority,
				BaseURL:          baseURL,
				ExtraJSON:        extraJSON,
				SessionWindowEnd: sessionEnd,
			}
			byAccount[id] = acc
			orderedIDs = append(orderedIDs, id)
		}
		acc.GroupIDs = append(acc.GroupIDs, groupID)
	}
	if err := rows.Err(); err != nil {
		return nil, false
	}

	accounts := make([]schedulerQuotaAccount, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		accounts = append(accounts, *byAccount[id])
	}
	weightedLB := loadSub2WeightedLBFlag(ctx, sub2DB)
	return computeOHLaoGroupQuotaSummaries(accounts, channels, opsStates, weightedLB, now), true
}

func loadSub2WeightedLBFlag(ctx context.Context, sub2DB *sql.DB) bool {
	if sub2DB == nil {
		return false
	}
	rows, err := sub2DB.QueryContext(ctx, `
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
		if rows.Scan(&raw) == nil {
			v := strings.ToLower(strings.TrimSpace(raw))
			if v == "true" || v == "1" || v == "yes" || v == "enabled" {
				return true
			}
		}
	}
	return false
}

func computeOHLaoGroupQuotaSummaries(
	accounts []schedulerQuotaAccount,
	channels []storage.Channel,
	opsStates map[int64]storage.AdaptiveDispatchState,
	weightedLB bool,
	now time.Time,
) map[int64]groupQuotaSummary {
	channelByID := make(map[uint]storage.Channel, len(channels))
	channelIDByHost := map[string]uint{}
	for _, ch := range channels {
		channelByID[ch.ID] = ch
		if h := normalizeQuotaURLHost(ch.SiteURL); h != "" {
			if _, exists := channelIDByHost[h]; !exists {
				channelIDByHost[h] = ch.ID
			}
		}
		for _, alias := range storage.DecodeChannelURLAliases(ch.URLAliasesJSON) {
			if h := normalizeQuotaURLHost(alias); h != "" {
				if _, exists := channelIDByHost[h]; !exists {
					channelIDByHost[h] = ch.ID
				}
			}
		}
	}

	type groupAcc struct {
		seenChannels map[uint]bool
		balanceSum   float64
		hasBalance   bool
		lowCount     int
		quotaSum     float64
		quotaCount   int
		minPri       int64
		maxPri       int64
		hasPri       bool
	}
	byGroup := map[int64]*groupAcc{}
	getGroup := func(gid int64) *groupAcc {
		g, ok := byGroup[gid]
		if !ok {
			g = &groupAcc{seenChannels: map[uint]bool{}}
			byGroup[gid] = g
		}
		return g
	}

	for _, acc := range accounts {
		active := strings.EqualFold(strings.TrimSpace(acc.Status), "active")
		chID := matchAccountChannelID(acc, opsStates[acc.ID], channelByID, channelIDByHost)
		var quotaPct *float64
		if st, ok := opsStates[acc.ID]; ok && st.QuotaRemainingPct != nil {
			quotaPct = st.QuotaRemainingPct
		} else {
			quotaPct, _ = dispatch.ExtractOAuthQuotaSignal(acc.ExtraJSON, acc.SessionWindowEnd, now)
		}

		for _, gid := range acc.GroupIDs {
			g := getGroup(gid)
			if active {
				if !g.hasPri {
					g.minPri, g.maxPri, g.hasPri = acc.Priority, acc.Priority, true
				} else {
					if acc.Priority < g.minPri {
						g.minPri = acc.Priority
					}
					if acc.Priority > g.maxPri {
						g.maxPri = acc.Priority
					}
				}
			}
			if !active {
				continue
			}

			if chID != 0 && !g.seenChannels[chID] {
				g.seenChannels[chID] = true
				if ch, exists := channelByID[chID]; exists && ch.LastBalance != nil {
					g.hasBalance = true
					bal := *ch.LastBalance
					if bal > 0 {
						g.balanceSum += bal
					}
					if bal <= 0 || (ch.BalanceThreshold > 0 && bal < ch.BalanceThreshold) {
						g.lowCount++
					}
				}
			}

			if quotaPct != nil {
				g.quotaSum += *quotaPct
				g.quotaCount++
			}
		}
	}

	mode := "priority"
	if weightedLB {
		mode = "weighted_lb"
	}
	result := make(map[int64]groupQuotaSummary, len(byGroup))
	for gid, g := range byGroup {
		s := groupQuotaSummary{
			BalanceChannelCount:    len(g.seenChannels),
			LowBalanceChannelCount: g.lowCount,
			QuotaAccountCount:      g.quotaCount,
			SchedulingMode:         mode,
		}
		if !g.hasBalance {
			s.BalanceChannelCount = 0
		} else {
			rounded := math.Round(g.balanceSum*100) / 100
			s.AvailableBalanceUSD = &rounded
		}
		if g.quotaCount > 0 {
			avg := math.Round((g.quotaSum/float64(g.quotaCount))*10) / 10
			s.AvgQuotaRemainingPct = &avg
		}
		if g.hasPri {
			minV, maxV := g.minPri, g.maxPri
			s.PriorityMin = &minV
			s.PriorityMax = &maxV
		}
		result[gid] = s
	}
	return result
}

func matchAccountChannelID(
	acc schedulerQuotaAccount,
	state storage.AdaptiveDispatchState,
	channelByID map[uint]storage.Channel,
	channelIDByHost map[string]uint,
) uint {
	if raw := strings.TrimSpace(acc.ExtraJSON); raw != "" && raw != "{}" {
		var payload map[string]any
		if json.Unmarshal([]byte(raw), &payload) == nil {
			if binding, ok := payload["ohlao_upstream_binding"].(map[string]any); ok {
				if cidRaw, has := binding["channel_id"]; has {
					if cid, err := strconv.ParseUint(strings.TrimSpace(toString(cidRaw)), 10, 64); err == nil && cid > 0 {
						if _, exists := channelByID[uint(cid)]; exists {
							return uint(cid)
						}
					}
				}
				if siteRaw, has := binding["site_url"]; has {
					if h := normalizeQuotaURLHost(toString(siteRaw)); h != "" {
						if cid, ok := channelIDByHost[h]; ok {
							return cid
						}
					}
				}
			}
		}
	}
	if strings.HasPrefix(state.ChannelKey, "channel:") {
		if cid, err := strconv.ParseUint(strings.TrimPrefix(state.ChannelKey, "channel:"), 10, 64); err == nil && cid > 0 {
			if _, exists := channelByID[uint(cid)]; exists {
				return uint(cid)
			}
		}
	}
	if h := normalizeQuotaURLHost(acc.BaseURL); h != "" {
		if cid, ok := channelIDByHost[h]; ok {
			return cid
		}
	}
	return 0
}

func normalizeQuotaURLHost(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "<nil>" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(u.Host))
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	default:
		return ""
	}
}
