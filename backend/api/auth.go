package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ohlao/ohlao-ops/backend/auth"
	"github.com/ohlao/ohlao-ops/backend/storage"
)

func registerAuth(g *gin.RouterGroup, d *Deps) {
	g.POST("/auth/login", func(c *gin.Context) { login(c, d) })
	g.GET("/auth/me", func(c *gin.Context) { whoami(c, d) })
	g.POST("/auth/logout", func(c *gin.Context) {
		// 无状态 token，客户端丢弃即可；这个接口仅作语义存在。
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	g.GET("/auth/totp/status", func(c *gin.Context) { getTOTPStatus(c, d) })
	g.POST("/auth/totp/setup", func(c *gin.Context) { setupTOTP(c, d) })
	g.POST("/auth/totp/enable", func(c *gin.Context) { enableTOTP(c, d) })
	g.POST("/auth/totp/disable", func(c *gin.Context) { disableTOTP(c, d) })
	g.POST("/auth/totp/regenerate-recovery", func(c *gin.Context) { regenerateTOTPRecovery(c, d) })
}

type loginInput struct {
	Username     string `json:"username" binding:"required"`
	Password     string `json:"password" binding:"required"`
	RememberMe   bool   `json:"remember_me"`
	TOTPCode     string `json:"totp_code"`
	RecoveryCode string `json:"recovery_code"`
}

func login(c *gin.Context, d *Deps) {
	// 鉴权关闭：任何登录请求都直接成功；前端在 /auth/me 已经知道无需登录。
	authSvc := d.Runtime.CurrentAuth()
	if authSvc == nil {
		c.JSON(http.StatusOK, gin.H{
			"data": gin.H{
				"auth_disabled": true,
				"username":      "anonymous",
				"role":          auth.RoleAdmin,
				"totp_enabled":  false,
			},
		})
		return
	}
	var in loginInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	clientIP := c.ClientIP()
	limiter := d.loginLimiter()
	if allowed, retryAfter := limiter.Allow(clientIP); !allowed {
		seconds := int(math.Ceil(retryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		c.Header("Retry-After", fmt.Sprintf("%d", seconds))
		c.JSON(http.StatusTooManyRequests, gin.H{"error": fmt.Sprintf("登录失败次数过多，请在 %d 秒后重试", seconds)})
		return
	}

	sub, role, ok := authSvc.AuthenticateCredentials(in.Username, in.Password)
	if !ok {
		limiter.RecordFailure(clientIP)
		recordAuthAudit(d, c, strings.TrimSpace(in.Username), "", "auth.login_failed", http.StatusUnauthorized, "登录失败：用户名或密码错误")
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid username or password"})
		return
	}

	totpEnabled := false
	usedRecovery := false
	if role == auth.RoleAdmin {
		state, err := loadTOTPState(d)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		if state != nil && state.Enabled && state.SecretCipher != "" {
			totpEnabled = true
			if strings.TrimSpace(in.TOTPCode) == "" && strings.TrimSpace(in.RecoveryCode) == "" {
				c.JSON(http.StatusOK, gin.H{
					"data": gin.H{
						"requires_totp": true,
						"username":      sub,
						"role":          role,
					},
				})
				return
			}
			verified, recovered, verifyErr := verifyAdminSecondFactor(d, state, in.TOTPCode, in.RecoveryCode)
			if verifyErr != nil {
				fail(c, http.StatusInternalServerError, verifyErr)
				return
			}
			if !verified {
				limiter.RecordFailure(clientIP)
				recordAuthAudit(d, c, sub, role, "auth.login_failed", http.StatusUnauthorized, "登录失败：TOTP 验证码或恢复码无效")
				c.JSON(http.StatusUnauthorized, gin.H{"error": "双因素验证码或恢复码无效"})
				return
			}
			usedRecovery = recovered
		}
	}

	token, exp, err := authSvc.IssueToken(sub, role, in.RememberMe)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	limiter.Reset(clientIP)
	summary := "登录成功"
	if role == auth.RoleViewer {
		summary = "只读观察员登录成功"
	} else if usedRecovery {
		summary = "管理员通过 TOTP 恢复码登录成功"
	} else if totpEnabled {
		summary = "管理员通过 TOTP 2FA 登录成功"
	}
	recordAuthAudit(d, c, sub, role, "auth.login", http.StatusOK, summary)
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"token":         token,
			"expires_at":    exp.Unix(),
			"username":      sub,
			"role":          role,
			"totp_enabled":  totpEnabled,
			"used_recovery": usedRecovery,
		},
	})
}

// whoami 既是"前端启动探测"接口也是"已登录信息"接口。
func whoami(c *gin.Context, d *Deps) {
	authSvc := d.Runtime.CurrentAuth()
	if authSvc == nil {
		c.JSON(http.StatusOK, gin.H{
			"data": gin.H{
				"auth_disabled":     true,
				"username":          "anonymous",
				"role":              auth.RoleAdmin,
				"totp_enabled":      false,
				"viewer_configured": false,
			},
		})
		return
	}
	sub, _ := c.Get("authSubject")
	roleVal, _ := c.Get("authRole")
	role := anyToString(roleVal)
	if role == "" {
		role = auth.RoleAdmin
	}
	totpEnabled := false
	if state, err := loadTOTPState(d); err == nil && state != nil {
		totpEnabled = state.Enabled && state.SecretCipher != ""
	}
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"username":          sub,
			"role":              role,
			"totp_enabled":      totpEnabled,
			"viewer_configured": authSvc.ViewerConfigured(),
			"viewer_username":   authSvc.ViewerUsername(),
		},
	})
}

func requireAdminForTOTP(c *gin.Context, d *Deps) (*auth.Service, bool) {
	if d == nil || d.Runtime == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("runtime auth unavailable"))
		return nil, false
	}
	authSvc := d.Runtime.CurrentAuth()
	if authSvc == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "当前已关闭内置登录鉴权，开启 AUTH_ENABLED 后才可配置双因素认证"})
		return nil, false
	}
	if roleVal, exists := c.Get("authRole"); exists && anyToString(roleVal) != auth.RoleAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "仅管理员可管理双因素认证"})
		return nil, false
	}
	if d.Cipher == nil || d.adminSec() == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("security store or cipher unavailable"))
		return nil, false
	}
	return authSvc, true
}

func loadTOTPState(d *Deps) (*storage.AdminTOTPState, error) {
	store := d.adminSec()
	if store == nil {
		return nil, nil
	}
	return store.GetTOTPState()
}

func parseRecoveryHashes(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func verifyAdminSecondFactor(d *Deps, state *storage.AdminTOTPState, totpCode, recoveryCode string) (verified bool, usedRecovery bool, err error) {
	if state == nil || !state.Enabled || state.SecretCipher == "" || d.Cipher == nil {
		return false, false, nil
	}
	now := time.Now()
	if strings.TrimSpace(totpCode) != "" {
		secret, decErr := d.Cipher.Decrypt(state.SecretCipher)
		if decErr != nil {
			return false, false, decErr
		}
		if step, ok := auth.VerifyTOTPCode(secret, totpCode, now, state.LastUsedStep); ok {
			state.LastUsedStep = step
			if saveErr := d.adminSec().SaveTOTPState(state); saveErr != nil {
				return false, false, saveErr
			}
			return true, false, nil
		}
	}
	if strings.TrimSpace(recoveryCode) != "" {
		hashes := parseRecoveryHashes(state.RecoveryHashesJSON)
		remaining, ok := auth.ConsumeRecoveryCode(hashes, recoveryCode)
		if ok {
			encoded, _ := json.Marshal(remaining)
			state.RecoveryHashesJSON = string(encoded)
			if saveErr := d.adminSec().SaveTOTPState(state); saveErr != nil {
				return false, false, saveErr
			}
			return true, true, nil
		}
	}
	return false, false, nil
}

func getTOTPStatus(c *gin.Context, d *Deps) {
	authSvc := d.Runtime.CurrentAuth()
	if authSvc == nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{
			"auth_enabled":       false,
			"enabled":            false,
			"pending":            false,
			"recovery_remaining": 0,
			"viewer_configured":  false,
		}})
		return
	}
	state, err := loadTOTPState(d)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if state == nil {
		state = &storage.AdminTOTPState{}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"auth_enabled":       true,
		"enabled":            state.Enabled && state.SecretCipher != "",
		"pending":            state.PendingSecretCipher != "",
		"enabled_at":         state.EnabledAt,
		"recovery_remaining": len(parseRecoveryHashes(state.RecoveryHashesJSON)),
		"viewer_configured":  authSvc.ViewerConfigured(),
		"viewer_username":    authSvc.ViewerUsername(),
	}})
}

func setupTOTP(c *gin.Context, d *Deps) {
	authSvc, ok := requireAdminForTOTP(c, d)
	if !ok {
		return
	}
	state, err := d.adminSec().GetTOTPState()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	enc, err := d.Cipher.Encrypt(secret)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	state.PendingSecretCipher = enc
	if err := d.adminSec().SaveTOTPState(state); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	issuer := "OPS"
	uri := auth.BuildTOTPURI(issuer, authSvc.Username(), secret)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"secret":      secret,
		"otpauth_uri": uri,
		"issuer":      issuer,
		"account":     authSvc.Username(),
	}})
}

type enableTOTPInput struct {
	Password string `json:"password" binding:"required"`
	Code     string `json:"code" binding:"required"`
}

func enableTOTP(c *gin.Context, d *Deps) {
	authSvc, ok := requireAdminForTOTP(c, d)
	if !ok {
		return
	}
	var in enableTOTPInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if !authSvc.VerifyAdminPassword(in.Password) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "当前管理员密码不正确"})
		return
	}
	state, err := d.adminSec().GetTOTPState()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if strings.TrimSpace(state.PendingSecretCipher) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请先生成绑定二维码后再验证启用"})
		return
	}
	pendingSecret, err := d.Cipher.Decrypt(state.PendingSecretCipher)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	step, valid := auth.VerifyTOTPCode(pendingSecret, in.Code, time.Now(), 0)
	if !valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "6 位动态验证码不正确，请确认手机时间已同步"})
		return
	}
	plainCodes, hashes, err := auth.GenerateRecoveryCodes(8)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	hashesJSON, _ := json.Marshal(hashes)
	now := time.Now().UTC()
	state.Enabled = true
	state.SecretCipher = state.PendingSecretCipher
	state.PendingSecretCipher = ""
	state.RecoveryHashesJSON = string(hashesJSON)
	state.LastUsedStep = step
	state.EnabledAt = &now
	if err := d.adminSec().SaveTOTPState(state); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"enabled":            true,
		"enabled_at":         now,
		"recovery_codes":     plainCodes,
		"recovery_remaining": len(plainCodes),
	}})
}

type disableTOTPInput struct {
	Password     string `json:"password" binding:"required"`
	Code         string `json:"code"`
	RecoveryCode string `json:"recovery_code"`
}

func disableTOTP(c *gin.Context, d *Deps) {
	authSvc, ok := requireAdminForTOTP(c, d)
	if !ok {
		return
	}
	var in disableTOTPInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if !authSvc.VerifyAdminPassword(in.Password) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "当前管理员密码不正确"})
		return
	}
	state, err := d.adminSec().GetTOTPState()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if state.Enabled && state.SecretCipher != "" {
		verified, _, verifyErr := verifyAdminSecondFactor(d, state, in.Code, in.RecoveryCode)
		if verifyErr != nil {
			fail(c, http.StatusInternalServerError, verifyErr)
			return
		}
		if !verified {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请填写有效的 6 位动态验证码或恢复码后再停用"})
			return
		}
	}
	state.Enabled = false
	state.SecretCipher = ""
	state.PendingSecretCipher = ""
	state.RecoveryHashesJSON = ""
	state.LastUsedStep = 0
	state.EnabledAt = nil
	if err := d.adminSec().SaveTOTPState(state); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"enabled": false}})
}

type regenerateRecoveryInput struct {
	Code string `json:"code" binding:"required"`
}

func regenerateTOTPRecovery(c *gin.Context, d *Deps) {
	if _, ok := requireAdminForTOTP(c, d); !ok {
		return
	}
	var in regenerateRecoveryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	state, err := d.adminSec().GetTOTPState()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	if !state.Enabled || state.SecretCipher == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "尚未启用 TOTP 双因素认证"})
		return
	}
	verified, _, verifyErr := verifyAdminSecondFactor(d, state, in.Code, "")
	if verifyErr != nil {
		fail(c, http.StatusInternalServerError, verifyErr)
		return
	}
	if !verified {
		c.JSON(http.StatusBadRequest, gin.H{"error": "6 位动态验证码无效"})
		return
	}
	plainCodes, hashes, err := auth.GenerateRecoveryCodes(8)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	hashesJSON, _ := json.Marshal(hashes)
	state.RecoveryHashesJSON = string(hashesJSON)
	if err := d.adminSec().SaveTOTPState(state); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"recovery_codes":     plainCodes,
		"recovery_remaining": len(plainCodes),
	}})
}
