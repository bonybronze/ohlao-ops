package api

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

type ohlaoBusinessCacheEntry struct {
	items     []ohlaoBusinessAnalysis
	expiresAt time.Time
}

type ohlaoBusinessFlight struct {
	done  chan struct{}
	items []ohlaoBusinessAnalysis
	err   error
}

var (
	ohlaoBusinessCacheMu   sync.Mutex
	ohlaoBusinessCache     = map[string]ohlaoBusinessCacheEntry{}
	ohlaoBusinessFlightsMu sync.Mutex
	ohlaoBusinessFlights   = map[string]*ohlaoBusinessFlight{}
	ohlaoBusinessCacheTTL  = 60 * time.Second
)

func init() {
	registerChannelCacheInvalidator(func(_ context.Context, _ *Deps, _ uint) {
		clearOHLaoBusinessCache()
	})
}

func clearOHLaoBusinessCache() {
	ohlaoBusinessCacheMu.Lock()
	ohlaoBusinessCache = map[string]ohlaoBusinessCacheEntry{}
	ohlaoBusinessCacheMu.Unlock()
}

func cloneOHLaoBusinessItems(items []ohlaoBusinessAnalysis) []ohlaoBusinessAnalysis {
	out := make([]ohlaoBusinessAnalysis, len(items))
	copy(out, items)
	for i := range out {
		if len(items[i].AttributionSignatures) > 0 {
			sigs := make([]string, len(items[i].AttributionSignatures))
			copy(sigs, items[i].AttributionSignatures)
			out[i].AttributionSignatures = sigs
		}
	}
	return out
}

func applyOHLaoBusinessAttributions(ctx context.Context, opsDB *gorm.DB, items []ohlaoBusinessAnalysis, channels []storage.Channel) error {
	if opsDB == nil || len(items) == 0 {
		return nil
	}
	var rows []storage.OHLaoBusinessAttribution
	if err := opsDB.WithContext(ctx).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	bySignature := make(map[string]storage.OHLaoBusinessAttribution, len(rows))
	for _, row := range rows {
		bySignature[row.Signature] = row
	}
	channelByID := make(map[uint]storage.Channel, len(channels))
	for _, channel := range channels {
		channelByID[channel.ID] = channel
	}
	for idx := range items {
		signature := strings.TrimSpace(items[idx].AttributionSignature)
		if signature == "" {
			continue
		}
		row, ok := bySignature[signature]
		if !ok {
			continue
		}
		items[idx].AttributionKind = row.AttributionKind
		items[idx].AttributionLabel = row.Label
		items[idx].AttributionChannelID = row.ChannelID
		items[idx].AttributionNote = row.Note
		classification := businessLedgerClassFromAttribution(row)
		items[idx].LedgerCategory = classification.LedgerCategory
		items[idx].CostCategory = classification.CostCategory
		items[idx].EntityKind = classification.EntityKind
		items[idx].EntityKey = classification.EntityKey
		if row.AttributionKind == "channel" && row.ChannelID != nil {
			channel, ok := channelByID[*row.ChannelID]
			if !ok {
				continue
			}
			items[idx].ChannelID = channel.ID
			items[idx].ChannelName = channel.Name
			items[idx].ChannelType = string(channel.Type)
			items[idx].Unclassified = false
			channelID := channel.ID
			items[idx].AttributionChannelID = &channelID
		}
	}
	return nil
}

func loadOHLaoBusinessAnalysis(ctx context.Context, db *sql.DB, meta map[int64]ohlaoBusinessAccountMeta, r ohlaoBillingRange, costResults map[uint]ohlaoChannelCostResult) ([]ohlaoBusinessAnalysis, error) {
	accountIDs := sortedRateMonitorAccountIDs(meta)
	var b strings.Builder
	b.WriteString(r.Start.UTC().Format(time.RFC3339))
	b.WriteByte('|')
	b.WriteString(r.End.UTC().Format(time.RFC3339))
	b.WriteByte('|')
	for i, id := range accountIDs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(id, 10))
	}
	cacheKey := b.String()
	now := time.Now()

	ohlaoBusinessCacheMu.Lock()
	if entry, ok := ohlaoBusinessCache[cacheKey]; ok && now.Before(entry.expiresAt) {
		ohlaoBusinessCacheMu.Unlock()
		return cloneOHLaoBusinessItems(entry.items), nil
	}
	ohlaoBusinessCacheMu.Unlock()

	ohlaoBusinessFlightsMu.Lock()
	if fl, ok := ohlaoBusinessFlights[cacheKey]; ok {
		ohlaoBusinessFlightsMu.Unlock()
		select {
		case <-fl.done:
			if fl.err != nil {
				return nil, fl.err
			}
			return cloneOHLaoBusinessItems(fl.items), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	fl := &ohlaoBusinessFlight{done: make(chan struct{})}
	ohlaoBusinessFlights[cacheKey] = fl
	ohlaoBusinessFlightsMu.Unlock()

	var (
		items []ohlaoBusinessAnalysis
		err   error
	)
	func() {
		defer func() {
			if r := recover(); r != nil {
				fl.err = fmt.Errorf("business analysis panic: %v", r)
			} else {
				fl.items = items
				fl.err = err
			}
			ohlaoBusinessFlightsMu.Lock()
			delete(ohlaoBusinessFlights, cacheKey)
			ohlaoBusinessFlightsMu.Unlock()
			close(fl.done)
			if fl.err != nil && err == nil {
				panic(fl.err)
			}
		}()
		bCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		items, err = computeOHLaoBusinessAnalysis(bCtx, db, meta, accountIDs, r, costResults)
	}()

	if err != nil {
		return nil, err
	}
	ohlaoBusinessCacheMu.Lock()
	if len(ohlaoBusinessCache) >= 32 {
		for k, v := range ohlaoBusinessCache {
			if time.Now().After(v.expiresAt) || len(ohlaoBusinessCache) >= 32 {
				delete(ohlaoBusinessCache, k)
			}
		}
	}
	ohlaoBusinessCache[cacheKey] = ohlaoBusinessCacheEntry{
		items:     cloneOHLaoBusinessItems(items),
		expiresAt: time.Now().Add(ohlaoBusinessCacheTTL),
	}
	ohlaoBusinessCacheMu.Unlock()
	return cloneOHLaoBusinessItems(items), nil
}

func computeOHLaoBusinessAnalysis(ctx context.Context, db *sql.DB, meta map[int64]ohlaoBusinessAccountMeta, accountIDs []int64, r ohlaoBillingRange, _ map[uint]ohlaoChannelCostResult) ([]ohlaoBusinessAnalysis, error) {
	internalEmails := ohlaoInternalUserEmails()
	items := []ohlaoBusinessAnalysis{}

	if len(accountIDs) > 0 {
		rows, err := db.QueryContext(ctx, `
			select
				l.account_id,
				(lower(coalesce(u.email, '')) = any($4)) as internal_user,
				coalesce(min(u.email) filter (where lower(coalesce(u.email, '')) = any($4)), '') as user_email,
				count(*) as requests,
				count(*) filter (where coalesce(l.image_count, 0) > 0) as image_requests,
				coalesce(sum(l.image_count), 0) as images,
				coalesce(sum(l.output_tokens), 0) as output_tokens,
				avg(l.first_token_ms) filter (where l.first_token_ms is not null) as avg_first_token_ms,
				avg(l.duration_ms) filter (where l.duration_ms is not null) as avg_duration_ms,
				avg(
					case
						when coalesce(l.output_tokens, 0) > 0
						 and l.duration_ms is not null
						 and l.duration_ms > coalesce(l.first_token_ms, 0)
						then l.output_tokens::numeric / greatest((l.duration_ms - coalesce(l.first_token_ms, 0))::numeric / 1000, 0.001)
					end
				) as tokens_per_second,
				coalesce(sum(coalesce(l.account_stats_cost, l.total_cost) * coalesce(l.account_rate_multiplier, 1)), 0) as actual_cost,
				coalesce(sum(l.actual_cost), 0) as billed_cost,
				coalesce(sum(l.total_cost), 0) as standard_cost,
				max(l.created_at) as last_used_at
			from usage_logs l
			left join users u on u.id = l.user_id
			where l.account_id = any($1)
			  and l.created_at >= $2
			  and l.created_at < $3
			  and (l.subscription_id is null or lower(coalesce(u.email, '')) = any($4))
			group by l.account_id, internal_user
			order by internal_user asc, coalesce(sum(l.total_cost), 0) - coalesce(sum(l.actual_cost), 0) desc, count(*) desc
		`, pq.Array(accountIDs), r.Start, r.End, pq.Array(internalEmails))
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		for rows.Next() {
			var accountID int64
			var internalUser bool
			var userEmail string
			var requests int64
			var imageRequests int64
			var images int64
			var outputTokens int64
			var avgFirstTokenMs sql.NullFloat64
			var avgDurationMs sql.NullFloat64
			var tokensPerSecond sql.NullFloat64
			var actualCost float64
			var billedCost float64
			var standardCost float64
			var lastUsedAt sql.NullTime
			if err := rows.Scan(&accountID, &internalUser, &userEmail, &requests, &imageRequests, &images, &outputTokens, &avgFirstTokenMs, &avgDurationMs, &tokensPerSecond, &actualCost, &billedCost, &standardCost, &lastUsedAt); err != nil {
				return nil, err
			}
			m := meta[accountID]
			classification := classifyBusinessLedger("channel", "api_key", &m.ChannelID, nil, accountID, m.Account.BaseURL, m.Account.Name)
			attributionSignature := ohlaoBusinessAttributionSignature(accountID, "api_key", m.Account.BaseURL, m.Account.Name, userEmail)
			profit := billedCost - actualCost
			item := ohlaoBusinessAnalysis{
				ChannelID:             m.ChannelID,
				ChannelName:           m.ChannelName,
				ChannelType:           m.ChannelType,
				AccountID:             accountID,
				AccountName:           m.Account.Name,
				BaseURL:               m.Account.BaseURL,
				AccountKind:           "api_key",
				AttributionSignature:  attributionSignature,
				AttributionSignatures: []string{attributionSignature},
				IsLocalPool:           isOHLaoLocalPoolBaseURL(m.Account.BaseURL),
				UserEmail:             userEmail,
				InternalUser:          internalUser,
				Platform:              m.Account.Platform,
				Schedulable:           m.Account.Schedulable,
				Requests:              requests,
				ImageRequests:         imageRequests,
				Images:                images,
				OutputTokens:          outputTokens,
				AvgFirstTokenMs:       nullFloatPtr(avgFirstTokenMs),
				AvgDurationMs:         nullFloatPtr(avgDurationMs),
				TokensPerSecond:       nullFloatPtr(tokensPerSecond),
				ActualCost:            actualCost,
				BilledCost:            billedCost,
				StandardCost:          standardCost,
				CostSource:            "usage_log_estimate",
				LedgerCategory:        classification.LedgerCategory,
				CostCategory:          classification.CostCategory,
				EntityKind:            classification.EntityKind,
				EntityKey:             classification.EntityKey,
				Profit:                profit,
				ProfitRate:            profitRate(profit, billedCost),
				CostPerRequest:        perRequest(actualCost, requests),
				ProfitPerRequest:      perRequest(profit, requests),
				LastUsedAt:            nullTimePtr(lastUsedAt),
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	unclassified, err := loadOHLaoUnclassifiedBusinessAnalysis(ctx, db, accountIDs, r, internalEmails)
	if err != nil {
		return nil, err
	}
	for _, item := range unclassified {
		if item.Requests > 0 {
			items = append(items, item)
		}
	}
	return items, nil
}

func buildOHLaoBusinessChannelAnalysis(items []ohlaoBusinessAnalysis, channelCosts map[uint]ohlaoChannelCostResult, channels []storage.Channel, channelIDs map[uint]bool) []ohlaoBusinessAnalysis {
	channelRows := map[uint]*ohlaoBusinessAnalysis{}
	channelOrder := []uint{}
	perfByChannel := map[uint]*ohlaoBusinessPerfAgg{}
	localUsageCostByChannel := map[uint]float64{}
	internalCostByChannel := map[uint]float64{}
	internalBilledCostByChannel := map[uint]float64{}
	unclassifiedCostByChannel := map[uint]float64{}
	for _, item := range items {
		if item.ChannelID != 0 {
			localUsageCostByChannel[item.ChannelID] += item.ActualCost
			if item.InternalUser {
				internalCostByChannel[item.ChannelID] += item.ActualCost
				internalBilledCostByChannel[item.ChannelID] += item.BilledCost
			} else if item.Unclassified {
				unclassifiedCostByChannel[item.ChannelID] += item.ActualCost
			}
		}
	}
	ensure := func(channelID uint, channelName, channelType string) *ohlaoBusinessAnalysis {
		if row, ok := channelRows[channelID]; ok {
			if row.ChannelName == "" {
				row.ChannelName = channelName
			}
			if row.ChannelType == "" {
				row.ChannelType = channelType
			}
			return row
		}
		row := &ohlaoBusinessAnalysis{
			ChannelID:   channelID,
			ChannelName: channelName,
			ChannelType: channelType,
			AccountName: "渠道汇总",
			Platform:    "mixed",
			Schedulable: true,
		}
		channelRows[channelID] = row
		channelOrder = append(channelOrder, channelID)
		return row
	}

	for _, channel := range channels {
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		ensure(channel.ID, channel.Name, string(channel.Type))
	}

	for _, item := range items {
		if item.Unclassified || item.InternalUser || item.ChannelID == 0 {
			continue
		}
		row := ensure(item.ChannelID, item.ChannelName, item.ChannelType)
		row.Requests += item.Requests
		row.ImageRequests += item.ImageRequests
		row.Images += item.Images
		row.OutputTokens += item.OutputTokens
		row.ActualCost += item.ActualCost
		row.BilledCost += item.BilledCost
		row.StandardCost += item.StandardCost
		if item.CostSource != "" && row.CostSource == "" {
			row.CostSource = item.CostSource
		}
		if item.CostAllocated {
			row.CostAllocated = true
		}
		agg := perfByChannel[item.ChannelID]
		if agg == nil {
			agg = &ohlaoBusinessPerfAgg{}
			perfByChannel[item.ChannelID] = agg
		}
		agg.Add(item)
		if item.LastUsedAt != nil && (row.LastUsedAt == nil || item.LastUsedAt.After(*row.LastUsedAt)) {
			t := *item.LastUsedAt
			row.LastUsedAt = &t
		}
		if item.CostCoverageStart != nil && (row.CostCoverageStart == nil || item.CostCoverageStart.Before(*row.CostCoverageStart)) {
			t := *item.CostCoverageStart
			row.CostCoverageStart = &t
		}
		if item.CostCoverageEnd != nil && (row.CostCoverageEnd == nil || item.CostCoverageEnd.After(*row.CostCoverageEnd)) {
			t := *item.CostCoverageEnd
			row.CostCoverageEnd = &t
		}
		if item.CostCoverageIncomplete {
			row.CostCoverageIncomplete = true
		}
	}

	for channelID, cost := range channelCosts {
		if len(channelIDs) > 0 && !channelIDs[channelID] {
			continue
		}
		row := ensure(channelID, fmt.Sprintf("渠道 #%d", channelID), "sub2api")
		source := cost.Source
		if source == "" {
			source = "channel_snapshot"
		}
		localUsageCost := localUsageCostByChannel[channelID]
		row.UpstreamReportedCost = cost.Cost
		row.ActualCost = cost.Cost
		row.CostAllocated = false
		row.InternalCost = internalCostByChannel[channelID]
		row.InternalBilledCost = internalBilledCostByChannel[channelID]
		row.UnclassifiedCost = unclassifiedCostByChannel[channelID]
		row.LocalUsageCost = localUsageCost
		discrepancy := localUsageCost - cost.Cost
		if discrepancy < 0 {
			discrepancy = -discrepancy
		}
		row.CostDiscrepancy = discrepancy
		costSource := source
		if row.Requests == 0 && row.BilledCost == 0 {
			costSource += "_unmatched"
		}
		coverageIncomplete := row.CostCoverageIncomplete || cost.CoverageIncomplete
		if source == storage.ChannelCostSourcePendingReconciliation {
			row.CostDisputed = true
		}
		row.CostSource = costSource
		row.CostCoverageStart = cost.CoverageStart
		row.CostCoverageEnd = cost.CoverageEnd
		row.CostCoverageIncomplete = coverageIncomplete
	}

	out := make([]ohlaoBusinessAnalysis, 0, len(channelRows))
	for _, channelID := range channelOrder {
		row := channelRows[channelID]
		row.InternalCost = internalCostByChannel[channelID]
		row.InternalBilledCost = internalBilledCostByChannel[channelID]
		row.UnclassifiedCost = unclassifiedCostByChannel[channelID]
		row.LocalUsageCost = localUsageCostByChannel[channelID]
		if _, ok := channelCosts[channelID]; !ok && (row.Requests > 0 || row.BilledCost > 0) {
			row.ActualCost = 0
			row.CostSource = "channel_snapshot_missing"
			row.CostCoverageIncomplete = true
		}
		if row.Requests > 0 && row.BilledCost > 0 && row.ActualCost <= 0.0000001 {
			row.CostDisputed = true
			row.CostCoverageIncomplete = true
			row.CostSource = "pending_reconciliation:missing_nonzero_cost"
			row.ProfitRate = nil
		}
		// Administrator use is recorded separately and is not allocated across
		// channel margins. Only truly unclassified usage blocks the channel view.
		row.ProfitComparable = row.UnclassifiedCost <= 0.0000001
		row.Profit = row.BilledCost - row.ActualCost
		if row.ProfitComparable && !row.CostDisputed && !row.CostCoverageIncomplete {
			row.ProfitRate = profitRate(row.Profit, row.BilledCost)
		}
		row.CostPerRequest = perRequest(row.ActualCost, row.Requests)
		row.ProfitPerRequest = perRequest(row.Profit, row.Requests)
		if agg := perfByChannel[channelID]; agg != nil {
			row.AvgFirstTokenMs = agg.AvgFirstTokenMs()
			row.AvgDurationMs = agg.AvgDurationMs()
			row.TokensPerSecond = agg.TokensPerSecond()
		}
		out = append(out, *row)
	}

	sort.SliceStable(out, func(i, j int) bool {
		aActive := out[i].Requests > 0 || out[i].BilledCost > 0 || out[i].ActualCost > 0
		bActive := out[j].Requests > 0 || out[j].BilledCost > 0 || out[j].ActualCost > 0
		if aActive != bActive {
			return aActive
		}
		if out[i].Profit != out[j].Profit {
			return out[i].Profit < out[j].Profit
		}
		if out[i].BilledCost != out[j].BilledCost {
			return out[i].BilledCost > out[j].BilledCost
		}
		return out[i].ChannelName < out[j].ChannelName
	})
	return out
}

func loadOHLaoChannelProfitReconciliations(ctx context.Context, opsDB *gorm.DB, r ohlaoBillingRange, channelIDs map[uint]bool) (map[uint]storage.OHLaoChannelProfitReconciliation, error) {
	out := map[uint]storage.OHLaoChannelProfitReconciliation{}
	if opsDB == nil || !isClosedOHLaoCalendarMonth(r) {
		return out, nil
	}
	query := opsDB.WithContext(ctx).
		Where("range_start = ? and range_end = ?", r.StartLabel, r.EndLabel)
	if len(channelIDs) > 0 {
		ids := make([]uint, 0, len(channelIDs))
		for id := range channelIDs {
			ids = append(ids, id)
		}
		query = query.Where("channel_id in ?", ids)
	}
	var rows []storage.OHLaoChannelProfitReconciliation
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ChannelID] = row
	}
	return out, nil
}

// A confirmation is an operator decision about the operating cost to compare
// with external customer billing. It is never inferred from administrator use.
func applyOHLaoChannelProfitReconciliations(rows []ohlaoBusinessAnalysis, reconciliations map[uint]storage.OHLaoChannelProfitReconciliation) {
	for i := range rows {
		reconciliation, ok := reconciliations[rows[i].ChannelID]
		if !ok {
			continue
		}
		id := reconciliation.ID
		cost := reconciliation.ConfirmedCost
		upstreamCost := reconciliation.RecordedUpstreamCost
		externalBilledCost := reconciliation.RecordedExternalBilledCost
		internalBilledCost := reconciliation.RecordedInternalBilledCost
		updatedAt := reconciliation.UpdatedAt
		rows[i].ReconciliationID = &id
		rows[i].ReconciliationCost = &cost
		rows[i].ReconciliationUpstreamCost = &upstreamCost
		rows[i].ReconciliationExternalBilledCost = &externalBilledCost
		rows[i].ReconciliationInternalBilledCost = &internalBilledCost
		rows[i].ReconciliationNote = reconciliation.Note
		rows[i].ReconciliationUpdatedAt = &updatedAt
		rows[i].ActualCost = cost
		rows[i].CostSource = "manual_reconciliation"
		rows[i].CostAllocated = false
		rows[i].CostDisputed = false
		rows[i].CostCoverageIncomplete = false
		rows[i].ProfitComparable = true
		rows[i].Profit = rows[i].BilledCost - cost
		rows[i].ProfitRate = profitRate(rows[i].Profit, rows[i].BilledCost)
		rows[i].CostPerRequest = perRequest(cost, rows[i].Requests)
		rows[i].ProfitPerRequest = perRequest(rows[i].Profit, rows[i].Requests)
	}
}

type ohlaoBusinessPerfAgg struct {
	firstTokenWeighted float64
	firstTokenSamples  int64
	durationWeighted   float64
	durationSamples    int64
	tpsWeighted        float64
	tpsSamples         int64
}

func (a *ohlaoBusinessPerfAgg) Add(item ohlaoBusinessAnalysis) {
	if item.Requests <= 0 {
		return
	}
	weight := float64(item.Requests)
	if item.AvgFirstTokenMs != nil {
		a.firstTokenWeighted += *item.AvgFirstTokenMs * weight
		a.firstTokenSamples += item.Requests
	}
	if item.AvgDurationMs != nil {
		a.durationWeighted += *item.AvgDurationMs * weight
		a.durationSamples += item.Requests
	}
	if item.TokensPerSecond != nil {
		a.tpsWeighted += *item.TokensPerSecond * weight
		a.tpsSamples += item.Requests
	}
}

func (a *ohlaoBusinessPerfAgg) AvgFirstTokenMs() *float64 {
	return weightedMetric(a.firstTokenWeighted, a.firstTokenSamples)
}

func (a *ohlaoBusinessPerfAgg) AvgDurationMs() *float64 {
	return weightedMetric(a.durationWeighted, a.durationSamples)
}

func (a *ohlaoBusinessPerfAgg) TokensPerSecond() *float64 {
	return weightedMetric(a.tpsWeighted, a.tpsSamples)
}

func weightedMetric(weighted float64, samples int64) *float64 {
	if samples <= 0 {
		return nil
	}
	v := weighted / float64(samples)
	return &v
}

func applyChannelCostToBusiness(items []ohlaoBusinessAnalysis, channelCosts map[uint]ohlaoChannelCostResult) {
	// Channel balance deductions are authoritative only at channel level.
	// Do not prorate them across customer or administrator requests.
	for i := range items {
		channelCost, ok := channelCosts[items[i].ChannelID]
		if !ok {
			continue
		}
		source := channelCost.Source
		if source == "" {
			source = "channel_snapshot"
		}
		items[i].CostSource = source
		items[i].CostAllocated = false
		items[i].CostCoverageStart = channelCost.CoverageStart
		items[i].CostCoverageEnd = channelCost.CoverageEnd
		items[i].CostCoverageIncomplete = channelCost.CoverageIncomplete
		if items[i].InternalUser {
			items[i].ActualCost = 0
			items[i].Profit = 0
			items[i].ProfitRate = nil
			items[i].CostPerRequest = nil
			items[i].ProfitPerRequest = nil
		}
	}
}

func loadOHLaoUnclassifiedBusinessAnalysis(ctx context.Context, db *sql.DB, accountIDs []int64, r ohlaoBillingRange, internalEmails []string) ([]ohlaoBusinessAnalysis, error) {
	query := `
		select
			coalesce(l.account_id, 0) as account_id,
			coalesce(max(a.name), '') as account_name,
			coalesce(max(a.platform), 'unknown') as platform,
			coalesce(max(a.credentials->>'base_url'), '') as base_url,
			coalesce(max(a.credentials->>'api_key'), '') as api_key,
			(lower(coalesce(u.email, '')) = any($3)) as internal_user,
			coalesce(min(u.email) filter (where lower(coalesce(u.email, '')) = any($3)), '') as user_email,
			count(*) as requests,
			count(*) filter (where coalesce(l.image_count, 0) > 0) as image_requests,
			coalesce(sum(l.image_count), 0) as images,
			coalesce(sum(l.output_tokens), 0) as output_tokens,
			avg(l.first_token_ms) filter (where l.first_token_ms is not null) as avg_first_token_ms,
			avg(l.duration_ms) filter (where l.duration_ms is not null) as avg_duration_ms,
			avg(
				case
					when coalesce(l.output_tokens, 0) > 0
					 and l.duration_ms is not null
					 and l.duration_ms > coalesce(l.first_token_ms, 0)
					then l.output_tokens::numeric / greatest((l.duration_ms - coalesce(l.first_token_ms, 0))::numeric / 1000, 0.001)
				end
			) as tokens_per_second,
			coalesce(sum(coalesce(l.account_stats_cost, l.total_cost) * coalesce(l.account_rate_multiplier, 1)), 0) as actual_cost,
			coalesce(sum(l.actual_cost), 0) as billed_cost,
			coalesce(sum(l.total_cost), 0) as standard_cost,
			max(l.created_at) as last_used_at
		from usage_logs l
		left join users u on u.id = l.user_id
		left join accounts a on a.id = l.account_id
		where l.created_at >= $1
		  and l.created_at < $2
		  and (l.subscription_id is null or lower(coalesce(u.email, '')) = any($3))
	`
	args := []any{r.Start, r.End, pq.Array(internalEmails)}
	if len(accountIDs) > 0 {
		query += ` and (l.account_id is null or not (l.account_id = any($4)))`
		args = append(args, pq.Array(accountIDs))
	}
	query += ` group by coalesce(l.account_id, 0), internal_user order by internal_user asc, requests desc`
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []ohlaoBusinessAnalysis{}
	for rows.Next() {
		var accountID int64
		var rawAccountName string
		var platform string
		var baseURL string
		var apiKey string
		var internalUser bool
		var userEmail string
		var requests int64
		var imageRequests int64
		var images int64
		var outputTokens int64
		var avgFirstTokenMs sql.NullFloat64
		var avgDurationMs sql.NullFloat64
		var tokensPerSecond sql.NullFloat64
		var actualCost float64
		var billedCost float64
		var standardCost float64
		var lastUsedAt sql.NullTime
		if err := rows.Scan(&accountID, &rawAccountName, &platform, &baseURL, &apiKey, &internalUser, &userEmail, &requests, &imageRequests, &images, &outputTokens, &avgFirstTokenMs, &avgDurationMs, &tokensPerSecond, &actualCost, &billedCost, &standardCost, &lastUsedAt); err != nil {
			return nil, err
		}
		displayCost := 0.0
		profit := 0.0
		accountKind := "oauth"
		if strings.TrimSpace(apiKey) != "" {
			accountKind = "api_key"
		}
		accountName := "已删除 / 未匹配账号"
		switch {
		case accountKind == "api_key" && baseURL != "":
			accountName = baseURL
		case accountKind == "api_key" && rawAccountName != "":
			accountName = rawAccountName
		case internalUser && userEmail != "":
			accountName = userEmail
		case baseURL != "":
			accountName = baseURL
		case rawAccountName != "":
			accountName = rawAccountName
		}
		attributionSignature := ohlaoBusinessAttributionSignature(accountID, accountKind, baseURL, accountName, userEmail)
		attributionKind := "oauth_pool"
		if accountKind == "api_key" {
			attributionKind = "api_key_url"
		}
		if accountKind == "api_key" && isOHLaoLocalPoolBaseURL(baseURL) {
			attributionKind = "owned_pool"
		}
		classification := classifyBusinessLedger(attributionKind, accountKind, nil, nil, accountID, baseURL, accountName)
		items = append(items, ohlaoBusinessAnalysis{
			ChannelName:           "未分类",
			ChannelType:           "unclassified",
			AccountID:             accountID,
			AccountName:           accountName,
			BaseURL:               baseURL,
			AccountKind:           accountKind,
			AttributionSignature:  attributionSignature,
			AttributionSignatures: []string{attributionSignature},
			IsLocalPool:           isOHLaoOwnedPoolAccount(accountKind, baseURL),
			UserEmail:             userEmail,
			InternalUser:          internalUser,
			Platform:              platform,
			Schedulable:           false,
			Requests:              requests,
			ImageRequests:         imageRequests,
			Images:                images,
			OutputTokens:          outputTokens,
			AvgFirstTokenMs:       nullFloatPtr(avgFirstTokenMs),
			AvgDurationMs:         nullFloatPtr(avgDurationMs),
			TokensPerSecond:       nullFloatPtr(tokensPerSecond),
			ActualCost:            displayCost,
			BilledCost:            billedCost,
			StandardCost:          standardCost,
			CostSource:            "none",
			LedgerCategory:        classification.LedgerCategory,
			CostCategory:          classification.CostCategory,
			EntityKind:            classification.EntityKind,
			EntityKey:             classification.EntityKey,
			Profit:                profit,
			ProfitRate:            nil,
			CostPerRequest:        nil,
			ProfitPerRequest:      nil,
			LastUsedAt:            nullTimePtr(lastUsedAt),
			Unclassified:          true,
		})
		_ = actualCost
	}
	return items, rows.Err()
}

func ohlaoBusinessAttributionSignature(accountID int64, accountKind string, baseURL string, accountName string, userEmail string) string {
	kind := normalizeBusinessAccountKind(accountKind, baseURL)
	if accountID > 0 {
		return fmt.Sprintf("acct:%d", accountID)
	}
	parts := []string{
		kind,
		strings.ToLower(strings.TrimSpace(baseURL)),
		strings.ToLower(strings.TrimSpace(accountName)),
		strings.ToLower(strings.TrimSpace(userEmail)),
	}
	sum := sha1.Sum([]byte(strings.Join(parts, "\x00")))
	return "anon:" + hex.EncodeToString(sum[:])
}
