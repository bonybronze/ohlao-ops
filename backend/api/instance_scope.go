package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

// Resolve old records for reads only. An explicit role always wins, even when
// the host, protocol and display name are identical to another site's.
func ownedSiteIsPool(s *storage.OwnedSite) bool {
	switch normalizeOwnedSiteRole(s.SiteRole) {
	case "pool":
		return true
	case "site":
		return false
	}
	switch strings.ToLower(s.SiteKind) {
	case "codex2api", "cpa", "claude_relay", "litellm", "gptload", "openai_pool":
		return true
	}
	text := strings.ToLower(s.Name + " " + s.URL)
	for _, label := range []string{"副站", "主站", "实例"} {
		if strings.Contains(text, label) {
			return false
		}
	}
	for _, label := range []string{"号池", "pool", "codex2api", "cpa", "cli-proxy", "cliproxy", "claude-relay", "litellm", "gpt-load", "gptload", "chat2api", "voapi"} {
		if strings.Contains(text, label) {
			return true
		}
	}
	return false
}
func activeNewAPISite(s *storage.OwnedSite) bool {
	return s != nil && s.Enabled && !ownedSiteIsPool(s) && isNewAPIFamilyOwnedSiteKind(s.SiteKind)
}
func ownedInstanceID(id uint) string { return "site:" + strconv.FormatUint(uint64(id), 10) }

// Explicit request context, not a process-wide selected site. Older clients
// without a target may use legacy Sub2API operations only in single-site mode.
func allowSub2Target(c *gin.Context, d *Deps) bool {
	target := c.GetHeader("X-OPS-Instance")
	if target == "main" && effectiveSub2APIDSN() != "" {
		return true
	}
	if target == "" || target == "main" {
		if d == nil || d.OwnedSites == nil {
			return true
		}
		sites, err := d.OwnedSites.List()
		if err == nil {
			required := false
			for i := range sites {
				if activeNewAPISite(&sites[i]) {
					required = true
					break
				}
			}
			if !required {
				return true
			}
		}
	}
	fail(c, http.StatusConflict, errors.New("此操作仅支持 Sub2API 主站，请切换到目标主站后重试"))
	return false
}
func guardInstanceWrites(d *Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead || c.Request.Method == http.MethodOptions {
			return
		}
		path := c.FullPath()
		for _, part := range []string{"/ohlao/scheduler/", "/ohlao/auto-pricing/", "/ohlao/groups/", "/ohlao/autopilot/", "/ohlao/key-hub/keys/", "/ohlao/key-hub/sync-models", "/ohlao/upstream-models/pricing-sync/", "/ohlao/security/", "/ohlao/daily-accounting", "/ohlao/business-", "/ohlao/channel-profit-reconciliations"} {
			if strings.Contains(path, part) || strings.HasSuffix(path, "/ohlao/groups") {
				if !allowSub2Target(c, d) {
					c.Abort()
				}
				return
			}
		}
	}
}
