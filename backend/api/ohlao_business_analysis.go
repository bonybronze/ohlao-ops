package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type ohlaoBusinessAttributionInput struct {
	Signature       string   `json:"signature"`
	Signatures      []string `json:"signatures"`
	AccountID       int64    `json:"account_id"`
	AccountName     string   `json:"account_name"`
	BaseURL         string   `json:"base_url"`
	AccountKind     string   `json:"account_kind"`
	AttributionKind string   `json:"attribution_kind"`
	Label           string   `json:"label"`
	ChannelID       *uint    `json:"channel_id"`
	Note            string   `json:"note"`
}

type ohlaoBusinessExternalCostInput struct {
	Amount          float64 `json:"amount"`
	CostDate        string  `json:"cost_date"`
	CostCategory    string  `json:"cost_category"`
	AttributionKind string  `json:"attribution_kind"`
	AccountKind     string  `json:"account_kind"`
	ChannelID       *uint   `json:"channel_id"`
	SiteID          *uint   `json:"site_id"`
	AccountID       int64   `json:"account_id"`
	AccountName     string  `json:"account_name"`
	BaseURL         string  `json:"base_url"`
	Label           string  `json:"label"`
	Note            string  `json:"note"`
}

type ohlaoChannelProfitReconciliationInput struct {
	ChannelID                  uint    `json:"channel_id"`
	ConfirmedCost              float64 `json:"confirmed_cost"`
	RecordedUpstreamCost       float64 `json:"recorded_upstream_cost"`
	RecordedExternalBilledCost float64 `json:"recorded_external_billed_cost"`
	RecordedInternalBilledCost float64 `json:"recorded_internal_billed_cost"`
	Note                       string  `json:"note"`
}

type ohlaoBusinessExternalCostSnapshot struct {
	Items      []storage.OHLaoBusinessExternalCost `json:"items"`
	Total      float64                             `json:"total"`
	RangeKey   string                              `json:"range_key"`
	RangeLabel string                              `json:"range_label"`
	RangeStart string                              `json:"range_start"`
	RangeEnd   string                              `json:"range_end"`
}

type ohlaoChannelCostSyncItem struct {
	ChannelID   uint    `json:"channel_id"`
	ChannelName string  `json:"channel_name"`
	Source      string  `json:"source"`
	StartDate   string  `json:"start_date"`
	EndDate     string  `json:"end_date"`
	Days        int     `json:"days"`
	Cost        float64 `json:"cost"`
	Error       string  `json:"error,omitempty"`
}

type ohlaoRechargeLedgerChannel struct {
	ChannelID           uint       `json:"channel_id"`
	ChannelName         string     `json:"channel_name"`
	Archived            bool       `json:"archived,omitempty"`
	MonitorEnabled      bool       `json:"monitor_enabled"`
	TotalAmount         float64    `json:"total_amount"`
	Balance             *float64   `json:"balance,omitempty"`
	ConsumedTotal       *float64   `json:"consumed_total,omitempty"`
	RangeRecharge       float64    `json:"range_recharge"`
	RangeConsumption    *float64   `json:"range_consumption,omitempty"`
	OpeningBalance      *float64   `json:"opening_balance,omitempty"`
	EndingBalance       *float64   `json:"ending_balance,omitempty"`
	EndingBalanceAt     *time.Time `json:"ending_balance_at,omitempty"`
	ConsumptionComplete bool       `json:"consumption_complete"`
	CompletedOrders     int        `json:"completed_orders"`
	Source              string     `json:"source,omitempty"`
	Complete            bool       `json:"complete"`
	SampledAt           *time.Time `json:"sampled_at,omitempty"`
	Records             int        `json:"records"`
}

type ohlaoRechargeLedgerSummary struct {
	TotalRecharge         float64    `json:"total_recharge"`
	CurrentBalance        float64    `json:"current_balance"`
	ConsumedTotal         float64    `json:"consumed_total"`
	RangeRecharge         float64    `json:"range_recharge"`
	RangeConsumption      float64    `json:"range_consumption"`
	EndingBalance         float64    `json:"ending_balance"`
	Channels              int        `json:"channels"`
	BalanceComplete       bool       `json:"balance_complete"`
	EndingBalanceComplete bool       `json:"ending_balance_complete"`
	ConsumptionComplete   bool       `json:"consumption_complete"`
	LastSyncedAt          *time.Time `json:"last_synced_at,omitempty"`
}

type ohlaoRechargeLedgerSnapshot struct {
	StartDate string                            `json:"start_date,omitempty"`
	EndDate   string                            `json:"end_date,omitempty"`
	Summary   ohlaoRechargeLedgerSummary        `json:"summary"`
	Channels  []ohlaoRechargeLedgerChannel      `json:"channels"`
	Items     []storage.ChannelRechargeSnapshot `json:"items"`
}

type ohlaoRechargeLedgerSyncItem struct {
	ChannelID    uint    `json:"channel_id"`
	ChannelName  string  `json:"channel_name"`
	Supported    bool    `json:"supported"`
	Recorded     bool    `json:"recorded"`
	Kind         string  `json:"kind,omitempty"`
	DeltaAmount  float64 `json:"delta_amount"`
	TotalAmount  float64 `json:"total_amount"`
	BalanceError string  `json:"balance_error,omitempty"`
	Error        string  `json:"error,omitempty"`
}

type ohlaoRechargeLedgerSyncSnapshot struct {
	Items    []ohlaoRechargeLedgerSyncItem `json:"items"`
	Synced   int                           `json:"synced"`
	Recorded int                           `json:"recorded"`
	Failed   int                           `json:"failed"`
}

func ohlaoRechargeLedgerRange(c *gin.Context) (string, string, *time.Time, *time.Time, error) {
	loc := ohlaoBillingLocation()
	startDate := strings.TrimSpace(c.Query("start"))
	endDate := strings.TrimSpace(c.Query("end"))
	if startDate == "" && endDate == "" {
		return "", "", nil, nil, nil
	}
	if startDate == "" || endDate == "" {
		return "", "", nil, nil, errors.New("start and end must be provided together")
	}
	start, ok := parseOHLaoBillingDate(startDate, loc)
	if !ok {
		return "", "", nil, nil, errors.New("start must be YYYY-MM-DD")
	}
	end, ok := parseOHLaoBillingDate(endDate, loc)
	if !ok {
		return "", "", nil, nil, errors.New("end must be YYYY-MM-DD")
	}
	if end.Before(start) {
		return "", "", nil, nil, errors.New("end must not be before start")
	}
	endExclusive := end.AddDate(0, 0, 1)
	return startDate, endDate, &start, &endExclusive, nil
}

func ohlaoRechargeLedger(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Channels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	startDate, endDate, start, end, err := ohlaoRechargeLedgerRange(c)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	includeArchived := strings.EqualFold(strings.TrimSpace(c.Query("include_archived")), "true")
	channelIDs := parseChannelIDSet(c.Query("channel_ids"))
	channels, err := d.Channels.ForInstance(requestOwner(c)).List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	activeChannelByID := make(map[uint]storage.Channel, len(channels))
	for _, channel := range channels {
		activeChannelByID[channel.ID] = channel
	}
	channelByID := make(map[uint]storage.Channel, len(channels))
	if includeArchived {
		var allChannels []storage.Channel
		if err := d.DB.Where("instance_id = ?", requestOwner(c)).Order("sort_order DESC, id ASC").Find(&allChannels).Error; err == nil {
			for _, channel := range allChannels {
				channelByID[channel.ID] = channel
			}
		}
	}
	for id, channel := range activeChannelByID {
		channelByID[id] = channel
	}

	var totals []storage.ChannelRechargeTotal
	idsForSite := d.DB.Model(&storage.Channel{}).Select("id").Where("instance_id = ?", requestOwner(c))
	totalQuery := d.DB.Where("channel_id IN (?)", idsForSite).Order("channel_id asc")
	if len(channelIDs) > 0 {
		ids := make([]uint, 0, len(channelIDs))
		for id := range channelIDs {
			ids = append(ids, id)
		}
		totalQuery = totalQuery.Where("channel_id IN ?", ids)
	}
	if err := totalQuery.Find(&totals).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	var items []storage.ChannelRechargeSnapshot
	itemQuery := d.DB.Where("channel_id IN (?)", idsForSite).Order("sampled_at DESC, id DESC")
	if len(channelIDs) > 0 {
		ids := make([]uint, 0, len(channelIDs))
		for id := range channelIDs {
			ids = append(ids, id)
		}
		itemQuery = itemQuery.Where("channel_id IN ?", ids)
	}
	if start != nil && end != nil {
		itemQuery = itemQuery.Where("sampled_at >= ? AND sampled_at < ?", *start, *end)
	}
	if err := itemQuery.Limit(2000).Find(&items).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	totalsByChannel := make(map[uint]storage.ChannelRechargeTotal, len(totals))
	visibleChannelIDs := make(map[uint]struct{}, len(totals)+len(channels))
	for _, total := range totals {
		totalsByChannel[total.ChannelID] = total
		if _, visible := channelByID[total.ChannelID]; visible {
			visibleChannelIDs[total.ChannelID] = struct{}{}
		}
	}
	for _, channel := range channels {
		if channel.Type != storage.ChannelTypeSub2API && channel.Type != storage.ChannelTypeNewAPI {
			continue
		}
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		visibleChannelIDs[channel.ID] = struct{}{}
	}
	orderedChannelIDs := make([]uint, 0, len(visibleChannelIDs))
	for channelID := range visibleChannelIDs {
		orderedChannelIDs = append(orderedChannelIDs, channelID)
	}
	sort.Slice(orderedChannelIDs, func(i, j int) bool { return orderedChannelIDs[i] < orderedChannelIDs[j] })

	latestByChannel, err := loadLatestChannelRechargeSnapshots(c.Request.Context(), d.DB, orderedChannelIDs)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	visibleItems := make([]storage.ChannelRechargeSnapshot, 0, len(items))
	recordsByChannel := map[uint]int{}
	rangeRechargeByChannel := map[uint]float64{}
	for i := range items {
		item := items[i]
		if item.ChannelName == "" {
			item.ChannelName = channelByID[item.ChannelID].Name
		}
		if _, ok := visibleChannelIDs[item.ChannelID]; !ok {
			continue
		}
		visibleItems = append(visibleItems, item)
		recordsByChannel[item.ChannelID]++
		if item.DeltaAmount > 0 {
			rangeRechargeByChannel[item.ChannelID] += item.DeltaAmount
		}
	}
	items = visibleItems

	var costRows []storage.ChannelCostDaily
	costQuery := d.DB.Where("channel_id IN (?)", idsForSite).Order("cost_date asc, channel_id asc")
	if len(channelIDs) > 0 {
		ids := make([]uint, 0, len(channelIDs))
		for id := range channelIDs {
			ids = append(ids, id)
		}
		costQuery = costQuery.Where("channel_id IN ?", ids)
	}
	if startDate != "" && endDate != "" {
		costQuery = costQuery.Where("cost_date >= ? AND cost_date <= ?", startDate, endDate)
	}
	if err := costQuery.Find(&costRows).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	rangeConsumptionByChannel := map[uint]float64{}
	consumptionDaysByChannel := map[uint]map[string]struct{}{}
	consumptionIncompleteByChannel := map[uint]bool{}
	for _, row := range costRows {
		if _, ok := visibleChannelIDs[row.ChannelID]; !ok {
			continue
		}
		rangeConsumptionByChannel[row.ChannelID] += row.Cost
		if consumptionDaysByChannel[row.ChannelID] == nil {
			consumptionDaysByChannel[row.ChannelID] = map[string]struct{}{}
		}
		consumptionDaysByChannel[row.ChannelID][row.CostDate] = struct{}{}
		if row.Source == storage.ChannelCostSourcePendingReconciliation {
			consumptionIncompleteByChannel[row.ChannelID] = true
		}
	}
	consumptionCompleteFor := func(channelID uint) bool {
		if consumptionIncompleteByChannel[channelID] {
			return false
		}
		days := len(consumptionDaysByChannel[channelID])
		if days > 0 {
			return true
		}
		return rangeRechargeByChannel[channelID] == 0
	}

	type balanceEvidence struct {
		value float64
		at    time.Time
	}
	openingBalances := map[uint]balanceEvidence{}
	endingBalances := map[uint]balanceEvidence{}
	closingBoundaryDate := ""
	if startDate != "" && end != nil {
		closingBoundaryDate = end.Format("2006-01-02")
		var boundaryRows []storage.ChannelReconciliationSnapshot
		boundaryQuery := d.DB.Where("channel_id IN (?)", idsForSite).Where("boundary_date IN ?", []string{startDate, closingBoundaryDate}).Order("sampled_at desc, id desc")
		if len(channelIDs) > 0 {
			ids := make([]uint, 0, len(channelIDs))
			for id := range channelIDs {
				ids = append(ids, id)
			}
			boundaryQuery = boundaryQuery.Where("channel_id IN ?", ids)
		}
		if err := boundaryQuery.Find(&boundaryRows).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		for _, row := range boundaryRows {
			evidence := balanceEvidence{value: row.Balance, at: row.SampledAt}
			if row.BoundaryDate == startDate {
				if _, ok := openingBalances[row.ChannelID]; !ok {
					openingBalances[row.ChannelID] = evidence
				}
			}
			if row.BoundaryDate == closingBoundaryDate {
				if _, ok := endingBalances[row.ChannelID]; !ok {
					endingBalances[row.ChannelID] = evidence
				}
			}
		}
	}

	if start != nil && end != nil && len(orderedChannelIDs) > 0 {
		missingOpeningIDs := make([]uint, 0, len(orderedChannelIDs))
		missingEndingIDs := make([]uint, 0, len(orderedChannelIDs))
		for _, channelID := range orderedChannelIDs {
			if _, ok := openingBalances[channelID]; !ok {
				missingOpeningIDs = append(missingOpeningIDs, channelID)
			}
			if _, ok := endingBalances[channelID]; !ok {
				missingEndingIDs = append(missingEndingIDs, channelID)
			}
		}
		fetchedOpening, fetchedEnding, err := loadLatestBalanceSnapshotsBatch(c.Request.Context(), d.DB, missingOpeningIDs, *start, missingEndingIDs, *end)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		for channelID, ev := range fetchedOpening {
			openingBalances[channelID] = balanceEvidence{value: ev.Balance, at: ev.SampledAt}
		}
		for channelID, ev := range fetchedEnding {
			endingBalances[channelID] = balanceEvidence{value: ev.Balance, at: ev.SampledAt}
		}
	}

	out := ohlaoRechargeLedgerSnapshot{
		StartDate: startDate,
		EndDate:   endDate,
		Channels:  make([]ohlaoRechargeLedgerChannel, 0, len(orderedChannelIDs)),
		Items:     items,
	}
	out.Summary.BalanceComplete = true
	out.Summary.EndingBalanceComplete = true
	out.Summary.ConsumptionComplete = true
	for _, item := range items {
		if item.DeltaAmount > 0 {
			out.Summary.RangeRecharge += item.DeltaAmount
		}
	}
	for _, cost := range rangeConsumptionByChannel {
		out.Summary.RangeConsumption += cost
	}
	for _, channelID := range orderedChannelIDs {
		total, hasTotal := totalsByChannel[channelID]
		channel := channelByID[channelID]
		latest := latestByChannel[channelID]
		name := channel.Name
		if name == "" {
			name = latest.ChannelName
		}
		var balance *float64
		var consumed *float64
		if channel.LastBalance != nil {
			value := *channel.LastBalance
			balance = &value
		}
		if hasTotal && balance != nil {
			value := *balance
			used := math.Max(total.TotalAmount-value, 0)
			consumed = &used
			out.Summary.CurrentBalance += value
			out.Summary.ConsumedTotal += used
		} else {
			out.Summary.BalanceComplete = false
		}
		var sampledAt *time.Time
		if hasTotal && !total.SampledAt.IsZero() {
			value := total.SampledAt
			sampledAt = &value
			if out.Summary.LastSyncedAt == nil || value.After(*out.Summary.LastSyncedAt) {
				out.Summary.LastSyncedAt = sampledAt
			}
		}
		if hasTotal {
			out.Summary.TotalRecharge += total.TotalAmount
		} else {
			out.Summary.BalanceComplete = false
		}

		if start != nil && end != nil {
			if _, ok := endingBalances[channelID]; !ok && channel.LastBalance != nil && (channel.LastBalanceAt == nil || channel.LastBalanceAt.Before(*end)) {
				at := time.Now()
				if channel.LastBalanceAt != nil {
					at = *channel.LastBalanceAt
				}
				endingBalances[channelID] = balanceEvidence{value: *channel.LastBalance, at: at}
			}
		} else if channel.LastBalance != nil {
			at := time.Now()
			if channel.LastBalanceAt != nil {
				at = *channel.LastBalanceAt
			}
			endingBalances[channelID] = balanceEvidence{value: *channel.LastBalance, at: at}
		}

		var rangeConsumption *float64
		if _, ok := consumptionDaysByChannel[channelID]; ok {
			value := rangeConsumptionByChannel[channelID]
			rangeConsumption = &value
		}
		var openingBalance *float64
		if evidence, ok := openingBalances[channelID]; ok {
			value := evidence.value
			openingBalance = &value
		}
		var endingBalance *float64
		var endingBalanceAt *time.Time
		if evidence, ok := endingBalances[channelID]; ok {
			value := evidence.value
			at := evidence.at
			endingBalance = &value
			endingBalanceAt = &at
			out.Summary.EndingBalance += value
		} else {
			out.Summary.EndingBalanceComplete = false
		}
		consumptionComplete := consumptionCompleteFor(channelID)
		if !consumptionComplete {
			out.Summary.ConsumptionComplete = false
		}
		_, isActive := activeChannelByID[channelID]
		archived := !isActive || channel.ArchivedAt != nil
		out.Channels = append(out.Channels, ohlaoRechargeLedgerChannel{
			ChannelID:           channelID,
			ChannelName:         name,
			Archived:            archived,
			MonitorEnabled:      channel.MonitorEnabled,
			TotalAmount:         total.TotalAmount,
			Balance:             balance,
			ConsumedTotal:       consumed,
			RangeRecharge:       rangeRechargeByChannel[channelID],
			RangeConsumption:    rangeConsumption,
			OpeningBalance:      openingBalance,
			EndingBalance:       endingBalance,
			EndingBalanceAt:     endingBalanceAt,
			ConsumptionComplete: consumptionComplete,
			CompletedOrders:     total.CompletedOrders,
			Source:              latest.Source,
			Complete:            hasTotal && latest.Complete,
			SampledAt:           sampledAt,
			Records:             recordsByChannel[channelID],
		})
	}
	out.Summary.Channels = len(out.Channels)
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func loadLatestChannelRechargeSnapshots(ctx context.Context, db *gorm.DB, channelIDs []uint) (map[uint]storage.ChannelRechargeSnapshot, error) {
	out := make(map[uint]storage.ChannelRechargeSnapshot, len(channelIDs))
	if db == nil || len(channelIDs) == 0 {
		return out, nil
	}
	var rows []storage.ChannelRechargeSnapshot
	err := db.WithContext(ctx).Raw(`
		SELECT id, channel_id, channel_name, kind, delta_amount, total_amount, balance, consumed_total,
		       completed_orders, observed_items, source, complete, sampled_at, created_at
		FROM (
			SELECT id, channel_id, channel_name, kind, delta_amount, total_amount, balance, consumed_total,
			       completed_orders, observed_items, source, complete, sampled_at, created_at,
			       ROW_NUMBER() OVER (PARTITION BY channel_id ORDER BY sampled_at DESC, id DESC) AS rn
			FROM channel_recharge_snapshots
			WHERE channel_id IN ?
		) ranked
		WHERE ranked.rn = 1
	`, channelIDs).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ChannelID] = row
	}
	return out, nil
}

func loadLatestBalanceSnapshotsBatch(
	ctx context.Context,
	db *gorm.DB,
	openingChannelIDs []uint,
	openingBefore time.Time,
	endingChannelIDs []uint,
	endingBefore time.Time,
) (map[uint]storage.BalanceSnapshot, map[uint]storage.BalanceSnapshot, error) {
	opening := make(map[uint]storage.BalanceSnapshot, len(openingChannelIDs))
	ending := make(map[uint]storage.BalanceSnapshot, len(endingChannelIDs))
	if db == nil || (len(openingChannelIDs) == 0 && len(endingChannelIDs) == 0) {
		return opening, ending, nil
	}
	type boundaryRow struct {
		Boundary  string    `gorm:"column:boundary"`
		ChannelID uint      `gorm:"column:channel_id"`
		Balance   float64   `gorm:"column:balance"`
		SampledAt time.Time `gorm:"column:sampled_at"`
	}
	var parts []string
	var args []any
	if len(openingChannelIDs) > 0 {
		parts = append(parts, `
			SELECT 'opening' AS boundary, channel_id, balance, sampled_at
			FROM (
				SELECT channel_id, balance, sampled_at,
				       ROW_NUMBER() OVER (PARTITION BY channel_id ORDER BY sampled_at DESC, id DESC) AS rn
				FROM balance_snapshots
				WHERE channel_id IN ? AND sampled_at < ?
			) o
			WHERE o.rn = 1
		`)
		args = append(args, openingChannelIDs, openingBefore)
	}
	if len(endingChannelIDs) > 0 {
		parts = append(parts, `
			SELECT 'ending' AS boundary, channel_id, balance, sampled_at
			FROM (
				SELECT channel_id, balance, sampled_at,
				       ROW_NUMBER() OVER (PARTITION BY channel_id ORDER BY sampled_at DESC, id DESC) AS rn
				FROM balance_snapshots
				WHERE channel_id IN ? AND sampled_at < ?
			) e
			WHERE e.rn = 1
		`)
		args = append(args, endingChannelIDs, endingBefore)
	}
	var rows []boundaryRow
	if err := db.WithContext(ctx).Raw(strings.Join(parts, " UNION ALL "), args...).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		snap := storage.BalanceSnapshot{
			ChannelID: row.ChannelID,
			Balance:   row.Balance,
			SampledAt: row.SampledAt,
		}
		if row.Boundary == "opening" {
			opening[row.ChannelID] = snap
		} else if row.Boundary == "ending" {
			ending[row.ChannelID] = snap
		}
	}
	return opening, ending, nil
}

func newOHLaoRechargeSnapshot(channel storage.Channel, ledger *connector.RechargeLedgerResult) *storage.ChannelRechargeSnapshot {
	if ledger == nil {
		return nil
	}
	sampledAt := ledger.SampledAt
	if sampledAt.IsZero() {
		sampledAt = time.Now()
	}
	var balance *float64
	var consumed *float64
	if channel.LastBalance != nil {
		value := *channel.LastBalance
		balance = &value
		used := math.Max(ledger.TotalCompletedAmount-value, 0)
		consumed = &used
	}
	return &storage.ChannelRechargeSnapshot{
		ChannelID:       channel.ID,
		ChannelName:     channel.Name,
		TotalAmount:     ledger.TotalCompletedAmount,
		Balance:         balance,
		ConsumedTotal:   consumed,
		CompletedOrders: ledger.CompletedOrders,
		ObservedItems:   ledger.ObservedItems,
		Source:          ledger.Source,
		Complete:        ledger.Complete,
		SampledAt:       sampledAt,
	}
}

func ohlaoRechargeLedgerSync(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Rates == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	channelIDs := parseChannelIDSet(c.Query("channel_ids"))
	channels, err := d.Channels.ForInstance(requestOwner(c)).List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	out := ohlaoRechargeLedgerSyncSnapshot{Items: []ohlaoRechargeLedgerSyncItem{}}
	for i := range channels {
		channel := channels[i]
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		if len(channelIDs) == 0 && !channel.MonitorEnabled {
			continue
		}
		item := ohlaoRechargeLedgerSyncItem{ChannelID: channel.ID, ChannelName: channel.Name}
		conn, err := connector.For(connector.ChannelType(channel.Type))
		if err != nil {
			item.Error = err.Error()
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}
		if _, ok := conn.(connector.RechargeLedgerGetter); !ok {
			out.Items = append(out.Items, item)
			continue
		}
		item.Supported = true
		channelCtx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
		if d.Monitor != nil {
			if err := d.Monitor.RefreshBalance(channelCtx, &channel); err != nil {
				item.BalanceError = err.Error()
			}
			if refreshed, err := d.Channels.FindByID(channel.ID); err == nil {
				channel = *refreshed
			}
		}
		ledger, err := ohlaoCollectRechargeLedger(channelCtx, d, &channel)
		cancel()
		if err != nil {
			item.Error = err.Error()
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}
		if ledger == nil {
			item.Error = "empty recharge ledger response"
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}
		if err := d.Rates.UpsertChannelRechargeTotal(channel.ID, ledger.CompletedOrders, ledger.TotalCompletedAmount, ledger.SampledAt); err != nil {
			item.Error = err.Error()
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}
		snapshot := newOHLaoRechargeSnapshot(channel, ledger)
		created, err := d.Rates.RecordChannelRechargeSnapshot(snapshot)
		if err != nil {
			item.Error = err.Error()
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}
		item.Recorded = created
		item.Kind = snapshot.Kind
		item.DeltaAmount = snapshot.DeltaAmount
		item.TotalAmount = snapshot.TotalAmount
		out.Synced++
		if created {
			out.Recorded++
		}
		out.Items = append(out.Items, item)
	}
	clearOHLaoCashflowCache(d)
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoCollectRechargeLedger(ctx context.Context, d *Deps, channel *storage.Channel) (*connector.RechargeLedgerResult, error) {
	resolved, conn, err := channelservice.PrepareConnector(ctx, d.ChannelSvc, channel)
	if err != nil {
		return nil, err
	}
	ledgerGetter, ok := conn.(connector.RechargeLedgerGetter)
	if !ok {
		return nil, errors.New("connector does not support recharge ledger")
	}
	session, err := d.ChannelSvc.EnsureSession(ctx, channel, resolved, conn)
	if err != nil {
		return nil, err
	}
	return ledgerGetter.GetRechargeLedger(ctx, resolved, session)
}
