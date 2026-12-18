package api

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

func billingInstances(sites []storage.OwnedSite) map[string]*storage.OwnedSite {
	out := map[string]*storage.OwnedSite{}
	if effectiveSub2APIDSN() != "" {
		out["main"] = nil
	}
	for i := range sites {
		if activeNewAPISite(&sites[i]) {
			out[ownedInstanceID(sites[i].ID)] = &sites[i]
		}
	}
	return out
}

type gatewayTarget struct {
	instance string
	id       int64
}

func validatePoolBindings(d *Deps, site *storage.OwnedSite) error {
	if len(site.GatewayBindings) == 0 {
		return nil
	}
	if !ownedSiteIsPool(site) {
		return errors.New("只有号池可以绑定核账对象")
	}
	sites, err := d.OwnedSites.List()
	if err != nil {
		return err
	}
	instances := billingInstances(sites)
	used := map[gatewayTarget]bool{}
	for i := range sites {
		other := &sites[i]
		if other.ID == site.ID || !ownedSiteIsPool(other) {
			continue
		}
		for _, b := range other.GatewayBindings {
			used[gatewayTarget{b.InstanceID, b.TargetID}] = true
		}
	}
	for _, b := range site.GatewayBindings {
		if _, ok := instances[b.InstanceID]; !ok || b.TargetID <= 0 || b.UpstreamKeyID < 0 || b.UpstreamKeyID > 0 && b.ChannelID == 0 {
			return errors.New("请检查主站、账号或渠道编号，指定 Key 时需同时指定 OPS 渠道")
		}
		if b.ChannelID > 0 {
			if d.Channels == nil {
				return errors.New("渠道列表不可用")
			}
			ch, err := d.Channels.ForInstance(b.InstanceID).FindByID(b.ChannelID)
			if err != nil || b.UpstreamKeyID > 0 && !ch.AllowsKey(b.UpstreamKeyID) {
				return fmt.Errorf("OPS 渠道 #%d 不可用", b.ChannelID)
			}
		}
		target := gatewayTarget{b.InstanceID, b.TargetID}
		if used[target] {
			return fmt.Errorf("%s 的核账对象 #%d 已绑定，请勿重复分配", b.InstanceID, b.TargetID)
		}
		used[target] = true
	}
	return nil
}

// Authoritative links take precedence across all pools. A legacy address may
// only claim an unbound target when the match is unique within this instance.
type poolMatcher struct {
	instance     string
	pool         uint
	assigned     map[int64]uint
	addresses    map[string]uint
	required     map[int64]bool
	ownAddresses map[string]bool
}

func newPoolMatcher(instance string, pool uint, sites []storage.OwnedSite) poolMatcher {
	m := poolMatcher{instance, pool, map[int64]uint{}, map[string]uint{}, map[int64]bool{}, map[string]bool{}}
	for i := range sites {
		s := &sites[i]
		if !ownedSiteIsPool(s) {
			continue
		}
		if len(s.GatewayBindings) > 0 {
			for _, b := range s.GatewayBindings {
				if b.InstanceID != instance {
					continue
				}
				owner := s.ID
				if prev, ok := m.assigned[b.TargetID]; ok && prev != owner {
					owner = 0
				}
				m.assigned[b.TargetID] = owner
				if s.ID == pool {
					m.required[b.TargetID] = true
				}
			}
			continue
		}
		for k := range ownedPoolGatewayHostKeys(s, "") {
			if s.ID == pool {
				m.ownAddresses[k] = true
			}
			owner := s.ID
			if prev, ok := m.addresses[k]; ok && prev != owner {
				owner = 0
			}
			m.addresses[k] = owner
		}
	}
	return m
}
func (m poolMatcher) match(id int64, raw string) (bool, error) {
	if owner, ok := m.assigned[id]; ok {
		if owner == 0 && m.required[id] {
			return false, errors.New("多个号池绑定了相同核账对象，请核对")
		}
		delete(m.required, id)
		return owner == m.pool, nil
	}
	for _, key := range ownedPoolGatewayMatchKeys(raw, false) {
		if owner, ok := m.addresses[key]; ok {
			if owner == 0 && m.ownAddresses[key] {
				return false, errors.New("同一入口匹配多个号池，请按主站和编号明确绑定")
			}
			return owner == m.pool, nil
		}
	}
	return false, nil
}
func loadScopedPoolBilling(ctx context.Context, d *Deps, pool *storage.OwnedSite, instance string, r ohlaoBillingRange) (ownedPoolGatewayBilling, error) {
	var out ownedPoolGatewayBilling
	sites, err := d.OwnedSites.List()
	if err != nil {
		return out, err
	}
	instances := billingInstances(sites)
	if instance == "" && len(instances) == 1 {
		for k := range instances {
			instance = k
		}
	}
	site, ok := instances[instance]
	if !ok {
		return out, errors.New("请选择已配置的核账主站")
	}
	matcher := newPoolMatcher(instance, pool.ID, sites)
	if instance == "main" {
		out, err = loadSub2PoolBilling(ctx, d, matcher, r)
	} else {
		var raw rawNewAPIAnalysisData
		raw, err = readNewAPIBilling(ctx, d, site, r)
		if err == nil {
			out, err = matchNewAPIBilling(raw, matcher)
		}
	}
	out.InstanceID = instance
	if err != nil {
		return out, err
	}
	if len(matcher.required) > 0 {
		return out, errors.New("绑定的渠道或账号未全部找到，请检查主站及编号")
	}
	if out.AccountCount == 0 {
		return out, errors.New("当前主站没有匹配的账号或渠道，请检查号池绑定")
	}
	return out, nil
}

func readNewAPIBilling(ctx context.Context, d *Deps, site *storage.OwnedSite, r ohlaoBillingRange) (rawNewAPIAnalysisData, error) {
	var raw rawNewAPIAnalysisData
	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		return raw, err
	}
	dr := newAPIAnalyticsDateRange{StartTime: r.Start, EndTime: r.End, StartDate: r.StartLabel, EndDate: r.EndLabel}
	if cred.Mode == "api" {
		client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
		raw, err = client.loadAnalysisData(ctx, dr)
	} else {
		db, e := openNewAPIInstanceDBForDSN(ctx, cred.DSN)
		if e != nil {
			return raw, errors.New("NewAPI 主站数据库未连接")
		}
		raw, err = loadNewAPIAnalysisDataFromDB(ctx, db, dr)
	}
	if err != nil || raw.Sampled || raw.QuotaPerUnit <= 0 {
		return raw, errors.New("NewAPI 扣费或用户数据不完整，请缩小时间范围或核对主站连接")
	}
	return raw, nil
}
func matchNewAPIBilling(raw rawNewAPIAnalysisData, m poolMatcher) (ownedPoolGatewayBilling, error) {
	out := ownedPoolGatewayBilling{Source: "newapi", RangeOnly: true}
	ids := map[int64]bool{}
	for _, ch := range raw.Channels {
		ok, err := m.match(ch.ID, ch.BaseURL)
		if err != nil {
			return out, err
		}
		if !ok || ids[ch.ID] {
			continue
		}
		ids[ch.ID] = true
		out.AccountNames = append(out.AccountNames, ch.Name)
	}
	out.AccountCount = int64(len(ids))
	sort.Strings(out.AccountNames)
	var quota int64
	for _, row := range raw.Rows {
		if ids[row.ChannelID] {
			out.Requests += row.CustomerRequests
			quota += row.CustomerQuota
		}
	}
	out.BilledCost = quotaToCurrencyWithUnit(quota, raw.QuotaPerUnit)
	return out, nil
}
