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

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"golang.org/x/sync/singleflight"
)

const (
	// 标准价与官价对照状态
	PriceVsOfficialDefault    = "default_official" // 上游未单标模型价，默认按官价计
	PriceVsOfficialMatch      = "match"            // 与基准官价一致（误差 <= 1.5%）
	PriceVsOfficialPeakValley = "peak_valley"      // 命中合法峰谷/谷时官价（不标红，按实算倍率）
	PriceVsOfficialHigh       = "mismatch_high"    // 上游标准价高于官价（标红）
	PriceVsOfficialLow        = "mismatch_low"     // 上游标准价低于官价（标红）
	PriceVsOfficialMixed      = "mismatch_mixed"   // 输入/输出方向相反或偏离官价（标红）
	PriceVsOfficialUnknown    = "unknown"          // 暂无任何官价参照

	// 国产模型换算口径
	CNConversion1To1   = "cny_1to1" // 1:1 人民币直标（我方主站及主流中转站默认口径）
	CNConversionFXUSD  = "fx_usd"   // 按美元汇率折算（约 ÷7.2）
	CNConversionCustom = "custom"   // 自定义非标准标价

	// 基准官价来源
	RefSourceLocalSub2 = "local_sub2api" // 我方 Sub2API 主站模型广场（最权威，含国模 1:1 与峰谷档位）
	RefSourceConsensus = "consensus"     // 跨渠道同口径共识标准价
	RefSourceOfficial  = "official"      // 上游返回的 official_pricing
)

// modelPriceTier 主站同模型在不同分组下的合法标准价档位（例如 DeepSeek 高峰 2/8 与官Key 低谷 1/4、GLM 1:1 与美元原价）。
type modelPriceTier struct {
	InputPer1M  float64
	OutputPer1M float64
	GroupName   string
	PeakEnabled bool
	PeakMult    float64
	TierKind    string // "primary" | "peak_valley" | "fx_usd"
}

// modelStandardReference 单个模型的权威基准标准价（每百万 Token 或单次），支持多档合法标准价（如峰谷双价）。
type modelStandardReference struct {
	InputPer1M       float64
	OutputPer1M      float64
	OfficialInput1M  float64
	OfficialOutput1M float64
	PerRequest       float64
	Source           string
	IsCNModel        bool
	CNConversionMode string
	AltTiers         []modelPriceTier
}

type localSub2PlazaCacheState struct {
	mu           sync.RWMutex
	baseURL      string
	fromSettings bool
	fetchedAt    time.Time
	models       map[string]modelStandardReference
	sf           singleflight.Group
}

var localSub2PlazaCache localSub2PlazaCacheState

const localSub2PlazaCacheTTL = 10 * time.Minute

func resolveConfiguredMainSub2APIPublicBaseURL(d *Deps) string {
	if d != nil && d.Runtime != nil {
		if snap, ok := loadCachedRuntimeConfigSnapshot(d.Runtime.ConfigPath()); ok && snap.mainAPIBaseURL != "" {
			return snap.mainAPIBaseURL
		}
	}
	for _, envKey := range []string{"SUB2API_ADMIN_URL", "SUB2API_ADMIN_BASE_URL"} {
		if base := strings.TrimSpace(os.Getenv(envKey)); base != "" {
			return strings.TrimRight(base, "/")
		}
	}
	return ""
}

// resolveMainSub2APIPublicBaseURL 获取我方主站 Sub2API 基础地址（公开只读，不需要 Admin Key）。
// 同时兼容 config.yaml、SUB2API_ADMIN_URL、SUB2API_ADMIN_BASE_URL 与 Sub2API settings 表。
func resolveMainSub2APIPublicBaseURL(ctx context.Context, d *Deps) (string, bool) {
	if base := resolveConfiguredMainSub2APIPublicBaseURL(d); base != "" {
		return base, false
	}
	if subDB, err := openSub2DB(ctx); err == nil {
		subCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if values, sErr := loadSub2APIAdminSettings(subCtx, subDB); sErr == nil {
			if base := strings.TrimSpace(values[sub2APIBaseURLSetting]); base != "" {
				return strings.TrimRight(base, "/"), true
			}
		}
	}
	return "", false
}

// loadLocalSub2StandardPricing 拉取并缓存我方 Sub2API 主站 /api/v1/model-plaza 作为基准官价尺（带 singleflight 防并发击穿）。
func loadLocalSub2StandardPricing(ctx context.Context, d *Deps, forceRefresh bool) map[string]modelStandardReference {
	configuredBase := resolveConfiguredMainSub2APIPublicBaseURL(d)
	if !forceRefresh {
		localSub2PlazaCache.mu.RLock()
		fresh := len(localSub2PlazaCache.models) > 0 && time.Since(localSub2PlazaCache.fetchedAt) < localSub2PlazaCacheTTL
		if fresh && ((configuredBase != "" && localSub2PlazaCache.baseURL == configuredBase) || (configuredBase == "" && localSub2PlazaCache.fromSettings)) {
			cached := localSub2PlazaCache.models
			localSub2PlazaCache.mu.RUnlock()
			return cached
		}
		localSub2PlazaCache.mu.RUnlock()
	}

	baseURL, fromSettings := resolveMainSub2APIPublicBaseURL(ctx, d)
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

	val, err, _ := localSub2PlazaCache.sf.Do(baseURL, func() (any, error) {
		fetchCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		parsed, fetchErr := fetchSub2PublicPlazaPricing(fetchCtx, baseURL)
		if fetchErr != nil || len(parsed) == 0 {
			return prev, fetchErr
		}
		localSub2PlazaCache.mu.Lock()
		localSub2PlazaCache.baseURL = baseURL
		localSub2PlazaCache.fromSettings = fromSettings
		localSub2PlazaCache.fetchedAt = time.Now()
		localSub2PlazaCache.models = parsed
		localSub2PlazaCache.mu.Unlock()
		return parsed, nil
	})
	if err != nil {
		return prev
	}
	if parsed, ok := val.(map[string]modelStandardReference); ok && len(parsed) > 0 {
		return parsed
	}
	return prev
}

func invalidateLocalSub2StandardPricingCache() {
	localSub2PlazaCache.mu.Lock()
	localSub2PlazaCache.fetchedAt = time.Time{}
	localSub2PlazaCache.fromSettings = false
	localSub2PlazaCache.mu.Unlock()
}

func fetchSub2PublicPlazaPricing(ctx context.Context, baseURL string) (map[string]modelStandardReference, error) {
	endpoint := strings.TrimRight(baseURL, "/") + "/api/v1/model-plaza"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := &http.Client{
		Timeout:   8 * time.Second,
		Transport: connector.PooledTransport(),
	}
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
		Name               string       `json:"name"`
		Platform           string       `json:"platform"`
		PeakRateEnabled    bool         `json:"peak_rate_enabled"`
		PeakRateMultiplier float64      `json:"peak_rate_multiplier"`
		Models             []plazaModel `json:"models"`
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

	type priceKey struct {
		inQ  int64
		outQ int64
	}
	type groupCand struct {
		in1M        float64
		out1M       float64
		offIn1M     float64
		offOut1M    float64
		perReq      float64
		groupCount  int
		groupName   string
		peakEnabled bool
		peakMult    float64
		hasOfficial bool
	}
	type modelAccum struct {
		rawName  string
		platform string
		isCN     bool
		cands    map[priceKey]*groupCand
		perReq   float64
	}

	byModel := make(map[string]*modelAccum)
	for _, g := range groups {
		for _, m := range g.Models {
			key := storage.CanonicalUpstreamModelKey(m.Name)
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
			acc := byModel[key]
			if acc == nil {
				vendor := storage.InferUpstreamModelVendor(m.Name, m.Platform, "")
				acc = &modelAccum{
					rawName:  m.Name,
					platform: m.Platform,
					isCN:     isChineseVendorOrModel(vendor, m.Name),
					cands:    map[priceKey]*groupCand{},
				}
				byModel[key] = acc
			}
			if perReq > 0 && acc.perReq == 0 {
				acc.perReq = perReq
			}
			if in1M > 0 || out1M > 0 {
				pk := priceKey{
					inQ:  int64(math.Round(in1M * 1000)),
					outQ: int64(math.Round(out1M * 1000)),
				}
				c := acc.cands[pk]
				if c == nil {
					c = &groupCand{
						in1M:        in1M,
						out1M:       out1M,
						offIn1M:     offIn1M,
						offOut1M:    offOut1M,
						perReq:      perReq,
						groupName:   strings.TrimSpace(g.Name),
						peakEnabled: g.PeakRateEnabled,
						peakMult:    g.PeakRateMultiplier,
						hasOfficial: offIn1M > 0 || offOut1M > 0,
					}
					acc.cands[pk] = c
				}
				c.groupCount++
				if g.PeakRateEnabled {
					c.peakEnabled = true
					if g.PeakRateMultiplier > 0 {
						c.peakMult = g.PeakRateMultiplier
					}
				}
			}
		}
	}

	out := make(map[string]modelStandardReference, len(byModel))
	for key, acc := range byModel {
		list := make([]*groupCand, 0, len(acc.cands))
		for _, c := range acc.cands {
			list = append(list, c)
		}
		if len(list) == 0 {
			if acc.perReq > 0 {
				out[key] = modelStandardReference{
					PerRequest: acc.perReq,
					Source:     RefSourceLocalSub2,
					IsCNModel:  acc.isCN,
				}
			}
			continue
		}
		// 选主基准：覆盖分组数最多优先；票数相同时，高档（如全天高峰价 / 1:1 人民币标准价）为主基准，其余合法档位记入 AltTiers。
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].groupCount != list[j].groupCount {
				return list[i].groupCount > list[j].groupCount
			}
			return (list[i].in1M + list[i].out1M) > (list[j].in1M + list[j].out1M)
		})
		primary := list[0]
		conv := ""
		if acc.isCN {
			conv = CNConversion1To1
			if primary.offIn1M > 0 && primary.in1M > 0 && math.Abs(primary.in1M-primary.offIn1M)/primary.offIn1M <= 0.05 {
				// 当主站标价与上游美元 official_pricing 几乎一致、且明显未处于人民币 1:1 档位（如不存在更高 5-8× 人民币组且标价偏低）时，判定为汇率折美元口径。
				hasHigherCNY := false
				for _, alt := range list[1:] {
					if r := (alt.in1M + alt.out1M) / math.Max(primary.in1M+primary.out1M, 1e-9); r >= 4.5 && r <= 8.5 {
						hasHigherCNY = true
						break
					}
				}
				if !hasHigherCNY && primary.in1M <= 2.0 && primary.out1M <= 8.0 {
					conv = CNConversionFXUSD
				}
			}
		}
		ref := modelStandardReference{
			InputPer1M:       primary.in1M,
			OutputPer1M:      primary.out1M,
			OfficialInput1M:  primary.offIn1M,
			OfficialOutput1M: primary.offOut1M,
			PerRequest:       acc.perReq,
			Source:           RefSourceLocalSub2,
			IsCNModel:        acc.isCN,
			CNConversionMode: conv,
		}
		primarySum := primary.in1M + primary.out1M
		for _, alt := range list[1:] {
			altSum := alt.in1M + alt.out1M
			if primarySum <= 0 || altSum <= 0 {
				continue
			}
			ratio := altSum / primarySum
			inR := ratio
			if primary.in1M > 0 && alt.in1M > 0 {
				inR = alt.in1M / primary.in1M
			}
			outR := ratio
			if primary.out1M > 0 && alt.out1M > 0 {
				outR = alt.out1M / primary.out1M
			}
			// 仅收录合法的峰谷档位（恰好 0.5× / 2×，输入输出比例一致）或国模官方美元档位（0.11~0.22× 或与 official_pricing 吻合），
			// 不把特价活动组（如 0.18× 非国模企业折价）纳入合法官价。
			isPeakValley := (math.Abs(ratio-0.5) <= 0.02 || math.Abs(ratio-2.0) <= 0.02) && math.Abs(inR-outR) <= 0.03
			isCNFXTier := acc.isCN && ((ratio >= 0.11 && ratio <= 0.23) || (alt.offIn1M > 0 && math.Abs(alt.in1M-alt.offIn1M)/alt.offIn1M <= 0.05))
			if isPeakValley {
				ref.AltTiers = append(ref.AltTiers, modelPriceTier{
					InputPer1M:  alt.in1M,
					OutputPer1M: alt.out1M,
					GroupName:   alt.groupName,
					PeakEnabled: alt.peakEnabled,
					PeakMult:    alt.peakMult,
					TierKind:    "peak_valley",
				})
			} else if isCNFXTier {
				ref.AltTiers = append(ref.AltTiers, modelPriceTier{
					InputPer1M:  alt.in1M,
					OutputPer1M: alt.out1M,
					GroupName:   alt.groupName,
					TierKind:    CNConversionFXUSD,
				})
			}
		}
		out[key] = ref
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
		key := storage.CanonicalUpstreamModelKey(off.ModelName)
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
		// 仅让同时具备输入和输出价的完整报价参与标准价众数投票，防止缺输出价污染共识。
		if off.StandardInputPer1M > 0 && off.StandardOutputPer1M > 0 {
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
					// 当众数标价与上游 official_pricing 高度一致（说明多渠道均按美元原价上架）时识别为汇率折美元口径；
					// 若存在约 0.5× 的谷时众数档，记录为合法峰谷档。
					if bestOff[0] > 0 && math.Abs(bestStd[0]-bestOff[0])/bestOff[0] <= 0.03 && bestStd[0] <= 2.0 && bestStd[1] <= 8.0 {
						ref.CNConversionMode = CNConversionFXUSD
					}
				}
				for _, sample := range mv.stdSample {
					sSum := sample[0] + sample[1]
					bSum := bestStd[0] + bestStd[1]
					if bSum > 0 && sSum > 0 {
						ratio := sSum / bSum
						inR := sample[0] / math.Max(bestStd[0], 1e-9)
						outR := sample[1] / math.Max(bestStd[1], 1e-9)
						if (math.Abs(ratio-0.5) <= 0.02 || math.Abs(ratio-2.0) <= 0.02) && math.Abs(inR-outR) <= 0.03 {
							ref.AltTiers = append(ref.AltTiers, modelPriceTier{
								InputPer1M:  sample[0],
								OutputPer1M: sample[1],
								TierKind:    "peak_valley",
							})
						}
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

func isFreeModelName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.HasSuffix(lower, ":free") || strings.HasSuffix(lower, "-free")
}

func extractOfferPeakMeta(row *storage.UpstreamModel) (peakEnabled bool, peakMult float64, hintsPeakValley bool) {
	if row == nil {
		return false, 0, false
	}
	if raw := strings.TrimSpace(row.RawJSON); raw != "" {
		var meta struct {
			Group struct {
				PeakRateEnabled    bool    `json:"peak_rate_enabled"`
				PeakRateMultiplier float64 `json:"peak_rate_multiplier"`
			} `json:"group"`
		}
		if json.Unmarshal([]byte(raw), &meta) == nil && meta.Group.PeakRateEnabled {
			peakEnabled = true
			peakMult = meta.Group.PeakRateMultiplier
		}
	}
	hay := strings.ToLower(row.GroupName + " " + row.Description)
	for _, needle := range []string{"峰谷", "谷时", "错峰", "官key", "原厂", "deepseek"} {
		if strings.Contains(hay, needle) {
			hintsPeakValley = true
			break
		}
	}
	return peakEnabled, peakMult, hintsPeakValley
}

func matchesPricePair(stdIn, stdOut, refIn, refOut float64) bool {
	inOK := (refIn <= 0 && stdIn <= 0) || (refIn > 0 && stdIn > 0 && math.Abs(stdIn/refIn-1) <= 0.015)
	outOK := (refOut <= 0 && stdOut <= 0) || (refOut > 0 && stdOut > 0 && math.Abs(stdOut/refOut-1) <= 0.015)
	return inOK && outOK
}

// evaluateOfferAgainstReference 计算单条报价相对基准官价的偏差、国模换算口径、峰谷双价以及等效官价倍率。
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

	// 0. :free 免费模型不标默认官价也不判偏离
	if isFreeModelName(off.ModelName) && off.StandardInputPer1M <= 0 && off.StandardOutputPer1M <= 0 && off.ModelPrice <= 0 && off.PerRequestPrice <= 0 {
		off.IsDefaultOfficial = false
		off.PriceVsOfficialStatus = PriceVsOfficialUnknown
		off.PriceVsOfficialNote = "免费模型"
		off.StandardPriceMultiplier = 0
		return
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
		off.EffectiveOfficialRatio = roundRatio4(gr * factor)
		return
	}

	// 2. 按次/按秒独立直价：若我方主站有同币种按次基准价则参与官价核对与等效倍率计算
	if off.ModelPrice > 0 || off.PerRequestPrice > 0 {
		unitPrice := off.PerRequestPrice
		if unitPrice <= 0 {
			unitPrice = off.ModelPrice
		}
		if off.PriceCurrency == "USD" && ref != nil && ref.PerRequest > 0 && unitPrice > 0 {
			mult := roundRatio4(unitPrice / ref.PerRequest)
			deltaPct := math.Round((mult-1)*1000) / 10
			off.StandardPriceMultiplier = mult
			off.PriceVsOfficialDeltaPct = deltaPct
			off.EffectiveOfficialRatio = roundRatio4(gr * factor * mult)
			if math.Abs(mult-1) <= 0.015 {
				off.PriceVsOfficialStatus = PriceVsOfficialMatch
				off.PriceVsOfficialNote = "按次价与官价一致"
			} else if mult > 1.015 {
				off.PriceVsOfficialStatus = PriceVsOfficialHigh
				off.PriceVsOfficialNote = fmt.Sprintf("按次高于官价 %.2f×", mult)
			} else {
				off.PriceVsOfficialStatus = PriceVsOfficialLow
				off.PriceVsOfficialNote = fmt.Sprintf("按次低于官价 %.2f×", mult)
			}
			return
		}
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
		off.EffectiveOfficialRatio = roundRatio4(gr * factor)
		return
	}

	// 特殊保护 1：单边缺失输入或输出价（如 NewAPI 缺 completion_ratio 导致 stdOut == 0）
	// 绝不能拿 0 参与总和压低倍率或放行标绿，必须仅以已知侧核验并如实说明。
	missingOut := refOut > 0 && stdOut <= 0 && stdIn > 0 && refIn > 0
	missingIn := refIn > 0 && stdIn <= 0 && stdOut > 0 && refOut > 0
	if missingOut || missingIn {
		sideRatio := 1.0
		missingLabel := "缺失输出价，按输入价核验"
		if missingOut {
			sideRatio = stdIn / refIn
		} else {
			sideRatio = stdOut / refOut
			missingLabel = "缺失输入价，按输出价核验"
		}
		mult := roundRatio4(sideRatio)
		off.StandardPriceMultiplier = mult
		off.PriceVsOfficialDeltaPct = math.Round((mult-1)*1000) / 10
		off.EffectiveOfficialRatio = roundRatio4(gr * factor * mult)
		if math.Abs(mult-1) <= 0.015 {
			off.PriceVsOfficialStatus = PriceVsOfficialUnknown
			off.PriceVsOfficialNote = missingLabel
		} else if mult > 1.015 {
			off.PriceVsOfficialStatus = PriceVsOfficialHigh
			off.PriceVsOfficialNote = fmt.Sprintf("%s · 高于官价 %.2f×", missingLabel, mult)
		} else {
			off.PriceVsOfficialStatus = PriceVsOfficialLow
			off.PriceVsOfficialNote = fmt.Sprintf("%s · 低于官价 %.2f×", missingLabel, mult)
		}
		return
	}

	// 特殊保护 2：国模仅有上游 official_pricing（无我方主站参照）且比值在汇率区间 5.0~8.2，说明是 1:1 人民币直标。
	rawRatio := stdSum / refSum
	if off.IsCNModel && off.ReferenceSource == RefSourceOfficial && rawRatio >= 5.0 && rawRatio <= 8.2 {
		off.CNConversionMode = CNConversion1To1
		off.PriceVsOfficialStatus = PriceVsOfficialMatch
		off.PriceVsOfficialNote = "国模 1:1 人民币直标"
		off.StandardPriceMultiplier = 1
		off.PriceVsOfficialDeltaPct = 0
		off.EffectiveOfficialRatio = roundRatio4(gr * factor)
		return
	}

	// 计算输入/输出与综合偏差
	inRatio := 1.0
	if refIn > 0 {
		inRatio = stdIn / refIn
	}
	outRatio := 1.0
	if refOut > 0 {
		outRatio = stdOut / refOut
	}
	mult := roundRatio4(stdSum / refSum)
	deltaPct := math.Round((mult-1)*1000) / 10
	off.StandardPriceMultiplier = mult
	off.PriceVsOfficialDeltaPct = deltaPct
	off.EffectiveOfficialRatio = roundRatio4(gr * factor * mult)

	// 特殊保护 3：命中主站合法多档基准（如 DeepSeek 峰谷双价 1/4 vs 2/8、GLM 官Key 美元档 1.4/4.4）或上游峰谷 0.5×/2× 档位
	if ref != nil && len(ref.AltTiers) > 0 {
		for _, tier := range ref.AltTiers {
			if !matchesPricePair(stdIn, stdOut, tier.InputPer1M, tier.OutputPer1M) {
				continue
			}
			if tier.TierKind == "peak_valley" {
				off.PriceVsOfficialStatus = PriceVsOfficialPeakValley
				if off.IsCNModel {
					off.CNConversionMode = CNConversion1To1
				}
				if mult < 0.9 {
					off.PriceVsOfficialNote = fmt.Sprintf("峰谷官价 · 谷时 %.2f×（峰 %.4g/%.4g）", mult, refIn, refOut)
				} else {
					off.PriceVsOfficialNote = fmt.Sprintf("峰谷官价 · 峰时 %.2f×（谷 %.4g/%.4g）", mult, refIn, refOut)
				}
				return
			}
			if tier.TierKind == CNConversionFXUSD {
				off.CNConversionMode = CNConversionFXUSD
				off.PriceVsOfficialStatus = PriceVsOfficialMatch
				off.PriceVsOfficialNote = "国模美元官价档一致"
				return
			}
		}
	}
	// 即使我方主站未挂第二档，若上游明确标记峰谷计费（peak_rate_enabled 或分组说明为峰谷/官Key/DeepSeek）且输入输出等比恰好 0.5×（或乘 peakMult == 1.0×），也识别为峰谷官价而非标红误报！
	peakEnabled, peakMult, hintsPeak := extractOfferPeakMeta(&off.UpstreamModel)
	if math.Abs(inRatio-outRatio) <= 0.02 {
		if peakEnabled && peakMult > 1 && math.Abs(mult*peakMult-1) <= 0.02 {
			off.PriceVsOfficialStatus = PriceVsOfficialPeakValley
			if off.IsCNModel {
				off.CNConversionMode = CNConversion1To1
			}
			off.PriceVsOfficialNote = fmt.Sprintf("峰谷官价 · 当前 %.2f×（峰时 ×%.3g）", mult, peakMult)
			return
		}
		if hintsPeak && math.Abs(mult-0.5) <= 0.015 {
			off.PriceVsOfficialStatus = PriceVsOfficialPeakValley
			if off.IsCNModel {
				off.CNConversionMode = CNConversion1To1
			}
			off.PriceVsOfficialNote = fmt.Sprintf("峰谷官价 · 谷时 0.50×（峰 %.4g/%.4g）", refIn, refOut)
			return
		}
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
		case ref != nil && ref.CNConversionMode == CNConversionFXUSD && mult >= 5.0 && mult <= 8.2:
			// 主站/共识是美元折算，而该上游用 1:1 人民币直标
			off.CNConversionMode = CNConversion1To1
		default:
			off.CNConversionMode = CNConversionCustom
		}
	}

	inMatch := (refIn <= 0 && stdIn <= 0) || (refIn > 0 && stdIn > 0 && math.Abs(inRatio-1) <= 0.015)
	outMatch := (refOut <= 0 && stdOut <= 0) || (refOut > 0 && stdOut > 0 && math.Abs(outRatio-1) <= 0.015)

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
	if off.IsCNModel && ref != nil && ref.CNConversionMode == CNConversionFXUSD && off.CNConversionMode == CNConversion1To1 {
		off.PriceVsOfficialStatus = PriceVsOfficialHigh
		off.PriceVsOfficialNote = fmt.Sprintf("1:1 人民币标价 vs 基准美元 (%.2f×)", mult)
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
