package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type channelOwnerKey struct{}

// Scheduled passes use the same boundaries as manual sync. An offline
// connector fails its own pass only.
func ForEachChannelInstance(ctx context.Context, d *Deps, run func(context.Context) error) error {
	sites, err := d.OwnedSites.List()
	if err != nil {
		return err
	}
	targets := billingInstances(sites)
	if len(targets) == 0 {
		targets["main"] = nil
	}
	var errs []error
	for owner := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := run(context.WithValue(ctx, channelOwnerKey{}, owner)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func contextOwner(ctx context.Context) string {
	if id, ok := ctx.Value(channelOwnerKey{}).(string); ok {
		return id
	}
	return "main"
}
func requestOwner(c *gin.Context) string { return contextOwner(c.Request.Context()) }
func requestRows(c *gin.Context, d *Deps) *gorm.DB {
	return storage.InstanceRows(d.DB.WithContext(c.Request.Context()), requestOwner(c))
}

// AssignLegacyChannels runs before workers start. Never reassign an existing
// owner on a later restart, even when its site is disabled or removed.
func AssignLegacyChannels(d *Deps) error {
	var unowned []uint
	if err := d.DB.Model(&storage.Channel{}).Where("instance_id = ''").Pluck("id", &unowned).Error; err != nil || len(unowned) == 0 {
		return err
	}
	sites, err := d.OwnedSites.List()
	if err != nil {
		return err
	}
	instances := billingInstances(sites)
	fallback := "main"
	if len(instances) == 1 {
		for key := range instances {
			fallback = key
		}
	}
	// Prefer unambiguous pre-existing ownership evidence over the historical
	// default. A multi-target connector is not copied to another workspace.
	owners := map[uint]string{}
	remember := func(id uint, owner string) {
		if id == 0 {
			return
		}
		if prior, ok := owners[id]; ok && prior != owner {
			owners[id] = fallback
			return
		}
		owners[id] = owner
	}
	for i := range sites {
		if !ownedSiteIsPool(&sites[i]) {
			continue
		}
		for _, b := range sites[i].GatewayBindings {
			if _, ok := instances[b.InstanceID]; ok {
				remember(b.ChannelID, b.InstanceID)
			}
		}
	}
	var entries []storage.OHLaoSupplyEntry
	if err := d.DB.Select("site_id, channel_id").Where("state IN ?", []string{"ready", "serving"}).Find(&entries).Error; err != nil {
		return err
	}
	for _, e := range entries {
		owner := "main"
		if e.SiteID > 0 {
			owner = ownedInstanceID(e.SiteID)
		}
		remember(e.ChannelID, owner)
	}
	return d.DB.Transaction(func(tx *gorm.DB) error {
		for _, id := range unowned {
			owner := owners[id]
			if owner == "" {
				owner = fallback
			}
			if err := tx.Model(&storage.Channel{}).Where("id = ? AND instance_id = ''", id).UpdateColumn("instance_id", owner).Error; err != nil {
				return err
			}
			if owner != "main" {
				if err := tx.Model(&storage.OHLaoUpstreamKeySnapshot{}).Where("channel_id = ?", id).UpdateColumns(map[string]any{
					"linked_account_ids_json": "[]", "linked_group_ids_json": "[]", "linked_credentials_json": "{}", "standby_group_ids_json": "[]", "standby_approved": false,
					"health_flag": gorm.Expr("CASE WHEN health_flag IN ('disabled','removed') THEN health_flag ELSE 'ok' END"),
				}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// Resolve the target once per request. Protocol, display name, host and a
// matching key ID never establish ownership. Both API prefixes use this guard.
func guardChannelInstance(d *Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := strings.TrimPrefix(strings.TrimPrefix(c.FullPath(), "/monitor"), "/api/")
		if strings.HasPrefix(path, "owned-sites/:id/newapi") && !strings.HasSuffix(path, "test-connection") {
			if target := c.GetHeader("X-OPS-Instance"); target != "" && target != "site:"+c.Param("id") {
				fail(c, 409, errors.New("请求的主站与当前实例不一致"))
				c.Abort()
			}
			return
		}
		switch {
		case path == "channels", path == "announcements", path == "rate-changes", path == "monitor-logs", path == "ohlao/quick-bootstrap",
			strings.HasPrefix(path, "channels/"), strings.HasPrefix(path, "dashboard/"), strings.HasPrefix(path, "ohlao/key-hub/"),
			strings.HasPrefix(path, "ohlao/upstream-models"), strings.HasPrefix(path, "ohlao/recharge-ledger"):
		default:
			// Never forward a NewAPI workspace read to Sub2API's own ledger,
			// scheduler or customer data. System telemetry is global.
			if strings.HasPrefix(c.GetHeader("X-OPS-Instance"), "site:") && strings.HasPrefix(path, "ohlao/") && !strings.HasPrefix(path, "ohlao/system/") && !strings.HasPrefix(path, "ohlao/telemetry/") {
				fail(c, 409, errors.New("请求的数据源与当前主站不一致"))
				c.Abort()
			}
			return
		}
		var sites []storage.OwnedSite
		if d.OwnedSites != nil {
			var err error
			sites, err = d.OwnedSites.List()
			if err != nil {
				fail(c, 500, err)
				c.Abort()
				return
			}
		}
		targets := billingInstances(sites)
		owner := c.GetHeader("X-OPS-Instance")
		if len(targets) == 0 {
			// Legacy upstream-only installations and initial setup.
			targets["main"] = nil
			if owner == "unconfigured" {
				owner = "main"
			}
		}
		if owner == "" && len(targets) == 1 {
			for id := range targets {
				owner = id
			}
		}
		if _, ok := targets[owner]; !ok {
			fail(c, http.StatusConflict, errors.New("请指定已启用的主站"))
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), channelOwnerKey{}, owner))
		c.Request.Header.Set("X-OPS-Instance", owner)
		for _, param := range []string{"id", "channel_id"} {
			if c.Param(param) == "" {
				continue
			}
			id, err := uintParam(c, param)
			if err != nil {
				fail(c, 400, err)
				c.Abort()
				return
			}
			ch, err := d.Channels.ForInstance(owner).FindByID(id)
			if err != nil {
				fail(c, 404, errors.New("当前主站没有此渠道"))
				c.Abort()
				return
			}
			// Check before any linked account or gateway side effects.
			if keyID, err := strconv.ParseInt(c.Param("key_id"), 10, 64); err == nil && !ch.AllowsKey(keyID) {
				fail(c, 404, errors.New("当前渠道未分配此 Key"))
				c.Abort()
				return
			}
		}
	}
}

// A NewAPI target is a channel, not a Sub2API account. Only durable,
// site-qualified bindings or approved supply entries count as a link.
type upstreamKeyRef struct {
	channel uint
	key     int64
}
type newAPIKeyLink struct {
	Channels         []int64                 `json:"linked_channel_ids,omitempty"`
	LinkedChannels   []newAPILinkedChannel   `json:"linked_newapi_channels,omitempty"`
	SuggestedChannel *newAPISuggestedChannel `json:"suggested_newapi_channel,omitempty"`
	SalesGroups      []string                `json:"sales_groups,omitempty"`
	Ready            bool                    `json:"standby_ready,omitempty"`
	groups           []int64
}

func newAPIKeyLinks(ctx context.Context, d *Deps) (map[upstreamKeyRef]newAPIKeyLink, error) {
	owner := contextOwner(ctx)
	links := map[upstreamKeyRef]newAPIKeyLink{}
	if owner == "main" {
		return links, nil
	}
	add := func(ch uint, key, target int64, group int64, rawGroups string, ready bool, matchSource string, claimed bool) {
		if ch == 0 || key <= 0 || target <= 0 {
			return
		}
		ref := upstreamKeyRef{ch, key}
		link := links[ref]
		parsedGroups := splitNewAPIList(rawGroups)
		if !slices.Contains(link.Channels, target) {
			link.Channels = append(link.Channels, target)
		}
		if group > 0 && !slices.Contains(link.groups, group) {
			link.groups = append(link.groups, group)
		}
		for _, name := range parsedGroups {
			if name != "" && !slices.Contains(link.SalesGroups, name) {
				link.SalesGroups = append(link.SalesGroups, name)
			}
		}
		upsertLinkedNewAPIChannel(&link, newAPILinkedChannel{
			ID:          target,
			Groups:      parsedGroups,
			MatchSource: matchSource,
			Claimed:     claimed,
		})
		link.Ready = link.Ready || ready
		links[ref] = link
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(owner, "site:"), 10, 64)
	if err != nil {
		return nil, err
	}
	var entries []storage.OHLaoSupplyEntry
	if err := storage.InstanceRows(d.DB.WithContext(ctx), owner).Where("site_id = ? AND state IN ?", id, []string{"ready", "serving"}).Order("source").Find(&entries).Error; err != nil {
		return nil, err
	}
	for _, e := range entries {
		claimed := strings.HasPrefix(e.Source, newAPIManualClaimPrefix)
		sourceLabel := "货源接入"
		if claimed {
			sourceLabel = "已认领"
		}
		add(e.ChannelID, e.KeyID, e.AccountID, e.GroupID, e.SalesGroup, e.State == "ready", sourceLabel, claimed)
	}
	sites, err := d.OwnedSites.List()
	if err != nil {
		return nil, err
	}
	for i := range sites {
		if !sites[i].Enabled || !ownedSiteIsPool(&sites[i]) {
			continue
		}
		for _, b := range sites[i].GatewayBindings {
			if b.InstanceID == owner {
				add(b.ChannelID, b.UpstreamKeyID, b.TargetID, 0, "", false, "核账绑定", false)
			}
		}
	}
	return links, nil
}
