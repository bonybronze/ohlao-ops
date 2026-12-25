package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/lib/pq"
)

func collectCPAAccountLedger(
	ctx context.Context,
	site *storage.OwnedSite,
	baseURL string,
	secret string,
	costs map[string]storage.OwnedPoolAccountCost,
	billingRange ohlaoBillingRange,
	gatewayBilling ownedPoolGatewayBilling,
	gatewayBillingErr error,
) (*ownedPoolAccountLedger, error) {
	var raw any
	var collectErr error
	sourceURL := ""
	for _, candidate := range accountLedgerCandidateURLs(baseURL, "cpa") {
		collectErr = getCollectorJSON(ctx, candidate, secret, &raw)
		if collectErr == nil {
			sourceURL = candidate
			break
		}
	}
	if collectErr != nil {
		return billingOnlyAccountLedger(site, "cpa", billingRange, gatewayBilling, gatewayBillingErr, collectErr), nil
	}

	root := extractObject(raw)
	accountMaps := extractObjectList(raw)
	statsUpdatedAt := firstString(root, "updated", "last_processed_at", "server_time")
	fromGuardLedger := strings.Contains(sourceURL, "cpa-account-guard-lite/ledger") ||
		firstString(root, "source") == "cpa-account-guard-lite"

	items := make([]ownedPoolAccountLedgerItem, 0, len(accountMaps))
	for _, account := range accountMaps {
		item := normalizeOwnedPoolAccountLedgerItem(account)
		if item.ID == "" {
			continue
		}
		if fromGuardLedger {
			applyCPALedgerRange(&item, account, billingRange)
			if item.StatsUpdatedAt == "" {
				item.StatsUpdatedAt = statsUpdatedAt
			}
		}
		if cost, ok := costs[item.ID]; ok {
			item.ManualCost = cost.ManualCost
			item.Currency = cost.Currency
			item.Note = cost.Note
			if item.Currency == "" {
				item.Currency = "USD"
			}
		}
		items = append(items, item)
	}
	sortAccountLedgerItems(items)

	ledger := &ownedPoolAccountLedger{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        "cpa",
		Summary:     summarizeAccountLedger(items),
		Items:       items,
	}
	applyGatewayBillingToAccountLedger(ledger, billingRange, gatewayBilling, gatewayBillingErr)
	return ledger, nil
}

func applyCPALedgerRange(item *ownedPoolAccountLedgerItem, raw map[string]any, r ohlaoBillingRange) {
	item.TotalRequests = 0
	item.SuccessRequests = 0
	item.FailureRequests = 0
	item.FirstUsedAt = ""
	item.LastUsedAt = ""

	days, ok := raw["days"].(map[string]any)
	if !ok {
		return
	}
	loc := ohlaoBillingLocation()
	for dayKey, rawDay := range days {
		dayStart, err := time.ParseInLocation("2006-01-02", dayKey, loc)
		if err != nil || dayStart.Before(r.Start) || !dayStart.Before(r.End) {
			continue
		}
		day, ok := rawDay.(map[string]any)
		if !ok {
			continue
		}
		item.TotalRequests += firstInt64(day, "requests", "total_requests")
		item.SuccessRequests += firstInt64(day, "success", "success_requests")
		item.FailureRequests += firstInt64(day, "failure", "failure_requests", "error_requests")
		if item.FirstUsedAt == "" || dayKey < item.FirstUsedAt {
			item.FirstUsedAt = dayKey
		}
		lastUsedAt := firstString(day, "last_used_at", "lastUsedAt")
		if lastUsedAt != "" && (item.LastUsedAt == "" || lastUsedAt > item.LastUsedAt) {
			item.LastUsedAt = lastUsedAt
		}
	}
}

func accountLedgerCandidateURLs(baseURL, kind string) []string {
	var urls []string
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		for _, existing := range urls {
			if existing == raw {
				return
			}
		}
		urls = append(urls, raw)
	}

	extraCPABases := func() []string {
		raw := strings.TrimSpace(os.Getenv("OPS_CPA_EXTRA_BASE_URLS"))
		if raw == "" {
			return nil
		}
		var out []string
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimRight(strings.TrimSpace(part), "/"); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	}()
	baseIsLoopback := func(raw string) bool {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return true
		}
		if !strings.Contains(trimmed, "://") {
			trimmed = "http://" + trimmed
		}
		u, err := url.Parse(trimmed)
		if err != nil {
			return false
		}
		host := strings.ToLower(strings.TrimSpace(u.Hostname()))
		return host == "127.0.0.1" || host == "localhost" || host == "::1"
	}(baseURL)

	if kind == "cpa" {
		endpoint := "/v0/management/plugins/cpa-account-guard-lite/ledger"
		for _, base := range cpaManagementBaseURLs(baseURL) {
			add(collectorURL(base, endpoint))
		}
		for _, extra := range extraCPABases {
			for _, base := range cpaManagementBaseURLs(extra) {
				add(collectorURL(base, endpoint))
			}
		}
		if baseIsLoopback {
			add("http://127.0.0.1:8317" + endpoint)
		}
	}

	if strings.TrimSpace(baseURL) != "" {
		if strings.Contains(baseURL, "/keeper") {
			add(collectorURL(baseURL, "/api/v1/usage/identities?page=1&page_size=500"))
		} else {
			add(collectorURL(baseURL, "/keeper/api/v1/usage/identities?page=1&page_size=500"))
			if u, err := url.Parse(baseURL); err == nil && u.Host != "" {
				host := u.Hostname()
				if host == "127.0.0.1" || host == "localhost" || host == "::1" {
					u.Host = net.JoinHostPort(host, "18180")
					u.Path = "/keeper/api/v1/usage/identities"
					u.RawQuery = "page=1&page_size=500"
					add(u.String())
				}
			}
		}
	}

	if kind == "cpa" {
		for _, extra := range extraCPABases {
			if strings.Contains(extra, "/keeper") {
				add(collectorURL(extra, "/api/v1/usage/identities?page=1&page_size=500"))
			} else {
				add(collectorURL(extra, "/keeper/api/v1/usage/identities?page=1&page_size=500"))
			}
		}
		if baseIsLoopback {
			add("http://127.0.0.1:18180/keeper/api/v1/usage/identities?page=1&page_size=500")
		}
	}
	return urls
}

func cpaManagementBaseURLs(raw string) []string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return nil
	}
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return []string{strings.TrimRight(value, "/")}
	}
	path := strings.TrimRight(u.Path, "/")
	for _, marker := range []string{"/keeper", "/v0/management", "/v0", "/v1"} {
		if idx := strings.Index(path, marker); idx >= 0 {
			path = strings.TrimRight(path[:idx], "/")
			break
		}
	}
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	out := []string{strings.TrimRight(u.String(), "/")}
	host := u.Hostname()
	if (host == "127.0.0.1" || host == "localhost" || host == "::1") && u.Port() == "18180" {
		u.Host = net.JoinHostPort(host, "8317")
		out = append(out, strings.TrimRight(u.String(), "/"))
	}
	return out
}

type ownedPoolGatewayBilling struct {
	InstanceID      string
	RangeOnly       bool
	Source          string
	Requests        int64
	BilledCost      float64
	TotalRequests   int64
	TotalBilledCost float64
	AccountCount    int64
	AccountNames    []string
	MatchedBaseURL  string
}

func loadSub2PoolBilling(ctx context.Context, d *Deps, matcher poolMatcher, r ohlaoBillingRange) (ownedPoolGatewayBilling, error) {
	out := ownedPoolGatewayBilling{}
	db, err := openSub2DB(ctx)
	if err != nil {
		return out, err
	}
	rows, err := db.QueryContext(ctx, `
		select
			a.id,
			coalesce(a.name, '') as account_name,
			coalesce(a.credentials->>'base_url', '') as base_url
		from accounts a
	`)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	names := map[string]bool{}
	accountIDs := []int64{}
	for rows.Next() {
		var accountID int64
		var accountName string
		var accountBaseURL string
		if err := rows.Scan(&accountID, &accountName, &accountBaseURL); err != nil {
			return out, err
		}
		matched, err := matcher.match(accountID, accountBaseURL)
		if err != nil {
			return out, err
		}
		if !matched {
			continue
		}
		out.Source = "sub2api"
		accountIDs = append(accountIDs, accountID)
		out.AccountCount++
		if out.MatchedBaseURL == "" {
			out.MatchedBaseURL = accountBaseURL
		}
		name := strings.TrimSpace(accountName)
		if name != "" && !names[name] {
			names[name] = true
			out.AccountNames = append(out.AccountNames, name)
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	sort.Strings(out.AccountNames)
	if len(accountIDs) == 0 {
		return out, nil
	}
	// Match the site's accounts before reading usage; the previous join aggregated
	// the entire gateway history and discarded unrelated accounts afterwards.
	ignored, err := ignoredOHLaoBusinessAccountIDs(ctx, d)
	if err != nil {
		return out, err
	}
	err = db.QueryRowContext(ctx, `
		select
			count(*) filter (where l.created_at >= $2 and l.created_at < $3),
			coalesce(sum(actual_cost) filter (where l.created_at >= $2 and l.created_at < $3), 0),
			count(*),
			coalesce(sum(actual_cost), 0)
		from usage_logs l left join users u on u.id=l.user_id
        where l.account_id = any($1) and l.subscription_id is null
          and not (lower(coalesce(u.email,'')) = any($4)) and not (l.account_id = any($5))
    `, pq.Array(accountIDs), r.Start, r.End, pq.Array(ohlaoInternalUserEmails()), pq.Array(ignored)).Scan(
		&out.Requests, &out.BilledCost, &out.TotalRequests, &out.TotalBilledCost)
	return out, err
}

func ownedPoolGatewayHostKeys(site *storage.OwnedSite, baseURL string) map[string]bool {
	keys := map[string]bool{}
	for _, raw := range []string{site.URL, site.CollectorURL, baseURL} {
		for _, key := range ownedPoolGatewayMatchKeys(raw, true) {
			keys[key] = true
		}
	}
	for _, raw := range ownedPoolGatewayBillingURLs(site) {
		for _, key := range ownedPoolGatewayMatchKeys(raw, true) {
			keys[key] = true
		}
	}
	return keys
}

func ownedPoolGatewayBillingURLs(site *storage.OwnedSite) []string {
	if site == nil || strings.TrimSpace(site.BillingURLs) == "" {
		return nil
	}
	parts := strings.FieldsFunc(site.BillingURLs, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';' || r == ' '
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func ownedPoolGatewayMatchKeys(raw string, configured bool) []string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return nil
	}
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return nil
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host == "" {
		return nil
	}
	port := u.Port()
	if port != "" {
		hostPort := net.JoinHostPort(host, port)
		if strings.Count(host, ":") == 0 {
			hostPort = host + ":" + port
		}
		if configured {
			return []string{"hostport:" + hostPort}
		}
		return []string{"hostport:" + hostPort, "host:" + host}
	}
	return []string{"host:" + host}
}

func ownedPoolGatewayBaseURLMatches(raw string, keys map[string]bool) bool {
	for _, key := range ownedPoolGatewayMatchKeys(raw, false) {
		if keys[key] {
			return true
		}
	}
	return false
}

func applyGatewayBillingToAccountLedger(ledger *ownedPoolAccountLedger, r ohlaoBillingRange, billing ownedPoolGatewayBilling, billingErr error) {
	ledger.Summary.GatewayInstanceID = billing.InstanceID
	ledger.Summary.GatewayRangeOnly = billing.RangeOnly
	ledger.Summary.GatewayRangeLabel = r.Label
	if billingErr != nil {
		ledger.Summary.GatewayBillingError = billingErr.Error()
		return
	}
	if billing.Source == "" {
		return
	}
	ledger.Summary.GatewaySource = billing.Source
	ledger.Summary.GatewayRequests = billing.Requests
	ledger.Summary.GatewayBilledCost = billing.BilledCost
	ledger.Summary.GatewayTotalRequests = billing.TotalRequests
	ledger.Summary.GatewayTotalBilledCost = billing.TotalBilledCost
	ledger.Summary.GatewayAccountCount = billing.AccountCount
	ledger.Summary.GatewayAccountNames = billing.AccountNames
	ledger.Summary.GatewayMatchedBaseURL = billing.MatchedBaseURL
	allocateGatewayBillingToItems(ledger.Items, billing)
}

func billingOnlyAccountLedger(site *storage.OwnedSite, kind string, r ohlaoBillingRange, billing ownedPoolGatewayBilling, billingErr error, collectErr error) *ownedPoolAccountLedger {
	ledger := &ownedPoolAccountLedger{
		GeneratedAt: time.Now(),
		Source: ohlaoSourceState{
			Connected: false,
			Error:     collectErr.Error(),
		},
		SiteID:   site.ID,
		SiteName: site.Name,
		Kind:     kind,
		Items:    []ownedPoolAccountLedgerItem{},
	}
	applyGatewayBillingToAccountLedger(ledger, r, billing, billingErr)
	return ledger
}

func allocateGatewayBillingToItems(items []ownedPoolAccountLedgerItem, billing ownedPoolGatewayBilling) {
	if len(items) == 0 || billing.BilledCost <= 0 {
		return
	}
	var total int64
	basis := "token"
	for _, item := range items {
		total += item.TotalTokens
	}
	if total <= 0 {
		basis = "请求"
		for _, item := range items {
			total += item.TotalRequests
		}
	}
	if total <= 0 {
		return
	}
	for i := range items {
		weight := items[i].TotalTokens
		if basis == "请求" {
			weight = items[i].TotalRequests
		}
		if weight <= 0 {
			continue
		}
		ratio := float64(weight) / float64(total)
		items[i].GatewayBilledCost = billing.BilledCost * ratio
		items[i].GatewayRequests = int64(float64(billing.Requests) * ratio)
		items[i].GatewayBillingAllocated = true
		items[i].GatewayBillingBasis = basis
	}
}

func collectCodex2APIAccountLedger(
	ctx context.Context,
	site *storage.OwnedSite,
	baseURL string,
	secret string,
	costs map[string]storage.OwnedPoolAccountCost,
	billingRange ohlaoBillingRange,
	gatewayBilling ownedPoolGatewayBilling,
	gatewayBillingErr error,
) (*ownedPoolAccountLedger, error) {
	var raw any
	if err := getCollectorJSON(ctx, collectorURL(baseURL, "/api/admin/accounts"), secret, &raw); err != nil {
		return billingOnlyAccountLedger(site, "codex2api", billingRange, gatewayBilling, gatewayBillingErr, err), nil
	}
	accountMaps := extractObjectList(raw)
	items := make([]ownedPoolAccountLedgerItem, 0, len(accountMaps))
	for _, account := range accountMaps {
		item := normalizeCodex2APIAccountLedgerItem(account)
		if item.ID == "" {
			continue
		}
		items = append(items, item)
	}
	enrichCodex2APIAccountUsage(ctx, baseURL, secret, items)
	applyAccountLedgerCosts(items, costs)
	sortAccountLedgerItems(items)

	ledger := &ownedPoolAccountLedger{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        "codex2api",
		Summary:     summarizeAccountLedger(items),
		Items:       items,
	}
	applyGatewayBillingToAccountLedger(ledger, billingRange, gatewayBilling, gatewayBillingErr)
	return ledger, nil
}

func normalizeCodex2APIAccountLedgerItem(raw map[string]any) ownedPoolAccountLedgerItem {
	item := normalizeOwnedPoolAccountLedgerItem(raw)
	item.Provider = "codex2api"
	item.AccountKind = firstString(raw, "account_kind", "account_type", "access_token_type")
	if firstBool(raw, "openai_responses_api") {
		item.AccountKind = "api_key"
		if item.Name == "" || item.Name == item.ID {
			item.Name = firstString(raw, "base_url", "email", "name")
		}
	} else if firstBool(raw, "at_only") {
		item.AccountKind = "access_token"
	}
	if item.AccountKind == "" {
		item.AccountKind = "oauth"
	}
	if item.Name == "" || item.Name == item.ID {
		item.Name = firstString(raw, "email", "name", "base_url", "id")
	}
	item.DisplayName = firstString(raw, "display_name", "name", "email")
	item.FileName = firstString(raw, "email", "base_url", "chatgpt_account_id")
	item.PlanType = firstString(raw, "plan_type", "plan")
	item.FailureRequests = firstInt64(raw, "failure_requests", "error_requests")
	if item.SuccessRequests == 0 && item.TotalRequests > item.FailureRequests {
		item.SuccessRequests = item.TotalRequests - item.FailureRequests
	}
	if enabled, ok := firstBoolValue(raw, "enabled"); ok && !enabled {
		item.Disabled = true
	}
	if firstBool(raw, "locked") {
		item.Disabled = true
	}
	if item.LastUsedAt == "" {
		item.LastUsedAt = firstString(raw, "last_used_at")
	}
	return item
}

func enrichCodex2APIAccountUsage(ctx context.Context, baseURL, secret string, items []ownedPoolAccountLedgerItem) {
	if len(items) == 0 {
		return
	}
	workers := min(4, len(items))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				select {
				case <-ctx.Done():
					return
				default:
				}
				var raw any
				usageURL := collectorURL(baseURL, "/api/admin/accounts/"+url.PathEscape(items[idx].ID)+"/usage?days=0")
				if err := getCollectorJSON(ctx, usageURL, secret, &raw); err != nil {
					continue
				}
				if detail := extractObject(raw); detail != nil {
					applyCodex2APIUsageDetail(&items[idx], detail)
				}
			}
		}()
	}
	for idx := range items {
		select {
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return
		case jobs <- idx:
		}
	}
	close(jobs)
	wg.Wait()
}

func applyCodex2APIUsageDetail(item *ownedPoolAccountLedgerItem, detail map[string]any) {
	if v := firstInt64(detail, "total_requests"); v > 0 || item.TotalRequests == 0 {
		item.TotalRequests = v
	}
	item.InputTokens = firstInt64(detail, "input_tokens", "total_prompt_tokens")
	item.OutputTokens = firstInt64(detail, "output_tokens", "total_completion_tokens")
	item.ReasoningTokens = firstInt64(detail, "reasoning_tokens")
	item.CachedTokens = firstInt64(detail, "cached_tokens", "total_cached_tokens")
	item.TotalTokens = firstInt64(detail, "total_tokens")
	if item.TotalTokens == 0 {
		item.TotalTokens = item.InputTokens + item.OutputTokens + item.ReasoningTokens
	}
	item.FailureRequests = firstInt64(detail, "error_requests", "failure_requests")
	if item.TotalRequests >= item.FailureRequests {
		item.SuccessRequests = item.TotalRequests - item.FailureRequests
	}
	if item.StatsUpdatedAt == "" {
		item.StatsUpdatedAt = time.Now().Format(time.RFC3339)
	}
}

func collectCodex2APIPool(ctx context.Context, site *storage.OwnedSite, baseURL, secret string) (*ownedPoolSnapshot, error) {
	var accountsRaw any
	if err := getCollectorJSON(ctx, collectorURL(baseURL, "/api/admin/accounts"), secret, &accountsRaw); err != nil {
		return nil, err
	}
	accountMaps := extractObjectList(accountsRaw)
	accounts := make([]ownedPoolAccount, 0, len(accountMaps))
	for _, item := range accountMaps {
		accounts = append(accounts, normalizeOwnedPoolAccount(item))
	}
	summary := summarizeOwnedPoolAccounts(accounts)
	metrics := map[string]any{}

	var healthRaw any
	if err := getCollectorJSON(ctx, collectorURL(baseURL, "/api/admin/health"), secret, &healthRaw); err == nil {
		if health, ok := healthRaw.(map[string]any); ok {
			applyCodexHealthSummary(&summary, health)
			metrics["health"] = health
		}
	}

	var overviewRaw any
	if err := getCollectorJSON(ctx, collectorURL(baseURL, "/api/admin/ops/overview"), secret, &overviewRaw); err == nil {
		if overview, ok := overviewRaw.(map[string]any); ok {
			metrics["overview"] = overview
			applyCodexOverviewSummary(&summary, overview)
		}
	}

	return &ownedPoolSnapshot{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        "codex2api",
		Summary:     summary,
		Accounts:    accounts,
		Metrics:     metrics,
	}, nil
}

func collectCPAPool(ctx context.Context, site *storage.OwnedSite, baseURL, secret string) (*ownedPoolSnapshot, error) {
	var raw any
	if err := getCollectorJSON(ctx, collectorURL(baseURL, "/v0/management/auth-files"), secret, &raw); err != nil {
		return nil, err
	}
	accountMaps := extractObjectList(raw)
	accounts := make([]ownedPoolAccount, 0, len(accountMaps))
	for _, item := range accountMaps {
		accounts = append(accounts, normalizeOwnedPoolAccount(item))
	}
	return &ownedPoolSnapshot{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		SiteID:      site.ID,
		SiteName:    site.Name,
		Kind:        "cpa",
		Summary:     summarizeOwnedPoolAccounts(accounts),
		Accounts:    accounts,
	}, nil
}

func getCollectorJSON(ctx context.Context, rawURL, secret string, out *any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OPS/1.0")
	if strings.TrimSpace(secret) != "" {
		req.Header.Set("X-Admin-Key", secret)
		req.Header.Set("X-Management-Key", secret)
		req.Header.Set("X-API-Key", secret)
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := sharedOutboundClient(20 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("collector %s returned HTTP %d: %s", rawURL, resp.StatusCode, trimBodyForError(body))
	}
	if len(body) == 0 {
		return fmt.Errorf("collector %s returned empty body", rawURL)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode collector response: %w", err)
	}
	return nil
}

func collectorURL(baseURL, path string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return path
	}
	return base + path
}

func defaultCollectorURL(site *storage.OwnedSite) string {
	raw := strings.TrimSpace(site.URL)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	for _, suffix := range []string{"/codex2api-health", "/healthz", "/health", "/keeper"} {
		if strings.HasSuffix(strings.TrimRight(u.Path, "/"), suffix) {
			u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), suffix)
			break
		}
	}
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

func extractObjectList(raw any) []map[string]any {
	switch v := raw.(type) {
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if obj, ok := item.(map[string]any); ok {
				out = append(out, obj)
			}
		}
		return out
	case map[string]any:
		for _, key := range []string{"accounts", "identities", "auth_files", "authFiles", "files", "items", "data", "result"} {
			if child, ok := v[key]; ok {
				list := extractObjectList(child)
				if len(list) > 0 {
					return list
				}
			}
		}
		return []map[string]any{v}
	default:
		return nil
	}
}

func extractObject(raw any) map[string]any {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	for _, key := range []string{"data", "result", "item"} {
		if child, ok := obj[key].(map[string]any); ok {
			return child
		}
	}
	return obj
}

func normalizeOwnedPoolAccount(raw map[string]any) ownedPoolAccount {
	status := firstString(raw, "status", "state", "auth_status", "health_status")
	health := firstString(raw, "health_tier", "tier", "health", "healthTier")
	account := ownedPoolAccount{
		ID:              firstString(raw, "id", "account_id", "accountId", "email", "name", "file", "filename"),
		Name:            firstString(raw, "name", "display_name", "filename", "file", "account_name"),
		Email:           firstString(raw, "email", "account", "username"),
		Status:          status,
		PlanType:        firstString(raw, "plan_type", "planType", "plan", "subscription_type"),
		HealthTier:      health,
		ActiveRequests:  firstInt64(raw, "active_requests", "activeRequests", "active", "inflight"),
		TotalRequests:   firstInt64(raw, "total_requests", "totalRequests", "requests", "request_count", "usage_count"),
		SuccessRequests: firstInt64(raw, "success_requests", "successRequests", "success_count"),
		ErrorRequests:   firstInt64(raw, "error_requests", "errorRequests", "errors", "error_count"),
		UsagePercent5h:  firstFloatPtr(raw, "usage_percent_5h", "usagePercent5h", "usage_5h", "usage5h"),
		UsagePercent7d:  firstFloatPtr(raw, "usage_percent_7d", "usagePercent7d", "usage_7d", "usage7d"),
		LastUsedAt:      firstString(raw, "last_used_at", "lastUsedAt", "last_used", "lastUsed"),
		Reset5hAt:       firstString(raw, "reset_5h_at", "reset5hAt", "reset_5h"),
		Reset7dAt:       firstString(raw, "reset_7d_at", "reset7dAt", "reset_7d"),
		ProxyURL:        redactProxyValue(firstString(raw, "proxy_url", "proxyUrl", "proxy", "proxy_addr")),
		LatestError:     firstString(raw, "latest_error", "last_error", "error", "error_message", "message"),
	}
	if account.Status == "" && account.LatestError != "" {
		account.Status = "error"
	}
	account.Available = inferAccountAvailable(raw, account.Status, account.HealthTier, account.LatestError)
	return account
}

func inferAccountAvailable(raw map[string]any, status, health, latestError string) bool {
	text := strings.ToLower(strings.TrimSpace(status + " " + health + " " + latestError))
	if text != "" {
		unavailableWords := []string{"disabled", "disable", "unauthorized", "401", "banned", "ban", "error", "failed", "invalid", "locked", "unavailable", "rate_limited", "rate limited", "429"}
		for _, word := range unavailableWords {
			if strings.Contains(text, word) {
				return false
			}
		}
	}
	for _, key := range []string{"available", "enabled", "is_available", "isAvailable", "active"} {
		if v, ok := raw[key]; ok {
			if b, ok := asBool(v); ok {
				return b
			}
		}
	}
	if text == "" {
		return true
	}
	return true
}

func summarizeOwnedPoolAccounts(accounts []ownedPoolAccount) ownedPoolSummary {
	s := ownedPoolSummary{Total: int64(len(accounts))}
	for _, account := range accounts {
		if account.Available {
			s.Available++
			s.Active++
		} else {
			s.Unavailable++
		}
		statusText := strings.ToLower(account.Status + " " + account.HealthTier + " " + account.LatestError)
		if strings.Contains(statusText, "rate") || strings.Contains(statusText, "429") {
			s.RateLimited++
		}
		if !account.Available && (strings.Contains(statusText, "error") || strings.Contains(statusText, "401") || strings.Contains(statusText, "403") || strings.Contains(statusText, "failed") || strings.Contains(statusText, "invalid")) {
			s.Error++
		}
		s.ActiveRequests += account.ActiveRequests
		s.TotalRequests += account.TotalRequests
		s.SuccessRequests += account.SuccessRequests
		s.ErrorRequests += account.ErrorRequests
	}
	return s
}

func applyCodexOverviewSummary(summary *ownedPoolSummary, overview map[string]any) {
	if v := firstInt64(overview, "total_accounts", "totalAccounts"); v > 0 {
		summary.Total = v
	}
	if v := firstInt64(overview, "available_accounts", "availableAccounts"); v > 0 {
		summary.Available = v
		summary.Active = v
		summary.Unavailable = max(summary.Total-v, 0)
	}
	traffic, _ := overview["traffic"].(map[string]any)
	if traffic == nil {
		return
	}
	summary.QPS = firstFloat64(traffic, "qps")
	summary.TPS = firstFloat64(traffic, "tps")
	summary.ErrorRate = firstFloat64(traffic, "error_rate", "errorRate")
}

func applyCodexHealthSummary(summary *ownedPoolSummary, health map[string]any) {
	if v := firstInt64(health, "total", "total_accounts", "totalAccounts"); v > 0 {
		summary.Total = v
	}
	if v := firstInt64(health, "available", "available_accounts", "availableAccounts"); v > 0 {
		summary.Available = v
		summary.Active = v
		summary.Unavailable = max(summary.Total-v, 0)
	}
}

func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := m[key]; ok {
			switch v := value.(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			case json.Number:
				return v.String()
			case float64:
				return strconv.FormatInt(int64(v), 10)
			case bool:
				return strconv.FormatBool(v)
			}
		}
	}
	return ""
}

func firstInt64(m map[string]any, keys ...string) int64 {
	for _, key := range keys {
		if value, ok := m[key]; ok {
			switch v := value.(type) {
			case float64:
				return int64(v)
			case int64:
				return v
			case int:
				return int64(v)
			case json.Number:
				n, _ := v.Int64()
				return n
			case string:
				n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
				return n
			}
		}
	}
	return 0
}

func firstFloatPtr(m map[string]any, keys ...string) *float64 {
	for _, key := range keys {
		if value, ok := m[key]; ok {
			if n, ok := asFloat64(value); ok {
				return &n
			}
		}
	}
	return nil
}

func firstFloat64(m map[string]any, keys ...string) float64 {
	if ptr := firstFloatPtr(m, keys...); ptr != nil {
		return *ptr
	}
	return 0
}

func firstBool(m map[string]any, keys ...string) bool {
	v, _ := firstBoolValue(m, keys...)
	return v
}

func firstBoolValue(m map[string]any, keys ...string) (bool, bool) {
	for _, key := range keys {
		if value, ok := m[key]; ok {
			if b, ok := asBool(value); ok {
				return b, true
			}
		}
	}
	return false, false
}

func asFloat64(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func asBool(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1", "yes", "ok", "enabled", "active":
			return true, true
		case "false", "0", "no", "disabled", "inactive":
			return false, true
		}
	case float64:
		return v != 0, true
	}
	return false, false
}

func redactProxyValue(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	if u.User != nil {
		username := u.User.Username()
		if username == "" {
			u.User = url.User("***")
		} else {
			u.User = url.UserPassword(username, "***")
		}
	}
	return u.String()
}

func trimBodyForError(body []byte) string {
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "(empty body)"
	}
	text = strings.ReplaceAll(text, "\n", " ")
	if len(text) > 240 {
		text = text[:240] + "..."
	}
	return text
}
