package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func registerOwnedSites(g *gin.RouterGroup, d *Deps) {
	g.GET("/instances/overview", func(c *gin.Context) { getInstanceOverview(c, d) })
	g.GET("/instances/cross-impact", func(c *gin.Context) { getInstancesCrossImpact(c, d) })
	g.POST("/newapi/test-connection", func(c *gin.Context) { testUnsavedNewAPIConnection(c, d) })
	gp := g.Group("/owned-sites")
	gp.GET("", func(c *gin.Context) { listOwnedSites(c, d) })
	gp.POST("", func(c *gin.Context) { createOwnedSite(c, d) })
	gp.PUT("/:id", func(c *gin.Context) { updateOwnedSite(c, d) })
	gp.DELETE("/:id", func(c *gin.Context) { deleteOwnedSite(c, d) })
	gp.POST("/:id/check", func(c *gin.Context) { checkOwnedSite(c, d) })
	gp.GET("/:id/pool-snapshot", func(c *gin.Context) { collectOwnedSitePoolSnapshot(c, d) })
	gp.POST("/:id/pool-snapshot", func(c *gin.Context) { collectOwnedSitePoolSnapshot(c, d) })
	gp.GET("/:id/account-ledger", func(c *gin.Context) { collectOwnedSiteAccountLedger(c, d) })
	gp.GET("/:id/newapi-snapshot", func(c *gin.Context) { getOwnedSiteNewAPIInstanceSnapshot(c, d) })
	gp.GET("/:id/newapi-analysis", func(c *gin.Context) { getOwnedSiteNewAPIAnalysis(c, d) })
	gp.GET("/:id/newapi-status", func(c *gin.Context) { getOwnedSiteNewAPIStatus(c, d) })
	gp.GET("/:id/newapi/supply/groups", func(c *gin.Context) { newAPISupply(c, d, "groups") })
	gp.POST("/:id/newapi/supply/:action", func(c *gin.Context) { newAPISupply(c, d, c.Param("action")) })
	gp.POST("/:id/newapi/test-connection", func(c *gin.Context) { testOwnedSiteNewAPIConnection(c, d) })
	gp.POST("/:id/newapi/channels/:channelId/status", func(c *gin.Context) { toggleOwnedSiteNewAPIChannelStatus(c, d) })
	gp.POST("/:id/newapi/channels/:channelId/test", func(c *gin.Context) { testOwnedSiteNewAPIChannel(c, d) })
	gp.POST("/:id/newapi/channels/:channelId/balance", func(c *gin.Context) { refreshOwnedSiteNewAPIChannelBalance(c, d) })
	gp.GET("/:id/newapi/channels/:channelId", func(c *gin.Context) { getOwnedSiteNewAPIChannelDetail(c, d) })
	gp.PUT("/:id/newapi/channels/:channelId", func(c *gin.Context) { updateOwnedSiteNewAPIChannel(c, d) })
	gp.POST("/:id/newapi/channels/:channelId/fetch-models", func(c *gin.Context) { fetchOwnedSiteNewAPIChannelModels(c, d) })
	gp.POST("/:id/newapi/channels/batch", func(c *gin.Context) { batchActionOwnedSiteNewAPIChannels(c, d) })
	gp.GET("/:id/newapi/group-ratios", func(c *gin.Context) { getOwnedSiteNewAPIGroupRatios(c, d) })
	gp.PUT("/:id/newapi/group-ratios", func(c *gin.Context) { updateOwnedSiteNewAPIGroupRatios(c, d) })
	gp.GET("/:id/newapi/autopilot/overview", func(c *gin.Context) { getOwnedSiteNewAPIAutopilotOverview(c, d) })
	gp.POST("/:id/newapi/autopilot/run", func(c *gin.Context) { runOwnedSiteNewAPIAutopilotPatrol(c, d) })
	gp.POST("/:id/newapi/autopilot/actions/:actionId/apply", func(c *gin.Context) { applyOwnedSiteNewAPIAutopilotAction(c, d) })
	gp.POST("/:id/newapi/autopilot/actions/:actionId/rollback", func(c *gin.Context) { rollbackOwnedSiteNewAPIAutopilotAction(c, d) })
	gp.POST("/:id/newapi/autopilot/actions/:actionId/dismiss", func(c *gin.Context) { dismissOwnedSiteNewAPIAutopilotAction(c, d) })
	gp.PATCH("/:id/account-ledger-cost", func(c *gin.Context) { updateOwnedSiteAccountLedgerCost(c, d) })
}

type ownedSiteInput struct {
	GatewayBindings  []storage.PoolGatewayBinding `json:"gateway_bindings"`
	Name             string                       `json:"name" binding:"required"`
	URL              string                       `json:"url" binding:"required"`
	SiteKind         string                       `json:"site_kind"`
	SiteRole         string                       `json:"site_role"`
	ExpectedStatus   int                          `json:"expected_status"`
	Enabled          bool                         `json:"enabled"`
	SortOrder        int                          `json:"sort_order"`
	CollectorURL     string                       `json:"collector_url"`
	BillingURLs      string                       `json:"billing_urls"`
	CollectorSecret  string                       `json:"collector_secret"`
	CollectorEnabled bool                         `json:"collector_enabled"`
}

type ownedSiteUpdateInput struct {
	GatewayBindings      *[]storage.PoolGatewayBinding `json:"gateway_bindings"`
	Name                 *string                       `json:"name"`
	URL                  *string                       `json:"url"`
	SiteKind             *string                       `json:"site_kind"`
	SiteRole             *string                       `json:"site_role"`
	ExpectedStatus       *int                          `json:"expected_status"`
	Enabled              *bool                         `json:"enabled"`
	SortOrder            *int                          `json:"sort_order"`
	CollectorURL         *string                       `json:"collector_url"`
	BillingURLs          *string                       `json:"billing_urls"`
	CollectorSecret      *string                       `json:"collector_secret"`
	ClearCollectorSecret *bool                         `json:"clear_collector_secret"`
	ClearCollectorAPI    *bool                         `json:"clear_collector_api"`
	ClearCollectorDB     *bool                         `json:"clear_collector_db"`
	CollectorEnabled     *bool                         `json:"collector_enabled"`
}

func listOwnedSites(c *gin.Context, d *Deps) {
	list, err := d.OwnedSites.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	for i := range list {
		populateOwnedSiteCredentialMeta(d, &list[i])
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

func createOwnedSite(c *gin.Context, d *Deps) {
	var in ownedSiteInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	siteURL, err := normalizeOwnedSiteURL(in.URL)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	status := in.ExpectedStatus
	if status == 0 {
		status = http.StatusOK
	}
	collectorURL := strings.TrimSpace(in.CollectorURL)
	if collectorURL != "" {
		collectorURL, err = normalizeCollectorURL(collectorURL)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}
	secretCipher := ""
	if strings.TrimSpace(in.CollectorSecret) != "" {
		if d.Cipher == nil {
			fail(c, http.StatusInternalServerError, fmt.Errorf("cipher is not configured"))
			return
		}
		secretCipher, err = d.Cipher.Encrypt(strings.TrimSpace(in.CollectorSecret))
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	site := &storage.OwnedSite{
		GatewayBindings:       in.GatewayBindings,
		Name:                  strings.TrimSpace(in.Name),
		URL:                   siteURL,
		SiteKind:              normalizeOwnedSiteKind(in.SiteKind, in.Name, siteURL),
		SiteRole:              normalizeOwnedSiteRole(in.SiteRole),
		ExpectedStatus:        status,
		Enabled:               in.Enabled,
		SortOrder:             in.SortOrder,
		CollectorURL:          collectorURL,
		BillingURLs:           normalizeOwnedSiteBillingURLs(in.BillingURLs),
		CollectorSecretCipher: secretCipher,
		CollectorEnabled:      in.CollectorEnabled,
	}
	if site.Name == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("name is required"))
		return
	}
	if err := validatePoolBindings(d, site); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.OwnedSites.Create(site); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	populateOwnedSiteCredentialMeta(d, site)
	c.JSON(http.StatusOK, gin.H{"data": site})
}

func updateOwnedSite(c *gin.Context, d *Deps) {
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
	var in ownedSiteUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Name != nil {
		site.Name = strings.TrimSpace(*in.Name)
	}
	if in.URL != nil {
		site.URL, err = normalizeOwnedSiteURL(*in.URL)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}
	if in.SiteKind != nil {
		site.SiteKind = normalizeOwnedSiteKind(*in.SiteKind, site.Name, site.URL)
	}
	if in.SiteRole != nil {
		role := normalizeOwnedSiteRole(*in.SiteRole)
		if role == "" || (site.SiteRole != "" && role != site.SiteRole) {
			fail(c, http.StatusConflict, fmt.Errorf("站点用途不能直接切换，请分别添加主站与号池"))
			return
		}
		site.SiteRole = role
	}
	if in.ExpectedStatus != nil {
		site.ExpectedStatus = *in.ExpectedStatus
	}
	if site.ExpectedStatus == 0 {
		site.ExpectedStatus = http.StatusOK
	}
	if in.Enabled != nil {
		site.Enabled = *in.Enabled
	}
	if in.SortOrder != nil {
		site.SortOrder = *in.SortOrder
	}
	if in.CollectorURL != nil {
		raw := strings.TrimSpace(*in.CollectorURL)
		if raw == "" {
			site.CollectorURL = ""
		} else {
			site.CollectorURL, err = normalizeCollectorURL(raw)
			if err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
		}
	}
	if in.GatewayBindings != nil {
		site.GatewayBindings = *in.GatewayBindings
	}
	if in.BillingURLs != nil {
		site.BillingURLs = normalizeOwnedSiteBillingURLs(*in.BillingURLs)
	}
	clearAPI := in.ClearCollectorAPI != nil && *in.ClearCollectorAPI
	clearDB := in.ClearCollectorDB != nil && *in.ClearCollectorDB
	if in.ClearCollectorSecret != nil && *in.ClearCollectorSecret {
		site.CollectorSecretCipher = ""
	} else if isNewAPIFamilyOwnedSiteKind(site.SiteKind) && (clearAPI || clearDB || (in.CollectorSecret != nil && strings.TrimSpace(*in.CollectorSecret) != "")) {
		if d.Cipher == nil {
			fail(c, http.StatusInternalServerError, fmt.Errorf("cipher is not configured"))
			return
		}
		existingSecret := ""
		if site.CollectorSecretCipher != "" {
			if decrypted, decErr := d.Cipher.Decrypt(site.CollectorSecretCipher); decErr == nil {
				existingSecret = decrypted
			}
		}
		incomingSecret := ""
		if in.CollectorSecret != nil {
			incomingSecret = strings.TrimSpace(*in.CollectorSecret)
		}
		mergedSecret := mergeNewAPISiteSecret(existingSecret, incomingSecret, clearAPI, clearDB)
		if mergedSecret == "" {
			site.CollectorSecretCipher = ""
		} else {
			site.CollectorSecretCipher, err = d.Cipher.Encrypt(mergedSecret)
			if err != nil {
				fail(c, http.StatusInternalServerError, err)
				return
			}
		}
	} else if in.CollectorSecret != nil && strings.TrimSpace(*in.CollectorSecret) != "" {
		if d.Cipher == nil {
			fail(c, http.StatusInternalServerError, fmt.Errorf("cipher is not configured"))
			return
		}
		site.CollectorSecretCipher, err = d.Cipher.Encrypt(strings.TrimSpace(*in.CollectorSecret))
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	if in.CollectorEnabled != nil {
		site.CollectorEnabled = *in.CollectorEnabled
	}
	if site.SiteKind == "" {
		site.SiteKind = normalizeOwnedSiteKind("", site.Name, site.URL)
	}
	if site.Name == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("name is required"))
		return
	}
	if err := validatePoolBindings(d, site); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.OwnedSites.Update(site); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	populateOwnedSiteCredentialMeta(d, site)
	c.JSON(http.StatusOK, gin.H{"data": site})
}

func deleteOwnedSite(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	instanceID := ownedInstanceID(id)
	if d != nil && d.DB != nil {
		var channelCount int64
		if err := d.DB.Model(&storage.Channel{}).Where("instance_id = ?", instanceID).Count(&channelCount).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if channelCount > 0 {
			fail(c, http.StatusConflict, fmt.Errorf("该实例下仍有 %d 个上游渠道，请先清理后再删除实例", channelCount))
			return
		}
	}
	if d != nil && d.OwnedSites != nil {
		sites, err := d.OwnedSites.List()
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		for _, site := range sites {
			if site.ID == id {
				continue
			}
			for _, b := range site.GatewayBindings {
				if strings.TrimSpace(b.InstanceID) == instanceID {
					fail(c, http.StatusConflict, fmt.Errorf("自有号池 %q 仍绑定了该实例，请先解除绑定后再删除", site.Name))
					return
				}
			}
		}
	}
	if err := d.OwnedSites.Delete(id); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true}})
}

func checkOwnedSite(c *gin.Context, d *Deps) {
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
	status, latency, checkErr := probeOwnedSite(c.Request.Context(), site.URL)
	now := time.Now()
	errText := ""
	if checkErr != nil {
		errText = checkErr.Error()
	} else if site.ExpectedStatus > 0 && status != nil && *status != site.ExpectedStatus {
		errText = fmt.Sprintf("status %d, expected %d", *status, site.ExpectedStatus)
	}
	if err := d.OwnedSites.UpdateCheck(site.ID, status, latency, now, errText); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	site.LastStatus = status
	site.LastLatencyMS = latency
	site.LastCheckedAt = &now
	site.LastError = errText
	populateOwnedSiteCredentialMeta(d, site)
	c.JSON(http.StatusOK, gin.H{"data": site})
}

func normalizeOwnedSiteURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("url is required")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid url")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("url scheme must be http or https")
	}
	return parsed.String(), nil
}

func normalizeCollectorURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "http://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid collector url")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("collector url scheme must be http or https")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return parsed.String(), nil
}

func normalizeOwnedSiteBillingURLs(raw string) string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';' || r == ' '
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value == "" {
			continue
		}
		if !strings.Contains(value, "://") {
			value = "http://" + value
		}
		parsed, err := url.Parse(value)
		if err != nil || parsed.Host == "" {
			continue
		}
		parsed.Path = strings.TrimRight(parsed.Path, "/")
		normalized := parsed.String()
		key := strings.ToLower(normalized)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, normalized)
	}
	return strings.Join(out, "\n")
}

func normalizeOwnedSiteRole(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "site":
		return "site"
	case "pool":
		return "pool"
	default:
		return ""
	}
}

func normalizeOwnedSiteKind(kind, name, rawURL string) string {
	value := strings.ToLower(strings.TrimSpace(kind))
	switch value {
	case "sub2api", "newapi", "oneapi", "veloera", "codex2api", "cpa", "claude_relay", "litellm", "gptload", "openai_pool", "custom":
		return value
	}
	text := strings.ToLower(name + " " + rawURL)
	switch {
	case strings.Contains(text, "codex2api") || strings.Contains(text, "codex2api-health"):
		return "codex2api"
	case strings.Contains(text, "cpa") || strings.Contains(text, "cli-proxy") || strings.Contains(text, "cliproxy"):
		return "cpa"
	case strings.Contains(text, "veloera"):
		return "veloera"
	case strings.Contains(text, "one-api") || strings.Contains(text, "oneapi") || strings.Contains(text, "one-hub") || strings.Contains(text, "done-hub"):
		return "oneapi"
	case strings.Contains(text, "claude-relay") || strings.Contains(text, "claude_relay") || strings.Contains(text, "crs"):
		return "claude_relay"
	case strings.Contains(text, "litellm"):
		return "litellm"
	case strings.Contains(text, "gpt-load") || strings.Contains(text, "gptload"):
		return "gptload"
	case strings.Contains(text, "chat2api") || strings.Contains(text, "voapi") || strings.Contains(text, "antigravity") || strings.Contains(text, "openai-pool") || strings.Contains(text, "openai_pool"):
		return "openai_pool"
	case strings.Contains(text, "newapi") || strings.Contains(text, "/api/status"):
		return "newapi"
	case strings.Contains(text, "sub2api") || strings.Contains(text, "studio-api"):
		return "sub2api"
	default:
		return "custom"
	}
}

func probeOwnedSite(ctx context.Context, rawURL string) (*int, *int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := sharedOutboundClient(10 * time.Second)
	start := time.Now()
	status, err := doOwnedSiteProbe(ctx, client, http.MethodHead, rawURL)
	if err != nil || (status != nil && (*status == http.StatusNotFound || *status == http.StatusMethodNotAllowed || *status == http.StatusNotImplemented)) {
		status, err = doOwnedSiteProbe(ctx, client, http.MethodGet, rawURL)
	}
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return status, &elapsed, err
	}
	return status, &elapsed, nil
}

func doOwnedSiteProbe(ctx context.Context, client *http.Client, method string, rawURL string) (*int, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OPS/1.0")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	status := res.StatusCode
	return &status, nil
}

func parseUintParam(c *gin.Context, name string) (uint, error) {
	raw := c.Param(name)
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return uint(n), nil
}

// RunScheduledOwnedSiteProbes 周期巡检已启用的自有站点可达性，保持实例列表状态新鲜。
func RunScheduledOwnedSiteProbes(ctx context.Context, d *Deps) error {
	if d == nil || d.OwnedSites == nil {
		return nil
	}
	sites, err := d.OwnedSites.List()
	if err != nil {
		return err
	}
	targets := make([]storage.OwnedSite, 0, len(sites))
	for _, s := range sites {
		if s.Enabled && strings.TrimSpace(s.URL) != "" {
			targets = append(targets, s)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, site := range targets {
		target := site
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()

			status, latency, checkErr := probeOwnedSite(ctx, target.URL)
			now := time.Now()
			errText := ""
			if checkErr != nil {
				errText = checkErr.Error()
			} else if target.ExpectedStatus > 0 && status != nil && *status != target.ExpectedStatus {
				errText = fmt.Sprintf("status %d, expected %d", *status, target.ExpectedStatus)
			}
			_ = d.OwnedSites.UpdateCheck(target.ID, status, latency, now, errText)
		}()
	}
	wg.Wait()
	return nil
}
