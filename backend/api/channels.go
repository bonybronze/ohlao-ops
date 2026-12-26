package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/controlplane"
	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func registerChannels(g *gin.RouterGroup, d *Deps) {
	gp := g.Group("/channels")
	gp.GET("", func(c *gin.Context) { listChannels(c, d) })
	gp.GET("/rates", func(c *gin.Context) {
		list, err := d.Rates.ForInstance(requestOwner(c)).List()
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": list})
	})
	gp.POST("", func(c *gin.Context) { createChannel(c, d) })
	gp.POST("/sync-all", func(c *gin.Context) { syncAllChannels(c, d) })
	gp.POST("/check-duplicate-wallet", func(c *gin.Context) { checkDuplicateChannelWallet(c, d) })
	gp.POST("/test-connection", func(c *gin.Context) { testChannelConnection(c, d) })
	gp.POST("/test-login", func(c *gin.Context) { testUnsavedLogin(c, d) })
	gp.GET("/:id", func(c *gin.Context) { getChannel(c, d) })
	gp.PUT("/:id", func(c *gin.Context) { updateChannel(c, d) })
	gp.DELETE("/:id", func(c *gin.Context) { deleteChannel(c, d) })
	gp.POST("/:id/clear-login-info", func(c *gin.Context) { clearChannelLoginInfo(c, d) })
	gp.POST("/:id/enable", func(c *gin.Context) { toggleChannel(c, d, true) })
	gp.POST("/:id/disable", func(c *gin.Context) { toggleChannel(c, d, false) })
	gp.POST("/:id/test-connection", func(c *gin.Context) { testSavedChannelConnection(c, d) })
	gp.POST("/:id/test-login", func(c *gin.Context) { testLogin(c, d) })
	gp.POST("/:id/refresh-balance", func(c *gin.Context) { refreshBalance(c, d) })
	gp.POST("/:id/refresh-rates", func(c *gin.Context) { refreshRates(c, d) })
	gp.POST("/:id/redeem", func(c *gin.Context) { redeemChannel(c, d) })
	gp.GET("/:id/recharge-info", func(c *gin.Context) { channelRechargeInfo(c, d) })
	gp.POST("/:id/recharge", func(c *gin.Context) { createChannelRecharge(c, d) })
	gp.GET("/:id/subscription-info", func(c *gin.Context) { channelSubscriptionInfo(c, d) })
	gp.POST("/:id/subscription", func(c *gin.Context) { createChannelSubscription(c, d) })
	gp.GET("/:id/subscription-usage", func(c *gin.Context) { channelSubscriptionUsage(c, d) })
	gp.GET("/:id/api-keys/groups", func(c *gin.Context) { listChannelAPIKeyGroups(c, d) })
	gp.GET("/:id/api-keys", func(c *gin.Context) { listChannelAPIKeys(c, d) })
	gp.POST("/:id/api-keys", func(c *gin.Context) { createChannelAPIKey(c, d) })
	gp.PUT("/:id/api-keys/:key_id", func(c *gin.Context) { updateChannelAPIKey(c, d) })
	gp.DELETE("/:id/api-keys/:key_id", func(c *gin.Context) { deleteChannelAPIKey(c, d) })
	gp.POST("/:id/api-keys/:key_id/reveal", func(c *gin.Context) { revealChannelAPIKey(c, d) })
	gp.GET("/:id/keys-workspace", func(c *gin.Context) { getChannelKeysWorkspace(c, d) })
	gp.GET("/:id/group-sync-policy", func(c *gin.Context) { channelGroupSyncPolicyHandler(c, d) })
	gp.PUT("/:id/group-sync-policy", func(c *gin.Context) { channelGroupSyncPolicyHandler(c, d) })
	gp.POST("/:id/group-sync-policy/preview", func(c *gin.Context) { channelGroupSyncRunHandler(c, d) })
	gp.POST("/:id/group-sync-policy/run", func(c *gin.Context) { channelGroupSyncRunHandler(c, d) })
	gp.POST("/:id/keys-workspace/sync-rates", func(c *gin.Context) { syncChannelKeyRates(c, d) })
	gp.POST("/:id/keys-workspace/provision", func(c *gin.Context) { provisionChannelKeyToSub2API(c, d) })
	gp.POST("/:id/keys-workspace/maintenance", func(c *gin.Context) { maintainChannelKeys(c, d) })
	gp.PUT("/:id/keys-workspace/newapi-link", func(c *gin.Context) { updateChannelKeyNewAPILink(c, d) })
	gp.POST("/:id/keys-workspace/newapi-push", func(c *gin.Context) { pushChannelKeyToNewAPI(c, d) })
	gp.PUT("/:id/keys-workspace/accounts/:account_id/groups", func(c *gin.Context) { updateChannelKeySub2APIAccountGroups(c, d) })
	gp.POST("/:id/api-keys/:key_id/sync-to-sub2api", func(c *gin.Context) { syncExistingChannelKeyToSub2API(c, d) })
	gp.POST("/:id/api-keys/:key_id/delete", func(c *gin.Context) { deleteChannelKeyWithSub2APISync(c, d) })
	gp.POST("/:id/sync", func(c *gin.Context) { syncChannel(c, d) })
	gp.GET("/:id/rates", func(c *gin.Context) { channelRates(c, d) })
	gp.GET("/:id/balance-history", func(c *gin.Context) { balanceHistory(c, d) })
	gp.GET("/:id/cost-history", func(c *gin.Context) { costHistory(c, d) })
}

type channelInput struct {
	AssignedKeyIDs         []int64                `json:"assigned_key_ids"`
	Name                   string                 `json:"name" binding:"required"`
	Type                   storage.ChannelType    `json:"type" binding:"required"`
	SiteURL                string                 `json:"site_url" binding:"required"`
	ExternalRechargeURL    string                 `json:"external_recharge_url"`
	UsageStatsPath         string                 `json:"usage_stats_path"`
	URLAliases             []string               `json:"url_aliases"`
	Username               string                 `json:"username"`
	SortOrder              int                    `json:"sort_order"`
	Password               string                 `json:"password"`
	CredentialMode         storage.CredentialMode `json:"credential_mode"`
	TokenCredential        string                 `json:"token_credential"` // JSON：token 模式时填写
	LoginExtraParams       string                 `json:"login_extra_params"`
	TurnstileEnabled       bool                   `json:"turnstile_enabled"`
	IgnoreAnnouncements    bool                   `json:"ignore_announcements"`
	SubscriptionEnabled    bool                   `json:"subscription_enabled"`
	ProxyEnabled           bool                   `json:"proxy_enabled"`
	CaptchaConfigID        *uint                  `json:"captcha_config_id"`
	BalanceThreshold       float64                `json:"balance_threshold"`
	RechargeMultiplier     *float64               `json:"recharge_multiplier"`
	RechargeMultiplierMode string                 `json:"recharge_multiplier_mode"`
	DiscountRate           *float64               `json:"discount_rate"`
	QuotaCNYRate           *float64               `json:"quota_cny_rate"`
	NonBeijingDayReset     bool                   `json:"non_beijing_day_reset"`
	MonitorEnabled         bool                   `json:"monitor_enabled"`
}

type channelUpdateInput struct {
	AssignedKeyIDs         *[]int64                `json:"assigned_key_ids"`
	Name                   *string                 `json:"name"`
	Type                   *storage.ChannelType    `json:"type"`
	SiteURL                *string                 `json:"site_url"`
	ExternalRechargeURL    *string                 `json:"external_recharge_url"`
	UsageStatsPath         *string                 `json:"usage_stats_path"`
	URLAliases             *[]string               `json:"url_aliases"`
	Username               *string                 `json:"username"`
	SortOrder              *int                    `json:"sort_order"`
	Password               *string                 `json:"password"`
	CredentialMode         *storage.CredentialMode `json:"credential_mode"`
	TokenCredential        *string                 `json:"token_credential"`
	LoginExtraParams       *string                 `json:"login_extra_params"`
	TurnstileEnabled       *bool                   `json:"turnstile_enabled"`
	IgnoreAnnouncements    *bool                   `json:"ignore_announcements"`
	SubscriptionEnabled    *bool                   `json:"subscription_enabled"`
	ProxyEnabled           *bool                   `json:"proxy_enabled"`
	CaptchaConfigID        *uint                   `json:"captcha_config_id"`
	BalanceThreshold       *float64                `json:"balance_threshold"`
	RechargeMultiplier     *float64                `json:"recharge_multiplier"`
	RechargeMultiplierMode *string                 `json:"recharge_multiplier_mode"`
	DiscountRate           *float64                `json:"discount_rate"`
	QuotaCNYRate           *float64                `json:"quota_cny_rate"`
	NonBeijingDayReset     *bool                   `json:"non_beijing_day_reset"`
	MonitorEnabled         *bool                   `json:"monitor_enabled"`
}

type channelLoginTestInput struct {
	ChannelID              uint                   `json:"channel_id"`
	Name                   string                 `json:"name"`
	Type                   storage.ChannelType    `json:"type"`
	SiteURL                string                 `json:"site_url"`
	Username               string                 `json:"username"`
	SortOrder              int                    `json:"sort_order"`
	Password               string                 `json:"password"`
	CredentialMode         storage.CredentialMode `json:"credential_mode"`
	TokenCredential        string                 `json:"token_credential"`
	LoginExtraParams       string                 `json:"login_extra_params"`
	TurnstileEnabled       bool                   `json:"turnstile_enabled"`
	IgnoreAnnouncements    bool                   `json:"ignore_announcements"`
	SubscriptionEnabled    bool                   `json:"subscription_enabled"`
	ProxyEnabled           bool                   `json:"proxy_enabled"`
	CaptchaConfigID        *uint                  `json:"captcha_config_id"`
	BalanceThreshold       float64                `json:"balance_threshold"`
	RechargeMultiplier     *float64               `json:"recharge_multiplier"`
	RechargeMultiplierMode string                 `json:"recharge_multiplier_mode"`
	DiscountRate           *float64               `json:"discount_rate"`
	QuotaCNYRate           *float64               `json:"quota_cny_rate"`
	NonBeijingDayReset     bool                   `json:"non_beijing_day_reset"`
	MonitorEnabled         bool                   `json:"monitor_enabled"`
}

type channelOutput struct {
	storage.Channel
	URLAliases              []string                  `json:"url_aliases"`
	UserID                  string                    `json:"user_id,omitempty"`
	TokenKind               string                    `json:"token_kind,omitempty"`
	BalanceDetail           *connector.BalanceDetail  `json:"balance_detail,omitempty"`
	DuplicateWalletWarnings []channelWalletDupWarning `json:"duplicate_wallet_warnings,omitempty"`
}

type channelRedeemInput struct {
	Code string `json:"code"`
}

type channelRechargeInput struct {
	Amount        float64 `json:"amount"`
	PaymentMethod string  `json:"payment_method"`
	IsMobile      bool    `json:"is_mobile"`
}

type channelSubscriptionInput struct {
	PlanID        string `json:"plan_id"`
	PaymentMethod string `json:"payment_method"`
	IsMobile      bool   `json:"is_mobile"`
}

type channelAPIKeyCreateInput = connector.APIKeyCreateRequest
type channelAPIKeyUpdateInput = connector.APIKeyUpdateRequest

func listChannels(c *gin.Context, d *Deps) {
	if c.Query("page") != "" || c.Query("page_size") != "" {
		page, pageSize, err := parseChannelPageQuery(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		list, total, err := d.Channels.ForInstance(requestOwner(c)).ListPage(page, pageSize)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		pages := 1
		if total > 0 && pageSize != -1 {
			pages = int((total + int64(pageSize) - 1) / int64(pageSize))
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{
			"items":     channelOutputs(d, list),
			"total":     total,
			"page":      page,
			"page_size": pageSize,
			"pages":     pages,
		}})
		return
	}

	list, err := d.Channels.ForInstance(requestOwner(c)).List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": channelOutputs(d, list)})
}

func createChannel(c *gin.Context, d *Deps) {
	var in channelInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	created, err := d.ChannelSvc.Create(channel.CreateInput{
		InstanceID:             requestOwner(c),
		Name:                   in.Name,
		Type:                   in.Type,
		SiteURL:                in.SiteURL,
		ExternalRechargeURL:    in.ExternalRechargeURL,
		UsageStatsPath:         in.UsageStatsPath,
		URLAliases:             in.URLAliases,
		AssignedKeyIDs:         in.AssignedKeyIDs,
		Username:               in.Username,
		SortOrder:              in.SortOrder,
		Password:               in.Password,
		CredentialMode:         in.CredentialMode,
		TokenCredential:        in.TokenCredential,
		LoginExtraParams:       in.LoginExtraParams,
		TurnstileEnabled:       in.TurnstileEnabled,
		IgnoreAnnouncements:    in.IgnoreAnnouncements,
		SubscriptionEnabled:    in.Type == storage.ChannelTypeSub2API && in.SubscriptionEnabled,
		ProxyEnabled:           in.ProxyEnabled,
		CaptchaConfigID:        in.CaptchaConfigID,
		BalanceThreshold:       in.BalanceThreshold,
		RechargeMultiplier:     in.RechargeMultiplier,
		RechargeMultiplierMode: in.RechargeMultiplierMode,
		DiscountRate:           in.DiscountRate,
		QuotaCNYRate:           in.QuotaCNYRate,
		NonBeijingDayReset:     in.NonBeijingDayReset,
		MonitorEnabled:         in.MonitorEnabled,
	})
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, channel.ErrInvalidInput):
			status = http.StatusBadRequest
		case errors.Is(err, channel.ErrDuplicateName):
			status = http.StatusConflict
		}
		fail(c, status, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, created.ID)
	c.JSON(http.StatusOK, gin.H{"data": channelOutputFor(d, *created)})
}

func channelOutputs(d *Deps, list []storage.Channel) []channelOutput {
	out := channelOutputsWithoutDup(d, list)
	attachDuplicateWalletWarnings(d, list, out)
	return out
}

func channelOutputsWithoutDup(d *Deps, list []storage.Channel) []channelOutput {
	out := make([]channelOutput, 0, len(list))
	if len(list) == 0 {
		return out
	}

	tokenUserIDs := make(map[uint]string, len(list))
	needSessionIDs := make([]uint, 0, len(list))
	seenNeed := make(map[uint]struct{}, len(list))
	for i := range list {
		ch := &list[i]
		if d == nil || ch.Type != storage.ChannelTypeNewAPI {
			continue
		}
		if uid := channelTokenUserID(d, ch); uid != "" {
			tokenUserIDs[ch.ID] = uid
			continue
		}
		if _, ok := seenNeed[ch.ID]; !ok {
			seenNeed[ch.ID] = struct{}{}
			needSessionIDs = append(needSessionIDs, ch.ID)
		}
	}

	var sessionUserIDs map[uint]string
	if d != nil && d.Sessions != nil && len(needSessionIDs) > 0 {
		if m, err := d.Sessions.FindUserIDsByChannelIDs(needSessionIDs); err == nil {
			sessionUserIDs = m
		}
	}

	for _, ch := range list {
		uid := tokenUserIDs[ch.ID]
		if uid == "" && sessionUserIDs != nil {
			uid = strings.TrimSpace(sessionUserIDs[ch.ID])
		}
		out = append(out, channelOutputWithUserID(d, ch, uid))
	}
	return out
}

func channelOutputFor(d *Deps, ch storage.Channel) channelOutput {
	return channelOutputWithUserID(d, ch, channelUserID(d, &ch))
}

func channelOutputWithUserID(d *Deps, ch storage.Channel, userID string) channelOutput {
	out := channelOutput{Channel: ch}
	out.URLAliases = storage.DecodeChannelURLAliases(ch.URLAliasesJSON)
	if out.URLAliases == nil {
		out.URLAliases = []string{}
	}
	out.UserID = userID
	if strings.TrimSpace(ch.LastBalanceDetail) != "" {
		var detail connector.BalanceDetail
		if json.Unmarshal([]byte(ch.LastBalanceDetail), &detail) == nil {
			out.BalanceDetail = &detail
		}
	}
	if d != nil && d.ChannelSvc != nil {
		if detector, ok := d.ChannelSvc.(interface{ DetectTokenKind(*storage.Channel) string }); ok {
			out.TokenKind = detector.DetectTokenKind(&ch)
		}
	}
	return out
}

func channelTokenUserID(d *Deps, ch *storage.Channel) string {
	if d == nil || ch == nil || ch.Type != storage.ChannelTypeNewAPI {
		return ""
	}
	if ch.CredentialMode == storage.CredentialModeToken && d.Cipher != nil && ch.PasswordCipher != "" {
		raw, err := d.Cipher.Decrypt(ch.PasswordCipher)
		if err == nil {
			var cred channel.NewAPITokenCredential
			if json.Unmarshal([]byte(raw), &cred) == nil {
				return strings.TrimSpace(cred.UserID)
			}
		}
	}
	return ""
}

func channelUserID(d *Deps, ch *storage.Channel) string {
	if d == nil || ch == nil || ch.Type != storage.ChannelTypeNewAPI {
		return ""
	}
	if userID := channelTokenUserID(d, ch); userID != "" {
		return userID
	}
	if d.Sessions != nil {
		session, err := d.Sessions.FindByChannel(ch.ID)
		if err == nil && session != nil {
			return strings.TrimSpace(session.UserID)
		}
	}
	return ""
}

func getChannel(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": channelOutputFor(d, *ch)})
}

func updateChannel(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var in channelUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.AssignedKeyIDs != nil {
		unlock := controlplane.Default().LockMutation("channels.update_assignment")
		defer unlock()
	}
	updated, err := d.ChannelSvc.Update(id, channel.UpdateInput{
		Name:                   in.Name,
		Type:                   in.Type,
		SiteURL:                in.SiteURL,
		ExternalRechargeURL:    in.ExternalRechargeURL,
		UsageStatsPath:         in.UsageStatsPath,
		URLAliases:             in.URLAliases,
		AssignedKeyIDs:         in.AssignedKeyIDs,
		Username:               in.Username,
		SortOrder:              in.SortOrder,
		Password:               in.Password,
		CredentialMode:         in.CredentialMode,
		TokenCredential:        in.TokenCredential,
		LoginExtraParams:       in.LoginExtraParams,
		TurnstileEnabled:       in.TurnstileEnabled,
		IgnoreAnnouncements:    in.IgnoreAnnouncements,
		SubscriptionEnabled:    in.SubscriptionEnabled,
		ProxyEnabled:           in.ProxyEnabled,
		CaptchaConfigID:        in.CaptchaConfigID,
		BalanceThreshold:       in.BalanceThreshold,
		RechargeMultiplier:     in.RechargeMultiplier,
		RechargeMultiplierMode: in.RechargeMultiplierMode,
		DiscountRate:           in.DiscountRate,
		QuotaCNYRate:           in.QuotaCNYRate,
		NonBeijingDayReset:     in.NonBeijingDayReset,
		MonitorEnabled:         in.MonitorEnabled,
	})
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, channel.ErrInvalidInput):
			status = http.StatusBadRequest
		case errors.Is(err, channel.ErrDuplicateName):
			status = http.StatusConflict
		}
		fail(c, status, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, updated.ID)
	c.JSON(http.StatusOK, gin.H{"data": channelOutputFor(d, *updated)})
}

func deleteChannel(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.ChannelSvc.Delete(id); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func clearChannelLoginInfo(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	updated, err := d.ChannelSvc.ClearLoginInfo(id)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": channelOutputFor(d, *updated)})
}

func toggleChannel(c *gin.Context, d *Deps, enabled bool) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	_, err = d.ChannelSvc.Update(id, channel.UpdateInput{MonitorEnabled: &enabled})
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, id)
	c.JSON(http.StatusOK, gin.H{"ok": true, "monitor_enabled": enabled})
}

type channelConnectionInput struct {
	SiteURL string `json:"site_url"`
}

type channelConnectionResult struct {
	OK        bool   `json:"ok"`
	Status    int    `json:"status,omitempty"`
	LatencyMS int64  `json:"latency_ms"`
	URL       string `json:"url"`
	Error     string `json:"error,omitempty"`
}

func testChannelConnection(c *gin.Context, d *Deps) {
	var in channelConnectionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	result, err := probeChannelConnection(c.Request.Context(), in.SiteURL)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func testSavedChannelConnection(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	result, err := probeChannelConnection(c.Request.Context(), ch.SiteURL)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func probeChannelConnection(ctx context.Context, rawURL string) (*channelConnectionResult, error) {
	siteURL, err := normalizeChannelProbeURL(rawURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client := sharedOutboundClient(12 * time.Second)
	start := time.Now()
	status, probeErr := doChannelConnectionProbe(ctx, client, http.MethodHead, siteURL)
	if probeErr != nil || status == http.StatusMethodNotAllowed {
		status, probeErr = doChannelConnectionProbe(ctx, client, http.MethodGet, siteURL)
	}
	elapsed := time.Since(start).Milliseconds()
	out := &channelConnectionResult{
		OK:        probeErr == nil && status > 0 && status < 500,
		Status:    status,
		LatencyMS: elapsed,
		URL:       siteURL,
	}
	if probeErr != nil {
		out.Error = probeErr.Error()
		out.OK = false
	}
	return out, nil
}

func normalizeChannelProbeURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("site_url is required")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid site_url")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("site_url scheme must be http or https")
	}
	return parsed.String(), nil
}

func doChannelConnectionProbe(ctx context.Context, client *http.Client, method string, rawURL string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "OPS/1.0")
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	return res.StatusCode, nil
}

func testLogin(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}

	obs := setupSSE(c)
	ctx := progress.WithObserver(c.Request.Context(), channelScopedObserver{
		base:        obs,
		channelID:   ch.ID,
		channelName: ch.Name,
		index:       1,
		total:       1,
	})

	if err := d.ChannelSvc.TestLogin(ctx, id); err != nil {
		progress.Fail(ctx, progress.StageError, err.Error())
		return
	}
	progress.OK(ctx, progress.StageDone, "登录测试成功")
}

func testUnsavedLogin(c *gin.Context, d *Deps) {
	var in channelLoginTestInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Type == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("type is required"))
		return
	}
	if strings.TrimSpace(in.SiteURL) == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("site_url is required"))
		return
	}

	obs := setupSSE(c)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "未保存渠道"
	}
	ctx := progress.WithObserver(c.Request.Context(), channelScopedObserver{
		base:        obs,
		channelName: name,
		index:       1,
		total:       1,
	})

	if err := d.ChannelSvc.TestLoginCandidate(ctx, channel.CreateInput{
		InstanceID:               requestOwner(c),
		ReuseCredentialChannelID: in.ChannelID,
		Name:                     in.Name,
		Type:                     in.Type,
		SiteURL:                  in.SiteURL,
		Username:                 in.Username,
		SortOrder:                in.SortOrder,
		Password:                 in.Password,
		CredentialMode:           in.CredentialMode,
		TokenCredential:          in.TokenCredential,
		LoginExtraParams:         in.LoginExtraParams,
		TurnstileEnabled:         in.TurnstileEnabled,
		IgnoreAnnouncements:      in.IgnoreAnnouncements,
		SubscriptionEnabled:      in.Type == storage.ChannelTypeSub2API && in.SubscriptionEnabled,
		ProxyEnabled:             in.ProxyEnabled,
		CaptchaConfigID:          in.CaptchaConfigID,
		BalanceThreshold:         in.BalanceThreshold,
		RechargeMultiplier:       in.RechargeMultiplier,
		RechargeMultiplierMode:   in.RechargeMultiplierMode,
		DiscountRate:             in.DiscountRate,
		QuotaCNYRate:             in.QuotaCNYRate,
		MonitorEnabled:           in.MonitorEnabled,
	}); err != nil {
		progress.Fail(ctx, progress.StageError, err.Error())
		return
	}
	progress.OK(ctx, progress.StageDone, "登录测试成功")
}

func refreshBalance(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if err := d.Monitor.RefreshBalance(c.Request.Context(), ch); err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, ch.ID)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func refreshRates(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if err := d.Monitor.RefreshRates(c.Request.Context(), ch); err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, ch.ID)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func redeemChannel(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}

	var in channelRedeemInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	res, err := d.ChannelSvc.RedeemCode(c.Request.Context(), id, in.Code)
	if err != nil {
		// Upstream error text may echo codes or credentials. Log only metadata.
		upstreamStatus := 0
		var statusErr *connector.HTTPStatusErr
		if errors.As(err, &statusErr) {
			upstreamStatus = statusErr.StatusCode
		}
		slog.Warn("channel redeem failed",
			"channel_id", ch.ID,
			"channel_name", ch.Name,
			"channel_type", ch.Type,
			"credential_mode", ch.CredentialMode,
			"upstream_status", upstreamStatus,
			"error_type", fmt.Sprintf("%T", err),
		)
		fail(c, http.StatusBadRequest, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, ch.ID)
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func channelRechargeInfo(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	info, err := d.ChannelSvc.GetRechargeInfo(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": info})
}

func createChannelRecharge(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var in channelRechargeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Amount <= 0 {
		fail(c, http.StatusBadRequest, fmt.Errorf("充值金额必须大于 0"))
		return
	}
	if in.PaymentMethod != "alipay" && in.PaymentMethod != "wxpay" {
		fail(c, http.StatusBadRequest, fmt.Errorf("仅支持 alipay 或 wxpay"))
		return
	}
	res, err := d.ChannelSvc.CreateRecharge(c.Request.Context(), id, connector.RechargeRequest{
		Amount:        in.Amount,
		PaymentMethod: in.PaymentMethod,
		IsMobile:      in.IsMobile,
	})
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func channelSubscriptionInfo(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	info, err := d.ChannelSvc.GetSubscriptionInfo(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": info})
}

func createChannelSubscription(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var in channelSubscriptionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.PlanID) == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("请选择订阅套餐"))
		return
	}
	if strings.TrimSpace(in.PaymentMethod) == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("请选择支付方式"))
		return
	}
	res, err := d.ChannelSvc.CreateSubscription(c.Request.Context(), id, connector.SubscriptionRequest{
		PlanID:        in.PlanID,
		PaymentMethod: in.PaymentMethod,
		IsMobile:      in.IsMobile,
	})
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func channelSubscriptionUsage(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	info, err := d.ChannelSvc.GetSubscriptionUsage(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": info})
}

func listChannelAPIKeys(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	page, pageSize, err := parsePageQuery(c)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	res, err := d.ChannelSvc.ListAPIKeys(c.Request.Context(), id, connector.APIKeyQuery{
		Page:     page,
		PageSize: pageSize,
		Search:   c.Query("search"),
		Status:   c.Query("status"),
		GroupID:  c.Query("group_id"),
	})
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func listChannelAPIKeyGroups(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	res, err := d.ChannelSvc.ListAPIKeyGroups(c.Request.Context(), id)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func createChannelAPIKey(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	var in channelAPIKeyCreateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		fail(c, http.StatusBadRequest, fmt.Errorf("密钥名称不能为空"))
		return
	}
	defer invalidateChannelAPIKeysCache(id)
	res, err := d.ChannelSvc.CreateAPIKey(c.Request.Context(), id, connector.APIKeyCreateRequest(in))
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if res == nil || res.ID <= 0 || !isPlaintextAPIKey(res.Key) {
		existingID := int64(0)
		if res != nil {
			existingID = res.ID
		}
		if resolved, rErr := resolveNewUpstreamKeyAfterCreate(c.Request.Context(), d, id, in.Name, in.Group, in.GroupID, existingID); rErr == nil && resolved != nil {
			res = resolved
		}
		if res != nil && res.ID > 0 && !isPlaintextAPIKey(res.Key) {
			if revealed, revealErr := d.ChannelSvc.RevealAPIKey(c.Request.Context(), id, res.ID); revealErr == nil && isPlaintextAPIKey(revealed) {
				res.Key = strings.TrimSpace(revealed)
			}
		}
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, id)
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func updateChannelAPIKey(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	keyID, err := int64Param(c, "key_id")
	if err != nil || keyID <= 0 {
		fail(c, http.StatusBadRequest, fmt.Errorf("密钥 ID 无效"))
		return
	}
	var in channelAPIKeyUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	defer invalidateChannelAPIKeysCache(id)
	res, err := d.ChannelSvc.UpdateAPIKey(c.Request.Context(), id, keyID, connector.APIKeyUpdateRequest(in))
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, id)
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func deleteChannelAPIKey(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	keyID, err := int64Param(c, "key_id")
	if err != nil || keyID <= 0 {
		fail(c, http.StatusBadRequest, fmt.Errorf("密钥 ID 无效"))
		return
	}
	defer invalidateChannelAPIKeysCache(id)
	defer deleteOHLaoRevealedAPIKeyEntry(id, keyID)
	if err := d.ChannelSvc.DeleteAPIKey(c.Request.Context(), id, keyID); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func revealChannelAPIKey(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	keyID, err := int64Param(c, "key_id")
	if err != nil || keyID <= 0 {
		fail(c, http.StatusBadRequest, fmt.Errorf("密钥 ID 无效"))
		return
	}
	key, err := d.ChannelSvc.RevealAPIKey(c.Request.Context(), id, keyID)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"key": key}})
}

func channelRates(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	list, err := d.Rates.ListByChannel(id)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

func balanceHistory(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	list, err := d.Rates.BalanceHistory(id, limit)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

func costHistory(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	list, err := d.Rates.CostHistory(id, limit)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

func uintParam(c *gin.Context, name string) (uint, error) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	return uint(id), err
}

func int64Param(c *gin.Context, name string) (int64, error) {
	return strconv.ParseInt(c.Param(name), 10, 64)
}

func parsePageQuery(c *gin.Context) (int, int, error) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		return 0, 0, fmt.Errorf("page 必须是正整数")
	}
	pageSize, err := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil || pageSize < 1 {
		return 0, 0, fmt.Errorf("page_size 必须是正整数")
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize, nil
}

func parseChannelPageQuery(c *gin.Context) (int, int, error) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		return 0, 0, fmt.Errorf("page 必须是正整数")
	}
	pageSize, err := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil || pageSize == 0 || pageSize < -1 {
		return 0, 0, fmt.Errorf("page_size 必须是正整数或 -1")
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize, nil
}

// setupSSE 给 ResponseWriter 设上 text/event-stream 头，返回一个就绪的 sseObserver。
// 调用方接下来一般是：
//
//	obs := setupSSE(c)
//	ctx := progress.WithObserver(c.Request.Context(), obs)
//	// ... 业务逻辑里的 progress.Start / OK / Fail 会被实时 stream 出去 ...
//	obs.Emit(progress.Event{Stage: progress.StageDone, Message: "完成"})
func setupSSE(c *gin.Context) *sseObserver {
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache, no-transform")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no") // disable nginx-style proxy buffering
	c.Writer.WriteHeader(http.StatusOK)

	obs := &sseObserver{w: c.Writer}
	if flusher, ok := c.Writer.(http.Flusher); ok {
		obs.flush = flusher.Flush
	}
	return obs
}

// sseObserver 把 progress.Event 序列化成 SSE 格式写入 ResponseWriter。
// 因为 gin 的 Handler 在一个 goroutine 中跑，而 emit 可能从下游同步 / 异步发起，
// 这里加锁保证 writer 串行写。
type sseObserver struct {
	mu     sync.Mutex
	w      io.Writer
	flush  func()
	closed bool
}

func (o *sseObserver) Emit(ev progress.Event) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}
	// SSE: "data: <json>\n\n"
	if _, err := io.WriteString(o.w, "data: "); err != nil {
		o.closed = true
		return
	}
	if _, err := o.w.Write(payload); err != nil {
		o.closed = true
		return
	}
	if _, err := io.WriteString(o.w, "\n\n"); err != nil {
		o.closed = true
		return
	}
	if o.flush != nil {
		o.flush()
	}
}

type channelScopedObserver struct {
	base        progress.Observer
	channelID   uint
	channelName string
	index       int
	total       int
}

func (o channelScopedObserver) Emit(ev progress.Event) {
	ev.ChannelID = o.channelID
	ev.ChannelName = o.channelName
	ev.Index = o.index
	ev.Total = o.total
	o.base.Emit(ev)
}

// syncChannel 通过 SSE 把整个同步过程的子步骤实时推给前端。
//
//	GET / POST /api/channels/:id/sync
//	响应 Content-Type: text/event-stream，每条事件形如
//	  data: {"stage":"login","message":"登录上游…","time":"..."}
//
// 前端用 fetch + ReadableStream 读取，按 "\n\n" 切片解析。
func syncAPICompatChannel(ctx context.Context, d *Deps, ch *storage.Channel) error {
	balErr := d.Monitor.RefreshBalance(ctx, ch)
	progress.Start(ctx, progress.StageRates, "同步通用协议模型目录…")
	res, plazaErr := RunOHLaoModelPlazaSync(ctx, d, map[uint]bool{ch.ID: true})
	if plazaErr == nil && (res == nil || res.OK != 1) {
		plazaErr = errors.New("模型目录同步未成功，请检查 API Key、协议类型与站点地址")
	}
	if balErr == nil || plazaErr == nil {
		invalidateChannelRelatedCaches(ctx, d, ch.ID)
	}
	if balErr != nil || plazaErr != nil {
		return errors.New(joinErrorMessages(balErr, plazaErr))
	}
	if res != nil {
		progress.OK(ctx, progress.StageDone, fmt.Sprintf("同步完成（已同步 %d 个模型）", res.Saved))
	} else {
		progress.OK(ctx, progress.StageDone, "同步完成")
	}
	return nil
}

func syncChannel(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Channels.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}

	obs := setupSSE(c)
	ctx := progress.WithObserver(c.Request.Context(), channelScopedObserver{
		base:        obs,
		channelID:   ch.ID,
		channelName: ch.Name,
		index:       1,
		total:       1,
	})

	if ch.Type == storage.ChannelTypeAPICompat {
		if err := syncAPICompatChannel(ctx, d, ch); err != nil {
			progress.Fail(ctx, progress.StageError, err.Error())
		}
		return
	}

	// 串行执行：先余额，再订阅告警，再倍率。任一步失败仍尝试下一个，但用 done 表示整体状态。
	balErr := d.Monitor.RefreshBalance(ctx, ch)
	var subErr error
	if balErr == nil {
		subErr = d.Monitor.CheckSubscriptionUsageAlerts(ctx, ch)
	}
	rateErr := d.Monitor.RefreshRates(ctx, ch)
	if balErr == nil || rateErr == nil {
		invalidateChannelRelatedCaches(c.Request.Context(), d, ch.ID)
	}

	switch {
	case balErr != nil || subErr != nil || rateErr != nil:
		progress.Fail(ctx, progress.StageError, joinErrorMessages(balErr, subErr, rateErr))
	default:
		progress.OK(ctx, progress.StageDone, "同步完成")
	}
}

func syncAllChannels(c *gin.Context, d *Deps) {
	if !d.channelSyncMu.TryLock() {
		fail(c, http.StatusConflict, fmt.Errorf("a channel sync is already running; check collection records before retrying"))
		return
	}
	defer d.channelSyncMu.Unlock()
	list, err := d.Channels.ForInstance(requestOwner(c)).ListMonitorEnabled()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	obs := setupSSE(c)
	baseCtx := c.Request.Context()
	total := len(list)
	var successCount, failedCount atomic.Int32

	if total == 0 {
		obs.Emit(progress.Event{
			Stage:   progress.StageDone,
			Message: "批量同步完成：成功 0，失败 0",
			Time:    time.Now(),
		})
		return
	}

	indexes := make(map[uint]int, total)
	for i, ch := range list {
		indexes[ch.ID] = i + 1
	}
	work := func(ch storage.Channel) {
		scoped := channelScopedObserver{
			base:        obs,
			channelID:   ch.ID,
			channelName: ch.Name,
			index:       indexes[ch.ID],
			total:       total,
		}
		ctx := progress.WithObserver(baseCtx, scoped)

		if ch.Type == storage.ChannelTypeAPICompat {
			if err := syncAPICompatChannel(ctx, d, &ch); err != nil {
				failedCount.Add(1)
				scoped.Emit(progress.Event{
					Stage:   progress.StageError,
					Message: fmt.Sprintf("同步失败：%v", err),
					Time:    time.Now(),
				})
				return
			}
			successCount.Add(1)
			return
		}

		if err := d.Monitor.RefreshBalance(ctx, &ch); err != nil {
			failedCount.Add(1)
			scoped.Emit(progress.Event{
				Stage:   progress.StageError,
				Message: fmt.Sprintf("同步失败：%v", err),
				Time:    time.Now(),
			})
			return
		}
		if err := d.Monitor.CheckSubscriptionUsageAlerts(ctx, &ch); err != nil {
			failedCount.Add(1)
			scoped.Emit(progress.Event{
				Stage:   progress.StageError,
				Message: fmt.Sprintf("订阅检查失败：%v", err),
				Time:    time.Now(),
			})
			return
		}

		successCount.Add(1)
		scoped.Emit(progress.Event{
			Stage:   progress.StageDone,
			Message: "同步完成",
			Time:    time.Now(),
		})
	}

	runChannelBatch(baseCtx, d, list, work)
	if baseCtx.Err() != nil {
		return
	}
	if successCount.Load() > 0 {
		invalidateChannelRelatedCaches(baseCtx, d, 0)
	}
	summary := fmt.Sprintf("批量同步完成：成功 %d，失败 %d", successCount.Load(), failedCount.Load())
	stage := progress.StageDone
	if failedCount.Load() > 0 {
		stage = progress.StageError
	}
	obs.Emit(progress.Event{
		Stage:   stage,
		Message: summary,
		Time:    time.Now(),
	})
}

func joinErrorMessages(errs ...error) string {
	parts := make([]string, 0, len(errs))
	for _, err := range errs {
		if err != nil {
			parts = append(parts, err.Error())
		}
	}
	return strings.Join(parts, " | ")
}
