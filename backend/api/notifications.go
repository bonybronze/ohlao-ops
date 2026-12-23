package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func registerNotifications(g *gin.RouterGroup, d *Deps) {
	gpc := g.Group("/notifications/channels")
	gpc.GET("", func(c *gin.Context) {
		list, err := d.Notifies.ListChannels()
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": list})
	})
	gpc.POST("", func(c *gin.Context) { createNotifyChannel(c, d) })
	gpc.POST("/test-draft", func(c *gin.Context) { testDraftNotify(c, d) })
	gpc.PUT("/:id", func(c *gin.Context) { updateNotifyChannel(c, d) })
	gpc.DELETE("/:id", func(c *gin.Context) {
		id, err := uintParam(c, "id")
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := d.Notifies.DeleteChannel(id); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	gpc.POST("/:id/test", func(c *gin.Context) { testNotify(c, d) })

	g.GET("/notifications/logs", func(c *gin.Context) {
		page, pageSize, err := parsePageQuery(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		list, total, err := d.Notifies.ListLogsPage(page, pageSize)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		channels, err := d.Notifies.ListChannels()
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		channelMeta := make(map[uint]gin.H, len(channels))
		for _, ch := range channels {
			channelMeta[ch.ID] = gin.H{
				"channel_name": ch.Name,
				"channel_type": ch.Type,
			}
		}
		items := make([]gin.H, 0, len(list))
		for _, item := range list {
			meta := channelMeta[item.ChannelID]
			row := gin.H{
				"id":                  item.ID,
				"channel_id":          item.ChannelID,
				"upstream_channel_id": item.UpstreamChannelID,
				"event":               item.Event,
				"subject":             item.Subject,
				"body":                item.Body,
				"success":             item.Success,
				"error_message":       item.ErrorMessage,
				"sent_at":             item.SentAt,
			}
			for k, v := range meta {
				row[k] = v
			}
			items = append(items, row)
		}
		pages := 1
		if total > 0 {
			pages = int((total + int64(pageSize) - 1) / int64(pageSize))
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{
			"items":     items,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
			"pages":     pages,
		}})
	})
}

type notifyChannelInput struct {
	Name          string                          `json:"name" binding:"required"`
	Type          storage.NotificationChannelType `json:"type" binding:"required"`
	Config        string                          `json:"config"` // JSON string；编辑时可留空保留原值
	Subscriptions string                          `json:"subscriptions"`
	Enabled       bool                            `json:"enabled"`
	ProxyEnabled  bool                            `json:"proxy_enabled"`
}

// normalizeSubscriptions 把输入的订阅 JSON 字符串规整为 "[]" 或合法订阅规则数组。
// 解析失败返回错误以便 API 返回 400。
func normalizeSubscriptions(raw string) (string, error) {
	if raw == "" || raw == "null" {
		return "[]", nil
	}
	var list []notify.Subscription
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return "", err
	}
	out, err := json.Marshal(list)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// mergeNotifyConfigJSON merges non-empty incoming config fields over an existing
// decrypted JSON config so partial edits (with blank secret placeholders) never
// wipe stored credentials such as bot_token, url, webhook_url, secret, password, or sendkey.
func mergeNotifyConfigJSON(existingRaw, incomingRaw string, sameType bool) (string, error) {
	var incoming map[string]any
	if err := json.Unmarshal([]byte(incomingRaw), &incoming); err != nil {
		return "", err
	}
	if incoming == nil {
		return "", errors.New("config must be a JSON object")
	}
	merged := make(map[string]any, len(incoming))
	if sameType && strings.TrimSpace(existingRaw) != "" {
		var existing map[string]any
		if err := json.Unmarshal([]byte(existingRaw), &existing); err == nil && existing != nil {
			for k, v := range existing {
				merged[k] = v
			}
		}
	}
	for k, v := range incoming {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			if _, hasExisting := merged[k]; hasExisting {
				continue
			}
		}
		merged[k] = v
	}
	out, err := json.Marshal(merged)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func createNotifyChannel(c *gin.Context, d *Deps) {
	var in notifyChannelInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.Config) == "" {
		fail(c, http.StatusBadRequest, errors.New("config is required"))
		return
	}
	if _, err := notify.Build(&storage.NotificationChannel{Type: in.Type}, in.Config); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	subs, err := normalizeSubscriptions(in.Subscriptions)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	cipherCfg, err := d.Cipher.Encrypt(in.Config)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	ch := &storage.NotificationChannel{
		Name:          in.Name,
		Type:          in.Type,
		ConfigCipher:  cipherCfg,
		Subscriptions: subs,
		Enabled:       in.Enabled,
		ProxyEnabled:  in.ProxyEnabled,
	}
	if err := d.Notifies.CreateChannel(ch); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": ch})
}

func updateNotifyChannel(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Notifies.FindChannel(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in notifyChannelInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	subs, err := normalizeSubscriptions(in.Subscriptions)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	sameType := ch.Type == in.Type
	existingRaw := ""
	if ch.ConfigCipher != "" {
		existingRaw, err = d.Cipher.Decrypt(ch.ConfigCipher)
		if err != nil && strings.TrimSpace(in.Config) == "" {
			fail(c, http.StatusInternalServerError, err)
			return
		}
	}
	var finalConfig string
	if strings.TrimSpace(in.Config) != "" {
		finalConfig, err = mergeNotifyConfigJSON(existingRaw, in.Config, sameType)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
	} else {
		finalConfig = existingRaw
	}
	if _, err := notify.Build(&storage.NotificationChannel{Type: in.Type}, finalConfig); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch.Name = in.Name
	ch.Type = in.Type
	ch.Enabled = in.Enabled
	ch.ProxyEnabled = in.ProxyEnabled
	ch.Subscriptions = subs
	if strings.TrimSpace(in.Config) != "" {
		cipherCfg, err := d.Cipher.Encrypt(finalConfig)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		ch.ConfigCipher = cipherCfg
	}
	if err := d.Notifies.UpdateChannel(ch); err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": ch})
}

func testNotify(c *gin.Context, d *Deps) {
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ch, err := d.Notifies.FindChannel(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	msg := notify.Message{
		Subject: "测试通知",
		Body:    "这是一条来自 UpstreamOps 的测试消息。",
	}
	if err := d.Dispatcher.Send(c.Request.Context(), ch, msg); err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func testDraftNotify(c *gin.Context, d *Deps) {
	var in struct {
		ID           uint                            `json:"id"`
		Name         string                          `json:"name"`
		Type         storage.NotificationChannelType `json:"type" binding:"required"`
		Config       string                          `json:"config"`
		ProxyEnabled bool                            `json:"proxy_enabled"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	finalConfig := strings.TrimSpace(in.Config)
	if in.ID > 0 && d.Notifies != nil {
		existing, err := d.Notifies.FindChannel(in.ID)
		if err == nil && existing != nil && existing.ConfigCipher != "" {
			if existingRaw, decErr := d.Cipher.Decrypt(existing.ConfigCipher); decErr == nil {
				if finalConfig == "" {
					finalConfig = existingRaw
				} else if merged, mErr := mergeNotifyConfigJSON(existingRaw, finalConfig, existing.Type == in.Type); mErr == nil {
					finalConfig = merged
				}
			}
		}
	}
	if finalConfig == "" {
		fail(c, http.StatusBadRequest, errors.New("请先填写通知配置后再测试"))
		return
	}
	tempCh := &storage.NotificationChannel{
		Name:         strings.TrimSpace(in.Name),
		Type:         in.Type,
		ProxyEnabled: in.ProxyEnabled,
	}
	if _, err := notify.Build(tempCh, finalConfig); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	msg := notify.Message{
		Subject: "测试通知",
		Body:    "这是一条来自 OPS 的保存前测试消息，说明当前通知配置可正常送达。",
	}
	if err := d.Dispatcher.SendRaw(c.Request.Context(), tempCh, finalConfig, msg); err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
