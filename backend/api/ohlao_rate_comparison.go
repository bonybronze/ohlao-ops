package api

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

type ohlaoChannelCostSample struct {
	ChannelID uint
	TodayCost float64
	TotalCost *float64
	SampledAt time.Time
}

type ohlaoChannelBalanceSample struct {
	ChannelID uint
	Balance   float64
	SampledAt time.Time
}

type ohlaoChannelCostResult struct {
	Cost               float64
	Source             string
	CoverageStart      *time.Time
	CoverageEnd        *time.Time
	CoverageIncomplete bool
	// DailyBillSyncedAt is set only for an explicit same-day upstream
	// usage-stats bill (channel_cost_daily source upstream_usage_stats).
	// Such a bill synced at or after the latest cost snapshot is newer,
	// day-bounded evidence and must not be overridden by snapshot sums
	// whose cross-midnight delta may include pre-midnight spend (#47).
	DailyBillSyncedAt *time.Time
}

func loadOHLaoChannelCostsForBusiness(ctx context.Context, d *Deps, r ohlaoBillingRange, channels []storage.Channel, channelIDs map[uint]bool) (map[uint]ohlaoChannelCostResult, error) {
	out := map[uint]ohlaoChannelCostResult{}
	allowedChannelIDs := map[uint]bool{}
	if channels != nil {
		for _, channel := range channels {
			if len(channelIDs) == 0 || channelIDs[channel.ID] {
				allowedChannelIDs[channel.ID] = true
			}
		}
	}
	if r.Key == "total" {
		// Prefer the upstream-reported total. The recharge ledger is only a
		// fallback for channels whose upstream total is zero or unavailable.
		for channelID, cost := range loadOHLaoCurrentTotalCosts(r, channels, channelIDs, nil) {
			out[channelID] = cost
		}
	} else {
		var err error
		out, err = loadOHLaoChannelDailyCosts(ctx, d, r, channels, channelIDs)
		if err != nil {
			return nil, err
		}
	}

	samples := map[uint][]ohlaoChannelCostSample{}
	addSample := func(sample ohlaoChannelCostSample) {
		if sample.ChannelID == 0 || sample.TodayCost < 0 || sample.SampledAt.IsZero() {
			return
		}
		if channels != nil && !allowedChannelIDs[sample.ChannelID] {
			return
		}
		samples[sample.ChannelID] = append(samples[sample.ChannelID], sample)
	}

	if d != nil && d.DB != nil {
		sampleChannelIDs, scoped := ohlaoCostSampleChannelIDs(r, channels, channelIDs, out)
		if !scoped || len(sampleChannelIDs) > 0 {
			baselines, rows, err := loadOHLaoChannelCostSamples(ctx, d.DB, r.Start, r.End, sampleChannelIDs)
			if err != nil {
				return nil, err
			}
			for _, row := range baselines {
				addSample(row)
			}
			for _, row := range rows {
				addSample(row)
			}
		}
	}

	now := time.Now().In(r.Start.Location())
	if r.Start.Before(now) && r.End.After(now) {
		for _, channel := range channels {
			if _, ok := out[channel.ID]; ok {
				continue
			}
			if channel.TodayCost != nil {
				sampledAt := now
				if channel.LastBalanceAt != nil && !channel.LastBalanceAt.IsZero() {
					sampledAt = channel.LastBalanceAt.In(r.Start.Location())
				}
				if sampledAt.Before(r.Start) || !sampledAt.Before(r.End) {
					continue
				}
				totalCost := channel.TotalCost
				addSample(ohlaoChannelCostSample{
					ChannelID: channel.ID,
					TodayCost: *channel.TodayCost,
					TotalCost: totalCost,
					SampledAt: sampledAt,
				})
			}
		}
	}

	nonBeijingResetByChannel := map[uint]bool{}
	for _, channel := range channels {
		if channel.NonBeijingDayReset {
			nonBeijingResetByChannel[channel.ID] = true
		}
	}
	for channelID, rows := range samples {
		existing, hasExisting := out[channelID]
		if hasExisting && !existing.CoverageIncomplete && r.Key != "today" {
			continue
		}
		if hasExisting && r.Key == "today" && ohlaoExplicitDailyBillIsNewer(existing, rows, r.Start, r.End) {
			continue
		}
		coverageStart, coverageEnd, coverageIncomplete := ohlaoChannelCostCoverage(rows, r.Start, r.End)
		if r.Key == "today" && ohlaoCrossMidnightTodayDeltaAmbiguous(rows, r.Start, r.End, nonBeijingResetByChannel[channelID]) {
			// The first in-range increment spans Beijing midnight with no
			// sample at the boundary, so part of it may be pre-midnight
			// spend. Keep the estimate but mark it pending reconciliation
			// instead of presenting it as a confirmed today cost (#47).
			coverageIncomplete = true
		}
		result := ohlaoChannelCostResult{
			Source:             "channel_snapshot",
			CoverageStart:      coverageStart,
			CoverageEnd:        coverageEnd,
			CoverageIncomplete: coverageIncomplete,
		}
		// The upstream "today" counter has the exact business-day boundary and
		// may reset after a recharge. Sum its segments for an open day instead of
		// using a cumulative counter whose first sample can include pre-midnight
		// traffic.
		if r.Key == "today" || ohlaoBillingDayCount(r) == 1 || hasExisting {
			result.Cost = sumOHLaoTodayCostIncrements(rows, r.Start, r.End)
			if hasExisting && r.Key == "today" {
				if result.CoverageIncomplete {
					continue
				}
				out[channelID] = result
				continue
			}
			if hasExisting && result.Cost <= existing.Cost+0.0000001 {
				continue
			}
			out[channelID] = result
			continue
		}
		if total, ok := sumOHLaoTotalCostIncrements(rows, r.Start, r.End); ok {
			result.Cost = total
			out[channelID] = result
			continue
		}
		result.Cost = sumOHLaoTodayCostIncrements(rows, r.Start, r.End)
		out[channelID] = result
	}
	if r.Key == "today" {
		balanceCosts, err := loadOHLaoTodayBalanceCosts(ctx, d, r, channelIDs)
		if err != nil {
			return nil, err
		}
		for _, channel := range channels {
			if len(channelIDs) > 0 && !channelIDs[channel.ID] {
				continue
			}
			if channel.Type == storage.ChannelTypeOllama || channel.Type == storage.ChannelTypeAPICompat {
				continue
			}
			current := out[channel.ID]
			if channel.NonBeijingDayReset && !ohlaoExplicitDailyBillIsNewer(current, samples[channel.ID], r.Start, r.End) {
				if resolved, ok := resolveOHLaoNonBeijingTodayCost(
					samples[channel.ID],
					r,
					current,
					balanceCosts[channel.ID],
				); ok {
					current = resolved
					out[channel.ID] = resolved
				}
			}

			// A live usage page can stop returning rows while balance polling
			// remains healthy. Prefer the newer balance evidence when it proves
			// more spend, but keep the open-day result explicitly unverified.
			balance, ok := balanceCosts[channel.ID]
			_, _, snapshotCoverageIncomplete := ohlaoChannelCostCoverage(samples[channel.ID], r.Start, r.End)
			staleUsageHistory := current.Source == storage.ChannelCostSourceUsageRecords && snapshotCoverageIncomplete
			if ok && (current.Source == "" || current.CoverageIncomplete || (staleUsageHistory && balance.Cost > current.Cost+0.0000001)) {
				balance.Source = "channel_balance_delta_estimate"
				balance.CoverageIncomplete = true
				out[channel.ID] = balance
			}
		}
	}
	if r.Key == "total" {
		fallbackIDs := map[uint]bool{}
		for _, channel := range channels {
			if len(channelIDs) > 0 && !channelIDs[channel.ID] {
				continue
			}
			if channel.Type == storage.ChannelTypeOllama || channel.Type == storage.ChannelTypeAPICompat {
				continue
			}
			if existing, ok := out[channel.ID]; ok && existing.Cost > 0 {
				continue
			}
			fallbackIDs[channel.ID] = true
		}
		for channelID, fallback := range loadOHLaoRechargeLedgerCosts(ctx, d, r, channels, fallbackIDs) {
			if fallback.Cost <= 0 {
				continue
			}
			fallback.Source = "recharge_ledger_cumulative"
			fallback.CoverageIncomplete = false
			out[channelID] = fallback
		}
	}
	return out, nil
}

func resolveOHLaoNonBeijingTodayCost(
	rows []ohlaoChannelCostSample,
	r ohlaoBillingRange,
	snapshotResult ohlaoChannelCostResult,
	balanceResult ohlaoChannelCostResult,
) (ohlaoChannelCostResult, bool) {
	if total, ok := sumOHLaoTotalCostIncrements(rows, r.Start, r.End); ok {
		snapshotResult.Cost = total
		snapshotResult.Source = "channel_total_cost_delta"
		if ohlaoCrossMidnightTotalDeltaAmbiguous(rows, r.Start, r.End) {
			// The cumulative delta starts from a pre-midnight baseline, so
			// the segment crossing Beijing midnight cannot be attributed
			// to today without an explicit daily bill (#47).
			snapshotResult.CoverageIncomplete = true
		}
		return snapshotResult, true
	}
	if balanceResult.Source != "" {
		return balanceResult, true
	}
	return ohlaoChannelCostResult{}, false
}

// ohlaoExplicitDailyBillIsNewer reports whether existing is an explicit
// same-day upstream usage-stats bill synced at or after the latest in-range
// cost snapshot. Such a bill is day-bounded evidence; snapshot sums must not
// override it with a cross-midnight delta that may include yesterday (#47).
func ohlaoExplicitDailyBillIsNewer(existing ohlaoChannelCostResult, rows []ohlaoChannelCostSample, start, end time.Time) bool {
	if existing.DailyBillSyncedAt == nil || existing.CoverageIncomplete {
		return false
	}
	var latest time.Time
	for _, row := range rows {
		if row.SampledAt.Before(start) || !row.SampledAt.Before(end) {
			continue
		}
		if row.SampledAt.After(latest) {
			latest = row.SampledAt
		}
	}
	return latest.IsZero() || !existing.DailyBillSyncedAt.Before(latest)
}

// ohlaoCrossMidnightBaseline returns the last sample before the Beijing day
// boundary and the first sample inside the range when the segment between
// them is long enough that its delta cannot be attributed to today. A
// baseline within the same one-hour tolerance the coverage check uses is
// treated as a boundary baseline. Returns ok=false when there is no
// cross-boundary segment to judge.
func ohlaoCrossMidnightBaseline(rows []ohlaoChannelCostSample, start, end time.Time) (baseline, first ohlaoChannelCostSample, ok bool) {
	if start.Hour() != 0 || start.Minute() != 0 || start.Second() != 0 || start.Nanosecond() != 0 {
		return baseline, first, false
	}
	sorted := make([]ohlaoChannelCostSample, len(rows))
	copy(sorted, rows)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].SampledAt.Before(sorted[j].SampledAt) })
	hasBaseline, hasFirst := false, false
	for _, row := range sorted {
		if row.SampledAt.Before(start) {
			baseline, hasBaseline = row, true
			continue
		}
		if row.SampledAt.Before(end) {
			first, hasFirst = row, true
			break
		}
	}
	if !hasBaseline || !hasFirst {
		return baseline, first, false
	}
	if baseline.SampledAt.After(start.Add(-time.Hour)) {
		return baseline, first, false
	}
	return baseline, first, true
}

// ohlaoCrossMidnightTodayDeltaAmbiguous reports whether the amount the
// "today" counter attributes to today across Beijing midnight may include
// pre-midnight spend (#47). A counter drop, or a reset segment that provably
// started after a non-zero baseline, is reset evidence for channels whose
// counter resets at Beijing midnight; a baseline already at zero means the
// segment started before midnight (e.g. a 23:00 reset), so the whole first
// in-range value is unattributable. Non-Beijing-reset channels get no such
// exemption because their reset is not at the business-day boundary.
func ohlaoCrossMidnightTodayDeltaAmbiguous(rows []ohlaoChannelCostSample, start, end time.Time, nonBeijingReset bool) bool {
	baseline, first, ok := ohlaoCrossMidnightBaseline(rows, start, end)
	if !ok {
		return false
	}
	const epsilon = 0.0000001
	if !nonBeijingReset {
		if first.TodayCost < baseline.TodayCost-epsilon {
			return false
		}
		if baseline.TodayCost > epsilon && ohlaoTodayCostStartsNewSegment(baseline, first) {
			return false
		}
	}
	attributed := first.TodayCost - baseline.TodayCost
	if baseline.TodayCost <= epsilon || first.TodayCost < baseline.TodayCost-epsilon {
		attributed = first.TodayCost
	}
	return attributed > epsilon
}

// ohlaoCrossMidnightTotalDeltaAmbiguous is the cumulative-counter variant:
// a positive total-cost delta from a pre-midnight baseline to the first
// in-range sample spans the boundary and cannot be split by day (#47).
func ohlaoCrossMidnightTotalDeltaAmbiguous(rows []ohlaoChannelCostSample, start, end time.Time) bool {
	baseline, first, ok := ohlaoCrossMidnightBaseline(rows, start, end)
	if !ok || baseline.TotalCost == nil || first.TotalCost == nil {
		return false
	}
	return *first.TotalCost-*baseline.TotalCost > 0.0000001
}

func loadOHLaoTodayBalanceCosts(ctx context.Context, d *Deps, r ohlaoBillingRange, channelIDs map[uint]bool) (map[uint]ohlaoChannelCostResult, error) {
	out := map[uint]ohlaoChannelCostResult{}
	if d == nil || d.DB == nil || r.Key != "today" {
		return out, nil
	}
	now := time.Now().In(r.Start.Location())
	end := r.End
	if end.After(now) {
		end = now
	}
	var samples []ohlaoChannelBalanceSample
	query := d.DB.WithContext(ctx).Table("balance_snapshots").Select("channel_id, balance, sampled_at").Where("sampled_at >= ? AND sampled_at <= ?", r.Start, end).Order("channel_id asc, sampled_at asc")
	if len(channelIDs) > 0 {
		ids := make([]uint, 0, len(channelIDs))
		for channelID := range channelIDs {
			ids = append(ids, channelID)
		}
		query = query.Where("channel_id IN ?", ids)
	}
	if err := query.Scan(&samples).Error; err != nil {
		return nil, err
	}
	first := map[uint]ohlaoChannelBalanceSample{}
	last := map[uint]ohlaoChannelBalanceSample{}
	inferredRecharges := map[uint]float64{}
	previous := map[uint]ohlaoChannelBalanceSample{}
	for _, sample := range samples {
		if prior, ok := previous[sample.ChannelID]; ok && sample.Balance > prior.Balance+0.0000001 {
			inferredRecharges[sample.ChannelID] += sample.Balance - prior.Balance
		}
		if _, ok := first[sample.ChannelID]; !ok {
			first[sample.ChannelID] = sample
		}
		last[sample.ChannelID] = sample
		previous[sample.ChannelID] = sample
	}
	for channelID, opening := range first {
		closing := last[channelID]
		if opening.SampledAt.After(r.Start.Add(time.Hour)) || closing.SampledAt.Before(now.Add(-time.Hour)) {
			continue
		}
		// Cumulative recharge totals can be discovered today even when the
		// underlying recharge happened earlier. Only a balance increase observed
		// inside this range is valid evidence for a live-day estimate.
		recharge := inferredRecharges[channelID]
		openingAt, closingAt := opening.SampledAt, closing.SampledAt
		out[channelID] = ohlaoChannelCostResult{Cost: opening.Balance + recharge - closing.Balance, Source: "channel_balance_delta", CoverageStart: &openingAt, CoverageEnd: &closingAt}
	}
	return out, nil
}
func loadOHLaoCurrentTotalCosts(r ohlaoBillingRange, channels []storage.Channel, channelIDs map[uint]bool, existing map[uint]ohlaoChannelCostResult) map[uint]ohlaoChannelCostResult {
	out := map[uint]ohlaoChannelCostResult{}
	now := time.Now().In(r.Start.Location())
	for i := range channels {
		channel := channels[i]
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		if len(channelIDs) == 0 && !channel.MonitorEnabled {
			continue
		}
		if _, ok := existing[channel.ID]; ok {
			continue
		}
		if channel.TotalCost == nil || *channel.TotalCost < 0 {
			continue
		}
		coverageStart := r.Start
		coverageEnd := now
		if channel.LastBalanceAt != nil && !channel.LastBalanceAt.IsZero() {
			coverageEnd = channel.LastBalanceAt.In(r.Start.Location())
		}
		out[channel.ID] = ohlaoChannelCostResult{
			Cost:          *channel.TotalCost,
			Source:        "channel_total_cost",
			CoverageStart: &coverageStart,
			CoverageEnd:   &coverageEnd,
		}
	}
	return out
}

func loadOHLaoRechargeLedgerCosts(ctx context.Context, d *Deps, r ohlaoBillingRange, channels []storage.Channel, channelIDs map[uint]bool) map[uint]ohlaoChannelCostResult {
	out := map[uint]ohlaoChannelCostResult{}
	if len(channelIDs) == 0 || d == nil || d.ChannelSvc == nil {
		return out
	}
	selected := make([]storage.Channel, 0, len(channels))
	for _, channel := range channels {
		if channelIDs[channel.ID] && channel.MonitorEnabled {
			selected = append(selected, channel)
		}
	}
	var mu sync.Mutex
	runChannelBatch(ctx, d, selected, func(channel storage.Channel) {
		channelCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		resolved, conn, err := channelservice.PrepareConnector(channelCtx, d.ChannelSvc, &channel)
		if err != nil {
			return
		}
		ledgerGetter, ok := conn.(connector.RechargeLedgerGetter)
		if !ok {
			return
		}
		session, err := d.ChannelSvc.EnsureSession(channelCtx, &channel, resolved, conn)
		if err != nil {
			return
		}
		ledger, err := ledgerGetter.GetRechargeLedger(channelCtx, resolved, session)
		if err != nil || ledger == nil || (ledger.CompletedOrders <= 0 && ledger.TotalCompletedAmount <= 0) {
			return
		}
		balance, err := conn.GetBalance(channelCtx, resolved, session)
		if err != nil || balance == nil {
			return
		}
		cost := math.Max(0, ledger.TotalCompletedAmount-balance.Balance)
		coverageStart, coverageEnd := r.Start, ledger.SampledAt
		if coverageEnd.IsZero() {
			coverageEnd = time.Now().In(r.Start.Location())
		}
		mu.Lock()
		out[channel.ID] = ohlaoChannelCostResult{
			Cost: cost, Source: "recharge_ledger", CoverageStart: &coverageStart, CoverageEnd: &coverageEnd,
		}
		mu.Unlock()
	})
	return out
}

func loadOHLaoChannelDailyCosts(ctx context.Context, d *Deps, r ohlaoBillingRange, channels []storage.Channel, channelIDs map[uint]bool) (map[uint]ohlaoChannelCostResult, error) {
	out := map[uint]ohlaoChannelCostResult{}
	if d == nil || d.DB == nil {
		return out, nil
	}
	expectedDays := ohlaoBillingDayCount(r)
	if expectedDays <= 0 {
		return out, nil
	}
	type row struct {
		ChannelID          uint
		Cost               float64
		Days               int64
		PendingDays        int64
		UnverifiedZeroDays int64
		UsageRecordDays    int64
		BalanceDays        int64
		FirstDate          string
		LastDate           string
	}
	query := d.DB.WithContext(ctx).
		Table("channel_cost_daily").
		Select("channel_id, coalesce(sum(cost), 0) as cost, count(*) as days, coalesce(sum(case when source = 'pending_reconciliation' then 1 else 0 end), 0) as pending_days, coalesce(sum(case when cost <= 0 and source not in ('frozen_upstream', 'balance_reconciled') then 1 else 0 end), 0) as unverified_zero_days, coalesce(sum(case when source = 'usage_records_local' then 1 else 0 end), 0) as usage_record_days, coalesce(sum(case when source = 'balance_reconciled' then 1 else 0 end), 0) as balance_days, min(cost_date) as first_date, max(cost_date) as last_date").
		Where("cost_date >= ? and cost_date <= ?", r.StartLabel, r.EndLabel).
		Group("channel_id")
	var scopedIDs []uint
	if channels != nil {
		ids := make([]uint, 0, len(channels))
		for _, channel := range channels {
			if len(channelIDs) == 0 || channelIDs[channel.ID] {
				ids = append(ids, channel.ID)
			}
		}
		if len(ids) == 0 {
			return out, nil
		}
		scopedIDs = ids
		query = query.Where("channel_id in ?", ids)
	} else if len(channelIDs) > 0 {
		ids := make([]uint, 0, len(channelIDs))
		for id := range channelIDs {
			ids = append(ids, id)
		}
		scopedIDs = ids
		query = query.Where("channel_id in ?", ids)
	}
	var rows []row
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	loc := r.Start.Location()
	for _, item := range rows {
		if item.Days <= 0 {
			continue
		}
		// A live-day history request can legitimately return no rows even while
		// balance and cost snapshots already prove usage. Do not let that empty
		// response mask the live evidence as a confirmed zero cost.
		if r.Key == "today" && item.Cost <= 0.0000001 && item.UnverifiedZeroDays > 0 {
			continue
		}
		coverageStart, _ := parseOHLaoBillingDate(item.FirstDate, loc)
		coverageEnd, _ := parseOHLaoBillingDate(item.LastDate, loc)
		coverageEnd = coverageEnd.AddDate(0, 0, 1)
		source := "channel_history"
		if int(item.UsageRecordDays) == expectedDays {
			source = storage.ChannelCostSourceUsageRecords
		} else if int(item.BalanceDays) == expectedDays {
			source = storage.ChannelCostSourceBalanceReconciled
		}
		coverageIncomplete := int(item.Days) < expectedDays || item.PendingDays > 0 || item.UnverifiedZeroDays > 0
		if item.PendingDays > 0 || item.UnverifiedZeroDays > 0 {
			source = storage.ChannelCostSourcePendingReconciliation
		}
		out[item.ChannelID] = ohlaoChannelCostResult{
			Cost:               item.Cost,
			Source:             source,
			CoverageStart:      &coverageStart,
			CoverageEnd:        &coverageEnd,
			CoverageIncomplete: coverageIncomplete,
		}
	}
	if r.Key == "today" && len(out) > 0 {
		// Record when today's explicit upstream usage-stats bill was synced
		// so a newer bill wins over cross-midnight snapshot sums (#47).
		type billRow struct {
			ChannelID uint
			SyncedAt  time.Time
		}
		billQuery := d.DB.WithContext(ctx).
			Table("channel_cost_daily").
			Select("channel_id, synced_at").
			Where("cost_date = ? and source = ?", r.StartLabel, storage.ChannelCostSourceUpstreamUsageStats)
		if len(scopedIDs) > 0 {
			billQuery = billQuery.Where("channel_id in ?", scopedIDs)
		}
		var bills []billRow
		if err := billQuery.Scan(&bills).Error; err != nil {
			return nil, err
		}
		for _, bill := range bills {
			if entry, ok := out[bill.ChannelID]; ok && !bill.SyncedAt.IsZero() {
				syncedAt := bill.SyncedAt
				entry.DailyBillSyncedAt = &syncedAt
				out[bill.ChannelID] = entry
			}
		}
	}
	return out, nil
}

func syncOHLaoChannelCostHistory(ctx context.Context, d *Deps, r ohlaoBillingRange, channels []storage.Channel, channelIDs map[uint]bool) ([]ohlaoChannelCostSyncItem, error) {
	if d == nil || d.Rates == nil || d.ChannelSvc == nil {
		return nil, errors.New("cost history sync services are not configured")
	}
	targets := make([]storage.Channel, 0, len(channels))
	for i := range channels {
		channel := channels[i]
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		if len(channelIDs) == 0 && !channel.MonitorEnabled {
			continue
		}
		targets = append(targets, channel)
	}
	if len(targets) == 0 {
		return []ohlaoChannelCostSyncItem{}, nil
	}

	resultsByID := make(map[uint]ohlaoChannelCostSyncItem, len(targets))
	var resultsMu sync.Mutex
	runChannelBatch(ctx, d, targets, func(channel storage.Channel) {
		item := ohlaoChannelCostSyncItem{
			ChannelID:   channel.ID,
			ChannelName: channel.Name,
			Source:      storage.ChannelCostSourceUsageRecords,
			StartDate:   r.StartLabel,
			EndDate:     r.EndLabel,
		}
		channelCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		defer cancel()

		resolved, conn, err := channelservice.PrepareConnector(channelCtx, d.ChannelSvc, &channel)
		if err != nil {
			item.Error = err.Error()
		} else if rangeGetter, ok := conn.(connector.CostRangeGetter); !ok {
			item.Error = "connector does not support cost history"
		} else if session, sErr := d.ChannelSvc.EnsureSession(channelCtx, &channel, resolved, conn); sErr != nil {
			item.Error = sErr.Error()
		} else if result, rErr := rangeGetter.GetCostForRange(channelCtx, resolved, session, r.Start, r.End); rErr != nil {
			item.Error = rErr.Error()
		} else if result == nil {
			item.Error = "empty cost history response"
		} else {
			daily := ohlaoNormalizeCostDailyPoints(result, r)
			for _, point := range daily {
				if !point.Observed {
					continue
				}
				if uErr := d.Rates.UpsertChannelCostDaily(&storage.ChannelCostDaily{
					ChannelID: channel.ID,
					CostDate:  point.Date,
					Cost:      point.Cost,
					Source:    item.Source,
					SyncedAt:  time.Now(),
				}); uErr != nil {
					item.Error = uErr.Error()
					break
				}
				item.Cost += point.Cost
				item.Days++
			}
		}
		resultsMu.Lock()
		resultsByID[channel.ID] = item
		resultsMu.Unlock()
	})

	items := make([]ohlaoChannelCostSyncItem, 0, len(targets))
	for _, ch := range targets {
		if item, ok := resultsByID[ch.ID]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func ohlaoNormalizeCostDailyPoints(result *connector.CostRangeResult, r ohlaoBillingRange) []connector.CostDailyPoint {
	byDate := map[string]connector.CostDailyPoint{}
	if result != nil {
		for _, point := range result.Daily {
			date := strings.TrimSpace(point.Date)
			if date == "" {
				continue
			}
			aggregated := byDate[date]
			aggregated.Date = date
			aggregated.Cost += point.Cost
			aggregated.Observed = aggregated.Observed || point.Observed
			byDate[date] = aggregated
		}
	}
	points := []connector.CostDailyPoint{}
	start, end := ohlaoBillingLabelRange(r)
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		date := day.Format("2006-01-02")
		point := byDate[date]
		point.Date = date
		points = append(points, point)
	}
	if len(points) == 0 && result != nil && result.Cost > 0.0000001 {
		points = append(points, connector.CostDailyPoint{Date: r.StartLabel, Cost: result.Cost, Observed: true})
	}
	return points
}

func ohlaoBillingDayStart(t time.Time) time.Time {
	loc := t.Location()
	return time.Date(t.In(loc).Year(), t.In(loc).Month(), t.In(loc).Day(), 0, 0, 0, 0, loc)
}

func ohlaoBillingDayCount(r ohlaoBillingRange) int {
	start, end := ohlaoBillingLabelRange(r)
	if end.Before(start) {
		return 0
	}
	count := 0
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		count++
	}
	return count
}

func ohlaoBillingLabelRange(r ohlaoBillingRange) (time.Time, time.Time) {
	loc := r.Start.Location()
	start, ok := parseOHLaoBillingDate(r.StartLabel, loc)
	if !ok {
		start = ohlaoBillingDayStart(r.Start)
	}
	end, ok := parseOHLaoBillingDate(r.EndLabel, loc)
	if !ok {
		end = ohlaoBillingDayStart(r.End.AddDate(0, 0, -1))
	}
	return start, end
}

func ohlaoChannelCostCoverage(rows []ohlaoChannelCostSample, start, end time.Time) (*time.Time, *time.Time, bool) {
	now := time.Now().In(start.Location())
	if start.Before(now) && end.After(now) {
		end = now
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].SampledAt.Before(rows[j].SampledAt)
	})

	var coverageStart *time.Time
	var coverageEnd *time.Time
	for _, row := range rows {
		if row.SampledAt.Before(start) {
			v := start
			coverageStart = &v
			continue
		}
		if !row.SampledAt.Before(end) {
			continue
		}
		if coverageStart == nil {
			v := ohlaoSampleDayStart(row.SampledAt, start.Location())
			if v.Before(start) {
				v = start
			}
			coverageStart = &v
		}
		v := row.SampledAt
		coverageEnd = &v
	}
	if coverageStart == nil && coverageEnd == nil {
		return nil, nil, true
	}
	incomplete := coverageStart != nil && coverageStart.After(start.Add(time.Hour))
	if coverageEnd == nil || coverageEnd.Before(end.Add(-time.Hour)) {
		incomplete = true
	}
	return coverageStart, coverageEnd, incomplete
}

func sumOHLaoTotalCostIncrements(rows []ohlaoChannelCostSample, start, end time.Time) (float64, bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].SampledAt.Before(rows[j].SampledAt)
	})

	const epsilon = 0.0000001
	var total float64
	var previous *float64
	hasBaseline := false
	hasInRange := false
	for _, row := range rows {
		if row.TotalCost == nil {
			continue
		}
		cost := *row.TotalCost
		if row.SampledAt.Before(start) {
			v := cost
			previous = &v
			hasBaseline = true
			continue
		}
		if !row.SampledAt.Before(end) {
			continue
		}
		hasInRange = true
		if previous == nil {
			v := cost
			previous = &v
			continue
		}
		delta := cost - *previous
		if delta > epsilon {
			total += delta
		}
		v := cost
		previous = &v
	}
	return total, hasBaseline && hasInRange
}

func sumOHLaoTodayCostIncrements(rows []ohlaoChannelCostSample, start, end time.Time) float64 {
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].SampledAt.Before(rows[j].SampledAt)
	})
	rows = filterOHLaoTransientTodayCostOutliers(rows, start.Location())

	const epsilon = 0.0000001
	var total float64
	var previous *ohlaoChannelCostSample
	for _, row := range rows {
		if row.SampledAt.Before(start) {
			v := row
			previous = &v
			continue
		}
		if !row.SampledAt.Before(end) {
			continue
		}
		if previous == nil {
			if dayStart := ohlaoSampleDayStart(row.SampledAt, start.Location()); !dayStart.Before(start) && row.TodayCost > epsilon {
				total += row.TodayCost
			}
			v := row
			previous = &v
			continue
		}
		delta := row.TodayCost - previous.TodayCost
		dayChanged := !ohlaoSampleDayStart(row.SampledAt, start.Location()).Equal(
			ohlaoSampleDayStart(previous.SampledAt, start.Location()),
		)
		switch {
		case dayChanged && ohlaoTodayCostStartsNewSegment(*previous, row):
			total += row.TodayCost
		case delta > epsilon:
			total += delta
		case delta < -epsilon:
			if ohlaoTodayCostIsReset(*previous, row) {
				total += row.TodayCost
			} else {
				total += delta
				if total < 0 {
					total = 0
				}
			}
		}
		v := row
		previous = &v
	}
	return total
}

func filterOHLaoTransientTodayCostOutliers(rows []ohlaoChannelCostSample, loc *time.Location) []ohlaoChannelCostSample {
	if len(rows) < 3 {
		return rows
	}
	filtered := make([]ohlaoChannelCostSample, 0, len(rows))
	filtered = append(filtered, rows[0])
	for i := 1; i < len(rows)-1; i++ {
		previous := filtered[len(filtered)-1]
		current := rows[i]
		next := rows[i+1]
		if isOHLaoTransientTodayCostOutlier(previous, current, next, loc) {
			continue
		}
		filtered = append(filtered, current)
	}
	filtered = append(filtered, rows[len(rows)-1])
	return filtered
}

func isOHLaoTransientTodayCostOutlier(previous, current, next ohlaoChannelCostSample, loc *time.Location) bool {
	if !ohlaoSampleDayStart(previous.SampledAt, loc).Equal(ohlaoSampleDayStart(current.SampledAt, loc)) ||
		!ohlaoSampleDayStart(current.SampledAt, loc).Equal(ohlaoSampleDayStart(next.SampledAt, loc)) {
		return false
	}
	if next.SampledAt.Sub(previous.SampledAt) > 2*time.Hour {
		return false
	}
	dropTolerance := math.Max(0.01, previous.TodayCost*0.02)
	if previous.TodayCost-current.TodayCost <= dropTolerance || next.TodayCost < previous.TodayCost-dropTolerance {
		return false
	}
	if previous.TotalCost == nil || current.TotalCost == nil || next.TotalCost == nil {
		return false
	}
	totalBase := math.Max(math.Abs(*previous.TotalCost), math.Abs(*next.TotalCost))
	totalTolerance := math.Max(0.01, totalBase*0.001)
	return math.Abs(*current.TotalCost-*previous.TotalCost) <= totalTolerance &&
		math.Abs(*next.TotalCost-*previous.TotalCost) <= totalTolerance
}

func ohlaoTodayCostStartsNewSegment(previous, current ohlaoChannelCostSample) bool {
	const epsilon = 0.0000001
	if current.TodayCost < previous.TodayCost-epsilon {
		return true
	}
	if previous.TotalCost == nil || current.TotalCost == nil {
		return false
	}
	totalDelta := *current.TotalCost - *previous.TotalCost
	if totalDelta <= epsilon {
		return false
	}
	tolerance := math.Max(0.01, current.TodayCost*0.01)
	return math.Abs(totalDelta-current.TodayCost) <= tolerance
}

func ohlaoTodayCostIsReset(previous, current ohlaoChannelCostSample) bool {
	const epsilon = 0.0000001
	if previous.TotalCost != nil && current.TotalCost != nil {
		if current.TodayCost <= epsilon && *current.TotalCost <= epsilon {
			return true
		}
		return *current.TotalCost >= *previous.TotalCost-epsilon
	}
	return current.TodayCost <= epsilon
}

func ohlaoSampleDayStart(t time.Time, loc *time.Location) time.Time {
	inLoc := t.In(loc)
	return time.Date(inLoc.Year(), inLoc.Month(), inLoc.Day(), 0, 0, 0, 0, loc)
}

func ohlaoCostSampleChannelIDs(
	r ohlaoBillingRange,
	channels []storage.Channel,
	channelIDs map[uint]bool,
	existing map[uint]ohlaoChannelCostResult,
) ([]uint, bool) {
	var candidates []uint
	scoped := false
	if channels != nil {
		scoped = true
		for _, channel := range channels {
			if len(channelIDs) > 0 && !channelIDs[channel.ID] {
				continue
			}
			candidates = append(candidates, channel.ID)
		}
	} else if len(channelIDs) > 0 {
		scoped = true
		for id := range channelIDs {
			candidates = append(candidates, id)
		}
	}
	if !scoped {
		return nil, false
	}
	if len(candidates) == 0 {
		return nil, true
	}
	need := make([]uint, 0, len(candidates))
	seen := make(map[uint]bool, len(candidates))
	for _, id := range candidates {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		if res, ok := existing[id]; ok && !res.CoverageIncomplete && r.Key != "today" {
			continue
		}
		need = append(need, id)
	}
	sort.Slice(need, func(i, j int) bool { return need[i] < need[j] })
	return need, true
}

func loadOHLaoChannelCostSamples(
	ctx context.Context,
	db *gorm.DB,
	start, end time.Time,
	channelIDs []uint,
) ([]ohlaoChannelCostSample, []ohlaoChannelCostSample, error) {
	if db == nil {
		return nil, nil, nil
	}
	var baselines []ohlaoChannelCostSample
	baselineSQL := `
		SELECT channel_id, today_cost, total_cost, sampled_at
		FROM (
			SELECT channel_id, today_cost, total_cost, sampled_at,
			       ROW_NUMBER() OVER (PARTITION BY channel_id ORDER BY sampled_at DESC, id DESC) AS rn
			FROM cost_snapshots
			WHERE sampled_at < ?
	`
	baselineArgs := []any{start}
	if len(channelIDs) > 0 {
		baselineSQL += " AND channel_id IN ?"
		baselineArgs = append(baselineArgs, channelIDs)
	}
	baselineSQL += `
		) ranked
		WHERE ranked.rn = 1
	`
	if err := db.WithContext(ctx).Raw(baselineSQL, baselineArgs...).Scan(&baselines).Error; err != nil {
		return nil, nil, err
	}

	var rows []ohlaoChannelCostSample
	rowQuery := db.WithContext(ctx).
		Table("cost_snapshots").
		Select("channel_id, today_cost, total_cost, sampled_at").
		Where("sampled_at >= ? AND sampled_at < ?", start, end)
	if len(channelIDs) > 0 {
		rowQuery = rowQuery.Where("channel_id IN ?", channelIDs)
	}
	if err := rowQuery.Order("channel_id asc, sampled_at asc").Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	return baselines, rows, nil
}
