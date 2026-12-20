package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Serialize provisioning independently of the scheduler. The durable reservation
// is written before any external mutation, including across process restarts.
var supplyMu sync.Mutex

type standbyImporter interface {
	ImportStandby(context.Context, sub2api.CreateAccountRequest, string) error
}
type supplyConsent struct {
	KeyQuota      float64 `json:"key_quota"`
	GroupName     string  `json:"group_name"`
	Traffic       bool    `json:"traffic"`
	GroupID       int64   `json:"group_id"`
	ChannelID     uint    `json:"channel_id"`
	Source        string  `json:"source"`
	Revision      string  `json:"revision"`
	MaxCost       float64 `json:"max_cost"`
	CreateKey     bool    `json:"create_key"`
	CreateAccount bool    `json:"create_account"`
}

func (a supplyConsent) accepts(o supplyOffer) bool {
	return a.GroupID == o.GroupID && a.ChannelID == o.ChannelID && a.Source == o.Source && a.Revision == o.Revision && o.Block == "" && o.Cost > 0 && o.Cost <= a.MaxCost &&
		(o.Status == "reuse" || a.CreateAccount && (o.Status == "link_key" || o.Status == "new_key" && a.CreateKey))
}
func (o supplyOffer) liveCost(ctx context.Context, d *Deps, cap float64) (float64, error) {
	groups, err := d.ChannelSvc.ListAPIKeyGroups(ctx, o.ChannelID)
	if err != nil {
		return 0, errors.New("无法核实可用上游分组")
	}
	factor, err := channelQuotaCostFactor(ctx, d, o.ch)
	if err != nil || factor <= 0 {
		return 0, errors.New("无法核实充值系数")
	}
	cost := 0.
	matches := 0
	for _, g := range groups {
		if o.UpstreamID > 0 {
			if g.ID == nil || *g.ID != o.UpstreamID {
				continue
			}
		} else if g.Name != o.Upstream {
			continue
		}
		if g.Name != o.Upstream || g.Ratio <= 0 || o.ch.Type == storage.ChannelTypeSub2API && !g.RateVerified {
			return 0, errors.New("分组或专属价待核")
		}
		matches++
		cost = math.Max(g.Ratio, g.MaxRatio) * factor * supplyFactor(o.ch)
	}
	if matches != 1 || cost > cap || !o.target.Pricing.admit(cost, o.target.MinMargin) {
		return 0, errors.New("实时成本、峰值或分组权限不满足准入条件")
	}
	return cost, nil
}
func (o supplyOffer) matchesKey(k connector.APIKey) bool {
	if o.UpstreamID > 0 {
		return k.GroupID != nil && *k.GroupID == o.UpstreamID
	}
	return upstreamAPIKeyGroupName(k) == o.Upstream
}
func (o supplyOffer) lookupKey(ctx context.Context, d *Deps, id int64, name string) (*connector.APIKey, error) {
	keys, err := fetchAllChannelAPIKeysUncached(ctx, d, o.ChannelID)
	if err != nil {
		return nil, errors.New("上游 Key 清单无法完整核实")
	}
	var match *connector.APIKey
	for i, k := range keys {
		if k.GroupFallbackEnabled && slices.Contains(k.FallbackGroupIDs, o.UpstreamID) {
			return nil, errors.New("包含共享后备组，需人工确认")
		}
		if !o.matchesKey(k) {
			if k.ID == id || k.Name == name {
				return nil, errors.New("Key 分组已变化")
			}
			continue
		}
		if id > 0 && k.ID != id {
			continue
		}
		if id == 0 && k.Name != name || match != nil || k.GroupFallbackEnabled || k.CrossGroupRetry || k.ModelLimitsEnabled {
			return nil, errors.New("存在其他 Key 或有跨组、模型限制，请先同步核对")
		}
		if !slices.Contains([]string{"1", "active", "enabled", "normal", "ok"}, strings.ToLower(k.Status)) || upstreamKeyStatusCode(k.Status, k.ExpiresAt, k.ExpiredTime) != 1 || !k.UnlimitedQuota && (k.Quota > 0 || o.ch.Type == storage.ChannelTypeNewAPI) && k.Quota <= k.QuotaUsed {
			return nil, errors.New("Key 状态或余额待核")
		}
		match = &keys[i]
	}
	return match, nil
}
func supplyName(source string) string { return "ops-standby-" + source[:16] }
func recordSupply(db *gorm.DB, e *storage.OHLaoSupplyEntry, state, note string) error {
	e.State = state
	e.History += fmt.Sprintf("%s %s %s\n", time.Now().UTC().Format(time.RFC3339), state, note)
	return db.Save(e).Error
}
func (o supplyOffer) lookupAccount(ctx context.Context, db *sql.DB, secret string) (int64, error) {
	passthroughSQL, err := buildSupplyPassthroughSQL(ctx, db)
	if err != nil {
		return 0, err
	}
	rows, err := db.QueryContext(ctx, `select id,coalesce(credentials->>'base_url',''),coalesce(credentials->'model_mapping','{}'::jsonb)::text,`+passthroughSQL+`,
 (platform=$2 and type='apikey' and status='active' and schedulable and not exists(select 1 from account_groups ag where ag.account_id=a.id and ag.group_id=$3))
 from accounts a where deleted_at is null and credentials->>'api_key'=$1`, secret, o.target.Platform, o.GroupID)
	if err != nil {
		return 0, translateSub2DBError(err)
	}
	defer rows.Close()
	var id int64
	for rows.Next() {
		var host, m string
		var unrestricted, eligible bool
		if id != 0 || rows.Scan(&id, &host, &m, &unrestricted, &eligible) != nil || !eligible || !slices.Contains(channelMatchHosts(o.ch), normalizeOHLaoHost(extractOHLaoHost(host))) || !o.target.Coverage.covers(decodeSupplyMapping(m, unrestricted)) {
			return 0, errors.New("主站账号不唯一、已在组内或模型覆盖待核")
		}
	}
	return id, rows.Err()
}
func provisionSupply(ctx context.Context, d *Deps, sub *sql.DB, site *newAPISupplySite, o supplyOffer, a supplyConsent) (storage.OHLaoSupplyEntry, error) {
	var e storage.OHLaoSupplyEntry
	if !a.accepts(o) || d.ChannelSvc == nil || sub2api.WriteDisabled() {
		return e, errors.New("授权、写入开关或预览已变化，请刷新")
	}
	if o.NeedsQuota && !(a.KeyQuota > 0 && a.KeyQuota <= 1e6) {
		return e, errors.New("请明确新建 Key 的美元额度")
	}
	cost, err := o.liveCost(ctx, d, a.MaxCost)
	if err != nil {
		return e, err
	}
	var importer standbyImporter
	if sub != nil && o.AccountID == 0 {
		client, _, err := resolveChannelKeysAdminClient(ctx, d)
		if err == nil {
			importer, _ = client.(standbyImporter)
		}
		if importer == nil {
			return e, errors.New("缺少独立备用账号导入能力")
		}
	}
	name := supplyName(o.Source)
	key, err := o.lookupKey(ctx, d, o.KeyID, name)
	if err != nil {
		return e, err
	}
	if key == nil && o.KeyID != 0 {
		return e, errors.New("Key 已变化，请同步核对")
	}
	db := d.DB.WithContext(ctx)
	e = storage.OHLaoSupplyEntry{SiteID: o.siteID, SalesGroup: o.target.GroupName, Source: o.Source, ChannelID: o.ChannelID, GroupID: o.GroupID, UpstreamGroup: o.Upstream, MaxCost: a.MaxCost, KeyID: o.KeyID, State: "reserved", History: fmt.Sprintf("%s 已授权 单价 %.6f 最高 %.6f 建Key=%t 建号=%t\n", time.Now().UTC().Format(time.RFC3339), cost, a.MaxCost, a.CreateKey, a.CreateAccount)}
	tx := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&e)
	if tx.Error != nil {
		return e, tx.Error
	}
	fresh := tx.RowsAffected == 1
	if !fresh {
		if err := db.Where("source=?", o.Source).First(&e).Error; err != nil {
			return e, err
		}
		if e.State == "ready" {
			return e, nil
		}
		if e.State == "withdrawn" || e.State == "serving" || e.State == "promoting" {
			return e, errors.New("已撤回，请人工重新审批")
		}
	}
	// Reconcile after timeout with a bounded, read-only context. A previous
	// reservation is never an authorization to repeat an uncertain write.
	verify, cancel := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
	defer cancel()
	audit := d.DB.WithContext(verify)
	review := func(note string) (storage.OHLaoSupplyEntry, error) {
		if err := recordSupply(audit, &e, "review", note); err != nil {
			return e, err
		}
		return e, errors.New(note)
	}
	if key == nil {
		if !fresh || !a.CreateKey || o.Status != "new_key" {
			return review("未查到唯一 Key，保留记录，不重复创建")
		}
		if err := recordSupply(db, &e, "creating_key", name); err != nil {
			return e, err
		}
		req := connector.APIKeyCreateRequest{Name: name, Group: o.Upstream}
		if o.ch.Type == storage.ChannelTypeNewAPI {
			req.Quota = &a.KeyQuota
		}
		if o.UpstreamID > 0 {
			req.GroupID = &o.UpstreamID
		}
		created, _ := d.ChannelSvc.CreateAPIKey(ctx, o.ChannelID, req)
		key, err = o.lookupKey(verify, d, 0, name)
		if err != nil || key == nil {
			return review("建 Key 结果待核，请按记录名称核对")
		}
		if created != nil && created.ID == key.ID && isPlaintextAPIKey(created.Key) {
			key.Key = created.Key
		}
	}
	if e.KeyID > 0 && key.ID != e.KeyID {
		return review("Key 编号已变化")
	}
	e.KeyID = key.ID
	if err := recordSupply(audit, &e, "key_verified", fmt.Sprintf("Key #%d", e.KeyID)); err != nil {
		return e, err
	}
	secret := o.keySecret(verify, d, key)
	if !isPlaintextAPIKey(secret) {
		return review("无法可靠确认 Key 身份")
	}
	if site != nil {
		id, err := site.standby(ctx, verify, db, &e, o, secret, fresh && a.CreateAccount)
		if err != nil {
			return review(err.Error())
		}
		e.AccountID = id
		err = recordSupply(audit, &e, "ready", fmt.Sprintf("NewAPI 备用渠道 #%d，已核实停用，未放量", id))
		return e, err
	}
	id, err := o.lookupAccount(verify, sub, secret)
	if err != nil || o.AccountID > 0 && id != o.AccountID {
		return review("账号身份或模型变化，请复核")
	}
	if id == 0 {
		if !fresh || !a.CreateAccount || importer == nil {
			return review("账号结果待核，不重复建号")
		}
		if err := recordSupply(db, &e, "importing", name); err != nil {
			return e, err
		}
		req := buildSub2APICreateAccountRequest(o.ch, key.ID, o.Upstream, name, secret, &channelKeySub2APIAccountInput{Name: name, Platform: o.target.Platform, BaseURL: o.ch.SiteURL, Priority: 40, RateMultiplier: &cost})
		mapping := map[string]string{}
		for _, m := range o.Covered {
			mapping[m] = m
		}
		req.Credentials["model_mapping"] = mapping
		// The authoritative result is the read-back, even on transport timeout.
		_ = importer.ImportStandby(ctx, req, o.Source)
		id, err = o.lookupAccount(verify, sub, secret)
		if err != nil || id == 0 {
			return review("导入结果待核，请按账号名与 Key 核对，不重复创建")
		}
		var assigned bool
		if err := sub.QueryRowContext(verify, `select exists(select 1 from account_groups where account_id=$1)`, id).Scan(&assigned); err != nil || assigned {
			return review("新账号存在意外分组或无法核对，请人工处理")
		}
	}
	e.AccountID = id
	err = recordSupply(audit, &e, "ready", fmt.Sprintf("备用账号 #%d，未授权放量，撤回只移除备用标记", id))
	return e, err
}
func supplyEnroll(c *gin.Context, d *Deps) {
	var a supplyConsent
	if c.ShouldBindJSON(&a) != nil || a.GroupID <= 0 || a.ChannelID == 0 || a.MaxCost <= 0 || len(a.Source) != 64 || a.Revision == "" {
		fail(c, 400, errors.New("缺少供应商、目标组、成本上限或预览"))
		return
	}
	if rejectIfSub2WriteDisabled(c) {
		return
	}
	supplyMu.Lock()
	defer supplyMu.Unlock()
	ctx := c.Request.Context()
	sub, err := openSub2DB(ctx)
	if err != nil {
		fail(c, 502, err)
		return
	}
	offers, err := scanSupply(ctx, d, sub, a.GroupID)
	if err != nil {
		fail(c, 502, err)
		return
	}
	for _, o := range offers {
		if o.Source == a.Source {
			e, err := provisionSupply(ctx, d, sub, nil, o, a)
			if err != nil {
				fail(c, 409, err)
				return
			}
			invalidateChannelRelatedCaches(ctx, d, a.ChannelID)
			c.JSON(200, gin.H{"data": e})
			return
		}
	}
	fail(c, 409, errors.New("货源已变化，请刷新"))
}
func supplyWithdraw(c *gin.Context, d *Deps) {
	var a supplyConsent
	if c.ShouldBindJSON(&a) != nil || a.GroupID <= 0 || a.ChannelID == 0 || len(a.Source) != 64 {
		fail(c, 400, errors.New("缺少货源信息"))
		return
	}
	supplyMu.Lock()
	defer supplyMu.Unlock()
	db := d.DB.WithContext(c.Request.Context())
	var e storage.OHLaoSupplyEntry
	if err := db.Where("site_id=0 and source=? and group_id=? and channel_id=? and state='ready'", a.Source, a.GroupID, a.ChannelID).First(&e).Error; err != nil {
		fail(c, 409, errors.New("备用记录已变化"))
		return
	}
	if err := recordSupply(db, &e, "withdrawn", "已撤回，保留账号和共享 Key"); err != nil {
		fail(c, 500, err)
		return
	}
	invalidateChannelRelatedCaches(c.Request.Context(), d, a.ChannelID)
	c.JSON(200, gin.H{"data": e})
}

func (o supplyOffer) keySecret(ctx context.Context, d *Deps, key *connector.APIKey) string {
	raw := key.Key
	if !isPlaintextAPIKey(raw) {
		revealed, err := d.ChannelSvc.RevealAPIKey(ctx, o.ChannelID, key.ID)
		if err != nil {
			return ""
		}
		raw = revealed
	}
	return normalizeChannelAPIKeySecret(o.ch.Type, raw)
}
