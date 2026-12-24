package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"golang.org/x/sync/singleflight"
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

func buildOHLaoRateMonitorItems(
	ctx context.Context,
	d *Deps,
	channels []storage.Channel,
	accounts []ohlaoAccountKeyBaseline,
	channelIDs map[uint]bool,
) ([]ohlaoRateMonitorItem, []ohlaoRateMonitorError) {
	items := []ohlaoRateMonitorItem{}
	itemErrors := []ohlaoRateMonitorError{}
	type channelAPIKeyResult struct {
		keys       []connector.APIKey
		costFactor float64
		err        error
	}
	keyResults := make(map[uint]channelAPIKeyResult)
	selected := make([]storage.Channel, 0, len(channels))
	var keyResultsMu sync.Mutex
	for _, channel := range channels {
		if !channel.MonitorEnabled {
			continue
		}
		if channel.Type == storage.ChannelTypeThirdPartyMedia || channel.Type == storage.ChannelTypeOllama || channel.Type == storage.ChannelTypeAPICompat || channel.Type == storage.ChannelTypeThirdPartyRelay {
			continue
		}
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		selected = append(selected, channel)
	}
	runChannelBatch(ctx, d, selected, func(channel storage.Channel) {
		channelCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
		defer cancel()
		keys, err := listAllChannelAPIKeys(channelCtx, d, channel.ID)
		factor := 1.0
		if err == nil {
			factor, err = channelQuotaCostFactor(channelCtx, d, channel)
		}
		keyResultsMu.Lock()
		keyResults[channel.ID] = channelAPIKeyResult{keys: keys, costFactor: factor, err: err}
		keyResultsMu.Unlock()
	})

	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()

	for _, channel := range channels {
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		if channel.Type == storage.ChannelTypeThirdPartyMedia || channel.Type == storage.ChannelTypeOllama || channel.Type == storage.ChannelTypeAPICompat || channel.Type == storage.ChannelTypeThirdPartyRelay {
			continue
		}

		keyResult, collected := keyResults[channel.ID]
		if channel.MonitorEnabled && !collected {
			keyResult.err = ctx.Err()
		}
		upstreamKeys, upstreamErr := keyResult.keys, keyResult.err
		if upstreamErr != nil && !connector.IsUnsupportedError(upstreamErr) {
			itemErrors = append(itemErrors, ohlaoRateMonitorError{
				ChannelID:   channel.ID,
				ChannelName: channel.Name,
				Message:     upstreamErr.Error(),
			})
		}
		keyBySecret := make(map[string]connector.APIKey, len(upstreamKeys)*2)
		for _, key := range upstreamKeys {
			indexAPIKeySecret(keyBySecret, key)
		}

		channelAccounts := make([]ohlaoAccountKeyBaseline, 0)
		for _, account := range accounts {
			if len(account.GroupRates) == 0 {
				continue
			}
			// URL matching is the normal path. Exact upstream-key and unique masked-key matching
			// are also authoritative because account IDs and base URLs can change
			// when the Sub2API database is migrated.
			if accountKeyMatchesChannel(channel, account) || (upstreamErr == nil && accountMatchesChannelUpstreamKeys(account, upstreamKeys, keyBySecret)) {
				channelAccounts = append(channelAccounts, account)
			}
		}
		if len(channelAccounts) == 0 {
			continue
		}
		if !channel.MonitorEnabled {
			for _, account := range channelAccounts {
				for _, group := range account.GroupRates {
					items = append(items, baseRateMonitorItem(channel, account, group, "已关闭监控"))
				}
			}
			continue
		}

		if upstreamErr != nil {
			for _, account := range channelAccounts {
				for _, group := range account.GroupRates {
					items = append(items, baseRateMonitorItem(channel, account, group, "上游 key 列表读取失败"))
				}
			}
			continue
		}

		for _, account := range channelAccounts {
			upstreamKey, matched, matchSource := matchUpstreamAPIKey(account, upstreamKeys, keyBySecret)
			for _, group := range account.GroupRates {
				item := baseRateMonitorItem(channel, account, group, "本地 key 未在上游 key 列表找到")
				if matched && upstreamErr == nil {
					item.Matched = true
					item.MatchSource = matchSource
					item.UpstreamKeyID = upstreamKey.ID
					item.UpstreamKeyName = upstreamKey.Name
					item.UpstreamGroup = upstreamAPIKeyGroupName(upstreamKey)
					item.UpstreamGroupDescription = upstreamKey.GroupDescription
					if upstreamKey.GroupRatio > 0 {
						ratio := upstreamKey.GroupRatio
						margin := group.RateMultiplier - ratio
						discountRate := effectiveChannelDiscountRate(channel.DiscountRate)
						quotaCNYRate := effectiveChannelQuotaCNYRate(channel, defaultQuotaCNY)
						exchangeFactor := discountRate
						if localQuotaCNY > 0 {
							exchangeFactor = quotaCNYRate / localQuotaCNY
						}
						effectiveRatio := math.Round(ratio*exchangeFactor*keyResult.costFactor*10000) / 10000
						effectiveMargin := math.Round((group.RateMultiplier-effectiveRatio)*10000) / 10000
						item.UpstreamRatio = &ratio
						item.Margin = &margin
						item.ChannelDiscountRate = discountRate
						item.ChannelQuotaCNYRate = quotaCNYRate
						item.EffectiveUpstreamRatio = &effectiveRatio
						item.EffectiveMargin = &effectiveMargin
					} else {
						item.MatchSource = "已匹配 key，但上游组倍率缺失"
					}
				}
				items = append(items, item)
			}
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		riskA, riskB := rateMonitorRiskRank(a), rateMonitorRiskRank(b)
		if riskA != riskB {
			return riskA < riskB
		}
		if a.LocalGroup != b.LocalGroup {
			return a.LocalGroup < b.LocalGroup
		}
		if a.ChannelName != b.ChannelName {
			return a.ChannelName < b.ChannelName
		}
		return a.AccountName < b.AccountName
	})
	return items, itemErrors
}

func accountKeyMatchesUpstreamKey(account ohlaoAccountKeyBaseline, keyBySecret map[string]connector.APIKey) bool {
	secret := strings.TrimSpace(account.APIKey)
	if secret == "" {
		return false
	}
	_, ok := keyBySecret[secret]
	return ok
}

func accountMatchesChannelUpstreamKeys(account ohlaoAccountKeyBaseline, upstreamKeys []connector.APIKey, keyBySecret map[string]connector.APIKey) bool {
	_, ok, _ := matchUpstreamAPIKey(account, upstreamKeys, keyBySecret)
	return ok
}

// matchUpstreamAPIKey resolves a local account's API key against upstream keys,
// preferring exact secret matches and falling back to unique masked-prefix/suffix
// fingerprints for upstream panels that never return plaintext keys.
func matchUpstreamAPIKey(
	account ohlaoAccountKeyBaseline,
	upstreamKeys []connector.APIKey,
	keyBySecret map[string]connector.APIKey,
) (connector.APIKey, bool, string) {
	secret := strings.TrimSpace(account.APIKey)
	if secret == "" {
		return connector.APIKey{}, false, ""
	}
	if key, ok := lookupAPIKeyBySecret(keyBySecret, secret); ok {
		return key, true, "精确 key 匹配"
	}
	if len(upstreamKeys) == 0 {
		return connector.APIKey{}, false, ""
	}
	cands := make([]connector.APIKey, 0, 2)
	for _, key := range upstreamKeys {
		if secretMatchesUpstreamMask(secret, key) {
			cands = append(cands, key)
		}
	}
	if len(cands) == 1 {
		return cands[0], true, "掩码 key 匹配"
	}
	if len(cands) > 1 {
		accName := strings.TrimSpace(account.Name)
		if accName != "" {
			named := make([]connector.APIKey, 0, len(cands))
			for _, cand := range cands {
				if strings.EqualFold(strings.TrimSpace(cand.Name), accName) {
					named = append(named, cand)
				}
			}
			if len(named) == 1 {
				return named[0], true, "掩码 key 匹配"
			}
		}
	}
	return connector.APIKey{}, false, ""
}

func indexAPIKeySecret(index map[string]connector.APIKey, key connector.APIKey) {
	if index == nil {
		return
	}
	s := strings.TrimSpace(key.Key)
	if !isPlaintextAPIKey(s) {
		return
	}
	index[s] = key
	if strings.HasPrefix(s, "sk-") && len(s) > 3 {
		index[strings.TrimPrefix(s, "sk-")] = key
	} else {
		index["sk-"+s] = key
	}
}

func lookupAPIKeyBySecret(index map[string]connector.APIKey, secret string) (connector.APIKey, bool) {
	s := strings.TrimSpace(secret)
	if s == "" || len(index) == 0 {
		return connector.APIKey{}, false
	}
	if key, ok := index[s]; ok {
		return key, true
	}
	if strings.HasPrefix(s, "sk-") && len(s) > 3 {
		if key, ok := index[strings.TrimPrefix(s, "sk-")]; ok {
			return key, true
		}
	} else {
		if key, ok := index["sk-"+s]; ok {
			return key, true
		}
	}
	return connector.APIKey{}, false
}

func secretMatchesUpstreamMask(secret string, key connector.APIKey) bool {
	secretVariants := []string{secret}
	if strings.HasPrefix(secret, "sk-") && len(secret) > 3 {
		secretVariants = append(secretVariants, strings.TrimPrefix(secret, "sk-"))
	} else if secret != "" {
		secretVariants = append(secretVariants, "sk-"+secret)
	}
	candidates := []string{
		strings.TrimSpace(key.KeyMasked),
		strings.TrimSpace(key.Key),
		strings.TrimSpace(key.KeyPrefix),
	}
	for idx, raw := range candidates {
		if raw == "" {
			continue
		}
		if idx == 1 && isPlaintextAPIKey(raw) {
			continue
		}
		if pre, suf, masked := splitMaskedAPIKeyPattern(raw); masked {
			for _, candidateSecret := range secretVariants {
				if suf != "" {
					if len(pre) >= 4 && len(suf) >= 3 && len(candidateSecret) >= len(pre)+len(suf) &&
						strings.HasPrefix(candidateSecret, pre) && strings.HasSuffix(candidateSecret, suf) {
						return true
					}
				} else if len(pre) >= 6 && strings.HasPrefix(candidateSecret, pre) {
					return true
				}
			}
			continue
		}
		if len(raw) >= 6 {
			for _, candidateSecret := range secretVariants {
				if strings.HasPrefix(candidateSecret, raw) {
					return true
				}
			}
		}
	}
	return false
}

func splitMaskedAPIKeyPattern(raw string) (prefix, suffix string, masked bool) {
	firstIdx := -1
	lastEnd := -1
	for i, r := range raw {
		if r == '*' || r == '.' || r == '…' {
			if firstIdx == -1 {
				firstIdx = i
			}
			lastEnd = i + len(string(r))
		}
	}
	if firstIdx < 0 {
		return "", "", false
	}
	return raw[:firstIdx], raw[lastEnd:], true
}

func effectiveChannelDiscountRate(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 1
	}
	return v
}

func baseRateMonitorItem(channel storage.Channel, account ohlaoAccountKeyBaseline, group ohlaoSchedulerGroupRate, matchSource string) ohlaoRateMonitorItem {
	defaultQuotaCNY, _, _ := ohlaoQuotaExchangeRates()
	return ohlaoRateMonitorItem{
		ChannelID:             channel.ID,
		ChannelName:           channel.Name,
		ChannelType:           string(channel.Type),
		ChannelURL:            channel.SiteURL,
		ChannelMonitorEnabled: channel.MonitorEnabled,
		ChannelDiscountRate:   effectiveChannelDiscountRate(channel.DiscountRate),
		ChannelQuotaCNYRate:   effectiveChannelQuotaCNYRate(channel, defaultQuotaCNY),
		AccountID:             account.ID,
		AccountName:           account.Name,
		AccountStatus:         account.Status,
		Schedulable:           account.Schedulable,
		RateGuardExempt:       account.RateGuardExempt,
		Platform:              account.Platform,
		BaseURL:               account.BaseURL,
		LocalGroupID:          group.ID,
		LocalGroup:            group.Name,
		LocalRatio:            group.RateMultiplier,
		GuardPaused:           group.GuardPaused,
		KeyTail:               secretTail(account.APIKey),
		MatchSource:           matchSource,
	}
}

type cachedChannelAPIKeysEntry struct {
	keys      []connector.APIKey
	expiresAt time.Time
}

type channelAPIKeysCacheKey struct {
	scope     string
	svc       any
	channelID uint
}

var (
	channelAPIKeysCacheMu sync.RWMutex
	channelAPIKeysCache   = map[channelAPIKeysCacheKey]cachedChannelAPIKeysEntry{}
	channelAPIKeysSF      singleflight.Group
)

const channelAPIKeysCacheTTL = 4 * time.Minute

func init() {
	registerChannelCacheInvalidator(func(_ context.Context, _ *Deps, channelID uint) {
		invalidateChannelAPIKeysCache(channelID)
		ohlaoRevealedAPIKeyCache.mu.Lock()
		defer ohlaoRevealedAPIKeyCache.mu.Unlock()
		for id := range ohlaoRevealedAPIKeyCache.entries {
			if channelID == 0 || id.channelID == channelID {
				delete(ohlaoRevealedAPIKeyCache.entries, id)
			}
		}
	})
}

func invalidateChannelAPIKeysCache(channelID uint) {
	channelAPIKeysCacheMu.Lock()
	defer channelAPIKeysCacheMu.Unlock()
	if channelID == 0 {
		clear(channelAPIKeysCache)
		return
	}
	for k := range channelAPIKeysCache {
		if k.channelID == channelID {
			delete(channelAPIKeysCache, k)
		}
	}
}

func listAllChannelAPIKeys(ctx context.Context, d *Deps, channelID uint) ([]connector.APIKey, error) {
	if d == nil || d.ChannelSvc == nil {
		return nil, errors.New("channel service unavailable")
	}
	// Only cache concrete *channelservice.Service instances (production runtime), keeping test stubs deterministic.
	realSvc, cacheable := d.ChannelSvc.(*channelservice.Service)
	if !cacheable {
		return fetchAllChannelAPIKeysUncached(ctx, d, channelID)
	}

	ch, err := realSvc.Channels.FindByID(channelID)
	if err != nil {
		return nil, err
	}
	cacheKey := channelAPIKeysCacheKey{svc: realSvc, channelID: channelID, scope: fmt.Sprint(ch.AssignedKeyIDs)}
	channelAPIKeysCacheMu.RLock()
	if entry, ok := channelAPIKeysCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		copied := append([]connector.APIKey{}, entry.keys...)
		channelAPIKeysCacheMu.RUnlock()
		return copied, nil
	}
	channelAPIKeysCacheMu.RUnlock()

	sfKey := fmt.Sprintf("%p:%d:%s", realSvc, channelID, cacheKey.scope)
	val, err, _ := channelAPIKeysSF.Do(sfKey, func() (any, error) {
		keys, fErr := fetchAllChannelAPIKeysUncached(ctx, d, channelID)
		if fErr != nil {
			return nil, fErr
		}
		channelAPIKeysCacheMu.Lock()
		channelAPIKeysCache[cacheKey] = cachedChannelAPIKeysEntry{
			keys:      append([]connector.APIKey{}, keys...),
			expiresAt: time.Now().Add(channelAPIKeysCacheTTL),
		}
		channelAPIKeysCacheMu.Unlock()
		return keys, nil
	})
	if err != nil {
		return nil, err
	}
	if keys, ok := val.([]connector.APIKey); ok {
		return append([]connector.APIKey{}, keys...), nil
	}
	return []connector.APIKey{}, nil
}

func fetchAllChannelAPIKeysUncached(ctx context.Context, d *Deps, channelID uint) ([]connector.APIKey, error) {
	const pageSize = 100
	keys := []connector.APIKey{}
	seenIDs := map[int64]bool{}
	complete := false
	for page := 1; page <= 20; page++ {
		res, err := d.ChannelSvc.ListAPIKeys(ctx, channelID, connector.APIKeyQuery{
			Page:     page,
			PageSize: pageSize,
		})
		if err != nil {
			return nil, err
		}
		if res == nil {
			return nil, errors.New("upstream key inventory returned no receipt")
		}
		for _, key := range res.Items {
			if key.ID <= 0 || seenIDs[key.ID] {
				return nil, errors.New("upstream key inventory contains invalid or repeated key IDs")
			}
			seenIDs[key.ID] = true
			keys = append(keys, key)
		}
		if len(res.Items) == 0 {
			if res.Total > int64(len(keys)) {
				return nil, errors.New("upstream key inventory ended before its reported total")
			}
			complete = true
			break
		}
		if res.Pages > 0 && page >= res.Pages {
			if res.Total > int64(len(keys)) {
				return nil, errors.New("upstream key inventory page count contradicts its reported total")
			}
			complete = true
			break
		}
		if res.Total > 0 && int64(len(keys)) >= res.Total {
			complete = true
			break
		}
	}
	if !complete {
		return nil, errors.New("upstream key inventory exceeded the page limit; deletion detection skipped")
	}
	hydrateMaskedChannelAPIKeys(ctx, d, channelID, keys)
	if d.Rates != nil {
		if rates, err := d.Rates.ListByChannel(channelID); err == nil {
			applyKeyGroupSnapshots(keys, rates)
		}
	}
	return keys, nil
}

func applyKeyGroupSnapshots(keys []connector.APIKey, rates []storage.RateSnapshot) {
	byID := make(map[int64]storage.RateSnapshot, len(rates))
	byName := make(map[string]storage.RateSnapshot, len(rates))
	for _, rate := range rates {
		if rate.UpstreamGroupID > 0 {
			byID[rate.UpstreamGroupID] = rate
		}
		byName[strings.ToLower(strings.TrimSpace(rate.ModelName))] = rate
	}
	for i := range keys {
		key := &keys[i]
		rate, ok := byName[strings.ToLower(upstreamAPIKeyGroupName(*key))]
		if key.GroupID != nil && *key.GroupID > 0 {
			rate, ok = byID[*key.GroupID]
		}
		if !ok {
			continue
		}
		key.GroupName = strings.TrimSpace(rate.ModelName)
		if key.GroupRatio <= 0 {
			key.GroupRatio = rate.Ratio
		}
		if key.GroupDescription == "" {
			key.GroupDescription = strings.TrimSpace(rate.Description)
		}
	}
}

const (
	ohlaoRevealedKeyPositiveTTL     = 6 * time.Hour
	ohlaoRevealedKeyNegativeTTL     = 30 * time.Minute
	ohlaoRevealedKeyMaxCacheEntries = 4096
	ohlaoRevealedKeyProbeTimeout    = 1500 * time.Millisecond
	ohlaoRevealedKeyRevealWorkers   = 4
)

type ohlaoChannelKeyID struct {
	channelID uint
	keyID     int64
}

type ohlaoRevealedAPIKeyEntry struct {
	plain       string
	unavailable bool
	expiresAt   time.Time
}

var ohlaoRevealedAPIKeyCache = struct {
	mu                      sync.RWMutex
	entries                 map[ohlaoChannelKeyID]ohlaoRevealedAPIKeyEntry
	channelUnsupportedUntil map[uint]time.Time
}{
	entries:                 make(map[ohlaoChannelKeyID]ohlaoRevealedAPIKeyEntry),
	channelUnsupportedUntil: make(map[uint]time.Time),
}

func resetOHLaoRevealedAPIKeyCacheForTest() {
	ohlaoRevealedAPIKeyCache.mu.Lock()
	ohlaoRevealedAPIKeyCache.entries = make(map[ohlaoChannelKeyID]ohlaoRevealedAPIKeyEntry)
	ohlaoRevealedAPIKeyCache.channelUnsupportedUntil = make(map[uint]time.Time)
	ohlaoRevealedAPIKeyCache.mu.Unlock()
}

func isPlaintextAPIKey(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	return !strings.Contains(s, "*") && !strings.Contains(s, "...") && !strings.Contains(s, "…")
}

func isRevealUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	return connector.IsUnsupportedError(err) || strings.Contains(err.Error(), "未返回完整密钥")
}

func getOHLaoRevealedAPIKeyEntry(channelID uint, keyID int64, now time.Time) (ohlaoRevealedAPIKeyEntry, bool) {
	ohlaoRevealedAPIKeyCache.mu.RLock()
	entry, ok := ohlaoRevealedAPIKeyCache.entries[ohlaoChannelKeyID{channelID: channelID, keyID: keyID}]
	ohlaoRevealedAPIKeyCache.mu.RUnlock()
	if !ok || !entry.expiresAt.After(now) {
		return ohlaoRevealedAPIKeyEntry{}, false
	}
	return entry, true
}

func isChannelRevealUnsupported(channelID uint, now time.Time) bool {
	ohlaoRevealedAPIKeyCache.mu.RLock()
	until, ok := ohlaoRevealedAPIKeyCache.channelUnsupportedUntil[channelID]
	ohlaoRevealedAPIKeyCache.mu.RUnlock()
	return ok && until.After(now)
}

func markChannelRevealUnsupported(channelID uint, now time.Time) {
	ohlaoRevealedAPIKeyCache.mu.Lock()
	ohlaoRevealedAPIKeyCache.channelUnsupportedUntil[channelID] = now.Add(ohlaoRevealedKeyNegativeTTL)
	ohlaoRevealedAPIKeyCache.mu.Unlock()
}

func setOHLaoRevealedAPIKeyEntry(channelID uint, keyID int64, entry ohlaoRevealedAPIKeyEntry, now time.Time) {
	ohlaoRevealedAPIKeyCache.mu.Lock()
	defer ohlaoRevealedAPIKeyCache.mu.Unlock()
	for k, v := range ohlaoRevealedAPIKeyCache.entries {
		if !v.expiresAt.After(now) {
			delete(ohlaoRevealedAPIKeyCache.entries, k)
		}
	}
	if len(ohlaoRevealedAPIKeyCache.entries) >= ohlaoRevealedKeyMaxCacheEntries {
		var oldestKey ohlaoChannelKeyID
		var oldestTime time.Time
		first := true
		for k, v := range ohlaoRevealedAPIKeyCache.entries {
			if first || v.expiresAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.expiresAt
				first = false
			}
		}
		if !first {
			delete(ohlaoRevealedAPIKeyCache.entries, oldestKey)
		}
	}
	ohlaoRevealedAPIKeyCache.entries[ohlaoChannelKeyID{channelID: channelID, keyID: keyID}] = entry
}

// hydrateMaskedChannelAPIKeys resolves masked keys returned by /api/v1/keys via
// /api/v1/keys/{id} with a dual-state TTL cache and probe-first short circuit
// so hashed upstreams never trigger a storm of futile single-key lookups.
func hydrateMaskedChannelAPIKeys(ctx context.Context, d *Deps, channelID uint, keys []connector.APIKey) {
	if d == nil || d.ChannelSvc == nil || len(keys) == 0 || ctx.Err() != nil {
		return
	}
	now := time.Now()
	pending := make([]int, 0)
	for i := range keys {
		if isPlaintextAPIKey(keys[i].Key) || keys[i].ID <= 0 {
			continue
		}
		if entry, ok := getOHLaoRevealedAPIKeyEntry(channelID, keys[i].ID, now); ok {
			if !entry.unavailable && entry.plain != "" {
				keys[i].Key = entry.plain
			}
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 || isChannelRevealUnsupported(channelID, now) {
		return
	}

	probeReveal := func(idx int) (plain string, unsupported bool, transientErr bool) {
		probeCtx, cancel := context.WithTimeout(ctx, ohlaoRevealedKeyProbeTimeout)
		defer cancel()
		raw, err := d.ChannelSvc.RevealAPIKey(probeCtx, channelID, keys[idx].ID)
		now := time.Now()
		trimmed := strings.TrimSpace(raw)
		if err == nil && isPlaintextAPIKey(trimmed) {
			setOHLaoRevealedAPIKeyEntry(channelID, keys[idx].ID, ohlaoRevealedAPIKeyEntry{
				plain:     trimmed,
				expiresAt: now.Add(ohlaoRevealedKeyPositiveTTL),
			}, now)
			return trimmed, false, false
		}
		if (err == nil && trimmed == "") || isRevealUnsupportedError(err) {
			setOHLaoRevealedAPIKeyEntry(channelID, keys[idx].ID, ohlaoRevealedAPIKeyEntry{
				unavailable: true,
				expiresAt:   now.Add(ohlaoRevealedKeyNegativeTTL),
			}, now)
			return "", true, false
		}
		return "", false, true
	}

	// Probe one key first to detect hashed-only upstreams before fanning out.
	firstPlain, unsupported, transientErr := probeReveal(pending[0])
	if unsupported {
		markChannelRevealUnsupported(channelID, time.Now())
		return
	}
	if transientErr {
		return
	}
	if firstPlain != "" {
		keys[pending[0]].Key = firstPlain
	}
	if len(pending) == 1 || ctx.Err() != nil {
		return
	}

	rest := pending[1:]
	results := make([]string, len(rest))
	sem := make(chan struct{}, ohlaoRevealedKeyRevealWorkers)
	var wg sync.WaitGroup
	for pos, keyIdx := range rest {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(pos, keyIdx int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			plain, _, _ := probeReveal(keyIdx)
			if plain != "" {
				results[pos] = plain
			}
		}(pos, keyIdx)
	}
	wg.Wait()
	for pos, plain := range results {
		if plain != "" {
			keys[rest[pos]].Key = plain
		}
	}
}

func accountKeyMatchesChannel(channel storage.Channel, account ohlaoAccountKeyBaseline) bool {
	accountHost := normalizeOHLaoHost(extractOHLaoHost(account.BaseURL))
	channelHosts := channelMatchHosts(channel)
	for _, channelHost := range channelHosts {
		if channelHost != "" && accountHost != "" && (channelHost == accountHost || strings.HasSuffix(channelHost, "."+accountHost) || strings.HasSuffix(accountHost, "."+channelHost)) {
			return true
		}
	}

	channelNeedle := compactOHLaoText(channel.Name + " " + strings.Join(channelHosts, " "))
	accountHaystack := compactOHLaoText(account.Name + " " + account.BaseURL)
	return len(channelNeedle) > 3 && strings.Contains(accountHaystack, channelNeedle)
}

func channelMatchHosts(channel storage.Channel) []string {
	values := append([]string{channel.SiteURL}, storage.DecodeChannelURLAliases(channel.URLAliasesJSON)...)
	hosts := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		host := normalizeOHLaoHost(extractOHLaoHost(value))
		if host == "" || seen[host] {
			continue
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	return hosts
}

func parseChannelIDSet(raw string) map[uint]bool {
	out := map[uint]bool{}
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64)
		if err == nil && id > 0 {
			out[uint(id)] = true
		}
	}
	return out
}

func upstreamAPIKeyGroupName(key connector.APIKey) string {
	if strings.TrimSpace(key.GroupName) != "" {
		return strings.TrimSpace(key.GroupName)
	}
	if strings.TrimSpace(key.Group) != "" {
		return strings.TrimSpace(key.Group)
	}
	if key.GroupID != nil {
		return fmt.Sprintf("分组 #%d", *key.GroupID)
	}
	return ""
}

func rateMonitorRiskRank(item ohlaoRateMonitorItem) int {
	if item.Margin == nil {
		return 1
	}
	if isActiveRateMonitorInversion(item) {
		return 0
	}
	return 2
}

func effectiveRateMonitorMargin(item ohlaoRateMonitorItem) *float64 {
	if item.EffectiveMargin != nil {
		return item.EffectiveMargin
	}
	return item.Margin
}

func isActiveRateMonitorInversion(item ohlaoRateMonitorItem) bool {
	margin := effectiveRateMonitorMargin(item)
	return item.ChannelMonitorEnabled &&
		(item.AccountStatus == "" || item.AccountStatus == "active") &&
		!item.RateGuardExempt &&
		!item.GuardPaused &&
		item.Matched &&
		margin != nil &&
		*margin < -0.01
}

func dispatchOHLaoRateMarginAlerts(d *Deps, items []ohlaoRateMonitorItem) {
	if d == nil || d.Dispatcher == nil {
		return
	}
	byChannel := make(map[uint][]ohlaoRateMonitorItem)
	for _, item := range items {
		if isActiveRateMonitorInversion(item) {
			byChannel[item.ChannelID] = append(byChannel[item.ChannelID], item)
		}
	}
	if len(byChannel) == 0 {
		return
	}

	for channelID, channelItems := range byChannel {
		items := append([]ohlaoRateMonitorItem(nil), channelItems...)
		sort.SliceStable(items, func(i, j int) bool {
			a, b := items[i], items[j]
			if a.LocalGroup != b.LocalGroup {
				return a.LocalGroup < b.LocalGroup
			}
			if a.Margin != nil && b.Margin != nil && *a.Margin != *b.Margin {
				return *a.Margin < *b.Margin
			}
			return a.AccountName < b.AccountName
		})
		channelName := items[0].ChannelName
		modelName := strings.TrimSpace(items[0].UpstreamGroup)
		if modelName == "" {
			modelName = items[0].LocalGroup
		}
		chID, chName, mName, chItems := channelID, channelName, modelName, items
		d.launchAsync(20*time.Second, func(ctx context.Context) {
			body := buildOHLaoRateMarginAlertBody(chName, chItems)
			_ = d.Dispatcher.Dispatch(ctx, notify.Message{
				Event:     storage.EventRateMarginInverted,
				ChannelID: chID,
				ModelName: mName,
				Subject:   fmt.Sprintf("%s 启用分组出现倍率倒挂", chName),
				Body:      body,
			})
		})
	}
}

func buildOHLaoRateMarginAlertBody(channelName string, items []ohlaoRateMonitorItem) string {
	var b strings.Builder
	fmt.Fprintf(&b, "渠道：%s\n状态：仅统计渠道开启且账号仍启用、未被倍率守卫移除的倒挂项\n", channelName)
	limit := len(items)
	if limit > 10 {
		limit = 10
	}
	for i := 0; i < limit; i++ {
		item := items[i]
		fmt.Fprintf(&b, "· 我方 %s %s < 上游 %s %s，差额 %s，账号 %s\n",
			item.LocalGroup,
			formatOHLaoRateRatio(item.LocalRatio),
			emptyAsDash(item.UpstreamGroup),
			formatOHLaoRateRatioPtr(item.UpstreamRatio),
			formatOHLaoRateMargin(item.Margin),
			emptyAsDash(item.AccountName),
		)
	}
	if len(items) > limit {
		fmt.Fprintf(&b, "另有 %d 条启用倒挂项未展开。\n", len(items)-limit)
	}
	fmt.Fprintf(&b, "时间：%s", time.Now().Format("2006-01-02 15:04"))
	return b.String()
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
