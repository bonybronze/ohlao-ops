package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

const (
	modelPricingSyncModeStandard  = "standard"
	modelPricingSyncModeEffective = "effective"
)

var resolveModelPricingGroupClient = resolveLocalGroupAdminClient

type modelPricingSyncRequest struct {
	TargetGroupID         int64    `json:"target_group_id"`
	ChannelID             uint     `json:"channel_id"`
	UpstreamGroup         string   `json:"upstream_group"`
	Models                []string `json:"models,omitempty"`
	PriceMode             string   `json:"price_mode"` // standard | effective
	OnlyMismatchOrMissing bool     `json:"only_mismatch_or_missing"`
}

type modelPricingValueView struct {
	BillingMode     string   `json:"billing_mode"` // token | per_request
	InputPer1M      *float64 `json:"input_per_1m,omitempty"`
	OutputPer1M     *float64 `json:"output_per_1m,omitempty"`
	CacheReadPer1M  *float64 `json:"cache_read_per_1m,omitempty"`
	CacheWritePer1M *float64 `json:"cache_write_per_1m,omitempty"`
	PerRequestPrice *float64 `json:"per_request_price,omitempty"`
}

type modelPricingSyncPreviewItem struct {
	ModelName               string                 `json:"model_name"`
	ChannelID               uint                   `json:"channel_id"`
	ChannelName             string                 `json:"channel_name"`
	UpstreamGroup           string                 `json:"upstream_group"`
	Platform                string                 `json:"platform,omitempty"`
	Category                string                 `json:"category,omitempty"`
	Status                  string                 `json:"status"` // add | update | unchanged | skipped
	Reason                  string                 `json:"reason,omitempty"`
	PriceVsOfficialStatus   string                 `json:"price_vs_official_status,omitempty"`
	PriceVsOfficialDeltaPct float64                `json:"price_vs_official_delta_pct,omitempty"`
	PriceVsOfficialNote     string                 `json:"price_vs_official_note,omitempty"`
	ReferenceSource         string                 `json:"reference_source,omitempty"`
	MismatchOrMissing       bool                   `json:"mismatch_or_missing"`
	Selected                bool                   `json:"selected"`
	EffectiveMultiplier     float64                `json:"effective_multiplier,omitempty"`
	Current                 *modelPricingValueView `json:"current,omitempty"`
	Proposed                *modelPricingValueView `json:"proposed,omitempty"`
	proposedEntry           *sub2api.GroupModelPricing
}

type modelPricingSyncSummary struct {
	Total             int `json:"total"`
	Add               int `json:"add"`
	Update            int `json:"update"`
	Unchanged         int `json:"unchanged"`
	Skipped           int `json:"skipped"`
	MismatchOrMissing int `json:"mismatch_or_missing"`
	SelectedCount     int `json:"selected_count"`
	PreservedExisting int `json:"preserved_existing"`
}

type modelPricingSyncTargetGroup struct {
	ID                   int64   `json:"id"`
	Name                 string  `json:"name"`
	Platform             string  `json:"platform,omitempty"`
	RateMultiplier       float64 `json:"rate_multiplier"`
	ExistingPricingCount int     `json:"existing_pricing_count"`
}

type modelPricingSyncPreviewResponse struct {
	TargetGroup           modelPricingSyncTargetGroup   `json:"target_group"`
	PriceMode             string                        `json:"price_mode"`
	OnlyMismatchOrMissing bool                          `json:"only_mismatch_or_missing"`
	Warnings              []string                      `json:"warnings,omitempty"`
	Summary               modelPricingSyncSummary       `json:"summary"`
	Items                 []modelPricingSyncPreviewItem `json:"items"`
}

type modelPricingSyncApplyResponse struct {
	TargetGroup       modelPricingSyncTargetGroup `json:"target_group"`
	PriceMode         string                      `json:"price_mode"`
	AppliedModels     []string                    `json:"applied_models"`
	AddedCount        int                         `json:"added_count"`
	UpdatedCount      int                         `json:"updated_count"`
	SkippedCount      int                         `json:"skipped_count"`
	TotalGroupEntries int                         `json:"total_group_entries"`
}

func normalizeModelPricingSyncMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), modelPricingSyncModeEffective) {
		return modelPricingSyncModeEffective
	}
	return modelPricingSyncModeStandard
}

func roundTokenPrice12(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return math.Round(v*1e12) / 1e12
}

func roundPer1M6(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return math.Round(v*1e6) / 1e6
}

func float64PtrIfPos(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return nil
	}
	out := v
	return &out
}

func floatPtrVal(p *float64) float64 {
	if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return 0
	}
	return *p
}

func approxEqualPrice(a, b float64) bool {
	if a <= 0 && b <= 0 {
		return true
	}
	if a <= 0 || b <= 0 {
		return false
	}
	diff := math.Abs(a - b)
	scale := math.Max(math.Abs(a), math.Abs(b))
	return diff <= 1e-11 || diff/scale <= 0.001 // <= 0.1%
}

func isOfferPriceMismatchStatus(status string) bool {
	switch status {
	case PriceVsOfficialHigh, PriceVsOfficialLow, PriceVsOfficialMixed:
		return true
	default:
		return false
	}
}

func existingGroupPricingForModel(entries []sub2api.GroupModelPricing, modelName string) *sub2api.GroupModelPricing {
	needle := strings.ToLower(strings.TrimSpace(modelName))
	if needle == "" {
		return nil
	}
	for i := range entries {
		for _, m := range entries[i].Models {
			if strings.ToLower(strings.TrimSpace(m)) == needle {
				cp := entries[i]
				return &cp
			}
		}
	}
	return nil
}

func groupPricingToView(p *sub2api.GroupModelPricing) *modelPricingValueView {
	if p == nil {
		return nil
	}
	mode := strings.ToLower(strings.TrimSpace(p.BillingMode))
	if mode == "" {
		if floatPtrVal(p.PerRequestPrice) > 0 && floatPtrVal(p.InputPrice) <= 0 && floatPtrVal(p.OutputPrice) <= 0 {
			mode = "per_request"
		} else {
			mode = "token"
		}
	}
	view := &modelPricingValueView{BillingMode: mode}
	if mode == "per_request" || mode == "image" || mode == "video" {
		if v := floatPtrVal(p.PerRequestPrice); v > 0 {
			view.PerRequestPrice = float64PtrIfPos(roundPer1M6(v))
		}
		return view
	}
	if v := floatPtrVal(p.InputPrice); v > 0 {
		view.InputPer1M = float64PtrIfPos(roundPer1M6(v * 1_000_000))
	}
	if v := floatPtrVal(p.OutputPrice); v > 0 {
		view.OutputPer1M = float64PtrIfPos(roundPer1M6(v * 1_000_000))
	}
	if v := floatPtrVal(p.CacheReadPrice); v > 0 {
		view.CacheReadPer1M = float64PtrIfPos(roundPer1M6(v * 1_000_000))
	}
	if v := floatPtrVal(p.CacheWritePrice); v > 0 {
		view.CacheWritePer1M = float64PtrIfPos(roundPer1M6(v * 1_000_000))
	}
	return view
}

func buildProposedGroupModelPricing(
	offer EnrichedUpstreamModelOffer,
	targetPlatform string,
	priceMode string,
	defaultCNYPerUSD float64,
) (*sub2api.GroupModelPricing, *modelPricingValueView, string) {
	platform := strings.TrimSpace(targetPlatform)
	if platform == "" {
		platform = strings.TrimSpace(offer.Platform)
	}
	gr := offer.EffectiveGroupRatio
	if gr <= 0 {
		gr = 1
	}
	exchangeFactor := offer.ChannelExchangeFactor
	if exchangeFactor <= 0 {
		exchangeFactor = 1
	}
	effScale := gr * exchangeFactor
	cnyRate := defaultCNYPerUSD
	if cnyRate <= 0 {
		cnyRate = 7.2
	}

	// 1. 按次 / 固定单价模型（PerRequestPrice 或 ModelPrice）
	if offer.PerRequestPrice > 0 || offer.ModelPrice > 0 {
		var perReq float64
		if offer.PerRequestPrice > 0 {
			if priceMode == modelPricingSyncModeEffective {
				perReq = roundPer1M6(offer.PerRequestPrice * effScale)
			} else {
				perReq = roundPer1M6(offer.PerRequestPrice)
			}
		} else {
			if strings.EqualFold(offer.PriceCurrency, "CNY") {
				if priceMode == modelPricingSyncModeEffective {
					perReq = roundPer1M6(offer.ComparablePrice)
				} else {
					perReq = roundPer1M6(offer.ModelPrice / cnyRate)
				}
			} else {
				if priceMode == modelPricingSyncModeEffective {
					perReq = roundPer1M6(offer.ModelPrice * effScale)
				} else {
					perReq = roundPer1M6(offer.ModelPrice)
				}
			}
		}
		if perReq <= 0 {
			return nil, nil, "上游单次价格无效，已跳过"
		}
		entry := &sub2api.GroupModelPricing{
			Platform:        platform,
			Models:          []string{strings.TrimSpace(offer.ModelName)},
			BillingMode:     "per_request",
			PerRequestPrice: float64PtrIfPos(perReq),
		}
		view := &modelPricingValueView{
			BillingMode:     "per_request",
			PerRequestPrice: float64PtrIfPos(perReq),
		}
		return entry, view, ""
	}

	// 2. 按 Token 计费模型（Sub2API Input/Output 或 NewAPI ModelRatio/CompletionRatio）
	if offer.StandardInputPer1M > 0 || offer.StandardOutputPer1M > 0 {
		in1M := offer.StandardInputPer1M
		out1M := offer.StandardOutputPer1M
		cacheRead1M := roundPer1M6(offer.CacheReadPrice * 1_000_000)
		cacheWrite1M := roundPer1M6(offer.CacheWritePrice * 1_000_000)

		if priceMode == modelPricingSyncModeEffective {
			in1M = roundPer1M6(in1M * effScale)
			out1M = roundPer1M6(out1M * effScale)
			cacheRead1M = roundPer1M6(cacheRead1M * effScale)
			cacheWrite1M = roundPer1M6(cacheWrite1M * effScale)
		}

		inTok := roundTokenPrice12(in1M / 1_000_000)
		outTok := roundTokenPrice12(out1M / 1_000_000)
		cacheReadTok := roundTokenPrice12(cacheRead1M / 1_000_000)
		cacheWriteTok := roundTokenPrice12(cacheWrite1M / 1_000_000)

		if inTok <= 0 && outTok <= 0 {
			return nil, nil, "上游 Token 单价无效，已跳过"
		}

		entry := &sub2api.GroupModelPricing{
			Platform:        platform,
			Models:          []string{strings.TrimSpace(offer.ModelName)},
			BillingMode:     "token",
			InputPrice:      float64PtrIfPos(inTok),
			OutputPrice:     float64PtrIfPos(outTok),
			CacheReadPrice:  float64PtrIfPos(cacheReadTok),
			CacheWritePrice: float64PtrIfPos(cacheWriteTok),
		}
		view := &modelPricingValueView{
			BillingMode:     "token",
			InputPer1M:      float64PtrIfPos(in1M),
			OutputPer1M:     float64PtrIfPos(out1M),
			CacheReadPer1M:  float64PtrIfPos(cacheRead1M),
			CacheWritePer1M: float64PtrIfPos(cacheWrite1M),
		}
		return entry, view, ""
	}

	if offer.IsDefaultOfficial {
		return nil, nil, "上游未单标模型价（默认沿用官价），无需覆盖"
	}
	if strings.TrimSpace(offer.BillingExpr) != "" {
		return nil, nil, "上游为表达式计费，暂不支持自动写入固定基准价"
	}
	return nil, nil, "上游无有效单模型基准价，已跳过"
}

func pricingViewsEqual(cur, prop *modelPricingValueView) bool {
	if cur == nil || prop == nil {
		return false
	}
	if cur.BillingMode != prop.BillingMode {
		return false
	}
	if prop.BillingMode == "per_request" {
		return approxEqualPrice(floatPtrVal(cur.PerRequestPrice), floatPtrVal(prop.PerRequestPrice))
	}
	if !approxEqualPrice(floatPtrVal(cur.InputPer1M), floatPtrVal(prop.InputPer1M)) {
		return false
	}
	if !approxEqualPrice(floatPtrVal(cur.OutputPer1M), floatPtrVal(prop.OutputPer1M)) {
		return false
	}
	if prop.CacheReadPer1M != nil && !approxEqualPrice(floatPtrVal(cur.CacheReadPer1M), floatPtrVal(prop.CacheReadPer1M)) {
		return false
	}
	if prop.CacheWritePer1M != nil && !approxEqualPrice(floatPtrVal(cur.CacheWritePer1M), floatPtrVal(prop.CacheWritePer1M)) {
		return false
	}
	return true
}

// mergeGroupModelPricing cleanly merges `updates` into `existing` while preserving all
// untouched models (including splitting multi-model entries so Sub2API's
// validateNoConflictingModels check never rejects a partial model update).
func mergeGroupModelPricing(existing []sub2api.GroupModelPricing, updates []sub2api.GroupModelPricing, defaultPlatform string) []sub2api.GroupModelPricing {
	targetSet := make(map[string]bool, len(updates))
	for _, u := range updates {
		for _, m := range u.Models {
			key := strings.ToLower(strings.TrimSpace(m))
			if key != "" {
				targetSet[key] = true
			}
		}
	}

	merged := make([]sub2api.GroupModelPricing, 0, len(existing)+len(updates))
	for _, item := range existing {
		keptModels := make([]string, 0, len(item.Models))
		for _, m := range item.Models {
			trimmed := strings.TrimSpace(m)
			if trimmed == "" {
				continue
			}
			if targetSet[strings.ToLower(trimmed)] {
				continue
			}
			keptModels = append(keptModels, trimmed)
		}
		if len(keptModels) == 0 {
			continue
		}
		cp := item
		cp.ID = 0
		cp.ChannelID = 0
		if strings.TrimSpace(cp.Platform) == "" {
			cp.Platform = defaultPlatform
		}
		cp.Models = keptModels
		merged = append(merged, cp)
	}

	for _, u := range updates {
		cp := u
		cp.ID = 0
		cp.ChannelID = 0
		if strings.TrimSpace(cp.Platform) == "" {
			cp.Platform = defaultPlatform
		}
		merged = append(merged, cp)
	}
	return merged
}

func buildModelPricingSyncPreview(ctx context.Context, d *Deps, in modelPricingSyncRequest) (*modelPricingSyncPreviewResponse, *sub2api.LocalGroup, error) {
	if d == nil || d.UpstreamModels == nil {
		return nil, nil, errors.New("上游模型服务未初始化")
	}
	if in.TargetGroupID <= 0 {
		return nil, nil, errors.New("请先选择目标 Sub2API 分组")
	}
	if in.ChannelID == 0 {
		return nil, nil, errors.New("请先选择来源上游渠道")
	}

	priceMode := normalizeModelPricingSyncMode(in.PriceMode)

	client, err := resolveModelPricingGroupClient(ctx, d)
	if err != nil {
		return nil, nil, err
	}
	targetGroup, err := client.GetLocalGroup(ctx, in.TargetGroupID)
	if err != nil {
		return nil, nil, err
	}

	filter := storage.UpstreamModelFilter{
		ChannelID: in.ChannelID,
		Group:     strings.TrimSpace(in.UpstreamGroup),
	}
	rows, err := d.UpstreamModels.ForInstance(contextOwner(ctx)).ListAll(filter)
	if err != nil {
		return nil, nil, err
	}

	lctx := loadModelPlazaContext(ctx, d)
	enriched, _ := enrichAndEvaluateOffers(rows, lctx)

	explicitModels := make(map[string]bool, len(in.Models))
	for _, m := range in.Models {
		if k := strings.ToLower(strings.TrimSpace(m)); k != "" {
			explicitModels[k] = true
		}
	}

	// Deduplicate by lowercase model name (keep first / best offer if upstream group omitted).
	selectedOffers := make([]EnrichedUpstreamModelOffer, 0, len(enriched))
	seenModel := make(map[string]bool, len(enriched))
	for _, off := range enriched {
		mKey := strings.ToLower(strings.TrimSpace(off.ModelName))
		if mKey == "" || seenModel[mKey] {
			continue
		}
		if len(explicitModels) > 0 && !explicitModels[mKey] {
			continue
		}
		seenModel[mKey] = true
		selectedOffers = append(selectedOffers, off)
	}

	items := make([]modelPricingSyncPreviewItem, 0, len(selectedOffers))
	summary := modelPricingSyncSummary{}
	touchedExistingModels := make(map[string]bool)

	for _, off := range selectedOffers {
		existing := existingGroupPricingForModel(targetGroup.ModelPricing, off.ModelName)
		curView := groupPricingToView(existing)
		propEntry, propView, skipReason := buildProposedGroupModelPricing(off, targetGroup.Platform, priceMode, lctx.DefaultCNYPerUSD)

		isMismatch := isOfferPriceMismatchStatus(off.PriceVsOfficialStatus)
		isMissingRef := off.ReferenceSource != RefSourceLocalSub2 && existing == nil
		mismatchOrMissing := isMismatch || isMissingRef

		item := modelPricingSyncPreviewItem{
			ModelName:               strings.TrimSpace(off.ModelName),
			ChannelID:               off.ChannelID,
			ChannelName:             off.ChannelName,
			UpstreamGroup:           off.GroupName,
			Platform:                off.Platform,
			Category:                off.Category,
			PriceVsOfficialStatus:   off.PriceVsOfficialStatus,
			PriceVsOfficialDeltaPct: off.PriceVsOfficialDeltaPct,
			PriceVsOfficialNote:     off.PriceVsOfficialNote,
			ReferenceSource:         off.ReferenceSource,
			MismatchOrMissing:       mismatchOrMissing,
			EffectiveMultiplier:     off.EffectiveMultiplier,
			Current:                 curView,
			Proposed:                propView,
			proposedEntry:           propEntry,
		}

		if propEntry == nil || propView == nil {
			item.Status = "skipped"
			item.Reason = skipReason
			summary.Skipped++
		} else if existing == nil {
			item.Status = "add"
			summary.Add++
		} else if pricingViewsEqual(curView, propView) {
			item.Status = "unchanged"
			summary.Unchanged++
		} else {
			item.Status = "update"
			summary.Update++
		}

		if mismatchOrMissing {
			summary.MismatchOrMissing++
		}

		if item.Status == "add" || item.Status == "update" {
			if !in.OnlyMismatchOrMissing || mismatchOrMissing {
				item.Selected = true
				summary.SelectedCount++
				if existing != nil {
					touchedExistingModels[strings.ToLower(item.ModelName)] = true
				}
			}
		}

		items = append(items, item)
	}

	// Count existing model entries in the target group that will be preserved untouched.
	existingModelSet := make(map[string]bool)
	for _, entry := range targetGroup.ModelPricing {
		for _, m := range entry.Models {
			if k := strings.ToLower(strings.TrimSpace(m)); k != "" {
				existingModelSet[k] = true
			}
		}
	}
	preserved := 0
	for k := range existingModelSet {
		if !touchedExistingModels[k] {
			preserved++
		}
	}
	summary.Total = len(items)
	summary.PreservedExisting = preserved

	sort.SliceStable(items, func(i, j int) bool {
		rank := func(s string) int {
			switch s {
			case "update":
				return 0
			case "add":
				return 1
			case "unchanged":
				return 2
			default:
				return 3
			}
		}
		if items[i].MismatchOrMissing != items[j].MismatchOrMissing {
			return items[i].MismatchOrMissing
		}
		if rank(items[i].Status) != rank(items[j].Status) {
			return rank(items[i].Status) < rank(items[j].Status)
		}
		return strings.ToLower(items[i].ModelName) < strings.ToLower(items[j].ModelName)
	})

	warnings := []string{}
	if priceMode == modelPricingSyncModeEffective && targetGroup.RateMultiplier > 0 && math.Abs(targetGroup.RateMultiplier-1.0) > 0.001 {
		warnings = append(warnings, fmt.Sprintf(
			"目标分组「%s」当前倍率为 %.4g×，写入「上游折后实价」后用户结算会再乘以 %.4g×；如需按折后实价直出建议将分组倍率设为 1×，或切回「上游标准价」",
			targetGroup.Name, targetGroup.RateMultiplier, targetGroup.RateMultiplier,
		))
	}
	if len(items) == 0 {
		warnings = append(warnings, "该上游渠道分组暂无可同步的模型报价，请先在模型广场抓取最新数据")
	}

	resp := &modelPricingSyncPreviewResponse{
		TargetGroup: modelPricingSyncTargetGroup{
			ID:                   targetGroup.ID,
			Name:                 targetGroup.Name,
			Platform:             targetGroup.Platform,
			RateMultiplier:       targetGroup.RateMultiplier,
			ExistingPricingCount: len(existingModelSet),
		},
		PriceMode:             priceMode,
		OnlyMismatchOrMissing: in.OnlyMismatchOrMissing,
		Warnings:              warnings,
		Summary:               summary,
		Items:                 items,
	}
	return resp, targetGroup, nil
}

func ohlaoPreviewModelPricingSync(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) {
		return
	}
	var in modelPricingSyncRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	preview, _, err := buildModelPricingSyncPreview(c.Request.Context(), d, in)
	if err != nil {
		writeLocalGroupError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": preview})
}

func ohlaoApplyModelPricingSync(c *gin.Context, d *Deps) {
	if !allowSub2Target(c, d) {
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	var in modelPricingSyncRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	preview, targetGroup, err := buildModelPricingSyncPreview(c.Request.Context(), d, in)
	if err != nil {
		writeLocalGroupError(c, err)
		return
	}

	explicitSelection := len(in.Models) > 0
	updates := make([]sub2api.GroupModelPricing, 0, len(preview.Items))
	appliedModels := make([]string, 0, len(preview.Items))
	addedCount := 0
	updatedCount := 0
	skippedCount := 0

	for _, item := range preview.Items {
		if item.proposedEntry == nil {
			skippedCount++
			continue
		}
		if explicitSelection {
			if item.Status == "unchanged" {
				skippedCount++
				continue
			}
		} else if !item.Selected {
			skippedCount++
			continue
		}
		updates = append(updates, *item.proposedEntry)
		appliedModels = append(appliedModels, item.ModelName)
		if item.Status == "add" {
			addedCount++
		} else {
			updatedCount++
		}
	}

	if len(updates) == 0 {
		fail(c, http.StatusBadRequest, errors.New("没有需要写入的变更模型（所选模型均与当前分组一致或无可同步价格）"))
		return
	}

	merged := mergeGroupModelPricing(targetGroup.ModelPricing, updates, targetGroup.Platform)
	client, err := resolveModelPricingGroupClient(c.Request.Context(), d)
	if err != nil {
		writeLocalGroupError(c, err)
		return
	}
	updatedGroup, err := client.UpdateLocalGroupModelPricing(c.Request.Context(), targetGroup.ID, merged)
	if err != nil {
		writeLocalGroupError(c, err)
		return
	}

	invalidateLocalSub2StandardPricingCache()
	invalidateChannelRelatedCaches(c.Request.Context(), d, 0)

	totalEntries := len(merged)
	if updatedGroup != nil && len(updatedGroup.ModelPricing) > 0 {
		totalEntries = len(updatedGroup.ModelPricing)
	}

	c.JSON(http.StatusOK, gin.H{
		"data": modelPricingSyncApplyResponse{
			TargetGroup:       preview.TargetGroup,
			PriceMode:         preview.PriceMode,
			AppliedModels:     appliedModels,
			AddedCount:        addedCount,
			UpdatedCount:      updatedCount,
			SkippedCount:      skippedCount,
			TotalGroupEntries: totalEntries,
		},
	})
}
