package modelcatalog

import (
	"fmt"
	"math"
	"strings"
)

func isCNYPriceRow(spec *ModelSpec) bool {
	if spec == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(spec.Platform), "third_party_media")
}

func priceCurrencySymbol(spec *ModelSpec) string {
	if isCNYPriceRow(spec) {
		return "¥"
	}
	return "$"
}

// CompareRows diffs two snapshots of the same (channel, group, model) entry
// across fixed-price, token-price, NewAPI ratio, group-ratio, and billing rule
// dimensions.
func CompareRows(prev, curr *ModelSpec) (changeType, summary, beforeMetric, afterMetric string, deltaPct float64) {
	if prev == nil || curr == nil {
		return "", "", "", "", 0
	}
	prevGR := effectiveGroupRatio(prev.GroupRatio)
	currGR := effectiveGroupRatio(curr.GroupRatio)
	sym := priceCurrencySymbol(curr)

	// 1. Per-request / per-second fixed pricing (third_party_media / NewAPI ModelPrice / Sub2API PerRequestPrice)
	if prev.ModelPrice > 0 || curr.ModelPrice > 0 {
		prevVal := prev.ModelPrice * prevGR
		currVal := curr.ModelPrice * currGR
		if prevVal > 0 && currVal > 0 {
			if math.Abs(currVal-prevVal)/prevVal > 0.001 {
				pct := (currVal - prevVal) / prevVal * 100
				beforeMetric = fmt.Sprintf("%s%.4f", sym, prevVal)
				afterMetric = fmt.Sprintf("%s%.4f", sym, currVal)
				if currVal > prevVal {
					return ChangePriceUp, fmt.Sprintf("单价 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
				}
				return ChangePriceDown, fmt.Sprintf("单价 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
		} else if (prev.ModelPrice > 0) != (curr.ModelPrice > 0) {
			return ChangeChanged, "计费模式切换（按次 ↔ 按量）", FormatPriceMetric(prev), FormatPriceMetric(curr), 0
		}
	}
	if prev.PerRequestPrice > 0 || curr.PerRequestPrice > 0 {
		prevVal := prev.PerRequestPrice * prevGR
		currVal := curr.PerRequestPrice * currGR
		if prevVal > 0 && currVal > 0 {
			if math.Abs(currVal-prevVal)/prevVal > 0.001 {
				pct := (currVal - prevVal) / prevVal * 100
				beforeMetric = fmt.Sprintf("$%.4f/次", prevVal)
				afterMetric = fmt.Sprintf("$%.4f/次", currVal)
				if currVal > prevVal {
					return ChangePriceUp, fmt.Sprintf("按次价 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
				}
				return ChangePriceDown, fmt.Sprintf("按次价 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
		} else if (prev.PerRequestPrice > 0) != (curr.PerRequestPrice > 0) {
			return ChangeChanged, "计费模式切换（按次 ↔ 按量）", FormatPriceMetric(prev), FormatPriceMetric(curr), 0
		}
	}

	// 2. Sub2API discounted token pricing (input_price / output_price × group_ratio + cache)
	if (prev.InputPrice > 0 || prev.OutputPrice > 0) && (curr.InputPrice > 0 || curr.OutputPrice > 0) {
		prevIn := prev.InputPrice * 1_000_000 * prevGR
		prevOut := prev.OutputPrice * 1_000_000 * prevGR
		currIn := curr.InputPrice * 1_000_000 * currGR
		currOut := curr.OutputPrice * 1_000_000 * currGR
		prevSum := prevIn + prevOut
		currSum := currIn + currOut
		if prevSum > 0 && math.Abs(currSum-prevSum)/prevSum > 0.001 {
			pct := (currSum - prevSum) / prevSum * 100
			baseUnchanged := math.Abs(prev.InputPrice-curr.InputPrice) <= 1e-12 && math.Abs(prev.OutputPrice-curr.OutputPrice) <= 1e-12
			if baseUnchanged && math.Abs(prevGR-currGR) > 1e-6 {
				beforeMetric = fmt.Sprintf("%.4g× ($%.4g/$%.4g)", prevGR, prevIn, prevOut)
				afterMetric = fmt.Sprintf("%.4g× ($%.4g/$%.4g)", currGR, currIn, currOut)
				if currSum > prevSum {
					return ChangePriceUp, fmt.Sprintf("分组倍率 %.4g× → %.4g× (+%.1f%%)", prevGR, currGR, pct), beforeMetric, afterMetric, pct
				}
				return ChangePriceDown, fmt.Sprintf("分组倍率 %.4g× → %.4g× (%.1f%%)", prevGR, currGR, pct), beforeMetric, afterMetric, pct
			}
			beforeMetric = fmt.Sprintf("$%.4g / $%.4g", prevIn, prevOut)
			afterMetric = fmt.Sprintf("$%.4g / $%.4g", currIn, currOut)
			if currSum > prevSum {
				return ChangePriceUp, fmt.Sprintf("折后每百万 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
			return ChangePriceDown, fmt.Sprintf("折后每百万 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
		}
		inChanged := prevIn > 0 && math.Abs(currIn-prevIn)/prevIn > 0.001
		outChanged := prevOut > 0 && math.Abs(currOut-prevOut)/prevOut > 0.001
		if inChanged || outChanged {
			beforeMetric = fmt.Sprintf("$%.4g / $%.4g", prevIn, prevOut)
			afterMetric = fmt.Sprintf("$%.4g / $%.4g", currIn, currOut)
			return ChangeChanged, fmt.Sprintf("输入/输出结构调价 %s → %s", beforeMetric, afterMetric), beforeMetric, afterMetric, 0
		}
		prevCache := (prev.CacheReadPrice + prev.CacheWritePrice) * 1_000_000 * prevGR
		currCache := (curr.CacheReadPrice + curr.CacheWritePrice) * 1_000_000 * currGR
		if prevCache > 0 && currCache > 0 && math.Abs(currCache-prevCache)/prevCache > 0.005 {
			pct := (currCache - prevCache) / prevCache * 100
			beforeMetric = fmt.Sprintf("缓存 $%.4g", prevCache)
			afterMetric = fmt.Sprintf("缓存 $%.4g", currCache)
			if currCache > prevCache {
				return ChangePriceUp, fmt.Sprintf("缓存价 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
			return ChangePriceDown, fmt.Sprintf("缓存价 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
		}
	}

	// 3. NewAPI model_ratio × group_ratio (plus completion_ratio changes)
	if prev.ModelRatio > 0 && curr.ModelRatio > 0 {
		prevIn := prev.ModelRatio * prevGR
		currIn := curr.ModelRatio * currGR
		prevComp := prev.CompletionRatio
		currComp := curr.CompletionRatio
		prevEff := prevIn
		currEff := currIn
		if prevComp > 0 && currComp > 0 {
			prevEff = prevIn * (1 + prevComp)
			currEff = currIn * (1 + currComp)
		}
		if prevEff > 0 && math.Abs(currEff-prevEff)/prevEff > 0.001 {
			pct := (currEff - prevEff) / prevEff * 100
			if math.Abs(prevIn-currIn) <= 1e-9 && math.Abs(prevComp-currComp) > 1e-6 {
				beforeMetric = fmt.Sprintf("输出 %.4g×", prevComp)
				afterMetric = fmt.Sprintf("输出 %.4g×", currComp)
				if currEff > prevEff {
					return ChangePriceUp, fmt.Sprintf("补全倍率 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
				}
				return ChangePriceDown, fmt.Sprintf("补全倍率 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
			beforeMetric = fmt.Sprintf("%.4g×", prevIn)
			afterMetric = fmt.Sprintf("%.4g×", currIn)
			if currEff > prevEff {
				return ChangePriceUp, fmt.Sprintf("有效倍率 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
			}
			return ChangePriceDown, fmt.Sprintf("有效倍率 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
		}
		if prevIn > 0 && math.Abs(currIn-prevIn)/prevIn > 0.001 {
			beforeMetric = fmt.Sprintf("%.4g× / 输出 %.4g×", prevIn, prevComp)
			afterMetric = fmt.Sprintf("%.4g× / 输出 %.4g×", currIn, currComp)
			return ChangeChanged, fmt.Sprintf("输入/补全倍率调整 %s → %s", beforeMetric, afterMetric), beforeMetric, afterMetric, 0
		}
	}

	// 4. Group ratio change on rows without direct model pricing
	if prev.GroupRatio > 0 && curr.GroupRatio > 0 && math.Abs(curr.GroupRatio-prev.GroupRatio)/prev.GroupRatio > 0.001 {
		pct := (curr.GroupRatio - prev.GroupRatio) / prev.GroupRatio * 100
		beforeMetric = fmt.Sprintf("%.4g×", prev.GroupRatio)
		afterMetric = fmt.Sprintf("%.4g×", curr.GroupRatio)
		if curr.GroupRatio > prev.GroupRatio {
			return ChangePriceUp, fmt.Sprintf("分组倍率 %s → %s (+%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
		}
		return ChangePriceDown, fmt.Sprintf("分组倍率 %s → %s (%.1f%%)", beforeMetric, afterMetric, pct), beforeMetric, afterMetric, pct
	}

	// 5. Billing rule or supported endpoints change
	if strings.TrimSpace(prev.BillingMode) != strings.TrimSpace(curr.BillingMode) ||
		strings.TrimSpace(prev.BillingExpr) != strings.TrimSpace(curr.BillingExpr) {
		return ChangeChanged, "计费规则变更", strings.TrimSpace(prev.BillingMode), strings.TrimSpace(curr.BillingMode), 0
	}
	if NormalizeSortedCSV(prev.Endpoints) != NormalizeSortedCSV(curr.Endpoints) {
		return ChangeChanged, "支持端点变更", NormalizeSortedCSV(prev.Endpoints), NormalizeSortedCSV(curr.Endpoints), 0
	}
	return "", "", "", "", 0
}

// FormatPriceMetric renders a compact human-readable price string for a model row.
func FormatPriceMetric(spec *ModelSpec) string {
	if spec == nil {
		return ""
	}
	gr := effectiveGroupRatio(spec.GroupRatio)
	if spec.ModelPrice > 0 {
		return fmt.Sprintf("%s%.4g", priceCurrencySymbol(spec), spec.ModelPrice*gr)
	}
	if spec.PerRequestPrice > 0 {
		return fmt.Sprintf("$%.4g/次", spec.PerRequestPrice*gr)
	}
	if spec.InputPrice > 0 || spec.OutputPrice > 0 {
		return fmt.Sprintf("$%.4g / $%.4g (%.4g×)", spec.InputPrice*1_000_000*gr, spec.OutputPrice*1_000_000*gr, gr)
	}
	if spec.ModelRatio > 0 {
		return fmt.Sprintf("%.4g×", spec.ModelRatio*gr)
	}
	if spec.GroupRatio > 0 {
		return fmt.Sprintf("分组 %.4g×", spec.GroupRatio)
	}
	return ""
}
