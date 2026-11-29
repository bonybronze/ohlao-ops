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

type ohlaoChannelManualCostInput struct {
	ChannelID uint    `json:"channel_id"`
	Amount    float64 `json:"amount"`
	CostDate  string  `json:"cost_date"`
	Note      string  `json:"note"`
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

type ohlaoChannelManualCostSnapshot struct {
	Items      []storage.OHLaoChannelManualCost `json:"items"`
	Total      float64                          `json:"total"`
	RangeKey   string                           `json:"range_key"`
	RangeLabel string                           `json:"range_label"`
	RangeStart string                           `json:"range_start"`
	RangeEnd   string                           `json:"range_end"`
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

type ohlaoChannelCostSyncSnapshot struct {
	Range   ohlaoBillingRange          `json:"range"`
	Items   []ohlaoChannelCostSyncItem `json:"items"`
	Success int                        `json:"success"`
	Failed  int                        `json:"failed"`
}

type ohlaoUsageLedgerItem struct {
	ChannelID     uint       `json:"channel_id"`
	ChannelName   string     `json:"channel_name"`
	CostDate      string     `json:"cost_date"`
	RecordCount   int64      `json:"record_count"`
	Cost          float64    `json:"cost"`
	CapturedAt    time.Time  `json:"captured_at"`
	RechargeTotal float64    `json:"recharge_total"`
	RechargeAt    *time.Time `json:"recharge_at,omitempty"`
}

type ohlaoUsageLedgerSnapshot struct {
	CostDate      string                 `json:"cost_date"`
	Items         []ohlaoUsageLedgerItem `json:"items"`
	Total         float64                `json:"total"`
	TotalRecharge float64                `json:"total_recharge"`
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

type ohlaoUsageLedgerCaptureItem struct {
	ChannelID   uint   `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	Captured    bool   `json:"captured"`
	Error       string `json:"error,omitempty"`
}

type ohlaoUsageLedgerBackfillItem struct {
	ChannelID             uint       `json:"channel_id"`
	ChannelName           string     `json:"channel_name"`
	CapturedDays          int        `json:"captured_days"`
	SkippedDays           int        `json:"skipped_days"`
	RechargeTotal         float64    `json:"recharge_total"`
	RechargeEntries       int        `json:"recharge_entries"`
	RechargeObservedItems int        `json:"recharge_observed_items"`
	RechargeSource        string     `json:"recharge_source,omitempty"`
	RechargeComplete      bool       `json:"recharge_complete"`
	RechargeFirstAt       *time.Time `json:"recharge_first_at,omitempty"`
	RechargeLastAt        *time.Time `json:"recharge_last_at,omitempty"`
	Error                 string     `json:"error,omitempty"`
}

type ohlaoUsageLedgerBackfillSnapshot struct {
	StartDate    string                         `json:"start_date"`
	EndDate      string                         `json:"end_date"`
	Items        []ohlaoUsageLedgerBackfillItem `json:"items"`
	CapturedDays int                            `json:"captured_days"`
	SkippedDays  int                            `json:"skipped_days"`
	Failed       int                            `json:"failed"`
}

type ohlaoUsageLedgerAnomaly struct {
	ChannelID       uint     `json:"channel_id"`
	ChannelName     string   `json:"channel_name"`
	APIKeyID        *int64   `json:"api_key_id,omitempty"`
	UpstreamUsageID *int64   `json:"upstream_usage_id,omitempty"`
	Kind            string   `json:"kind"`
	LocalCost       *float64 `json:"local_cost,omitempty"`
	UpstreamCost    *float64 `json:"upstream_cost,omitempty"`
	Message         string   `json:"message"`
}

type ohlaoUsageLedgerReconcileSnapshot struct {
	CostDate  string                    `json:"cost_date"`
	Checked   int                       `json:"checked"`
	Anomalies []ohlaoUsageLedgerAnomaly `json:"anomalies"`
}

func ohlaoUsageLedgerDate(c *gin.Context) (string, time.Time, time.Time, error) {
	loc := ohlaoBillingLocation()
	date := strings.TrimSpace(c.Query("date"))
	if date == "" {
		date = time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	}
	start, ok := parseOHLaoBillingDate(date, loc)
	if !ok {
		return "", time.Time{}, time.Time{}, errors.New("date must be YYYY-MM-DD")
	}
	return date, start, start.AddDate(0, 0, 1), nil
}

func ohlaoUsageLedgerBackfillLatestDate(now time.Time) time.Time {
	loc := ohlaoBillingLocation()
	now = now.In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	return today.AddDate(0, 0, -1)
}

func ohlaoUsageLedger(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Channels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	date, _, _, err := ohlaoUsageLedgerDate(c)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	channels, err := d.Channels.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	names := make(map[uint]string, len(channels))
	for _, channel := range channels {
		names[channel.ID] = channel.Name
	}
	var captures []storage.ChannelUsageCapture
	if err := d.DB.Where("cost_date = ?", date).Order("channel_id asc").Find(&captures).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	var rechargeTotals []storage.ChannelRechargeTotal
	if err := d.DB.Find(&rechargeTotals).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	out := ohlaoUsageLedgerSnapshot{CostDate: date, Items: make([]ohlaoUsageLedgerItem, 0, len(captures))}
	rechargeByChannel := make(map[uint]storage.ChannelRechargeTotal, len(rechargeTotals))
	for _, recharge := range rechargeTotals {
		rechargeByChannel[recharge.ChannelID] = recharge
		out.TotalRecharge += recharge.TotalAmount
	}
	for _, capture := range captures {
		if capture.Cost <= 0 {
			continue
		}
		recharge := rechargeByChannel[capture.ChannelID]
		var rechargeAt *time.Time
		if !recharge.SampledAt.IsZero() {
			sampledAt := recharge.SampledAt
			rechargeAt = &sampledAt
		}
		out.Items = append(out.Items, ohlaoUsageLedgerItem{
			ChannelID:     capture.ChannelID,
			ChannelName:   names[capture.ChannelID],
			CostDate:      capture.CostDate,
			RecordCount:   capture.RecordCount,
			Cost:          capture.Cost,
			CapturedAt:    capture.CapturedAt,
			RechargeTotal: recharge.TotalAmount,
			RechargeAt:    rechargeAt,
		})
		out.Total += capture.Cost
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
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
	channels, err := d.Channels.List()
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
		if err := d.DB.Order("sort_order DESC, id ASC").Find(&allChannels).Error; err == nil {
			for _, channel := range allChannels {
				channelByID[channel.ID] = channel
			}
		}
	}
	for id, channel := range activeChannelByID {
		channelByID[id] = channel
	}

	var totals []storage.ChannelRechargeTotal
	totalQuery := d.DB.Order("channel_id asc")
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
	itemQuery := d.DB.Order("sampled_at DESC, id DESC")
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

	latestByChannel := map[uint]storage.ChannelRechargeSnapshot{}
	var latestRows []storage.ChannelRechargeSnapshot
	latestQuery := d.DB.Order("sampled_at DESC, id DESC")
	if len(channelIDs) > 0 {
		ids := make([]uint, 0, len(channelIDs))
		for id := range channelIDs {
			ids = append(ids, id)
		}
		latestQuery = latestQuery.Where("channel_id IN ?", ids)
	}
	if err := latestQuery.Find(&latestRows).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	for _, row := range latestRows {
		if _, ok := latestByChannel[row.ChannelID]; !ok {
			latestByChannel[row.ChannelID] = row
		}
	}
	totalsByChannel := make(map[uint]storage.ChannelRechargeTotal, len(totals))
	visibleChannelIDs := make(map[uint]struct{}, len(totals)+len(channels))
	for _, total := range totals {
		totalsByChannel[total.ChannelID] = total
		if _, isActive := activeChannelByID[total.ChannelID]; isActive || includeArchived || len(channelIDs) > 0 {
			visibleChannelIDs[total.ChannelID] = struct{}{}
		}
	}
	for _, channel := range channels {
		if channel.Type != storage.ChannelTypeSub2API {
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
	costQuery := d.DB.Order("cost_date asc, channel_id asc")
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
		boundaryQuery := d.DB.Where("boundary_date IN ?", []string{startDate, closingBoundaryDate}).Order("sampled_at desc, id desc")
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
			if _, ok := openingBalances[channelID]; !ok {
				var snapshot storage.BalanceSnapshot
				query := d.DB.Where("channel_id = ? AND sampled_at < ?", channelID, *start).Order("sampled_at desc, id desc")
				if err := query.First(&snapshot).Error; err == nil {
					openingBalances[channelID] = balanceEvidence{value: snapshot.Balance, at: snapshot.SampledAt}
				} else if err != gorm.ErrRecordNotFound {
					fail(c, http.StatusInternalServerError, err)
					return
				}
			}
			if _, ok := endingBalances[channelID]; !ok {
				var snapshot storage.BalanceSnapshot
				query := d.DB.Where("channel_id = ? AND sampled_at < ?", channelID, *end).Order("sampled_at desc, id desc")
				if err := query.First(&snapshot).Error; err == nil {
					endingBalances[channelID] = balanceEvidence{value: snapshot.Balance, at: snapshot.SampledAt}
				} else if err != gorm.ErrRecordNotFound {
					fail(c, http.StatusInternalServerError, err)
					return
				}
			}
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
	channels, err := d.Channels.List()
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
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoUsageLedgerCapture(c *gin.Context, d *Deps) {
	if d == nil || d.Rates == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	date, start, end, err := ohlaoUsageLedgerDate(c)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	channels, err := d.Channels.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Minute)
	defer cancel()
	items := []ohlaoUsageLedgerCaptureItem{}
	for i := range channels {
		channel := channels[i]
		if !channel.MonitorEnabled || connector.ChannelType(channel.Type) != connector.TypeSub2API {
			continue
		}
		item := ohlaoUsageLedgerCaptureItem{ChannelID: channel.ID, ChannelName: channel.Name}
		records, err := ohlaoCollectUsageRecords(ctx, d, &channel, start, end)
		if err != nil {
			item.Error = err.Error()
			items = append(items, item)
			continue
		}
		inputs := make([]storage.UsageRecordInput, 0, len(records.Records))
		for _, record := range records.Records {
			inputs = append(inputs, storage.UsageRecordInput{UpstreamUsageID: record.UpstreamID, APIKeyID: record.APIKeyID, OccurredAt: record.CreatedAt, ActualCost: record.ActualCost, Cost: record.Cost})
		}
		item.Captured, err = d.Rates.CaptureChannelUsageRecords(channel.ID, date, inputs, records.SampledAt)
		if err != nil {
			item.Error = err.Error()
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"cost_date": date, "items": items}})
}

func ohlaoUsageLedgerBackfill(c *gin.Context, d *Deps) {
	if d == nil || d.Rates == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	loc := ohlaoBillingLocation()
	endDate := strings.TrimSpace(c.Query("end"))
	latestDate := ohlaoUsageLedgerBackfillLatestDate(time.Now())
	if endDate == "" {
		endDate = latestDate.Format("2006-01-02")
	}
	startDate := strings.TrimSpace(c.Query("start"))
	if startDate == "" {
		startDate = "2020-01-01"
	}
	start, ok := parseOHLaoBillingDate(startDate, loc)
	if !ok {
		fail(c, http.StatusBadRequest, errors.New("start must be YYYY-MM-DD"))
		return
	}
	end, ok := parseOHLaoBillingDate(endDate, loc)
	if !ok || end.Before(start) {
		fail(c, http.StatusBadRequest, errors.New("end must be YYYY-MM-DD and not before start"))
		return
	}
	if end.After(latestDate) {
		fail(c, http.StatusBadRequest, errors.New("end cannot include today or a future date"))
		return
	}

	channels, err := d.Channels.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	channelIDs := parseChannelIDSet(c.Query("channel_ids"))
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Minute)
	defer cancel()
	out := ohlaoUsageLedgerBackfillSnapshot{
		StartDate: startDate,
		EndDate:   endDate,
		Items:     []ohlaoUsageLedgerBackfillItem{},
	}
	for i := range channels {
		channel := channels[i]
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		if (len(channelIDs) == 0 && !channel.MonitorEnabled) || connector.ChannelType(channel.Type) != connector.TypeSub2API {
			continue
		}
		item := ohlaoUsageLedgerBackfillItem{ChannelID: channel.ID, ChannelName: channel.Name}
		channelCtx, channelCancel := context.WithTimeout(ctx, 90*time.Second)
		records, err := ohlaoCollectUsageRecords(channelCtx, d, &channel, start, end.AddDate(0, 0, 1))
		if err != nil {
			channelCancel()
			item.Error = err.Error()
			out.Failed++
			out.Items = append(out.Items, item)
			continue
		}

		recordsByDate := make(map[string][]connector.UsageRecord)
		for _, record := range records.Records {
			date := record.CreatedAt.In(loc).Format("2006-01-02")
			recordsByDate[date] = append(recordsByDate[date], record)
		}
		dates := make([]string, 0, int(end.Sub(start).Hours()/24)+1)
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			dates = append(dates, day.Format("2006-01-02"))
		}
		for _, date := range dates {
			inputs := make([]storage.UsageRecordInput, 0, len(recordsByDate[date]))
			for _, record := range recordsByDate[date] {
				inputs = append(inputs, storage.UsageRecordInput{
					UpstreamUsageID: record.UpstreamID,
					APIKeyID:        record.APIKeyID,
					OccurredAt:      record.CreatedAt,
					ActualCost:      record.ActualCost,
					Cost:            record.Cost,
				})
			}
			created, err := d.Rates.CaptureChannelUsageRecords(channel.ID, date, inputs, records.SampledAt)
			if err != nil {
				item.Error = err.Error()
				break
			}
			if created {
				item.CapturedDays++
			} else {
				item.SkippedDays++
			}
		}
		if item.Error == "" {
			ledger, err := ohlaoCollectRechargeLedger(channelCtx, d, &channel)
			if err != nil {
				item.Error = err.Error()
			} else if ledger != nil {
				item.RechargeTotal = ledger.TotalCompletedAmount
				item.RechargeEntries = ledger.CompletedOrders
				item.RechargeObservedItems = ledger.ObservedItems
				item.RechargeSource = ledger.Source
				item.RechargeComplete = ledger.Complete
				item.RechargeFirstAt = ledger.FirstOccurredAt
				item.RechargeLastAt = ledger.LastOccurredAt
				if err := d.Rates.UpsertChannelRechargeTotal(channel.ID, ledger.CompletedOrders, ledger.TotalCompletedAmount, ledger.SampledAt); err != nil {
					item.Error = err.Error()
				} else if _, err := d.Rates.RecordChannelRechargeSnapshot(newOHLaoRechargeSnapshot(channel, ledger)); err != nil {
					item.Error = err.Error()
				}
			}
		}
		channelCancel()
		out.CapturedDays += item.CapturedDays
		out.SkippedDays += item.SkippedDays
		if item.Error != "" {
			out.Failed++
		}
		out.Items = append(out.Items, item)
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoUsageLedgerReconcile(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	date, start, end, err := ohlaoUsageLedgerDate(c)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	channels, err := d.Channels.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Minute)
	defer cancel()
	out := ohlaoUsageLedgerReconcileSnapshot{CostDate: date, Anomalies: []ohlaoUsageLedgerAnomaly{}}
	for i := range channels {
		channel := channels[i]
		if !channel.MonitorEnabled || connector.ChannelType(channel.Type) != connector.TypeSub2API {
			continue
		}
		var capture storage.ChannelUsageCapture
		if err := d.DB.Where("channel_id = ? AND cost_date = ?", channel.ID, date).First(&capture).Error; err == gorm.ErrRecordNotFound {
			out.Anomalies = append(out.Anomalies, ohlaoUsageLedgerAnomaly{ChannelID: channel.ID, ChannelName: channel.Name, Kind: "missing_capture", Message: "本地没有已冻结的采集基准"})
			continue
		} else if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		out.Checked++
		var local []storage.ChannelUsageRecord
		if err := d.DB.Where("channel_id = ? AND cost_date = ?", channel.ID, date).Find(&local).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		live, err := ohlaoCollectUsageRecords(ctx, d, &channel, start, end)
		if err != nil {
			out.Anomalies = append(out.Anomalies, ohlaoUsageLedgerAnomaly{ChannelID: channel.ID, ChannelName: channel.Name, Kind: "fetch_failed", Message: err.Error()})
			continue
		}
		localByID := make(map[int64]storage.ChannelUsageRecord, len(local))
		for _, record := range local {
			localByID[record.UpstreamUsageID] = record
		}
		liveByID := make(map[int64]connector.UsageRecord, len(live.Records))
		for _, record := range live.Records {
			liveByID[record.UpstreamID] = record
		}
		for id, localRecord := range localByID {
			liveRecord, ok := liveByID[id]
			if !ok {
				cost, keyID, usageID := localRecord.ActualCost, localRecord.APIKeyID, localRecord.UpstreamUsageID
				out.Anomalies = append(out.Anomalies, ohlaoUsageLedgerAnomaly{ChannelID: channel.ID, ChannelName: channel.Name, APIKeyID: &keyID, UpstreamUsageID: &usageID, Kind: "upstream_missing", LocalCost: &cost, Message: "上游已没有这条本地已冻结记录"})
				continue
			}
			if math.Abs(localRecord.ActualCost-liveRecord.ActualCost) > 0.0000001 {
				localCost, upstreamCost, keyID, usageID := localRecord.ActualCost, liveRecord.ActualCost, liveRecord.APIKeyID, liveRecord.UpstreamID
				out.Anomalies = append(out.Anomalies, ohlaoUsageLedgerAnomaly{ChannelID: channel.ID, ChannelName: channel.Name, APIKeyID: &keyID, UpstreamUsageID: &usageID, Kind: "cost_changed", LocalCost: &localCost, UpstreamCost: &upstreamCost, Message: "上游 actual_cost 与本地冻结记录不同"})
			}
		}
		for id, liveRecord := range liveByID {
			if _, ok := localByID[id]; ok {
				continue
			}
			cost, keyID, usageID := liveRecord.ActualCost, liveRecord.APIKeyID, liveRecord.UpstreamID
			out.Anomalies = append(out.Anomalies, ohlaoUsageLedgerAnomaly{ChannelID: channel.ID, ChannelName: channel.Name, APIKeyID: &keyID, UpstreamUsageID: &usageID, Kind: "upstream_new", UpstreamCost: &cost, Message: "上游出现本地基准中没有的记录"})
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoCollectUsageRecords(ctx context.Context, d *Deps, channel *storage.Channel, start, end time.Time) (*connector.UsageRecordResult, error) {
	resolved, conn, err := channelservice.PrepareConnector(ctx, d.ChannelSvc, channel)
	if err != nil {
		return nil, err
	}
	recordGetter, ok := conn.(connector.UsageRecordGetter)
	if !ok {
		return nil, errors.New("connector does not support usage records")
	}
	session, err := d.ChannelSvc.EnsureSession(ctx, channel, resolved, conn)
	if err != nil {
		return nil, err
	}
	return recordGetter.GetUsageRecordsForRange(ctx, resolved, session, start, end)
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

func ohlaoSyncChannelCostHistory(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Rates == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	r := ohlaoChannelCostSyncRangeFromQuery(c)
	channelIDs := parseChannelIDSet(c.Query("channel_ids"))
	channels, err := d.Channels.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Minute)
	defer cancel()
	items, err := syncOHLaoChannelCostHistory(ctx, d, r, channels, channelIDs)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	_ = clearOHLaoRateMonitorCache(ctx, d.DB)
	out := ohlaoChannelCostSyncSnapshot{Range: r, Items: items}
	for _, item := range items {
		if item.Error == "" {
			out.Success++
		} else {
			out.Failed++
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoChannelCostSyncRangeFromQuery(c *gin.Context) ohlaoBillingRange {
	loc := ohlaoBillingLocation()
	if start, ok := parseOHLaoBillingDate(c.Query("start"), loc); ok {
		if end, endOK := parseOHLaoBillingDate(c.Query("end"), loc); endOK && !end.Before(start) {
			r := ohlaoBillingRange{Key: "custom", Label: "自定义", Start: start, End: end.AddDate(0, 0, 1)}
			r.StartLabel = r.Start.Format("2006-01-02")
			r.EndLabel = end.Format("2006-01-02")
			return r
		}
	}
	if strings.TrimSpace(c.Query("range")) != "" {
		return ohlaoBillingRangeFromQuery(c)
	}
	now := time.Now().In(loc)
	start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, loc)
	r := ohlaoBillingRange{Key: "year", Label: "本年", Start: start, End: now}
	r.StartLabel = r.Start.Format("2006-01-02")
	r.EndLabel = r.End.Format("2006-01-02")
	return r
}

