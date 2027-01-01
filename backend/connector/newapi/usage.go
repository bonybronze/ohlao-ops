package newapi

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
	site := strings.TrimRight(ch.SiteURL, "/")
	if isNewAPIKeyOnly(session) {
		limitUSD, err := c.subscriptionLimit(ctx, site, session)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		usedUSD, err := c.fetchNewAPIKeyUsageUSD(ctx, site, session, now.AddDate(0, 0, -90), now.AddDate(0, 0, 1))
		if err != nil {
			return nil, err
		}
		balance := math.Max(0, limitUSD-usedUSD)
		return &connector.BalanceResult{
			Balance:   connector.ApplyRechargeMultiplier(balance, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
			SampledAt: now,
		}, nil
	}
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}

	selfBody, err := c.getJSON(ctx, site+"/api/user/self", session)
	if err != nil {
		return nil, fmt.Errorf("newapi self: %w", err)
	}
	var self struct {
		Quota float64 `json:"quota"`
	}
	if err := json.Unmarshal(selfBody, &self); err != nil {
		return nil, fmt.Errorf("newapi self decode: %w", err)
	}
	balance := c.quotaToUSD(self.Quota, status.QuotaPerUnit)
	multiplier := newAPIRechargeMultiplier(ch, status.Price)
	return &connector.BalanceResult{
		Balance:   connector.ApplyRechargeMultiplier(balance, multiplier, ch.RechargeMultiplierMode),
		SampledAt: time.Now(),
	}, nil
}

func (c *Client) GetCosts(ctx context.Context, ch *connector.Channel, session *connector.AuthSession) (*connector.CostResult, error) {
	site := strings.TrimRight(ch.SiteURL, "/")
	if isNewAPIKeyOnly(session) {
		// "Today" follows the Beijing business day, not the process timezone.
		todayStart := connector.BillingDayStart(time.Now())
		tomorrow := todayStart.AddDate(0, 0, 1)
		todayCost, err := c.fetchNewAPIKeyUsageUSD(ctx, site, session, todayStart, tomorrow)
		if err != nil {
			return nil, err
		}
		totalCost, err := c.fetchNewAPIKeyUsageUSD(ctx, site, session, todayStart.AddDate(0, 0, -90), tomorrow)
		if err != nil {
			return nil, err
		}
		return &connector.CostResult{
			TodayCost: connector.ApplyRechargeMultiplier(todayCost, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
			TotalCost: connector.ApplyRechargeMultiplier(totalCost, ch.RechargeMultiplier, ch.RechargeMultiplierMode),
		}, nil
	}
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}

	now := time.Now()
	start := connector.BillingDayStart(now).Unix()
	end := now.Unix()
	logBody, err := c.getJSON(ctx, site+newAPIUsageStatsPath(ch)+"?type=0&token_name=&model_name=&start_timestamp="+strconv.FormatInt(start, 10)+"&end_timestamp="+strconv.FormatInt(end, 10)+"&group=", session)
	if err != nil {
		return nil, fmt.Errorf("newapi self stat: %w", err)
	}
	var todayStat struct {
		Quota float64 `json:"quota"`
	}
	if err := json.Unmarshal(logBody, &todayStat); err != nil {
		return nil, fmt.Errorf("newapi self stat decode: %w", err)
	}

	usageBody, err := c.getJSON(ctx, site+"/api/user/self", session)
	if err != nil {
		return nil, fmt.Errorf("newapi self total: %w", err)
	}
	var usage struct {
		UsedQuota float64 `json:"used_quota"`
	}
	if err := json.Unmarshal(usageBody, &usage); err != nil {
		return nil, fmt.Errorf("newapi self total decode: %w", err)
	}

	todayCost := c.quotaToUSD(todayStat.Quota, status.QuotaPerUnit)
	totalCost := c.quotaToUSD(usage.UsedQuota, status.QuotaPerUnit)
	multiplier := newAPIRechargeMultiplier(ch, status.Price)
	return &connector.CostResult{
		TodayCost: connector.ApplyRechargeMultiplier(todayCost, multiplier, ch.RechargeMultiplierMode),
		TotalCost: connector.ApplyRechargeMultiplier(totalCost, multiplier, ch.RechargeMultiplierMode),
	}, nil
}

func (c *Client) GetCostForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.CostRangeResult, error) {
	if !end.After(start) {
		return nil, errors.New("invalid cost range")
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	if isNewAPIKeyOnly(session) {
		loc := start.Location()
		dayStart := time.Date(start.In(loc).Year(), start.In(loc).Month(), start.In(loc).Day(), 0, 0, 0, 0, loc)
		endInLoc := end.In(loc)
		daily := []connector.CostDailyPoint{}
		var total float64
		for day := dayStart; day.Before(endInLoc); day = day.AddDate(0, 0, 1) {
			nextDay := day.AddDate(0, 0, 1)
			rawUSD, err := c.fetchNewAPIKeyUsageUSD(ctx, site, session, day, nextDay)
			if err != nil {
				return nil, err
			}
			cost := connector.ApplyRechargeMultiplier(rawUSD, ch.RechargeMultiplier, ch.RechargeMultiplierMode)
			total += cost
			daily = append(daily, connector.CostDailyPoint{Date: day.Format("2006-01-02"), Cost: cost, Observed: true})
		}
		return &connector.CostRangeResult{
			Cost:      total,
			Daily:     daily,
			SampledAt: time.Now(),
		}, nil
	}
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}

	multiplier := newAPIRechargeMultiplier(ch, status.Price)
	loc := start.Location()
	dayStart := time.Date(start.In(loc).Year(), start.In(loc).Month(), start.In(loc).Day(), 0, 0, 0, 0, loc)
	endInLoc := end.In(loc)
	daily := []connector.CostDailyPoint{}
	var total float64
	for day := dayStart; day.Before(endInLoc); day = day.AddDate(0, 0, 1) {
		dayEnd := day.AddDate(0, 0, 1)
		if dayEnd.After(endInLoc) {
			dayEnd = endInLoc
		}
		quota, err := c.statQuota(ctx, site, newAPIUsageStatsPath(ch), session, day, dayEnd)
		if err != nil {
			return nil, err
		}
		cost := connector.ApplyRechargeMultiplier(c.quotaToUSD(quota, status.QuotaPerUnit), multiplier, ch.RechargeMultiplierMode)
		total += cost
		daily = append(daily, connector.CostDailyPoint{Date: day.Format("2006-01-02"), Cost: cost, Observed: true})
		if dayEnd.Before(endInLoc) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(120 * time.Millisecond):
			}
		}
	}
	return &connector.CostRangeResult{
		Cost:      total,
		Daily:     daily,
		SampledAt: time.Now(),
	}, nil
}

func (c *Client) SampleRecentKeyUsage(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, apiKeyID int64, tokenName string, since time.Time, limit int) ([]connector.UsageRecord, error) {
	if isNewAPIKeyOnly(session) {
		return nil, errors.New("key-only session does not support per-log sampling")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	statusBody, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return nil, fmt.Errorf("newapi status: %w", err)
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(statusBody, &status); err != nil {
		return nil, fmt.Errorf("newapi status decode: %w", err)
	}
	if status.QuotaPerUnit <= 0 {
		status.QuotaPerUnit = 500000
	}
	multiplier := newAPIRechargeMultiplier(ch, status.Price)

	params := url.Values{}
	pageSize := min(limit, 100)
	params.Set("size", strconv.Itoa(pageSize))
	params.Set("type", "2")
	if trimmedName := strings.TrimSpace(tokenName); trimmedName != "" {
		params.Set("token_name", trimmedName)
	}
	if !since.IsZero() {
		params.Set("start_timestamp", strconv.FormatInt(since.Unix(), 10))
	}
	records := make([]connector.UsageRecord, 0, limit)
	seen := map[int64]bool{}
	for page := 1; page <= (limit+pageSize-1)/pageSize; page++ {
		params.Set("p", strconv.Itoa(page))
		body, err := c.getJSON(ctx, site+"/api/log/self?"+params.Encode(), session)
		if err != nil {
			return nil, fmt.Errorf("newapi sample recent usage: %w", err)
		}
		items, _, err := decodeNewAPILogItems(body)
		if err != nil {
			return nil, fmt.Errorf("newapi sample recent usage decode: %w", err)
		}
		newRecords := 0
		for _, item := range items {
			if item.ID <= 0 || item.Quota <= 0 || item.CreatedAt <= 0 || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			newRecords++
			ts := time.Unix(item.CreatedAt, 0)
			if !since.IsZero() && ts.Before(since) {
				continue
			}
			actualUSD := item.Quota / status.QuotaPerUnit
			records = append(records, connector.UsageRecord{
				UpstreamID: item.ID, RequestID: item.RequestID, Model: item.Model,
				APIKeyID:   apiKeyID,
				ActualCost: actualUSD,
				Cost:       actualUSD * connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode),
				CreatedAt:  ts,
			})
		}
		if len(records) >= limit || len(items) < pageSize {
			break
		}
		if newRecords == 0 {
			return nil, errors.New("newapi recent usage pagination repeated a page")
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

func newAPIUsageStatsPath(ch *connector.Channel) string {
	if ch != nil {
		if value := strings.TrimSpace(ch.UsageStatsPath); value != "" {
			return value
		}
	}
	return "/api/log/self/stat"
}

func (c *Client) statQuota(ctx context.Context, site, statsPath string, session *connector.AuthSession, start, end time.Time) (float64, error) {
	logURL := site + statsPath + "?type=0&token_name=&model_name=&start_timestamp=" +
		strconv.FormatInt(start.Unix(), 10) + "&end_timestamp=" + strconv.FormatInt(end.Unix(), 10) + "&group="
	var logBody []byte
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			delay := time.Duration(attempt*attempt) * 500 * time.Millisecond
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(delay):
			}
		}
		logBody, err = c.getJSON(ctx, logURL, session)
		if err == nil || !isNewAPIRateLimitError(err) {
			break
		}
	}
	if err != nil {
		return 0, fmt.Errorf("newapi self stat: %w", err)
	}
	var stat struct {
		Quota float64 `json:"quota"`
	}
	if err := json.Unmarshal(logBody, &stat); err != nil {
		return 0, fmt.Errorf("newapi self stat decode: %w", err)
	}
	return stat.Quota, nil
}

func isNewAPIRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "status 429")
}

// GetUsagePageStatsForRange 实现 connector.UsagePageStatsGetter：
// 使用 /api/log/self/stat 获取权威消费额度，并补拉 /api/log/self?type=2 首条拿总请求数。
func (c *Client) GetUsagePageStatsForRange(ctx context.Context, ch *connector.Channel, session *connector.AuthSession, start, end time.Time) (*connector.UsagePageStatsResult, error) {
	if !end.After(start) {
		return nil, errors.New("invalid usage stats range")
	}
	if isNewAPIKeyOnly(session) {
		return nil, fmt.Errorf("newapi key-only 模式不支持用量汇总页统计 (%w)", connector.ErrUnsupported)
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	quotaPerUnit, price := c.fetchNewAPIStatusPricing(ctx, site)
	multiplier := newAPIRechargeMultiplier(ch, price)

	quota, err := c.statQuota(ctx, site, newAPIUsageStatsPath(ch), session, start, end)
	if err != nil {
		return nil, err
	}
	actualUSD := c.quotaToUSD(quota, quotaPerUnit)
	cost := connector.ApplyRechargeMultiplier(actualUSD, multiplier, ch.RechargeMultiplierMode)

	var requests int64
	params := url.Values{}
	params.Set("p", "1")
	params.Set("page_size", "1")
	params.Set("size", "1")
	params.Set("type", "2")
	params.Set("start_timestamp", strconv.FormatInt(start.Unix(), 10))
	params.Set("end_timestamp", strconv.FormatInt(end.Unix(), 10))
	if logBody, logErr := c.getJSON(ctx, site+"/api/log/self?"+params.Encode(), session); logErr == nil {
		rows, total, decErr := decodeNewAPILogItems(logBody)
		if decErr == nil {
			if total > 0 {
				requests = total
			} else if len(rows) > 0 {
				requests = int64(len(rows))
			}
		}
	}
	return &connector.UsagePageStatsResult{
		ActualCost: connector.Round4(actualUSD),
		Cost:       connector.Round4(cost),
		Requests:   requests,
		SampledAt:  time.Now(),
		SourceURL:  site + "/log",
	}, nil
}

// CollectUsageRecordsForRange 实现 connector.UsageRecordCollector：
// 分页拉取 /api/log/self?type=2 消费明细，写入本地 channel_usage_records 缓存供日结与实扣倍率核验复用。
func (c *Client) CollectUsageRecordsForRange(
	ctx context.Context,
	ch *connector.Channel,
	session *connector.AuthSession,
	start, end time.Time,
	onPage func([]connector.UsageRecord) error,
) error {
	if !end.After(start) {
		return errors.New("invalid usage record range")
	}
	if isNewAPIKeyOnly(session) {
		return fmt.Errorf("newapi key-only 模式不支持消费明细分页采集 (%w)", connector.ErrUnsupported)
	}
	site := strings.TrimRight(ch.SiteURL, "/")
	quotaPerUnit, price := c.fetchNewAPIStatusPricing(ctx, site)
	multiplier := newAPIRechargeMultiplier(ch, price)
	costFactor := connector.RechargeCostFactor(multiplier, ch.RechargeMultiplierMode)

	const pageSize = 100
	const maxPages = 100
	seen := map[int64]bool{}
	for page := 1; page <= maxPages; page++ {
		params := url.Values{}
		params.Set("p", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(pageSize))
		params.Set("size", strconv.Itoa(pageSize))
		params.Set("type", "2")
		params.Set("start_timestamp", strconv.FormatInt(start.Unix(), 10))
		params.Set("end_timestamp", strconv.FormatInt(end.Unix(), 10))
		body, err := c.getJSON(ctx, site+"/api/log/self?"+params.Encode(), session)
		if err != nil {
			return fmt.Errorf("newapi usage records page %d: %w", page, err)
		}
		rows, total, err := decodeNewAPILogItems(body)
		if err != nil {
			return fmt.Errorf("newapi usage records decode page %d: %w", page, err)
		}
		if len(rows) == 0 {
			break
		}
		batch := make([]connector.UsageRecord, 0, len(rows))
		newCount := 0
		for _, row := range rows {
			if row.ID <= 0 || seen[row.ID] {
				continue
			}
			seen[row.ID] = true
			newCount++
			if row.Quota <= 0 || row.CreatedAt <= 0 {
				continue
			}
			ts := time.Unix(row.CreatedAt, 0)
			if ts.Before(start) || !ts.Before(end) {
				continue
			}
			actualUSD := row.Quota / quotaPerUnit
			batch = append(batch, connector.UsageRecord{
				UpstreamID: row.ID, RequestID: row.RequestID, Model: row.Model,
				APIKeyID:   row.TokenID,
				ActualCost: actualUSD,
				Cost:       actualUSD * costFactor,
				CreatedAt:  ts,
			})
		}
		if len(batch) > 0 && onPage != nil {
			if err := onPage(batch); err != nil {
				return err
			}
		}
		if newCount == 0 || len(rows) < pageSize || (total > 0 && int64(len(seen)) >= total) {
			break
		}
	}
	return nil
}

type newAPILogRow struct {
	RequestID string  `json:"request_id"`
	Model     string  `json:"model_name"`
	ID        int64   `json:"id"`
	Quota     float64 `json:"quota"`
	CreatedAt int64   `json:"created_at"`
	TokenID   int64   `json:"token_id"`
}

func decodeNewAPILogItems(body []byte) ([]newAPILogRow, int64, error) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "null" {
		return nil, 0, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var rows []newAPILogRow
		if err := json.Unmarshal(body, &rows); err != nil {
			return nil, 0, err
		}
		return rows, int64(len(rows)), nil
	}
	var page struct {
		Items []newAPILogRow `json:"items"`
		Total int64          `json:"total"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, 0, err
	}
	return page.Items, page.Total, nil
}

func (c *Client) fetchNewAPIStatusPricing(ctx context.Context, site string) (quotaPerUnit float64, price float64) {
	quotaPerUnit = 500000
	body, err := c.getJSON(ctx, site+"/api/status", nil)
	if err != nil {
		return quotaPerUnit, 0
	}
	var status struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Price        float64 `json:"price"`
	}
	if err := json.Unmarshal(body, &status); err == nil {
		if status.QuotaPerUnit > 0 {
			quotaPerUnit = status.QuotaPerUnit
		}
		price = status.Price
	}
	return quotaPerUnit, price
}
func (c *Client) fetchNewAPIKeyUsageUSD(ctx context.Context, site string, session *connector.AuthSession, start, end time.Time) (float64, error) {
	u := site + "/v1/dashboard/billing/usage?start_date=" + start.Format("2006-01-02") + "&end_date=" + end.Format("2006-01-02")
	body, err := c.getRaw(ctx, u, session)
	if err != nil {
		return 0, fmt.Errorf("newapi billing usage: %w", err)
	}
	var payload struct {
		TotalUsage float64 `json:"total_usage"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return 0, fmt.Errorf("newapi billing usage decode: %w", err)
	}
	// NewAPI OpenAI-compatible billing usage returns total_usage in US cents.
	return connector.Round4(payload.TotalUsage / 100.0), nil
}
