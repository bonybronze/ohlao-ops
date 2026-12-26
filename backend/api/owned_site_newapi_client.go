package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"golang.org/x/sync/singleflight"
)

type newAPICachedSession struct {
	AccessToken   string
	Cookie        string
	RefreshCookie string
	UserID        string
	ExpiresAt     time.Time
	RetryAt       time.Time
}

var newAPIAdminAuth singleflight.Group

var newAPISiteSessionCache = struct {
	sync.Mutex
	items map[string]newAPICachedSession
}{
	items: make(map[string]newAPICachedSession),
}

// ---------------- NewAPI Admin HTTP API Client ----------------

type newAPIAdminClient struct {
	siteID uint
	cred   newAPISiteCredential
	http   *http.Client
}

func newNewAPIAdminClient(siteID uint, cred newAPISiteCredential, httpClient *http.Client) *newAPIAdminClient {
	if httpClient == nil {
		httpClient = sharedOutboundClient(15 * time.Second)
	}
	return &newAPIAdminClient{
		siteID: siteID,
		cred:   cred,
		http:   httpClient,
	}
}

func (c *newAPIAdminClient) sessionCacheKey() string {
	return fmt.Sprintf("%d|%s|%s|%x", c.siteID, c.cred.BaseURL, c.cred.Username, sha256.Sum256([]byte(c.cred.Password)))
}

func (c *newAPIAdminClient) ensureSession(ctx context.Context, rejected *newAPICachedSession) (newAPICachedSession, error) {
	if c.cred.AccessToken != "" {
		return newAPICachedSession{
			AccessToken: c.cred.AccessToken,
			UserID:      c.cred.UserID,
		}, nil
	}
	if c.cred.Username == "" || c.cred.Password == "" {
		return newAPICachedSession{}, errors.New("NewAPI Admin API 缺少访问令牌或管理员账密")
	}

	if err := ctx.Err(); err != nil {
		return newAPICachedSession{}, err
	}
	key := c.sessionCacheKey()
	read := func() (newAPICachedSession, bool) {
		newAPISiteSessionCache.Lock()
		cached, found := newAPISiteSessionCache.items[key]
		newAPISiteSessionCache.Unlock()
		valid := found && cached.RetryAt.IsZero() && (rejected == nil || cached != *rejected) && (cached.ExpiresAt.IsZero() || cached.ExpiresAt.After(time.Now().Add(45*time.Second)))
		return cached, valid
	}
	if cached, valid := read(); valid {
		return cached, nil
	}
	// A delayed 401 only invalidates the session used for that request.
	// Recheck inside the flight so late readers reuse the completed refresh.
	result := newAPIAdminAuth.DoChan(key, func() (any, error) {
		cached, valid := read()
		if valid {
			return cached, nil
		}
		now := time.Now()
		if cached.RetryAt.After(now) {
			return nil, &connector.HTTPStatusErr{StatusCode: http.StatusTooManyRequests, RetryAfter: cached.RetryAt.Sub(now), Summary: "NewAPI 登录限流，请稍后重试"}
		}
		// Cancelling one page must not cancel authentication for other readers.
		authCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		var fresh newAPICachedSession
		var err error
		if cached.RefreshCookie != "" {
			fresh, err = c.refreshV1Session(authCtx, cached)
		}
		if cached.RefreshCookie == "" || connector.IsAuthRejectedError(err) {
			fresh, err = c.login(authCtx)
		}
		newAPISiteSessionCache.Lock()
		defer newAPISiteSessionCache.Unlock()
		if err != nil {
			var status *connector.HTTPStatusErr
			if errors.As(err, &status) && status.StatusCode == http.StatusTooManyRequests {
				delay := status.RetryAfter
				if delay <= 0 {
					delay = time.Minute
				}
				cached.RetryAt = time.Now().Add(delay)
				newAPISiteSessionCache.items[key] = cached
			}
			return nil, err
		}
		newAPISiteSessionCache.items[key] = fresh
		return fresh, nil
	})
	select {
	case <-ctx.Done():
		return newAPICachedSession{}, ctx.Err()
	case v := <-result:
		if v.Err != nil {
			return newAPICachedSession{}, v.Err
		}
		return v.Val.(newAPICachedSession), nil
	}
}

func (c *newAPIAdminClient) login(ctx context.Context) (newAPICachedSession, error) {
	payload, _ := json.Marshal(map[string]string{
		"username": c.cred.Username,
		"password": c.cred.Password,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cred.BaseURL+"/api/user/login", bytes.NewReader(payload))
	if err != nil {
		return newAPICachedSession{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "OPS/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return newAPICachedSession{}, fmt.Errorf("newapi admin login http: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return newAPICachedSession{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return newAPICachedSession{}, fmt.Errorf("newapi admin login: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode, body, resp.Header))
	}
	var wrapped struct {
		Success bool            `json:"success"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return newAPICachedSession{}, fmt.Errorf("newapi admin login decode: %w", err)
	}
	if !wrapped.Success {
		msg := strings.TrimSpace(wrapped.Message)
		if msg == "" {
			msg = "login failed"
		}
		return newAPICachedSession{}, fmt.Errorf("newapi admin login: %s", msg)
	}
	var data struct {
		ID              int64  `json:"id"`
		AccessToken     string `json:"access_token"`
		AccessExpiresAt int64  `json:"access_expires_at"`
		User            *struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	_ = json.Unmarshal(wrapped.Data, &data)
	userID := data.ID
	if userID == 0 && data.User != nil {
		userID = data.User.ID
	}
	uidStr := c.cred.UserID
	if userID > 0 {
		uidStr = strconv.FormatInt(userID, 10)
	}
	cookie := joinHTTPCookies(resp.Cookies())
	if strings.TrimSpace(data.AccessToken) != "" {
		exp := time.Now().Add(15 * time.Minute)
		if data.AccessExpiresAt > 0 {
			exp = time.Unix(data.AccessExpiresAt, 0)
		}
		return newAPICachedSession{
			AccessToken:   strings.TrimSpace(data.AccessToken),
			RefreshCookie: cookie,
			Cookie:        cookie,
			UserID:        uidStr,
			ExpiresAt:     exp,
		}, nil
	}
	if cookie == "" {
		return newAPICachedSession{}, errors.New("newapi admin login returned neither access_token nor session cookie")
	}
	return newAPICachedSession{
		Cookie:    cookie,
		UserID:    uidStr,
		ExpiresAt: time.Now().Add(6 * time.Hour),
	}, nil
}

func (c *newAPIAdminClient) refreshV1Session(ctx context.Context, prev newAPICachedSession) (newAPICachedSession, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cred.BaseURL+"/api/user/auth/refresh", strings.NewReader("{}"))
	if err != nil {
		return newAPICachedSession{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", prev.RefreshCookie)
	if prev.UserID != "" {
		req.Header.Set("New-Api-User", prev.UserID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return newAPICachedSession{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return newAPICachedSession{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return newAPICachedSession{}, fmt.Errorf("newapi admin refresh: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode, body, resp.Header))
	}
	var wrapped struct {
		Success bool `json:"success"`
		Data    struct {
			AccessToken     string `json:"access_token"`
			AccessExpiresAt int64  `json:"access_expires_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && !wrapped.Success {
		return newAPICachedSession{}, connector.HTTPStatusError(http.StatusUnauthorized, nil)
	} else if err != nil || strings.TrimSpace(wrapped.Data.AccessToken) == "" {
		return newAPICachedSession{}, errors.New("refresh returned invalid payload")
	}
	nextCookie := joinHTTPCookies(resp.Cookies())
	if nextCookie == "" {
		nextCookie = prev.RefreshCookie
	}
	exp := time.Now().Add(15 * time.Minute)
	if wrapped.Data.AccessExpiresAt > 0 {
		exp = time.Unix(wrapped.Data.AccessExpiresAt, 0)
	}
	return newAPICachedSession{
		AccessToken:   strings.TrimSpace(wrapped.Data.AccessToken),
		RefreshCookie: nextCookie,
		Cookie:        nextCookie,
		UserID:        prev.UserID,
		ExpiresAt:     exp,
	}, nil
}

func applyNewAPIAdminHeaders(req *http.Request, sess newAPICachedSession) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OPS/1.0")
	if tok := strings.TrimSpace(sess.AccessToken); tok != "" {
		if strings.HasPrefix(strings.ToLower(tok), "bearer ") {
			req.Header.Set("Authorization", tok)
		} else if sess.RefreshCookie != "" || strings.Count(tok, ".") == 2 || strings.HasPrefix(tok, "nap_") {
			req.Header.Set("Authorization", "Bearer "+tok)
		} else {
			req.Header.Set("Authorization", tok)
		}
	} else if sess.Cookie != "" {
		req.Header.Set("Cookie", sess.Cookie)
	}
	if strings.TrimSpace(sess.UserID) != "" {
		req.Header.Set("New-Api-User", strings.TrimSpace(sess.UserID))
	}
}

func joinHTTPCookies(cookies []*http.Cookie) string {
	if len(cookies) == 0 {
		return ""
	}
	parts := make([]string, 0, len(cookies))
	for _, ck := range cookies {
		parts = append(parts, ck.Name+"="+ck.Value)
	}
	return strings.Join(parts, "; ")
}

type newAPIAdminEnvelope struct {
	Code    json.RawMessage `json:"code,omitempty"`
	Balance *float64        `json:"balance,omitempty"`
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	Time    float64         `json:"time,omitempty"`
}

func (c *newAPIAdminClient) doJSON(ctx context.Context, method, path string, payload any, auth bool) (int, newAPIAdminEnvelope, error) {
	return c.requestJSON(ctx, method, path, payload, auth, nil)
}

// Non-nil proof marks a single-use exchange. Never redirect or retry a code or proof.
func (c *newAPIAdminClient) requestJSON(ctx context.Context, method, path string, payload any, auth bool, proof *string) (int, newAPIAdminEnvelope, error) {
	var sess newAPICachedSession
	var err error
	if auth {
		sess, err = c.ensureSession(ctx, nil)
		if err != nil {
			return 0, newAPIAdminEnvelope{}, err
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		var bodyReader io.Reader
		if payload != nil {
			raw, mErr := json.Marshal(payload)
			if mErr != nil {
				return 0, newAPIAdminEnvelope{}, mErr
			}
			bodyReader = bytes.NewReader(raw)
		}
		req, rErr := http.NewRequestWithContext(ctx, method, c.cred.BaseURL+path, bodyReader)
		if rErr != nil {
			return 0, newAPIAdminEnvelope{}, rErr
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth {
			applyNewAPIAdminHeaders(req, sess)
		} else {
			req.Header.Set("Accept", "application/json")
			req.Header.Set("User-Agent", "OPS/1.0")
		}
		client := c.http
		if proof != nil {
			if *proof != "" {
				req.Header.Set("X-Security-Proof", *proof)
			}
			once := *client
			once.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			client = &once
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			return 0, newAPIAdminEnvelope{}, doErr
		}
		rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			return resp.StatusCode, newAPIAdminEnvelope{}, readErr
		}
		if auth && proof == nil && attempt == 0 && resp.StatusCode == http.StatusUnauthorized && c.cred.AccessToken == "" {
			refreshed, refErr := c.ensureSession(ctx, &sess)
			if refErr != nil {
				return resp.StatusCode, newAPIAdminEnvelope{}, refErr
			}
			sess = refreshed
			continue
		}
		var env newAPIAdminEnvelope
		if uErr := json.Unmarshal(rawBody, &env); uErr != nil {
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return resp.StatusCode, env, fmt.Errorf("HTTP %d: %s", resp.StatusCode, trimBodyForError(rawBody))
			}
			return resp.StatusCode, env, fmt.Errorf("decode %s: %w", path, uErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			msg := strings.TrimSpace(env.Message)
			if msg == "" {
				msg = trimBodyForError(rawBody)
			}
			return resp.StatusCode, env, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
		}
		if !env.Success {
			msg := strings.TrimSpace(env.Message)
			if msg == "" {
				msg = "request returned success=false"
			}
			return resp.StatusCode, env, errors.New(msg)
		}
		return resp.StatusCode, env, nil
	}
	return 0, newAPIAdminEnvelope{}, errors.New("newapi admin request failed")
}

func (c *newAPIAdminClient) fetchStatus(ctx context.Context) (float64, string) {
	unit, version, _ := c.statusUnit(ctx)
	return unit, version
}

func (c *newAPIAdminClient) statusUnit(ctx context.Context) (float64, string, bool) {
	_, env, err := c.doJSON(ctx, http.MethodGet, "/api/status", nil, false)
	var st struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Version      string  `json:"version"`
	}
	if err != nil || json.Unmarshal(env.Data, &st) != nil || st.QuotaPerUnit <= 0 {
		return newAPIQuotaPerUnit, strings.TrimSpace(st.Version), false
	}
	return st.QuotaPerUnit, strings.TrimSpace(st.Version), true
}

func (c *newAPIAdminClient) listChannels(ctx context.Context, quotaPerUnit float64) ([]ownedSiteNewAPIChannel, error) {
	type rawCh struct {
		ID           int64   `json:"id"`
		Name         string  `json:"name"`
		Type         int64   `json:"type"`
		Group        string  `json:"group"`
		Status       int64   `json:"status"`
		Priority     int64   `json:"priority"`
		Weight       int64   `json:"weight"`
		Balance      float64 `json:"balance"`
		UsedQuota    int64   `json:"used_quota"`
		ResponseTime int64   `json:"response_time"`
		TestTime     int64   `json:"test_time"`
		Models       string  `json:"models"`
		BaseURL      string  `json:"base_url"`
		Key          string  `json:"key"`
	}
	const pageSize = 100
	const maxPages = 20
	seen := make(map[int64]bool)
	out := make([]ownedSiteNewAPIChannel, 0, 32)
	for page := 1; page <= maxPages; page++ {
		_, env, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/channel/?p=%d&page_size=%d", page, pageSize), nil, true)
		if err != nil {
			return nil, fmt.Errorf("fetch newapi channels: %w", err)
		}
		var rows []rawCh
		var total int64
		trimmed := strings.TrimSpace(string(env.Data))
		if strings.HasPrefix(trimmed, "[") {
			if err := json.Unmarshal(env.Data, &rows); err != nil {
				return nil, fmt.Errorf("decode channels array: %w", err)
			}
		} else {
			var paged struct {
				Items []rawCh `json:"items"`
				Total int64   `json:"total"`
			}
			if err := json.Unmarshal(env.Data, &paged); err != nil {
				return nil, fmt.Errorf("decode channels page: %w", err)
			}
			rows = paged.Items
			total = paged.Total
		}
		if rows == nil || (len(rows) == 0 && int64(len(out)) < total) {
			return nil, errors.New("NewAPI 渠道列表不完整")
		}
		if len(rows) == 0 {
			break
		}
		newCount := 0
		for _, r := range rows {
			if r.ID > 0 {
				if seen[r.ID] {
					continue
				}
				seen[r.ID] = true
			}
			newCount++
			out = append(out, ownedSiteNewAPIChannel{
				ID:           r.ID,
				Name:         strings.TrimSpace(r.Name),
				Type:         r.Type,
				Group:        strings.TrimSpace(r.Group),
				Status:       r.Status,
				Priority:     r.Priority,
				Weight:       r.Weight,
				Balance:      r.Balance,
				UsedQuota:    quotaToCurrencyWithUnit(r.UsedQuota, quotaPerUnit),
				ResponseTime: r.ResponseTime,
				TestTime:     r.TestTime,
				Models:       strings.TrimSpace(r.Models),
				BaseURL:      strings.TrimSpace(r.BaseURL),
				Key:          strings.TrimSpace(r.Key),
			})
		}
		if newCount == 0 {
			return nil, errors.New("NewAPI 渠道分页重复")
		}
		if (total == 0 && len(rows) < pageSize) || (total > 0 && int64(len(out)) >= total) {
			break
		}
		if page == maxPages {
			return nil, errors.New("NewAPI 渠道列表不完整")
		}
	}
	sortOwnedSiteNewAPIChannels(out)
	return out, nil
}

func (c *newAPIAdminClient) fetchUsersSummary(ctx context.Context) (total int64, active int64) {
	_, env, err := c.doJSON(ctx, http.MethodGet, "/api/user/?p=1&page_size=100", nil, true)
	if err != nil {
		return 0, 0
	}
	type rawUser struct {
		ID     int64 `json:"id"`
		Role   int64 `json:"role"`
		Status int64 `json:"status"`
	}
	var items []rawUser
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal(env.Data, &items)
		total = int64(len(items))
	} else {
		var paged struct {
			Items []rawUser `json:"items"`
			Total int64     `json:"total"`
		}
		_ = json.Unmarshal(env.Data, &paged)
		items = paged.Items
		total = paged.Total
	}
	if total == 0 && len(items) > 0 {
		total = int64(len(items))
	}
	nonRootTotal := int64(0)
	nonRootActive := int64(0)
	for _, u := range items {
		if u.Role == 100 {
			continue
		}
		nonRootTotal++
		if u.Status == 1 {
			nonRootActive++
		}
	}
	if int64(len(items)) >= total {
		return nonRootTotal, nonRootActive
	}
	// When total > 100, subtract root (if present on page 1) for customer count and keep active count bounded.
	rootSeen := int64(len(items)) - nonRootTotal
	customers := total - rootSeen
	if customers < 0 {
		customers = total
	}
	return customers, nonRootActive
}

func (c *newAPIAdminClient) fetchTokensCount(ctx context.Context) int64 {
	_, env, err := c.doJSON(ctx, http.MethodGet, "/api/token/?p=1&size=1&page_size=1", nil, true)
	if err != nil {
		return 0
	}
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		var items []json.RawMessage
		if json.Unmarshal(env.Data, &items) == nil {
			return int64(len(items))
		}
		return 0
	}
	var paged struct {
		Items []json.RawMessage `json:"items"`
		Total int64             `json:"total"`
	}
	if json.Unmarshal(env.Data, &paged) == nil {
		if paged.Total > 0 {
			return paged.Total
		}
		return int64(len(paged.Items))
	}
	return 0
}

type newAPIAdminLogRow struct {
	ID               int64  `json:"id"`
	UserID           int64  `json:"user_id"`
	CreatedAt        int64  `json:"created_at"`
	Type             int64  `json:"type"`
	Content          string `json:"content"`
	Username         string `json:"username"`
	ModelName        string `json:"model_name"`
	ChannelID        int64  `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	Group            string `json:"group"`
	Quota            int64  `json:"quota"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	UseTime          int64  `json:"use_time"`
	IsStream         bool   `json:"is_stream"`
}

// Both the recent and paginated log APIs may return channel instead of channel_id.
func (r *newAPIAdminLogRow) UnmarshalJSON(data []byte) error {
	type row newAPIAdminLogRow
	var v struct {
		row
		Channel int64 `json:"channel"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*r = newAPIAdminLogRow(v.row)
	if r.ChannelID == 0 {
		r.ChannelID = v.Channel
	}
	return nil
}

func (c *newAPIAdminClient) fetchLogStatQuota(ctx context.Context, startUnix, endUnix int64) int64 {
	path := fmt.Sprintf("/api/log/stat?type=2&start_timestamp=%d&end_timestamp=%d", startUnix, endUnix)
	_, env, err := c.doJSON(ctx, http.MethodGet, path, nil, true)
	if err != nil {
		path = fmt.Sprintf("/api/log/stat?type=0&start_timestamp=%d&end_timestamp=%d", startUnix, endUnix)
		_, env, err = c.doJSON(ctx, http.MethodGet, path, nil, true)
		if err != nil {
			return 0
		}
	}
	var stat struct {
		Quota float64 `json:"quota"`
	}
	if json.Unmarshal(env.Data, &stat) == nil && stat.Quota > 0 {
		return int64(math.Round(stat.Quota))
	}
	return 0
}

func (c *newAPIAdminClient) fetchLogs(ctx context.Context, logType int, startUnix, endUnix int64, pageSize int) ([]newAPIAdminLogRow, int64, error) {
	params := url.Values{}
	params.Set("p", "1")
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("size", strconv.Itoa(pageSize))
	params.Set("type", strconv.Itoa(logType))
	if startUnix > 0 {
		params.Set("start_timestamp", strconv.FormatInt(startUnix, 10))
	}
	if endUnix > 0 {
		params.Set("end_timestamp", strconv.FormatInt(endUnix, 10))
	}
	_, env, err := c.doJSON(ctx, http.MethodGet, "/api/log/?"+params.Encode(), nil, true)
	if err != nil {
		return nil, 0, err
	}
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		var rows []newAPIAdminLogRow
		if err := json.Unmarshal(env.Data, &rows); err != nil {
			return nil, 0, err
		}
		return rows, int64(len(rows)), nil
	}
	var paged struct {
		Items []newAPIAdminLogRow `json:"items"`
		Total int64               `json:"total"`
	}
	if err := json.Unmarshal(env.Data, &paged); err != nil {
		return nil, 0, err
	}
	total := paged.Total
	if total == 0 && len(paged.Items) > 0 {
		total = int64(len(paged.Items))
	}
	return paged.Items, total, nil
}

func (c *newAPIAdminClient) loadSnapshot(ctx context.Context, siteID uint, siteName string) (ownedSiteNewAPISnapshot, error) {
	quotaPerUnit, version := c.fetchStatus(ctx)
	channels, err := c.listChannels(ctx, quotaPerUnit)
	if err != nil {
		return ownedSiteNewAPISnapshot{}, err
	}

	out := ownedSiteNewAPISnapshot{
		GeneratedAt:  time.Now(),
		Source:       ohlaoSourceState{Connected: true},
		SourceMode:   "api",
		Version:      version,
		SiteID:       siteID,
		SiteName:     siteName,
		Channels:     channels,
		RecentUsage:  []ownedSiteNewAPIRecentUsage{},
		RecentErrors: []ownedSiteNewAPIRecentError{},
	}
	out.Summary.Channels = int64(len(channels))
	for _, ch := range channels {
		if ch.Status == 1 {
			out.Summary.ActiveChannels++
		}
	}

	out.Summary.Customers, out.Summary.ActiveCustomers = c.fetchUsersSummary(ctx)
	out.Summary.Tokens = c.fetchTokensCount(ctx)

	now := time.Now()
	startUnix := startOfShanghaiDay(now).Unix()
	endUnix := now.Unix()

	todayQuota := c.fetchLogStatQuota(ctx, startUnix, endUnix)
	out.Summary.TodayRevenue = quotaToCurrencyWithUnit(todayQuota, quotaPerUnit)

	todayUsageRows, todayReqs, usageErr := c.fetchLogs(ctx, 2, startUnix, endUnix, 20)
	if usageErr == nil {
		out.Summary.TodayRequests = todayReqs
		activeUsers := make(map[string]bool)
		for _, r := range todayUsageRows {
			if r.UserID > 0 {
				activeUsers[strconv.FormatInt(r.UserID, 10)] = true
			} else if strings.TrimSpace(r.Username) != "" {
				activeUsers[strings.TrimSpace(r.Username)] = true
			}
		}
		out.Summary.TodayActiveCustomers = int64(len(activeUsers))
		if todayQuota == 0 && len(todayUsageRows) > 0 {
			var sumQ int64
			for _, r := range todayUsageRows {
				sumQ += r.Quota
			}
			out.Summary.TodayRevenue = quotaToCurrencyWithUnit(sumQ, quotaPerUnit)
		}
	}

	recentUsageRows := todayUsageRows
	if len(recentUsageRows) == 0 {
		if fallbackRows, _, err2 := c.fetchLogs(ctx, 2, 0, 0, 20); err2 == nil {
			recentUsageRows = fallbackRows
		}
	}
	for _, r := range recentUsageRows {
		out.RecentUsage = append(out.RecentUsage, ownedSiteNewAPIRecentUsage{
			ID:          r.ID,
			CreatedAt:   r.CreatedAt,
			Username:    strings.TrimSpace(r.Username),
			Model:       strings.TrimSpace(r.ModelName),
			ChannelName: strings.TrimSpace(r.ChannelName),
			Amount:      quotaToCurrencyWithUnit(r.Quota, quotaPerUnit),
			DurationMS:  r.UseTime,
			Stream:      r.IsStream,
		})
	}

	todayErrRows, todayErrTotal, errLogErr := c.fetchLogs(ctx, 5, startUnix, endUnix, 20)
	if errLogErr == nil {
		out.Summary.TodayErrors = todayErrTotal
	}
	recentErrRows := todayErrRows
	if len(recentErrRows) == 0 {
		if fallbackErrs, _, err2 := c.fetchLogs(ctx, 5, 0, 0, 20); err2 == nil {
			recentErrRows = fallbackErrs
		}
	}
	for _, r := range recentErrRows {
		out.RecentErrors = append(out.RecentErrors, ownedSiteNewAPIRecentError{
			ID:          r.ID,
			CreatedAt:   r.CreatedAt,
			Username:    strings.TrimSpace(r.Username),
			Model:       strings.TrimSpace(r.ModelName),
			ChannelName: strings.TrimSpace(r.ChannelName),
			Content:     strings.TrimSpace(r.Content),
		})
	}
	return out, nil
}

func (c *newAPIAdminClient) setChannelStatus(ctx context.Context, channelID, status int64) error {
	// NewAPI v1.0+: POST /api/channel/{id}/status with {"status": 1|2}
	code, _, err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/channel/%d/status", channelID), map[string]any{
		"status": status,
	}, true)
	if err == nil {
		return nil
	}
	// Legacy NewAPI v0.x fallback: PUT /api/channel/ with {"id": id, "status": status}
	if code == http.StatusNotFound || code == http.StatusMethodNotAllowed || code == http.StatusBadRequest {
		_, _, fallbackErr := c.doJSON(ctx, http.MethodPut, "/api/channel/", map[string]any{
			"id":     channelID,
			"status": status,
		}, true)
		if fallbackErr == nil {
			return nil
		}
		return fmt.Errorf("toggle channel status failed (v1=%v; legacy=%v)", err, fallbackErr)
	}
	return err
}

func (c *newAPIAdminClient) testChannel(ctx context.Context, channelID int64, model string) (float64, string, error) {
	path := fmt.Sprintf("/api/channel/test/%d", channelID)
	if strings.TrimSpace(model) != "" {
		path += "?model=" + url.QueryEscape(strings.TrimSpace(model))
	}
	_, env, err := c.doJSON(ctx, http.MethodGet, path, nil, true)
	if err != nil {
		return 0, "", err
	}
	return env.Time, strings.TrimSpace(env.Message), nil
}

func (c *newAPIAdminClient) updateChannelBalance(ctx context.Context, channelID int64) (float64, string, error) {
	_, env, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/channel/update_balance/%d", channelID), nil, true)
	if err != nil {
		return 0, "", err
	}
	// Current NewAPI returns a top-level balance. Older versions use data or data.balance.
	balance := env.Balance
	if balance == nil && len(env.Data) > 0 {
		var obj struct {
			Balance *float64 `json:"balance"`
		}
		if json.Unmarshal(env.Data, &obj) == nil {
			balance = obj.Balance
		} else if err := json.Unmarshal(env.Data, &balance); err != nil {
			return 0, "", errors.New("NewAPI 返回的余额格式无效")
		}
	}
	if balance == nil {
		return 0, "", errors.New("NewAPI 未返回渠道余额")
	}
	return *balance, strings.TrimSpace(env.Message), nil
}

func attachBootstrapNewAPICredentials(d *Deps, siteURL, username, password, accessToken string) {
	if d == nil || d.OwnedSites == nil || d.Cipher == nil {
		return
	}
	sites, err := d.OwnedSites.List()
	if err != nil {
		return
	}
	targetBase := normalizeNewAPISiteBaseURL(siteURL)
	for i := range sites {
		s := sites[i]
		if !activeNewAPISite(&s) || s.SiteKind != "newapi" || normalizeNewAPISiteBaseURL(s.URL) != targetBase {
			continue
		}
		if s.CollectorSecretCipher != "" {
			return
		}
		cred := newAPISiteCredential{
			Mode:    "api",
			BaseURL: normalizeNewAPISiteBaseURL(siteURL),
		}
		if strings.TrimSpace(accessToken) != "" {
			cred.UserID = strings.TrimSpace(username)
			cred.AccessToken = strings.TrimSpace(accessToken)
		} else if strings.TrimSpace(username) != "" && strings.TrimSpace(password) != "" {
			cred.Username = strings.TrimSpace(username)
			cred.Password = strings.TrimSpace(password)
		} else {
			return
		}
		raw, err := json.Marshal(cred)
		if err != nil {
			return
		}
		enc, err := d.Cipher.Encrypt(string(raw))
		if err != nil {
			return
		}
		s.CollectorURL = cred.BaseURL
		s.CollectorSecretCipher = enc
		s.CollectorEnabled = true
		_ = d.OwnedSites.Update(&s)
		return
	}
}
