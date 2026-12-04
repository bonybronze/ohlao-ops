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
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

const (
	defaultAIAdvisorBaseURL          = "https://api.openai.com/v1"
	defaultAIAdvisorModel            = "gpt-4.1-mini"
	defaultAIAdvisorIntervalMinutes  = 5
	defaultAIAdvisorTimeoutSeconds   = 30
	defaultAIAdvisorMaxOutputTokens  = 800
	defaultAIAdvisorDailyTokenBudget = int64(500_000)
	defaultAIAdvisorConfidence       = 0.75
	aiAdvisorMaxInputAccounts        = 48
)

var aiAdvisorRunGate = make(chan struct{}, 1)

type aiAdvisorConfigInput struct {
	Enabled             bool    `json:"enabled"`
	AutoSchedule        bool    `json:"auto_schedule"`
	BaseURL             string  `json:"base_url"`
	Model               string  `json:"model"`
	APIKey              string  `json:"api_key"`
	ClearAPIKey         bool    `json:"clear_api_key"`
	Authority           string  `json:"authority"`
	IntervalMinutes     int     `json:"interval_minutes"`
	TimeoutSeconds      int     `json:"timeout_seconds"`
	MaxOutputTokens     int     `json:"max_output_tokens"`
	DailyTokenBudget    int64   `json:"daily_token_budget"`
	ConfidenceThreshold float64 `json:"confidence_threshold"`
}

type aiAdvisorTestInput struct {
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	APIKey         string `json:"api_key"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

type aiAdvisorConfigView struct {
	Enabled                 bool               `json:"enabled"`
	AutoSchedule            bool               `json:"auto_schedule"`
	BaseURL                 string             `json:"base_url"`
	Model                   string             `json:"model"`
	APIKeyConfigured        bool               `json:"api_key_configured"`
	Authority               string             `json:"authority"`
	EffectiveAuthority      string             `json:"effective_authority"`
	AutomaticActionsEnabled bool               `json:"automatic_actions_enabled"`
	IntervalMinutes         int                `json:"interval_minutes"`
	TimeoutSeconds          int                `json:"timeout_seconds"`
	MaxOutputTokens         int                `json:"max_output_tokens"`
	DailyTokenBudget        int64              `json:"daily_token_budget"`
	DailyTokensUsed         int64              `json:"daily_tokens_used"`
	ConfidenceThreshold     float64            `json:"confidence_threshold"`
	NextRunAt               *time.Time         `json:"next_run_at,omitempty"`
	UpdatedAt               *time.Time         `json:"updated_at,omitempty"`
	LastRun                 *aiAdvisorRunView  `json:"last_run,omitempty"`
	RecentRuns              []aiAdvisorRunView `json:"recent_runs"`
}

type aiAdvisorRunView struct {
	ID               uint                       `json:"id"`
	Trigger          string                     `json:"trigger"`
	Status           string                     `json:"status"`
	Model            string                     `json:"model"`
	StartedAt        time.Time                  `json:"started_at"`
	FinishedAt       *time.Time                 `json:"finished_at,omitempty"`
	DurationMS       int64                      `json:"duration_ms"`
	InputAccounts    int                        `json:"input_accounts"`
	PromptTokens     int64                      `json:"prompt_tokens"`
	CompletionTokens int64                      `json:"completion_tokens"`
	TotalTokens      int64                      `json:"total_tokens"`
	Summary          string                     `json:"summary,omitempty"`
	ErrorMessage     string                     `json:"error_message,omitempty"`
	Result           *aiAdvisorEvaluationResult `json:"result,omitempty"`
}

type aiAdvisorEvaluationResult struct {
	GeneratedAt             time.Time                 `json:"generated_at"`
	Summary                 string                    `json:"summary"`
	Confidence              float64                   `json:"confidence"`
	Recommendations         []aiAdvisorRecommendation `json:"recommendations"`
	AutomaticActionsApplied bool                      `json:"automatic_actions_applied"`
}

type aiAdvisorRecommendation struct {
	AccountID        int64   `json:"account_id"`
	AccountName      string  `json:"account_name,omitempty"`
	Action           string  `json:"action"`
	TargetPriority   *int64  `json:"target_priority,omitempty"`
	Confidence       float64 `json:"confidence"`
	Eligible         bool    `json:"eligible"`
	RequiresApproval bool    `json:"requires_approval"`
	Reason           string  `json:"reason"`
}

type aiAdvisorChatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
		TotalTokens      int64 `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type aiAdvisorAccountInput struct {
	ID                     int64    `json:"id"`
	Name                   string   `json:"name"`
	Platform               string   `json:"platform"`
	Status                 string   `json:"status"`
	Schedulable            bool     `json:"schedulable"`
	Priority               int64    `json:"priority"`
	RuleState              string   `json:"rule_state"`
	RulePriority           int64    `json:"rule_priority"`
	RuleAvailable          bool     `json:"rule_available"`
	Groups                 []string `json:"groups"`
	Requests1h             int64    `json:"requests_1h"`
	Errors1h               int64    `json:"errors_1h"`
	ErrorRate1h            float64  `json:"error_rate_1h"`
	TTFTP50Ms              *int64   `json:"ttft_p50_ms,omitempty"`
	TTFTP90Ms              *int64   `json:"ttft_p90_ms,omitempty"`
	Revenue1h              float64  `json:"revenue_1h"`
	UpstreamCost1h         float64  `json:"upstream_cost_1h"`
	GrossProfit1h          float64  `json:"gross_profit_1h"`
	Margin1h               *float64 `json:"margin_1h,omitempty"`
	ChannelDiscountRate    float64  `json:"channel_discount_rate"`
	EconomicsSource        string   `json:"economics_source,omitempty"`
	EconomicsSamples1h     int64    `json:"economics_samples_1h"`
	HealthState            string   `json:"health_state"`
	TemporarilyUnavailable bool     `json:"temporarily_unavailable"`
}

type aiAdvisorAccountEconomics struct {
	Samples      int64
	Revenue      float64
	UpstreamCost float64
}

func aiAdvisorInputRank(item aiAdvisorAccountInput) int {
	if item.Errors1h > 0 || (item.TTFTP90Ms != nil && *item.TTFTP90Ms >= 10000) {
		return 0
	}
	if item.RulePriority != item.Priority || !item.RuleAvailable ||
		(item.HealthState != "healthy" && item.HealthState != "unknown") {
		return 1
	}
	if item.Requests1h > 0 {
		return 2
	}
	return 3
}

func ohlaoAIAdvisorConfig(c *gin.Context, d *Deps) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	view, err := buildAIAdvisorConfigView(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": view})
}

func ohlaoSaveAIAdvisorConfig(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Cipher == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("AI advisor storage is unavailable"))
		return
	}
	var in aiAdvisorConfigInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	existing, err := loadAIAdvisorConfig(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	next := &storage.AIAdvisorConfig{
		ID:                  1,
		Enabled:             in.Enabled,
		AutoSchedule:        in.AutoSchedule,
		BaseURL:             in.BaseURL,
		Model:               in.Model,
		APIKeyCipher:        existing.APIKeyCipher,
		Authority:           in.Authority,
		IntervalMinutes:     in.IntervalMinutes,
		TimeoutSeconds:      in.TimeoutSeconds,
		MaxOutputTokens:     in.MaxOutputTokens,
		DailyTokenBudget:    in.DailyTokenBudget,
		ConfidenceThreshold: in.ConfidenceThreshold,
		CreatedAt:           existing.CreatedAt,
	}
	applyAIAdvisorDefaults(next)
	if in.ClearAPIKey {
		next.APIKeyCipher = ""
	}
	if key := strings.TrimSpace(in.APIKey); key != "" {
		next.APIKeyCipher, err = d.Cipher.Encrypt(key)
		if err != nil {
			fail(c, http.StatusInternalServerError, fmt.Errorf("encrypt AI API key: %w", err))
			return
		}
	}
	if err := normalizeAndValidateAIAdvisorConfig(next); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if next.Enabled && next.APIKeyCipher == "" {
		fail(c, http.StatusBadRequest, errors.New("API key is required before enabling scheduled evaluation"))
		return
	}
	if err := d.DB.WithContext(ctx).Save(next).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	view, err := buildAIAdvisorConfigView(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": view})
}

func ohlaoTestAIAdvisor(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil || d.Cipher == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("AI advisor is unavailable"))
		return
	}
	var in aiAdvisorTestInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 65*time.Second)
	defer cancel()
	saved, err := loadAIAdvisorConfig(ctx, d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	baseURL := strings.TrimSpace(in.BaseURL)
	if baseURL == "" {
		baseURL = saved.BaseURL
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		model = saved.Model
	}
	timeout := in.TimeoutSeconds
	if timeout == 0 {
		timeout = saved.TimeoutSeconds
	}
	draft := &storage.AIAdvisorConfig{BaseURL: baseURL, Model: model, TimeoutSeconds: timeout}
	if err := normalizeAndValidateAIAdvisorConnection(draft); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	key, err := resolveAIAdvisorAPIKey(d, saved, in.APIKey)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	started := time.Now()
	content, response, err := callAIAdvisorChat(ctx, d, draft, key, []map[string]string{{
		"role": "user", "content": "Reply with exactly: OK",
	}}, 16)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"ok":             true,
		"latency_ms":     time.Since(started).Milliseconds(),
		"model":          model,
		"response_model": response.Model,
		"message":        truncateText(strings.TrimSpace(content), 160),
	}})
}

func ohlaoRunAIAdvisor(c *gin.Context, d *Deps) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()
	run, err := runAIAdvisorEvaluation(ctx, d, "manual")
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": run})
}

func buildAIAdvisorConfigView(ctx context.Context, d *Deps) (*aiAdvisorConfigView, error) {
	if d == nil || d.DB == nil {
		return nil, errors.New("OPS database is unavailable")
	}
	cfg, err := loadAIAdvisorConfig(ctx, d)
	if err != nil {
		return nil, err
	}
	runs, err := loadAIAdvisorRuns(ctx, d, 10)
	if err != nil {
		return nil, err
	}
	used, err := aiAdvisorTokensUsedToday(ctx, d)
	if err != nil {
		return nil, err
	}
	views := make([]aiAdvisorRunView, 0, len(runs))
	for i := range runs {
		views = append(views, aiAdvisorRunToView(&runs[i]))
	}
	writesAllowed := !sub2api.IsSchedulerWriteDisabled()
	effectiveAuthority := cfg.Authority
	if !writesAllowed && cfg.Authority == "guarded_auto" {
		effectiveAuthority = "approval"
	}
	automaticEnabled := writesAllowed && cfg.Authority == "guarded_auto"
	view := &aiAdvisorConfigView{
		Enabled:                 cfg.Enabled,
		AutoSchedule:            cfg.AutoSchedule,
		BaseURL:                 cfg.BaseURL,
		Model:                   cfg.Model,
		APIKeyConfigured:        cfg.APIKeyCipher != "",
		Authority:               cfg.Authority,
		EffectiveAuthority:      effectiveAuthority,
		AutomaticActionsEnabled: automaticEnabled,
		IntervalMinutes:         cfg.IntervalMinutes,
		TimeoutSeconds:          cfg.TimeoutSeconds,
		MaxOutputTokens:         cfg.MaxOutputTokens,
		DailyTokenBudget:        cfg.DailyTokenBudget,
		DailyTokensUsed:         used,
		ConfidenceThreshold:     cfg.ConfidenceThreshold,
		RecentRuns:              views,
	}
	if !cfg.UpdatedAt.IsZero() {
		updated := cfg.UpdatedAt
		view.UpdatedAt = &updated
	}
	if len(views) > 0 {
		last := views[0]
		view.LastRun = &last
		if cfg.Enabled && cfg.AutoSchedule {
			next := last.StartedAt.Add(time.Duration(cfg.IntervalMinutes) * time.Minute)
			view.NextRunAt = &next
		}
	}
	return view, nil
}

type aiAdvisorApplyInput struct {
	AccountID      int64  `json:"account_id"`
	Action         string `json:"action"`
	TargetPriority *int64 `json:"target_priority"`
	Reason         string `json:"reason"`
}

func ohlaoApplyAIAdvisorRecommendation(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("AI advisor storage is unavailable"))
		return
	}
	if sub2api.IsSchedulerWriteDisabled() {
		fail(c, http.StatusConflict, errors.New("Sub2API 写入已被环境变量禁用"))
		return
	}
	var in aiAdvisorApplyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.AccountID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("account_id is required"))
		return
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "AI advisor recommendation applied by operator"
	}

	ctx, cancel := contextWithTimeout(c, 10*time.Second)
	defer cancel()
	writer := newSub2APIWriter()
	store := storage.NewAdaptiveDispatchStates(d.DB)

	var currentState storage.AdaptiveDispatchState
	_ = d.DB.WithContext(ctx).Where("account_id = ?", in.AccountID).First(&currentState).Error
	prevPriority := currentState.ActualPriority
	targetPriority := prevPriority
	now := time.Now()

	switch action {
	case "prioritize", "deprioritize", "adjust_priority":
		if in.TargetPriority == nil || *in.TargetPriority < 0 || *in.TargetPriority > 999 {
			fail(c, http.StatusBadRequest, errors.New("target_priority must be between 0 and 999"))
			return
		}
		targetPriority = *in.TargetPriority
		if _, err := writer.SetAccountPriority(ctx, in.AccountID, targetPriority, reason); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		if currentState.AccountID == in.AccountID {
			currentState.ActualPriority = targetPriority
			currentState.BaselinePriority = targetPriority
			currentState.PriorityApplied = false
			currentState.AutoPriority = 0
			currentState.LastAction = "ai_apply"
			currentState.LastReason = reason
			currentState.LastActionAt = &now
			_ = store.Save(ctx, &currentState)
		}
	case "pause_candidate":
		if _, err := writer.SetAccountSchedulable(ctx, in.AccountID, false, reason); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		if currentState.AccountID == in.AccountID {
			currentState.ActualAvailable = false
			currentState.LastAction = "ai_apply"
			currentState.LastReason = reason
			currentState.LastActionAt = &now
			_ = store.Save(ctx, &currentState)
		}
	case "recover_candidate":
		if _, err := writer.SetAccountSchedulable(ctx, in.AccountID, true, reason); err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		if currentState.AccountID == in.AccountID {
			currentState.ActualAvailable = true
			currentState.PauseApplied = false
			currentState.LastAction = "ai_apply"
			currentState.LastReason = reason
			currentState.LastActionAt = &now
			_ = store.Save(ctx, &currentState)
		}
	default:
		fail(c, http.StatusBadRequest, errors.New("unsupported recommendation action"))
		return
	}

	_ = store.RecordEvent(ctx, &storage.AdaptiveDispatchEvent{
		AccountID:        in.AccountID,
		AccountName:      currentState.AccountName,
		Action:           "ai_apply",
		PreviousPriority: prevPriority,
		TargetPriority:   targetPriority,
		Reason:           fmt.Sprintf("[%s] %s", action, reason),
		Mode:             "manual",
		CreatedAt:        now,
	})

	snapshot, _ := buildOHLaoAdaptiveDispatchSnapshot(ctx, d)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"applied":  true,
		"snapshot": snapshot,
	}})
}

func defaultAIAdvisorConfig() *storage.AIAdvisorConfig {
	return &storage.AIAdvisorConfig{
		ID:                  1,
		BaseURL:             defaultAIAdvisorBaseURL,
		Model:               defaultAIAdvisorModel,
		Authority:           "advisory",
		IntervalMinutes:     defaultAIAdvisorIntervalMinutes,
		TimeoutSeconds:      defaultAIAdvisorTimeoutSeconds,
		MaxOutputTokens:     defaultAIAdvisorMaxOutputTokens,
		DailyTokenBudget:    defaultAIAdvisorDailyTokenBudget,
		ConfidenceThreshold: defaultAIAdvisorConfidence,
	}
}

func loadAIAdvisorConfig(ctx context.Context, d *Deps) (*storage.AIAdvisorConfig, error) {
	cfg := defaultAIAdvisorConfig()
	err := d.DB.WithContext(ctx).Where("id = ?", 1).First(cfg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	applyAIAdvisorDefaults(cfg)
	return cfg, nil
}

func applyAIAdvisorDefaults(cfg *storage.AIAdvisorConfig) {
	if cfg == nil {
		return
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = defaultAIAdvisorBaseURL
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = defaultAIAdvisorModel
	}
	if strings.TrimSpace(cfg.Authority) == "" {
		cfg.Authority = "advisory"
	}
	if cfg.IntervalMinutes <= 0 {
		cfg.IntervalMinutes = defaultAIAdvisorIntervalMinutes
	}
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = defaultAIAdvisorTimeoutSeconds
	}
	if cfg.MaxOutputTokens <= 0 {
		cfg.MaxOutputTokens = defaultAIAdvisorMaxOutputTokens
	}
	if cfg.DailyTokenBudget <= 0 {
		cfg.DailyTokenBudget = defaultAIAdvisorDailyTokenBudget
	}
	if cfg.ConfidenceThreshold <= 0 || cfg.ConfidenceThreshold > 1 {
		cfg.ConfidenceThreshold = defaultAIAdvisorConfidence
	}
}

func normalizeAndValidateAIAdvisorConnection(cfg *storage.AIAdvisorConfig) error {
	if cfg == nil {
		return errors.New("AI advisor config is required")
	}
	baseURL, err := normalizeAIAdvisorBaseURL(cfg.BaseURL)
	if err != nil {
		return err
	}
	cfg.BaseURL = baseURL
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Model == "" {
		return errors.New("model is required")
	}
	if len(cfg.Model) > 128 {
		return errors.New("model is too long")
	}
	if cfg.TimeoutSeconds < 5 || cfg.TimeoutSeconds > 60 {
		return errors.New("timeout_seconds must be between 5 and 60")
	}
	return nil
}

func normalizeAndValidateAIAdvisorConfig(cfg *storage.AIAdvisorConfig) error {
	if err := normalizeAndValidateAIAdvisorConnection(cfg); err != nil {
		return err
	}
	cfg.Authority = strings.ToLower(strings.TrimSpace(cfg.Authority))
	switch cfg.Authority {
	case "advisory", "approval", "guarded_auto":
	default:
		return errors.New("authority must be advisory, approval, or guarded_auto")
	}
	if cfg.IntervalMinutes < 1 || cfg.IntervalMinutes > 1440 {
		return errors.New("interval_minutes must be between 1 and 1440")
	}
	if cfg.MaxOutputTokens < 128 || cfg.MaxOutputTokens > 8192 {
		return errors.New("max_output_tokens must be between 128 and 8192")
	}
	if cfg.DailyTokenBudget < 1_000 || cfg.DailyTokenBudget > 100_000_000 {
		return errors.New("daily_token_budget must be between 1000 and 100000000")
	}
	if math.IsNaN(cfg.ConfidenceThreshold) || math.IsInf(cfg.ConfidenceThreshold, 0) || cfg.ConfidenceThreshold < 0.5 || cfg.ConfidenceThreshold > 1 {
		return errors.New("confidence_threshold must be between 0.5 and 1")
	}
	return nil
}

func normalizeAIAdvisorBaseURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", errors.New("base_url is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid base_url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("base_url scheme must be http or https")
	}
	if parsed.Host == "" || parsed.User != nil {
		return "", errors.New("base_url must contain a host and must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("base_url must not contain a query or fragment")
	}
	if _, err := outbound.ValidateOutboundURL(raw); err != nil {
		return "", err
	}
	return raw, nil
}

func aiAdvisorChatEndpoint(baseURL string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if strings.HasSuffix(strings.ToLower(baseURL), "/chat/completions") {
		return baseURL
	}
	parsed, err := url.Parse(baseURL)
	if err == nil && (parsed.Path == "" || parsed.Path == "/") {
		return baseURL + "/v1/chat/completions"
	}
	return baseURL + "/chat/completions"
}

func resolveAIAdvisorAPIKey(d *Deps, cfg *storage.AIAdvisorConfig, draftKey string) (string, error) {
	if key := strings.TrimSpace(draftKey); key != "" {
		return key, nil
	}
	if cfg == nil || cfg.APIKeyCipher == "" {
		return "", errors.New("API key is not configured")
	}
	key, err := d.Cipher.Decrypt(cfg.APIKeyCipher)
	if err != nil {
		return "", fmt.Errorf("decrypt AI API key: %w", err)
	}
	if strings.TrimSpace(key) == "" {
		return "", errors.New("API key is empty")
	}
	return strings.TrimSpace(key), nil
}

func callAIAdvisorChat(
	ctx context.Context,
	d *Deps,
	cfg *storage.AIAdvisorConfig,
	apiKey string,
	messages []map[string]string,
	maxTokens int,
) (string, *aiAdvisorChatResponse, error) {
	newClient := func(proxyURL string) *resty.Client {
		timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
		if proxyURL != "" {
			tr := outbound.NewSafeTransport(10*time.Second, 8*time.Second, 20*time.Second)
			client := resty.New().
				SetTransport(tr).
				SetRedirectPolicy(resty.RedirectPolicyFunc(outbound.SafeRedirectCheck)).
				SetTimeout(timeout)
			client.SetProxy(proxyURL)
			return client
		}
		return resty.NewWithClient(safeOutboundClient(timeout)).
			SetRedirectPolicy(resty.RedirectPolicyFunc(outbound.SafeRedirectCheck))
	}
	proxyURL := ""
	if d != nil && d.Runtime != nil {
		if active, err := d.Runtime.CurrentProxy().ActiveURL(); err == nil {
			proxyURL = active
		}
	}
	body := map[string]any{
		"model":      cfg.Model,
		"messages":   messages,
		"max_tokens": maxTokens,
	}
	post := func(client *resty.Client) (*resty.Response, error) {
		return client.R().
			SetContext(ctx).
			SetHeader("Accept", "application/json").
			SetHeader("Content-Type", "application/json").
			SetHeader("Authorization", "Bearer "+apiKey).
			SetBody(body).
			Post(aiAdvisorChatEndpoint(cfg.BaseURL))
	}
	// AI endpoints operated alongside OPS are usually faster and more reliable
	// over direct egress. Keep the configured proxy as a network-error fallback.
	res, err := post(newClient(""))
	if err != nil && proxyURL != "" && ctx.Err() == nil {
		res, err = post(newClient(proxyURL))
	}
	if err != nil {
		return "", nil, fmt.Errorf("AI request failed: %w", err)
	}
	if res.StatusCode() < 200 || res.StatusCode() >= 300 {
		message := truncateText(strings.TrimSpace(res.String()), 800)
		message = strings.ReplaceAll(message, apiKey, "[redacted]")
		return "", nil, fmt.Errorf("AI endpoint returned HTTP %d: %s", res.StatusCode(), message)
	}
	var decoded aiAdvisorChatResponse
	if err := json.Unmarshal(res.Body(), &decoded); err != nil {
		return "", nil, fmt.Errorf("decode AI response: %w", err)
	}
	if decoded.Error != nil && strings.TrimSpace(decoded.Error.Message) != "" {
		message := strings.ReplaceAll(decoded.Error.Message, apiKey, "[redacted]")
		return "", nil, errors.New(truncateText(message, 800))
	}
	if len(decoded.Choices) == 0 {
		return "", nil, errors.New("AI response contains no choices")
	}
	content := strings.TrimSpace(decoded.Choices[0].Message.Content)
	if content == "" {
		return "", nil, errors.New("AI response content is empty")
	}
	return content, &decoded, nil
}

func runAIAdvisorEvaluation(ctx context.Context, d *Deps, trigger string) (view *aiAdvisorRunView, retErr error) {
	if d == nil || d.DB == nil || d.Cipher == nil {
		return nil, errors.New("AI advisor is unavailable")
	}
	select {
	case aiAdvisorRunGate <- struct{}{}:
		defer func() { <-aiAdvisorRunGate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	cfg, err := loadAIAdvisorConfig(ctx, d)
	if err != nil {
		return nil, err
	}
	if err := normalizeAndValidateAIAdvisorConfig(cfg); err != nil {
		return nil, err
	}
	key, err := resolveAIAdvisorAPIKey(d, cfg, "")
	if err != nil {
		return nil, err
	}
	used, err := aiAdvisorTokensUsedToday(ctx, d)
	if err != nil {
		return nil, err
	}
	if cfg.DailyTokenBudget > 0 && used >= cfg.DailyTokenBudget {
		return nil, fmt.Errorf("daily AI token budget reached: %d/%d", used, cfg.DailyTokenBudget)
	}

	started := time.Now()
	run := &storage.AIAdvisorRun{
		Trigger:   trigger,
		Status:    "running",
		Model:     cfg.Model,
		StartedAt: started,
	}
	if err := d.DB.WithContext(ctx).Create(run).Error; err != nil {
		return nil, err
	}
	defer func() {
		finished := time.Now()
		run.FinishedAt = &finished
		run.DurationMS = finished.Sub(started).Milliseconds()
		if retErr != nil {
			run.Status = "failed"
			run.ErrorMessage = truncateText(strings.ReplaceAll(retErr.Error(), key, "[redacted]"), 2000)
		}
		saveCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = d.DB.WithContext(saveCtx).Save(run).Error
	}()

	sub2DB, err := openSub2DB(ctx)
	if err != nil {
		return nil, fmt.Errorf("load Sub2API scheduler data: %w", err)
	}
	accounts, _, err := loadOHLaoSchedulerAccounts(ctx, sub2DB, "", 200)
	if err != nil {
		return nil, err
	}
	accountIDs := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		accountIDs = append(accountIDs, account.ID)
	}
	economics, err := loadAIAdvisorAccountEconomics(ctx, sub2DB, accountIDs)
	if err != nil {
		return nil, fmt.Errorf("load AI advisor account economics: %w", err)
	}
	ruleStates := map[int64]storage.AdaptiveDispatchState{}
	var states []storage.AdaptiveDispatchState
	if err := d.DB.WithContext(ctx).Find(&states).Error; err == nil {
		for _, state := range states {
			ruleStates[state.AccountID] = state
		}
	}
	discountByChannelName, discountByHost := loadAIAdvisorChannelDiscounts(ctx, d.DB)
	focusGroups := map[string]struct{}{}
	for _, account := range accounts {
		if !account.Schedulable || !strings.EqualFold(account.Status, "active") {
			continue
		}
		state := ruleStates[account.ID].RecommendedState
		if account.Requests1h <= 0 && account.Errors1h <= 0 && (state == "" || state == "healthy") {
			continue
		}
		for _, group := range account.Groups {
			focusGroups[group] = struct{}{}
		}
	}
	input := make([]aiAdvisorAccountInput, 0, len(accounts))
	accountByID := make(map[int64]ohlaoSchedulerAccount, len(accounts))
	now := time.Now()
	for _, account := range accounts {
		if !account.Schedulable || !strings.EqualFold(account.Status, "active") {
			continue
		}
		ruleState, hasRuleState := ruleStates[account.ID]
		state := ruleState.RecommendedState
		if state == "" {
			state = "unknown"
		}
		sharesFocusGroup := false
		for _, group := range account.Groups {
			if _, ok := focusGroups[group]; ok {
				sharesFocusGroup = true
				break
			}
		}
		include := account.Requests1h > 0 || account.Errors1h > 0 ||
			(state != "healthy" && state != "unknown") || sharesFocusGroup
		if !include {
			continue
		}
		accountByID[account.ID] = account
		discountRate := resolveAIAdvisorAccountDiscount(account, ruleState, hasRuleState, discountByChannelName, discountByHost)
		economic := economics[account.ID]
		discountedUpstream := economic.UpstreamCost * discountRate
		grossProfit := 0.0
		var margin *float64
		economicsSource := ""
		if economic.Samples > 0 {
			grossProfit = economic.Revenue - discountedUpstream
		}
		if economic.Samples > 0 && economic.Revenue > 0 {
			value := grossProfit / economic.Revenue
			margin = &value
			economicsSource = "realtime_1h"
		}
		if hasRuleState && ruleState.ProfitKnown && (ruleState.CostSource == "ledger_daily" || margin == nil) {
			value := ruleState.ProfitMargin1h
			margin = &value
			economicsSource = ruleState.CostSource
			if economic.Samples > 0 && economic.Revenue > 0 {
				grossProfit = economic.Revenue * value
				discountedUpstream = economic.Revenue - grossProfit
			}
		}
		rulePriority := account.Priority
		ruleAvailable := account.TempUnschedulableUntil == nil || !account.TempUnschedulableUntil.After(now)
		if hasRuleState {
			rulePriority = ruleState.PlannedPriority
			ruleAvailable = ruleState.PlannedAvailable
		}
		input = append(input, aiAdvisorAccountInput{
			ID:                     account.ID,
			Name:                   truncateText(account.Name, 120),
			Platform:               account.Platform,
			Status:                 account.Status,
			Schedulable:            account.Schedulable,
			Priority:               account.Priority,
			RuleState:              state,
			RulePriority:           rulePriority,
			RuleAvailable:          ruleAvailable,
			Groups:                 account.Groups,
			Requests1h:             account.Requests1h,
			Errors1h:               account.Errors1h,
			ErrorRate1h:            account.ErrorRate1h,
			TTFTP50Ms:              account.TTFTP50Ms,
			TTFTP90Ms:              account.TTFTP90Ms,
			Revenue1h:              economic.Revenue,
			UpstreamCost1h:         discountedUpstream,
			GrossProfit1h:          grossProfit,
			Margin1h:               margin,
			ChannelDiscountRate:    discountRate,
			EconomicsSource:        economicsSource,
			EconomicsSamples1h:     economic.Samples,
			HealthState:            state,
			TemporarilyUnavailable: account.TempUnschedulableUntil != nil && account.TempUnschedulableUntil.After(now),
		})
	}
	sort.SliceStable(input, func(i, j int) bool {
		leftRank := aiAdvisorInputRank(input[i])
		rightRank := aiAdvisorInputRank(input[j])
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		if input[i].Errors1h != input[j].Errors1h {
			return input[i].Errors1h > input[j].Errors1h
		}
		if input[i].Requests1h != input[j].Requests1h {
			return input[i].Requests1h > input[j].Requests1h
		}
		return input[i].ID < input[j].ID
	})
	if len(input) > aiAdvisorMaxInputAccounts {
		input = input[:aiAdvisorMaxInputAccounts]
	}
	selectedAccounts := make(map[int64]ohlaoSchedulerAccount, len(input))
	for _, item := range input {
		selectedAccounts[item.ID] = accountByID[item.ID]
	}
	accountByID = selectedAccounts
	run.InputAccounts = len(input)
	if len(input) == 0 {
		result := &aiAdvisorEvaluationResult{
			GeneratedAt:             time.Now(),
			Summary:                 "当前无可调度活跃账号，跳过本次 AI 评估",
			Confidence:              1,
			Recommendations:         []aiAdvisorRecommendation{},
			AutomaticActionsApplied: false,
		}
		rawResult, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			return nil, marshalErr
		}
		run.Status = "completed"
		run.Summary = result.Summary
		run.ResultJSON = string(rawResult)
		finished := time.Now()
		run.FinishedAt = &finished
		run.DurationMS = finished.Sub(started).Milliseconds()
		if err := d.DB.WithContext(ctx).Save(run).Error; err != nil {
			return nil, err
		}
		converted := aiAdvisorRunToView(run)
		return &converted, nil
	}
	dispatchEvidence, err := loadAIAdvisorDispatchEvidence(ctx, d)
	if err != nil {
		return nil, fmt.Errorf("load AI advisor dispatch evidence: %w", err)
	}
	promptPayload := map[string]any{
		"task": "Create a bounded AI overlay for the existing rule routing plan. Improve routing only within the rule plan's safety boundaries.",
		"constraints": []string{
			"Return JSON only.",
			"Recommend only accounts that should change; omit accounts that should stay unchanged.",
			"target_priority is required for prioritize, deprioritize and adjust_priority.",
			"Priority uses ascending order: 0 is highest priority and 999 is lowest priority.",
			"For prioritize, target_priority must be strictly lower than both current priority and rule_priority; for deprioritize, it must be strictly higher than both.",
			"rule_state and rule_available are hard safety boundaries. Never reactivate, reprioritize or override a rule availability change.",
			"When rule_priority is numerically greater than current priority, the rule has downgraded traffic: only keep it or further increase priority number, never promote it.",
			"When rule_priority is numerically lower than current priority, the rule has promoted traffic: use adjust_priority only to soften it within the rule_priority..current_priority range.",
			"Do not default to only deprioritization. When a healthier, stable and faster eligible account exists in the same group, recommend bounded prioritize to receive traffic released by a riskier account.",
			"Prefer higher-margin, stable and fast accounts when economics are complete. When economics are missing, use only stability and latency; never infer margin.",
			"Do not accept a success-rate decline greater than 0.2 percentage points merely to improve margin.",
			"Do not improve margin by materially increasing TTFT or total duration.",
			"Use recent dispatch events and state counts to avoid oscillating priorities.",
			"Never recommend reactivating an account that is manually disabled or unschedulable.",
			"Never bypass open or degraded health states.",
			"Pause and recovery are candidates for human review only.",
			"Unknown cost must not be treated as profit.",
			"Use only account IDs present in the input.",
		},
		"output_schema": map[string]any{
			"summary":    "string",
			"confidence": "number 0..1",
			"recommendations": []map[string]any{{
				"account_id":      1,
				"action":          "keep|observe|prioritize|deprioritize|adjust_priority|pause_candidate|recover_candidate",
				"target_priority": "integer 0..999; required for prioritize, deprioritize and adjust_priority; otherwise null",
				"confidence":      "number 0..1",
				"reason":          "string",
			}},
		},
		"dispatch_evidence": dispatchEvidence,
		"accounts":          input,
	}
	encoded, err := json.Marshal(promptPayload)
	if err != nil {
		return nil, err
	}
	messages := []map[string]string{
		{"role": "system", "content": "You are a conservative operations advisor. Produce one strict JSON object and no markdown."},
		{"role": "user", "content": string(encoded)},
	}
	content, response, err := callAIAdvisorChat(ctx, d, cfg, key, messages, cfg.MaxOutputTokens)
	if err != nil {
		return nil, err
	}
	run.PromptTokens = response.Usage.PromptTokens
	run.CompletionTokens = response.Usage.CompletionTokens
	run.TotalTokens = response.Usage.TotalTokens
	result, err := parseAIAdvisorEvaluation(content, accountByID, cfg.ConfidenceThreshold)
	if err != nil {
		return nil, err
	}
	result.GeneratedAt = time.Now()
	result.AutomaticActionsApplied = false
	if cfg.Authority == "guarded_auto" && !sub2api.IsSchedulerWriteDisabled() {
		applied := applyGuardedAutoAIRecommendations(ctx, d.DB, newSub2APIWriter(), result, ruleStates, accountByID, time.Now())
		if applied > 0 {
			result.AutomaticActionsApplied = true
		}
	}
	rawResult, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	run.Status = "completed"
	run.Summary = truncateText(result.Summary, 2000)
	run.ResultJSON = string(rawResult)
	finished := time.Now()
	run.FinishedAt = &finished
	run.DurationMS = finished.Sub(started).Milliseconds()
	if err := d.DB.WithContext(ctx).Save(run).Error; err != nil {
		return nil, err
	}
	converted := aiAdvisorRunToView(run)
	return &converted, nil
}

func loadAIAdvisorAccountEconomics(ctx context.Context, db *sql.DB, accountIDs []int64) (map[int64]aiAdvisorAccountEconomics, error) {
	result := make(map[int64]aiAdvisorAccountEconomics, len(accountIDs))
	if db == nil || len(accountIDs) == 0 {
		return result, nil
	}
	rows, err := db.QueryContext(ctx, `
		select account_id,
		       count(coalesce(account_stats_cost, total_cost)),
		       coalesce(sum(actual_cost), 0)::double precision,
		       coalesce(sum(coalesce(account_stats_cost, total_cost) * coalesce(account_rate_multiplier, 1)), 0)::double precision
		from usage_logs
		where account_id = any($1)
		  and created_at > now() - interval '1 hour'
		group by account_id
	`, pq.Array(accountIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var accountID int64
		var item aiAdvisorAccountEconomics
		if err := rows.Scan(&accountID, &item.Samples, &item.Revenue, &item.UpstreamCost); err != nil {
			return nil, err
		}
		result[accountID] = item
	}
	return result, rows.Err()
}

func loadAIAdvisorChannelDiscounts(ctx context.Context, db *gorm.DB) (map[string]float64, map[string]float64) {
	byName := map[string]float64{}
	byHost := map[string]float64{}
	if db == nil {
		return byName, byHost
	}
	var channels []storage.Channel
	if err := db.WithContext(ctx).Where("archived_at IS NULL").Find(&channels).Error; err != nil {
		return byName, byHost
	}
	for _, ch := range channels {
		d := effectiveChannelDiscountRate(ch.DiscountRate)
		if name := strings.ToLower(strings.TrimSpace(ch.Name)); name != "" {
			byName[name] = d
		}
		if host := normalizeAIAdvisorURLHost(ch.SiteURL); host != "" {
			byHost[host] = d
		}
		if strings.TrimSpace(ch.URLAliasesJSON) != "" {
			var aliases []string
			if json.Unmarshal([]byte(ch.URLAliasesJSON), &aliases) == nil {
				for _, alias := range aliases {
					if host := normalizeAIAdvisorURLHost(alias); host != "" {
						byHost[host] = d
					}
				}
			}
		}
	}
	return byName, byHost
}

func normalizeAIAdvisorURLHost(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(parsed.Host))
}

func resolveAIAdvisorAccountDiscount(
	account ohlaoSchedulerAccount,
	ruleState storage.AdaptiveDispatchState,
	hasRuleState bool,
	byName map[string]float64,
	byHost map[string]float64,
) float64 {
	if hasRuleState && ruleState.DiscountRate > 0 && !math.IsNaN(ruleState.DiscountRate) && !math.IsInf(ruleState.DiscountRate, 0) {
		return ruleState.DiscountRate
	}
	for _, chName := range account.Channels {
		if d, ok := byName[strings.ToLower(strings.TrimSpace(chName))]; ok {
			return d
		}
	}
	if host := normalizeAIAdvisorURLHost(account.BaseURL); host != "" {
		if d, ok := byHost[host]; ok {
			return d
		}
	}
	return 1.0
}

func applyGuardedAutoAIRecommendations(
	ctx context.Context,
	opsDB *gorm.DB,
	writer sub2api.Writer,
	result *aiAdvisorEvaluationResult,
	ruleStates map[int64]storage.AdaptiveDispatchState,
	accountByID map[int64]ohlaoSchedulerAccount,
	now time.Time,
) int {
	if opsDB == nil || writer == nil || result == nil {
		return 0
	}
	store := storage.NewAdaptiveDispatchStates(opsDB)
	applied := 0
	for _, rec := range result.Recommendations {
		if !rec.Eligible || rec.RequiresApproval || rec.TargetPriority == nil {
			continue
		}
		target := *rec.TargetPriority
		if target < 10 || target > 899 {
			continue
		}
		account, ok := accountByID[rec.AccountID]
		if !ok || !account.Schedulable || !strings.EqualFold(account.Status, "active") {
			continue
		}
		if account.TempUnschedulableUntil != nil && account.TempUnschedulableUntil.After(now) {
			continue
		}
		diff := target - account.Priority
		if diff < 0 {
			diff = -diff
		}
		if diff == 0 || diff > 200 {
			continue
		}
		ruleState, hasRule := ruleStates[rec.AccountID]
		if hasRule {
			if !ruleState.PlannedAvailable || (ruleState.RecommendedState != "" && ruleState.RecommendedState != "healthy") {
				continue
			}
			switch rec.Action {
			case "prioritize":
				if target >= account.Priority || target >= ruleState.PlannedPriority {
					continue
				}
			case "deprioritize":
				if target <= account.Priority || target <= ruleState.PlannedPriority {
					continue
				}
			case "adjust_priority":
				if ruleState.PlannedPriority < account.Priority && (target < ruleState.PlannedPriority || target >= account.Priority) {
					continue
				}
				if ruleState.PlannedPriority > account.Priority && (target > ruleState.PlannedPriority || target <= account.Priority) {
					continue
				}
			default:
				continue
			}
		} else if rec.Action != "prioritize" && rec.Action != "deprioritize" && rec.Action != "adjust_priority" {
			continue
		}

		reason := truncateText(fmt.Sprintf("ohlao-ai-auto:%s: %s", rec.Action, strings.TrimSpace(rec.Reason)), 220)
		if _, err := writer.SetAccountPriority(ctx, rec.AccountID, target, reason); err != nil {
			continue
		}

		var st storage.AdaptiveDispatchState
		if hasRule {
			st = ruleState
		} else {
			_ = opsDB.WithContext(ctx).Where("account_id = ?", rec.AccountID).First(&st).Error
		}
		if st.AccountID == 0 {
			st.AccountID = rec.AccountID
			st.State = "healthy"
			st.RecommendedState = "healthy"
		}
		st.AccountName = account.Name
		st.Platform = account.Platform
		if !st.HasBaselinePriority {
			st.BaselinePriority = account.Priority
			st.HasBaselinePriority = true
		}
		st.PriorityApplied = true
		st.AutoPriority = target
		st.ActualPriority = target
		st.ActionApplied = true
		st.LastAction = "ai_auto_apply"
		st.LastReason = truncateText(fmt.Sprintf("[AI自动:%s] %s", rec.Action, rec.Reason), 500)
		st.LastActionAt = &now
		_ = store.Save(ctx, &st)
		_ = store.RecordEvent(ctx, &storage.AdaptiveDispatchEvent{
			AccountID:        rec.AccountID,
			AccountName:      account.Name,
			GroupNames:       strings.Join(account.Groups, ", "),
			Action:           "ai_auto_apply",
			PreviousPriority: account.Priority,
			TargetPriority:   target,
			Reason:           truncateText(fmt.Sprintf("[AI自动:%s] %s", rec.Action, rec.Reason), 500),
			Mode:             "guarded_auto",
			CreatedAt:        now,
		})
		applied++
	}
	return applied
}

func loadAIAdvisorDispatchEvidence(ctx context.Context, d *Deps) (map[string]any, error) {
	store := storage.NewAdaptiveDispatchStates(d.DB)
	states, err := store.List(ctx)
	if err != nil {
		return nil, err
	}
	events, err := store.ListEvents(ctx, 15)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, st := range states {
		counts[st.RecommendedState]++
	}
	return map[string]any{
		"state_counts":  counts,
		"recent_events": events,
	}, nil
}

func parseAIAdvisorEvaluation(content string, accounts map[int64]ohlaoSchedulerAccount, threshold float64) (*aiAdvisorEvaluationResult, error) {
	content = strings.TrimSpace(content)
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start < 0 || end < start {
		return nil, errors.New("AI response is not a JSON object")
	}
	var raw struct {
		Summary         string  `json:"summary"`
		Confidence      float64 `json:"confidence"`
		Recommendations []struct {
			AccountID      int64   `json:"account_id"`
			Action         string  `json:"action"`
			TargetPriority *int64  `json:"target_priority"`
			Confidence     float64 `json:"confidence"`
			Reason         string  `json:"reason"`
		} `json:"recommendations"`
	}
	if err := json.Unmarshal([]byte(content[start:end+1]), &raw); err != nil {
		return nil, fmt.Errorf("decode AI recommendation: %w", err)
	}
	if math.IsNaN(raw.Confidence) || math.IsInf(raw.Confidence, 0) {
		raw.Confidence = 0
	}
	raw.Confidence = math.Max(0, math.Min(1, raw.Confidence))
	allowedActions := map[string]bool{
		"keep": true, "observe": true, "prioritize": true, "deprioritize": true, "adjust_priority": true,
		"pause_candidate": true, "recover_candidate": true,
	}
	result := &aiAdvisorEvaluationResult{
		Summary:         truncateText(strings.TrimSpace(raw.Summary), 2000),
		Confidence:      raw.Confidence,
		Recommendations: []aiAdvisorRecommendation{},
	}
	for _, item := range raw.Recommendations {
		if len(result.Recommendations) >= 50 {
			break
		}
		account, ok := accounts[item.AccountID]
		if !ok {
			continue
		}
		action := strings.ToLower(strings.TrimSpace(item.Action))
		if !allowedActions[action] {
			continue
		}
		if item.TargetPriority != nil && (*item.TargetPriority < 0 || *item.TargetPriority > 999) {
			item.TargetPriority = nil
		}
		confidence := item.Confidence
		if math.IsNaN(confidence) || math.IsInf(confidence, 0) {
			confidence = 0
		}
		confidence = math.Max(0, math.Min(1, confidence))
		requiresApproval := action == "pause_candidate" || action == "recover_candidate"
		validPriorityChange := true
		switch action {
		case "prioritize":
			validPriorityChange = item.TargetPriority != nil && *item.TargetPriority < account.Priority
		case "deprioritize":
			validPriorityChange = item.TargetPriority != nil && *item.TargetPriority > account.Priority
		case "adjust_priority":
			validPriorityChange = item.TargetPriority != nil && *item.TargetPriority != account.Priority
		}
		eligible := confidence >= threshold && !requiresApproval && validPriorityChange
		if !account.Schedulable || !strings.EqualFold(account.Status, "active") {
			if action != "keep" && action != "observe" {
				eligible = false
				requiresApproval = true
			}
		}
		result.Recommendations = append(result.Recommendations, aiAdvisorRecommendation{
			AccountID:        item.AccountID,
			AccountName:      account.Name,
			Action:           action,
			TargetPriority:   item.TargetPriority,
			Confidence:       confidence,
			Eligible:         eligible,
			RequiresApproval: requiresApproval,
			Reason:           truncateText(strings.TrimSpace(item.Reason), 500),
		})
	}
	if result.Summary == "" {
		result.Summary = "AI evaluation completed"
	}
	return result, nil
}

func loadAIAdvisorRuns(ctx context.Context, d *Deps, limit int) ([]storage.AIAdvisorRun, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	var runs []storage.AIAdvisorRun
	err := d.DB.WithContext(ctx).Order("started_at desc, id desc").Limit(limit).Find(&runs).Error
	return runs, err
}

func aiAdvisorRunToView(run *storage.AIAdvisorRun) aiAdvisorRunView {
	view := aiAdvisorRunView{
		ID:               run.ID,
		Trigger:          run.Trigger,
		Status:           run.Status,
		Model:            run.Model,
		StartedAt:        run.StartedAt,
		FinishedAt:       run.FinishedAt,
		DurationMS:       run.DurationMS,
		InputAccounts:    run.InputAccounts,
		PromptTokens:     run.PromptTokens,
		CompletionTokens: run.CompletionTokens,
		TotalTokens:      run.TotalTokens,
		Summary:          run.Summary,
		ErrorMessage:     run.ErrorMessage,
	}
	if strings.TrimSpace(run.ResultJSON) != "" {
		var result aiAdvisorEvaluationResult
		if json.Unmarshal([]byte(run.ResultJSON), &result) == nil {
			if result.Recommendations == nil {
				result.Recommendations = []aiAdvisorRecommendation{}
			}
			view.Result = &result
		}
	}
	return view
}

func aiAdvisorTokensUsedToday(ctx context.Context, d *Deps) (int64, error) {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var total int64
	err := d.DB.WithContext(ctx).Model(&storage.AIAdvisorRun{}).
		Where("started_at >= ?", start).
		Select("coalesce(sum(total_tokens), 0)").
		Scan(&total).Error
	return total, err
}

func truncateText(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max]
}

// RunScheduledAIAdvisorTick runs one scheduled AI advisor check if enabled and due.
func RunScheduledAIAdvisorTick(ctx context.Context, d *Deps) error {
	if d == nil || d.DB == nil || d.Cipher == nil {
		return nil
	}
	runScheduledAIAdvisor(ctx, d)
	return nil
}

func runScheduledAIAdvisor(ctx context.Context, d *Deps) {
	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	cfg, err := loadAIAdvisorConfig(checkCtx, d)
	if err != nil || !cfg.Enabled || !cfg.AutoSchedule || cfg.APIKeyCipher == "" {
		cancel()
		return
	}
	var last storage.AIAdvisorRun
	err = d.DB.WithContext(checkCtx).Order("started_at desc, id desc").First(&last).Error
	cancel()
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}
	if err == nil && time.Since(last.StartedAt) < time.Duration(cfg.IntervalMinutes)*time.Minute {
		return
	}
	runCtx, runCancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutSeconds+20)*time.Second)
	defer runCancel()
	if _, err := runAIAdvisorEvaluation(runCtx, d, "scheduled"); err != nil && d.Log != nil {
		d.Log.Warn("AI advisor scheduled evaluation failed", "err", err)
	}
}
