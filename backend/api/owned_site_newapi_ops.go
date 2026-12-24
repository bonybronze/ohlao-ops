package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type newAPIChannelDetailView struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Type         int    `json:"type"`
	Group        string `json:"group"`
	Status       int    `json:"status"`
	Priority     int64  `json:"priority"`
	Weight       int64  `json:"weight"`
	Models       string `json:"models"`
	ModelMapping string `json:"model_mapping"`
	BaseURL      string `json:"base_url"`
	ResponseTime int    `json:"response_time"`
}

type newAPIChannelUpdateInput struct {
	Name         *string `json:"name"`
	Group        *string `json:"group"`
	Models       *string `json:"models"`
	ModelMapping *string `json:"model_mapping"`
	Priority     *int64  `json:"priority"`
	Weight       *int64  `json:"weight"`
	Status       *int    `json:"status"`
}

type newAPIBatchChannelActionInput struct {
	Action     string  `json:"action" binding:"required"` // test | refresh_balance | enable | disable
	ChannelIDs []int64 `json:"channel_ids"`
}

type newAPIGroupRatioUpdateInput struct {
	Ratios map[string]float64 `json:"ratios" binding:"required"`
}

func (c *newAPIAdminClient) getChannelRaw(ctx context.Context, channelID int64) (map[string]any, error) {
	_, env, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/channel/%d", channelID), nil, true)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, &raw); err != nil {
			return nil, fmt.Errorf("解析渠道详情失败: %w", err)
		}
	}
	if raw == nil {
		return nil, errors.New("未读取到渠道详情")
	}
	return raw, nil
}

func (c *newAPIAdminClient) fetchChannelUpstreamModels(ctx context.Context, channelID int64) ([]string, error) {
	_, env, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/channel/fetch_models/%d", channelID), nil, true)
	if err != nil {
		return nil, err
	}
	var models []string
	if len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, &models); err != nil {
			return nil, fmt.Errorf("解析上游模型列表失败: %w", err)
		}
	}
	out := make([]string, 0, len(models))
	seen := map[string]bool{}
	for _, m := range models {
		t := strings.TrimSpace(m)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	sort.Strings(out)
	return out, nil
}

func (c *newAPIAdminClient) updateChannelFields(ctx context.Context, channelID int64, patch newAPIChannelUpdateInput) (newAPIChannelDetailView, error) {
	current, err := c.getChannelRaw(ctx, channelID)
	if err != nil {
		return newAPIChannelDetailView{}, err
	}
	// Never re-send key/secret field so NewAPI preserves stored credentials verbatim.
	delete(current, "key")
	current["id"] = channelID
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return newAPIChannelDetailView{}, errors.New("渠道名称不能为空")
		}
		current["name"] = name
	}
	if patch.Group != nil {
		grp := strings.TrimSpace(*patch.Group)
		if grp == "" {
			grp = "default"
		}
		current["group"] = grp
	}
	if patch.Models != nil {
		current["models"] = strings.TrimSpace(*patch.Models)
	}
	if patch.ModelMapping != nil {
		mm := strings.TrimSpace(*patch.ModelMapping)
		if mm != "" {
			var check map[string]any
			if err := json.Unmarshal([]byte(mm), &check); err != nil {
				return newAPIChannelDetailView{}, fmt.Errorf("模型映射必须是合法 JSON 对象: %w", err)
			}
		}
		current["model_mapping"] = mm
	}
	if patch.Priority != nil {
		current["priority"] = *patch.Priority
	}
	if patch.Weight != nil {
		if *patch.Weight < 0 {
			return newAPIChannelDetailView{}, errors.New("权重不能为负数")
		}
		current["weight"] = *patch.Weight
	}
	if patch.Status != nil {
		if *patch.Status != 1 && *patch.Status != 2 {
			return newAPIChannelDetailView{}, errors.New("渠道状态仅支持 1（启用）或 2（停用）")
		}
		current["status"] = *patch.Status
	}

	_, env, err := c.doJSON(ctx, http.MethodPut, "/api/channel/", current, true)
	if err != nil {
		return newAPIChannelDetailView{}, err
	}
	var updated map[string]any
	if len(env.Data) > 0 {
		_ = json.Unmarshal(env.Data, &updated)
	}
	if len(updated) == 0 {
		updated = current
	}
	return newAPIChannelDetailFromMap(updated), nil
}

func newAPIChannelDetailFromMap(m map[string]any) newAPIChannelDetailView {
	strVal := func(k string) string {
		if v, ok := m[k]; ok && v != nil {
			if s, ok := v.(string); ok {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	int64Val := func(k string) int64 {
		switch v := m[k].(type) {
		case float64:
			return int64(v)
		case int64:
			return v
		case int:
			return int64(v)
		case json.Number:
			n, _ := v.Int64()
			return n
		}
		return 0
	}
	return newAPIChannelDetailView{
		ID:           int64Val("id"),
		Name:         strVal("name"),
		Type:         int(int64Val("type")),
		Group:        strVal("group"),
		Status:       int(int64Val("status")),
		Priority:     int64Val("priority"),
		Weight:       int64Val("weight"),
		Models:       strVal("models"),
		ModelMapping: strVal("model_mapping"),
		BaseURL:      strVal("base_url"),
		ResponseTime: int(int64Val("response_time")),
	}
}

func (c *newAPIAdminClient) saveGroupRatiosOption(ctx context.Context, ratios map[string]float64) error {
	raw, err := json.Marshal(ratios)
	if err != nil {
		return err
	}
	payload := map[string]any{
		"key":   "GroupRatio",
		"value": string(raw),
	}
	_, _, err = c.doJSON(ctx, http.MethodPut, "/api/option/", payload, true)
	return err
}

func getOwnedSiteNewAPIChannelDetail(c *gin.Context, d *Deps) {
	site, cred, ok := requireOwnedSiteNewAPIAccess(c, d, false)
	if !ok {
		return
	}
	channelID, err := strconv.ParseInt(c.Param("channelId"), 10, 64)
	if err != nil || channelID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("无效的渠道 ID"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	if cred.HasAPI() {
		client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
		raw, err := client.getChannelRaw(ctx, channelID)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": newAPIChannelDetailFromMap(raw)})
		return
	}
	if cred.HasDB() {
		db, dbErr := openNewAPIInstanceDBForDSN(ctx, cred.DSN)
		if dbErr != nil {
			fail(c, http.StatusServiceUnavailable, dbErr)
			return
		}
		grpCol := newAPIQuoteIdent(db, "group")
		p1 := newAPIPlaceholder(db, 1)
		var out newAPIChannelDetailView
		if err := db.QueryRowContext(ctx, fmt.Sprintf(`
			SELECT id, coalesce(name, ''), coalesce(type, 0), coalesce(%s, ''), coalesce(status, 0),
			       coalesce(priority, 0), coalesce(weight, 0), coalesce(models, ''), coalesce(model_mapping, ''),
			       coalesce(base_url, ''), coalesce(response_time, 0)
			FROM channels WHERE id = %s LIMIT 1
		`, grpCol, p1), channelID).Scan(
			&out.ID, &out.Name, &out.Type, &out.Group, &out.Status,
			&out.Priority, &out.Weight, &out.Models, &out.ModelMapping,
			&out.BaseURL, &out.ResponseTime,
		); err != nil {
			fail(c, http.StatusNotFound, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": out})
		return
	}
	fail(c, http.StatusServiceUnavailable, errors.New("NewAPI 数据源未配置"))
}

func updateOwnedSiteNewAPIChannel(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	channelID, err := strconv.ParseInt(c.Param("channelId"), 10, 64)
	if err != nil || channelID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("无效的渠道 ID"))
		return
	}
	var in newAPIChannelUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(20*time.Second))
	updated, err := client.updateChannelFields(ctx, channelID, in)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func fetchOwnedSiteNewAPIChannelModels(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	channelID, err := strconv.ParseInt(c.Param("channelId"), 10, 64)
	if err != nil || channelID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("无效的渠道 ID"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(25*time.Second))
	models, err := client.fetchChannelUpstreamModels(ctx, channelID)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"channel_id": channelID,
		"models":     models,
		"count":      len(models),
	}})
}

func batchActionOwnedSiteNewAPIChannels(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	var in newAPIBatchChannelActionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "test", "refresh_balance", "enable", "disable":
	default:
		fail(c, http.StatusBadRequest, errors.New("不支持的批量操作类型（仅支持 test / refresh_balance / enable / disable）"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(20*time.Second))

	targetIDs := make([]int64, 0, len(in.ChannelIDs))
	seen := map[int64]bool{}
	for _, id := range in.ChannelIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			targetIDs = append(targetIDs, id)
		}
	}
	if len(targetIDs) == 0 {
		quotaPerUnit, _ := client.fetchStatus(ctx)
		chs, err := client.listChannels(ctx, quotaPerUnit)
		if err != nil {
			fail(c, http.StatusBadGateway, err)
			return
		}
		for _, ch := range chs {
			if action == "test" || action == "refresh_balance" {
				if ch.Status != 1 {
					continue
				}
			}
			targetIDs = append(targetIDs, ch.ID)
		}
	}
	if len(targetIDs) > 60 {
		targetIDs = targetIDs[:60]
	}

	type itemResult struct {
		ChannelID int64   `json:"channel_id"`
		OK        bool    `json:"ok"`
		LatencyMS int64   `json:"latency_ms,omitempty"`
		Balance   float64 `json:"balance,omitempty"`
		Error     string  `json:"error,omitempty"`
	}
	results := make([]itemResult, len(targetIDs))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, cid := range targetIDs {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, id int64) {
			defer wg.Done()
			defer func() { <-sem }()
			r := itemResult{ChannelID: id}
			switch action {
			case "test":
				sec, _, err := client.testChannel(ctx, id, "")
				if err != nil {
					r.Error = err.Error()
				} else {
					r.OK = true
					r.LatencyMS = int64(sec * 1000)
				}
			case "refresh_balance":
				bal, _, err := client.updateChannelBalance(ctx, id)
				if err != nil {
					r.Error = err.Error()
				} else {
					r.OK = true
					r.Balance = bal
				}
			case "enable":
				if err := client.setChannelStatus(ctx, id, 1); err != nil {
					r.Error = err.Error()
				} else {
					r.OK = true
				}
			case "disable":
				if err := client.setChannelStatus(ctx, id, 2); err != nil {
					r.Error = err.Error()
				} else {
					r.OK = true
				}
			}
			results[idx] = r
		}(i, cid)
	}
	wg.Wait()

	succeeded, failedCount := 0, 0
	for _, r := range results {
		if r.OK {
			succeeded++
		} else {
			failedCount++
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"action":    action,
		"total":     len(results),
		"succeeded": succeeded,
		"failed":    failedCount,
		"results":   results,
	}})
}

func getOwnedSiteNewAPIGroupRatios(c *gin.Context, d *Deps) {
	site, cred, ok := requireOwnedSiteNewAPIAccess(c, d, false)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	var ratios map[string]float64
	loaded := false
	if cred.HasDB() {
		if db, err := openNewAPIInstanceDBForDSN(ctx, cred.DSN); err == nil {
			if m, okDB := loadNewAPIGroupRatiosFromDB(ctx, db); okDB {
				ratios = m
				loaded = true
			}
		}
	}
	if !loaded && cred.HasAPI() {
		client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
		if m, okAPI := loadNewAPIGroupRatiosFromAPI(ctx, client); okAPI {
			ratios = m
			loaded = true
		}
	}
	if ratios == nil {
		ratios = map[string]float64{}
	}
	canWrite, reason := canWriteNewAPISite(cred)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"site_id":               site.ID,
		"ratios":                ratios,
		"can_write":             canWrite,
		"write_disabled_reason": reason,
	}})
}

func updateOwnedSiteNewAPIGroupRatios(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	var in newAPIGroupRatioUpdateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	cleaned := make(map[string]float64, len(in.Ratios))
	for k, v := range in.Ratios {
		name := strings.TrimSpace(k)
		if name == "" {
			continue
		}
		if v < 0 {
			fail(c, http.StatusBadRequest, fmt.Errorf("分组 %s 的倍率不能为负数", name))
			return
		}
		cleaned[name] = v
	}
	if len(cleaned) == 0 {
		fail(c, http.StatusBadRequest, errors.New("至少保留一个有效销售组倍率"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(20*time.Second))
	if err := client.saveGroupRatiosOption(ctx, cleaned); err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"site_id": site.ID,
		"ratios":  cleaned,
		"message": "NewAPI 销售组倍率（GroupRatio）已更新",
	}})
}

func requireOwnedSiteNewAPIAccess(c *gin.Context, d *Deps, writeRequired bool) (*storage.OwnedSite, newAPISiteCredential, bool) {
	if writeRequired {
		return requireWritableNewAPISite(c, d)
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return nil, newAPISiteCredential{}, false
	}
	if d == nil || d.OwnedSites == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("站点存储未初始化"))
		return nil, newAPISiteCredential{}, false
	}
	site, err := d.OwnedSites.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, errors.New("站点不存在"))
		return nil, newAPISiteCredential{}, false
	}
	if !isNewAPIFamilyOwnedSiteKind(site.SiteKind) {
		fail(c, http.StatusBadRequest, errors.New("该接口仅支持 NewAPI 系列站点"))
		return nil, newAPISiteCredential{}, false
	}
	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return nil, newAPISiteCredential{}, false
	}
	return site, cred, true
}
