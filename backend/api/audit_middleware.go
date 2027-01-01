package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ohlao/ohlao-ops/backend/auth"
	"github.com/ohlao/ohlao-ops/backend/storage"
)

func registerAuditLogs(g *gin.RouterGroup, d *Deps) {
	g.GET("/security/audit-logs", func(c *gin.Context) { listOperationAuditLogs(c, d) })
}

func listOperationAuditLogs(c *gin.Context, d *Deps) {
	store := d.adminSec()
	if store == nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": []storage.OperationAuditLog{}, "total": 0, "page": 1, "page_size": 30, "pages": 1}})
		return
	}
	page, _ := strconv.Atoi(strings.TrimSpace(c.Query("page")))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(strings.TrimSpace(c.Query("page_size")))
	if pageSize <= 0 {
		pageSize = 30
	}
	if pageSize > 200 {
		pageSize = 200
	}
	items, total, err := store.ListAuditLogs(storage.AuditLogFilter{
		Page:     page,
		PageSize: pageSize,
		Actor:    c.Query("actor"),
		Action:   c.Query("action"),
		Status:   c.Query("status"),
		Query:    c.Query("q"),
	})
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	pages := int((total + int64(pageSize) - 1) / int64(pageSize))
	if pages < 1 {
		pages = 1
	}
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"items":     items,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
			"pages":     pages,
		},
	})
}

// operationAuditMiddleware records all state-changing OPS API operations as well
// as high-sensitivity reads (API key reveal, backup export) without logging any
// request bodies, query strings, tokens, or secrets.
func operationAuditMiddleware(d *Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		rawPath := normalizeAuditPath(c.Request.URL.Path)
		method := strings.ToUpper(c.Request.Method)

		// Login is audited explicitly inside login() with accurate actor/TOTP context.
		if rawPath == "/api/auth/login" || !shouldAuditRequest(method, rawPath) {
			c.Next()
			return
		}

		start := time.Now()
		c.Next()

		store := d.adminSec()
		if store == nil {
			return
		}
		actor, _ := c.Get("authSubject")
		role, _ := c.Get("authRole")
		actorStr := strings.TrimSpace(anyToString(actor))
		if actorStr == "" {
			if d != nil && d.Runtime != nil && d.Runtime.CurrentAuth() == nil {
				actorStr = "anonymous"
			} else {
				actorStr = "unknown"
			}
		}
		roleStr := strings.TrimSpace(anyToString(role))
		if roleStr == "" {
			roleStr = auth.RoleAdmin
		}

		status := c.Writer.Status()
		action, resType, resID, summary := classifyAuditEvent(method, rawPath)
		_ = store.RecordAuditLog(&storage.OperationAuditLog{
			CreatedAt:    time.Now().UTC(),
			Actor:        actorStr,
			ActorRole:    roleStr,
			Action:       action,
			Method:       method,
			Path:         rawPath,
			ResourceType: resType,
			ResourceID:   resID,
			StatusCode:   status,
			Success:      status >= 200 && status < 400,
			ClientIP:     c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			DurationMs:   time.Since(start).Milliseconds(),
			Summary:      summary,
		})
	}
}

func recordAuthAudit(d *Deps, c *gin.Context, actor, role, action string, status int, summary string) {
	store := d.adminSec()
	if store == nil {
		return
	}
	if strings.TrimSpace(actor) == "" {
		actor = "unknown"
	}
	if strings.TrimSpace(role) == "" {
		role = auth.RoleAdmin
	}
	_ = store.RecordAuditLog(&storage.OperationAuditLog{
		CreatedAt:    time.Now().UTC(),
		Actor:        actor,
		ActorRole:    role,
		Action:       action,
		Method:       strings.ToUpper(c.Request.Method),
		Path:         normalizeAuditPath(c.Request.URL.Path),
		ResourceType: "auth",
		StatusCode:   status,
		Success:      status >= 200 && status < 400,
		ClientIP:     c.ClientIP(),
		UserAgent:    c.Request.UserAgent(),
		Summary:      summary,
	})
}

func normalizeAuditPath(path string) string {
	if strings.HasPrefix(path, "/monitor/api/") {
		return "/api/" + strings.TrimPrefix(path, "/monitor/api/")
	}
	return path
}

func shouldAuditRequest(method, path string) bool {
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete {
		return true
	}
	if method == http.MethodGet {
		if strings.Contains(path, "/backup/export") || strings.Contains(path, "/backup/download") || strings.HasSuffix(path, "/reveal") {
			return true
		}
	}
	return false
}

func classifyAuditEvent(method, path string) (action, resType, resID, summary string) {
	trimmed := strings.TrimPrefix(path, "/api/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) > 1 {
		for _, p := range parts[1:] {
			if _, err := strconv.ParseInt(p, 10, 64); err == nil {
				resID = p
				break
			}
		}
	}

	switch {
	case strings.HasPrefix(trimmed, "auth/totp/enable"):
		return "auth.totp.enable", "auth", "", "启用管理员 TOTP 双因素认证"
	case strings.HasPrefix(trimmed, "auth/totp/disable"):
		return "auth.totp.disable", "auth", "", "停用管理员 TOTP 双因素认证"
	case strings.HasPrefix(trimmed, "auth/totp/regenerate-recovery"):
		return "auth.totp.rotate_recovery", "auth", "", "重置 TOTP 恢复码"
	case strings.HasPrefix(trimmed, "auth/totp/setup"):
		return "auth.totp.setup", "auth", "", "生成 TOTP 绑定密钥"
	case strings.HasPrefix(trimmed, "auth/logout"):
		return "auth.logout", "auth", "", "退出登录"
	case strings.Contains(trimmed, "/api-keys") && strings.HasSuffix(trimmed, "/reveal"):
		return "key.reveal", "api_key", resID, "查看上游完整 API 密钥"
	case strings.Contains(trimmed, "/api-keys") || strings.Contains(trimmed, "/keys-workspace"):
		return "key." + verbFromMethod(method), "api_key", resID, "上游密钥管理变更"
	case strings.Contains(trimmed, "/recharge"):
		return "channel.recharge", "channel", resID, "触发上游渠道充值操作"
	case strings.Contains(trimmed, "/redeem"):
		return "channel.redeem", "channel", resID, "执行上游渠道卡密兑换"
	case strings.HasPrefix(trimmed, "channels"):
		return "channel." + verbFromMethod(method), "channel", resID, "上游渠道配置或同步操作"
	case strings.HasPrefix(trimmed, "settings/backup") || strings.Contains(trimmed, "/backup"):
		return "backup." + verbFromMethod(method), "backup", resID, "数据备份导出或恢复操作"
	case strings.HasPrefix(trimmed, "settings"):
		return "settings." + verbFromMethod(method), "settings", resID, "修改或应用系统配置"
	case strings.HasPrefix(trimmed, "notifications"):
		return "notification." + verbFromMethod(method), "notification", resID, "通知通道变更或测试"
	case strings.HasPrefix(trimmed, "owned-sites"):
		return "owned_site." + verbFromMethod(method), "owned_site", resID, "主站或自有号池配置变更"
	case strings.HasPrefix(trimmed, "proxy-pools"):
		return "proxy_pool." + verbFromMethod(method), "proxy_pool", resID, "代理池或出口配置变更"
	case strings.HasPrefix(trimmed, "ohlao/autopilot"):
		return "autopilot." + verbFromMethod(method), "autopilot", resID, "智能调控策略或待办执行"
	case strings.HasPrefix(trimmed, "ohlao/scheduler") || strings.HasPrefix(trimmed, "ohlao/groups"):
		return "scheduler." + verbFromMethod(method), "scheduler", resID, "分组或调度账号变更"
	case strings.HasPrefix(trimmed, "ohlao/model-plaza") || strings.HasPrefix(trimmed, "ohlao/auto-pricing"):
		return "pricing." + verbFromMethod(method), "pricing", resID, "模型基准价或调价策略变更"
	case strings.HasPrefix(trimmed, "ohlao/security"):
		return "security." + verbFromMethod(method), "security", resID, "安全策略或巡检操作"
	case strings.HasPrefix(trimmed, "ohlao/daily-accounting") || strings.HasPrefix(trimmed, "ohlao/business"):
		return "ledger." + verbFromMethod(method), "ledger", resID, "财务核账或外购成本变更"
	default:
		first := "system"
		if len(parts) > 0 && parts[0] != "" {
			first = parts[0]
		}
		return first + "." + verbFromMethod(method), first, resID, method + " " + path
	}
}

func verbFromMethod(method string) string {
	switch method {
	case http.MethodPost:
		return "create"
	case http.MethodPut, http.MethodPatch:
		return "update"
	case http.MethodDelete:
		return "delete"
	case http.MethodGet:
		return "export"
	default:
		return strings.ToLower(method)
	}
}

func anyToString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
