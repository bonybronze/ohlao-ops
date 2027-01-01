package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ohlao/ohlao-ops/backend/connector"
)

func (c *Client) GetBalance(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.BalanceResult, error) {
	if isSub2APIKeyOnly(session) {
		usage, err := c.fetchAPIKeyUsage(ctx, ch, session)
		if err != nil {
			return nil, fmt.Errorf("sub2api api key usage: %w", err)
		}
		balance := usage.extractBalance()
		return &connector.BalanceResult{
			Balance:   connector.ApplyRechargeMultiplier(balance, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
			SampledAt: time.Now(),
		}, nil
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/auth/me", session)
	if err != nil {
		return nil, fmt.Errorf("sub2api me: %w", err)
	}
	var me struct {
		Balance        float64  `json:"balance"`
		TotalRecharged *float64 `json:"total_recharged"`
	}
	if err := json.Unmarshal(body, &me); err != nil {
		return nil, fmt.Errorf("sub2api me decode: %w", err)
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	result := &connector.BalanceResult{
		Balance:   connector.ApplyRechargeMultiplier(me.Balance, multiplier, ch.RechargeMultiplierMode),
		SampledAt: time.Now(),
	}
	if me.TotalRecharged != nil && *me.TotalRecharged >= 0 && !math.IsNaN(*me.TotalRecharged) && !math.IsInf(*me.TotalRecharged, 0) {
		total := connector.ApplyRechargeMultiplier(*me.TotalRecharged, multiplier, ch.RechargeMultiplierMode)
		result.TotalRecharged = &total
	}
	return result, nil
}

func (c *Client) GetCosts(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.CostResult, error) {
	if isSub2APIKeyOnly(session) {
		usage, err := c.fetchAPIKeyUsage(ctx, ch, session)
		if err != nil {
			return nil, fmt.Errorf("sub2api api key costs: %w", err)
		}
		todayCost, totalCost := usage.extractCosts()
		return &connector.CostResult{
			TodayCost: connector.ApplyRechargeMultiplier(todayCost, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
			TotalCost: connector.ApplyRechargeMultiplier(totalCost, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
		}, nil
	}
	body, err := c.getJSON(ctx, strings.TrimRight(ch.SiteURL, "/")+"/api/v1/usage/dashboard/stats", session)
	if err != nil {
		now := time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60))
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		stats, statsErr := c.GetUsagePageStatsForRange(ctx, ch, session, start, start.AddDate(0, 0, 1))
		if statsErr != nil {
			return nil, fmt.Errorf("sub2api dashboard stats: %v; usage page stats: %w", err, statsErr)
		}
		return &connector.CostResult{
			TodayCost:         stats.Cost,
			PreserveTotalCost: true,
		}, nil
	}
	var stats struct {
		TodayActualCost float64 `json:"today_actual_cost"`
		TotalActualCost float64 `json:"total_actual_cost"`
	}
	if err := json.Unmarshal(body, &stats); err != nil {
		return nil, fmt.Errorf("sub2api dashboard stats decode: %w", err)
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	return &connector.CostResult{
		TodayCost: connector.ApplyRechargeMultiplier(stats.TodayActualCost, multiplier, ch.RechargeMultiplierMode),
		TotalCost: connector.ApplyRechargeMultiplier(stats.TotalActualCost, multiplier, ch.RechargeMultiplierMode),
	}, nil
}

func (c *Client) GetCostForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.CostRangeResult, error) {
	result, err := c.GetUsageRecordsForRange(ctx, ch, session, start, end)
	if err != nil {
		return nil, err
	}
	byDate := make(map[string]float64)
	loc := start.Location()
	for _, record := range result.Records {
		byDate[record.CreatedAt.In(loc).Format("2006-01-02")] += record.Cost
	}
	dates := make([]string, 0, len(byDate))
	for date := range byDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)

	var total float64
	daily := make([]connector.CostDailyPoint, 0, len(dates))
	for _, date := range dates {
		cost := byDate[date]
		total += cost
		daily = append(daily, connector.CostDailyPoint{Date: date, Cost: cost, Observed: true})
	}
	return &connector.CostRangeResult{
		Cost:      total,
		Daily:     daily,
		SampledAt: result.SampledAt,
	}, nil
}

func (c *Client) GetUsagePageStatsForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.UsagePageStatsResult, error) {
	if !end.After(start) {
		return nil, errors.New("invalid usage page stats range")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	params := url.Values{}
	params.Set("start_date", start.In(start.Location()).Format("2006-01-02"))
	params.Set("end_date", inclusiveRangeEndDate(start, end))
	params.Set("timezone", "Asia/Shanghai")
	body, err := c.getJSON(ctx, site+"/api/v1/usage/stats?"+params.Encode(), session)
	if err != nil {
		return nil, fmt.Errorf("sub2api usage page stats: %w", err)
	}
	var stats struct {
		TotalActualCost float64 `json:"total_actual_cost"`
		TotalRequests   int64   `json:"total_requests"`
	}
	if err := json.Unmarshal(body, &stats); err != nil {
		return nil, fmt.Errorf("sub2api usage page stats decode: %w", err)
	}
	if stats.TotalActualCost < 0 || math.IsNaN(stats.TotalActualCost) || math.IsInf(stats.TotalActualCost, 0) || stats.TotalRequests < 0 {
		return nil, errors.New("sub2api usage page stats returned invalid totals")
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	return &connector.UsagePageStatsResult{
		ActualCost: stats.TotalActualCost,
		Cost:       connector.ApplyRechargeMultiplier(stats.TotalActualCost, multiplier, ch.RechargeMultiplierMode),
		Requests:   stats.TotalRequests,
		SampledAt:  time.Now(),
		SourceURL:  site + "/usage",
	}, nil
}

func (c *Client) GetUsageRecordsForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.UsageRecordResult, error) {
	if !end.After(start) {
		return nil, errors.New("invalid usage record range")
	}
	audit, err := c.listSub2UsageRecords(ctx, ch, session, nil, start, end)
	if err != nil {
		return nil, err
	}
	auditCosts := sub2UsageCostsByKey(audit, start.Location())
	keyIDs, err := c.listUsageAPIKeyIDs(ctx, ch, session)
	if err != nil {
		return nil, err
	}
	for _, keyID := range keyIDs {
		perKey, err := c.listSub2UsageRecords(ctx, ch, session, &keyID, start, end)
		if err != nil {
			return nil, err
		}
		if !sameSub2UsageCosts(auditCosts[keyID], sub2UsageCostsByKey(perKey, start.Location())[keyID]) {
			return nil, fmt.Errorf("sub2api usage records do not match key %d audit", keyID)
		}
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	records := make([]connector.UsageRecord, 0, len(audit))
	for _, record := range audit {
		records = append(records, connector.UsageRecord{
			UpstreamID: record.ID, RequestID: record.RequestID, Model: record.Model,
			APIKeyID:   record.APIKeyID,
			ActualCost: record.ActualCost,
			Cost:       record.ActualCost * connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode),
			CreatedAt:  record.CreatedAt,
		})
	}
	return &connector.UsageRecordResult{Records: records, SampledAt: time.Now()}, nil
}

const sub2UsagePageSize = 1000

type sub2UsageRecord struct {
	RequestID  string    `json:"request_id"`
	Model      string    `json:"model"`
	ID         int64     `json:"id"`
	ActualCost float64   `json:"actual_cost"`
	APIKeyID   int64     `json:"api_key_id"`
	CreatedAt  time.Time `json:"created_at"`
	Inflight   bool      `json:"inflight"`
}

func (r sub2UsageRecord) isTransientInflight() bool {
	return r.Inflight || (r.ID < 0 && r.ActualCost == 0)
}

func (c *Client) listSub2UsageRecords(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, keyID *int64, start, end time.Time) ([]sub2UsageRecord, error) {
	return c.walkSub2UsageRecords(ctx, ch, session, keyID, start, end, nil)
}

func (c *Client) SampleRecentKeyUsage(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, apiKeyID int64, _ string, since time.Time, limit int) ([]connector.UsageRecord, error) {
	if apiKeyID <= 0 || isSub2APIKeyOnly(session) {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	now := time.Now().In(loc)
	start := since
	if start.IsZero() {
		start = now.AddDate(0, 0, -14)
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	params := url.Values{}
	params.Set("api_key_id", strconv.FormatInt(apiKeyID, 10))
	params.Set("start_date", start.In(loc).Format("2006-01-02"))
	params.Set("end_date", now.Format("2006-01-02"))
	params.Set("timezone", "Asia/Shanghai")
	pageSize := min(limit, 100)
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("sort_by", "created_at")
	params.Set("sort_order", "desc")
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	records := make([]connector.UsageRecord, 0, limit)
	seen := map[int64]bool{}
	for page := 1; page <= (limit+pageSize-1)/pageSize; page++ {
		params.Set("page", strconv.Itoa(page))
		body, err := c.getJSON(ctx, site+"/api/v1/usage?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("sub2api sample recent usage: %w", err)
		}
		var raw sub2UsagePage
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("sub2api sample recent usage decode: %w", err)
		}
		newRecords := 0
		for _, record := range raw.Items {
			if record.isTransientInflight() {
				continue
			}
			if record.ID <= 0 || record.APIKeyID != apiKeyID || record.ActualCost <= 0 || record.CreatedAt.IsZero() || seen[record.ID] {
				continue
			}
			seen[record.ID] = true
			newRecords++
			if !since.IsZero() && record.CreatedAt.Before(since) {
				continue
			}
			records = append(records, connector.UsageRecord{
				UpstreamID: record.ID, RequestID: record.RequestID, Model: record.Model,
				APIKeyID:   record.APIKeyID,
				ActualCost: record.ActualCost,
				Cost:       record.ActualCost * connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode),
				CreatedAt:  record.CreatedAt,
			})
		}
		if len(records) >= limit || len(raw.Items) < pageSize || (raw.Pages > 0 && page >= raw.Pages) {
			break
		}
		if newRecords == 0 {
			return nil, errors.New("sub2api recent usage pagination repeated a page")
		}
	}
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
	if len(records) > limit {
		records = records[:limit]
	}
	return records, nil
}

func (c *Client) CollectUsageRecordsForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time, consume func([]connector.UsageRecord) error) error {
	if !end.After(start) {
		return errors.New("invalid usage record range")
	}
	multiplier := c.rechargeMultiplier(ctx, ch, session)
	_, err := c.walkSub2UsageRecords(ctx, ch, session, nil, start, end, func(page []sub2UsageRecord) error {
		records := make([]connector.UsageRecord, 0, len(page))
		for _, record := range page {
			records = append(records, connector.UsageRecord{UpstreamID: record.ID, RequestID: record.RequestID, Model: record.Model, APIKeyID: record.APIKeyID, CreatedAt: record.CreatedAt, ActualCost: record.ActualCost, Cost: record.ActualCost * connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode)})
		}
		return consume(records)
	})
	return err
}

func (c *Client) walkSub2UsageRecords(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, keyID *int64, start, end time.Time, consume func([]sub2UsageRecord) error) ([]sub2UsageRecord, error) {
	if keyID != nil && *keyID <= 0 {
		return nil, errors.New("invalid sub2api api key id")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	loc := start.Location()
	startLabel := start.In(loc).Format("2006-01-02")
	endLabel := inclusiveRangeEndDate(start, end)
	records := []sub2UsageRecord{}
	resumeOffset := int64(0)
	if keyID == nil {
		resumeOffset = connector.UsageRecordResumeOffsetFromContext(ctx)
	}
	jumped := false
	for page := 1; page <= 10000; page++ {
		params := url.Values{}
		if keyID != nil {
			params.Set("api_key_id", strconv.FormatInt(*keyID, 10))
		}
		params.Set("start_date", startLabel)
		params.Set("end_date", endLabel)
		params.Set("timezone", "Asia/Shanghai")
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(sub2UsagePageSize))
		params.Set("sort_by", "created_at")
		params.Set("sort_order", "asc")
		body, err := c.getJSON(ctx, site+"/api/v1/usage?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("sub2api usage records: %w", err)
		}
		var raw sub2UsagePage
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("sub2api usage records decode: %w", err)
		}
		settled := make([]sub2UsageRecord, 0, len(raw.Items))
		for _, record := range raw.Items {
			// Newer sub2api deployments prepend synthetic negative-ID in-flight
			// rows (inflight=true, actual_cost=0) to page 1. Skip them because
			// they are unsettled and will appear with a positive immutable ID
			// once finalized.
			if record.isTransientInflight() {
				continue
			}
			if record.ID <= 0 || record.APIKeyID < 0 || record.CreatedAt.IsZero() {
				return nil, fmt.Errorf("sub2api usage record is missing an immutable identifier (page=%d id=%d api_key_id=%d created_at=%q)", page, record.ID, record.APIKeyID, record.CreatedAt.Format(time.RFC3339))
			}
			if keyID != nil && record.APIKeyID != *keyID {
				return nil, fmt.Errorf("sub2api usage record has unexpected api key %d", record.APIKeyID)
			}
			date := record.CreatedAt.In(loc).Format("2006-01-02")
			if date < startLabel || date > endLabel {
				return nil, fmt.Errorf("sub2api usage record for key %d is outside requested date range", record.APIKeyID)
			}
			settled = append(settled, record)
		}
		if consume != nil {
			if len(settled) > 0 {
				if err := consume(settled); err != nil {
					return nil, err
				}
			}
		} else {
			records = append(records, settled...)
		}
		effectivePageSize := raw.PageSize
		if effectivePageSize <= 0 {
			effectivePageSize = len(raw.Items)
		}
		if effectivePageSize <= 0 {
			effectivePageSize = sub2UsagePageSize
		}
		if raw.Pages > 0 {
			if page >= raw.Pages {
				break
			}
			if len(raw.Items) == 0 {
				return nil, fmt.Errorf("sub2api usage page %d is empty before page %d", page, raw.Pages)
			}
			if !jumped && page == 1 && resumeOffset >= int64(effectivePageSize) {
				// Overlap by one full page to guard against boundary shifts while
				// skipping already-persisted head pages on rate-limited upstreams.
				jumpTo := int(resumeOffset / int64(effectivePageSize))
				if jumpTo > raw.Pages {
					jumpTo = raw.Pages
				}
				if jumpTo > 2 {
					page = jumpTo - 1 // loop post-statement increments to jumpTo
				}
				jumped = true
			}
			continue
		}
		if raw.Total <= int64(page*effectivePageSize) || len(raw.Items) == 0 {
			break
		}
		if !jumped && page == 1 && resumeOffset >= int64(effectivePageSize) {
			jumpTo := int(resumeOffset / int64(effectivePageSize))
			if jumpTo > 2 {
				page = jumpTo - 1
			}
			jumped = true
		}
	}
	return records, nil
}

func sub2UsageCostsByKey(records []sub2UsageRecord, loc *time.Location) map[int64]map[string]float64 {
	byKey := make(map[int64]map[string]float64)
	for _, record := range records {
		date := record.CreatedAt.In(loc).Format("2006-01-02")
		if byKey[record.APIKeyID] == nil {
			byKey[record.APIKeyID] = make(map[string]float64)
		}
		byKey[record.APIKeyID][date] += record.ActualCost
	}
	return byKey
}

type sub2UsagePage struct {
	Items    []sub2UsageRecord `json:"items"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Pages    int               `json:"pages"`
}

// listUsageAPIKeyIDs intentionally avoids the dashboard aggregate. Each key is
// queried separately so an upstream key-to-group mapping remains auditable.
func (c *Client) listUsageAPIKeyIDs(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) ([]int64, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	seen := make(map[int64]struct{})
	for page := 1; page <= 10000; page++ {
		params := url.Values{}
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(sub2UsagePageSize))
		params.Set("sort_by", "created_at")
		params.Set("sort_order", "desc")
		body, err := c.getJSON(ctx, site+"/api/v1/keys?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("sub2api list api keys: %w", err)
		}
		var raw struct {
			Items []sub2APIKey `json:"items"`
			Total int64        `json:"total"`
			Pages int          `json:"pages"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("sub2api api keys decode: %w", err)
		}
		for _, key := range raw.Items {
			if key.ID > 0 {
				seen[key.ID] = struct{}{}
			}
		}
		if raw.Pages > 0 {
			if page >= raw.Pages {
				break
			}
			if len(raw.Items) == 0 {
				return nil, fmt.Errorf("sub2api api keys page %d is empty before page %d", page, raw.Pages)
			}
			continue
		}
		if raw.Total <= int64(page*sub2UsagePageSize) || len(raw.Items) == 0 {
			break
		}
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func sameSub2UsageCosts(left, right map[string]float64) bool {
	if len(left) != len(right) {
		return false
	}
	for date, leftCost := range left {
		if math.Abs(leftCost-right[date]) > 0.0000001 {
			return false
		}
	}
	return true
}

func inclusiveRangeEndDate(start, end time.Time) string {
	end = end.In(start.Location())
	if end.Hour() == 0 && end.Minute() == 0 && end.Second() == 0 && end.Nanosecond() == 0 {
		end = end.AddDate(0, 0, -1)
	}
	return end.Format("2006-01-02")
}
