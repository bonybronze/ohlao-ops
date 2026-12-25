package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func registerUpstreamModels(g *gin.RouterGroup, d *Deps) {
	g.POST("/ohlao/upstream-models/sync", func(c *gin.Context) { ohlaoSyncUpstreamModels(c, d) })
	g.GET("/ohlao/upstream-models", func(c *gin.Context) { ohlaoListUpstreamModels(c, d) })
	g.GET("/ohlao/upstream-models/aggregated", func(c *gin.Context) { ohlaoListAggregatedUpstreamModels(c, d) })
	g.GET("/ohlao/upstream-models/changes", func(c *gin.Context) { ohlaoListUpstreamModelChanges(c, d) })
	g.GET("/ohlao/upstream-models/groups", func(c *gin.Context) { ohlaoUpstreamModelGroups(c, d) })
	g.POST("/ohlao/upstream-models/pricing-sync/preview", func(c *gin.Context) { ohlaoPreviewModelPricingSync(c, d) })
	g.POST("/ohlao/upstream-models/pricing-sync/apply", func(c *gin.Context) { ohlaoApplyModelPricingSync(c, d) })
}

type upstreamModelSyncItem struct {
	ChannelID   uint                             `json:"channel_id"`
	ChannelName string                           `json:"channel_name"`
	Supported   bool                             `json:"supported"`
	Status      string                           `json:"status"` // ok | not_enabled | unsupported | skipped | failed
	Groups      int                              `json:"groups"`
	Models      int                              `json:"models"`
	Diff        storage.UpstreamModelDiffSummary `json:"diff"`
	Error       string                           `json:"error,omitempty"`
}

type upstreamModelSyncResult struct {
	OK         int                              `json:"ok"`
	Failed     int                              `json:"failed"`
	Skipped    int                              `json:"skipped"`
	NotEnabled []string                         `json:"not_enabled,omitempty"`
	Saved      int                              `json:"saved"`
	Diff       storage.UpstreamModelDiffSummary `json:"diff"`
	Items      []upstreamModelSyncItem          `json:"items"`
	Elapsed    string                           `json:"elapsed"`
}

const modelPlazaNotEnabledTTL = 24 * time.Hour

var modelPlazaNotEnabledCache struct {
	mu    sync.RWMutex
	until map[uint]time.Time
}

func markModelPlazaNotEnabled(channelID uint) {
	modelPlazaNotEnabledCache.mu.Lock()
	defer modelPlazaNotEnabledCache.mu.Unlock()
	if modelPlazaNotEnabledCache.until == nil {
		modelPlazaNotEnabledCache.until = map[uint]time.Time{}
	}
	modelPlazaNotEnabledCache.until[channelID] = time.Now().Add(modelPlazaNotEnabledTTL)
}

func clearModelPlazaNotEnabled(channelID uint) {
	modelPlazaNotEnabledCache.mu.Lock()
	defer modelPlazaNotEnabledCache.mu.Unlock()
	delete(modelPlazaNotEnabledCache.until, channelID)
}

func isModelPlazaNotEnabledCached(channelID uint) bool {
	modelPlazaNotEnabledCache.mu.RLock()
	defer modelPlazaNotEnabledCache.mu.RUnlock()
	if until, ok := modelPlazaNotEnabledCache.until[channelID]; ok && time.Now().Before(until) {
		return true
	}
	return false
}

// modelPlazaAutoSyncState 供页面展示「自动抓取」状态；由 appserver 在启动时注入配置，
// 由调度器在每次运行后更新结果。
type modelPlazaAutoSyncState struct {
	mu           sync.Mutex
	Enabled      bool   `json:"enabled"`
	Cron         string `json:"cron,omitempty"`
	IntervalText string `json:"intervalText,omitempty"`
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

var plazaRuns = map[string]gin.H{}

func recordModelPlazaAutoSyncRun(owner string, at time.Time, saved int, diff storage.UpstreamModelDiffSummary, notEnabled []string, runErr error) {
	modelPlazaAutoSync.mu.Lock()
	defer modelPlazaAutoSync.mu.Unlock()
	msg := ""
	if runErr != nil {
		msg = runErr.Error()
	}
	plazaRuns[owner] = gin.H{"lastRunAt": at, "lastSaved": saved, "lastDiff": diff, "lastError": msg, "notEnabledChannels": append([]string{}, notEnabled...)}
}
func modelPlazaAutoSyncSnapshot(owner string) gin.H {
	modelPlazaAutoSync.mu.Lock()
	defer modelPlazaAutoSync.mu.Unlock()
	out := gin.H{"enabled": modelPlazaAutoSync.Enabled, "cron": modelPlazaAutoSync.Cron, "intervalText": modelPlazaAutoSync.IntervalText, "lastSaved": 0, "lastDiff": storage.UpstreamModelDiffSummary{}, "notEnabledChannels": []string{}}
	for k, v := range plazaRuns[owner] {
		out[k] = v
	}
	return out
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
// 采用有界并发（避免单个慢上游阻塞整批）、默认跳过未开启监控渠道、
// 对上游明确返回 404/not_enabled 的渠道优雅降级并记 24h 负缓存，不再触发系统失败告警。
func RunOHLaoModelPlazaSync(ctx context.Context, d *Deps, channelIDs map[uint]bool) (*upstreamModelSyncResult, error) {
	if d == nil || d.Channels == nil || d.ChannelSvc == nil || d.UpstreamModels == nil {
		return nil, errors.New("ops services are not configured")
	}
	if contextOwner(ctx) == "main" {
		invalidateLocalSub2StandardPricingCache()
	}
	started := time.Now()
	channels, err := d.Channels.ForInstance(contextOwner(ctx)).List()
	if err != nil {
		return nil, err
	}

	isManual := len(channelIDs) > 0
	targets := make([]storage.Channel, 0, len(channels))
	for i := range channels {
		ch := channels[i]
		if isManual {
			if !channelIDs[ch.ID] {
				continue
			}
		} else if !ch.MonitorEnabled {
			continue
		}
		targets = append(targets, ch)
	}

	out := &upstreamModelSyncResult{
		Items:      make([]upstreamModelSyncItem, len(targets)),
		NotEnabled: []string{},
	}

	const maxWorkers = 4
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup

	for idx, ch := range targets {
		wg.Add(1)
		go func(i int, channel storage.Channel) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			item := upstreamModelSyncItem{
				ChannelID:   channel.ID,
				ChannelName: channel.Name,
				Status:      "failed",
			}
			conn, connErr := connector.For(connector.ChannelType(channel.Type))
			if connErr != nil {
				item.Error = connErr.Error()
				out.Items[i] = item
				return
			}
			if _, ok := conn.(connector.ModelPlazaGetter); !ok {
				item.Status = "unsupported"
				item.Error = "connector does not support model plaza"
				out.Items[i] = item
				return
			}
			item.Supported = true

			// 自动巡检命中 24h 负缓存时直接跳过，避免每小时重复请求未开广场的上游；手动指定渠道可主动重试。
			if !isManual && isModelPlazaNotEnabledCached(channel.ID) {
				item.Status = "not_enabled"
				item.Error = "上游未开启模型广场（已自动跳过）"
				out.Items[i] = item
				return
			}

			plaza, syncErr := ohlaoFetchModelPlaza(ctx, d, &channel)
			if syncErr != nil {
				if connector.IsUnsupportedError(syncErr) {
					markModelPlazaNotEnabled(channel.ID)
					item.Status = "not_enabled"
					item.Error = "上游未开启模型广场"
					out.Items[i] = item
					return
				}
				item.Error = syncErr.Error()
				out.Items[i] = item
				return
			}
			clearModelPlazaNotEnabled(channel.ID)

			rows, validationErr := completePlazaRows(channel, plaza)
			if validationErr != nil {
				item.Status = "failed"
				item.Error = validationErr.Error()
				out.Items[i] = item
				return
			}
			diff, saveErr := d.UpstreamModels.ReplaceChannelWithDiff(channel.ID, rows)
			if saveErr != nil {
				item.Error = saveErr.Error()
				out.Items[i] = item
				return
			}
			item.Status = "ok"
			item.Groups = plaza.Groups
			item.Models = len(rows)
			item.Diff = diff
			out.Items[i] = item
		}(idx, ch)
	}
	wg.Wait()

	var failed []string
	var linkedAlertParts []string
	for _, item := range out.Items {
		switch item.Status {
		case "ok":
			out.OK++
			out.Saved += item.Models
			out.Diff.Add(item.Diff)
			if item.Diff.PriceUp > 0 || item.Diff.Removed > 0 {
				linkedAlertParts = append(linkedAlertParts, fmt.Sprintf("%s（涨价 %d / 下架 %d）", item.ChannelName, item.Diff.PriceUp, item.Diff.Removed))
			}
		case "not_enabled":
			out.Skipped++
			out.NotEnabled = append(out.NotEnabled, item.ChannelName)
		case "unsupported", "skipped":
			out.Skipped++
		default:
			out.Failed++
			failed = append(failed, item.ChannelName+": "+item.Error)
		}
	}
	sort.Strings(out.NotEnabled)

	out.Elapsed = time.Since(started).Round(time.Millisecond).String()
	var runErr error
	if len(failed) > 0 {
		runErr = errors.New(strings.Join(failed, "; "))
	}
	recordModelPlazaAutoSyncRun(contextOwner(ctx), started, out.Saved, out.Diff, out.NotEnabled, runErr)

	// 闭环联动：检测到上游涨价或下架且涉及我方已接入渠道分组时，通过既有 EventModelCatalogDrift 发送单条聚合提醒。
	if len(linkedAlertParts) > 0 && d.Dispatcher != nil {
		dispatchModelPlazaDriftAlert(ctx, d, linkedAlertParts, out.Diff)
	}
	return out, runErr
}

func dispatchModelPlazaDriftAlert(ctx context.Context, d *Deps, parts []string, diff storage.UpstreamModelDiffSummary) {
	if d == nil || d.Dispatcher == nil || d.UpstreamModels == nil {
		return
	}
	// 仅当存在与我方已接入（KeyStatus == "linked"）的报价发生涨价或下架，或本次涨价/下架数显著时发送，避免无关噪声。
	lctx := loadModelPlazaContext(ctx, d)
	if len(lctx.ByGroupID) == 0 && len(lctx.ByGroup) == 0 {
		return
	}
	recentRows, err := d.UpstreamModels.ForInstance(contextOwner(ctx)).ListAll(storage.UpstreamModelFilter{ChangeStatus: storage.ModelChangePriceUp})
	linkedPriceUp := 0
	if err == nil {
		for _, r := range recentRows {
			off := enrichUpstreamModelOffer(r, lctx)
			if off.KeyStatus == "linked" {
				linkedPriceUp++
			}
		}
	}
	if linkedPriceUp == 0 && diff.Removed == 0 {
		return
	}
	subject := fmt.Sprintf("上游模型广场检测到价格/目录异动（涨价 %d · 下架 %d）", diff.PriceUp, diff.Removed)
	body := fmt.Sprintf("涉及渠道：%s。其中命中我方已接入本站分组的涨价条目 %d 条，请前往「上游模型广场 → 近期异动」核查。", strings.Join(parts, "、"), linkedPriceUp)
	_ = d.Dispatcher.Dispatch(ctx, notify.Message{
		Event:      storage.EventModelCatalogDrift,
		Severity:   notify.SeverityP1,
		Subject:    subject,
		Body:       body,
		DeepLink:   "/channels/models?view=changes",
		ActionHint: "前往上游模型广场核查涨价/下架渠道",
	})
}

func ohlaoSyncUpstreamModels(c *gin.Context, d *Deps) {
	channelIDs := parseOHLaoChannelIDs(c.Query("channel_ids"))
	for id := range channelIDs {
		if _, err := d.Channels.ForInstance(requestOwner(c)).FindByID(id); err != nil {
			fail(c, 404, errors.New("当前主站没有此渠道"))
			return
		}
	}
	out, runErr := RunOHLaoModelPlazaSync(c.Request.Context(), d, channelIDs)
	if runErr != nil && out == nil {
		fail(c, http.StatusInternalServerError, runErr)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func ohlaoFetchModelPlaza(ctx context.Context, d *Deps, channel *storage.Channel) (*connector.ModelPlazaResult, error) {
	channelCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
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
	result, err := getter.GetModelPlaza(channelCtx, resolved, session)
	if err == nil && channel.Type == storage.ChannelTypeSub2API {
		augmentSub2ModelPlazaFromKeys(channelCtx, d, channel, result)
	}
	return result, err
}

func completePlazaRows(channel storage.Channel, plaza *connector.ModelPlazaResult) ([]storage.UpstreamModel, error) {
	if plaza == nil || !plaza.Complete || len(plaza.Items) == 0 || plaza.Models != len(plaza.Items) {
		return nil, errors.New("模型广场数据不完整或为空，已保留上次目录")
	}
	rows := buildUpstreamModelRows(channel, plaza)
	if len(rows) == 0 {
		return nil, errors.New("模型广场无有效模型记录，已保留上次目录")
	}
	return rows, nil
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
		storage.NormalizeUpstreamModelRow(&row)
		rows = append(rows, row)
	}
	return rows
}

// =========================================================================
// 渠道折扣折算、全网密钥池实时联动与跨渠道聚合比价引擎
// =========================================================================

type plazaChannelMeta struct {
	Channel        storage.Channel
	ExchangeFactor float64
}

type plazaGroupKeyLink struct {
	KeyCount           int
	ActiveKeyCount     int
	LinkedAccountCount int
	LinkedGroupCount   int
	StandbyCount       int
	HealthFlag         string
	KeyNames           []string
	accountSet         map[int64]bool
	groupSet           map[int64]bool
}

type plazaLinkageContext struct {
	Channels         map[uint]plazaChannelMeta
	ByGroupID        map[string]*plazaGroupKeyLink
	ByGroup          map[string]*plazaGroupKeyLink
	LocalRefs        map[string]modelStandardReference
	DefaultCNYPerUSD float64
}

// EnrichedUpstreamModelOffer 附带上游标准价对照官价、国模换算口径与全网密钥池/Sub2API 联动状态的单条报价。
type EnrichedUpstreamModelOffer struct {
	storage.UpstreamModel
	ChannelType             string   `json:"channel_type"`
	ChannelBalance          *float64 `json:"channel_balance,omitempty"`
	ChannelDiscountRate     float64  `json:"channel_discount_rate"`
	ChannelExchangeFactor   float64  `json:"channel_exchange_factor"`
	EffectiveGroupRatio     float64  `json:"effective_group_ratio"`
	EffectiveMultiplier     float64  `json:"effective_multiplier"`
	StandardInputPer1M      float64  `json:"standard_input_per_1m"`
	StandardOutputPer1M     float64  `json:"standard_output_per_1m"`
	IsDefaultOfficial       bool     `json:"is_default_official"`
	ReferenceInputPer1M     float64  `json:"reference_input_per_1m"`
	ReferenceOutputPer1M    float64  `json:"reference_output_per_1m"`
	ReferenceSource         string   `json:"reference_source,omitempty"`
	PriceVsOfficialStatus   string   `json:"price_vs_official_status"`
	PriceVsOfficialDeltaPct float64  `json:"price_vs_official_delta_pct"`
	PriceVsOfficialNote     string   `json:"price_vs_official_note,omitempty"`
	StandardPriceMultiplier float64  `json:"standard_price_multiplier"`
	EffectiveOfficialRatio  float64  `json:"effective_official_ratio"`
	IsCNModel               bool     `json:"is_cn_model"`
	CNConversionMode        string   `json:"cn_conversion_mode,omitempty"`
	EffectiveInputPer1M     float64  `json:"effective_input_per_1m"`
	EffectiveOutputPer1M    float64  `json:"effective_output_per_1m"`
	OfficialInputPer1M      float64  `json:"official_input_per_1m"`
	OfficialOutputPer1M     float64  `json:"official_output_per_1m"`
	EffectiveUnitPrice      float64  `json:"effective_unit_price"`
	PriceCurrency           string   `json:"price_currency"`
	ComparablePrice         float64  `json:"comparable_price"`
	IsCheapest              bool     `json:"is_cheapest"`
	KeyStatus               string   `json:"key_status"` // linked / has_key / none
	KeyCount                int      `json:"key_count"`
	LinkedAccountCount      int      `json:"linked_account_count"`
	LinkedGroupCount        int      `json:"linked_group_count"`
	StandbyCount            int      `json:"standby_count"`
	KeyHealthFlag           string   `json:"key_health_flag,omitempty"`
	KeyNames                []string `json:"key_names,omitempty"`
}

// AggregatedUpstreamModel 按模型名聚合跨渠道、跨分组的标准价对照与比价实体。
type AggregatedUpstreamModel struct {
	ModelKey             string                           `json:"model_key"`
	ModelName            string                           `json:"model_name"`
	Category             string                           `json:"category"`
	Vendor               string                           `json:"vendor"`
	BillingKind          string                           `json:"billing_kind"`
	IsCNModel            bool                             `json:"is_cn_model"`
	CNConversionMode     string                           `json:"cn_conversion_mode,omitempty"`
	ReferenceInputPer1M  float64                          `json:"reference_input_per_1m"`
	ReferenceOutputPer1M float64                          `json:"reference_output_per_1m"`
	ReferenceSource      string                           `json:"reference_source,omitempty"`
	HasPriceMismatch     bool                             `json:"has_price_mismatch"`
	MismatchOfferCount   int                              `json:"mismatch_offer_count"`
	MismatchChannels     []string                         `json:"mismatch_channels,omitempty"`
	ChannelCount         int                              `json:"channel_count"`
	GroupCount           int                              `json:"group_count"`
	OfferCount           int                              `json:"offer_count"`
	Channels             []string                         `json:"channels"`
	LinkedOfferCount     int                              `json:"linked_offer_count"`
	KeyOfferCount        int                              `json:"key_offer_count"`
	LinkageStatus        string                           `json:"linkage_status"` // linked / has_key / none
	BestOfferUnlinked    bool                             `json:"best_offer_unlinked"`
	HasChange            bool                             `json:"has_change"`
	PrimaryChange        string                           `json:"primary_change,omitempty"`
	ChangeCounts         storage.UpstreamModelDiffSummary `json:"change_counts"`
	LatestChangedAt      *time.Time                       `json:"latest_changed_at,omitempty"`
	BestOffer            *EnrichedUpstreamModelOffer      `json:"best_offer,omitempty"`
	PriceSpreadRatio     float64                          `json:"price_spread_ratio"`
	Offers               []EnrichedUpstreamModelOffer     `json:"offers"`
}

func loadModelPlazaContext(ctx context.Context, d *Deps) plazaLinkageContext {
	out := plazaLinkageContext{
		Channels:  map[uint]plazaChannelMeta{},
		ByGroupID: map[string]*plazaGroupKeyLink{},
		ByGroup:   map[string]*plazaGroupKeyLink{},
	}
	if d == nil {
		return out
	}
	if contextOwner(ctx) == "main" {
		out.LocalRefs = loadLocalSub2StandardPricing(ctx, d, false)
	}
	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()
	if defaultQuotaCNY > 0 {
		out.DefaultCNYPerUSD = defaultQuotaCNY
	} else {
		out.DefaultCNYPerUSD = 7.2
	}
	if d.Channels != nil {
		if list, err := d.Channels.ForInstance(contextOwner(ctx)).List(); err == nil {
			for _, ch := range list {
				qRate := effectiveChannelQuotaCNYRate(ch, defaultQuotaCNY)
				factor := effectiveChannelDiscountRate(ch.DiscountRate)
				if localQuotaCNY > 0 {
					factor = qRate / localQuotaCNY
				}
				factor *= connector.RechargeCostFactor(ch.RechargeMultiplier, ch.RechargeMultiplierMode)
				if factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
					factor = 1
				}
				out.Channels[ch.ID] = plazaChannelMeta{
					Channel:        ch,
					ExchangeFactor: math.Round(factor*10000) / 10000,
				}
			}
		}
	}
	if d.DB != nil {
		var snaps []storage.OHLaoUpstreamKeySnapshot
		links, _ := newAPIKeyLinks(ctx, d)
		if err := storage.InstanceRows(d.DB.WithContext(ctx), contextOwner(ctx)).Find(&snaps).Error; err == nil {
			for _, snap := range snaps {
				if snap.UpstreamStatus == -1 || snap.HealthFlag == "removed" {
					continue
				}
				linkedAccs := parseJSONInt64Slice(snap.LinkedAccountIDsJSON)
				linkedGrps := parseJSONInt64Slice(snap.LinkedGroupIDsJSON)
				if contextOwner(ctx) != "main" {
					link := links[upstreamKeyRef{snap.ChannelID, snap.UpstreamKeyID}]
					linkedAccs, linkedGrps, snap.StandbyApproved = link.Channels, link.groups, link.Ready
					if snap.HealthFlag != "disabled" {
						snap.HealthFlag = "ok"
					}
				}
				if snap.UpstreamGroupID > 0 {
					k := plazaGroupIDKey(snap.ChannelID, snap.UpstreamGroupID)
					accumulateGroupKeyLink(out.ByGroupID, k, snap, linkedAccs, linkedGrps)
				}
				if g := strings.ToLower(strings.TrimSpace(snap.UpstreamGroup)); g != "" {
					k := plazaGroupNameKey(snap.ChannelID, g)
					accumulateGroupKeyLink(out.ByGroup, k, snap, linkedAccs, linkedGrps)
				}
			}
		}
	}
	return out
}

func plazaGroupIDKey(channelID uint, groupID int64) string {
	return strconv.FormatUint(uint64(channelID), 10) + "#" + strconv.FormatInt(groupID, 10)
}

func plazaGroupNameKey(channelID uint, lowerGroup string) string {
	return strconv.FormatUint(uint64(channelID), 10) + ":" + lowerGroup
}

func accumulateGroupKeyLink(bucket map[string]*plazaGroupKeyLink, key string, snap storage.OHLaoUpstreamKeySnapshot, accs, grps []int64) {
	entry := bucket[key]
	if entry == nil {
		entry = &plazaGroupKeyLink{
			accountSet: map[int64]bool{},
			groupSet:   map[int64]bool{},
		}
		bucket[key] = entry
	}
	entry.KeyCount++
	if snap.UpstreamStatus == 1 {
		entry.ActiveKeyCount++
	}
	if snap.StandbyApproved {
		entry.StandbyCount++
	}
	for _, id := range accs {
		if id > 0 && !entry.accountSet[id] {
			entry.accountSet[id] = true
			entry.LinkedAccountCount++
		}
	}
	for _, id := range grps {
		if id > 0 && !entry.groupSet[id] {
			entry.groupSet[id] = true
			entry.LinkedGroupCount++
		}
	}
	if name := strings.TrimSpace(snap.KeyName); name != "" && len(entry.KeyNames) < 3 {
		entry.KeyNames = append(entry.KeyNames, name)
	}
	if plazaHealthSeverity(snap.HealthFlag) > plazaHealthSeverity(entry.HealthFlag) {
		entry.HealthFlag = snap.HealthFlag
	}
}

func plazaHealthSeverity(flag string) int {
	switch flag {
	case "inverted":
		return 5
	case "disabled":
		return 4
	case "thin_margin":
		return 3
	case "arbitrage":
		return 2
	case "ok":
		return 1
	default:
		return 0
	}
}

func enrichUpstreamModelOffer(row storage.UpstreamModel, lctx plazaLinkageContext) EnrichedUpstreamModelOffer {
	storage.NormalizeUpstreamModelRow(&row)
	offer := EnrichedUpstreamModelOffer{
		UpstreamModel:         row,
		ChannelDiscountRate:   1,
		ChannelExchangeFactor: 1,
		KeyStatus:             "none",
		PriceCurrency:         "USD",
	}

	if chMeta, ok := lctx.Channels[row.ChannelID]; ok {
		offer.ChannelType = string(chMeta.Channel.Type)
		offer.ChannelBalance = chMeta.Channel.LastBalance
		offer.ChannelDiscountRate = effectiveChannelDiscountRate(chMeta.Channel.DiscountRate)
		offer.ChannelExchangeFactor = chMeta.ExchangeFactor
	}

	// 关联全网密钥池快照（优先精确 group_id，次选分组名）
	var link *plazaGroupKeyLink
	if row.GroupID > 0 {
		link = lctx.ByGroupID[plazaGroupIDKey(row.ChannelID, row.GroupID)]
	}
	if link == nil && strings.TrimSpace(row.GroupName) != "" {
		link = lctx.ByGroup[plazaGroupNameKey(row.ChannelID, strings.ToLower(strings.TrimSpace(row.GroupName)))]
	}
	if link != nil {
		offer.KeyCount = link.KeyCount
		offer.LinkedAccountCount = link.LinkedAccountCount
		offer.LinkedGroupCount = link.LinkedGroupCount
		offer.StandbyCount = link.StandbyCount
		offer.KeyHealthFlag = link.HealthFlag
		offer.KeyNames = append([]string{}, link.KeyNames...)
		if link.LinkedAccountCount > 0 {
			offer.KeyStatus = "linked"
		} else if link.KeyCount > 0 {
			offer.KeyStatus = "has_key"
		}
	}

	gr := row.GroupRatio
	if gr <= 0 {
		gr = 1
	}
	offer.EffectiveGroupRatio = math.Round(gr*10000) / 10000
	factor := offer.ChannelExchangeFactor
	if factor <= 0 {
		factor = 1
	}

	// 提取官方价（若存在）
	if offRaw := strings.TrimSpace(row.OfficialJSON); offRaw != "" {
		var off struct {
			InputPrice  float64 `json:"input_price"`
			OutputPrice float64 `json:"output_price"`
		}
		if json.Unmarshal([]byte(offRaw), &off) == nil {
			if off.InputPrice > 0 {
				offer.OfficialInputPer1M = roundPrice(off.InputPrice * 1_000_000)
			}
			if off.OutputPrice > 0 {
				offer.OfficialOutputPer1M = roundPrice(off.OutputPrice * 1_000_000)
			}
		}
	}

	switch {
	case row.ModelPrice > 0:
		// 第三方媒体直价（人民币）或 NewAPI 固定按次价；ComparablePrice 统一换算为 USD 便于跨币种比价排序
		if offer.ChannelType == string(storage.ChannelTypeThirdPartyMedia) {
			offer.PriceCurrency = "CNY"
			offer.EffectiveUnitPrice = roundPrice(row.ModelPrice * offer.ChannelDiscountRate)
			cnyRate := lctx.DefaultCNYPerUSD
			if cnyRate <= 0 {
				cnyRate = 7.2
			}
			offer.ComparablePrice = roundPrice(offer.EffectiveUnitPrice / cnyRate)
		} else {
			offer.PriceCurrency = "USD"
			offer.EffectiveUnitPrice = roundPrice(row.ModelPrice * gr * factor)
			offer.ComparablePrice = offer.EffectiveUnitPrice
		}
		offer.EffectiveMultiplier = roundPrice(gr * factor)
	case row.PerRequestPrice > 0:
		offer.PriceCurrency = "USD"
		offer.EffectiveMultiplier = roundPrice(gr * factor)
		offer.EffectiveUnitPrice = roundPrice(row.PerRequestPrice * gr * factor)
		offer.ComparablePrice = offer.EffectiveUnitPrice
	case row.InputPrice > 0 || row.OutputPrice > 0:
		offer.PriceCurrency = "USD"
		offer.StandardInputPer1M = roundPrice(row.InputPrice * 1_000_000)
		offer.StandardOutputPer1M = roundPrice(row.OutputPrice * 1_000_000)
		offer.EffectiveMultiplier = roundPrice(gr * factor)
		offer.EffectiveInputPer1M = roundPrice(offer.StandardInputPer1M * gr * factor)
		offer.EffectiveOutputPer1M = roundPrice(offer.StandardOutputPer1M * gr * factor)
		offer.ComparablePrice = roundPrice(offer.EffectiveInputPer1M + offer.EffectiveOutputPer1M)
	case row.ModelRatio > 0:
		offer.PriceCurrency = "USD"
		offer.StandardInputPer1M = roundPrice(row.ModelRatio * 2)
		if row.CompletionRatio > 0 {
			offer.StandardOutputPer1M = roundPrice(offer.StandardInputPer1M * row.CompletionRatio)
		}
		offer.EffectiveMultiplier = roundPrice(row.ModelRatio * gr * factor)
		offer.EffectiveInputPer1M = roundPrice(offer.StandardInputPer1M * gr * factor)
		offer.EffectiveOutputPer1M = roundPrice(offer.StandardOutputPer1M * gr * factor)
		offer.ComparablePrice = roundPrice(offer.EffectiveInputPer1M + offer.EffectiveOutputPer1M)
	default:
		if strings.TrimSpace(row.BillingExpr) == "" && !isFreeModelName(row.ModelName) {
			offer.IsDefaultOfficial = true
		}
		if row.GroupRatio > 0 {
			offer.EffectiveMultiplier = roundPrice(row.GroupRatio * factor)
		}
	}
	return offer
}

func enrichAndEvaluateOffers(rows []storage.UpstreamModel, lctx plazaLinkageContext) ([]EnrichedUpstreamModelOffer, map[string]modelStandardReference) {
	enriched := make([]EnrichedUpstreamModelOffer, 0, len(rows))
	for _, row := range rows {
		enriched = append(enriched, enrichUpstreamModelOffer(row, lctx))
	}
	refs := buildModelReferenceMap(enriched, lctx.LocalRefs)
	for i := range enriched {
		key := storage.CanonicalUpstreamModelKey(enriched[i].ModelName)
		if ref, ok := refs[key]; ok {
			refCopy := ref
			evaluateOfferAgainstReference(&enriched[i], &refCopy)
		} else {
			evaluateOfferAgainstReference(&enriched[i], nil)
		}
	}
	return enriched, refs
}

func roundPrice(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1_000_000) / 1_000_000
}

func changePriority(status string) int {
	switch status {
	case storage.ModelChangePriceUp:
		return 4
	case storage.ModelChangePriceDown:
		return 3
	case storage.ModelChangeAdded:
		return 2
	case storage.ModelChangeChanged:
		return 1
	default:
		return 0
	}
}

func keyStatusSortRank(status string) int {
	switch status {
	case "linked":
		return 0
	case "has_key":
		return 1
	default:
		return 2
	}
}

func buildAggregatedUpstreamModels(rows []storage.UpstreamModel, lctx plazaLinkageContext) []AggregatedUpstreamModel {
	enrichedOffers, refs := enrichAndEvaluateOffers(rows, lctx)

	type bucket struct {
		modelKey      string
		nameCounts    map[string]int
		vendorCounts  map[string]int
		catCounts     map[string]int
		billingCounts map[string]int
		channelSet    map[string]bool
		groupSet      map[string]bool
		offers        []EnrichedUpstreamModelOffer
	}
	buckets := make(map[string]*bucket)
	keys := make([]string, 0)

	for _, offer := range enrichedOffers {
		mKey := storage.CanonicalUpstreamModelKey(offer.ModelName)
		if mKey == "" {
			continue
		}
		b := buckets[mKey]
		if b == nil {
			b = &bucket{
				modelKey:      mKey,
				nameCounts:    map[string]int{},
				vendorCounts:  map[string]int{},
				catCounts:     map[string]int{},
				billingCounts: map[string]int{},
				channelSet:    map[string]bool{},
				groupSet:      map[string]bool{},
			}
			buckets[mKey] = b
			keys = append(keys, mKey)
		}
		b.nameCounts[offer.ModelName]++
		if offer.Vendor != "" {
			b.vendorCounts[offer.Vendor]++
		}
		if offer.Category != "" {
			b.catCounts[offer.Category]++
		}
		if offer.BillingKind != "" {
			b.billingCounts[offer.BillingKind]++
		}
		if offer.ChannelName != "" {
			b.channelSet[offer.ChannelName] = true
		}
		b.groupSet[strconv.FormatUint(uint64(offer.ChannelID), 10)+":"+offer.GroupName] = true
		b.offers = append(b.offers, offer)
	}

	result := make([]AggregatedUpstreamModel, 0, len(keys))
	for _, k := range keys {
		b := buckets[k]
		sortOffersForComparison(b.offers)

		// 优先按等效官价倍率（涵盖默认官价行与标价行）标注最低价与价差倍数；兜底按固定单价 ComparablePrice
		minMetric, maxMetric := 0.0, 0.0
		useEffRatio := false
		for _, off := range b.offers {
			if off.EffectiveOfficialRatio > 0 {
				useEffRatio = true
				break
			}
		}
		for _, off := range b.offers {
			v := off.ComparablePrice
			if useEffRatio {
				v = off.EffectiveOfficialRatio
			}
			if v > 0 {
				if minMetric == 0 || v < minMetric {
					minMetric = v
				}
				if v > maxMetric {
					maxMetric = v
				}
			}
		}
		if minMetric > 0 {
			for i := range b.offers {
				v := b.offers[i].ComparablePrice
				if useEffRatio {
					v = b.offers[i].EffectiveOfficialRatio
				}
				if v > 0 && math.Abs(v-minMetric) <= 1e-6 {
					b.offers[i].IsCheapest = true
				}
			}
		}

		channels := make([]string, 0, len(b.channelSet))
		for chName := range b.channelSet {
			channels = append(channels, chName)
		}
		sort.Strings(channels)

		vendor := pickDominantKey(b.vendorCounts)
		modelName := pickDominantKey(b.nameCounts)
		agg := AggregatedUpstreamModel{
			ModelKey:      b.modelKey,
			ModelName:     modelName,
			Category:      pickDominantKey(b.catCounts),
			Vendor:        vendor,
			BillingKind:   pickDominantKey(b.billingCounts),
			IsCNModel:     isChineseVendorOrModel(vendor, modelName),
			ChannelCount:  len(channels),
			GroupCount:    len(b.groupSet),
			OfferCount:    len(b.offers),
			Channels:      channels,
			LinkageStatus: "none",
			Offers:        b.offers,
		}
		if ref, ok := refs[k]; ok {
			agg.ReferenceInputPer1M = ref.InputPer1M
			agg.ReferenceOutputPer1M = ref.OutputPer1M
			agg.ReferenceSource = ref.Source
			if ref.IsCNModel {
				agg.IsCNModel = true
			}
			agg.CNConversionMode = ref.CNConversionMode
		}
		if agg.IsCNModel && agg.CNConversionMode == "" {
			agg.CNConversionMode = CNConversion1To1
		}
		if minMetric > 0 && maxMetric > minMetric {
			agg.PriceSpreadRatio = math.Round((maxMetric/minMetric)*100) / 100
		}

		mismatchChSet := map[string]bool{}
		for i := range b.offers {
			off := b.offers[i]
			if isOfferPriceMismatch(off.PriceVsOfficialStatus) {
				agg.HasPriceMismatch = true
				agg.MismatchOfferCount++
				if off.ChannelName != "" {
					mismatchChSet[off.ChannelName] = true
				}
			}
			switch off.KeyStatus {
			case "linked":
				agg.LinkedOfferCount++
				agg.KeyOfferCount++
			case "has_key":
				agg.KeyOfferCount++
			}
			if off.ChangeStatus != "" {
				agg.HasChange = true
				switch off.ChangeStatus {
				case storage.ModelChangeAdded:
					agg.ChangeCounts.Added++
				case storage.ModelChangePriceUp:
					agg.ChangeCounts.PriceUp++
				case storage.ModelChangePriceDown:
					agg.ChangeCounts.PriceDown++
				case storage.ModelChangeChanged:
					agg.ChangeCounts.Changed++
				}
				if changePriority(off.ChangeStatus) > changePriority(agg.PrimaryChange) {
					agg.PrimaryChange = off.ChangeStatus
				}
				if off.ChangedAt != nil && (agg.LatestChangedAt == nil || off.ChangedAt.After(*agg.LatestChangedAt)) {
					ts := *off.ChangedAt
					agg.LatestChangedAt = &ts
				}
			}
		}
		if len(mismatchChSet) > 0 {
			for chName := range mismatchChSet {
				agg.MismatchChannels = append(agg.MismatchChannels, chName)
			}
			sort.Strings(agg.MismatchChannels)
		}

		if agg.LinkedOfferCount > 0 {
			agg.LinkageStatus = "linked"
		} else if agg.KeyOfferCount > 0 {
			agg.LinkageStatus = "has_key"
		}
		if len(b.offers) > 0 {
			best := b.offers[0]
			agg.BestOffer = &best
			if best.KeyStatus != "linked" && (best.EffectiveOfficialRatio > 0 || best.ComparablePrice > 0 || best.EffectiveMultiplier > 0) {
				agg.BestOfferUnlinked = true
			}
		}

		result = append(result, agg)
	}
	return result
}

func sortOffersForComparison(offers []EnrichedUpstreamModelOffer) {
	sort.SliceStable(offers, func(i, j int) bool {
		a, b := offers[i], offers[j]
		aHasRatio := a.EffectiveOfficialRatio > 0
		bHasRatio := b.EffectiveOfficialRatio > 0
		if aHasRatio != bHasRatio {
			return aHasRatio
		}
		if aHasRatio && math.Abs(a.EffectiveOfficialRatio-b.EffectiveOfficialRatio) > 1e-6 {
			return a.EffectiveOfficialRatio < b.EffectiveOfficialRatio
		}
		aHasPrice := a.ComparablePrice > 0
		bHasPrice := b.ComparablePrice > 0
		if aHasPrice != bHasPrice {
			return aHasPrice
		}
		if aHasPrice && math.Abs(a.ComparablePrice-b.ComparablePrice) > 1e-6 {
			return a.ComparablePrice < b.ComparablePrice
		}
		if rA, rB := keyStatusSortRank(a.KeyStatus), keyStatusSortRank(b.KeyStatus); rA != rB {
			return rA < rB
		}
		if a.ChannelName != b.ChannelName {
			return a.ChannelName < b.ChannelName
		}
		return a.GroupName < b.GroupName
	})
}

func pickDominantKey(counts map[string]int) string {
	bestKey := ""
	bestCount := -1
	for k, c := range counts {
		if c > bestCount || (c == bestCount && k < bestKey) {
			bestKey = k
			bestCount = c
		}
	}
	return bestKey
}

func ohlaoListUpstreamModels(c *gin.Context, d *Deps) {
	if d == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	filter := storage.UpstreamModelFilter{
		ChannelID:    parseOHLaoUint(c.Query("channel_id")),
		Group:        c.Query("group"),
		Query:        c.Query("q"),
		Vendor:       c.Query("vendor"),
		Category:     c.Query("category"),
		BillingKind:  c.Query("billing"),
		ChangeStatus: c.Query("change"),
		Limit:        int(parseOHLaoUint(c.Query("limit"))),
		Offset:       int(parseOHLaoUint(c.Query("offset"))),
	}
	linkage := strings.ToLower(strings.TrimSpace(c.Query("linkage")))
	priceCheck := strings.ToLower(strings.TrimSpace(c.Query("price_check")))
	sortBy := strings.ToLower(strings.TrimSpace(c.Query("sort")))
	lctx := loadModelPlazaContext(c.Request.Context(), d)

	// 单次读取本站构建全局官价对照并在内存中过滤，避免同一次请求扫两遍全表。
	allRows, err := d.UpstreamModels.ForInstance(requestOwner(c)).ListAll(storage.UpstreamModelFilter{})
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	allEnriched, _ := enrichAndEvaluateOffers(allRows, lctx)
	enriched := make([]EnrichedUpstreamModelOffer, 0, len(allEnriched))
	for _, off := range allEnriched {
		if !matchesRawModelFilter(off.UpstreamModel, filter) {
			continue
		}
		if !matchesOfferLinkage(off, linkage) || !matchesOfferPriceCheck(off, priceCheck) {
			continue
		}
		enriched = append(enriched, off)
	}
	switch sortBy {
	case "price_asc", "ratio_asc":
		sortOffersForComparison(enriched)
	case "mismatch_first":
		sort.SliceStable(enriched, func(i, j int) bool {
			mi, mj := isOfferPriceMismatch(enriched[i].PriceVsOfficialStatus), isOfferPriceMismatch(enriched[j].PriceVsOfficialStatus)
			if mi != mj {
				return mi
			}
			return math.Abs(enriched[i].PriceVsOfficialDeltaPct) > math.Abs(enriched[j].PriceVsOfficialDeltaPct)
		})
	case "changed_first":
		sort.SliceStable(enriched, func(i, j int) bool {
			pi, pj := changePriority(enriched[i].ChangeStatus), changePriority(enriched[j].ChangeStatus)
			if pi != pj {
				return pi > pj
			}
			return compareTimePtrDesc(enriched[i].ChangedAt, enriched[j].ChangedAt)
		})
	default:
		sort.SliceStable(enriched, func(i, j int) bool {
			if enriched[i].ChannelName != enriched[j].ChannelName {
				return enriched[i].ChannelName < enriched[j].ChannelName
			}
			if enriched[i].GroupName != enriched[j].GroupName {
				return enriched[i].GroupName < enriched[j].GroupName
			}
			return enriched[i].ModelName < enriched[j].ModelName
		})
	}
	total := len(enriched)
	limit := filter.Limit
	if limit <= 0 || limit > 2000 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": enriched[offset:end], "total": total}})
}

func matchesRawModelFilter(row storage.UpstreamModel, filter storage.UpstreamModelFilter) bool {
	if filter.ChannelID > 0 && row.ChannelID != filter.ChannelID {
		return false
	}
	if g := strings.TrimSpace(filter.Group); g != "" && row.GroupName != g {
		return false
	}
	if v := strings.TrimSpace(filter.Vendor); v != "" && !strings.EqualFold(row.Vendor, v) {
		return false
	}
	if cat := strings.TrimSpace(filter.Category); cat != "" && row.Category != cat {
		return false
	}
	if b := strings.TrimSpace(filter.BillingKind); b != "" && row.BillingKind != b {
		return false
	}
	if ch := strings.TrimSpace(filter.ChangeStatus); ch != "" && ch != "all" {
		if ch == "any" {
			if row.ChangeStatus == "" {
				return false
			}
		} else if row.ChangeStatus != ch {
			return false
		}
	}
	if kw := strings.ToLower(strings.TrimSpace(filter.Query)); kw != "" {
		terms := strings.Fields(kw)
		hay := strings.ToLower(row.ModelName + " " + row.Description + " " + row.Vendor + " " + row.ChannelName + " " + row.GroupName)
		for _, t := range terms {
			if !strings.Contains(hay, t) {
				return false
			}
		}
	}
	return true
}

func matchesOfferPriceCheck(off EnrichedUpstreamModelOffer, priceCheck string) bool {
	switch priceCheck {
	case "", "all":
		return true
	case "mismatch":
		return isOfferPriceMismatch(off.PriceVsOfficialStatus)
	case "mismatch_high":
		return off.PriceVsOfficialStatus == PriceVsOfficialHigh
	case "mismatch_low":
		return off.PriceVsOfficialStatus == PriceVsOfficialLow
	case "default_official":
		return off.IsDefaultOfficial
	case "cn_model":
		return off.IsCNModel
	default:
		return true
	}
}

func matchesAggregatedPriceCheck(agg AggregatedUpstreamModel, priceCheck string) bool {
	switch priceCheck {
	case "", "all":
		return true
	case "mismatch":
		return agg.HasPriceMismatch
	case "default_official":
		for _, off := range agg.Offers {
			if off.IsDefaultOfficial {
				return true
			}
		}
		return false
	case "cn_model":
		return agg.IsCNModel
	default:
		return true
	}
}

func matchesOfferLinkage(off EnrichedUpstreamModelOffer, linkage string) bool {
	switch linkage {
	case "", "all":
		return true
	case "linked":
		return off.KeyStatus == "linked"
	case "has_key":
		return off.KeyStatus == "has_key"
	case "unlinked", "opportunity":
		return off.KeyStatus != "linked"
	case "none":
		return off.KeyStatus == "none"
	default:
		return true
	}
}

func matchesAggregatedLinkage(agg AggregatedUpstreamModel, linkage string) bool {
	switch linkage {
	case "", "all":
		return true
	case "linked":
		return agg.LinkageStatus == "linked"
	case "has_key":
		return agg.LinkageStatus == "has_key"
	case "unlinked":
		return agg.LinkageStatus != "linked"
	case "opportunity":
		return agg.BestOfferUnlinked
	case "none":
		return agg.LinkageStatus == "none"
	default:
		return true
	}
}

func compareTimePtrDesc(a, b *time.Time) bool {
	if a == nil && b == nil {
		return false
	}
	if a != nil && b == nil {
		return true
	}
	if a == nil && b != nil {
		return false
	}
	return a.After(*b)
}

func ohlaoListAggregatedUpstreamModels(c *gin.Context, d *Deps) {
	if d == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	filter := storage.UpstreamModelFilter{
		ChannelID:    parseOHLaoUint(c.Query("channel_id")),
		Group:        c.Query("group"),
		Query:        c.Query("q"),
		Vendor:       c.Query("vendor"),
		Category:     c.Query("category"),
		BillingKind:  c.Query("billing"),
		ChangeStatus: c.Query("change"),
	}
	linkage := strings.ToLower(strings.TrimSpace(c.Query("linkage")))
	priceCheck := strings.ToLower(strings.TrimSpace(c.Query("price_check")))
	sortBy := strings.ToLower(strings.TrimSpace(c.Query("sort")))
	limit := int(parseOHLaoUint(c.Query("limit")))
	if limit <= 0 || limit > 500 {
		limit = 30
	}
	offset := int(parseOHLaoUint(c.Query("offset")))
	if offset < 0 {
		offset = 0
	}

	// 单次读取本站计算全局基准，再按筛选条件切出目标行构建聚合，防止任意过滤条件改变多渠道共识基准且避免二次扫表。
	allRows, err := d.UpstreamModels.ForInstance(requestOwner(c)).ListAll(storage.UpstreamModelFilter{})
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	lctx := loadModelPlazaContext(c.Request.Context(), d)
	_, globalRefs := enrichAndEvaluateOffers(allRows, lctx)
	lctx.LocalRefs = globalRefs

	rawRows := make([]storage.UpstreamModel, 0, len(allRows))
	for _, r := range allRows {
		if matchesRawModelFilter(r, filter) {
			rawRows = append(rawRows, r)
		}
	}
	aggregated := buildAggregatedUpstreamModels(rawRows, lctx)

	filtered := make([]AggregatedUpstreamModel, 0, len(aggregated))
	totalOffers := 0
	for _, agg := range aggregated {
		if !matchesAggregatedLinkage(agg, linkage) || !matchesAggregatedPriceCheck(agg, priceCheck) {
			continue
		}
		filtered = append(filtered, agg)
		totalOffers += agg.OfferCount
	}

	sortAggregatedModels(filtered, sortBy)

	total := len(filtered)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"items":        filtered[offset:end],
		"total":        total,
		"total_offers": totalOffers,
	}})
}

func sortAggregatedModels(items []AggregatedUpstreamModel, sortBy string) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch sortBy {
		case "changed_first":
			if a.HasChange != b.HasChange {
				return a.HasChange
			}
			pa, pb := changePriority(a.PrimaryChange), changePriority(b.PrimaryChange)
			if pa != pb {
				return pa > pb
			}
			if a.LatestChangedAt != nil || b.LatestChangedAt != nil {
				if a.LatestChangedAt != nil && b.LatestChangedAt != nil && !a.LatestChangedAt.Equal(*b.LatestChangedAt) {
					return a.LatestChangedAt.After(*b.LatestChangedAt)
				}
				if (a.LatestChangedAt != nil) != (b.LatestChangedAt != nil) {
					return a.LatestChangedAt != nil
				}
			}
			if a.ChannelCount != b.ChannelCount {
				return a.ChannelCount > b.ChannelCount
			}
			return a.ModelKey < b.ModelKey
		case "mismatch_first":
			if a.HasPriceMismatch != b.HasPriceMismatch {
				return a.HasPriceMismatch
			}
			if a.MismatchOfferCount != b.MismatchOfferCount {
				return a.MismatchOfferCount > b.MismatchOfferCount
			}
			if a.ChannelCount != b.ChannelCount {
				return a.ChannelCount > b.ChannelCount
			}
			return a.ModelKey < b.ModelKey
		case "price_asc", "ratio_asc":
			aRatio := 0.0
			if a.BestOffer != nil {
				aRatio = a.BestOffer.EffectiveOfficialRatio
			}
			bRatio := 0.0
			if b.BestOffer != nil {
				bRatio = b.BestOffer.EffectiveOfficialRatio
			}
			if (aRatio > 0) != (bRatio > 0) {
				return aRatio > 0
			}
			if aRatio > 0 && math.Abs(aRatio-bRatio) > 1e-6 {
				return aRatio < bRatio
			}
			return a.ModelKey < b.ModelKey
		case "spread_desc":
			if math.Abs(a.PriceSpreadRatio-b.PriceSpreadRatio) > 1e-4 {
				return a.PriceSpreadRatio > b.PriceSpreadRatio
			}
			if a.ChannelCount != b.ChannelCount {
				return a.ChannelCount > b.ChannelCount
			}
			return a.ModelKey < b.ModelKey
		case "name_asc":
			return a.ModelKey < b.ModelKey
		default:
			// 默认：多渠道覆盖优先，其次多报价，其次有异动，再按模型名
			if a.ChannelCount != b.ChannelCount {
				return a.ChannelCount > b.ChannelCount
			}
			if a.OfferCount != b.OfferCount {
				return a.OfferCount > b.OfferCount
			}
			if a.HasChange != b.HasChange {
				return a.HasChange
			}
			return a.ModelKey < b.ModelKey
		}
	})
}

func ohlaoListUpstreamModelChanges(c *gin.Context, d *Deps) {
	if d == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	filter := storage.UpstreamModelChangeFilter{
		ChannelID:  parseOHLaoUint(c.Query("channel_id")),
		ChangeType: c.Query("change_type"),
		Query:      c.Query("q"),
		Limit:      int(parseOHLaoUint(c.Query("limit"))),
		Offset:     int(parseOHLaoUint(c.Query("offset"))),
	}
	items, total, counts, err := d.UpstreamModels.ForInstance(requestOwner(c)).ListChanges(filter)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"items":  items,
		"total":  total,
		"counts": counts,
	}})
}

func ohlaoUpstreamModelGroups(c *gin.Context, d *Deps) {
	if d == nil || d.UpstreamModels == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	channelID := parseOHLaoUint(c.Query("channel_id"))
	groups, err := d.UpstreamModels.ForInstance(requestOwner(c)).GroupSummary(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	vendors, err := d.UpstreamModels.ForInstance(requestOwner(c)).VendorSummary(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	categories, billings, err := d.UpstreamModels.ForInstance(requestOwner(c)).FacetSummary(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	distinctModels, err := d.UpstreamModels.ForInstance(requestOwner(c)).DistinctModelCount(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	changeCounts, err := d.UpstreamModels.ForInstance(requestOwner(c)).ActiveChangeCounts(channelID)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	// 单次读取本站，在内存中复用构建全局基准、目标渠道聚合及各维度 KPI，消除重复全表查询，
	// 且 distinctModels 与按规范键聚合的条目数严格一致。
	linkedModels := 0
	opportunityModels := 0
	mismatchModels := 0
	mismatchOffers := 0
	totalOffers := 0
	localRefCount := 0
	if allRows, listErr := d.UpstreamModels.ForInstance(requestOwner(c)).ListAll(storage.UpstreamModelFilter{}); listErr == nil {
		lctx := loadModelPlazaContext(c.Request.Context(), d)
		localRefCount = len(lctx.LocalRefs)
		_, globalRefs := enrichAndEvaluateOffers(allRows, lctx)
		lctx.LocalRefs = globalRefs

		targetRows := allRows
		if channelID > 0 {
			targetRows = make([]storage.UpstreamModel, 0)
			for _, r := range allRows {
				if r.ChannelID == channelID {
					targetRows = append(targetRows, r)
				}
			}
		}
		totalOffers = len(targetRows)
		aggs := buildAggregatedUpstreamModels(targetRows, lctx)
		distinctModels = int64(len(aggs))
		for _, agg := range aggs {
			if agg.LinkageStatus == "linked" {
				linkedModels++
			}
			if agg.BestOfferUnlinked {
				opportunityModels++
			}
			if agg.HasPriceMismatch {
				mismatchModels++
				mismatchOffers += agg.MismatchOfferCount
			}
		}
	}

	var lastSync any
	if at, syncErr := d.UpstreamModels.ForInstance(requestOwner(c)).LastFetchedAt(channelID); syncErr == nil && !at.IsZero() {
		lastSync = at
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"groups":            groups,
		"vendors":           vendors,
		"categories":        categories,
		"billings":          billings,
		"distinctModels":    distinctModels,
		"totalOffers":       totalOffers,
		"linkedModels":      linkedModels,
		"opportunityModels": opportunityModels,
		"mismatchModels":    mismatchModels,
		"mismatchOffers":    mismatchOffers,
		"localRefCount":     localRefCount,
		"changeCounts":      changeCounts,
		"lastSyncAt":        lastSync,
		"autoSync":          modelPlazaAutoSyncSnapshot(requestOwner(c)),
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
