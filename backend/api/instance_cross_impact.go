package api

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type crossGatewayChannelImpact struct {
	ChannelID          uint     `json:"channel_id"`
	ChannelName        string   `json:"channel_name"`
	Host               string   `json:"host"`
	LastBalance        *float64 `json:"last_balance,omitempty"`
	MonitorEnabled     bool     `json:"monitor_enabled"`
	Sub2AccountCount   int      `json:"sub2_account_count"`
	Sub2Groups         []string `json:"sub2_groups"`
	NewAPIChannelCount int      `json:"newapi_channel_count"`
	NewAPISites        []string `json:"newapi_sites"`
	NewAPIGroups       []string `json:"newapi_groups"`
	DualShared         bool     `json:"dual_shared"`
}

func getInstancesCrossImpact(c *gin.Context, d *Deps) {
	if d == nil || d.Channels == nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"items": []crossGatewayChannelImpact{}, "dual_shared_count": 0}})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	channels, err := d.Channels.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	// 1. Gather Sub2API account -> groups by normalized upstream host.
	type hostSub2 struct {
		accounts int
		groups   map[string]bool
	}
	sub2ByHost := map[string]*hostSub2{}
	if subDB, err := openSub2DB(ctx); err == nil {
		rows, qErr := subDB.QueryContext(ctx, `
			SELECT coalesce(a.credentials->>'base_url', ''), coalesce(g.name, ''), a.id
			FROM accounts a
			LEFT JOIN account_groups ag ON ag.account_id = a.id
			LEFT JOIN groups g ON g.id = ag.group_id AND g.deleted_at IS NULL
			WHERE a.deleted_at IS NULL AND a.status = 'active'
		`)
		if qErr == nil {
			seenAcc := map[string]map[int64]bool{}
			for rows.Next() {
				var baseURL, grp string
				var accID int64
				if rows.Scan(&baseURL, &grp, &accID) != nil {
					continue
				}
				host := extractOHLaoHost(baseURL)
				if host == "" {
					continue
				}
				entry := sub2ByHost[host]
				if entry == nil {
					entry = &hostSub2{groups: map[string]bool{}}
					sub2ByHost[host] = entry
				}
				if seenAcc[host] == nil {
					seenAcc[host] = map[int64]bool{}
				}
				if !seenAcc[host][accID] {
					seenAcc[host][accID] = true
					entry.accounts++
				}
				if strings.TrimSpace(grp) != "" {
					entry.groups[strings.TrimSpace(grp)] = true
				}
			}
			_ = rows.Close()
		}
	}

	// 2. Gather NewAPI active channels -> sales groups by normalized upstream host across all NewAPI sites.
	type hostNewAPI struct {
		channels int
		sites    map[string]bool
		groups   map[string]bool
	}
	newapiByHost := map[string]*hostNewAPI{}
	if d.OwnedSites != nil {
		sites, _ := d.OwnedSites.List()
		for i := range sites {
			site := sites[i]
			if !activeNewAPISite(&site) {
				continue
			}
			cred, cErr := resolveNewAPISiteCredential(d, &site, "", "")
			if cErr != nil {
				continue
			}
			var chs []ownedSiteNewAPIChannel
			if cred.HasDB() {
				if db, dbErr := openNewAPIInstanceDBForDSN(ctx, cred.DSN); dbErr == nil {
					chs, _, _ = loadNewAPIChannelsFromDB(ctx, db)
				}
			}
			if len(chs) == 0 && cred.HasAPI() {
				client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(8*time.Second))
				unit, _ := client.fetchStatus(ctx)
				chs, _ = client.listChannels(ctx, unit)
			}
			for _, nch := range chs {
				if nch.Status != 1 {
					continue
				}
				host := extractOHLaoHost(nch.BaseURL)
				if host == "" {
					continue
				}
				entry := newapiByHost[host]
				if entry == nil {
					entry = &hostNewAPI{sites: map[string]bool{}, groups: map[string]bool{}}
					newapiByHost[host] = entry
				}
				entry.channels++
				entry.sites[site.Name] = true
				for _, g := range splitNewAPIList(nch.Group) {
					entry.groups[g] = true
				}
			}
		}
	}

	sortedKeys := func(m map[string]bool) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}

	items := make([]crossGatewayChannelImpact, 0, len(channels))
	dualCount := 0
	seenHost := map[string]bool{}
	for _, ch := range channels {
		host := extractOHLaoHost(ch.SiteURL)
		if host == "" || seenHost[host] {
			continue
		}
		s2 := sub2ByHost[host]
		na := newapiByHost[host]
		if s2 == nil && na == nil {
			continue
		}
		seenHost[host] = true
		item := crossGatewayChannelImpact{
			ChannelID:      ch.ID,
			ChannelName:    ch.Name,
			Host:           host,
			LastBalance:    ch.LastBalance,
			MonitorEnabled: ch.MonitorEnabled,
			Sub2Groups:     []string{},
			NewAPISites:    []string{},
			NewAPIGroups:   []string{},
		}
		if s2 != nil {
			item.Sub2AccountCount = s2.accounts
			item.Sub2Groups = sortedKeys(s2.groups)
		}
		if na != nil {
			item.NewAPIChannelCount = na.channels
			item.NewAPISites = sortedKeys(na.sites)
			item.NewAPIGroups = sortedKeys(na.groups)
		}
		item.DualShared = item.Sub2AccountCount > 0 && item.NewAPIChannelCount > 0
		if item.DualShared {
			dualCount++
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].DualShared != items[j].DualShared {
			return items[i].DualShared
		}
		return (items[i].Sub2AccountCount + items[i].NewAPIChannelCount) > (items[j].Sub2AccountCount + items[j].NewAPIChannelCount)
	})

	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"items":             items,
		"dual_shared_count": dualCount,
	}})
}
