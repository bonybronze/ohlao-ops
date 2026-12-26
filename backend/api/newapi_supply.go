package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/newapiadmin"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type newAPIKeyVerification struct {
	ChannelID int64  `json:"channel_id"`
	Origin    string `json:"origin"`
	Code      string `json:"code,omitempty"`
}

var openNewAPISupplyDB = openNewAPIInstanceDBForDSN

type newAPISupplySite struct {
	verification     *newAPIKeyVerification
	challenge        *newAPIKeyVerification
	client           *newAPIAdminClient
	db               *sql.DB
	channels         []ownedSiteNewAPIChannel
	groupRatios      map[string]float64
	groupRatiosKnown bool
	stats            map[int64]supplyOffer
}

func formatSupplyRateLabel(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func loadNewAPIGroupRatiosFromAPI(ctx context.Context, client *newAPIAdminClient) (map[string]float64, bool) {
	out := map[string]float64{}
	if client == nil {
		return out, false
	}
	_, env, err := client.doJSON(ctx, http.MethodGet, "/api/option/", nil, true)
	if err != nil || !env.Success {
		return out, false
	}
	var items []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if json.Unmarshal(env.Data, &items) != nil {
		return out, false
	}
	for _, item := range items {
		if item.Key != "GroupRatio" {
			continue
		}
		trimmed := strings.TrimSpace(item.Value)
		if trimmed == "" {
			return out, true
		}
		var ratioMap map[string]any
		if json.Unmarshal([]byte(trimmed), &ratioMap) != nil {
			return out, false
		}
		for name, val := range ratioMap {
			g := strings.TrimSpace(name)
			if g == "" || strings.Contains(g, ",") {
				continue
			}
			switch v := val.(type) {
			case float64:
				if v > 0 {
					out[g] = v
				}
			case string:
				if parsed, pErr := strconv.ParseFloat(strings.TrimSpace(v), 64); pErr == nil && parsed > 0 {
					out[g] = parsed
				}
			}
		}
		return out, true
	}
	return out, true
}

func splitNewAPIList(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if item := strings.TrimSpace(part); item != "" && !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	sort.Strings(out)
	return out
}

// Group names are authoritative. The numeric handle is only for the shared UI.
func (s *newAPISupplySite) groups(ctx context.Context, db *gorm.DB) ([]OHLaoGroupEconomicsRow, error) {
	var contracts []storage.NewAPISupplyContract
	if err := db.Where("site_id=? and endpoint=?", s.client.siteID, supplyHash(s.client.cred.BaseURL)).Find(&contracts).Error; err != nil {
		return nil, err
	}
	byName := map[string]storage.NewAPISupplyContract{}
	for _, ct := range contracts {
		byName[ct.GroupName] = ct
	}
	members := map[string][]ownedSiteNewAPIChannel{}
	// Empty groups aren't present on any channel. Older compatible APIs may only expose channels.
	for name := range s.groupRatios {
		if name != "" && !strings.Contains(name, ",") {
			members[name] = nil
		}
	}
	if s.client.cred.HasAPI() {
		_, env, err := s.client.doJSON(ctx, http.MethodGet, "/api/group/", nil, true)
		var names []string
		if err == nil && json.Unmarshal(env.Data, &names) == nil {
			for _, g := range names {
				if g != "" && !strings.Contains(g, ",") {
					if _, exists := members[g]; !exists {
						members[g] = nil
					}
				}
			}
		}
	}
	for _, ch := range s.channels {
		for _, g := range splitNewAPIList(ch.Group) {
			members[g] = append(members[g], ch)
		}
	}
	policy := loadOHLaoAutopilotPolicy(ctx, db)
	rows := make([]OHLaoGroupEconomicsRow, 0, len(members))
	for name, channels := range members {
		id, _ := strconv.ParseInt(supplyHash([]any{s.client.siteID, name})[:12], 16, 64)
		row := OHLaoGroupEconomicsRow{GroupID: id + 1, GroupName: name, Platform: "newapi", MinUniqueProviders: policy.MinUniqueProviders, MinMargin: policy.MinNetMarginPct}
		ct := byName[name]
		var models, required []string
		_ = json.Unmarshal([]byte(ct.RequiredModelsJSON), &required)
		hosts := map[string]bool{}
		for _, ch := range channels {
			if ch.Status != 1 {
				continue
			}
			host := providerHostFromURL(ch.BaseURL, "")
			if host != "" {
				hosts[host] = true
			}
			mapping := supplyMapping{}
			for _, m := range splitNewAPIList(ch.Models) {
				mapping[m] = m
				models = append(models, m)
			}
			row.Accounts = append(row.Accounts, OHLaoGroupEconomicsAccount{AccountID: ch.ID, AccountName: ch.Name, ProviderHost: host, Priority: ch.Priority, mapping: mapping, ModelMappingCount: len(mapping)})
		}
		sort.Strings(models)
		row.Coverage = newSupplyCoverage(required, models, "{}").count(row.Accounts, 0, row.MinUniqueProviders)
		if len(required) == 0 {
			row.Coverage.Source = "channels"
		}
		row.ActiveAccounts = len(row.Accounts)
		row.UniqueProviders = len(hosts)
		row.SingleProviderRisk = len(row.Coverage.Missing) > 0 || row.Coverage.Pending
		// Public pricing reflects the caller's group. Only a confirmed net floor includes private discounts.
		defaultRate := s.groupRatios[name]
		if defaultRate <= 0 && name == "default" && s.groupRatiosKnown {
			defaultRate = 1.0
		}
		row.SellRate = defaultRate
		floor := ct.NetFloor
		row.Pricing = supplyPricing{Mode: "manual", ManualRate: floor, EffectiveRate: floor, ConservativeRate: floor, selectedNet: floor, conservativeNet: floor}
		if floor <= 0 {
			if defaultRate > 0 {
				row.Pricing.Reason = fmt.Sprintf("已读取 NewAPI 组默认倍率 %s×；请核对是否含客户专属折扣后点击保存规则", formatSupplyRateLabel(defaultRate))
			} else {
				row.Pricing.Reason = "请确认包含用户专属折扣的最低净售价倍率"
			}
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].GroupName < rows[j].GroupName })
	return rows, nil
}

func (s *newAPISupplySite) telemetry(ctx context.Context) map[int64]supplyOffer {
	now := time.Now()
	if s.db != nil {
		p1, p2 := newapiadmin.Placeholder(s.db, 1), newapiadmin.Placeholder(s.db, 2)
		rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT channel_id,
			       count(*),
			       sum(CASE WHEN type = 2 THEN 1 ELSE 0 END),
			       max(created_at)
			FROM logs
			WHERE created_at >= %s AND created_at <= %s AND type IN (2, 5) AND channel_id > 0
			GROUP BY channel_id
		`, p1, p2), now.Add(-24*time.Hour).Unix(), now.Unix())
		if err == nil {
			defer rows.Close()
			stats := map[int64]supplyOffer{}
			for rows.Next() {
				var chID, total, okCount, lastUnix int64
				if scanErr := rows.Scan(&chID, &total, &okCount, &lastUnix); scanErr != nil || chID <= 0 || total <= 0 {
					continue
				}
				pct := float64(okCount) * 100 / float64(total)
				offer := supplyOffer{
					Samples: int(total),
					Success: &pct,
				}
				if lastUnix > 0 {
					ts := time.Unix(lastUnix, 0)
					offer.LastRequestAt = &ts
				}
				stats[chID] = offer
			}
			if rows.Err() == nil {
				return stats
			}
		}
	}
	if !s.client.cred.HasAPI() {
		return nil
	}
	stats := map[int64]supplyOffer{}
	success := map[int64]int{}
	for _, typ := range []int{2, 5} {
		logs, n, sampled, err := s.client.fetchLogsPaged(ctx, typ, now.Add(-24*time.Hour).Unix(), now.Unix(), 3)
		if err != nil || sampled || n != int64(len(logs)) {
			return nil
		}
		for _, log := range logs {
			if log.ChannelID <= 0 {
				continue
			}
			v := stats[log.ChannelID]
			v.Samples++
			if typ == 2 {
				success[log.ChannelID]++
			}
			pct := float64(success[log.ChannelID]) * 100 / float64(v.Samples)
			v.Success = &pct
			stats[log.ChannelID] = v
		}
	}
	return stats
}

func (s *newAPISupplySite) classify(o *supplyOffer, keys []storage.OHLaoUpstreamKeySnapshot, now time.Time) {
	// The inventory's linked account IDs belong to Sub2API, even in dual mode.
	local := slices.Clone(keys)
	for i := range local {
		local[i].LinkedAccountIDsJSON = "[]"
	}
	o.classify(local, nil, now)
	if o.Pool != nil && o.Pool.KeyID > 0 {
		o.KeyID = o.Pool.KeyID
		o.Status = "link_key"
	}
	if o.Host == providerHostFromURL(s.client.cred.BaseURL, "") {
		o.Independent = false
	}
	for _, ch := range s.channels {
		if !slices.Contains(splitNewAPIList(ch.Group), o.target.GroupName) || providerHostFromURL(ch.BaseURL, "") != o.Host {
			continue
		}
		if ch.Status == 1 {
			o.Status = "bound"
			o.AccountID = ch.ID
			return
		}
		if o.AccountID > 0 || o.KeyID == 0 || o.Status != "link_key" || !o.matchesNewAPIChannel(ch, 2) {
			o.Status = "unknown"
			continue
		}
		o.AccountID = ch.ID
		o.Status = "reuse"
	}
}
func (o supplyOffer) matchesNewAPIChannel(ch ownedSiteNewAPIChannel, status int64) bool {
	return ch.ID > 0 && ch.Type == 1 && ch.Status == status && ch.Group == o.target.GroupName && strings.TrimRight(ch.BaseURL, "/") == strings.TrimRight(o.ch.SiteURL, "/") && slices.Equal(splitNewAPIList(ch.Models), splitNewAPIList(strings.Join(o.Covered, ",")))
}

const channelKeyReadScope = "channel.key.read"

func (s *newAPISupplySite) verifyKey(ctx context.Context, id int64, secret string) error {
	denied := errors.New("无法复核渠道 Key，请核对主站权限与密钥")
	if id <= 0 || !isPlaintextAPIKey(secret) {
		return denied
	}
	endpoint, err := url.Parse(s.client.cred.BaseURL)
	if err != nil || endpoint.Host == "" || endpoint.User != nil {
		return denied
	}
	origin := endpoint.Scheme + "://" + endpoint.Host
	secure := endpoint.Scheme == "https" || endpoint.Scheme == "http" && (endpoint.Hostname() == "127.0.0.1" || endpoint.Hostname() == "::1")
	var proof struct {
		Token  string `json:"proof_token"`
		Scope  string `json:"scope"`
		Method string `json:"method"`
	}
	if v := s.verification; v != nil {
		if !secure {
			return errors.New("请为 NewAPI 管理地址配置 HTTPS 后再提交动态码")
		}
		if v.ChannelID != id || v.Origin != origin || len(v.Code) != 6 || !isAllDigits(v.Code) {
			return errors.New("验证目标已变化或动态码格式不正确，请重新核实")
		}
		payload := gin.H{"scope": channelKeyReadScope, "context": gin.H{"channel_id": id}, "method": "2fa", "code": v.Code}
		status, env, err := s.client.requestJSON(ctx, http.MethodPost, "/api/verify", payload, true, &proof.Token)
		if status == http.StatusTooManyRequests {
			return errors.New("主站验证限流，请稍后再试")
		}
		if err != nil || json.Unmarshal(env.Data, &proof) != nil || proof.Scope != channelKeyReadScope || proof.Method != "2fa" || proof.Token == "" {
			return errors.New("NewAPI 二次验证未通过，请核对主站与动态码")
		}
	}
	status, env, err := s.client.requestJSON(ctx, http.MethodPost, fmt.Sprintf("/api/channel/%d/key", id), gin.H{}, true, &proof.Token)
	if status == http.StatusForbidden && string(env.Code) == `"SECURITY_PROOF_REQUIRED"` && s.verification == nil {
		var options struct {
			Scope   string `json:"scope"`
			Methods []struct {
				Method    string
				Available bool
			} `json:"methods"`
		}
		_, methods, err := s.client.doJSON(ctx, http.MethodGet, "/api/verify/methods?scope="+channelKeyReadScope, nil, true)
		if err != nil || json.Unmarshal(methods.Data, &options) != nil || options.Scope != channelKeyReadScope {
			return errors.New("请检查 NewAPI 主站的二次验证权限")
		}
		if !secure && len(options.Methods) != 0 {
			return errors.New("请为 NewAPI 管理地址配置 HTTPS 后再提交动态码")
		}
		for _, method := range options.Methods {
			if method.Method == "2fa" && method.Available {
				s.challenge = &newAPIKeyVerification{ChannelID: id, Origin: origin}
				return errors.New("NewAPI 需要动态码才能复核渠道 Key")
			}
		}
		return errors.New("NewAPI 未提供可用的动态码验证，请在主站核对二次验证设置")
	}
	var data struct {
		Key string `json:"key"`
	}
	if err != nil || json.Unmarshal(env.Data, &data) != nil || data.Key != secret {
		return denied
	}
	return nil
}

func (s *newAPISupplySite) standby(ctx, verify context.Context, db *gorm.DB, e *storage.OHLaoSupplyEntry, o supplyOffer, secret string, create bool) (int64, error) {
	name := supplyName(o.Source)
	var receipt struct {
		ID int64 `json:"id"`
	}
	if o.AccountID == 0 && create {
		if err := recordSupply(db, e, "importing", "新建停用渠道 "+name); err != nil {
			return 0, err
		}
		body := gin.H{"mode": "single", "channel": gin.H{"name": name, "type": 1, "group": o.target.GroupName, "status": 2, "base_url": strings.TrimRight(o.ch.SiteURL, "/"), "models": strings.Join(o.Covered, ","), "key": secret, "priority": 0, "weight": 1}}
		_, env, err := s.client.doJSON(ctx, http.MethodPost, "/api/channel/", body, true)
		if err == nil {
			_ = json.Unmarshal(env.Data, &receipt)
		}
	}
	channels, err := s.client.listChannels(verify, newAPIQuotaPerUnit)
	if err != nil {
		return 0, errors.New("NewAPI 渠道结果待核，不重复创建")
	}
	var match ownedSiteNewAPIChannel
	for _, ch := range channels {
		if ch.Name != name && ch.ID != o.AccountID {
			continue
		}
		if match.ID != 0 || !o.matchesNewAPIChannel(ch, 2) || (o.AccountID != 0 && o.AccountID != ch.ID) || (receipt.ID != 0 && receipt.ID != ch.ID) {
			return 0, errors.New("NewAPI 渠道身份、分组、模型或停用状态不符，请核对")
		}
		match = ch
	}
	if match.ID == 0 {
		return 0, errors.New("渠道与 Key 尚未核实，请检查渠道权限，不重复创建")
	}
	if receipt.ID == 0 {
		if err := s.verifyKey(verify, match.ID, secret); err != nil {
			return 0, err
		}
	}
	e.TargetProof = supplyHash([]any{match.ID, match.Name, match.Group, match.BaseURL, match.Models, secret})
	return match.ID, nil
}

func newAPISupply(c *gin.Context, d *Deps, action string) {
	id, err := parseUintParam(c, "id")
	if err != nil || c.GetHeader("X-OPS-Instance") != ownedInstanceID(id) {
		fail(c, 409, errors.New("请在对应主站操作"))
		return
	}
	remoteWrite := action == "enroll" || action == "promote"
	localWrite := action == "contract" || action == "withdraw"
	if remoteWrite || localWrite {
		supplyMu.Lock()
		defer supplyMu.Unlock()
	}
	site, err := d.OwnedSites.FindByID(id)
	if err != nil || !activeNewAPISite(site) {
		fail(c, 400, errors.New("NewAPI 主站不可用"))
		return
	}
	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		fail(c, 503, err)
		return
	}
	writable, reason := canWriteNewAPISite(cred)
	if remoteWrite && !writable {
		fail(c, 403, errors.New(reason))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 75*time.Second)
	defer cancel()
	db := d.DB.WithContext(ctx)
	var in struct {
		supplyConsent
		Verification *newAPIKeyVerification `json:"verification"`
		Known        map[string]string      `json:"known"`
		Manual       float64                `json:"manual_sell_rate"`
		Models       []string               `json:"required_models"`
	}
	if action != "groups" && (c.ShouldBindJSON(&in) != nil || in.GroupName == "" || in.GroupID <= 0) {
		fail(c, 400, errors.New("缺少目标销售组"))
		return
	}
	if action == "withdraw" {
		var e storage.OHLaoSupplyEntry
		if db.Where("site_id=? and sales_group=? and group_id=? and source=? and channel_id=? and state='ready'", id, in.GroupName, in.GroupID, in.Source, in.ChannelID).First(&e).Error != nil {
			fail(c, 409, errors.New("备用记录已变化"))
			return
		}
		if err = recordSupply(db, &e, "withdrawn", "撤回备用标记，保留渠道和共享 Key"); err != nil {
			fail(c, 500, err)
			return
		}
		invalidateChannelRelatedCaches(ctx, d, in.ChannelID)
		c.JSON(200, gin.H{"data": e})
		return
	}
	s := newAPISupplySite{client: newNewAPIAdminClient(id, cred, nil), verification: in.Verification}
	sourceMode := cred.Mode
	if cred.HasDB() {
		conn, connectErr := openNewAPISupplyDB(ctx, cred.DSN)
		if connectErr == nil {
			s.db = conn
			s.channels, _, err = loadNewAPIChannelsFromDB(ctx, conn)
			if err == nil {
				s.groupRatios, s.groupRatiosKnown = loadNewAPIGroupRatiosFromDB(ctx, conn)
				if cred.HasAPI() {
					sourceMode = "hybrid"
				} else {
					sourceMode = "db"
				}
			}
		} else {
			err = connectErr
		}
		if err != nil && cred.HasAPI() {
			s.db = nil
			s.channels, err = s.client.listChannels(ctx, newAPIQuotaPerUnit)
			if err == nil {
				if action == "groups" {
					s.groupRatios, s.groupRatiosKnown = loadNewAPIGroupRatiosFromAPI(ctx, s.client)
				}
				sourceMode = "api"
			}
		}
	} else {
		s.channels, err = s.client.listChannels(ctx, newAPIQuotaPerUnit)
		if err == nil {
			if action == "groups" {
				s.groupRatios, s.groupRatiosKnown = loadNewAPIGroupRatiosFromAPI(ctx, s.client)
			}
			sourceMode = "api"
		}
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, fmt.Errorf("NewAPI 渠道清单读取失败：%w", err))
		return
	}
	rows, err := s.groups(ctx, db)
	if err != nil {
		fail(c, 500, err)
		return
	}
	if action == "groups" {
		c.JSON(200, gin.H{"data": gin.H{
			"groups":            rows,
			"can_write":         writable,
			"can_save_contract": true,
			"source_mode":       sourceMode,
			"reason":            reason,
		}})
		return
	}
	var target OHLaoGroupEconomicsRow
	for _, row := range rows {
		if row.GroupID == in.GroupID && row.GroupName == in.GroupName {
			target = row
			break
		}
	}
	if target.GroupID == 0 {
		fail(c, 409, errors.New("目标组已变化，请刷新"))
		return
	}
	if action == "contract" {
		if in.Manual <= 0 || len(in.Models) > 512 || len(in.GroupName) > 191 {
			fail(c, 400, errors.New("请核对最低净售价和模型清单"))
			return
		}
		for _, m := range in.Models {
			if m == "" || strings.ContainsAny(m, ",，\r\n") {
				fail(c, 400, errors.New("无效模型名"))
				return
			}
		}
		raw, _ := json.Marshal(in.Models)
		ct := storage.NewAPISupplyContract{SiteID: id, GroupName: in.GroupName, Endpoint: supplyHash(cred.BaseURL), RequiredModelsJSON: string(raw), NetFloor: in.Manual}
		if err = db.Save(&ct).Error; err != nil {
			fail(c, 500, err)
			return
		}
		c.JSON(200, gin.H{"data": true})
		return
	}
	if action == "preview" {
		s.stats = s.telemetry(ctx)
	}
	offers, err := scanSupplyCatalog(ctx, d, nil, target, nil, &s)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	if action == "preview" {
		writeSupplyPreview(c, offers, in.Known)
		return
	}
	for _, o := range offers {
		if o.Source != in.Source || o.ChannelID != in.ChannelID || o.Revision != in.Revision {
			continue
		}
		if in.Verification != nil && (o.Status != "reuse" || o.AccountID != in.Verification.ChannelID || o.Pool == nil || (action == "enroll" && o.Pool.State != "review")) {
			fail(c, 409, errors.New("待验证渠道已变化，请重新扫描"))
			return
		}
		var e storage.OHLaoSupplyEntry
		switch action {
		case "enroll":
			e, err = provisionSupply(ctx, d, nil, &s, o, in.supplyConsent)
		case "promote":
			e, err = s.promote(ctx, d, o, in.supplyConsent)
		default:
			fail(c, 400, errors.New("未知操作"))
			return
		}
		if err != nil {
			if s.challenge != nil {
				c.JSON(409, gin.H{"error": err.Error(), "verification": s.challenge})
				return
			}
			fail(c, 409, err)
			return
		}
		invalidateChannelRelatedCaches(ctx, d, in.ChannelID)
		c.JSON(200, gin.H{"data": e})
		return
	}
	fail(c, 409, errors.New("预览已变化，请重新扫描"))
}

func (s *newAPISupplySite) promote(ctx context.Context, d *Deps, o supplyOffer, a supplyConsent) (storage.OHLaoSupplyEntry, error) {
	var empty storage.OHLaoSupplyEntry
	if !a.Traffic || o.Pool == nil || o.Pool.State != "ready" || o.Block != "" || o.AccountID != o.Pool.AccountID || o.Status != "reuse" || d.ChannelSvc == nil {
		return empty, errors.New("需单独授权，且渠道必须仍符合准入条件")
	}
	e := *o.Pool
	if _, err := o.liveCost(ctx, d, e.MaxCost); err != nil {
		return e, err
	}
	key, err := o.lookupKey(ctx, d, e.KeyID, supplyName(o.Source))
	if err != nil || key == nil {
		return e, errors.New("Key 状态已变化")
	}
	secret := o.keySecret(ctx, d, key)
	for _, ch := range s.channels {
		if ch.ID != e.AccountID {
			continue
		}
		if !o.matchesNewAPIChannel(ch, 2) || e.TargetProof != supplyHash([]any{ch.ID, ch.Name, ch.Group, ch.BaseURL, ch.Models, secret}) {
			return e, errors.New("渠道身份或 Key 无法复核，请检查权限")
		}
		if err = s.verifyKey(ctx, ch.ID, secret); err != nil {
			return e, err
		}
		if err = recordSupply(d.DB.WithContext(ctx), &e, "promoting", fmt.Sprintf("授权启用渠道 #%d", ch.ID)); err != nil {
			return e, err
		}
		_ = s.client.setChannelStatus(ctx, ch.ID, 1)
		verify, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		channels, readErr := s.client.listChannels(verify, newAPIQuotaPerUnit)
		if readErr == nil {
			for _, r := range channels {
				if r.ID == ch.ID && o.matchesNewAPIChannel(r, 1) {
					err = recordSupply(d.DB.WithContext(verify), &e, "serving", "已启用，可在运行总览停用")
					return e, err
				}
			}
		}
		return e, errors.New("启用结果待核，请在运行总览核对状态，禁止重复放量")
	}
	return e, errors.New("未找到备用渠道")
}
