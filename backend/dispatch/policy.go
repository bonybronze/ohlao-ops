package dispatch

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
)

type State string

const (
	StateHealthy  State = "healthy"
	StateObserve  State = "observe"
	StateDegraded State = "degraded"
	StateOpen     State = "open"
	StateHalfOpen State = "half_open"
)

type ErrorClass string

const (
	ErrorIgnored    ErrorClass = "ignored"
	ErrorModelOnly  ErrorClass = "model_only"
	ErrorRateLimit  ErrorClass = "rate_limit"
	ErrorSourceSoft ErrorClass = "source_soft"
	ErrorSourceHard ErrorClass = "source_hard"
)

type ErrorSample struct {
	StatusCode         int
	UpstreamStatusCode int
	ErrorOwner         string
	ErrorSource        string
	ErrorType          string
	ProviderErrorCode  string
	NetworkErrorType   string
	Message            string
}

func ClassifyError(sample ErrorSample) ErrorClass {
	effectiveStatus := sample.UpstreamStatusCode
	if effectiveStatus == 0 {
		effectiveStatus = sample.StatusCode
	}
	owner := strings.ToLower(strings.TrimSpace(sample.ErrorOwner))
	source := strings.ToLower(strings.TrimSpace(sample.ErrorSource))
	text := strings.ToLower(strings.Join([]string{
		sample.ErrorType,
		sample.ProviderErrorCode,
		sample.NetworkErrorType,
		sample.Message,
	}, " "))

	if isUpstreamBalanceExhausted(owner, source, text) {
		return ErrorSourceHard
	}
	if owner == "provider" && sample.UpstreamStatusCode == 0 && effectiveStatus == 499 {
		return ErrorSourceSoft
	}
	if owner == "client" || source == "client_request" || effectiveStatus == 400 || effectiveStatus == 422 || effectiveStatus == 499 {
		return ErrorIgnored
	}
	if effectiveStatus == 404 || isModelCapabilityError(text) {
		return ErrorModelOnly
	}
	if effectiveStatus == 429 || effectiveStatus == 529 {
		return ErrorRateLimit
	}
	if isNetworkFailure(text) {
		return ErrorSourceHard
	}
	if (effectiveStatus == 401 || effectiveStatus == 403) && (owner == "provider" || strings.HasPrefix(source, "upstream")) {
		return ErrorSourceHard
	}
	if effectiveStatus >= 500 && effectiveStatus <= 599 {
		return ErrorSourceSoft
	}
	if owner == "provider" || strings.HasPrefix(source, "upstream") {
		return ErrorSourceSoft
	}
	return ErrorIgnored
}

func isUpstreamBalanceExhausted(owner, source, text string) bool {
	if owner != "provider" && !strings.HasPrefix(source, "upstream") {
		return false
	}
	for _, marker := range []string{
		"insufficient balance", "balance insufficient", "quota exhausted", "insufficient quota",
		"余额不足", "额度不足", "配额耗尽",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func isModelCapabilityError(text string) bool {
	for _, marker := range []string{
		"model_not_found", "model not found",
		"image generation is not enabled", "image generation not enabled",
		"group has not enabled image generation", "分组未开启生图", "未开启生图能力",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func isNetworkFailure(text string) bool {
	for _, marker := range []string{
		"dns", "no such host", "dial tcp", "connection refused", "connection reset",
		"tls", "x509", "certificate", "handshake timeout", "i/o timeout", "network timeout",
		"context deadline exceeded", "unexpected eof", "eof", "gateway timeout", "bad gateway",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

type Metrics struct {
	Attempts1m          int64
	Successes1m         int64
	HardErrors1m        int64
	SoftErrors1m        int64
	RateLimitErrors1m   int64
	RateLimitErrors15m  int64
	ModelErrors1m       int64
	SourceErrorRate1m   float64
	Attempts15m         int64
	Successes15m        int64
	SourceErrors15m     int64
	SourceErrorRate15m  float64
	ConsecutiveFailures int
	ConsecutiveHard     int
	ShortTTFTP90Ms      int64
	LongTTFTP90Ms       int64
	ShortSlow           bool
	LongSlow            bool
	ProfitSamples1h     int64
	ProfitKnown         bool
	ProfitMargin1h      float64
	ProfitPerRequest1h  float64
	CostSource          string
	DiscountRate        float64
	LowBalance          bool
	LowBalanceReason    string
}

type Evaluation struct {
	State  State
	Reason string
}

type Policy struct {
	cfg config.AdaptiveDispatchConfig
}

func NewPolicy(cfg config.AdaptiveDispatchConfig) Policy {
	return Policy{cfg: cfg.WithDefaults()}
}

func (p Policy) Evaluate(current State, lastTransition time.Time, metrics Metrics, now time.Time) Evaluation {
	current = normalizeState(current)
	if current == StateOpen {
		if lastTransition.IsZero() || now.Before(lastTransition.Add(time.Duration(p.cfg.CooldownSeconds)*time.Second)) {
			return Evaluation{State: StateOpen, Reason: "cooldown active"}
		}
		return Evaluation{State: StateHalfOpen, Reason: "cooldown elapsed; allow probes"}
	}

	if current == StateHalfOpen {
		if metrics.HardErrors1m > 0 || metrics.ConsecutiveHard > 0 {
			return Evaluation{State: StateOpen, Reason: "hard source error during probe"}
		}
		if metrics.SoftErrors1m > 0 {
			return Evaluation{State: StateDegraded, Reason: "5xx source error during probe"}
		}
		if metrics.Successes1m >= p.cfg.ProbeSuccesses1m {
			return Evaluation{State: StateObserve, Reason: "probe traffic succeeded"}
		}
		if p.cfg.CooldownSeconds > 0 && !lastTransition.IsZero() &&
			now.Sub(lastTransition) >= time.Duration(p.cfg.CooldownSeconds)*time.Second &&
			!metrics.LowBalance && !metrics.ShortSlow {
			return Evaluation{State: StateObserve, Reason: "idle cooldown passed with zero errors; entering observe"}
		}
		return Evaluation{State: StateHalfOpen, Reason: "waiting for probe traffic"}
	}

	if p.shouldOpen(metrics) {
		return Evaluation{State: StateOpen, Reason: "hard 4xx or network failures exceeded open threshold"}
	}
	if p.shouldDegrade(metrics) {
		if metrics.LongSlow {
			return Evaluation{State: StateDegraded, Reason: "long-window TTFT is slow"}
		}
		if metrics.HardErrors1m+metrics.SoftErrors1m == 0 && metrics.RateLimitErrors1m > 0 {
			return Evaluation{State: StateDegraded, Reason: "上游持续 429 限流，平滑后置优先级让流"}
		}
		return Evaluation{State: StateDegraded, Reason: "source failures exceeded degrade threshold"}
	}
	if p.shouldObserve(metrics) {
		if metrics.ShortSlow {
			return Evaluation{State: StateObserve, Reason: "short-window TTFT spike"}
		}
		if metrics.RateLimitErrors1m > 0 {
			return Evaluation{State: StateObserve, Reason: "rate-limit signal observed"}
		}
		return Evaluation{State: StateObserve, Reason: "source error signal observed"}
	}

	recovered := metrics.Successes15m >= p.cfg.StableSuccesses15m &&
		metrics.SourceErrorRate15m < p.cfg.RecoveryErrorRate15m &&
		!metrics.LongSlow &&
		!metrics.LowBalance
	if current == StateDegraded || current == StateObserve {
		if recovered {
			if current == StateDegraded {
				return Evaluation{State: StateObserve, Reason: "stable traffic recovered; keep observing"}
			}
			return Evaluation{State: StateHealthy, Reason: "stable traffic recovered"}
		}
		idleWindow := time.Duration(maxInt64(int64(p.cfg.CooldownSeconds), 300)) * time.Second
		if current == StateObserve {
			idleWindow *= 2
		}
		if !lastTransition.IsZero() && now.Sub(lastTransition) >= idleWindow &&
			metrics.HardErrors1m == 0 && metrics.SoftErrors1m == 0 &&
			metrics.SourceErrors15m == 0 && metrics.ConsecutiveFailures == 0 &&
			!metrics.LongSlow && !metrics.LowBalance {
			if current == StateDegraded {
				return Evaluation{State: StateObserve, Reason: "idle cooldown passed with zero source errors; stepping down to observe"}
			}
			return Evaluation{State: StateHealthy, Reason: "idle cooldown passed with zero source errors; restoring healthy"}
		}
		if metrics.LowBalance && current == StateObserve {
			reason := strings.TrimSpace(metrics.LowBalanceReason)
			if reason == "" {
				reason = "上游渠道余额低于预警阈值，保持平滑降权"
			}
			return Evaluation{State: StateObserve, Reason: reason}
		}
		return Evaluation{State: current, Reason: "waiting for stable recovery traffic"}
	}
	if metrics.LowBalance {
		reason := strings.TrimSpace(metrics.LowBalanceReason)
		if reason == "" {
			reason = "上游渠道余额低于预警阈值，提前平滑降权"
		}
		return Evaluation{State: StateObserve, Reason: reason}
	}
	return Evaluation{State: StateHealthy, Reason: "healthy"}
}

func (p Policy) shouldOpen(metrics Metrics) bool {
	if metrics.ConsecutiveHard >= p.cfg.OpenConsecutive {
		return true
	}
	if metrics.SoftErrors1m > 0 && metrics.ConsecutiveFailures >= p.cfg.OpenConsecutive {
		return true
	}
	return metrics.Attempts1m >= p.cfg.MinRequests1m &&
		metrics.HardErrors1m >= p.cfg.OpenErrors1m &&
		rate(metrics.HardErrors1m, metrics.Attempts1m) >= p.cfg.OpenErrorRate
}

func (p Policy) shouldDegrade(metrics Metrics) bool {
	if metrics.LongSlow || metrics.ConsecutiveFailures >= p.cfg.DegradeConsecutive {
		return true
	}
	if metrics.Attempts1m >= p.cfg.MinRequests1m &&
		metrics.RateLimitErrors1m >= p.cfg.DegradeErrors1m &&
		rate(metrics.RateLimitErrors1m, metrics.Attempts1m) >= p.cfg.DegradeErrorRate {
		return true
	}
	sustainedRateLimit := maxInt64(10, int64(p.cfg.DegradeErrors1m)*3)
	if metrics.RateLimitErrors1m > 0 && metrics.RateLimitErrors15m >= sustainedRateLimit {
		return true
	}
	errors := metrics.HardErrors1m + metrics.SoftErrors1m
	return metrics.Attempts1m >= p.cfg.MinRequests1m &&
		errors >= p.cfg.DegradeErrors1m &&
		metrics.SourceErrorRate1m >= p.cfg.DegradeErrorRate
}

func (p Policy) shouldObserve(metrics Metrics) bool {
	if metrics.ShortSlow {
		return true
	}
	errors := metrics.HardErrors1m + metrics.SoftErrors1m
	if metrics.Attempts1m < p.cfg.MinRequests1m {
		return false
	}
	if metrics.RateLimitErrors1m >= p.cfg.ObserveErrors1m {
		return true
	}
	return errors >= p.cfg.ObserveErrors1m && metrics.SourceErrorRate1m >= p.cfg.ObserveErrorRate
}

func (p Policy) PriorityForState(baseline int64, state State) int64 {
	target := baseline
	switch normalizeState(state) {
	case StateObserve:
		target = maxInt64(target, p.cfg.ObservePriority)
	case StateDegraded, StateHalfOpen:
		target = maxInt64(target, p.cfg.DegradedPriority)
	case StateOpen:
		target = maxInt64(target, p.cfg.OpenPriority)
	}
	if target < 0 {
		return 0
	}
	if target > 999 {
		return 999
	}
	return target
}

// PriorityForObjective only promotes healthy accounts with complete cost data.
// Baseline observe/backup priorities remain operator-owned and are never
// promoted automatically.
func (p Policy) PriorityForObjective(baseline int64, state State, metrics Metrics) (int64, string) {
	if normalizeState(state) != StateHealthy || metrics.LongSlow || !metrics.ProfitKnown ||
		baseline >= p.cfg.ObservePriority {
		return baseline, ""
	}
	isContractRatio := metrics.CostSource == "contract_ratio"
	if !isContractRatio && (metrics.ProfitSamples1h < int64(p.cfg.StableSuccesses15m) || metrics.LongTTFTP90Ms <= 0) {
		return baseline, ""
	}
	if metrics.ProfitMargin1h < 0.12 {
		softCap := maxInt64(baseline, p.cfg.ObservePriority-20)
		if baseline >= softCap {
			return baseline, ""
		}
		demoted := baseline + 80
		if demoted > softCap {
			demoted = softCap
		}
		if demoted <= baseline {
			return baseline, ""
		}
		return demoted, fmt.Sprintf("低毛利温和后置：折后毛利 %.1f%%（来源 %s）", metrics.ProfitMargin1h*100, costSourceLabel(metrics.CostSource))
	}
	if metrics.ProfitMargin1h <= 0 {
		return baseline, ""
	}

	marginScore := clampFloat(metrics.ProfitMargin1h/0.70, 0, 1)
	speedScore := 0.65
	if metrics.LongTTFTP90Ms > 0 {
		speedScore = clampFloat(1-float64(metrics.LongTTFTP90Ms)/20_000, 0, 1)
	}
	stabilityScore := clampFloat(
		1-metrics.SourceErrorRate15m*5-math.Min(0.25, float64(metrics.RateLimitErrors15m)*0.02),
		0,
		1,
	)
	profile := p.cfg.PriorityProfile
	score := marginScore*0.50 + speedScore*0.20 + stabilityScore*0.30
	normalizedBalanced := clampFloat((score-0.58)/0.42, 0, 1)
	target := 80 - int64(math.Round(normalizedBalanced*55))
	label := "平衡"
	if profile == "performance" {
		if score >= 0.78 {
			target = 20
		} else {
			normalizedPerf := clampFloat((score-0.58)/0.20, 0, 1)
			target = 50 - int64(math.Round(normalizedPerf*30))
		}
		score = marginScore*0.65 + speedScore*0.35
		label = "高性能"
	} else if profile == "profit" {
		if !isContractRatio && (metrics.Successes15m < int64(p.cfg.StableSuccesses15m) ||
			metrics.SourceErrorRate15m >= p.cfg.RecoveryErrorRate15m) {
			return baseline, ""
		}
		if isContractRatio && metrics.SourceErrorRate15m >= p.cfg.RecoveryErrorRate15m {
			return baseline, ""
		}
		marginScore := clampFloat(metrics.ProfitMargin1h/0.90, 0, 1)
		perRequestScore := 0.50
		if metrics.ProfitPerRequest1h > 0 {
			perRequestScore = clampFloat(metrics.ProfitPerRequest1h/0.03, 0, 1)
		} else if !isContractRatio {
			return baseline, ""
		}
		score = marginScore*0.60 + perRequestScore*0.40
		target = 10 + int64(math.Round((1-score)*80))
		label = "高毛利"
	}
	if score < 0.58 || target >= baseline {
		return baseline, ""
	}
	return target, fmt.Sprintf("%s优先：评分 %.2f，毛利 %.1f%%，TTFT P90 %dms", label, score, metrics.ProfitMargin1h*100, metrics.LongTTFTP90Ms)
}

func costSourceLabel(source string) string {
	switch source {
	case "ledger_daily":
		return "日账实测"
	case "realtime_1h":
		return "1h折后估算"
	case "contract_ratio":
		return "渠道契约折后"
	default:
		return "实测"
	}
}

func PauseProtectionReason(groupIDs []int64, availableByGroup map[int64]int) string {
	return PauseProtectionReasonWithMinimum(groupIDs, availableByGroup, 1)
}

func PauseProtectionReasonWithMinimum(groupIDs []int64, availableByGroup map[int64]int, minimum int) string {
	if len(groupIDs) == 0 {
		return "ungrouped account is protected"
	}
	if minimum < 1 {
		minimum = 1
	}
	for _, groupID := range groupIDs {
		available := availableByGroup[groupID]
		if available <= minimum {
			return fmt.Sprintf("group %d keeps at least %d available sources (currently %d)", groupID, minimum, available)
		}
	}
	return ""
}

func normalizeState(state State) State {
	switch state {
	case StateHealthy, StateObserve, StateDegraded, StateOpen, StateHalfOpen:
		return state
	default:
		return StateHealthy
	}
}

func rate(numerator, denominator int64) float64 {
	if denominator <= 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func clampFloat(value, min, max float64) float64 {
	return math.Max(min, math.Min(max, value))
}
