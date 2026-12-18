package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type ownedPoolSnapshot struct {
	GeneratedAt time.Time          `json:"generated_at"`
	Source      ohlaoSourceState   `json:"source"`
	SiteID      uint               `json:"site_id"`
	SiteName    string             `json:"site_name"`
	Kind        string             `json:"kind"`
	Summary     ownedPoolSummary   `json:"summary"`
	Accounts    []ownedPoolAccount `json:"accounts"`
	Metrics     map[string]any     `json:"metrics,omitempty"`
}

type ownedPoolSummary struct {
	Total           int64   `json:"total"`
	Active          int64   `json:"active"`
	Available       int64   `json:"available"`
	Unavailable     int64   `json:"unavailable"`
	Error           int64   `json:"error"`
	RateLimited     int64   `json:"rate_limited"`
	ActiveRequests  int64   `json:"active_requests"`
	TotalRequests   int64   `json:"total_requests"`
	SuccessRequests int64   `json:"success_requests"`
	ErrorRequests   int64   `json:"error_requests"`
	QPS             float64 `json:"qps,omitempty"`
	TPS             float64 `json:"tps,omitempty"`
	ErrorRate       float64 `json:"error_rate,omitempty"`
}

type ownedPoolAccount struct {
	ID              string   `json:"id,omitempty"`
	Name            string   `json:"name,omitempty"`
	Email           string   `json:"email,omitempty"`
	Status          string   `json:"status,omitempty"`
	PlanType        string   `json:"plan_type,omitempty"`
	HealthTier      string   `json:"health_tier,omitempty"`
	Available       bool     `json:"available"`
	ActiveRequests  int64    `json:"active_requests"`
	TotalRequests   int64    `json:"total_requests"`
	SuccessRequests int64    `json:"success_requests"`
	ErrorRequests   int64    `json:"error_requests"`
	UsagePercent5h  *float64 `json:"usage_percent_5h,omitempty"`
	UsagePercent7d  *float64 `json:"usage_percent_7d,omitempty"`
	LastUsedAt      string   `json:"last_used_at,omitempty"`
	Reset5hAt       string   `json:"reset_5h_at,omitempty"`
	Reset7dAt       string   `json:"reset_7d_at,omitempty"`
	ProxyURL        string   `json:"proxy_url,omitempty"`
	LatestError     string   `json:"latest_error,omitempty"`
}

type ownedPoolAccountLedger struct {
	GeneratedAt time.Time                     `json:"generated_at"`
	Source      ohlaoSourceState              `json:"source"`
	SiteID      uint                          `json:"site_id"`
	SiteName    string                        `json:"site_name"`
	Kind        string                        `json:"kind"`
	Summary     ownedPoolAccountLedgerSummary `json:"summary"`
	Items       []ownedPoolAccountLedgerItem  `json:"items"`
}

type ownedPoolAccountLedgerSummary struct {
	GatewayInstanceID      string   `json:"gateway_instance_id,omitempty"`
	GatewayRangeOnly       bool     `json:"gateway_range_only,omitempty"`
	TotalAccounts          int64    `json:"total_accounts"`
	ActiveAccounts         int64    `json:"active_accounts"`
	DisabledAccounts       int64    `json:"disabled_accounts"`
	TotalRequests          int64    `json:"total_requests"`
	SuccessRequests        int64    `json:"success_requests"`
	FailureRequests        int64    `json:"failure_requests"`
	TotalTokens            int64    `json:"total_tokens"`
	InputTokens            int64    `json:"input_tokens"`
	OutputTokens           int64    `json:"output_tokens"`
	ReasoningTokens        int64    `json:"reasoning_tokens"`
	CachedTokens           int64    `json:"cached_tokens"`
	ManualCost             float64  `json:"manual_cost"`
	GatewaySource          string   `json:"gateway_source,omitempty"`
	GatewayRangeLabel      string   `json:"gateway_range_label,omitempty"`
	GatewayRequests        int64    `json:"gateway_requests"`
	GatewayBilledCost      float64  `json:"gateway_billed_cost"`
	GatewayTotalRequests   int64    `json:"gateway_total_requests"`
	GatewayTotalBilledCost float64  `json:"gateway_total_billed_cost"`
	GatewayAccountCount    int64    `json:"gateway_account_count"`
	GatewayAccountNames    []string `json:"gateway_account_names,omitempty"`
	GatewayMatchedBaseURL  string   `json:"gateway_matched_base_url,omitempty"`
	GatewayBillingError    string   `json:"gateway_billing_error,omitempty"`
}

type ownedPoolAccountLedgerItem struct {
	ID                      string  `json:"id"`
	Name                    string  `json:"name"`
	DisplayName             string  `json:"display_name,omitempty"`
	AccountKind             string  `json:"account_kind,omitempty"`
	Provider                string  `json:"provider,omitempty"`
	PlanType                string  `json:"plan_type,omitempty"`
	FileName                string  `json:"file_name,omitempty"`
	Disabled                bool    `json:"disabled"`
	Deleted                 bool    `json:"deleted"`
	TotalRequests           int64   `json:"total_requests"`
	SuccessRequests         int64   `json:"success_requests"`
	FailureRequests         int64   `json:"failure_requests"`
	InputTokens             int64   `json:"input_tokens"`
	OutputTokens            int64   `json:"output_tokens"`
	ReasoningTokens         int64   `json:"reasoning_tokens"`
	CachedTokens            int64   `json:"cached_tokens"`
	TotalTokens             int64   `json:"total_tokens"`
	ManualCost              float64 `json:"manual_cost"`
	GatewayBilledCost       float64 `json:"gateway_billed_cost"`
	GatewayRequests         int64   `json:"gateway_requests"`
	GatewayBillingAllocated bool    `json:"gateway_billing_allocated,omitempty"`
	GatewayBillingBasis     string  `json:"gateway_billing_basis,omitempty"`
	Currency                string  `json:"currency"`
	Note                    string  `json:"note,omitempty"`
	FirstUsedAt             string  `json:"first_used_at,omitempty"`
	LastUsedAt              string  `json:"last_used_at,omitempty"`
	StatsUpdatedAt          string  `json:"stats_updated_at,omitempty"`
}

type accountLedgerCostInput struct {
	AccountID   string  `json:"account_id" binding:"required"`
	AccountName string  `json:"account_name"`
	AccountKind string  `json:"account_kind"`
	ManualCost  float64 `json:"manual_cost"`
	Currency    string  `json:"currency"`
	Note        string  `json:"note"`
}

func collectOwnedSitePoolSnapshot(c *gin.Context, d *Deps) {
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

	snapshot, collectErr := collectOwnedPool(c.Request.Context(), d, site)
	now := time.Now()
	errText := ""
	if collectErr != nil {
		errText = collectErr.Error()
		snapshot = emptyOwnedPoolSnapshot(site, errText)
	}
	if err := d.OwnedSites.UpdatePoolCheck(site.ID, now, errText); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func collectOwnedSiteAccountLedger(c *gin.Context, d *Deps) {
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
	if !ownedSiteIsPool(site) || !site.Enabled {
		fail(c, http.StatusConflict, fmt.Errorf("请选择启用的号池"))
		return
	}
	billingRange := ohlaoBillingRangeFromQuery(c)
	ledger, err := collectOwnedPoolAccountLedger(c.Request.Context(), d, site, billingRange, c.Query("instance_id"))
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": ledger})
}

func updateOwnedSiteAccountLedgerCost(c *gin.Context, d *Deps) {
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
	if !ownedSiteIsPool(site) || !site.Enabled {
		fail(c, http.StatusConflict, fmt.Errorf("请选择启用的号池"))
		return
	}
	var in accountLedgerCostInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	accountID := strings.TrimSpace(in.AccountID)
	if accountID == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("account_id is required"))
		return
	}
	currency := strings.TrimSpace(in.Currency)
	if currency == "" {
		currency = "USD"
	}
	row := &storage.OwnedPoolAccountCost{
		SiteID:      site.ID,
		AccountID:   accountID,
		AccountName: strings.TrimSpace(in.AccountName),
		AccountKind: strings.TrimSpace(in.AccountKind),
		ManualCost:  in.ManualCost,
		Currency:    currency,
		Note:        strings.TrimSpace(in.Note),
	}
	if err := d.OwnedSites.UpsertAccountCost(row); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": row})
}

func isGenericOpenSourcePoolKind(kind string) bool {
	switch kind {
	case "sub2api", "newapi", "oneapi", "veloera", "claude_relay", "litellm", "gptload", "openai_pool", "custom":
		return true
	default:
		return false
	}
}

func collectOwnedPool(ctx context.Context, d *Deps, site *storage.OwnedSite) (*ownedPoolSnapshot, error) {
	kind := normalizeOwnedSiteKind(site.SiteKind, site.Name, site.URL)
	if kind != "codex2api" && kind != "cpa" && !isGenericOpenSourcePoolKind(kind) {
		return nil, fmt.Errorf("site kind %q has no account collector", kind)
	}
	if !site.CollectorEnabled {
		return nil, fmt.Errorf("collector is disabled")
	}
	baseURL := strings.TrimSpace(site.CollectorURL)
	if baseURL == "" {
		baseURL = defaultCollectorURL(site)
	}
	if baseURL == "" && kind != "codex2api" && kind != "cpa" {
		baseURL = strings.TrimRight(strings.TrimSpace(site.URL), "/")
	}
	if baseURL == "" {
		return nil, fmt.Errorf("collector url is empty")
	}
	secret := ""
	if site.CollectorSecretCipher != "" {
		if d.Cipher == nil {
			return nil, fmt.Errorf("cipher is not configured")
		}
		raw, err := d.Cipher.Decrypt(site.CollectorSecretCipher)
		if err != nil {
			return nil, err
		}
		secret = raw
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	switch kind {
	case "codex2api":
		return collectCodex2APIPool(ctx, site, baseURL, secret)
	case "cpa":
		return collectCPAPool(ctx, site, baseURL, secret)
	case "newapi", "oneapi", "veloera":
		if strings.TrimSpace(secret) != "" {
			if snap, err := collectNewAPIPool(ctx, site, kind, baseURL, secret); err == nil {
				return snap, nil
			} else if cred := parseNewAPISiteCredential(site, secret, baseURL); cred.Mode == "api" {
				return nil, err
			}
		}
		return collectGenericOpenSourcePool(ctx, site, kind, baseURL, secret)
	default:
		return collectGenericOpenSourcePool(ctx, site, kind, baseURL, secret)
	}
}

func collectGenericOpenSourcePool(ctx context.Context, site *storage.OwnedSite, kind, baseURL, secret string) (*ownedPoolSnapshot, error) {
	statusCode, latencyMS, probeErr := probeOwnedSite(ctx, site.URL)
	expected := site.ExpectedStatus
	if expected == 0 {
		expected = 200
	}
	probeOK := probeErr == nil && statusCode != nil && *statusCode == expected

	snap := &ownedPoolSnapshot{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: probeOK},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        kind,
		Accounts:    []ownedPoolAccount{},
		Metrics:     map[string]any{},
	}
	if statusCode != nil {
		snap.Metrics["http_status"] = *statusCode
	}
	if latencyMS != nil {
		snap.Metrics["latency_ms"] = *latencyMS
	}
	if probeErr != nil {
		snap.Source.Error = probeErr.Error()
	} else if !probeOK && statusCode != nil {
		snap.Source.Error = fmt.Sprintf("HTTP %d (expected %d)", *statusCode, expected)
	}

	// 若用户填了采集器地址与秘钥，顺带尝试兼容 JSON 接口抓取账号数组
	if strings.TrimSpace(site.CollectorURL) != "" {
		var raw any
		if err := getCollectorJSON(ctx, strings.TrimRight(baseURL, "/"), secret, &raw); err == nil {
			rows := extractObjectList(raw)
			for _, row := range rows {
				acc := normalizeOwnedPoolAccountLedgerItem(row)
				if acc.ID == "" {
					continue
				}
				avail := !acc.Disabled && !acc.Deleted
				snap.Accounts = append(snap.Accounts, ownedPoolAccount{
					ID:              acc.ID,
					Name:            acc.Name,
					Email:           firstString(row, "email"),
					Status:          firstString(row, "status", "account_status"),
					Available:       avail,
					TotalRequests:   acc.TotalRequests,
					SuccessRequests: acc.SuccessRequests,
					ErrorRequests:   acc.FailureRequests,
					LastUsedAt:      acc.LastUsedAt,
				})
				snap.Summary.Total++
				if avail {
					snap.Summary.Active++
					snap.Summary.Available++
				} else {
					snap.Summary.Unavailable++
				}
				snap.Summary.TotalRequests += acc.TotalRequests
				snap.Summary.SuccessRequests += acc.SuccessRequests
				snap.Summary.ErrorRequests += acc.FailureRequests
			}
			if len(snap.Accounts) > 0 {
				snap.Source.Connected = true
				snap.Source.Error = ""
			}
		}
	}
	return snap, nil
}

func collectOwnedPoolAccountLedger(ctx context.Context, d *Deps, site *storage.OwnedSite, billingRange ohlaoBillingRange, instanceID string) (*ownedPoolAccountLedger, error) {
	kind := normalizeOwnedSiteKind(site.SiteKind, site.Name, site.URL)
	if kind != "cpa" && kind != "codex2api" && !isGenericOpenSourcePoolKind(kind) {
		return nil, fmt.Errorf("site kind %q has no account ledger collector", kind)
	}
	if !site.CollectorEnabled {
		return nil, fmt.Errorf("collector is disabled")
	}
	baseURL := strings.TrimSpace(site.CollectorURL)
	if baseURL == "" {
		baseURL = defaultCollectorURL(site)
	}
	if baseURL == "" && isGenericOpenSourcePoolKind(kind) {
		baseURL = strings.TrimRight(strings.TrimSpace(site.URL), "/")
	}
	secret := ""
	if site.CollectorSecretCipher != "" {
		if d.Cipher == nil {
			return nil, fmt.Errorf("cipher is not configured")
		}
		raw, err := d.Cipher.Decrypt(site.CollectorSecretCipher)
		if err != nil {
			return nil, err
		}
		secret = raw
	}
	if baseURL == "" {
		return nil, fmt.Errorf("collector url is empty")
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	costs, err := d.OwnedSites.ListAccountCosts(site.ID)
	if err != nil {
		return nil, err
	}
	gatewayBilling, gatewayBillingErr := loadScopedPoolBilling(ctx, d, site, instanceID, billingRange)
	if kind == "codex2api" {
		return collectCodex2APIAccountLedger(ctx, site, baseURL, secret, costs, billingRange, gatewayBilling, gatewayBillingErr)
	}
	if kind == "cpa" {
		return collectCPAAccountLedger(ctx, site, baseURL, secret, costs, billingRange, gatewayBilling, gatewayBillingErr)
	}
	if (kind == "newapi" || kind == "oneapi" || kind == "veloera") && strings.TrimSpace(secret) != "" {
		ledger, err := collectNewAPIAccountLedger(ctx, site, kind, baseURL, secret, costs, billingRange, gatewayBilling, gatewayBillingErr)
		if err != nil {
			return billingOnlyAccountLedger(site, kind, billingRange, gatewayBilling, gatewayBillingErr, fmt.Errorf("NewAPI 号池采集失败，请检查凭据及连接")), nil
		}
		return ledger, nil
	}
	if isGenericOpenSourcePoolKind(kind) {
		if strings.TrimSpace(site.CollectorURL) != "" {
			var raw any
			if err := getCollectorJSON(ctx, strings.TrimRight(baseURL, "/"), secret, &raw); err == nil {
				accountMaps := extractObjectList(raw)
				if len(accountMaps) > 0 {
					items := make([]ownedPoolAccountLedgerItem, 0, len(accountMaps))
					for _, item := range accountMaps {
						ledgerItem := normalizeOwnedPoolAccountLedgerItem(item)
						if ledgerItem.ID != "" {
							items = append(items, ledgerItem)
						}
					}
					applyAccountLedgerCosts(items, costs)
					sortAccountLedgerItems(items)
					ledger := &ownedPoolAccountLedger{
						GeneratedAt: time.Now(),
						Source:      ohlaoSourceState{Connected: true},
						SiteID:      site.ID,
						SiteName:    site.Name,
						Kind:        kind,
						Summary:     summarizeAccountLedger(items),
						Items:       items,
					}
					applyGatewayBillingToAccountLedger(ledger, billingRange, gatewayBilling, gatewayBillingErr)
					return ledger, nil
				}
			}
		}
		ledger := &ownedPoolAccountLedger{
			GeneratedAt: time.Now(),
			Source:      ohlaoSourceState{Connected: gatewayBilling.Source != "" || gatewayBillingErr == nil},
			SiteID:      site.ID,
			SiteName:    site.Name,
			Kind:        kind,
			Items:       []ownedPoolAccountLedgerItem{},
		}
		applyGatewayBillingToAccountLedger(ledger, billingRange, gatewayBilling, gatewayBillingErr)
		return ledger, nil
	}

	var raw any
	var collectErr error
	for _, candidate := range accountLedgerCandidateURLs(baseURL, kind) {
		collectErr = getCollectorJSON(ctx, candidate, secret, &raw)
		if collectErr == nil {
			break
		}
	}
	if collectErr != nil {
		return billingOnlyAccountLedger(site, kind, billingRange, gatewayBilling, gatewayBillingErr, collectErr), nil
	}

	accountMaps := extractObjectList(raw)
	items := make([]ownedPoolAccountLedgerItem, 0, len(accountMaps))
	for _, item := range accountMaps {
		ledgerItem := normalizeOwnedPoolAccountLedgerItem(item)
		if ledgerItem.ID == "" {
			continue
		}
		if cost, ok := costs[ledgerItem.ID]; ok {
			ledgerItem.ManualCost = cost.ManualCost
			ledgerItem.Currency = cost.Currency
			ledgerItem.Note = cost.Note
			if ledgerItem.Currency == "" {
				ledgerItem.Currency = "USD"
			}
		}
		items = append(items, ledgerItem)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Disabled != items[j].Disabled {
			return !items[i].Disabled
		}
		if items[i].TotalRequests != items[j].TotalRequests {
			return items[i].TotalRequests > items[j].TotalRequests
		}
		return items[i].Name < items[j].Name
	})

	ledger := &ownedPoolAccountLedger{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        kind,
		Summary:     summarizeAccountLedger(items),
		Items:       items,
	}
	applyGatewayBillingToAccountLedger(ledger, billingRange, gatewayBilling, gatewayBillingErr)
	return ledger, nil
}

func applyAccountLedgerCosts(items []ownedPoolAccountLedgerItem, costs map[string]storage.OwnedPoolAccountCost) {
	for i := range items {
		if cost, ok := costs[items[i].ID]; ok {
			items[i].ManualCost = cost.ManualCost
			items[i].Currency = cost.Currency
			items[i].Note = cost.Note
			if items[i].Currency == "" {
				items[i].Currency = "USD"
			}
		}
	}
}

func sortAccountLedgerItems(items []ownedPoolAccountLedgerItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Disabled != items[j].Disabled {
			return !items[i].Disabled
		}
		if items[i].TotalRequests != items[j].TotalRequests {
			return items[i].TotalRequests > items[j].TotalRequests
		}
		return items[i].Name < items[j].Name
	})
}

func normalizeOwnedPoolAccountLedgerItem(raw map[string]any) ownedPoolAccountLedgerItem {
	id := firstString(raw, "id", "account_id", "identity", "email", "name", "file_name")
	name := firstString(raw, "displayName", "display_name", "name", "email", "account")
	if name == "" {
		name = id
	}
	currency := firstString(raw, "currency")
	if currency == "" {
		currency = "USD"
	}
	item := ownedPoolAccountLedgerItem{
		ID:              id,
		Name:            name,
		DisplayName:     firstString(raw, "displayName", "display_name"),
		AccountKind:     firstString(raw, "auth_type_name", "account_kind", "type"),
		Provider:        firstString(raw, "provider", "type"),
		PlanType:        firstString(raw, "plan_type", "plan"),
		FileName:        firstString(raw, "file_name", "filename", "file"),
		Disabled:        firstBool(raw, "disabled", "is_disabled"),
		Deleted:         firstBool(raw, "is_deleted", "deleted"),
		TotalRequests:   firstInt64(raw, "total_requests", "requests"),
		SuccessRequests: firstInt64(raw, "success_count", "success_requests"),
		FailureRequests: firstInt64(raw, "failure_count", "failure_requests", "error_requests"),
		InputTokens:     firstInt64(raw, "input_tokens"),
		OutputTokens:    firstInt64(raw, "output_tokens"),
		ReasoningTokens: firstInt64(raw, "reasoning_tokens"),
		CachedTokens:    firstInt64(raw, "cached_tokens", "cache_read_tokens"),
		TotalTokens:     firstInt64(raw, "total_tokens"),
		Currency:        currency,
		FirstUsedAt:     firstString(raw, "first_used_at", "firstUsedAt"),
		LastUsedAt:      firstString(raw, "last_used_at", "lastUsedAt"),
		StatsUpdatedAt:  firstString(raw, "stats_updated_at", "updated_at"),
	}
	if item.TotalTokens == 0 {
		item.TotalTokens = item.InputTokens + item.OutputTokens + item.ReasoningTokens
	}
	if item.AccountKind == "" {
		item.AccountKind = "oauth"
	}
	return item
}

func summarizeAccountLedger(items []ownedPoolAccountLedgerItem) ownedPoolAccountLedgerSummary {
	var s ownedPoolAccountLedgerSummary
	s.TotalAccounts = int64(len(items))
	for _, item := range items {
		if item.Disabled || item.Deleted {
			s.DisabledAccounts++
		} else {
			s.ActiveAccounts++
		}
		s.TotalRequests += item.TotalRequests
		s.SuccessRequests += item.SuccessRequests
		s.FailureRequests += item.FailureRequests
		s.TotalTokens += item.TotalTokens
		s.InputTokens += item.InputTokens
		s.OutputTokens += item.OutputTokens
		s.ReasoningTokens += item.ReasoningTokens
		s.CachedTokens += item.CachedTokens
		s.ManualCost += item.ManualCost
	}
	return s
}

func emptyOwnedPoolSnapshot(site *storage.OwnedSite, errText string) *ownedPoolSnapshot {
	return &ownedPoolSnapshot{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: false, Error: errText},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        normalizeOwnedSiteKind(site.SiteKind, site.Name, site.URL),
		Accounts:    []ownedPoolAccount{},
	}
}

func collectNewAPIPool(ctx context.Context, site *storage.OwnedSite, kind, baseURL, secret string) (*ownedPoolSnapshot, error) {
	cred := parseNewAPISiteCredential(site, secret, baseURL)
	if cred.Mode != "api" || cred.BaseURL == "" {
		return nil, fmt.Errorf("NewAPI pool requires Admin API credentials")
	}
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
	quotaPerUnit, version := client.fetchStatus(ctx)
	channels, err := client.listChannels(ctx, quotaPerUnit)
	if err != nil {
		return nil, err
	}
	snap := &ownedPoolSnapshot{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        kind,
		Accounts:    make([]ownedPoolAccount, 0, len(channels)),
		Metrics: map[string]any{
			"source_mode": "newapi_admin_api",
		},
	}
	if version != "" {
		snap.Metrics["version"] = version
	}
	var totalBalance, totalUsed float64
	var rtSum, rtCount int64
	for _, ch := range channels {
		statusText := "disabled"
		healthTier := "disabled"
		latestErr := ""
		available := ch.Status == 1
		switch ch.Status {
		case 1:
			statusText = "active"
			healthTier = "healthy"
		case 3:
			statusText = "auto_disabled"
			healthTier = "error"
			latestErr = "渠道已被 NewAPI 自动禁用"
		}
		lastUsed := ""
		if ch.TestTime > 0 {
			lastUsed = time.Unix(ch.TestTime, 0).Format(time.RFC3339)
		}
		plan := ch.Group
		if plan == "" {
			plan = "default"
		}
		snap.Accounts = append(snap.Accounts, ownedPoolAccount{
			ID:          strconv.FormatInt(ch.ID, 10),
			Name:        ch.Name,
			Status:      statusText,
			PlanType:    plan,
			HealthTier:  healthTier,
			Available:   available,
			LastUsedAt:  lastUsed,
			LatestError: latestErr,
		})
		snap.Summary.Total++
		if available {
			snap.Summary.Active++
			snap.Summary.Available++
		} else {
			snap.Summary.Unavailable++
			if ch.Status == 3 {
				snap.Summary.Error++
			}
		}
		totalBalance += ch.Balance
		totalUsed += ch.UsedQuota
		if ch.ResponseTime > 0 {
			rtSum += ch.ResponseTime
			rtCount++
		}
	}
	snap.Metrics["total_balance"] = totalBalance
	snap.Metrics["total_used_quota"] = totalUsed
	if rtCount > 0 {
		snap.Metrics["avg_response_time_ms"] = rtSum / rtCount
	}
	return snap, nil
}

func collectNewAPIAccountLedger(
	ctx context.Context,
	site *storage.OwnedSite,
	kind, baseURL, secret string,
	costs map[string]storage.OwnedPoolAccountCost,
	billingRange ohlaoBillingRange,
	gatewayBilling ownedPoolGatewayBilling,
	gatewayBillingErr error,
) (*ownedPoolAccountLedger, error) {
	cred := parseNewAPISiteCredential(site, secret, baseURL)
	if cred.Mode != "api" || cred.BaseURL == "" {
		return nil, fmt.Errorf("NewAPI account ledger requires Admin API credentials")
	}
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
	quotaPerUnit, _ := client.fetchStatus(ctx)
	channels, err := client.listChannels(ctx, quotaPerUnit)
	if err != nil {
		return nil, err
	}
	items := make([]ownedPoolAccountLedgerItem, 0, len(channels))
	for _, ch := range channels {
		plan := ch.Group
		if plan == "" {
			plan = "default"
		}
		lastUsed := ""
		if ch.TestTime > 0 {
			lastUsed = time.Unix(ch.TestTime, 0).Format(time.RFC3339)
		}
		items = append(items, ownedPoolAccountLedgerItem{
			ID:          strconv.FormatInt(ch.ID, 10),
			Name:        ch.Name,
			DisplayName: ch.Name,
			AccountKind: "channel",
			Provider:    kind,
			PlanType:    plan,
			Disabled:    ch.Status != 1,
			Currency:    "USD",
			LastUsedAt:  lastUsed,
		})
	}
	applyAccountLedgerCosts(items, costs)
	sortAccountLedgerItems(items)
	ledger := &ownedPoolAccountLedger{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        kind,
		Summary:     summarizeAccountLedger(items),
		Items:       items,
	}
	applyGatewayBillingToAccountLedger(ledger, billingRange, gatewayBilling, gatewayBillingErr)
	return ledger, nil
}
