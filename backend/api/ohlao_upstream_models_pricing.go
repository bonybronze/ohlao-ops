package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/storage"
)

const (
	// 标准价与官价对照状态
	PriceVsOfficialDefault  = "default_official" // 上游未单标模型价，默认按官价计
	PriceVsOfficialMatch    = "match"            // 与基准官价一致（误差 <= 1%）
	PriceVsOfficialHigh     = "mismatch_high"    // 上游标准价高于官价（标红）
	PriceVsOfficialLow      = "mismatch_low"     // 上游标准价低于官价（标红）
	PriceVsOfficialMixed    = "mismatch_mixed"   // 输入/输出方向相反或偏离官价（标红）
	PriceVsOfficialUnknown  = "unknown"          // 暂无任何官价参照

	// 国产模型换算口径
	CNConversion1To1   = "cny_1to1" // 1:1 人民币直标（我方主站及主流中转站默认口径）
	CNConversionFXUSD  = "fx_usd"   // 按美元汇率折算（约 ÷7.2）
	CNConversionCustom = "custom"   // 自定义非标准标价

	// 基准官价来源
	RefSourceLocalSub2 = "local_sub2api" // 我方 Sub2API 主站模型广场（最权威，含国模 1:1 口径）
	RefSourceConsensus = "consensus"     // 跨渠道同口径共识标准价
	RefSourceOfficial  = "official"      // 上游返回的 official_pricing
)

// modelStandardReference 单个模型的权威基准标准价（每百万 Token 或单次）。
type modelStandardReference struct {
	InputPer1M         float64
	OutputPer1M        float64
	OfficialInput1M    float64
	OfficialOutput1M   float64
	PerRequest         float64
	Source             string
	IsCNModel          bool
	CNConversionMode   string
}

type localSub2PlazaCacheState struct {
	mu        sync.RWMutex
	baseURL   string
	fetchedAt time.Time
	models    map[string]modelStandardReference
	fetching  bool
}

var localSub2PlazaCache localSub2PlazaCacheState

const localSub2PlazaCacheTTL = 10 * time.Minute

// resolveMainSub2APIPublicBaseURL 获取我方主站 Sub2API 基础地址（公开只读，不需要 Admin Key）。
func resolveMainSub2APIPublicBaseURL(ctx context.Context, d *Deps) string {
	if d != nil && d.Runtime != nil {
		if path := strings.TrimSpace(d.Runtime.ConfigPath()); path != "" {
			if cfg, err := config.LoadFile(path); err == nil {
				if base := strings.TrimSpace(cfg.Instances.Main.APIBaseURL); base != "" {
					return strings.TrimRight(base, "/")
				}
			}
		}
	}
	if base := strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL")); base != "" {
		return strings.TrimRight(base, "/")
	}
	if subDB, err := openSub2DB(ctx); err == nil {
		subCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if values, sErr := loadSub2APIAdminSettings(subCtx, subDB); sErr == nil {
			if base := strings.TrimSpace(values[sub2APIBaseURLSetting]); base != "" {
				return strings.TrimRight(base, "/")
			}
		}
	}
	return ""
}

// loadLocalSub2StandardPricing 拉取并缓存我方 Sub2API 主站 /api/v1/model-plaza 作为基准官价尺。
func loadLocalSub2StandardPricing(ctx context.Context, d *Deps, forceRefresh bool) map[string]modelStandardReference {
	baseURL := resolveMainSub2APIPublicBaseURL(ctx, d)
	if baseURL == "" {
		return nil
	}

	localSub2PlazaCache.mu.RLock()
	if !forceRefresh &&
		localSub2PlazaCache.baseURL == baseURL &&
		len(localSub2PlazaCache.models) > 0 &&
		time.Since(localSub2PlazaCache.fetchedAt) < localSub2PlazaCacheTTL {
		cached := localSub2PlazaCache.models
		localSub2PlazaCache.mu.RUnlock()
		return cached
	}
	prev := localSub2PlazaCache.models
	localSub2PlazaCache.mu.RUnlock()

	fetchCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	parsed, err := fetchSub2PublicPlazaPricing(fetchCtx, baseURL)
	if err != nil || len(parsed) == 0 {
		return prev
	}

	localSub2PlazaCache.mu.Lock()
	localSub2PlazaCache.baseURL = baseURL
	localSub2PlazaCache.fetchedAt = time.Now()
	localSub2PlazaCache.models = parsed
	localSub2PlazaCache.mu.Unlock()
	return parsed
}

func invalidateLocalSub2StandardPricingCache() {
	localSub2PlazaCache.mu.Lock()
	localSub2PlazaCache.fetchedAt = time.Time{}
	localSub2PlazaCache.mu.Unlock()
}

func fetchSub2PublicPlazaPricing(ctx context.Context, baseURL string) (map[string]modelStandardReference, error) {
	endpoint := strings.TrimRight(baseURL, "/") + "/api/v1/model-plaza"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("local sub2api model-plaza status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return parseSub2PlazaReferenceJSON(body)
}

func parseSub2PlazaReferenceJSON(body []byte) (map[string]modelStandardReference, error) {
	type plazaModel struct {
		Name     string `json:"name"`
		Platform string `json:"platform"`
		Pricing  *struct {
			InputPrice      float64 `json:"input_price"`
			OutputPrice     float64 `json:"output_price"`
			PerRequestPrice float64 `json:"per_request_price"`
		} `json:"pricing"`
		OfficialPricing *struct {
			InputPrice  float64 `json:"input_price"`
			OutputPrice float64 `json:"output_price"`
		} `json:"official_pricing"`
	}
	type plazaGroup struct {
		Platform string       `json:"platform"`
		Models   []plazaModel `json:"models"`
	}
	type plazaBody struct {
		Groups []plazaGroup `json:"groups"`
	}

	var envelope struct {
		Data   *plazaBody   `json:"data"`
		Groups []plazaGroup `json:"groups"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	groups := envelope.Groups
	if envelope.Data != nil && len(envelope.Data.Groups) > 0 {
		groups = envelope.Data.Groups
	}

	out := make(map[string]modelStandardReference)
	for _, g := range groups {
		for _, m := range g.Models {
			key := strings.ToLower(strings.TrimSpace(m.Name))
			if key == "" {
				continue
			}
			var in1M, out1M, perReq, offIn1M, offOut1M float64
			if m.Pricing != nil {
				in1M = roundPrice(m.Pricing.InputPrice * 1_000_000)
				out1M = roundPrice(m.Pricing.OutputPrice * 1_000_000)
				perReq = roundPrice(m.Pricing.PerRequestPrice)
			}
			if m.OfficialPricing != nil {
				offIn1M = roundPrice(m.OfficialPricing.InputPrice * 1_000_000)
				offOut1M = roundPrice(m.OfficialPricing.OutputPrice * 1_000_000)
			}
			if in1M <= 0 && out1M <= 0 && perReq <= 0 {
				continue
			}
			existing, exists := out[key]
			if exists && (existing.InputPer1M > 0 || existing.OutputPer1M > 0) {
				continue
			}
			vendor := storage.InferUpstreamModelVendor(m.Name, m.Platform, "")
			isCN := isChineseVendorOrModel(vendor, m.Name)
			conv := ""
			if isCN {
				conv = CNConversion1To1
				if offIn1M > 0 && in1M > 0 && math.Abs(in1M-offIn1M)/offIn1M <= 0.05 && in1M < 0.5 && strings.Contains(key, "minimax-m2") {
					conv = CNConversionFXUSD
				}
			}
			out[key] = modelStandardReference{
				InputPer1M:       in1M,
				OutputPer1M:      out1M,
				OfficialInput1M:  offIn1M,
				OfficialOutput1M: offOut1M,
				PerRequest:       perReq,
				Source:           RefSourceLocalSub2,
				IsCNModel:        isCN,
				CNConversionMode: conv,
			}
		}
	}
	return out, nil
}

// isChineseVendorOrModel 判断是否为国产大模型（官方以人民币计价，中转站常见 1:1 或按汇率折美元）。
func isChineseVendorOrModel(vendor, modelName string) bool {
	switch strings.ToLower(strings.TrimSpace(vendor)) {
	case "deepseek", "qwen", "moonshot", "zhipu", "minimax", "bytedance", "kling", "tencent", "baidu", "stepfun", "01.ai", "vidu", "pixverse", "baai":
		return true
	}
	name := strings.ToLower(strings.TrimSpace(modelName))
	for _, needle := range []string{
		"deepseek", "qwen", "qwq", "qvq", "kimi", "moonshot", "glm-", "glm4", "glm5",
		"minimax", "abab", "hailuo", "doubao", "seedance", "seedream", "dola",
		"kling", "hunyuan", "ernie", "step-", "yi-", "vidu", "pixverse", "wan2",
	} {
		if strings.Contains(name, needle) {
			return true
		}
	}
	return false
}

// buildModelReferenceMap 为一组上游报价构建每个模型的基准官价对照表：
// 1) 优先使用我方 Sub2API 主站标准价（含国模 1:1 基准）；
// 2) 我方未上架的模型：优先从上游多渠道标价众数与 official_pricing 推导权威基准（保护国模 1:1 不被美元官价误杀）。
func buildModelReferenceMap(offers []EnrichedUpstreamModelOffer, localRefs map[string]modelStandardReference) map[string]modelStandardReference {
	refs := make(map[string]modelStandardReference, len(localRefs))
	for k, v := range localRefs {
		refs[k] = v
	}

	type pricePairKey struct {
		inQ  int64
		outQ int64
	}
	type modelVotes struct {
		isCN           bool
		stdVotes       map[pricePairKey]int
		stdChannels    map[pricePairKey]map[uint]bool
		stdSample      map[pricePairKey][2]float64
		offVotes       map[pricePairKey]int
		offSample      map[pricePairKey][2]float64
		hasOfficialUSD bool
	}

	votesByModel := make(map[string]*modelVotes)
	for _, off := range offers {
		key := strings.ToLower(strings.TrimSpace(off.ModelName))
		if key == "" {
			continue
		}
		if _, hasLocal := refs[key]; hasLocal {
			continue
		}
		mv := votesByModel[key]
		if mv == nil {
			mv = &modelVotes{
				isCN:        isChineseVendorOrModel(off.Vendor, off.ModelName),
				stdVotes:    map[pricePairKey]int{},
				stdChannels: map[pricePairKey]map[uint]bool{},
				stdSample:   map[pricePairKey][2]float64{},
				offVotes:    map[pricePairKey]int{},
				offSample:   map[pricePairKey][2]float64{},
			}
			votesByModel[key] = mv
		}
		if off.StandardInputPer1M > 0 || off.StandardOutputPer1M > 0 {
			pk := pricePairKey{
				inQ:  int64(math.Round(off.StandardInputPer1M * 1000)),
				outQ: int64(math.Round(off.StandardOutputPer1M * 1000)),
			}
			mv.stdVotes[pk]++
			if mv.stdChannels[pk] == nil {
				mv.stdChannels[pk] = map[uint]bool{}
			}
			mv.stdChannels[pk][off.ChannelID] = true
			mv.stdSample[pk] = [2]float64{off.StandardInputPer1M, off.StandardOutputPer1M}
		}
		if off.OfficialInputPer1M > 0 || off.OfficialOutputPer1M > 0 {
			pk := pricePairKey{
				inQ:  int64(math.Round(off.OfficialInputPer1M * 1000)),
				outQ: int64(math.Round(off.OfficialOutputPer1M * 1000)),
			}
			mv.offVotes[pk]++
			mv.offSample[pk] = [2]float64{off.OfficialInputPer1M, off.OfficialOutputPer1M}
		}
	}

	for key, mv := range votesByModel {
		// 统计官方价众数与标准价众数（按覆盖渠道数优先，其次条数）
		bestOff, hasOff := pickTopPricePair(mv.offVotes, nil, mv.offSample)
		bestStd, hasStd := pickTopPricePair(mv.stdVotes, mv.stdChannels, mv.stdSample)

		if mv.isCN {
			// 国模优先采纳上游 1:1 标价共识，避免上游 official_pricing 存美元汇率值把 1:1 国模误判为涨价 600%。
			if hasStd {
				ref := modelStandardReference{
					InputPer1M:       bestStd[0],
					OutputPer1M:      bestStd[1],
					Source:           RefSourceConsensus,
					IsCNModel:        true,
					CNConversionMode: CNConversion1To1,
				}
				if hasOff {
					ref.OfficialInput1M = bestOff[0]
					ref.OfficialOutput1M = bestOff[1]
					// 如果标价和官价一致且处于极低美元价位（如 MiniMax-M2.5: 0.3/1.2），识别为汇率折美元口径
					if bestOff[0] > 0 && math.Abs(bestStd[0]-bestOff[0])/bestOff[0] <= 0.02 && bestStd[0] < 0.5 && bestStd[1] < 2.0 {
						ref.CNConversionMode = CNConversionFXUSD
					}
				}
				refs[key] = ref
			} else if hasOff {
				refs[key] = modelStandardReference{
					InputPer1M:       bestOff[0],
					OutputPer1M:      bestOff[1],
					OfficialInput1M:  bestOff[0],
					OfficialOutput1M: bestOff[1],
					Source:           RefSourceOfficial,
					IsCNModel:        true,
					CNConversionMode: CNConversion1To1,
				}
			}
			continue
		}

		// 海外模型：若多家渠道 official_pricing 存在且一致，优先以官方价为准；否则取标准价众数
		if hasOff {
			refs[key] = modelStandardReference{
				InputPer1M:       bestOff[0],
				OutputPer1M:      bestOff[1],
				OfficialInput1M:  bestOff[0],
				OfficialOutput1M: bestOff[1],
				Source:           RefSourceOfficial,
				IsCNModel:        false,
			}
		} else if hasStd {
			refs[key] = modelStandardReference{
				InputPer1M:  bestStd[0],
				OutputPer1M: bestStd[1],
				Source:      RefSourceConsensus,
				IsCNModel:   false,
			}
		}
	}

	return refs
}

func pickTopPricePair[K comparable](votes map[K]int, channels map[K]map[uint]bool, samples map[K][2]float64) ([2]float64, bool) {
	if len(votes) == 0 {
		return [2]float64{}, false
	}
	type cand struct {
		key      K
		chCount  int
		rowCount int
		sample   [2]float64
	}
	cands := make([]cand, 0, len(votes))
	for k, cnt := range votes {
		chCnt := 0
		if channels != nil {
			chCnt = len(channels[k])
		}
		cands = append(cands, cand{key: k, chCount: chCnt, rowCount: cnt, sample: samples[k]})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].chCount != cands[j].chCount {
			return cands[i].chCount > cands[j].chCount
		}
		if cands[i].rowCount != cands[j].rowCount {
			return cands[i].rowCount > cands[j].rowCount
		}
		// 票数相同时，优先更接近常见标准价（更高但合理的 1:1 价或稳定排序）
		return (cands[i].sample[0] + cands[i].sample[1]) > (cands[j].sample[0] + cands[j].sample[1])
	})
	return cands[0].sample, true
}

// evaluateOfferAgainstReference 计算单条报价相对基准官价的偏差、国模换算口径以及等效官价倍率。
func evaluateOfferAgainstReference(off *EnrichedUpstreamModelOffer, ref *modelStandardReference) {
	if off == nil {
		return
	}
	off.IsCNModel = isChineseVendorOrModel(off.Vendor, off.ModelName)
	if ref != nil {
		off.ReferenceInputPer1M = ref.InputPer1M
		off.ReferenceOutputPer1M = ref.OutputPer1M
		off.ReferenceSource = ref.Source
		if ref.IsCNModel {
			off.IsCNModel = true
		}
	}

	gr := off.EffectiveGroupRatio
	if gr <= 0 {
		gr = 1
	}
	factor := off.ChannelExchangeFactor
	if factor <= 0 {
		factor = 1
	}

	// 1. 没标标准价 → 默认官价！
	if off.IsDefaultOfficial {
		off.PriceVsOfficialStatus = PriceVsOfficialDefault
		off.PriceVsOfficialNote = "未单标价格，默认按官价计"
		off.StandardPriceMultiplier = 1
		if off.IsCNModel {
			if ref != nil && ref.CNConversionMode != "" {
				off.CNConversionMode = ref.CNConversionMode
			} else {
				off.CNConversionMode = CNConversion1To1
			}
		}
		if off.GroupRatio > 0 {
			off.EffectiveOfficialRatio = roundRatio4(gr * factor)
		}
		return
	}

	// 2. 按次/按秒独立直价（微象等）暂不与 Token 官价硬比
	if off.ModelPrice > 0 || off.PerRequestPrice > 0 {
		off.PriceVsOfficialStatus = PriceVsOfficialUnknown
		off.StandardPriceMultiplier = 1
		return
	}

	// 3. Token 标准价与基准官价对比
	stdIn := off.StandardInputPer1M
	stdOut := off.StandardOutputPer1M
	stdSum := stdIn + stdOut

	// 确定对比基准：优先外部 ref，其次该行自带 official_pricing
	refIn, refOut := 0.0, 0.0
	if ref != nil && (ref.InputPer1M > 0 || ref.OutputPer1M > 0) {
		refIn, refOut = ref.InputPer1M, ref.OutputPer1M
	} else if off.OfficialInputPer1M > 0 || off.OfficialOutputPer1M > 0 {
		refIn, refOut = off.OfficialInputPer1M, off.OfficialOutputPer1M
		off.ReferenceInputPer1M = refIn
		off.ReferenceOutputPer1M = refOut
		off.ReferenceSource = RefSourceOfficial
	}

	refSum := refIn + refOut
	if stdSum <= 0 || refSum <= 0 {
		off.PriceVsOfficialStatus = PriceVsOfficialUnknown
		off.StandardPriceMultiplier = 1
		if off.IsCNModel {
			off.CNConversionMode = CNConversion1To1
		}
		if off.GroupRatio > 0 {
			off.EffectiveOfficialRatio = roundRatio4(gr * factor)
		}
		return
	}

	// 特殊保护：国模如果仅有上游自带的 official_pricing（且没有我方主站参照）且比值正好在汇率区间 5.0~8.2，
	// 说明上游 pricing 是 1:1 人民币而 official_pricing 是美元价，属于正常的国模 1:1 转换，不应误标红！
	rawRatio := stdSum / refSum
	if off.IsCNModel && off.ReferenceSource == RefSourceOfficial && rawRatio >= 5.0 && rawRatio <= 8.2 {
		off.CNConversionMode = CNConversion1To1
		off.PriceVsOfficialStatus = PriceVsOfficialMatch
		off.PriceVsOfficialNote = "国模 1:1 人民币直标"
		off.StandardPriceMultiplier = 1
		off.PriceVsOfficialDeltaPct = 0
		if off.GroupRatio > 0 {
			off.EffectiveOfficialRatio = roundRatio4(gr * factor)
		}
		return
	}

	// 计算输入/输出与综合偏差
	inRatio := 1.0
	if refIn > 0 && stdIn > 0 {
		inRatio = stdIn / refIn
	}
	outRatio := 1.0
	if refOut > 0 && stdOut > 0 {
		outRatio = stdOut / refOut
	}
	// 加权综合系数（常见对话输入:输出 ≈ 1:3，直接用 in+out 与 refIn+refOut 比值天然贴合真实权重）
	mult := roundRatio4(stdSum / refSum)
	deltaPct := math.Round((mult-1)*1000) / 10
	off.StandardPriceMultiplier = mult
	off.PriceVsOfficialDeltaPct = deltaPct
	if off.GroupRatio > 0 {
		off.EffectiveOfficialRatio = roundRatio4(gr * factor * mult)
	}

	// 判断国模换算方式
	if off.IsCNModel {
		switch {
		case mult >= 0.10 && mult <= 0.22:
			off.CNConversionMode = CNConversionFXUSD
		case math.Abs(inRatio-1) <= 0.015 && math.Abs(outRatio-1) <= 0.015:
			if ref != nil && ref.CNConversionMode == CNConversionFXUSD {
				off.CNConversionMode = CNConversionFXUSD
			} else {
				off.CNConversionMode = CNConversion1To1
			}
		default:
			off.CNConversionMode = CNConversionCustom
		}
	}

	inMatch := (refIn <= 0 && stdIn <= 0) || (refIn > 0 && math.Abs(inRatio-1) <= 0.015)
	outMatch := (refOut <= 0 && stdOut <= 0) || (refOut > 0 && math.Abs(outRatio-1) <= 0.015)

	if inMatch && outMatch {
		off.PriceVsOfficialStatus = PriceVsOfficialMatch
		if off.IsCNModel {
			if off.CNConversionMode == CNConversionFXUSD {
				off.PriceVsOfficialNote = "国模汇率换算一致"
			} else {
				off.PriceVsOfficialNote = "国模 1:1 基准一致"
			}
		} else {
			off.PriceVsOfficialNote = "与官价一致"
		}
		return
	}

	// 不一致：全部进入标红状态，细分高于官价 / 低于官价 / 混合偏离 / 国模汇率折算
	if off.IsCNModel && off.CNConversionMode == CNConversionFXUSD {
		off.PriceVsOfficialStatus = PriceVsOfficialLow
		off.PriceVsOfficialNote = fmt.Sprintf("非 1:1 · 汇率折算 (%.2f×)", mult)
		return
	}

	inHigh := refIn > 0 && inRatio > 1.015
	inLow := refIn > 0 && inRatio < 0.985
	outHigh := refOut > 0 && outRatio > 1.015
	outLow := refOut > 0 && outRatio < 0.985

	switch {
	case (inHigh && outLow) || (inLow && outHigh):
		off.PriceVsOfficialStatus = PriceVsOfficialMixed
		off.PriceVsOfficialNote = fmt.Sprintf("偏离官价 (综合 %.2f×)", mult)
	case mult > 1.015 || inHigh || outHigh:
		off.PriceVsOfficialStatus = PriceVsOfficialHigh
		if mult >= 1.95 {
			off.PriceVsOfficialNote = fmt.Sprintf("高于官价 %.2f×", mult)
		} else {
			off.PriceVsOfficialNote = fmt.Sprintf("高于官价 +%.1f%%", deltaPct)
		}
	default:
		off.PriceVsOfficialStatus = PriceVsOfficialLow
		off.PriceVsOfficialNote = fmt.Sprintf("低于官价 %.2f×", mult)
	}
}

func isOfferPriceMismatch(status string) bool {
	return status == PriceVsOfficialHigh || status == PriceVsOfficialLow || status == PriceVsOfficialMixed
}

func roundRatio4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}
