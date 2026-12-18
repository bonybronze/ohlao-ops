package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type quickBootstrapInput struct {
	SiteURL      string   `json:"site_url" binding:"required"`
	Platform     string   `json:"platform"`
	Username     string   `json:"username"`
	Password     string   `json:"password"`
	AccessToken  string   `json:"access_token"`
	QuotaCNYRate *float64 `json:"quota_cny_rate"`
}

type quickBootstrapCreatedChannel struct {
	ChannelID      uint   `json:"channel_id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	SiteURL        string `json:"site_url"`
	CredentialMode string `json:"credential_mode"`
	Synced         bool   `json:"synced"`
	SyncError      string `json:"sync_error,omitempty"`
}

type quickBootstrapResult struct {
	SiteURL                string                         `json:"site_url"`
	DetectedPlatform       string                         `json:"detected_platform"`
	Mode                   string                         `json:"mode"`
	OwnedSiteCreated       bool                           `json:"owned_site_created"`
	ScannedAccounts        int                            `json:"scanned_upstream_accounts"`
	CreatedChannels        []quickBootstrapCreatedChannel `json:"created_channels"`
	ExistingSkipped        int                            `json:"existing_skipped"`
	OfficialOrLocalSkipped int                            `json:"official_or_local_skipped"`
	SyncedCount            int                            `json:"synced_count"`
	SyncWarnings           []string                       `json:"sync_warnings"`
}

type bootstrapCandidateUpstream struct {
	Name    string
	SiteURL string
	APIKey  string
}

var bootstrapOfficialDomains = []string{
	"api.openai.com",
	"api.anthropic.com",
	"generativelanguage.googleapis.com",
	"aiplatform.googleapis.com",
	"api.deepseek.com",
	"api.x.ai",
	"openrouter.ai",
	"api.groq.com",
	"api.mistral.ai",
	"dashscope.aliyuncs.com",
	"ark.cn-beijing.volces.com",
	"api.siliconflow.cn",
	"api.moonshot.cn",
	"open.bigmodel.cn",
	"api.lingyiwanwu.com",
	"api.baichuan-ai.com",
	"api.minimax.chat",
	"api.minimaxi.com",
}

func ohlaoQuickBootstrap(c *gin.Context, d *Deps) {
	if d == nil || d.Channels == nil || d.ChannelSvc == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}

	var in quickBootstrapInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}

	siteURL, err := normalizeBootstrapBaseURL(in.SiteURL)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	platformHint := strings.ToLower(strings.TrimSpace(in.Platform))
	switch platformHint {
	case "", "auto", "sub2api", "newapi":
	default:
		fail(c, http.StatusBadRequest, errors.New("platform must be auto, sub2api, or newapi"))
		return
	}

	username := strings.TrimSpace(in.Username)
	password := in.Password
	accessToken := strings.TrimSpace(in.AccessToken)
	if accessToken == "" && (username == "" || password == "") {
		fail(c, http.StatusBadRequest, errors.New("请填写账号和密码，或提供访问令牌 / API Key"))
		return
	}

	ctx, cancel := contextWithTimeout(c, 35*time.Second)
	defer cancel()

	httpClient := sharedOutboundClient(8 * time.Second)
	detected := platformHint
	if detected == "" || detected == "auto" {
		if probed := detectUpstreamSitePlatform(ctx, httpClient, siteURL); probed != "" {
			detected = probed
		}
	}

	var (
		res             quickBootstrapResult
		targetChannels  []storage.Channel
		existingChannel *storage.Channel
	)

	existingList, err := d.Channels.ForInstance(requestOwner(c)).List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	existingByHost := make(map[string]storage.Channel)
	existingNames := make(map[string]bool)
	for _, ch := range existingList {
		existingNames[strings.ToLower(strings.TrimSpace(ch.Name))] = true
		for _, host := range channelMatchHosts(ch) {
			if host != "" {
				existingByHost[host] = ch
			}
		}
	}

	if strings.HasPrefix(strings.ToLower(accessToken), "sk-") {
		if detected == "" || detected == "auto" {
			detected = "sub2api"
		}
		res, targetChannels, existingChannel, err = bootstrapSingleChannelWithAPIKey(
			ctx, d,
			siteURL,
			storage.ChannelType(detected),
			username,
			accessToken,
			in.QuotaCNYRate,
			existingByHost,
			existingNames,
		)
	} else if detected == "newapi" {
		res, targetChannels, existingChannel, err = bootstrapFromNewAPISite(
			ctx, d, httpClient, siteURL, username, password, accessToken, in.QuotaCNYRate, existingByHost, existingNames,
		)
	} else if detected == "sub2api" {
		res, targetChannels, existingChannel, err = bootstrapFromSub2APISite(
			ctx, d, httpClient, siteURL, username, password, accessToken, in.QuotaCNYRate, existingByHost, existingNames,
		)
	} else {
		// Platform detection inconclusive: try Sub2API first, then fall back to NewAPI.
		res, targetChannels, existingChannel, err = bootstrapFromSub2APISite(
			ctx, d, httpClient, siteURL, username, password, accessToken, in.QuotaCNYRate, existingByHost, existingNames,
		)
		if err != nil {
			res2, targets2, existing2, err2 := bootstrapFromNewAPISite(
				ctx, d, httpClient, siteURL, username, password, accessToken, in.QuotaCNYRate, existingByHost, existingNames,
			)
			if err2 == nil {
				res, targetChannels, existingChannel, err = res2, targets2, existing2, nil
			}
		}
	}

	if err != nil {
		status := http.StatusBadRequest
		if !errors.Is(err, channel.ErrInvalidInput) {
			status = http.StatusBadGateway
		}
		fail(c, status, err)
		return
	}

	if res.CreatedChannels == nil {
		res.CreatedChannels = []quickBootstrapCreatedChannel{}
	}
	if res.SyncWarnings == nil {
		res.SyncWarnings = []string{}
	}

	// If single_channel matched an already configured channel, sync it once too.
	syncTargets := append([]storage.Channel(nil), targetChannels...)
	if len(syncTargets) == 0 && existingChannel != nil {
		syncTargets = append(syncTargets, *existingChannel)
	}

	syncedResults, warnings := syncBootstrappedChannels(ctx, d, syncTargets)
	res.SyncWarnings = append(res.SyncWarnings, warnings...)
	for i := range res.CreatedChannels {
		if st, ok := syncedResults[res.CreatedChannels[i].ChannelID]; ok {
			res.CreatedChannels[i].Synced = st.synced
			res.CreatedChannels[i].SyncError = st.errMsg
		}
	}
	for _, st := range syncedResults {
		if st.synced {
			res.SyncedCount++
		}
	}

	invalidateChannelRelatedCaches(ctx, d, 0)
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func bootstrapSingleChannelWithAPIKey(
	ctx context.Context,
	d *Deps,
	siteURL string,
	channelType storage.ChannelType,
	username string,
	apiKey string,
	quotaCNYRate *float64,
	existingByHost map[string]storage.Channel,
	existingNames map[string]bool,
) (quickBootstrapResult, []storage.Channel, *storage.Channel, error) {
	res := quickBootstrapResult{
		SiteURL:          siteURL,
		DetectedPlatform: string(channelType),
		Mode:             "single_channel",
		CreatedChannels:  []quickBootstrapCreatedChannel{},
		SyncWarnings:     []string{},
	}
	host := normalizeOHLaoHost(extractOHLaoHost(siteURL))
	if existing, ok := existingByHost[host]; ok {
		res.ExistingSkipped = 1
		return res, nil, &existing, nil
	}

	rawCred, _ := json.Marshal(map[string]string{"api_key": apiKey})
	name := uniqueBootstrapChannelName(host, existingNames)
	created, err := d.ChannelSvc.Create(channel.CreateInput{
		InstanceID:      contextOwner(ctx),
		Name:            name,
		Type:            channelType,
		SiteURL:         siteURL,
		Username:        username,
		CredentialMode:  storage.CredentialModeToken,
		TokenCredential: string(rawCred),
		QuotaCNYRate:    quotaCNYRate,
		MonitorEnabled:  true,
	})
	if err != nil {
		return res, nil, nil, err
	}
	res.CreatedChannels = append(res.CreatedChannels, quickBootstrapCreatedChannel{
		ChannelID:      created.ID,
		Name:           created.Name,
		Type:           string(created.Type),
		SiteURL:        created.SiteURL,
		CredentialMode: string(created.CredentialMode),
	})
	return res, []storage.Channel{*created}, nil, nil
}

func bootstrapFromSub2APISite(
	ctx context.Context,
	d *Deps,
	httpClient *http.Client,
	siteURL, username, password, accessToken string,
	quotaCNYRate *float64,
	existingByHost map[string]storage.Channel,
	existingNames map[string]bool,
) (quickBootstrapResult, []storage.Channel, *storage.Channel, error) {
	res := quickBootstrapResult{
		SiteURL:          siteURL,
		DetectedPlatform: "sub2api",
		Mode:             "single_channel",
		CreatedChannels:  []quickBootstrapCreatedChannel{},
		SyncWarnings:     []string{},
	}

	token := accessToken
	if token == "" {
		conn, err := connector.For(connector.TypeSub2API)
		if err != nil {
			return res, nil, nil, err
		}
		d.ChannelSvc.ApplyHTTPConfig(conn)
		session, err := conn.Login(ctx, &connector.Channel{
			Type:     connector.TypeSub2API,
			SiteURL:  siteURL,
			Username: username,
			Password: password,
		})
		if err != nil {
			return res, nil, nil, err
		}
		token = strings.TrimSpace(session.AccessToken)
	}

	candidates, scanned, isAdmin, err := fetchSub2APIAdminAccounts(ctx, httpClient, siteURL, token)
	if err == nil && isAdmin {
		res.Mode = "admin_import"
		res.ScannedAccounts = scanned
		if contextOwner(ctx) == "main" && effectiveSub2APIDSN() == "" {
			res.OwnedSiteCreated = ensureBootstrapOwnedSite(d, siteURL, "Sub2API 主站", "sub2api")
			persistBootstrapMainBaseURL(d, siteURL)
		}

		createdTargets, createdSummaries, existingSkipped, skippedOfficial := importBootstrapCandidates(
			ctx, d, httpClient, siteURL, candidates, quotaCNYRate, existingByHost, existingNames,
		)
		res.CreatedChannels = createdSummaries
		res.ExistingSkipped = existingSkipped
		res.OfficialOrLocalSkipped = skippedOfficial
		return res, createdTargets, nil, nil
	}

	host := normalizeOHLaoHost(extractOHLaoHost(siteURL))
	if existing, ok := existingByHost[host]; ok {
		res.ExistingSkipped = 1
		return res, nil, &existing, nil
	}

	in := channel.CreateInput{
		InstanceID:     contextOwner(ctx),
		Name:           uniqueBootstrapChannelName(host, existingNames),
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        siteURL,
		Username:       username,
		QuotaCNYRate:   quotaCNYRate,
		MonitorEnabled: true,
	}
	if accessToken != "" {
		rawCred, _ := json.Marshal(map[string]string{"access_token": accessToken})
		in.CredentialMode = storage.CredentialModeToken
		in.TokenCredential = string(rawCred)
	} else {
		in.CredentialMode = storage.CredentialModePassword
		in.Password = password
	}
	created, err := d.ChannelSvc.Create(in)
	if err != nil {
		return res, nil, nil, err
	}
	res.CreatedChannels = append(res.CreatedChannels, quickBootstrapCreatedChannel{
		ChannelID:      created.ID,
		Name:           created.Name,
		Type:           string(created.Type),
		SiteURL:        created.SiteURL,
		CredentialMode: string(created.CredentialMode),
	})
	return res, []storage.Channel{*created}, nil, nil
}

func bootstrapFromNewAPISite(
	ctx context.Context,
	d *Deps,
	httpClient *http.Client,
	siteURL, username, password, accessToken string,
	quotaCNYRate *float64,
	existingByHost map[string]storage.Channel,
	existingNames map[string]bool,
) (quickBootstrapResult, []storage.Channel, *storage.Channel, error) {
	res := quickBootstrapResult{
		SiteURL:          siteURL,
		DetectedPlatform: "newapi",
		Mode:             "single_channel",
		CreatedChannels:  []quickBootstrapCreatedChannel{},
		SyncWarnings:     []string{},
	}

	var session *connector.AuthSession
	if accessToken != "" {
		session = &connector.AuthSession{
			AccessToken: accessToken,
			UserID:      username,
		}
	} else {
		conn, err := connector.For(connector.TypeNewAPI)
		if err != nil {
			return res, nil, nil, err
		}
		d.ChannelSvc.ApplyHTTPConfig(conn)
		session, err = conn.Login(ctx, &connector.Channel{
			Type:     connector.TypeNewAPI,
			SiteURL:  siteURL,
			Username: username,
			Password: password,
		})
		if err != nil {
			return res, nil, nil, err
		}
	}

	candidates, scanned, maskedSkipped, isAdmin, err := fetchNewAPIAdminChannels(ctx, httpClient, siteURL, session)
	if err == nil && isAdmin {
		res.Mode = "admin_import"
		res.ScannedAccounts = scanned
		// Once a main site is configured an admin import is just an import.
		// A connector's protocol never changes the current main site.
		if contextOwner(ctx) == "main" && effectiveSub2APIDSN() == "" && d.OwnedSites != nil {
			res.OwnedSiteCreated = ensureBootstrapOwnedSite(d, siteURL, "NewAPI 主站", "newapi")
			sites, err := d.OwnedSites.List()
			if err != nil {
				return res, nil, nil, err
			}
			target := ""
			for i := range sites {
				if activeNewAPISite(&sites[i]) && normalizeNewAPISiteBaseURL(sites[i].URL) == normalizeNewAPISiteBaseURL(siteURL) {
					target = ownedInstanceID(sites[i].ID)
					break
				}
			}
			if target == "" {
				return res, nil, nil, errors.New("无法确认导入目标主站")
			}
			attachBootstrapNewAPICredentials(d, siteURL, username, password, accessToken)
			ctx = context.WithValue(ctx, channelOwnerKey{}, target)
			existingByHost = map[string]storage.Channel{}
			existingNames = map[string]bool{}
		}
		if maskedSkipped > 0 {
			res.SyncWarnings = append(res.SyncWarnings, fmt.Sprintf("检测到 %d 条 NewAPI 渠道密钥被上游脱敏且无法直接揭秘，已跳过自动导入；请在目标站手动补录或使用具 channel:read 权限的密钥", maskedSkipped))
		}

		createdTargets, createdSummaries, existingSkipped, skippedOfficial := importBootstrapCandidates(
			ctx, d, httpClient, siteURL, candidates, quotaCNYRate, existingByHost, existingNames,
		)
		res.CreatedChannels = createdSummaries
		res.ExistingSkipped = existingSkipped
		res.OfficialOrLocalSkipped = skippedOfficial
		return res, createdTargets, nil, nil
	}

	host := normalizeOHLaoHost(extractOHLaoHost(siteURL))
	if existing, ok := existingByHost[host]; ok {
		res.ExistingSkipped = 1
		return res, nil, &existing, nil
	}

	in := channel.CreateInput{
		InstanceID:     contextOwner(ctx),
		Name:           uniqueBootstrapChannelName(host, existingNames),
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        siteURL,
		Username:       username,
		QuotaCNYRate:   quotaCNYRate,
		MonitorEnabled: true,
	}
	if accessToken != "" {
		rawCred, _ := json.Marshal(map[string]string{
			"access_token": accessToken,
			"user_id":      username,
		})
		in.CredentialMode = storage.CredentialModeToken
		in.TokenCredential = string(rawCred)
	} else {
		in.CredentialMode = storage.CredentialModePassword
		in.Password = password
	}
	created, err := d.ChannelSvc.Create(in)
	if err != nil {
		return res, nil, nil, err
	}
	res.CreatedChannels = append(res.CreatedChannels, quickBootstrapCreatedChannel{
		ChannelID:      created.ID,
		Name:           created.Name,
		Type:           string(created.Type),
		SiteURL:        created.SiteURL,
		CredentialMode: string(created.CredentialMode),
	})
	return res, []storage.Channel{*created}, nil, nil
}

func fetchSub2APIAdminAccounts(
	ctx context.Context,
	client *http.Client,
	siteURL, token string,
) ([]bootstrapCandidateUpstream, int, bool, error) {
	if strings.TrimSpace(token) == "" {
		return nil, 0, false, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteURL+"/api/v1/admin/accounts/data?include_proxies=false", nil)
	if err != nil {
		return nil, 0, false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, 0, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, 0, false, fmt.Errorf("admin accounts HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, 0, false, err
	}

	type rawSub2AdminAccount struct {
		Name        string         `json:"name"`
		Credentials map[string]any `json:"credentials"`
	}
	type rawSub2AdminData struct {
		Accounts []rawSub2AdminAccount `json:"accounts"`
	}

	var wrapped struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	var payload rawSub2AdminData
	if err := json.Unmarshal(body, &wrapped); err == nil && len(wrapped.Data) > 0 && wrapped.Data[0] == '{' {
		if wrapped.Code != 0 {
			return nil, 0, false, nil
		}
		if err := json.Unmarshal(wrapped.Data, &payload); err != nil {
			return nil, 0, false, err
		}
	} else if err := json.Unmarshal(body, &payload); err != nil {
		return nil, 0, false, err
	}

	out := make([]bootstrapCandidateUpstream, 0, len(payload.Accounts))
	for _, acc := range payload.Accounts {
		baseURL := stringFieldAny(acc.Credentials, "base_url")
		apiKey := stringFieldAny(acc.Credentials, "api_key")
		if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(apiKey) == "" {
			continue
		}
		out = append(out, bootstrapCandidateUpstream{
			Name:    strings.TrimSpace(acc.Name),
			SiteURL: baseURL,
			APIKey:  strings.TrimSpace(apiKey),
		})
	}
	return out, len(payload.Accounts), true, nil
}

func applyBootstrapNewAPISessionHeaders(req *http.Request, session *connector.AuthSession) {
	if req == nil || session == nil {
		return
	}
	if session.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+session.AccessToken)
	} else if session.Cookie != "" {
		req.Header.Set("Cookie", session.Cookie)
	}
	if session.UserID != "" {
		req.Header.Set("New-Api-User", session.UserID)
	}
}

func revealBootstrapNewAPIChannelKey(
	ctx context.Context,
	client *http.Client,
	siteURL string,
	session *connector.AuthSession,
	channelID int64,
) string {
	if channelID <= 0 || session == nil {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/channel/%d/key", siteURL, channelID), strings.NewReader("{}"))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	applyBootstrapNewAPISessionHeaders(req, session)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return ""
	}
	var wrapped struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil || !wrapped.Success {
		return ""
	}
	var direct string
	if err := json.Unmarshal(wrapped.Data, &direct); err == nil && strings.TrimSpace(direct) != "" {
		return firstNonEmptyLine(direct)
	}
	var obj struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(wrapped.Data, &obj); err == nil {
		return firstNonEmptyLine(obj.Key)
	}
	return ""
}

func fetchNewAPIAdminChannels(
	ctx context.Context,
	client *http.Client,
	siteURL string,
	session *connector.AuthSession,
) ([]bootstrapCandidateUpstream, int, int, bool, error) {
	if session == nil {
		return nil, 0, 0, false, nil
	}
	type rawNewAPIChannel struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		BaseURL string `json:"base_url"`
		APIKey  string `json:"key"`
	}
	const pageSize = 100
	const maxPages = 20

	allRows := make([]rawNewAPIChannel, 0, 128)
	seenIDs := make(map[int64]bool)
	for page := 1; page <= maxPages; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/channel/?p=%d&page_size=%d", siteURL, page, pageSize), nil)
		if err != nil {
			if page == 1 {
				return nil, 0, 0, false, err
			}
			break
		}
		applyBootstrapNewAPISessionHeaders(req, session)
		resp, err := client.Do(req)
		if err != nil {
			if page == 1 {
				return nil, 0, 0, false, err
			}
			break
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()

		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			if page == 1 {
				return nil, 0, 0, false, nil
			}
			break
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			if page == 1 {
				return nil, 0, 0, false, fmt.Errorf("newapi channels HTTP %d", resp.StatusCode)
			}
			break
		}
		if readErr != nil {
			if page == 1 {
				return nil, 0, 0, false, readErr
			}
			break
		}

		var wrapped struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body, &wrapped); err != nil || !wrapped.Success {
			if page == 1 {
				return nil, 0, 0, false, nil
			}
			break
		}

		var rows []rawNewAPIChannel
		var total int64
		var paged struct {
			Items []rawNewAPIChannel `json:"items"`
			Total int64              `json:"total"`
		}
		if len(wrapped.Data) > 0 && wrapped.Data[0] == '[' {
			_ = json.Unmarshal(wrapped.Data, &rows)
		} else if len(wrapped.Data) > 0 && wrapped.Data[0] == '{' {
			if err := json.Unmarshal(wrapped.Data, &paged); err == nil {
				rows = paged.Items
				total = paged.Total
			}
		}
		if len(rows) == 0 {
			break
		}
		newCount := 0
		for _, row := range rows {
			if row.ID > 0 {
				if seenIDs[row.ID] {
					continue
				}
				seenIDs[row.ID] = true
			}
			newCount++
			allRows = append(allRows, row)
		}
		if newCount == 0 || len(rows) < pageSize || (total > 0 && int64(len(allRows)) >= total) {
			break
		}
	}

	out := make([]bootstrapCandidateUpstream, 0, len(allRows))
	maskedSkipped := 0
	revealBudget := 30
	for _, row := range allRows {
		if strings.TrimSpace(row.BaseURL) == "" {
			continue
		}
		firstKey := firstNonEmptyLine(row.APIKey)
		if firstKey == "" && row.ID > 0 && revealBudget > 0 {
			revealBudget--
			firstKey = revealBootstrapNewAPIChannelKey(ctx, client, siteURL, session, row.ID)
		}
		if firstKey == "" {
			maskedSkipped++
			continue
		}
		out = append(out, bootstrapCandidateUpstream{
			Name:    strings.TrimSpace(row.Name),
			SiteURL: row.BaseURL,
			APIKey:  firstKey,
		})
	}
	return out, len(allRows), maskedSkipped, true, nil
}

func importBootstrapCandidates(
	ctx context.Context,
	d *Deps,
	httpClient *http.Client,
	sourceSiteURL string,
	candidates []bootstrapCandidateUpstream,
	quotaCNYRate *float64,
	existingByHost map[string]storage.Channel,
	existingNames map[string]bool,
) ([]storage.Channel, []quickBootstrapCreatedChannel, int, int) {
	sourceHost := normalizeOHLaoHost(extractOHLaoHost(sourceSiteURL))
	createdTargets := []storage.Channel{}
	createdSummaries := []quickBootstrapCreatedChannel{}
	existingSkipped := 0
	officialOrLocalSkipped := 0
	seenCandidateHosts := map[string]bool{}

	for _, cand := range candidates {
		normalizedURL, ok := normalizeBootstrapUpstreamSiteURL(cand.SiteURL)
		if !ok {
			officialOrLocalSkipped++
			continue
		}
		host := normalizeOHLaoHost(extractOHLaoHost(normalizedURL))
		if host == "" || host == sourceHost || isOfficialOrLocalBootstrapHost(host) {
			officialOrLocalSkipped++
			continue
		}
		if seenCandidateHosts[host] {
			continue
		}
		seenCandidateHosts[host] = true

		if _, exists := existingByHost[host]; exists {
			existingSkipped++
			continue
		}

		chType := storage.ChannelTypeNewAPI
		if detectUpstreamSitePlatform(ctx, httpClient, normalizedURL) == "sub2api" {
			chType = storage.ChannelTypeSub2API
		}

		preferredName := strings.TrimSpace(cand.Name)
		if preferredName == "" {
			preferredName = host
		}
		name := uniqueBootstrapChannelName(preferredName, existingNames)
		rawCred, _ := json.Marshal(map[string]string{"api_key": cand.APIKey})

		created, err := d.ChannelSvc.Create(channel.CreateInput{
			InstanceID:      contextOwner(ctx),
			Name:            name,
			Type:            chType,
			SiteURL:         normalizedURL,
			CredentialMode:  storage.CredentialModeToken,
			TokenCredential: string(rawCred),
			QuotaCNYRate:    quotaCNYRate,
			MonitorEnabled:  true,
		})
		if err != nil {
			continue
		}
		existingByHost[host] = *created
		createdTargets = append(createdTargets, *created)
		createdSummaries = append(createdSummaries, quickBootstrapCreatedChannel{
			ChannelID:      created.ID,
			Name:           created.Name,
			Type:           string(created.Type),
			SiteURL:        created.SiteURL,
			CredentialMode: string(created.CredentialMode),
		})
	}
	return createdTargets, createdSummaries, existingSkipped, officialOrLocalSkipped
}

type bootstrapSyncResult struct {
	synced bool
	errMsg string
}

func syncBootstrappedChannels(ctx context.Context, d *Deps, targets []storage.Channel) (map[uint]bootstrapSyncResult, []string) {
	results := make(map[uint]bootstrapSyncResult, len(targets))
	warnings := []string{}
	if d == nil || d.Monitor == nil || len(targets) == 0 {
		return results, warnings
	}

	var mu sync.Mutex
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, target := range targets {
		ch := target
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			subCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()

			var errs []string
			if err := d.Monitor.RefreshBalance(subCtx, &ch); err != nil {
				errs = append(errs, "余额: "+err.Error())
			}
			if err := d.Monitor.RefreshRates(subCtx, &ch); err != nil {
				errs = append(errs, "倍率: "+err.Error())
			}

			mu.Lock()
			if len(errs) == 0 {
				results[ch.ID] = bootstrapSyncResult{synced: true}
			} else {
				msg := strings.Join(errs, "；")
				results[ch.ID] = bootstrapSyncResult{synced: false, errMsg: msg}
				warnings = append(warnings, fmt.Sprintf("%s: %s", ch.Name, msg))
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return results, warnings
}

func ensureBootstrapOwnedSite(d *Deps, siteURL, defaultName, kind string) bool {
	if d == nil || d.OwnedSites == nil {
		return false
	}
	sites, err := d.OwnedSites.List()
	if err != nil {
		return false
	}
	targetBase := normalizeNewAPISiteBaseURL(siteURL)
	usedNames := make(map[string]bool, len(sites))
	for _, s := range sites {
		usedNames[strings.ToLower(strings.TrimSpace(s.Name))] = true
		if !ownedSiteIsPool(&s) && s.SiteKind == kind && normalizeNewAPISiteBaseURL(s.URL) == targetBase {
			return false
		}
	}
	name := defaultName
	for idx := 2; usedNames[strings.ToLower(name)]; idx++ {
		name = fmt.Sprintf("%s #%d", defaultName, idx)
	}
	err = d.OwnedSites.Create(&storage.OwnedSite{
		Name:           name,
		URL:            siteURL,
		SiteKind:       kind,
		SiteRole:       "site",
		ExpectedStatus: http.StatusOK,
		Enabled:        true,
		SortOrder:      1,
	})
	return err == nil
}

func persistBootstrapMainBaseURL(d *Deps, siteURL string) {
	if d == nil || d.Runtime == nil {
		return
	}
	path := d.Runtime.ConfigPath()
	cfg, err := config.LoadFile(path)
	if err != nil || strings.TrimSpace(cfg.Instances.Main.APIBaseURL) != "" {
		return
	}
	cfg.Instances.Main.APIBaseURL = siteURL
	_ = config.Save(path, cfg)
}

func detectUpstreamSitePlatform(ctx context.Context, client *http.Client, siteURL string) string {
	if client == nil {
		return ""
	}
	// Probe Sub2API public settings endpoint.
	subCtx, subCancel := context.WithTimeout(ctx, 4*time.Second)
	defer subCancel()
	if req, err := http.NewRequestWithContext(subCtx, http.MethodGet, siteURL+"/api/v1/auth/public-settings", nil); err == nil {
		if resp, err := client.Do(req); err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				var sub struct {
					Code int            `json:"code"`
					Data map[string]any `json:"data"`
				}
				if json.Unmarshal(body, &sub) == nil && sub.Code == 0 && sub.Data != nil {
					return "sub2api"
				}
			}
		}
	}

	// Probe NewAPI status endpoint.
	newCtx, newCancel := context.WithTimeout(ctx, 4*time.Second)
	defer newCancel()
	if req, err := http.NewRequestWithContext(newCtx, http.MethodGet, siteURL+"/api/status", nil); err == nil {
		if resp, err := client.Do(req); err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				var st struct {
					Success bool           `json:"success"`
					Data    map[string]any `json:"data"`
				}
				if json.Unmarshal(body, &st) == nil && st.Success && st.Data != nil {
					return "newapi"
				}
			}
		}
	}
	return ""
}

func normalizeBootstrapBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("site_url is required")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || strings.TrimSpace(u.Host) == "" {
		return "", errors.New("站点 URL 格式无效")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("站点 URL 仅支持 http 或 https")
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.Path = stripBootstrapPathSuffixes(u.Path)
	return strings.TrimRight(u.String(), "/"), nil
}

func normalizeBootstrapUpstreamSiteURL(raw string) (string, bool) {
	u, err := normalizeBootstrapBaseURL(raw)
	if err != nil {
		return "", false
	}
	return u, true
}

func stripBootstrapPathSuffixes(rawPath string) string {
	p := strings.TrimRight(strings.TrimSpace(rawPath), "/")
	suffixes := []string{
		"/openai/v1",
		"/api/v1",
		"/v1beta",
		"/anthropic",
		"/dashboard",
		"/console",
		"/login",
		"/register",
		"/admin",
		"/api",
		"/v1",
	}
	changed := true
	for changed && p != "" {
		changed = false
		lower := strings.ToLower(p)
		for _, suffix := range suffixes {
			if strings.HasSuffix(lower, suffix) {
				p = strings.TrimRight(p[:len(p)-len(suffix)], "/")
				changed = true
				break
			}
		}
	}
	return p
}

func isCGNATBootstrapIP(ip net.IP) bool {
	ip4 := ip.To4()
	return ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127
}

func isOfficialOrLocalBootstrapHost(host string) bool {
	h := normalizeOHLaoHost(host)
	if h == "" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() ||
			ip.IsPrivate() ||
			ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() ||
			ip.IsMulticast() ||
			ip.IsUnspecified() ||
			isCGNATBootstrapIP(ip)
	}
	if !strings.Contains(h, ".") ||
		strings.HasSuffix(h, ".local") ||
		strings.HasSuffix(h, ".internal") ||
		strings.HasSuffix(h, ".localhost") ||
		strings.HasSuffix(h, ".lan") ||
		strings.HasSuffix(h, ".home.arpa") ||
		strings.HasSuffix(h, ".ts.net") {
		return true
	}
	for _, domain := range bootstrapOfficialDomains {
		if h == domain || strings.HasSuffix(h, "."+domain) {
			return true
		}
	}
	return false
}

func uniqueBootstrapChannelName(base string, used map[string]bool) string {
	clean := strings.TrimSpace(base)
	if clean == "" {
		clean = "upstream"
	}
	if len(clean) > 100 {
		clean = clean[:100]
	}
	candidate := clean
	for idx := 2; used[strings.ToLower(candidate)]; idx++ {
		candidate = fmt.Sprintf("%s #%d", clean, idx)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

func stringFieldAny(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func firstNonEmptyLine(raw string) string {
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';'
	}) {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}
