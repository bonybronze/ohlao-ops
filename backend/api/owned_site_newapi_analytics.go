package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/newapiadmin"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type ownedSiteNewAPIAnalysisResponse struct {
	GeneratedAt   time.Time                      `json:"generated_at"`
	SiteID        uint                           `json:"site_id"`
	SiteName      string                         `json:"site_name"`
	SourceMode    string                         `json:"source_mode"`
	Version       string                         `json:"version,omitempty"`
	RangeKey      string                         `json:"range_key"`
	RangeLabel    string                         `json:"range_label"`
	StartDate     string                         `json:"start_date"`
	EndDate       string                         `json:"end_date"`
	Sampled       bool                           `json:"sampled"`
	CostBasisNote string                         `json:"cost_basis_note"`
	Summary       ownedSiteNewAPIAnalysisSummary `json:"summary"`
	Daily         []ownedSiteNewAPIDailyRow      `json:"daily"`
	Channels      []ownedSiteNewAPIChannelProfit `json:"channels"`
}

type ownedSiteNewAPIAnalysisSummary struct {
	CustomerRevenue         float64 `json:"customer_revenue"`
	InternalUsage           float64 `json:"internal_usage"`
	TotalUsage              float64 `json:"total_usage"`
	UpstreamCost            float64 `json:"upstream_cost"`
	ExternalCost            float64 `json:"external_cost"`
	ChannelMargin           float64 `json:"channel_margin"`
	OperatingProfit         float64 `json:"operating_profit"`
	MarginRate              float64 `json:"margin_rate"`
	Requests                int64   `json:"requests"`
	Errors                  int64   `json:"errors"`
	ActiveDays              int     `json:"active_days"`
	TopupInflow             float64 `json:"topup_inflow"`
	UpstreamRechargeOutflow float64 `json:"upstream_recharge_outflow"`
	NetCashflow             float64 `json:"net_cashflow"`
}

type ownedSiteNewAPIDailyRow struct {
	Date            string  `json:"date"`
	CustomerRevenue float64 `json:"customer_revenue"`
	InternalUsage   float64 `json:"internal_usage"`
	TotalUsage      float64 `json:"total_usage"`
	UpstreamCost    float64 `json:"upstream_cost"`
	ExternalCost    float64 `json:"external_cost"`
	ChannelMargin   float64 `json:"channel_margin"`
	OperatingProfit float64 `json:"operating_profit"`
	MarginRate      float64 `json:"margin_rate"`
	Requests        int64   `json:"requests"`
	Errors          int64   `json:"errors"`
	TopupInflow     float64 `json:"topup_inflow"`
}

type ownedSiteNewAPIChannelProfit struct {
	ChannelID             int64   `json:"channel_id"`
	ChannelName           string  `json:"channel_name"`
	Group                 string  `json:"group"`
	Status                int64   `json:"status"`
	Balance               float64 `json:"balance"`
	Requests              int64   `json:"requests"`
	Errors                int64   `json:"errors"`
	CustomerRevenue       float64 `json:"customer_revenue"`
	InternalUsage         float64 `json:"internal_usage"`
	TotalUsage            float64 `json:"total_usage"`
	UpstreamCost          float64 `json:"upstream_cost"`
	ChannelMargin         float64 `json:"channel_margin"`
	MarginRate            float64 `json:"margin_rate"`
	MatchedOPSChannelID   uint    `json:"matched_ops_channel_id,omitempty"`
	MatchedOPSChannelName string  `json:"matched_ops_channel_name,omitempty"`
	CostBasis             string  `json:"cost_basis"`
}

type ownedSiteNewAPIStatusResponse struct {
	GeneratedAt    time.Time                      `json:"generated_at"`
	SiteID         uint                           `json:"site_id"`
	SiteName       string                         `json:"site_name"`
	SourceMode     string                         `json:"source_mode"`
	Version        string                         `json:"version,omitempty"`
	WindowKey      string                         `json:"window_key"`
	WindowLabel    string                         `json:"window_label"`
	BucketSeconds  int64                          `json:"bucket_seconds"`
	Summary        ownedSiteNewAPIStatusSummary   `json:"summary"`
	OfficialStatus []OHLaoOfficialProviderStatus  `json:"official_status"`
	Channels       []ownedSiteNewAPIStatusChannel `json:"channels"`
}

type ownedSiteNewAPIStatusSummary struct {
	TotalChannels    int     `json:"total_channels"`
	EnabledChannels  int     `json:"enabled_channels"`
	HealthyChannels  int     `json:"healthy_channels"`
	DegradedChannels int     `json:"degraded_channels"`
	DownChannels     int     `json:"down_channels"`
	Requests         int64   `json:"requests"`
	Errors           int64   `json:"errors"`
	SuccessRate      float64 `json:"success_rate"`
	AvgLatencyMS     float64 `json:"avg_latency_ms"`
	AvgTPS           float64 `json:"avg_tps"`
}

type ownedSiteNewAPIStatusChannel struct {
	ID           int64                         `json:"id"`
	Name         string                        `json:"name"`
	Group        string                        `json:"group"`
	Status       int64                         `json:"status"`
	Health       string                        `json:"health"`
	Balance      float64                       `json:"balance"`
	ModelsCount  int                           `json:"models_count"`
	ResponseTime int64                         `json:"response_time"`
	Requests     int64                         `json:"requests"`
	Errors       int64                         `json:"errors"`
	SuccessRate  float64                       `json:"success_rate"`
	AvgLatencyMS float64                       `json:"avg_latency_ms"`
	AvgTPS       float64                       `json:"avg_tps"`
	Buckets      []ownedSiteNewAPIStatusBucket `json:"buckets"`
}

type ownedSiteNewAPIStatusBucket struct {
	StartUnix    int64   `json:"start_unix"`
	Requests     int64   `json:"requests"`
	Errors       int64   `json:"errors"`
	AvgLatencyMS float64 `json:"avg_latency_ms"`
	AvgTPS       float64 `json:"avg_tps"`
	Status       string  `json:"status"`
}

type newAPIAnalyticsDateRange struct {
	Key        string
	Label      string
	StartDate  string
	EndDate    string
	StartTime  time.Time
	EndTime    time.Time
	DateLabels []string
}

func resolveNewAPIAnalyticsRange(c *gin.Context, now time.Time) (newAPIAnalyticsDateRange, error) {
	loc := ohlaoBillingLocation()
	localNow := now.In(loc)
	todayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
	rangeKey := strings.ToLower(strings.TrimSpace(c.Query("range")))
	if rangeKey == "" {
		rangeKey = "today"
	}

	var startTime, endTime time.Time
	var label string
	switch rangeKey {
	case "today":
		startTime = todayStart
		endTime = todayStart.AddDate(0, 0, 1)
		label = "今日实时"
	case "7d":
		startTime = todayStart.AddDate(0, 0, -6)
		endTime = todayStart.AddDate(0, 0, 1)
		label = "近 7 天"
	case "30d":
		startTime = todayStart.AddDate(0, 0, -29)
		endTime = todayStart.AddDate(0, 0, 1)
		label = "近 30 天"
	case "month":
		startTime = time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, loc)
		endTime = todayStart.AddDate(0, 0, 1)
		label = "本月"
	case "last_month":
		firstThisMonth := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, loc)
		startTime = firstThisMonth.AddDate(0, -1, 0)
		endTime = firstThisMonth
		label = "上月"
	case "custom":
		startStr := strings.TrimSpace(c.Query("start"))
		endStr := strings.TrimSpace(c.Query("end"))
		if startStr == "" || endStr == "" {
			return newAPIAnalyticsDateRange{}, errors.New("custom range requires start and end (YYYY-MM-DD)")
		}
		s, err1 := time.ParseInLocation("2006-01-02", startStr, loc)
		e, err2 := time.ParseInLocation("2006-01-02", endStr, loc)
		if err1 != nil || err2 != nil {
			return newAPIAnalyticsDateRange{}, errors.New("invalid start/end date format, expected YYYY-MM-DD")
		}
		if e.Before(s) {
			return newAPIAnalyticsDateRange{}, errors.New("end date must not be before start date")
		}
		if e.Sub(s) > 93*24*time.Hour {
			return newAPIAnalyticsDateRange{}, errors.New("date range cannot exceed 93 days")
		}
		startTime = s
		endTime = e.AddDate(0, 0, 1)
		label = fmt.Sprintf("%s ~ %s", startStr, endStr)
	default:
		return newAPIAnalyticsDateRange{}, fmt.Errorf("unsupported range %q", rangeKey)
	}

	dates := make([]string, 0, 32)
	for cur := startTime; cur.Before(endTime); cur = cur.AddDate(0, 0, 1) {
		dates = append(dates, cur.Format("2006-01-02"))
	}
	endDateStr := startTime.Format("2006-01-02")
	if len(dates) > 0 {
		endDateStr = dates[len(dates)-1]
	}
	return newAPIAnalyticsDateRange{
		Key:        rangeKey,
		Label:      label,
		StartDate:  startTime.Format("2006-01-02"),
		EndDate:    endDateStr,
		StartTime:  startTime,
		EndTime:    endTime,
		DateLabels: dates,
	}, nil
}

type rawNewAPIUsageDayChan struct {
	Date             string
	ChannelID        int64
	ChannelName      string
	CustomerRequests int64
	CustomerQuota    int64
	InternalQuota    int64
	Requests         int64
	Errors           int64
}

type rawNewAPIAnalysisData struct {
	SourceMode   string
	Version      string
	QuotaPerUnit float64
	Sampled      bool
	Channels     []ownedSiteNewAPIChannel
	Rows         []rawNewAPIUsageDayChan
	TopupByDate  map[string]int64
}

func getOwnedSiteNewAPIAnalysis(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	site, err := d.OwnedSites.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if !activeNewAPISite(site) {
		fail(c, http.StatusBadRequest, errors.New("selected site is not a NewAPI instance"))
		return
	}
	dr, err := resolveNewAPIAnalyticsRange(c, time.Now())
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()

	var raw rawNewAPIAnalysisData
	if cred.HasDB() {
		db, dbErr := openNewAPIInstanceDBForDSN(ctx, cred.DSN)
		if dbErr == nil {
			raw, err = loadNewAPIAnalysisDataFromDB(ctx, db, dr)
		} else {
			err = dbErr
		}
		if err == nil && cred.HasAPI() {
			raw.SourceMode = "hybrid"
		}
		if err != nil && cred.HasAPI() {
			client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(20*time.Second))
			raw, err = client.loadAnalysisData(ctx, dr)
		}
	} else {
		client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(20*time.Second))
		raw, err = client.loadAnalysisData(ctx, dr)
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}

	resp := buildOwnedSiteNewAPIAnalysis(ctx, d, site, dr, raw)
	c.JSON(http.StatusOK, gin.H{"data": resp})
}

func (c *newAPIAdminClient) fetchAdminUserSet(ctx context.Context) (map[int64]bool, map[string]bool, error) {
	adminIDs, adminNames := map[int64]bool{}, map[string]bool{}
	type rawUser struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Role     *int64 `json:"role"`
	}
	seen := map[int64]bool{}
	for page := 1; page <= 100; page++ {
		_, env, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/user/?p=%d&page_size=100", page), nil, true)
		if err != nil {
			return adminIDs, adminNames, err
		}
		var p struct {
			Items []rawUser `json:"items"`
			Total int       `json:"total"`
		}
		if strings.HasPrefix(strings.TrimSpace(string(env.Data)), "[") {
			err = json.Unmarshal(env.Data, &p.Items)
		} else {
			err = json.Unmarshal(env.Data, &p)
		}
		if err != nil || p.Items == nil {
			return adminIDs, adminNames, errors.New("用户角色数据不完整")
		}
		before := len(seen)
		for _, u := range p.Items {
			if u.ID > 0 {
				seen[u.ID] = true
			}
			if u.Role == nil || (u.ID <= 0 && strings.TrimSpace(u.Username) == "") {
				return adminIDs, adminNames, errors.New("用户角色数据不完整")
			}
			if *u.Role < 100 {
				continue
			}
			if u.ID > 0 {
				adminIDs[u.ID] = true
			}
			if name := strings.ToLower(strings.TrimSpace(u.Username)); name != "" {
				adminNames[name] = true
			}
		}
		if (p.Total > 0 && len(seen) >= p.Total) || (p.Total == 0 && len(p.Items) < 100) {
			return adminIDs, adminNames, nil
		}
		if len(seen) == before {
			break
		}
	}
	return adminIDs, adminNames, errors.New("无法完整核实管理员角色")
}

func (c *newAPIAdminClient) fetchLogsPaged(ctx context.Context, logType int, startUnix, endUnix int64, maxPages int) ([]newAPIAdminLogRow, int64, bool, error) {
	const pageSize = 100
	seen := make(map[int64]bool)
	out := make([]newAPIAdminLogRow, 0, pageSize)
	var reportedTotal int64
	sampled := false

	for page := 1; page <= maxPages; page++ {
		params := url.Values{}
		params.Set("p", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(pageSize))
		params.Set("size", strconv.Itoa(pageSize))
		params.Set("type", strconv.Itoa(logType))
		if startUnix > 0 {
			params.Set("start_timestamp", strconv.FormatInt(startUnix, 10))
		}
		if endUnix > 0 {
			params.Set("end_timestamp", strconv.FormatInt(endUnix, 10))
		}
		_, env, err := c.doJSON(ctx, http.MethodGet, "/api/log/?"+params.Encode(), nil, true)
		if err != nil {
			if page == 1 {
				return nil, 0, false, err
			}
			sampled = true
			break
		}
		var rows []newAPIAdminLogRow
		trimmed := strings.TrimSpace(string(env.Data))
		if strings.HasPrefix(trimmed, "[") {
			if err := json.Unmarshal(env.Data, &rows); err != nil {
				return nil, 0, false, err
			}
		} else {
			var paged struct {
				Items []newAPIAdminLogRow `json:"items"`
				Total int64               `json:"total"`
			}
			if err := json.Unmarshal(env.Data, &paged); err != nil {
				return nil, 0, false, err
			}
			rows = paged.Items
			if rows == nil {
				return nil, 0, true, errors.New("NewAPI 日志缺少明细")
			}
			if paged.Total > reportedTotal {
				reportedTotal = paged.Total
			}
		}
		if len(rows) == 0 {
			break
		}
		newCount := 0
		for _, r := range rows {
			if r.ID > 0 {
				if seen[r.ID] {
					continue
				}
				seen[r.ID] = true
			}
			newCount++
			out = append(out, r)
		}
		if newCount == 0 {
			sampled = true
			break
		}
		if reportedTotal == 0 && len(rows) < pageSize {
			break
		}
		if reportedTotal > 0 && int64(len(out)) >= reportedTotal {
			break
		}
		if page == maxPages {
			sampled = true
		}
	}
	if reportedTotal == 0 {
		reportedTotal = int64(len(out))
	}
	return out, reportedTotal, sampled, nil
}

func (c *newAPIAdminClient) loadAnalysisData(ctx context.Context, dr newAPIAnalyticsDateRange) (rawNewAPIAnalysisData, error) {
	quotaPerUnit, version, knownUnit := c.statusUnit(ctx)
	channels, err := c.listChannels(ctx, quotaPerUnit)
	if err != nil {
		return rawNewAPIAnalysisData{}, err
	}
	adminIDs, adminNames, adminErr := c.fetchAdminUserSet(ctx)
	loc := ohlaoBillingLocation()
	startUnix := dr.StartTime.Unix()
	endUnix := dr.EndTime.Unix()

	consumeRows, totalConsume, sampledConsume, consumeErr := c.fetchLogsPaged(ctx, 2, startUnix, endUnix, 12)
	errorRows, _, _, _ := c.fetchLogsPaged(ctx, 5, startUnix, endUnix, 5)
	topupRows, _, _, _ := c.fetchLogsPaged(ctx, 1, startUnix, endUnix, 5)

	type key struct {
		date string
		chID int64
		name string
	}
	agg := make(map[key]*rawNewAPIUsageDayChan)
	getBucket := func(date string, chID int64, name string) *rawNewAPIUsageDayChan {
		trimmed := strings.TrimSpace(name)
		k := key{date: date, chID: chID, name: trimmed}
		if chID > 0 {
			k.name = ""
		}
		cur, ok := agg[k]
		if !ok {
			cur = &rawNewAPIUsageDayChan{
				Date:        date,
				ChannelID:   chID,
				ChannelName: trimmed,
			}
			agg[k] = cur
		} else if cur.ChannelName == "" && trimmed != "" {
			cur.ChannelName = trimmed
		}
		return cur
	}

	for _, r := range consumeRows {
		if r.CreatedAt < startUnix || r.CreatedAt >= endUnix {
			continue
		}
		day := time.Unix(r.CreatedAt, 0).In(loc).Format("2006-01-02")
		b := getBucket(day, r.ChannelID, r.ChannelName)
		b.Requests++
		isAdmin := (r.UserID > 0 && adminIDs[r.UserID]) || adminNames[strings.ToLower(strings.TrimSpace(r.Username))]
		if isAdmin {
			b.InternalQuota += r.Quota
		} else {
			b.CustomerRequests++
			b.CustomerQuota += r.Quota
		}
	}
	for _, r := range errorRows {
		if r.CreatedAt < startUnix || r.CreatedAt >= endUnix {
			continue
		}
		day := time.Unix(r.CreatedAt, 0).In(loc).Format("2006-01-02")
		b := getBucket(day, r.ChannelID, r.ChannelName)
		b.Errors++
	}

	topupByDate := make(map[string]int64)
	for _, r := range topupRows {
		if r.CreatedAt < startUnix || r.CreatedAt >= endUnix {
			continue
		}
		day := time.Unix(r.CreatedAt, 0).In(loc).Format("2006-01-02")
		if r.Quota > 0 {
			topupByDate[day] += r.Quota
		}
	}

	// If consume logs were truncated (>1200 rows) and date span <= 31 days, scale daily totals with authoritative /api/log/stat.
	if sampledConsume && len(dr.DateLabels) <= 31 {
		sampledDayQuota := make(map[string]int64)
		for _, row := range agg {
			sampledDayQuota[row.Date] += row.CustomerQuota + row.InternalQuota
		}
		for _, day := range dr.DateLabels {
			t, pErr := time.ParseInLocation("2006-01-02", day, loc)
			if pErr != nil {
				continue
			}
			statQ := c.fetchLogStatQuota(ctx, t.Unix(), t.AddDate(0, 0, 1).Unix())
			if statQ > sampledDayQuota[day] {
				diff := statQ - sampledDayQuota[day]
				b := getBucket(day, 0, "未细分抽样差额")
				b.CustomerQuota += diff
			}
		}
	}

	rows := make([]rawNewAPIUsageDayChan, 0, len(agg))
	for _, v := range agg {
		rows = append(rows, *v)
	}
	return rawNewAPIAnalysisData{
		SourceMode:   "api",
		Version:      version,
		QuotaPerUnit: quotaPerUnit,
		Sampled:      !knownUnit || sampledConsume || totalConsume > int64(len(consumeRows)) || adminErr != nil || consumeErr != nil,
		Channels:     channels,
		Rows:         rows,
		TopupByDate:  topupByDate,
	}, nil
}

func loadNewAPIAnalysisDataFromDB(ctx context.Context, db *sql.DB, dr newAPIAnalyticsDateRange) (rawNewAPIAnalysisData, error) {
	keyCol := newapiadmin.QuoteIdent(db, "key")
	grpCol := newapiadmin.QuoteIdent(db, "group")
	p1, p2 := newapiadmin.Placeholder(db, 1), newapiadmin.Placeholder(db, 2)
	dayExprL := newapiadmin.DayKeyExpr(db, "l.created_at")
	dayExpr := newapiadmin.DayKeyExpr(db, "created_at")

	quotaPerUnit := newAPIQuotaPerUnit
	var rawUnit string
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`select coalesce(value, '') from options where %s = 'QuotaPerUnit' limit 1`, keyCol)).Scan(&rawUnit); err == nil {
		if parsed, parseErr := strconv.ParseFloat(strings.TrimSpace(rawUnit), 64); parseErr == nil && parsed > 0 {
			quotaPerUnit = parsed
		} else {
			return rawNewAPIAnalysisData{}, errors.New("NewAPI 额度换算参数无效")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return rawNewAPIAnalysisData{}, errors.New("无法读取 NewAPI 额度换算参数")
	}

	channels := make([]ownedSiteNewAPIChannel, 0, 32)
	chRows, err := db.QueryContext(ctx, fmt.Sprintf(`
		select id, coalesce(name, ''), coalesce(type, 0), coalesce(%s, ''), coalesce(status, 0),
		       coalesce(priority, 0), coalesce(weight, 0), coalesce(balance, 0), coalesce(used_quota, 0),
		       coalesce(response_time, 0), coalesce(test_time, 0), coalesce(models, ''), coalesce(base_url, '')
		from channels
		order by case when coalesce(status, 0) = 1 then 0 else 1 end asc, coalesce(priority, 0) desc, id asc
	`, grpCol))
	if err != nil {
		return rawNewAPIAnalysisData{}, err
	}
	for chRows.Next() {
		var item ownedSiteNewAPIChannel
		var usedQ int64
		if scanErr := chRows.Scan(
			&item.ID, &item.Name, &item.Type, &item.Group, &item.Status,
			&item.Priority, &item.Weight, &item.Balance, &usedQ,
			&item.ResponseTime, &item.TestTime, &item.Models, &item.BaseURL,
		); scanErr != nil {
			chRows.Close()
			return rawNewAPIAnalysisData{}, scanErr
		}
		item.UsedQuota = quotaToCurrencyWithUnit(usedQ, quotaPerUnit)
		channels = append(channels, item)
	}
	if err := chRows.Err(); err != nil {
		return rawNewAPIAnalysisData{}, err
	}
	if err := chRows.Close(); err != nil {
		return rawNewAPIAnalysisData{}, err
	}

	startUnix := dr.StartTime.Unix()
	endUnix := dr.EndTime.Unix()

	rows := make([]rawNewAPIUsageDayChan, 0, 64)
	logRows, err := db.QueryContext(ctx, fmt.Sprintf(`
		select
			%s as day_key,
			coalesce(l.channel_id, 0) as channel_id,
			max(coalesce(l.channel_name, '')) as channel_name,
			coalesce(sum(case when l.type = 2 and coalesce(u.role, 1) < 100 then l.quota else 0 end), 0) as customer_quota,
			coalesce(sum(case when l.type = 2 and coalesce(u.role, 1) >= 100 then l.quota else 0 end), 0) as internal_quota,
			coalesce(sum(case when l.type = 2 and coalesce(u.role, 1) < 100 then 1 else 0 end), 0) as customer_reqs,
			coalesce(sum(case when l.type = 2 then 1 else 0 end), 0) as reqs,
			coalesce(sum(case when l.type = 5 then 1 else 0 end), 0) as errs
		from logs l
		left join users u on u.id = l.user_id
		where l.created_at >= %s and l.created_at < %s and l.type in (2, 5)
		group by 1, 2
	`, dayExprL, p1, p2), startUnix, endUnix)
	if err != nil {
		return rawNewAPIAnalysisData{}, err
	}
	for logRows.Next() {
		var r rawNewAPIUsageDayChan
		if scanErr := logRows.Scan(&r.Date, &r.ChannelID, &r.ChannelName, &r.CustomerQuota, &r.InternalQuota, &r.CustomerRequests, &r.Requests, &r.Errors); scanErr != nil {
			logRows.Close()
			return rawNewAPIAnalysisData{}, scanErr
		}
		rows = append(rows, r)
	}
	if err := logRows.Err(); err != nil {
		return rawNewAPIAnalysisData{}, err
	}
	if err := logRows.Close(); err != nil {
		return rawNewAPIAnalysisData{}, err
	}

	topupByDate := make(map[string]int64)
	topRows, topErr := db.QueryContext(ctx, fmt.Sprintf(`
		select
			%s as day_key,
			coalesce(sum(quota), 0)
		from logs
		where created_at >= %s and created_at < %s and type = 1 and quota > 0
		group by 1
	`, dayExpr, p1, p2), startUnix, endUnix)
	if topErr != nil {
		return rawNewAPIAnalysisData{}, topErr
	}
	for topRows.Next() {
		var day string
		var q int64
		if scanErr := topRows.Scan(&day, &q); scanErr != nil {
			_ = topRows.Close()
			return rawNewAPIAnalysisData{}, scanErr
		}
		topupByDate[day] = q
	}
	if err := topRows.Err(); err != nil {
		_ = topRows.Close()
		return rawNewAPIAnalysisData{}, err
	}
	if err := topRows.Close(); err != nil {
		return rawNewAPIAnalysisData{}, err
	}

	return rawNewAPIAnalysisData{
		SourceMode:   "db",
		QuotaPerUnit: quotaPerUnit,
		Sampled:      false,
		Channels:     channels,
		Rows:         rows,
		TopupByDate:  topupByDate,
	}, nil
}

func buildOwnedSiteNewAPIAnalysis(
	ctx context.Context,
	d *Deps,
	site *storage.OwnedSite,
	dr newAPIAnalyticsDateRange,
	raw rawNewAPIAnalysisData,
) ownedSiteNewAPIAnalysisResponse {
	// Global outflows and channel-day costs cannot be posted to each site.
	shared := effectiveSub2APIDSN() != ""
	if d != nil && d.OwnedSites != nil {
		sites, err := d.OwnedSites.List()
		shared = shared || err != nil || len(billingInstances(sites)) > 1
	}
	// Load OPS upstream channels, daily costs, external costs, and recharge outflows for cost matching.
	opsChannels := []storage.Channel{}
	if d != nil && d.Channels != nil {
		if list, err := d.Channels.ForInstance(ownedInstanceID(site.ID)).List(); err == nil {
			opsChannels = list
		}
	}
	opsByHost := make(map[string]storage.Channel, len(opsChannels))
	opsByName := make(map[string]storage.Channel, len(opsChannels))
	opsFactorByID := make(map[uint]float64, len(opsChannels))
	for _, ch := range opsChannels {
		factor := effectiveChannelDiscountRate(ch.DiscountRate)
		opsFactorByID[ch.ID] = factor
		if h := normalizeOHLaoHost(extractOHLaoHost(ch.SiteURL)); h != "" {
			if _, exists := opsByHost[h]; !exists {
				opsByHost[h] = ch
			}
		}
		if n := strings.ToLower(strings.TrimSpace(ch.Name)); n != "" {
			opsByName[n] = ch
		}
	}

	dailyCostByOpsChanDate := make(map[uint]map[string]float64)
	externalCostByDate := make(map[string]float64)
	var upstreamRechargeOutflow float64

	if !shared && d != nil && d.DB != nil {
		var costRows []storage.ChannelCostDaily
		rows := storage.InstanceRows(d.DB.WithContext(ctx), ownedInstanceID(site.ID))
		if err := rows.
			Where("cost_date >= ? AND cost_date <= ?", dr.StartDate, dr.EndDate).
			Find(&costRows).Error; err == nil {
			for _, cr := range costRows {
				if dailyCostByOpsChanDate[cr.ChannelID] == nil {
					dailyCostByOpsChanDate[cr.ChannelID] = make(map[string]float64)
				}
				factor := opsFactorByID[cr.ChannelID]
				if factor <= 0 {
					factor = 1
				}
				dailyCostByOpsChanDate[cr.ChannelID][cr.CostDate] += cr.Cost * factor
			}
		}

		var extRows []storage.OHLaoBusinessExternalCost
		if err := d.DB.WithContext(ctx).
			Where("cost_date >= ? AND cost_date <= ?", dr.StartDate, dr.EndDate).
			Find(&extRows).Error; err == nil {
			for _, er := range extRows {
				externalCostByDate[er.CostDate] += er.Amount
			}
		}

		var rechargeSnaps []storage.ChannelRechargeSnapshot
		if err := rows.
			Where("sampled_at >= ? AND sampled_at < ? AND delta_amount > 0", dr.StartTime, dr.EndTime).
			Find(&rechargeSnaps).Error; err == nil {
			for _, rs := range rechargeSnaps {
				factor := opsFactorByID[rs.ChannelID]
				if factor <= 0 {
					factor = 1
				}
				upstreamRechargeOutflow += rs.DeltaAmount * factor
			}
		}
	}

	// Map NewAPI channel metadata and link to OPS upstream channel if matched.
	chanMeta := make(map[int64]ownedSiteNewAPIChannel, len(raw.Channels))
	matchedOpsByNewAPIChan := make(map[int64]*storage.Channel, len(raw.Channels))
	for _, ch := range raw.Channels {
		chanMeta[ch.ID] = ch
		if h := normalizeOHLaoHost(extractOHLaoHost(ch.BaseURL)); h != "" {
			if matched, ok := opsByHost[h]; ok {
				cp := matched
				matchedOpsByNewAPIChan[ch.ID] = &cp
				continue
			}
		}
		if n := strings.ToLower(strings.TrimSpace(ch.Name)); n != "" {
			if matched, ok := opsByName[n]; ok {
				cp := matched
				matchedOpsByNewAPIChan[ch.ID] = &cp
			}
		}
	}

	// Build daily & per-channel rollups.
	dailyMap := make(map[string]*ownedSiteNewAPIDailyRow, len(dr.DateLabels))
	for _, day := range dr.DateLabels {
		ext := roundNewAPICurrency(externalCostByDate[day])
		topup := quotaToCurrencyWithUnit(raw.TopupByDate[day], raw.QuotaPerUnit)
		dailyMap[day] = &ownedSiteNewAPIDailyRow{
			Date:         day,
			ExternalCost: ext,
			TopupInflow:  topup,
		}
	}

	chanProfitMap := make(map[int64]*ownedSiteNewAPIChannelProfit, len(raw.Channels))
	for _, ch := range raw.Channels {
		cp := &ownedSiteNewAPIChannelProfit{
			ChannelID:   ch.ID,
			ChannelName: ch.Name,
			Group:       ch.Group,
			Status:      ch.Status,
			Balance:     ch.Balance,
			CostBasis:   "按渠道标称消耗估算（可在上游渠道配置折扣率）",
		}
		if matched := matchedOpsByNewAPIChan[ch.ID]; matched != nil {
			cp.MatchedOPSChannelID = matched.ID
			cp.MatchedOPSChannelName = matched.Name
			cp.CostBasis = fmt.Sprintf("关联 OPS 上游「%s」折扣系数 %.2f×", matched.Name, opsFactorByID[matched.ID])
		}
		chanProfitMap[ch.ID] = cp
	}

	// Sort rows deterministically so proportional recorded-cost allocation across
	// multiple NewAPI channels sharing the same OPS upstream channel & date is stable.
	sortedRows := append([]rawNewAPIUsageDayChan(nil), raw.Rows...)
	sort.Slice(sortedRows, func(i, j int) bool {
		if sortedRows[i].Date != sortedRows[j].Date {
			return sortedRows[i].Date < sortedRows[j].Date
		}
		if sortedRows[i].ChannelID != sortedRows[j].ChannelID {
			return sortedRows[i].ChannelID < sortedRows[j].ChannelID
		}
		return sortedRows[i].ChannelName < sortedRows[j].ChannelName
	})

	type opsChanDateKey struct {
		opsChannelID uint
		date         string
	}
	type opsRecordedAlloc struct {
		recordedTotal   float64
		nominalTotalUSD float64
		rowCount        int
		seenRows        int
		allocatedSoFar  float64
	}
	recordedAllocByGroup := make(map[opsChanDateKey]*opsRecordedAlloc)
	for _, r := range sortedRows {
		matched := matchedOpsByNewAPIChan[r.ChannelID]
		if matched == nil {
			continue
		}
		recorded, ok := dailyCostByOpsChanDate[matched.ID][r.Date]
		if !ok || recorded <= 0 {
			continue
		}
		key := opsChanDateKey{opsChannelID: matched.ID, date: r.Date}
		alloc := recordedAllocByGroup[key]
		if alloc == nil {
			alloc = &opsRecordedAlloc{recordedTotal: roundNewAPICurrency(recorded)}
			recordedAllocByGroup[key] = alloc
		}
		custUSD := quotaToCurrencyWithUnit(r.CustomerQuota, raw.QuotaPerUnit)
		intUSD := quotaToCurrencyWithUnit(r.InternalQuota, raw.QuotaPerUnit)
		alloc.nominalTotalUSD += roundNewAPICurrency(custUSD + intUSD)
		alloc.rowCount++
	}

	anyOPSMatched := false
	for _, r := range sortedRows {
		custUSD := quotaToCurrencyWithUnit(r.CustomerQuota, raw.QuotaPerUnit)
		intUSD := quotaToCurrencyWithUnit(r.InternalQuota, raw.QuotaPerUnit)
		totUSD := roundNewAPICurrency(custUSD + intUSD)

		// Resolve upstream cost for this (date, channel).
		var upCost float64
		matched := matchedOpsByNewAPIChan[r.ChannelID]
		if matched != nil {
			anyOPSMatched = true
			key := opsChanDateKey{opsChannelID: matched.ID, date: r.Date}
			if alloc := recordedAllocByGroup[key]; alloc != nil {
				alloc.seenRows++
				if alloc.seenRows >= alloc.rowCount {
					upCost = roundNewAPICurrency(alloc.recordedTotal - alloc.allocatedSoFar)
					if upCost < 0 {
						upCost = 0
					}
				} else {
					var share float64
					if alloc.nominalTotalUSD > 0 {
						share = roundNewAPICurrency(alloc.recordedTotal * (totUSD / alloc.nominalTotalUSD))
					} else if alloc.rowCount > 0 {
						share = roundNewAPICurrency(alloc.recordedTotal / float64(alloc.rowCount))
					}
					if remaining := roundNewAPICurrency(alloc.recordedTotal - alloc.allocatedSoFar); share > remaining {
						share = remaining
					}
					if share < 0 {
						share = 0
					}
					upCost = share
				}
				alloc.allocatedSoFar = roundNewAPICurrency(alloc.allocatedSoFar + upCost)
			} else {
				factor := opsFactorByID[matched.ID]
				if factor <= 0 {
					factor = 1
				}
				upCost = roundNewAPICurrency(totUSD * factor)
			}
		} else {
			upCost = totUSD
		}

		dRow, ok := dailyMap[r.Date]
		if !ok {
			dRow = &ownedSiteNewAPIDailyRow{Date: r.Date}
			dailyMap[r.Date] = dRow
		}
		dRow.CustomerRevenue = roundNewAPICurrency(dRow.CustomerRevenue + custUSD)
		dRow.InternalUsage = roundNewAPICurrency(dRow.InternalUsage + intUSD)
		dRow.TotalUsage = roundNewAPICurrency(dRow.TotalUsage + totUSD)
		dRow.UpstreamCost = roundNewAPICurrency(dRow.UpstreamCost + upCost)
		dRow.Requests += r.Requests
		dRow.Errors += r.Errors

		if r.ChannelID > 0 {
			cp, exists := chanProfitMap[r.ChannelID]
			if !exists {
				name := r.ChannelName
				if name == "" {
					name = fmt.Sprintf("#%d", r.ChannelID)
				}
				cp = &ownedSiteNewAPIChannelProfit{
					ChannelID:   r.ChannelID,
					ChannelName: name,
					Status:      0, // Historical channel absent from the current inventory.
					CostBasis:   "按渠道标称消耗估算（可在上游渠道配置折扣率）",
				}
				chanProfitMap[r.ChannelID] = cp
			}
			cp.CustomerRevenue = roundNewAPICurrency(cp.CustomerRevenue + custUSD)
			cp.InternalUsage = roundNewAPICurrency(cp.InternalUsage + intUSD)
			cp.TotalUsage = roundNewAPICurrency(cp.TotalUsage + totUSD)
			cp.UpstreamCost = roundNewAPICurrency(cp.UpstreamCost + upCost)
			cp.Requests += r.Requests
			cp.Errors += r.Errors
		}
	}

	summary := ownedSiteNewAPIAnalysisSummary{
		UpstreamRechargeOutflow: roundNewAPICurrency(upstreamRechargeOutflow),
	}
	daily := make([]ownedSiteNewAPIDailyRow, 0, len(dr.DateLabels))
	for _, day := range dr.DateLabels {
		row := dailyMap[day]
		if row == nil {
			continue
		}
		row.ChannelMargin = roundNewAPICurrency(row.CustomerRevenue - row.UpstreamCost)
		row.OperatingProfit = roundNewAPICurrency(row.CustomerRevenue - row.UpstreamCost - row.ExternalCost)
		if row.CustomerRevenue > 0 {
			row.MarginRate = math.Round((row.OperatingProfit/row.CustomerRevenue)*10000) / 100
		}
		if row.Requests > 0 || row.TotalUsage > 0 || row.TopupInflow > 0 || row.ExternalCost > 0 {
			summary.ActiveDays++
		}
		summary.CustomerRevenue = roundNewAPICurrency(summary.CustomerRevenue + row.CustomerRevenue)
		summary.InternalUsage = roundNewAPICurrency(summary.InternalUsage + row.InternalUsage)
		summary.TotalUsage = roundNewAPICurrency(summary.TotalUsage + row.TotalUsage)
		summary.UpstreamCost = roundNewAPICurrency(summary.UpstreamCost + row.UpstreamCost)
		summary.ExternalCost = roundNewAPICurrency(summary.ExternalCost + row.ExternalCost)
		summary.Requests += row.Requests
		summary.Errors += row.Errors
		summary.TopupInflow = roundNewAPICurrency(summary.TopupInflow + row.TopupInflow)
		daily = append(daily, *row)
	}
	summary.ChannelMargin = roundNewAPICurrency(summary.CustomerRevenue - summary.UpstreamCost)
	summary.OperatingProfit = roundNewAPICurrency(summary.CustomerRevenue - summary.UpstreamCost - summary.ExternalCost)
	if summary.CustomerRevenue > 0 {
		summary.MarginRate = math.Round((summary.OperatingProfit/summary.CustomerRevenue)*10000) / 100
	}
	summary.NetCashflow = roundNewAPICurrency(summary.TopupInflow - summary.UpstreamRechargeOutflow - summary.ExternalCost)

	channelsOut := make([]ownedSiteNewAPIChannelProfit, 0, len(chanProfitMap))
	for _, cp := range chanProfitMap {
		cp.ChannelMargin = roundNewAPICurrency(cp.CustomerRevenue - cp.UpstreamCost)
		if cp.CustomerRevenue > 0 {
			cp.MarginRate = math.Round((cp.ChannelMargin/cp.CustomerRevenue)*10000) / 100
		}
		channelsOut = append(channelsOut, *cp)
	}
	sort.SliceStable(channelsOut, func(i, j int) bool {
		if channelsOut[i].TotalUsage != channelsOut[j].TotalUsage {
			return channelsOut[i].TotalUsage > channelsOut[j].TotalUsage
		}
		if channelsOut[i].Requests != channelsOut[j].Requests {
			return channelsOut[i].Requests > channelsOut[j].Requests
		}
		return channelsOut[i].ChannelID < channelsOut[j].ChannelID
	})

	costBasisNote := "收入与自用取自 NewAPI 日志，上游成本按 OPS 渠道折扣率与日成本估算。"
	if !anyOPSMatched {
		costBasisNote = "收入与自用取自 NewAPI 日志；尚未匹配到 OPS 上游渠道折扣率，当前按 NewAPI 标称消耗 1:1 估算上游成本（在「渠道列表」录入对应上游及折扣率后将自动精准折算毛利）。"
	}

	if shared {
		costBasisNote = "多主站模式下，本站成本和利润按消耗与折扣估算，未计全局外购、上游充值。"
	}
	return ownedSiteNewAPIAnalysisResponse{
		GeneratedAt:   time.Now(),
		SiteID:        site.ID,
		SiteName:      site.Name,
		SourceMode:    raw.SourceMode,
		Version:       raw.Version,
		RangeKey:      dr.Key,
		RangeLabel:    dr.Label,
		StartDate:     dr.StartDate,
		EndDate:       dr.EndDate,
		Sampled:       raw.Sampled,
		CostBasisNote: costBasisNote,
		Summary:       summary,
		Daily:         daily,
		Channels:      channelsOut,
	}
}

// ---------------- NewAPI 24-Bucket Status Monitoring Engine ----------------

func getOwnedSiteNewAPIStatus(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	site, err := d.OwnedSites.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if !activeNewAPISite(site) {
		fail(c, http.StatusBadRequest, errors.New("selected site is not a NewAPI instance"))
		return
	}
	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}

	windowKey := strings.ToLower(strings.TrimSpace(c.Query("window")))
	var windowDur time.Duration
	var windowLabel string
	switch windowKey {
	case "1h":
		windowDur = time.Hour
		windowLabel = "近 1 小时"
	case "24h":
		windowDur = 24 * time.Hour
		windowLabel = "近 24 小时"
	default:
		windowKey = "6h"
		windowDur = 6 * time.Hour
		windowLabel = "近 6 小时"
	}
	const bucketCount = 24
	now := time.Now()
	endUnix := now.Unix()
	bucketSec := int64(windowDur.Seconds()) / bucketCount
	if bucketSec < 1 {
		bucketSec = 150
	}
	startUnix := endUnix - bucketSec*bucketCount
	forceOfficial := isRuntimeForceRefresh(c)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()

	var channels []ownedSiteNewAPIChannel
	var logEvents []newAPIAdminLogRow
	sourceMode := cred.Mode
	version := ""
	loadedFromDB := false

	if cred.HasDB() {
		db, dbErr := openNewAPIInstanceDBForDSN(ctx, cred.DSN)
		if dbErr == nil {
			if snap, sErr := loadOwnedSiteNewAPISnapshot(ctx, db, site.ID, site.Name); sErr == nil {
				p1, p2 := newapiadmin.Placeholder(db, 1), newapiadmin.Placeholder(db, 2)
				qRows, qErr := db.QueryContext(ctx, fmt.Sprintf(`
					select id, coalesce(created_at, 0), coalesce(type, 0), coalesce(channel_id, 0), coalesce(channel_name, ''),
					       coalesce(model_name, ''), coalesce(use_time, 0), coalesce(completion_tokens, 0)
					from logs
					where created_at >= %s and created_at <= %s and type in (2, 5)
					order by id desc
					limit 5000
				`, p1, p2), startUnix, endUnix)
				if qErr == nil {
					var dbEvents []newAPIAdminLogRow
					for qRows.Next() {
						var ev newAPIAdminLogRow
						if scanErr := qRows.Scan(&ev.ID, &ev.CreatedAt, &ev.Type, &ev.ChannelID, &ev.ChannelName, &ev.ModelName, &ev.UseTime, &ev.CompletionTokens); scanErr != nil {
							qErr = scanErr
							break
						}
						dbEvents = append(dbEvents, ev)
					}
					if qErr == nil {
						qErr = qRows.Err()
					}
					_ = qRows.Close()
					if qErr == nil {
						channels = snap.Channels
						logEvents = dbEvents
						loadedFromDB = true
						if cred.HasAPI() {
							sourceMode = "hybrid"
						} else {
							sourceMode = "db"
						}
					} else {
						err = qErr
					}
				} else {
					err = qErr
				}
			} else {
				err = sErr
			}
		} else {
			err = dbErr
		}
	}

	if !loadedFromDB {
		if !cred.HasAPI() {
			if err == nil {
				err = errors.New("NewAPI 数据库读取失败")
			}
			fail(c, http.StatusServiceUnavailable, err)
			return
		}
		sourceMode = "api"
		client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
		quotaPerUnit, ver := client.fetchStatus(ctx)
		version = ver
		channels, err = client.listChannels(ctx, quotaPerUnit)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, err)
			return
		}
		consumeRows, _, _, _ := client.fetchLogsPaged(ctx, 2, startUnix, endUnix+1, 8)
		errorRows, _, _, _ := client.fetchLogsPaged(ctx, 5, startUnix, endUnix+1, 4)
		logEvents = make([]newAPIAdminLogRow, 0, len(consumeRows)+len(errorRows))
		for _, r := range consumeRows {
			r.Type = 2
			logEvents = append(logEvents, r)
		}
		for _, r := range errorRows {
			r.Type = 5
			logEvents = append(logEvents, r)
		}
	}

	type bucketAcc struct {
		requests   int64
		errors     int64
		latencySum int64
		latencyCnt int64
		compTokens int64
		durMSSum   int64
	}
	type chanAcc struct {
		ch      ownedSiteNewAPIChannel
		total   bucketAcc
		buckets [bucketCount]bucketAcc
	}

	byChan := make(map[int64]*chanAcc, len(channels))
	byChanName := make(map[string]*chanAcc, len(channels))
	ordered := make([]*chanAcc, 0, len(channels))
	for _, ch := range channels {
		acc := &chanAcc{ch: ch}
		byChan[ch.ID] = acc
		if n := strings.ToLower(strings.TrimSpace(ch.Name)); n != "" {
			byChanName[n] = acc
		}
		ordered = append(ordered, acc)
	}

	// Provider-level stats for Official Status Dual-Track Comparison.
	fpBundle := ohlaoTelemetryFingerprintBundle{
		ByProvider:       make(map[string]fingerprintRawAgg),
		ErrorsByProvider: make(map[string]int64),
		ByGroup:          make(map[int64]OHLaoVerificationFingerprint),
	}

	for _, ev := range logEvents {
		if ev.CreatedAt < startUnix || ev.CreatedAt > endUnix {
			continue
		}
		idx := int((ev.CreatedAt - startUnix) / bucketSec)
		if idx < 0 {
			idx = 0
		}
		if idx >= bucketCount {
			idx = bucketCount - 1
		}

		prov := normalizeOfficialProvider(ev.ModelName)
		if prov == "other" && ev.ChannelName != "" {
			prov = normalizeOfficialProvider(ev.ChannelName)
		}
		if ev.Type == 5 {
			fpBundle.ErrorsByProvider[prov]++
		} else if ev.Type == 2 {
			raw := fpBundle.ByProvider[prov]
			raw.SampleCount++
			if ev.UseTime > 0 {
				raw.DurationMsSum += ev.UseTime
				raw.OutputTokensSum += ev.CompletionTokens
			}
			fpBundle.ByProvider[prov] = raw
		}

		acc := byChan[ev.ChannelID]
		if acc == nil && ev.ChannelName != "" {
			acc = byChanName[strings.ToLower(strings.TrimSpace(ev.ChannelName))]
		}
		if acc == nil {
			continue
		}
		if ev.Type == 5 {
			acc.total.errors++
			acc.buckets[idx].errors++
		} else if ev.Type == 2 {
			acc.total.requests++
			acc.buckets[idx].requests++
			if ev.UseTime > 0 {
				acc.total.latencySum += ev.UseTime
				acc.total.latencyCnt++
				acc.buckets[idx].latencySum += ev.UseTime
				acc.buckets[idx].latencyCnt++
				if ev.CompletionTokens > 0 {
					acc.total.compTokens += ev.CompletionTokens
					acc.total.durMSSum += ev.UseTime
					acc.buckets[idx].compTokens += ev.CompletionTokens
					acc.buckets[idx].durMSSum += ev.UseTime
				}
			}
		}
	}

	summary := ownedSiteNewAPIStatusSummary{
		TotalChannels: len(ordered),
	}
	var sumLat, cntLat, sumTokens, sumDurMS int64
	outChannels := make([]ownedSiteNewAPIStatusChannel, 0, len(ordered))

	for _, acc := range ordered {
		if acc.ch.Status == 1 {
			summary.EnabledChannels++
		}
		totalOps := acc.total.requests + acc.total.errors
		successRate := 100.0
		if totalOps > 0 {
			successRate = math.Round((float64(acc.total.requests)/float64(totalOps))*1000) / 10
		}
		avgLat := 0.0
		if acc.total.latencyCnt > 0 {
			avgLat = math.Round(float64(acc.total.latencySum) / float64(acc.total.latencyCnt))
		} else if acc.ch.ResponseTime > 0 {
			avgLat = float64(acc.ch.ResponseTime)
		}
		avgTPS := 0.0
		if acc.total.durMSSum > 0 && acc.total.compTokens > 0 {
			avgTPS = math.Round((float64(acc.total.compTokens)/(float64(acc.total.durMSSum)/1000.0))*10) / 10
		}

		var health string
		switch {
		case acc.ch.Status != 1:
			health = "down"
			summary.DownChannels++
		case totalOps == 0:
			health = "idle"
			summary.HealthyChannels++
		case successRate < 80:
			health = "down"
			summary.DownChannels++
		case successRate < 95 || avgLat > 6000:
			health = "degraded"
			summary.DegradedChannels++
		default:
			health = "healthy"
			summary.HealthyChannels++
		}

		buckets := make([]ownedSiteNewAPIStatusBucket, bucketCount)
		for i := 0; i < bucketCount; i++ {
			b := acc.buckets[i]
			bOps := b.requests + b.errors
			bStatus := "idle"
			if bOps > 0 {
				bRate := float64(b.requests) / float64(bOps)
				switch {
				case bRate < 0.7:
					bStatus = "down"
				case bRate < 0.95:
					bStatus = "degraded"
				default:
					bStatus = "healthy"
				}
			}
			bLat := 0.0
			if b.latencyCnt > 0 {
				bLat = math.Round(float64(b.latencySum) / float64(b.latencyCnt))
			}
			bTPS := 0.0
			if b.durMSSum > 0 && b.compTokens > 0 {
				bTPS = math.Round((float64(b.compTokens)/(float64(b.durMSSum)/1000.0))*10) / 10
			}
			buckets[i] = ownedSiteNewAPIStatusBucket{
				StartUnix:    startUnix + int64(i)*bucketSec,
				Requests:     b.requests,
				Errors:       b.errors,
				AvgLatencyMS: bLat,
				AvgTPS:       bTPS,
				Status:       bStatus,
			}
		}

		modelsCount := 0
		if acc.ch.Models != "" {
			for _, m := range strings.Split(acc.ch.Models, ",") {
				if strings.TrimSpace(m) != "" {
					modelsCount++
				}
			}
		}

		summary.Requests += acc.total.requests
		summary.Errors += acc.total.errors
		sumLat += acc.total.latencySum
		cntLat += acc.total.latencyCnt
		sumTokens += acc.total.compTokens
		sumDurMS += acc.total.durMSSum

		outChannels = append(outChannels, ownedSiteNewAPIStatusChannel{
			ID:           acc.ch.ID,
			Name:         acc.ch.Name,
			Group:        acc.ch.Group,
			Status:       acc.ch.Status,
			Health:       health,
			Balance:      acc.ch.Balance,
			ModelsCount:  modelsCount,
			ResponseTime: acc.ch.ResponseTime,
			Requests:     acc.total.requests,
			Errors:       acc.total.errors,
			SuccessRate:  successRate,
			AvgLatencyMS: avgLat,
			AvgTPS:       avgTPS,
			Buckets:      buckets,
		})
	}

	totalAll := summary.Requests + summary.Errors
	if totalAll > 0 {
		summary.SuccessRate = math.Round((float64(summary.Requests)/float64(totalAll))*1000) / 10
	} else {
		summary.SuccessRate = 100
	}
	if cntLat > 0 {
		summary.AvgLatencyMS = math.Round(float64(sumLat) / float64(cntLat))
	}
	if sumDurMS > 0 && sumTokens > 0 {
		summary.AvgTPS = math.Round((float64(sumTokens)/(float64(sumDurMS)/1000.0))*10) / 10
	}

	officialMap := defaultOHLaoOfficialCache.Get(ctx, forceOfficial)
	officialStatus, _ := buildOfficialProviderComparisons(officialMap, fpBundle, now)

	c.JSON(http.StatusOK, gin.H{"data": ownedSiteNewAPIStatusResponse{
		GeneratedAt:    now,
		SiteID:         site.ID,
		SiteName:       site.Name,
		SourceMode:     sourceMode,
		Version:        version,
		WindowKey:      windowKey,
		WindowLabel:    windowLabel,
		BucketSeconds:  bucketSec,
		Summary:        summary,
		OfficialStatus: officialStatus,
		Channels:       outChannels,
	}})
}

func roundNewAPICurrency(v float64) float64 {
	// Preserve sub-cent usage when rolling up small charges from separate channels.
	return math.Round(v*1e9) / 1e9
}
