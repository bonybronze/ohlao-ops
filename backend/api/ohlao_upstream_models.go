package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func registerUpstreamModels(g *gin.RouterGroup, d *Deps) {
	g.POST("/ohlao/upstream-models/sync", func(c *gin.Context) { ohlaoSyncUpstreamModels(c, d) })
	g.GET("/ohlao/upstream-models", func(c *gin.Context) { ohlaoListUpstreamModels(c, d) })
	g.GET("/ohlao/upstream-models/groups", func(c *gin.Context) { ohlaoUpstreamModelGroups(c, d) })
}

type upstreamModelSyncItem struct {
	ChannelID   uint   `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	Supported   bool   `json:"supported"`
	Groups      int    `json:"groups"`
	Models      int    `json:"models"`
	Error       string `json:"error,omitempty"`
}

type upstreamModelSyncResult struct {
	OK      int                     `json:"ok"`
	Failed  int                     `json:"failed"`
	Saved   int                     `json:"saved"`
	Items   []upstreamModelSyncItem `json:"items"`
	Elapsed string                  `json:"elapsed"`
}

// modelPlazaAutoSyncState 供页面展示「自动抓取」状态；由 appserver 在启动时注入配置，
// 由调度器在每次运行后更新结果。
type modelPlazaAutoSyncState struct {
	mu           sync.Mutex
	Enabled      bool       `json:"enabled"`
	Cron         string     `json:"cron,omitempty"`
	IntervalText string     `json:"intervalText,omitempty"`
	LastRunAt    *time.Time `json:"lastRunAt,omitempty"`
	LastError    string     `json:"lastError,omitempty"`
	LastSaved    int        `json:"lastSaved"`
}

var modelPlazaAutoSync modelPlazaAutoSyncState

// ConfigureModelPlazaAutoSync 由 appserver 调用，注入 cron 配置。
func ConfigureModelPlazaAutoSync(enabled bool, cron string) {
	modelPlazaAutoSync.mu.Lock()
	defer modelPlazaAutoSync.mu.Unlock()
	modelPlazaAutoSync.Enabled = enabled
	modelPlazaAutoSync.Cron = strings.TrimSpace(cron)
	modelPlazaAutoSync.IntervalText = describeCronInterval(modelPlazaAutoSync.Cron)
}

func recordModelPlazaAutoSyncRun(at time.Time, saved int, runErr error) {
	modelPlazaAutoSync.mu.Lock()
	defer modelPlazaAutoSync.mu.Unlock()
	modelPlazaAutoSync.LastRunAt = &at
	modelPlazaAutoSync.LastSaved = saved
	if runErr != nil {
		modelPlazaAutoSync.LastError = runErr.Error()
	} else {
		modelPlazaAutoSync.LastError = ""
	}
}

func modelPlazaAutoSyncSnapshot() gin.H {
	modelPlazaAutoSync.mu.Lock()
	defer modelPlazaAutoSync.mu.Unlock()
	return gin.H{
		"enabled":      modelPlazaAutoSync.Enabled,
		"cron":         modelPlazaAutoSync.Cron,
		"intervalText": modelPlazaAutoSync.IntervalText,
		"lastRunAt":    modelPlazaAutoSync.LastRunAt,
		"lastError":    modelPlazaAutoSync.LastError,
		"lastSaved":    modelPlazaAutoSync.LastSaved,
	}
}

// describeCronInterval 把 6 段 cron 粗略翻译成「每小时 / 每 30 分钟 / 每天」这类说明。
func describeCronInterval(spec string) string {
	fields := strings.Fields(spec)
	if len(fields) < 6 {
		return ""
	}
	sec, min, hour, dom, mon, dow := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5]
	switch {
	case strings.HasPrefix(sec, "*/"):
		return "每 " + strings.TrimPrefix(sec, "*/") + " 秒"
	case strings.HasPrefix(min, "*/"):
		return "每 " + strings.TrimPrefix(min, "*/") + " 分钟"
	case min == "*":
		return "每分钟"
	case hour == "*":
		return "每小时（第 " + min + " 分）"
	case strings.HasPrefix(hour, "*/"):
		return "每 " + strings.TrimPrefix(hour, "*/") + " 小时"
	case dom == "*" && mon == "*" && dow == "*":
		if len(hour) < 2 {
			hour = "0" + hour
		}
		if len(min) < 2 {
			min = "0" + min
		}
		return "每天 " + hour + ":" + min
	case dow == "0" || strings.EqualFold(dow, "sun"):
		return "每周日"
	case dow == "1-5":
		return "工作日每天"
	}
	return spec
}

// RunOHLaoModelPlazaSync 是调度器与手动按钮共用的抓取入口。
func RunOHLaoModelPlazaSync(ctx context.Context, d *Deps, channelIDs map[uint]bool) (*upstreamModelSyncResult, error) {
	if d == nil || d.Channels == nil || d.ChannelSvc == nil || d.UpstreamModels == nil {
		return nil, errors.New("ops services are not configured")
	}
	started := time.Now()
	channels, err := d.Channels.List()
	if err != nil {
		return nil, err
	}
	out := &upstreamModelSyncResult{Items: []upstreamModelSyncItem{}}
	var failed []string
	for i := range channels {
		channel := channels[i]
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		item := upstreamModelSyncItem{ChannelID: channel.ID, ChannelName: channel.Name}
		conn, connErr := connector.For(connector.ChannelType(channel.Type))
		if connErr != nil {
			item.Error = connErr.Error()
			out.Failed++
			failed = append(failed, channel.Name+": "+connErr.Error())
			out.Items = append(out.Items, item)
			continue
		}
		if _, ok := conn.(connector.ModelPlazaGetter); !ok {
			item.Error = "connector does not support model plaza"
			out.Items = append(out.Items, item)
			continue
		}
		item.Supported = true
		plaza, syncErr := ohlaoFetchModelPlaza(ctx, d, &channel)
		if syncErr != nil {
			item.Error = syncErr.Error()
			out.Failed++
			failed = append(failed, channel.Name+": "+syncErr.Error())
			out.Items = append(out.Items, item)
			continue
		}
		rows := buildUpstreamModelRows(channel, plaza)
		if saveErr := d.UpstreamModels.ReplaceChannel(channel.ID, rows); saveErr != nil {
			item.Error = saveErr.Error()
			out.Failed++
			failed = append(failed, channel.Name+": "+saveErr.Error())
			out.Items = append(out.Items, item)
			continue
		}
		item.Groups = plaza.Groups
		item.Models = len(rows)
		out.OK++
		out.Saved += len(rows)
		out.Items = append(out.Items, item)
	}
	out.Elapsed = time.Since(started).Round(time.Millisecond).String()
	var runErr error
	if len(failed) > 0 {
		runErr = errors.New(strings.Join(failed, "; "))
	}
	recordModelPlazaAutoSyncRun(started, out.Saved, runErr)
	return out, runErr
}

func ohlaoSyncUpstreamModels(c *gin.Context, d *Deps) {
	channelIDs := parseOHLaoChannelIDs(c.Query("channel_ids"))
	out, runErr := RunOHLaoModelPlazaSync(c.Request.Context(), d, channelIDs)
	if runErr != nil && out == nil {
		fail(c, http.StatusInternalServerError, runErr)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoFetchModelPlaza(ctx context.Context, d *Deps, channel *storage.Channel) (*connector.ModelPlazaResult, error) {
	channelCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	resolved, conn, err := channelservice.PrepareConnector(channelCtx, d.ChannelSvc, channel)
	if err != nil {
		return nil, err
	}
	getter, ok := conn.(connector.ModelPlazaGetter)
	if !ok {
		return nil, errors.New("connector does not support model plaza")
	}
	session, sessErr := d.ChannelSvc.EnsureSession(channelCtx, channel, resolved, conn)
	if sessErr != nil {
		// NewAPI 的 /api/pricing 与 Sub2API 的 /api/v1/model-plaza 多为公开接口，凭据过期不应阻断抓取。
		if channel.Type != storage.ChannelTypeNewAPI && channel.Type != storage.ChannelTypeSub2API {
			return nil, sessErr
		}
		session = nil
	}
	return getter.GetModelPlaza(channelCtx, resolved, session)
}

func buildUpstreamModelRows(channel storage.Channel, plaza *connector.ModelPlazaResult) []storage.UpstreamModel {
	if plaza == nil || len(plaza.Items) == 0 {
		return nil
	}
	now := time.Now()
	rows := make([]storage.UpstreamModel, 0, len(plaza.Items))
	seen := make(map[string]bool, len(plaza.Items))
	for _, item := range plaza.Items {
		key := item.GroupName + "\x00" + item.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		row := storage.UpstreamModel{
			ChannelID:       channel.ID,
			ChannelName:     channel.Name,
			SiteURL:         channel.SiteURL,
			GroupName:       item.GroupName,
			GroupID:         item.GroupID,
			ModelName:       item.Name,
			Platform:        item.Platform,
			Description:     item.Description,
			Vendor:          item.Vendor,
			BillingMode:     item.BillingMode,
			BillingExpr:     item.BillingExpr,
			Endpoints:       joinOHLaoList(item.Endpoints),
			Groups:          joinOHLaoList(item.Groups),
			InputPrice:      item.InputPrice,
			OutputPrice:     item.OutputPrice,
			CacheReadPrice:  item.CacheReadPrice,
			CacheWritePrice: item.CacheWritePrice,
			PerRequestPrice: item.PerRequestPrice,
			ModelRatio:      item.ModelRatio,
			CompletionRatio: item.CompletionRatio,
			ModelPrice:      item.ModelPrice,
			QuotaType:       item.QuotaType,
			PricingJSON:     encodeOHLaoJSON(item.Pricing),
			OfficialJSON:    encodeOHLaoJSON(item.Official),
			RawJSON:         encodeOHLaoJSON(item.Raw),
			FetchedAt:       now,
		}
		row.Category, row.BillingKind = storage.ClassifyUpstreamModel(&row)
		rows = append(rows, row)
	}
	return rows
}

func ohlaoListUpstreamModels(c *gin.Context, d *Deps) {
	if d == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	filter := storage.UpstreamModelFilter{
		ChannelID:   parseOHLaoUint(c.Query("channel_id")),
		Group:       c.Query("group"),
		Query:       c.Query("q"),
		Vendor:      c.Query("vendor"),
		Category:    c.Query("category"),
		BillingKind: c.Query("billing"),
		Limit:       int(parseOHLaoUint(c.Query("limit"))),
		Offset:      int(parseOHLaoUint(c.Query("offset"))),
	}
	rows, total, err := d.UpstreamModels.List(filter)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": rows, "total": total}})
}

func ohlaoUpstreamModelGroups(c *gin.Context, d *Deps) {
	if d == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	channelID := parseOHLaoUint(c.Query("channel_id"))
	groups, err := d.UpstreamModels.GroupSummary(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	vendors, err := d.UpstreamModels.VendorSummary(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	categories, billings, err := d.UpstreamModels.FacetSummary(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	var lastSync any
	if at, syncErr := d.UpstreamModels.LastFetchedAt(channelID); syncErr == nil && !at.IsZero() {
		lastSync = at
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"groups":     groups,
		"vendors":    vendors,
		"categories": categories,
		"billings":   billings,
		"lastSyncAt": lastSync,
		"autoSync":   modelPlazaAutoSyncSnapshot(),
	}})
}

func parseOHLaoChannelIDs(raw string) map[uint]bool {
	out := map[uint]bool{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			out[uint(id)] = true
		}
	}
	return out
}

func parseOHLaoUint(raw string) uint {
	if id, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64); err == nil {
		return uint(id)
	}
	return 0
}

func joinOHLaoList(values []string) string {
	if len(values) == 0 {
		return ""
	}
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	return strings.Join(cleaned, ",")
}

func encodeOHLaoJSON(value map[string]any) string {
	if value == nil {
		return ""
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}
