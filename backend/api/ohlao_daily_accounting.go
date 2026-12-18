package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type ohlaoDailyAccountingChannelDetail struct {
	ChannelID            uint       `json:"channel_id"`
	ChannelName          string     `json:"channel_name"`
	ChannelType          string     `json:"channel_type,omitempty"`
	CustomerRevenue      float64    `json:"customer_revenue"`
	AdministratorCost    float64    `json:"administrator_cost"`
	ChannelCost          float64    `json:"channel_cost"`
	ChannelMargin        float64    `json:"channel_margin"`
	Requests             int64      `json:"requests"`
	ImageRequests        int64      `json:"image_requests,omitempty"`
	Images               int64      `json:"images,omitempty"`
	CostSource           string     `json:"cost_source,omitempty"`
	CostCoverageComplete bool       `json:"cost_coverage_complete"`
	UpstreamRequests     int64      `json:"upstream_requests,omitempty"`
	UpstreamUsageURL     string     `json:"upstream_usage_url,omitempty"`
	UpstreamCollectedAt  *time.Time `json:"upstream_collected_at,omitempty"`
	CollectionError      string     `json:"collection_error,omitempty"`
}

type ohlaoDailyAccountingUpstreamStatsInput struct {
	BusinessDate string `json:"business_date"`
	ChannelIDs   []uint `json:"channel_ids"`
}

type ohlaoDailyAccountingUpstreamStatsItem struct {
	ChannelID   uint       `json:"channel_id"`
	ChannelName string     `json:"channel_name"`
	ChannelType string     `json:"channel_type"`
	Cost        float64    `json:"cost"`
	Requests    int64      `json:"requests"`
	UsageURL    string     `json:"usage_url,omitempty"`
	CollectedAt *time.Time `json:"collected_at,omitempty"`
	Success     bool       `json:"success"`
	Error       string     `json:"error,omitempty"`
}

type ohlaoDailyAccountingUpstreamStatsView struct {
	BusinessDate string                                  `json:"business_date"`
	CollectedAt  time.Time                               `json:"collected_at"`
	Succeeded    int                                     `json:"succeeded"`
	Failed       int                                     `json:"failed"`
	Items        []ohlaoDailyAccountingUpstreamStatsItem `json:"items"`
}

const (
	// Raw-account collection is an operator action. Keep it bounded so one
	// unreachable upstream cannot leave the UI waiting indefinitely.
	dailyAccountingUpstreamTimeout = 90 * time.Second
	dailyAccountingChannelTimeout  = 20 * time.Second
)

type ohlaoDailyAccountingClosureInput struct {
	BusinessDate      string                              `json:"business_date"`
	CustomerRevenue   float64                             `json:"customer_revenue"`
	ChannelCost       float64                             `json:"channel_cost"`
	ExternalCost      float64                             `json:"external_cost"`
	AdministratorCost float64                             `json:"administrator_cost"`
	ChannelDetails    []ohlaoDailyAccountingChannelDetail `json:"channel_details"`
	SourceGeneratedAt *time.Time                          `json:"source_generated_at"`
	Note              string                              `json:"note"`
	Version           uint                                `json:"version"`
}

type ohlaoDailyAccountingRawSnapshotInput struct {
	ohlaoDailyAccountingClosureInput
	VerifiedChannels int    `json:"verified_channels"`
	WarningChannels  int    `json:"warning_channels"`
	CollectionStatus string `json:"collection_status"`
	CollectionError  string `json:"collection_error"`
}

type ohlaoDailyAccountingAdoptRawInput struct {
	Version        uint      `json:"version"`
	Source         string    `json:"source"`
	CollectedAt    time.Time `json:"collected_at"`
	ConfirmPartial bool      `json:"confirm_partial"`
}

type ohlaoDailyAccountingRawSnapshotView struct {
	ID                uint                                `json:"id"`
	BusinessDate      string                              `json:"business_date"`
	CustomerRevenue   float64                             `json:"customer_revenue"`
	ChannelCost       float64                             `json:"channel_cost"`
	ExternalCost      float64                             `json:"external_cost"`
	AdministratorCost float64                             `json:"administrator_cost"`
	ChannelMargin     float64                             `json:"channel_margin"`
	OperatingProfit   float64                             `json:"operating_profit"`
	ProfitRate        *float64                            `json:"profit_rate,omitempty"`
	ChannelDetails    []ohlaoDailyAccountingChannelDetail `json:"channel_details"`
	SourceGeneratedAt *time.Time                          `json:"source_generated_at,omitempty"`
	VerifiedChannels  int                                 `json:"verified_channels"`
	WarningChannels   int                                 `json:"warning_channels"`
	CollectionStatus  string                              `json:"collection_status"`
	CollectionError   string                              `json:"collection_error,omitempty"`
	CollectedAt       time.Time                           `json:"collected_at"`
	UpdatedAt         time.Time                           `json:"updated_at"`
}

type ohlaoDailyAccountingClosureView struct {
	ID                uint                                 `json:"id"`
	BusinessDate      string                               `json:"business_date"`
	CustomerRevenue   float64                              `json:"customer_revenue"`
	ChannelCost       float64                              `json:"channel_cost"`
	ExternalCost      float64                              `json:"external_cost"`
	AdministratorCost float64                              `json:"administrator_cost"`
	ChannelMargin     float64                              `json:"channel_margin"`
	OperatingProfit   float64                              `json:"operating_profit"`
	ProfitRate        *float64                             `json:"profit_rate,omitempty"`
	ChannelDetails    []ohlaoDailyAccountingChannelDetail  `json:"channel_details"`
	SourceGeneratedAt *time.Time                           `json:"source_generated_at,omitempty"`
	Note              string                               `json:"note,omitempty"`
	Version           uint                                 `json:"version"`
	ConfirmedAt       time.Time                            `json:"confirmed_at"`
	UpdatedAt         time.Time                            `json:"updated_at"`
	RawSnapshot       *ohlaoDailyAccountingRawSnapshotView `json:"raw_snapshot,omitempty"`
	LatestRawSnapshot *ohlaoDailyAccountingRawSnapshotView `json:"latest_raw_snapshot,omitempty"`
}

type ohlaoDailyAccountingChannelSummary struct {
	ChannelID         uint     `json:"channel_id"`
	ChannelName       string   `json:"channel_name"`
	ChannelType       string   `json:"channel_type"`
	CustomerRevenue   float64  `json:"customer_revenue"`
	AdministratorCost float64  `json:"administrator_cost"`
	ChannelCost       float64  `json:"channel_cost"`
	ChannelMargin     float64  `json:"channel_margin"`
	ProfitRate        *float64 `json:"profit_rate,omitempty"`
	Requests          int64    `json:"requests"`
	Days              int64    `json:"days"`
}

type ohlaoDailyAccountingSummary struct {
	ConfirmedDays     int64    `json:"confirmed_days"`
	CustomerRevenue   float64  `json:"customer_revenue"`
	ChannelCost       float64  `json:"channel_cost"`
	ExternalCost      float64  `json:"external_cost"`
	AdministratorCost float64  `json:"administrator_cost"`
	ChannelMargin     float64  `json:"channel_margin"`
	OperatingProfit   float64  `json:"operating_profit"`
	ProfitRate        *float64 `json:"profit_rate,omitempty"`
}

type ohlaoDailyAccountingSnapshot struct {
	GeneratedAt            time.Time                             `json:"generated_at"`
	RangeKey               string                                `json:"range_key"`
	RangeLabel             string                                `json:"range_label"`
	RangeStart             string                                `json:"range_start,omitempty"`
	RangeEnd               string                                `json:"range_end,omitempty"`
	Summary                ohlaoDailyAccountingSummary           `json:"summary"`
	ChannelSummary         []ohlaoDailyAccountingChannelSummary  `json:"channel_summary"`
	PendingDates           []string                              `json:"pending_dates"`
	UnconfirmedRawAttempts []ohlaoDailyAccountingRawSnapshotView `json:"unconfirmed_raw_attempts"`
	Items                  []ohlaoDailyAccountingClosureView     `json:"items"`
}

func ohlaoListDailyAccountingClosures(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	r := historicalOHLaoAccountingRange(ohlaoBillingRangeFromQuery(c))
	ctx, cancel := contextWithRequestTimeout(c, 5*time.Second)
	defer cancel()

	query := d.DB.WithContext(ctx).Order("business_date desc")
	if r.Key != "total" {
		query = query.Where("business_date >= ? and business_date < ?", r.Start.Format("2006-01-02"), r.End.Format("2006-01-02"))
	}
	var rows []storage.OHLaoDailyAccountingClosure
	if err := query.Find(&rows).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	rawByDate := make(map[string]storage.OHLaoDailyAccountingRawSnapshot)
	rawQuery := d.DB.WithContext(ctx).Order("business_date desc")
	if r.Key != "total" {
		rawQuery = rawQuery.Where("business_date >= ? and business_date < ?", r.Start.Format("2006-01-02"), r.End.Format("2006-01-02"))
	}
	var rawRows []storage.OHLaoDailyAccountingRawSnapshot
	if err := rawQuery.Find(&rawRows).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	for _, raw := range rawRows {
		rawByDate[raw.BusinessDate] = raw
	}

	items := make([]ohlaoDailyAccountingClosureView, 0, len(rows))
	closed := make(map[string]bool, len(rows))
	summary := ohlaoDailyAccountingSummary{ConfirmedDays: int64(len(rows))}
	for _, row := range rows {
		view, err := dailyAccountingClosureView(row)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if raw, ok := rawByDate[row.BusinessDate]; ok {
			rawView, err := dailyAccountingRawSnapshotView(raw)
			if err != nil {
				fail(c, http.StatusInternalServerError, err)
				return
			}
			view.RawSnapshot = &rawView
			if latest := dailyAccountingLatestRawSnapshotView(raw); latest != nil {
				view.LatestRawSnapshot = latest
			}
		}
		items = append(items, view)
		closed[row.BusinessDate] = true
		summary.CustomerRevenue += row.CustomerRevenue
		summary.ChannelCost += row.ChannelCost
		summary.ExternalCost += row.ExternalCost
		summary.AdministratorCost += row.AdministratorCost
		summary.ChannelMargin += view.ChannelMargin
		summary.OperatingProfit += row.OperatingProfit
	}
	summary.ProfitRate = profitRate(summary.OperatingProfit, summary.CustomerRevenue)

	pendingStart, pendingEnd := r.Start, r.End
	if r.Key == "total" {
		var earliest string
		if err := d.DB.WithContext(ctx).
			Table("channel_cost_daily").
			Select("coalesce(min(cost_date), '')").
			Where("cost > ?", 0.0000001).
			Scan(&earliest).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if start, ok := parseOHLaoBillingDate(earliest, ohlaoBillingLocation()); ok {
			pendingStart = start
			pendingEnd = ohlaoBillingDayStart(time.Now().In(start.Location()))
		}
	}

	pending := make([]string, 0)
	if pendingEnd.After(pendingStart) && pendingEnd.Sub(pendingStart) <= 366*24*time.Hour {
		for date := pendingEnd.AddDate(0, 0, -1); !date.Before(pendingStart); date = date.AddDate(0, 0, -1) {
			key := date.Format("2006-01-02")
			if !closed[key] {
				pending = append(pending, key)
			}
		}
	}
	unconfirmedRawAttempts := make([]ohlaoDailyAccountingRawSnapshotView, 0)
	for _, raw := range rawRows {
		if closed[raw.BusinessDate] {
			continue
		}
		view, err := dailyAccountingRawSnapshotView(raw)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if latest := dailyAccountingLatestRawSnapshotView(raw); latest != nil {
			view = *latest
		}
		unconfirmedRawAttempts = append(unconfirmedRawAttempts, view)
	}

	includeDetails := !strings.EqualFold(strings.TrimSpace(c.Query("include_details")), "false")
	channelAgg := make(map[string]*ohlaoDailyAccountingChannelSummary)
	for i := range items {
		for _, ch := range items[i].ChannelDetails {
			key := fmt.Sprintf("%d:%s", ch.ChannelID, ch.ChannelName)
			agg := channelAgg[key]
			if agg == nil {
				agg = &ohlaoDailyAccountingChannelSummary{
					ChannelID:   ch.ChannelID,
					ChannelName: ch.ChannelName,
					ChannelType: ch.ChannelType,
				}
				channelAgg[key] = agg
			}
			agg.CustomerRevenue += ch.CustomerRevenue
			agg.AdministratorCost += ch.AdministratorCost
			agg.ChannelCost += ch.ChannelCost
			agg.ChannelMargin += ch.ChannelMargin
			agg.Requests += ch.Requests
			if ch.Requests > 0 || ch.CustomerRevenue > 0 || ch.ChannelCost > 0 {
				agg.Days++
			}
		}
		if !includeDetails {
			items[i].ChannelDetails = []ohlaoDailyAccountingChannelDetail{}
			if items[i].RawSnapshot != nil {
				items[i].RawSnapshot.ChannelDetails = []ohlaoDailyAccountingChannelDetail{}
			}
			if items[i].LatestRawSnapshot != nil {
				items[i].LatestRawSnapshot.ChannelDetails = []ohlaoDailyAccountingChannelDetail{}
			}
		}
	}
	channelSummary := make([]ohlaoDailyAccountingChannelSummary, 0, len(channelAgg))
	for _, agg := range channelAgg {
		agg.ProfitRate = profitRate(agg.ChannelMargin, agg.CustomerRevenue)
		channelSummary = append(channelSummary, *agg)
	}
	sort.SliceStable(channelSummary, func(i, j int) bool {
		if channelSummary[i].ChannelMargin != channelSummary[j].ChannelMargin {
			return channelSummary[i].ChannelMargin > channelSummary[j].ChannelMargin
		}
		if channelSummary[i].CustomerRevenue != channelSummary[j].CustomerRevenue {
			return channelSummary[i].CustomerRevenue > channelSummary[j].CustomerRevenue
		}
		return channelSummary[i].ChannelName < channelSummary[j].ChannelName
	})

	rangeStart, rangeEnd := "", ""
	if r.Key != "total" {
		rangeStart = r.Start.Format("2006-01-02")
		if r.End.After(r.Start) {
			rangeEnd = r.End.AddDate(0, 0, -1).Format("2006-01-02")
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": ohlaoDailyAccountingSnapshot{
		GeneratedAt: time.Now(), RangeKey: r.Key, RangeLabel: r.Label,
		RangeStart: rangeStart, RangeEnd: rangeEnd, Summary: summary, ChannelSummary: channelSummary,
		PendingDates: pending, UnconfirmedRawAttempts: unconfirmedRawAttempts, Items: items,
	}})
}

func ohlaoGetDailyAccountingClosure(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	id, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id == 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid daily accounting closure id"))
		return
	}
	ctx, cancel := contextWithRequestTimeout(c, 5*time.Second)
	defer cancel()

	var row storage.OHLaoDailyAccountingClosure
	if err := d.DB.WithContext(ctx).First(&row, uint(id)).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusNotFound, errors.New("daily accounting closure not found"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}
	view, err := dailyAccountingClosureView(row)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	var raw storage.OHLaoDailyAccountingRawSnapshot
	if err := d.DB.WithContext(ctx).Where("business_date = ?", row.BusinessDate).First(&raw).Error; err == nil {
		rawView, rawErr := dailyAccountingRawSnapshotView(raw)
		if rawErr != nil {
			fail(c, http.StatusInternalServerError, rawErr)
			return
		}
		view.RawSnapshot = &rawView
		if latest := dailyAccountingLatestRawSnapshotView(raw); latest != nil {
			view.LatestRawSnapshot = latest
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": view})
}

func ohlaoExportDailyAccountingClosures(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	r := historicalOHLaoAccountingRange(ohlaoBillingRangeFromQuery(c))
	ctx, cancel := contextWithRequestTimeout(c, 5*time.Second)
	defer cancel()
	query := d.DB.WithContext(ctx).Order("business_date desc")
	if r.Key != "total" {
		query = query.Where("business_date >= ? and business_date < ?", r.Start.Format("2006-01-02"), r.End.Format("2006-01-02"))
	}
	var rows []storage.OHLaoDailyAccountingClosure
	if err := query.Find(&rows).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	items := make([]ohlaoDailyAccountingClosureView, 0, len(rows))
	summary := ohlaoDailyAccountingSummary{ConfirmedDays: int64(len(rows))}
	for _, row := range rows {
		view, err := dailyAccountingClosureView(row)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		items = append(items, view)
		summary.CustomerRevenue += row.CustomerRevenue
		summary.ChannelCost += row.ChannelCost
		summary.ExternalCost += row.ExternalCost
		summary.AdministratorCost += row.AdministratorCost
		summary.ChannelMargin += view.ChannelMargin
		summary.OperatingProfit += row.OperatingProfit
	}
	summary.ProfitRate = profitRate(summary.OperatingProfit, summary.CustomerRevenue)
	content, err := buildDailyAccountingXLSX(items, summary)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	start, end := r.Start.Format("20060102"), r.End.AddDate(0, 0, -1).Format("20060102")
	filename := fmt.Sprintf("OPS-%s-%s-%s.xlsx", r.Key, start, end)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", content)
}

func buildDailyAccountingXLSX(items []ohlaoDailyAccountingClosureView, summary ohlaoDailyAccountingSummary) ([]byte, error) {
	var sheet bytes.Buffer
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	writeXLSXRow(&sheet, 1, []string{"业务日期", "客户收入", "渠道成本", "外购成本", "管理员使用", "渠道价差毛利", "最终利润", "毛利率", "确认时间", "备注"}, false)
	for index, item := range items {
		row := index + 2
		values := []string{item.BusinessDate, fmt.Sprintf("%.12f", item.CustomerRevenue), fmt.Sprintf("%.12f", item.ChannelCost), fmt.Sprintf("%.12f", item.ExternalCost), fmt.Sprintf("%.12f", item.AdministratorCost), fmt.Sprintf("%.12f", item.ChannelMargin), fmt.Sprintf("%.12f", item.OperatingProfit), "", item.ConfirmedAt.Format(time.RFC3339), item.Note}
		if item.ProfitRate != nil {
			values[7] = fmt.Sprintf("%.12f", *item.ProfitRate)
		}
		writeXLSXRow(&sheet, row, values, true)
	}
	profitRateValue := ""
	if summary.ProfitRate != nil {
		profitRateValue = fmt.Sprintf("%.12f", *summary.ProfitRate)
	}
	writeXLSXRow(&sheet, len(items)+3, []string{"合计", fmt.Sprintf("%.12f", summary.CustomerRevenue), fmt.Sprintf("%.12f", summary.ChannelCost), fmt.Sprintf("%.12f", summary.ExternalCost), fmt.Sprintf("%.12f", summary.AdministratorCost), fmt.Sprintf("%.12f", summary.ChannelMargin), fmt.Sprintf("%.12f", summary.OperatingProfit), profitRateValue, "", fmt.Sprintf("已结账 %d 天", summary.ConfirmedDays)}, true)
	sheet.WriteString(`</sheetData></worksheet>`)

	files := map[string]string{
		"[Content_Types].xml":        `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels":                `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="日账" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
	}
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	for name, content := range files {
		writer, err := archive.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			return nil, err
		}
	}
	writer, err := archive.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	if _, err := writer.Write(sheet.Bytes()); err != nil {
		return nil, err
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func writeXLSXRow(sheet *bytes.Buffer, row int, values []string, numeric bool) {
	sheet.WriteString(fmt.Sprintf(`<row r="%d">`, row))
	for index, value := range values {
		column := string(rune('A' + index))
		if numeric && index > 0 && index < 8 && value != "" {
			sheet.WriteString(fmt.Sprintf(`<c r="%s%d"><v>%s</v></c>`, column, row, value))
			continue
		}
		var escaped bytes.Buffer
		_ = xml.EscapeText(&escaped, []byte(value))
		sheet.WriteString(fmt.Sprintf(`<c r="%s%d" t="inlineStr"><is><t>%s</t></is></c>`, column, row, escaped.String()))
	}
	sheet.WriteString(`</row>`)
}

func ohlaoCollectDailyAccountingUpstreamStats(c *gin.Context, d *Deps) {
	if d == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("upstream channel services are not configured"))
		return
	}
	var in ohlaoDailyAccountingUpstreamStatsInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	date, ok := parseOHLaoBillingDate(in.BusinessDate, ohlaoBillingLocation())
	if !ok {
		fail(c, http.StatusBadRequest, errors.New("business_date must use YYYY-MM-DD"))
		return
	}
	today := ohlaoBillingDayStart(time.Now().In(date.Location()))
	if !date.Before(today) {
		fail(c, http.StatusBadRequest, errors.New("only historical dates can be collected"))
		return
	}
	if len(in.ChannelIDs) > 100 {
		fail(c, http.StatusBadRequest, errors.New("channel_ids exceed limit"))
		return
	}
	if len(in.ChannelIDs) == 0 {
		fail(c, http.StatusBadRequest, errors.New("at least one channel_id is required"))
		return
	}

	channels, err := d.Channels.ForInstance("main").List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	requested := make(map[uint]bool, len(in.ChannelIDs))
	for _, id := range in.ChannelIDs {
		if id > 0 {
			requested[id] = true
		}
	}
	if len(requested) == 0 {
		fail(c, http.StatusBadRequest, errors.New("at least one valid channel_id is required"))
		return
	}
	selected := make([]storage.Channel, 0, len(channels))
	for _, channel := range channels {
		if requested[channel.ID] {
			selected = append(selected, channel)
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), dailyAccountingUpstreamTimeout)
	defer cancel()
	items := collectOHLaoDailyUpstreamStatsBatch(ctx, d, selected, date)

	view := ohlaoDailyAccountingUpstreamStatsView{
		BusinessDate: in.BusinessDate,
		CollectedAt:  time.Now(),
		Items:        items,
	}
	for _, item := range items {
		if item.Success {
			view.Succeeded++
		} else {
			view.Failed++
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": view})
}

func collectOHLaoDailyUpstreamStatsBatch(ctx context.Context, d *Deps, channels []storage.Channel, date time.Time) []ohlaoDailyAccountingUpstreamStatsItem {
	items := make([]ohlaoDailyAccountingUpstreamStatsItem, len(channels))
	indexes := make(map[uint]int, len(channels))
	for i, channel := range channels {
		indexes[channel.ID] = i
	}
	runChannelBatch(ctx, d, channels, func(channel storage.Channel) {
		items[indexes[channel.ID]] = collectOHLaoDailyUpstreamStats(ctx, d, channel, date, date.AddDate(0, 0, 1))
	})
	if err := ctx.Err(); err != nil {
		for i, channel := range channels {
			if items[i].ChannelID == 0 {
				items[i] = upstreamStatsErrorItem(channel, err)
			}
		}
	}
	return items
}

func collectOHLaoDailyUpstreamStats(ctx context.Context, d *Deps, channel storage.Channel, start, end time.Time) ohlaoDailyAccountingUpstreamStatsItem {
	item := ohlaoDailyAccountingUpstreamStatsItem{
		ChannelID:   channel.ID,
		ChannelName: channel.Name,
		ChannelType: string(channel.Type),
		UsageURL:    dailyAccountingUsageURL(channel),
	}
	channelType := connector.ChannelType(channel.Type)
	if channelType != connector.TypeSub2API && channelType != connector.TypeNewAPI {
		item.Error = "该渠道暂不支持自动采集，需人工打开上游页面核对"
		return item
	}
	channelCtx, cancel := context.WithTimeout(ctx, dailyAccountingChannelTimeout)
	defer cancel()
	resolved, conn, session, err := channelservice.PrepareSession(channelCtx, d.ChannelSvc, &channel)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	if channelType == connector.TypeSub2API {
		getter, ok := conn.(connector.UsagePageStatsGetter)
		if !ok {
			item.Error = "该渠道不支持使用记录页统计"
			return item
		}
		result, err := getter.GetUsagePageStatsForRange(channelCtx, resolved, session, start, end)
		if err != nil {
			item.Error = err.Error()
			return item
		}
		if result == nil {
			item.Error = "上游使用记录页返回空结果"
			return item
		}
		item.Cost = result.Cost
		item.Requests = result.Requests
		item.CollectedAt = &result.SampledAt
		if strings.TrimSpace(result.SourceURL) != "" {
			item.UsageURL = result.SourceURL
		}
	} else {
		getter, ok := conn.(connector.CostRangeGetter)
		if !ok {
			item.Error = "该 NewAPI 渠道不支持按日成本统计"
			return item
		}
		result, err := getter.GetCostForRange(channelCtx, resolved, session, start, end)
		if err != nil {
			item.Error = err.Error()
			return item
		}
		if result == nil {
			item.Error = "NewAPI 按日成本接口返回空结果"
			return item
		}
		item.Cost = result.Cost
		item.CollectedAt = &result.SampledAt
	}
	item.Success = true
	return item
}

func dailyAccountingUsageURL(channel storage.Channel) string {
	baseURL := strings.TrimRight(channel.SiteURL, "/")
	if connector.ChannelType(channel.Type) == connector.TypeNewAPI {
		return baseURL + "/console/log"
	}
	return baseURL + "/usage"
}

func upstreamStatsErrorItem(channel storage.Channel, err error) ohlaoDailyAccountingUpstreamStatsItem {
	message := "采集已取消"
	if err != nil {
		message = err.Error()
	}
	return ohlaoDailyAccountingUpstreamStatsItem{
		ChannelID: channel.ID, ChannelName: channel.Name, ChannelType: string(channel.Type),
		UsageURL: dailyAccountingUsageURL(channel), Error: message,
	}
}

// RunOHLaoDailyAccountingFreeze records the result of a completed collection
// attempt. Incomplete evidence requires manual review or a manual retry.
func RunOHLaoDailyAccountingFreeze(ctx context.Context, d *Deps, date time.Time, collectionErr error) error {
	input, err := collectOHLaoDailyAccountingRaw(ctx, d, date)
	if err == nil && collectionErr != nil {
		input.CollectionStatus = "partial"
		input.CollectionError = strings.TrimSpace(input.CollectionError + "; " + collectionErr.Error())
	}
	// Retain the failed attempt even when the collection deadline expired.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return finishDailyAccountingAttempt(persistCtx, d, date.Format("2006-01-02"), input, err)
}

func finishDailyAccountingAttempt(ctx context.Context, d *Deps, date string, input ohlaoDailyAccountingRawSnapshotInput, collectionErr error) error {
	return d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		deps := &Deps{DB: tx}
		if collectionErr != nil {
			if err := persistOHLaoDailyAccountingFailedAttempt(ctx, deps, date, collectionErr); err != nil {
				return err
			}
		} else {
			var closure storage.OHLaoDailyAccountingClosure
			err := tx.Where("business_date = ?", date).First(&closure).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				closure.BusinessDate = date
				if input.CollectionStatus == "success" {
					row, err := dailyAccountingRowFromInput(input.ohlaoDailyAccountingClosureInput)
					if err != nil {
						return err
					}
					if err := tx.Create(&row).Error; err != nil {
						return err
					}
					closure = row
				}
			}
			if err := persistOHLaoDailyAccountingRawSnapshot(ctx, deps, closure, input); err != nil {
				return err
			}
		}
		return nil
	})
}

func persistOHLaoDailyAccountingFailedAttempt(ctx context.Context, d *Deps, businessDate string, collectionErr error) error {
	if d == nil || d.DB == nil {
		return errors.New("ops database is not configured")
	}
	message := "daily accounting collection failed"
	if collectionErr != nil {
		message = strings.TrimSpace(collectionErr.Error())
	}
	now := time.Now()
	failed := storage.OHLaoDailyAccountingRawSnapshot{
		BusinessDate: businessDate, ChannelDetailsJSON: "[]", CollectionStatus: "failed",
		CollectionError: message, CollectedAt: now,
	}
	var row storage.OHLaoDailyAccountingRawSnapshot
	err := d.DB.WithContext(ctx).Where("business_date = ?", businessDate).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return d.DB.WithContext(ctx).Create(&failed).Error
	}
	if err != nil {
		return err
	}
	latestView, err := dailyAccountingRawSnapshotView(failed)
	if err != nil {
		return err
	}
	latestJSON, err := json.Marshal(latestView)
	if err != nil {
		return err
	}
	return d.DB.WithContext(ctx).Model(&row).Updates(map[string]any{
		"latest_snapshot_json": string(latestJSON), "latest_status": "failed",
		"latest_error": message, "latest_collected_at": now,
	}).Error
}

func collectOHLaoDailyAccountingRaw(ctx context.Context, d *Deps, date time.Time) (ohlaoDailyAccountingRawSnapshotInput, error) {
	r := ohlaoBillingRange{
		Key: "custom", Label: "昨日", Start: date,
		End: date.AddDate(0, 0, 1), StartLabel: date.Format("2006-01-02"), EndLabel: date.Format("2006-01-02"),
	}
	db, err := openSub2DB(ctx)
	if err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	accounts, err := loadOHLaoAccountKeyBaselines(ctx, db)
	if err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	channels, err := d.Channels.ForInstance("main").List()
	if err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	// Keep the overnight collection aligned with the rate monitor's account
	// and channel attribution, including its subscription exclusion.
	items, itemErrors := buildOHLaoRateMonitorItems(ctx, d, channels, accounts, nil)
	meta := scopedRateMonitorAccountMetaFromItems(items, channels, accounts, nil)
	channelCosts, err := loadOHLaoChannelCostsForBusiness(ctx, d, r, channels, nil)
	if err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	ignoredAccountIDs, err := ignoredOHLaoBusinessAccountIDs(ctx, d)
	if err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	billing, err := loadOHLaoRateMonitorBilling(ctx, db, r, ignoredAccountIDs)
	if err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	applyOHLaoBillingChannelCosts(&billing, channelCosts)
	business, err := loadOHLaoBusinessAnalysis(ctx, db, meta, r, channelCosts)
	if err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	if err := applyOHLaoBusinessAttributions(ctx, d.DB, business, channels); err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	applyChannelCostToBusiness(business, channelCosts)
	businessChannels := buildOHLaoBusinessChannelAnalysis(business, channelCosts, channels, nil)
	reconciliations, err := loadOHLaoChannelProfitReconciliations(ctx, d.DB, r, nil)
	if err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	applyOHLaoChannelProfitReconciliations(businessChannels, reconciliations)
	applyOHLaoBillingBusinessChannelCosts(&billing, businessChannels)

	channelByID := make(map[uint]storage.Channel, len(channels))
	for _, channel := range channels {
		channelByID[channel.ID] = channel
	}
	details := make([]ohlaoDailyAccountingChannelDetail, 0, len(businessChannels))
	for _, row := range businessChannels {
		details = append(details, ohlaoDailyAccountingChannelDetail{
			ChannelID: row.ChannelID, ChannelName: row.ChannelName, ChannelType: row.ChannelType,
			CustomerRevenue: row.BilledCost, AdministratorCost: row.InternalBilledCost,
			ChannelCost: row.ActualCost, ChannelMargin: row.BilledCost - row.ActualCost,
			Requests: row.Requests, ImageRequests: row.ImageRequests, Images: row.Images,
			CostSource:           row.CostSource,
			CostCoverageComplete: row.ProfitComparable && !row.CostCoverageIncomplete && !row.CostDisputed,
		})
	}

	// The upstream page/API is the preferred daily cost evidence. Unsupported
	// channels remain in the snapshot with a warning and their current local
	// evidence, rather than being silently dropped.
	active := make([]int, 0, len(details))
	for index := range details {
		if details[index].Requests == 0 && details[index].CustomerRevenue == 0 && details[index].ChannelCost == 0 {
			continue
		}
		if channel, ok := channelByID[details[index].ChannelID]; ok && channel.MonitorEnabled {
			t := connector.ChannelType(channel.Type)
			if t == connector.TypeSub2API || t == connector.TypeNewAPI {
				active = append(active, index)
			}
		}
	}
	selected := make([]storage.Channel, 0, len(active))
	for _, detailIndex := range active {
		selected = append(selected, channelByID[details[detailIndex].ChannelID])
	}
	upstreamItems := collectOHLaoDailyUpstreamStatsBatch(ctx, d, selected, date)
	for index, result := range upstreamItems {
		row := &details[active[index]]
		if !result.Success {
			row.CollectionError = result.Error
			row.CostCoverageComplete = false
			continue
		}
		if result.Cost == 0 && (row.ChannelCost >= 0.01 || row.CustomerRevenue >= 0.01) {
			row.CollectionError = "上游返回零消费，与本地消费证据不符，保留本地账目等待核对"
			row.CostCoverageComplete = false
			continue
		}
		if row.ChannelCost >= 1.0 && result.Cost > 0 && result.Cost < row.ChannelCost*0.9 && row.ChannelCost-result.Cost >= 1.0 {
			row.CollectionError = fmt.Sprintf("上游返回成本（%.4f）显著低于本地既有记录（%.4f），疑似上游已清理历史日志，保留本地账目等待核对", result.Cost, row.ChannelCost)
			row.CostCoverageComplete = false
			continue
		}
		row.ChannelCost = result.Cost
		row.ChannelMargin = row.CustomerRevenue - result.Cost
		row.CostSource = "upstream_usage_stats"
		row.CostCoverageComplete = true
		row.UpstreamRequests = result.Requests
		row.UpstreamUsageURL = result.UsageURL
		row.UpstreamCollectedAt = result.CollectedAt
	}

	var externalCost float64
	if err := d.DB.WithContext(ctx).Table("ohlao_business_external_costs").
		Where("cost_date = ? AND cost_category <> ? AND entity_kind <> ?", r.StartLabel, "monthly_adjustment", "monthly_close_evidence").
		Select("coalesce(sum(amount), 0)").Scan(&externalCost).Error; err != nil {
		return ohlaoDailyAccountingRawSnapshotInput{}, err
	}
	channelCost := 0.0
	warningChannels := 0
	verifiedChannels := 0
	var collectionErrors []string
	for _, row := range details {
		channelCost += row.ChannelCost
		if row.Requests == 0 && row.CustomerRevenue == 0 && row.ChannelCost == 0 {
			continue
		}
		if row.CollectionError != "" || !row.CostCoverageComplete {
			warningChannels++
			if row.CollectionError != "" {
				collectionErrors = append(collectionErrors, row.ChannelName+": "+row.CollectionError)
			}
		} else {
			verifiedChannels++
		}
	}
	for _, item := range itemErrors {
		collectionErrors = append(collectionErrors, item.ChannelName+": "+item.Message)
	}
	status := "success"
	if warningChannels > 0 || len(collectionErrors) > 0 {
		status = "partial"
	}
	return ohlaoDailyAccountingRawSnapshotInput{
		ohlaoDailyAccountingClosureInput: ohlaoDailyAccountingClosureInput{
			BusinessDate: r.StartLabel, CustomerRevenue: billing.TotalUserBilledCost,
			ChannelCost: channelCost, ExternalCost: externalCost,
			AdministratorCost: billing.TotalInternalBilledCost, ChannelDetails: details,
			SourceGeneratedAt: timePtr(time.Now()),
		},
		VerifiedChannels: verifiedChannels, WarningChannels: warningChannels,
		CollectionStatus: status, CollectionError: strings.Join(collectionErrors, "；"),
	}, nil
}

func persistOHLaoDailyAccountingRawSnapshot(ctx context.Context, d *Deps, closure storage.OHLaoDailyAccountingClosure, in ohlaoDailyAccountingRawSnapshotInput) error {
	validated, err := dailyAccountingRowFromInput(in.ohlaoDailyAccountingClosureInput)
	if err != nil {
		return err
	}
	status := strings.ToLower(strings.TrimSpace(in.CollectionStatus))
	if status == "" {
		status = "success"
		if in.WarningChannels > 0 {
			status = "partial"
		}
	}
	if status != "success" && status != "partial" && status != "failed" {
		return errors.New("collection_status must be success, partial, or failed")
	}
	now := time.Now()
	collectionError := strings.TrimSpace(in.CollectionError)
	var row storage.OHLaoDailyAccountingRawSnapshot
	err = d.DB.WithContext(ctx).Where("business_date = ?", closure.BusinessDate).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = storage.OHLaoDailyAccountingRawSnapshot{
			BusinessDate: closure.BusinessDate, CustomerRevenue: validated.CustomerRevenue,
			ChannelCost: validated.ChannelCost, ExternalCost: validated.ExternalCost,
			AdministratorCost: validated.AdministratorCost, ChannelMargin: validated.ChannelMargin,
			OperatingProfit: validated.OperatingProfit, ChannelDetailsJSON: validated.ChannelDetailsJSON,
			SourceGeneratedAt: validated.SourceGeneratedAt, VerifiedChannels: in.VerifiedChannels,
			WarningChannels: in.WarningChannels, CollectionStatus: status, CollectionError: collectionError,
			CollectedAt: now,
		}
		return d.DB.WithContext(ctx).Create(&row).Error
	}
	if err != nil {
		return err
	}
	latestRow := storage.OHLaoDailyAccountingRawSnapshot{
		BusinessDate: row.BusinessDate, CustomerRevenue: validated.CustomerRevenue,
		ChannelCost: validated.ChannelCost, ExternalCost: validated.ExternalCost,
		AdministratorCost: validated.AdministratorCost, ChannelMargin: validated.ChannelMargin,
		OperatingProfit: validated.OperatingProfit, ChannelDetailsJSON: validated.ChannelDetailsJSON,
		SourceGeneratedAt: validated.SourceGeneratedAt, VerifiedChannels: in.VerifiedChannels,
		WarningChannels: in.WarningChannels, CollectionStatus: status, CollectionError: collectionError, CollectedAt: now,
	}
	latestView, err := dailyAccountingRawSnapshotView(latestRow)
	if err != nil {
		return err
	}
	latestJSON, err := json.Marshal(latestView)
	if err != nil {
		return err
	}
	return d.DB.WithContext(ctx).Model(&row).Updates(map[string]any{
		"latest_snapshot_json": string(latestJSON), "latest_status": status,
		"latest_error": collectionError, "latest_collected_at": now,
	}).Error
}

func ohlaoCreateDailyAccountingClosure(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	var in ohlaoDailyAccountingClosureInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	row, err := dailyAccountingRowFromInput(in)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := contextWithRequestTimeout(c, 5*time.Second)
	defer cancel()
	if err := d.DB.WithContext(ctx).Create(&row).Error; err != nil {
		if isUniqueConstraintError(err) {
			fail(c, http.StatusConflict, errors.New("该日期已经结账，请从已结账记录中修改"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}
	view, err := dailyAccountingClosureView(row)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": view})
}

func ohlaoUpdateDailyAccountingClosure(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var in ohlaoDailyAccountingClosureInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Version == 0 {
		fail(c, http.StatusBadRequest, errors.New("version is required"))
		return
	}
	row, err := dailyAccountingRowFromInput(in)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := contextWithRequestTimeout(c, 5*time.Second)
	defer cancel()
	updates := map[string]any{
		"business_date": row.BusinessDate, "customer_revenue": row.CustomerRevenue,
		"channel_cost": row.ChannelCost, "external_cost": row.ExternalCost,
		"administrator_cost": row.AdministratorCost, "channel_margin": row.ChannelMargin,
		"operating_profit": row.OperatingProfit, "channel_details_json": row.ChannelDetailsJSON,
		"source_generated_at": row.SourceGeneratedAt, "note": row.Note,
		"version": gorm.Expr("version + 1"),
	}
	result := d.DB.WithContext(ctx).Model(&storage.OHLaoDailyAccountingClosure{}).
		Where("id = ? and version = ?", id, in.Version).Updates(updates)
	if result.Error != nil {
		fail(c, http.StatusInternalServerError, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		fail(c, http.StatusConflict, errors.New("记录已被修改，请刷新后重试"))
		return
	}
	if err := d.DB.WithContext(ctx).First(&row, id).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	view, err := dailyAccountingClosureView(row)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": view})
}

func ohlaoSaveDailyAccountingRawSnapshot(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var in ohlaoDailyAccountingRawSnapshotInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.VerifiedChannels < 0 || in.WarningChannels < 0 {
		fail(c, http.StatusBadRequest, errors.New("channel verification counts must be non-negative"))
		return
	}

	ctx, cancel := contextWithRequestTimeout(c, 5*time.Second)
	defer cancel()
	var closure storage.OHLaoDailyAccountingClosure
	if err := d.DB.WithContext(ctx).First(&closure, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusNotFound, errors.New("daily accounting closure was not found"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if in.BusinessDate != closure.BusinessDate {
		fail(c, http.StatusBadRequest, errors.New("raw snapshot business_date must match the closure"))
		return
	}
	validated, err := dailyAccountingRowFromInput(in.ohlaoDailyAccountingClosureInput)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	now := time.Now()
	status := strings.ToLower(strings.TrimSpace(in.CollectionStatus))
	if status == "" {
		status = "success"
		if in.WarningChannels > 0 {
			status = "partial"
		}
	}
	if status != "success" && status != "partial" && status != "failed" {
		fail(c, http.StatusBadRequest, errors.New("collection_status must be success, partial, or failed"))
		return
	}
	collectionError := strings.TrimSpace(in.CollectionError)
	var row storage.OHLaoDailyAccountingRawSnapshot
	err = d.DB.WithContext(ctx).First(&row, "business_date = ?", closure.BusinessDate).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = storage.OHLaoDailyAccountingRawSnapshot{
			BusinessDate: closure.BusinessDate, CustomerRevenue: validated.CustomerRevenue,
			ChannelCost: validated.ChannelCost, ExternalCost: validated.ExternalCost,
			AdministratorCost: validated.AdministratorCost, ChannelMargin: validated.ChannelMargin,
			OperatingProfit: validated.OperatingProfit, ChannelDetailsJSON: validated.ChannelDetailsJSON,
			SourceGeneratedAt: validated.SourceGeneratedAt, VerifiedChannels: in.VerifiedChannels,
			WarningChannels: in.WarningChannels, CollectionStatus: status, CollectionError: collectionError, CollectedAt: now,
		}
		if err := d.DB.WithContext(ctx).Create(&row).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	} else if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	} else {
		latestRow := storage.OHLaoDailyAccountingRawSnapshot{
			BusinessDate: row.BusinessDate, CustomerRevenue: validated.CustomerRevenue,
			ChannelCost: validated.ChannelCost, ExternalCost: validated.ExternalCost,
			AdministratorCost: validated.AdministratorCost, ChannelMargin: validated.ChannelMargin,
			OperatingProfit: validated.OperatingProfit, ChannelDetailsJSON: validated.ChannelDetailsJSON,
			SourceGeneratedAt: validated.SourceGeneratedAt, VerifiedChannels: in.VerifiedChannels,
			WarningChannels: in.WarningChannels, CollectionStatus: status, CollectionError: collectionError,
			CollectedAt: now,
		}
		latestView, viewErr := dailyAccountingRawSnapshotView(latestRow)
		if viewErr != nil {
			fail(c, http.StatusInternalServerError, viewErr)
			return
		}
		latestJSON, marshalErr := json.Marshal(latestView)
		if marshalErr != nil {
			fail(c, http.StatusInternalServerError, marshalErr)
			return
		}
		latestValues := map[string]any{
			"latest_snapshot_json": string(latestJSON), "latest_status": status,
			"latest_error": collectionError, "latest_collected_at": now,
		}
		if err := d.DB.WithContext(ctx).Model(&row).Updates(latestValues).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if err := d.DB.WithContext(ctx).First(&row, row.ID).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	view, err := dailyAccountingRawSnapshotView(row)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": view})
}

func ohlaoAdoptDailyAccountingRawSnapshot(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops database is not configured"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var in ohlaoDailyAccountingAdoptRawInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Version == 0 {
		fail(c, http.StatusBadRequest, errors.New("version is required"))
		return
	}

	ctx, cancel := contextWithRequestTimeout(c, 5*time.Second)
	defer cancel()
	var closure storage.OHLaoDailyAccountingClosure
	if err := d.DB.WithContext(ctx).First(&closure, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusNotFound, errors.New("daily accounting closure was not found"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}
	var raw storage.OHLaoDailyAccountingRawSnapshot
	if err := d.DB.WithContext(ctx).First(&raw, "business_date = ?", closure.BusinessDate).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusNotFound, errors.New("collect the raw account before adopting it"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}
	originalView, err := dailyAccountingRawSnapshotView(raw)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	selectedRaw := raw
	latest := dailyAccountingLatestRawSnapshotView(raw)
	switch in.Source {
	case "frozen":
	case "latest":
		if latest == nil || in.CollectedAt.IsZero() || !in.CollectedAt.Equal(latest.CollectedAt) || latest.BusinessDate != closure.BusinessDate {
			fail(c, http.StatusConflict, errors.New("重采结果已变化，请刷新后重新核对"))
			return
		}
		selectedRaw = dailyAccountingRawSnapshotFromView(*latest, raw)
	default:
		fail(c, http.StatusBadRequest, errors.New("请明确选择冻结原始账或重采结果"))
		return
	}
	partialCollection := selectedRaw.CollectionStatus != "success" || selectedRaw.WarningChannels != 0 || strings.TrimSpace(selectedRaw.CollectionError) != ""
	if partialCollection {
		if selectedRaw.CollectionStatus == "failed" {
			fail(c, http.StatusConflict, errors.New("采集失败，无法采用"))
			return
		}
		if !in.ConfirmPartial {
			fail(c, http.StatusConflict, errors.New("采集不完整；如已人工核对，请确认采用"))
			return
		}
	}
	query := d.DB.WithContext(ctx).Model(&storage.OHLaoDailyAccountingClosure{}).
		Where("id = ? and version = ?", id, in.Version)
	if in.Source == "latest" {
		query = query.Where("EXISTS (SELECT 1 FROM ohlao_daily_accounting_raw_snapshots WHERE id = ? AND latest_snapshot_json = ?)", raw.ID, raw.LatestSnapshotJSON)
	}
	result := query.Updates(map[string]any{
		"customer_revenue": selectedRaw.CustomerRevenue, "channel_cost": selectedRaw.ChannelCost,
		"external_cost": selectedRaw.ExternalCost, "administrator_cost": selectedRaw.AdministratorCost,
		"channel_margin": selectedRaw.ChannelMargin, "operating_profit": selectedRaw.OperatingProfit,
		"channel_details_json": selectedRaw.ChannelDetailsJSON, "source_generated_at": selectedRaw.SourceGeneratedAt,
		"version": gorm.Expr("version + 1"),
	})
	if result.Error != nil {
		fail(c, http.StatusInternalServerError, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		fail(c, http.StatusConflict, errors.New("record changed; refresh before adopting the raw account"))
		return
	}
	if err := d.DB.WithContext(ctx).First(&closure, id).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	view, err := dailyAccountingClosureView(closure)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	view.RawSnapshot = &originalView
	if latest != nil {
		view.LatestRawSnapshot = latest
	}
	c.JSON(http.StatusOK, gin.H{"data": view})
}

// Administrator usage stays separate from customer channel margin.
func dailyAccountingChannelMargin(customerRevenue, channelCost float64) float64 {
	return customerRevenue - channelCost
}

func dailyAccountingRowFromInput(in ohlaoDailyAccountingClosureInput) (storage.OHLaoDailyAccountingClosure, error) {
	loc := ohlaoBillingLocation()
	date, ok := parseOHLaoBillingDate(in.BusinessDate, loc)
	if !ok {
		return storage.OHLaoDailyAccountingClosure{}, errors.New("business_date must use YYYY-MM-DD")
	}
	today := time.Now().In(loc)
	todayStart := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	if !date.Before(todayStart) {
		return storage.OHLaoDailyAccountingClosure{}, errors.New("历史账只能确认今天之前的日期")
	}
	for _, amount := range []float64{in.CustomerRevenue, in.ChannelCost, in.ExternalCost, in.AdministratorCost} {
		if amount < 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
			return storage.OHLaoDailyAccountingClosure{}, errors.New("amounts must be finite and non-negative")
		}
	}
	if len(in.ChannelDetails) > 500 {
		return storage.OHLaoDailyAccountingClosure{}, errors.New("channel details exceed limit")
	}
	for i := range in.ChannelDetails {
		detail := &in.ChannelDetails[i]
		for _, amount := range []float64{detail.CustomerRevenue, detail.ChannelCost, detail.AdministratorCost} {
			if amount < 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
				return storage.OHLaoDailyAccountingClosure{}, errors.New("channel detail amounts must be finite and non-negative")
			}
		}
		detail.ChannelMargin = dailyAccountingChannelMargin(detail.CustomerRevenue, detail.ChannelCost)
	}
	details := in.ChannelDetails
	if details == nil {
		details = []ohlaoDailyAccountingChannelDetail{}
	}
	detailsJSON, err := json.Marshal(details)
	if err != nil {
		return storage.OHLaoDailyAccountingClosure{}, err
	}
	now := time.Now()
	return storage.OHLaoDailyAccountingClosure{
		BusinessDate: in.BusinessDate, CustomerRevenue: in.CustomerRevenue,
		ChannelCost: in.ChannelCost, ExternalCost: in.ExternalCost,
		AdministratorCost:  in.AdministratorCost,
		ChannelMargin:      dailyAccountingChannelMargin(in.CustomerRevenue, in.ChannelCost),
		OperatingProfit:    in.CustomerRevenue - in.ChannelCost - in.ExternalCost,
		ChannelDetailsJSON: string(detailsJSON), SourceGeneratedAt: in.SourceGeneratedAt,
		Note: strings.TrimSpace(in.Note), Version: 1, ConfirmedAt: now,
	}, nil
}

func dailyAccountingClosureView(row storage.OHLaoDailyAccountingClosure) (ohlaoDailyAccountingClosureView, error) {
	details := []ohlaoDailyAccountingChannelDetail{}
	if strings.TrimSpace(row.ChannelDetailsJSON) != "" {
		if err := json.Unmarshal([]byte(row.ChannelDetailsJSON), &details); err != nil {
			return ohlaoDailyAccountingClosureView{}, err
		}
	}
	if details == nil {
		details = []ohlaoDailyAccountingChannelDetail{}
	}
	for i := range details {
		details[i].ChannelMargin = dailyAccountingChannelMargin(details[i].CustomerRevenue, details[i].ChannelCost)
	}
	return ohlaoDailyAccountingClosureView{
		ID: row.ID, BusinessDate: row.BusinessDate, CustomerRevenue: row.CustomerRevenue,
		ChannelCost: row.ChannelCost, ExternalCost: row.ExternalCost,
		AdministratorCost: row.AdministratorCost, ChannelMargin: dailyAccountingChannelMargin(row.CustomerRevenue, row.ChannelCost),
		OperatingProfit: row.OperatingProfit, ProfitRate: profitRate(row.OperatingProfit, row.CustomerRevenue),
		ChannelDetails: details, SourceGeneratedAt: row.SourceGeneratedAt,
		Note: row.Note, Version: row.Version, ConfirmedAt: row.ConfirmedAt, UpdatedAt: row.UpdatedAt,
	}, nil
}

func dailyAccountingRawSnapshotView(row storage.OHLaoDailyAccountingRawSnapshot) (ohlaoDailyAccountingRawSnapshotView, error) {
	details := []ohlaoDailyAccountingChannelDetail{}
	if strings.TrimSpace(row.ChannelDetailsJSON) != "" {
		if err := json.Unmarshal([]byte(row.ChannelDetailsJSON), &details); err != nil {
			return ohlaoDailyAccountingRawSnapshotView{}, err
		}
	}
	if details == nil {
		details = []ohlaoDailyAccountingChannelDetail{}
	}
	for i := range details {
		details[i].ChannelMargin = dailyAccountingChannelMargin(details[i].CustomerRevenue, details[i].ChannelCost)
	}
	status := row.CollectionStatus
	if status == "" {
		status = "success"
	}
	return ohlaoDailyAccountingRawSnapshotView{
		ID: row.ID, BusinessDate: row.BusinessDate, CustomerRevenue: row.CustomerRevenue,
		ChannelCost: row.ChannelCost, ExternalCost: row.ExternalCost,
		AdministratorCost: row.AdministratorCost, ChannelMargin: dailyAccountingChannelMargin(row.CustomerRevenue, row.ChannelCost),
		OperatingProfit: row.OperatingProfit, ProfitRate: profitRate(row.OperatingProfit, row.CustomerRevenue),
		ChannelDetails: details, SourceGeneratedAt: row.SourceGeneratedAt,
		VerifiedChannels: row.VerifiedChannels, WarningChannels: row.WarningChannels,
		CollectionStatus: status, CollectionError: row.CollectionError,
		CollectedAt: row.CollectedAt, UpdatedAt: row.UpdatedAt,
	}, nil
}

func dailyAccountingLatestRawSnapshotView(row storage.OHLaoDailyAccountingRawSnapshot) *ohlaoDailyAccountingRawSnapshotView {
	if strings.TrimSpace(row.LatestSnapshotJSON) == "" {
		return nil
	}
	var latest ohlaoDailyAccountingRawSnapshotView
	if err := json.Unmarshal([]byte(row.LatestSnapshotJSON), &latest); err != nil {
		return nil
	}
	if latest.ChannelDetails == nil {
		latest.ChannelDetails = []ohlaoDailyAccountingChannelDetail{}
	}
	if latest.ID == 0 {
		latest.ID = row.ID
	}
	if latest.BusinessDate == "" {
		latest.BusinessDate = row.BusinessDate
	}
	if latest.CollectionStatus == "" {
		latest.CollectionStatus = row.LatestStatus
	}
	if latest.CollectionError == "" {
		latest.CollectionError = row.LatestError
	}
	if row.LatestCollectedAt != nil && latest.CollectedAt.IsZero() {
		latest.CollectedAt = *row.LatestCollectedAt
	}
	return &latest
}

func dailyAccountingRawSnapshotFromView(view ohlaoDailyAccountingRawSnapshotView, base storage.OHLaoDailyAccountingRawSnapshot) storage.OHLaoDailyAccountingRawSnapshot {
	return storage.OHLaoDailyAccountingRawSnapshot{
		ID: base.ID, BusinessDate: view.BusinessDate, CustomerRevenue: view.CustomerRevenue,
		ChannelCost: view.ChannelCost, ExternalCost: view.ExternalCost, AdministratorCost: view.AdministratorCost,
		ChannelMargin: view.ChannelMargin, OperatingProfit: view.OperatingProfit,
		ChannelDetailsJSON: mustMarshalDailyAccountingDetails(view.ChannelDetails), SourceGeneratedAt: view.SourceGeneratedAt,
		VerifiedChannels: view.VerifiedChannels, WarningChannels: view.WarningChannels,
		CollectionStatus: view.CollectionStatus, CollectionError: view.CollectionError, CollectedAt: view.CollectedAt,
	}
}

func mustMarshalDailyAccountingDetails(details []ohlaoDailyAccountingChannelDetail) string {
	if details == nil {
		details = []ohlaoDailyAccountingChannelDetail{}
	}
	b, err := json.Marshal(details)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func historicalOHLaoAccountingRange(r ohlaoBillingRange) ohlaoBillingRange {
	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	if r.End.After(todayStart) {
		r.End = todayStart
	}
	return r
}

func contextWithRequestTimeout(c *gin.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), timeout)
}

func isUniqueConstraintError(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate entry")
}
