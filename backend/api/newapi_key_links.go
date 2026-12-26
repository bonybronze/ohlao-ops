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

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/newapiadmin"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
)

const newAPIManualClaimPrefix = "manual-claim:"

var openNewAPIKeyLinkDB = openNewAPIInstanceDBForDSN

type newAPIChannelOption struct {
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Type       int64    `json:"type,omitempty"`
	Group      string   `json:"group,omitempty"`
	Groups     []string `json:"groups"`
	Status     int64    `json:"status"`
	BaseURL    string   `json:"base_url,omitempty"`
	Models     string   `json:"models,omitempty"`
	SameDomain bool     `json:"same_domain,omitempty"`
}

type newAPILinkedChannel struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name,omitempty"`
	Status      int64    `json:"status,omitempty"`
	BaseURL     string   `json:"base_url,omitempty"`
	Groups      []string `json:"groups,omitempty"`
	MatchSource string   `json:"match_source,omitempty"`
	Claimed     bool     `json:"claimed,omitempty"`
}

type newAPISuggestedChannel struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Status int64    `json:"status"`
	Groups []string `json:"groups"`
}

type newAPIWorkspaceMeta struct {
	Connected           bool
	Error               string
	SourceMode          string
	KeyReadBlocked      bool
	KeyReadHint         string
	CanWrite            bool
	WriteDisabledReason string
	Channels            []newAPIChannelOption
	Groups              []string
}

type channelKeyNewAPILinkInput struct {
	UpstreamKeyID   int64    `json:"upstream_key_id" binding:"required"`
	NewAPIChannelID int64    `json:"newapi_channel_id"`
	SalesGroups     []string `json:"sales_groups"`
	Unlink          bool     `json:"unlink"`
}

type channelKeyNewAPIPushInput struct {
	UpstreamKeyID int64  `json:"upstream_key_id" binding:"required"`
	Name          string `json:"name"`
	Group         string `json:"group" binding:"required"`
	Models        string `json:"models"`
	BaseURL       string `json:"base_url"`
	Type          int64  `json:"type"`
	Enabled       bool   `json:"enabled"`
	Priority      int64  `json:"priority"`
	Weight        int64  `json:"weight"`
}

func manualClaimSource(siteID, channelID uint, keyID, newAPIChannelID int64) string {
	return fmt.Sprintf("%s%d:%d:%d:%d", newAPIManualClaimPrefix, siteID, channelID, keyID, newAPIChannelID)
}

func upsertLinkedNewAPIChannel(link *newAPIKeyLink, incoming newAPILinkedChannel) {
	if link == nil || incoming.ID <= 0 {
		return
	}
	if !slices.Contains(link.Channels, incoming.ID) {
		link.Channels = append(link.Channels, incoming.ID)
	}
	for _, g := range incoming.Groups {
		if g != "" && !slices.Contains(link.SalesGroups, g) {
			link.SalesGroups = append(link.SalesGroups, g)
		}
	}
	for i := range link.LinkedChannels {
		if link.LinkedChannels[i].ID == incoming.ID {
			cur := &link.LinkedChannels[i]
			if cur.Name == "" && incoming.Name != "" {
				cur.Name = incoming.Name
			}
			if cur.Status == 0 && incoming.Status != 0 {
				cur.Status = incoming.Status
			}
			if cur.BaseURL == "" && incoming.BaseURL != "" {
				cur.BaseURL = incoming.BaseURL
			}
			for _, g := range incoming.Groups {
				if g != "" && !slices.Contains(cur.Groups, g) {
					cur.Groups = append(cur.Groups, g)
				}
			}
			sort.Strings(cur.Groups)
			// Prefer stronger proof labels when merging duplicate references to the same channel.
			if isStrongerNewAPIMatchSource(incoming.MatchSource, cur.MatchSource) {
				cur.MatchSource = incoming.MatchSource
			}
			cur.Claimed = cur.Claimed || incoming.Claimed
			return
		}
	}
	groupsCopy := append([]string(nil), incoming.Groups...)
	sort.Strings(groupsCopy)
	incoming.Groups = groupsCopy
	link.LinkedChannels = append(link.LinkedChannels, incoming)
}

func isStrongerNewAPIMatchSource(next, current string) bool {
	rank := func(s string) int {
		switch s {
		case "精确 key 匹配":
			return 5
		case "掩码 key 匹配":
			return 4
		case "货源接入":
			return 3
		case "已认领":
			return 2
		case "核账绑定":
			return 1
		default:
			return 0
		}
	}
	return rank(next) > rank(current)
}

func parseOwnedSiteIDFromOwner(owner string) (uint, bool) {
	if !strings.HasPrefix(owner, "site:") {
		return 0, false
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(owner, "site:"), 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

func newAPIHostMatchesChannel(ch storage.Channel, rawBaseURL string) bool {
	targetHost := providerHostFromURL(rawBaseURL, "")
	if targetHost == "" {
		return false
	}
	if host := providerHostFromURL(ch.SiteURL, ""); host != "" && host == targetHost {
		return true
	}
	for _, alias := range storage.DecodeChannelURLAliases(ch.URLAliasesJSON) {
		if host := providerHostFromURL(alias, ""); host != "" && host == targetHost {
			return true
		}
	}
	return false
}

func splitNewAPIChannelSecrets(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func loadNewAPIGroupRatiosFromDB(ctx context.Context, db *sql.DB) (map[string]float64, bool) {
	out := map[string]float64{}
	var rawRatio string
	keyCol := newapiadmin.QuoteIdent(db, "key")
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT coalesce(value, '') FROM options WHERE %s = 'GroupRatio' LIMIT 1`, keyCol)).Scan(&rawRatio); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, true
		}
		return out, false
	}
	trimmed := strings.TrimSpace(rawRatio)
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
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && parsed > 0 {
				out[g] = parsed
			}
		}
	}
	return out, true
}

func loadNewAPIChannelsFromDB(ctx context.Context, db *sql.DB) ([]ownedSiteNewAPIChannel, []string, error) {
	grpCol := newapiadmin.QuoteIdent(db, "group")
	keyCol := newapiadmin.QuoteIdent(db, "key")
	hasPriority := true
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, coalesce(name, ''), coalesce(type, 0), coalesce(%s, ''), coalesce(status, 0),
		       coalesce(priority, 0), coalesce(base_url, ''), coalesce(%s, ''), coalesce(models, '')
		FROM channels
		ORDER BY CASE WHEN coalesce(status, 0) = 1 THEN 0 ELSE 1 END ASC, id ASC
	`, grpCol, keyCol))
	if err != nil {
		hasPriority = false
		rows, err = db.QueryContext(ctx, fmt.Sprintf(`
			SELECT id, coalesce(name, ''), coalesce(type, 0), coalesce(%s, ''), coalesce(status, 0),
			       coalesce(base_url, ''), coalesce(%s, ''), coalesce(models, '')
			FROM channels
			ORDER BY CASE WHEN coalesce(status, 0) = 1 THEN 0 ELSE 1 END ASC, id ASC
		`, grpCol, keyCol))
		if err != nil {
			return nil, nil, err
		}
	}
	defer rows.Close()

	channels := make([]ownedSiteNewAPIChannel, 0, 32)
	groupSet := map[string]bool{}
	for rows.Next() {
		var item ownedSiteNewAPIChannel
		var scanErr error
		if hasPriority {
			scanErr = rows.Scan(
				&item.ID, &item.Name, &item.Type, &item.Group, &item.Status,
				&item.Priority, &item.BaseURL, &item.Key, &item.Models,
			)
		} else {
			scanErr = rows.Scan(
				&item.ID, &item.Name, &item.Type, &item.Group, &item.Status,
				&item.BaseURL, &item.Key, &item.Models,
			)
		}
		if scanErr != nil {
			return nil, nil, scanErr
		}
		item.Name = strings.TrimSpace(item.Name)
		item.Group = strings.TrimSpace(item.Group)
		item.BaseURL = strings.TrimSpace(item.BaseURL)
		item.Key = strings.TrimSpace(item.Key)
		item.Models = strings.TrimSpace(item.Models)
		for _, g := range splitNewAPIList(item.Group) {
			groupSet[g] = true
		}
		channels = append(channels, item)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	// Best-effort read of defined NewAPI groups (including empty groups) from options.GroupRatio.
	if ratios, ok := loadNewAPIGroupRatiosFromDB(ctx, db); ok {
		for name := range ratios {
			groupSet[name] = true
		}
	}

	groups := make([]string, 0, len(groupSet))
	for name := range groupSet {
		groups = append(groups, name)
	}
	sort.Strings(groups)
	return channels, groups, nil
}

type newAPILoadedSource struct {
	Channels            []ownedSiteNewAPIChannel
	Groups              []string
	SourceMode          string
	Connected           bool
	Error               string
	KeyReadBlocked      bool
	KeyReadHint         string
	CanWrite            bool
	WriteDisabledReason string
}

func loadNewAPILiveChannels(ctx context.Context, d *Deps, owner string, probeTarget *storage.Channel) newAPILoadedSource {
	out := newAPILoadedSource{SourceMode: "none"}
	siteID, ok := parseOwnedSiteIDFromOwner(owner)
	if !ok || d == nil || d.OwnedSites == nil {
		return out
	}
	site, err := d.OwnedSites.FindByID(siteID)
	if err != nil || !activeNewAPISite(site) {
		if err != nil {
			out.Error = err.Error()
		}
		return out
	}
	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		out.Error = err.Error()
		out.WriteDisabledReason = err.Error()
		return out
	}
	out.CanWrite, out.WriteDisabledReason = canWriteNewAPISite(cred)

	// 1. Prefer direct read-only PostgreSQL when DSN is configured: reads channels + plaintext keys with zero 2FA friction.
	if cred.DSN != "" && openNewAPIKeyLinkDB != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		db, dbErr := openNewAPIKeyLinkDB(dbCtx, cred.DSN)
		if dbErr == nil {
			channels, groups, qErr := loadNewAPIChannelsFromDB(dbCtx, db)
			cancel()
			if qErr == nil {
				out.Channels = channels
				out.Groups = groups
				if cred.HasAPI() {
					out.SourceMode = "hybrid"
				} else {
					out.SourceMode = "db"
				}
				out.Connected = true
				return out
			}
			out.Error = qErr.Error()
		} else {
			cancel()
			out.Error = dbErr.Error()
		}
	}

	// 2. Fallback to NewAPI Admin API (listChannels + /api/group/).
	if cred.BaseURL != "" && (cred.AccessToken != "" || (cred.Username != "" && cred.Password != "")) {
		apiCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		client := newNewAPIAdminClient(site.ID, cred, nil)
		channels, lErr := client.listChannels(apiCtx, newAPIQuotaPerUnit)
		if lErr != nil {
			if out.Error == "" {
				out.Error = lErr.Error()
			}
			return out
		}
		groupSet := map[string]bool{}
		for _, ch := range channels {
			for _, g := range splitNewAPIList(ch.Group) {
				groupSet[g] = true
			}
		}
		_, env, gErr := client.doJSON(apiCtx, http.MethodGet, "/api/group/", nil, true)
		if gErr == nil {
			var names []string
			if json.Unmarshal(env.Data, &names) == nil {
				for _, g := range names {
					if trimmed := strings.TrimSpace(g); trimmed != "" && !strings.Contains(trimmed, ",") {
						groupSet[trimmed] = true
					}
				}
			}
		}
		groups := make([]string, 0, len(groupSet))
		for g := range groupSet {
			groups = append(groups, g)
		}
		sort.Strings(groups)

		// Safe Admin API key probe for older NewAPI versions where POST /api/channel/{id}/key works without 2FA.
		// Stops on the very first 403/SECURITY_PROOF_REQUIRED so NewAPI v1.0 instances never experience request spam.
		if probeTarget != nil {
			probeCtx, probeCancel := context.WithTimeout(apiCtx, 5*time.Second)
			defer probeCancel()
			probed := 0
			triedDetailFallback := false
			for i := range channels {
				if channels[i].Key != "" || !newAPIHostMatchesChannel(*probeTarget, channels[i].BaseURL) {
					continue
				}
				if probed >= 12 || probeCtx.Err() != nil {
					break
				}
				probed++
				status, keyEnv, kErr := client.doJSON(probeCtx, http.MethodPost, fmt.Sprintf("/api/channel/%d/key", channels[i].ID), gin.H{}, true)
				if status == http.StatusForbidden || status == http.StatusUnauthorized || strings.Contains(string(keyEnv.Code), "SECURITY_PROOF_REQUIRED") {
					out.KeyReadBlocked = true
					out.KeyReadHint = "当前 NewAPI 实例禁止 Admin API 直接读取渠道 Key（需二次验证）；可直接在行尾点击「关联」一键认领/推送，或在实例设置补充 PostgreSQL 只读 DSN 实现全自动匹配。"
					break
				}
				if kErr == nil && keyEnv.Success {
					var payload struct {
						Key string `json:"key"`
					}
					if json.Unmarshal(keyEnv.Data, &payload) == nil && strings.TrimSpace(payload.Key) != "" {
						channels[i].Key = strings.TrimSpace(payload.Key)
						continue
					}
				}
				if (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) && !triedDetailFallback {
					triedDetailFallback = true
					_, detEnv, detErr := client.doJSON(probeCtx, http.MethodGet, fmt.Sprintf("/api/channel/%d", channels[i].ID), nil, true)
					if detErr == nil && detEnv.Success {
						var detail struct {
							Key string `json:"key"`
						}
						if json.Unmarshal(detEnv.Data, &detail) == nil && strings.TrimSpace(detail.Key) != "" {
							channels[i].Key = strings.TrimSpace(detail.Key)
							continue
						}
					}
					out.KeyReadBlocked = true
					out.KeyReadHint = "当前 NewAPI Admin API 未返回渠道 Key；可直接在行尾点击「关联」一键认领/推送，或在实例设置补充 PostgreSQL 只读 DSN 实现全自动匹配。"
					break
				}
			}
		}

		out.Channels = channels
		out.Groups = groups
		out.SourceMode = "api"
		out.Connected = true
		out.Error = ""
	}
	return out
}

func enrichNewAPIWorkspaceLinks(
	ctx context.Context,
	d *Deps,
	owner string,
	targetCh storage.Channel,
	upstreamKeys []connector.APIKey,
	keyBySecret map[string]connector.APIKey,
	links map[upstreamKeyRef]newAPIKeyLink,
) newAPIWorkspaceMeta {
	if owner == "main" {
		return newAPIWorkspaceMeta{}
	}
	loaded := loadNewAPILiveChannels(ctx, d, owner, &targetCh)
	byID := make(map[int64]ownedSiteNewAPIChannel, len(loaded.Channels))
	options := make([]newAPIChannelOption, 0, len(loaded.Channels))
	for _, ch := range loaded.Channels {
		byID[ch.ID] = ch
		groups := splitNewAPIList(ch.Group)
		if groups == nil {
			groups = []string{}
		}
		options = append(options, newAPIChannelOption{
			ID:         ch.ID,
			Name:       ch.Name,
			Type:       ch.Type,
			Group:      ch.Group,
			Groups:     groups,
			Status:     ch.Status,
			BaseURL:    ch.BaseURL,
			Models:     ch.Models,
			SameDomain: newAPIHostMatchesChannel(targetCh, ch.BaseURL),
		})
	}
	sort.Slice(options, func(i, j int) bool {
		if options[i].SameDomain != options[j].SameDomain {
			return options[i].SameDomain
		}
		activeI := options[i].Status == 1
		activeJ := options[j].Status == 1
		if activeI != activeJ {
			return activeI
		}
		return options[i].ID < options[j].ID
	})

	// 1. Auto-match any NewAPI channels whose key was readable (PG DSN or legacy Admin API).
	for _, ch := range loaded.Channels {
		secrets := splitNewAPIChannelSecrets(ch.Key)
		if len(secrets) == 0 {
			continue
		}
		groups := splitNewAPIList(ch.Group)
		for _, secret := range secrets {
			baseline := ohlaoAccountKeyBaseline{
				ID:      ch.ID,
				Name:    ch.Name,
				BaseURL: ch.BaseURL,
				APIKey:  secret,
			}
			matchedKey, matched, matchSource := matchUpstreamAPIKey(baseline, upstreamKeys, keyBySecret)
			if !matched || matchedKey.ID <= 0 {
				continue
			}
			ref := upstreamKeyRef{targetCh.ID, matchedKey.ID}
			link := links[ref]
			upsertLinkedNewAPIChannel(&link, newAPILinkedChannel{
				ID:          ch.ID,
				Name:        ch.Name,
				Status:      ch.Status,
				BaseURL:     ch.BaseURL,
				Groups:      groups,
				MatchSource: matchSource,
			})
			links[ref] = link
		}
	}

	// 2. Hydrate durable links (OHLaoSupplyEntry / GatewayBindings) with live NewAPI channel metadata & groups.
	linkedChannelIDsInWorkspace := map[int64]bool{}
	for _, k := range upstreamKeys {
		ref := upstreamKeyRef{targetCh.ID, k.ID}
		link, exists := links[ref]
		if !exists {
			continue
		}
		for i := range link.LinkedChannels {
			lc := &link.LinkedChannels[i]
			linkedChannelIDsInWorkspace[lc.ID] = true
			if live, ok := byID[lc.ID]; ok {
				lc.Name = live.Name
				lc.Status = live.Status
				lc.BaseURL = live.BaseURL
				liveGroups := splitNewAPIList(live.Group)
				for _, g := range liveGroups {
					if g != "" && !slices.Contains(lc.Groups, g) {
						lc.Groups = append(lc.Groups, g)
					}
					if g != "" && !slices.Contains(link.SalesGroups, g) {
						link.SalesGroups = append(link.SalesGroups, g)
					}
				}
				sort.Strings(lc.Groups)
			}
		}
		sort.Slice(link.LinkedChannels, func(i, j int) bool { return link.LinkedChannels[i].ID < link.LinkedChannels[j].ID })
		sort.Slice(link.Channels, func(i, j int) bool { return link.Channels[i] < link.Channels[j] })
		sort.Strings(link.SalesGroups)
		links[ref] = link
	}

	// 3. Compute safe non-destructive 1-click claim suggestions for unlinked keys when same-domain channels exist.
	sameDomainAll := make([]newAPIChannelOption, 0, 4)
	sameDomainFree := make([]newAPIChannelOption, 0, 4)
	for _, opt := range options {
		if !opt.SameDomain {
			continue
		}
		sameDomainAll = append(sameDomainAll, opt)
		if !linkedChannelIDsInWorkspace[opt.ID] {
			sameDomainFree = append(sameDomainFree, opt)
		}
	}
	if len(sameDomainAll) > 0 {
		for _, k := range upstreamKeys {
			ref := upstreamKeyRef{targetCh.ID, k.ID}
			link := links[ref]
			if len(link.Channels) > 0 {
				continue
			}
			var pick *newAPIChannelOption
			switch {
			case len(sameDomainFree) == 1:
				pick = &sameDomainFree[0]
			case len(sameDomainAll) == 1:
				pick = &sameDomainAll[0]
			default:
				// Check if a unique same-domain channel name mentions this key's name or upstream group.
				keyNeedle := strings.ToLower(strings.TrimSpace(k.Name))
				grpNeedle := strings.ToLower(strings.TrimSpace(k.GroupName))
				if grpNeedle == "" {
					grpNeedle = strings.ToLower(strings.TrimSpace(k.Group))
				}
				pool := sameDomainFree
				if len(pool) == 0 {
					pool = sameDomainAll
				}
				matches := make([]newAPIChannelOption, 0, 2)
				for _, cand := range pool {
					hay := strings.ToLower(cand.Name)
					if (keyNeedle != "" && len(keyNeedle) >= 2 && strings.Contains(hay, keyNeedle)) ||
						(grpNeedle != "" && len(grpNeedle) >= 2 && strings.Contains(hay, grpNeedle)) {
						matches = append(matches, cand)
					}
				}
				if len(matches) == 1 {
					pick = &matches[0]
				}
			}
			if pick != nil {
				link.SuggestedChannel = &newAPISuggestedChannel{
					ID:     pick.ID,
					Name:   pick.Name,
					Status: pick.Status,
					Groups: append([]string(nil), pick.Groups...),
				}
				links[ref] = link
			}
		}
	}

	return newAPIWorkspaceMeta{
		Connected:           loaded.Connected,
		Error:               loaded.Error,
		SourceMode:          loaded.SourceMode,
		KeyReadBlocked:      loaded.KeyReadBlocked,
		KeyReadHint:         loaded.KeyReadHint,
		CanWrite:            loaded.CanWrite,
		WriteDisabledReason: loaded.WriteDisabledReason,
		Channels:            options,
		Groups:              loaded.Groups,
	}
}

func enrichNewAPIKeyHubLinks(
	ctx context.Context,
	d *Deps,
	owner string,
	snaps []storage.OHLaoUpstreamKeySnapshot,
	links map[upstreamKeyRef]newAPIKeyLink,
) {
	if owner == "main" || len(snaps) == 0 || d == nil {
		return
	}
	loaded := loadNewAPILiveChannels(ctx, d, owner, nil)
	if !loaded.Connected || len(loaded.Channels) == 0 {
		return
	}
	byID := make(map[int64]ownedSiteNewAPIChannel, len(loaded.Channels))
	hasReadableKeys := false
	for _, ch := range loaded.Channels {
		byID[ch.ID] = ch
		if ch.Key != "" {
			hasReadableKeys = true
		}
	}

	if hasReadableKeys && d.Channels != nil {
		channelMeta := map[uint]storage.Channel{}
		if list, err := d.Channels.ForInstance(owner).List(); err == nil {
			for _, ch := range list {
				channelMeta[ch.ID] = ch
			}
		}
		snapsByChannel := map[uint][]connector.APIKey{}
		secretIndexByChannel := map[uint]map[string]connector.APIKey{}
		now := time.Now()
		for _, s := range snaps {
			k := connector.APIKey{
				ID:        s.UpstreamKeyID,
				Name:      s.KeyName,
				Key:       s.KeyMasked,
				KeyMasked: s.KeyMasked,
			}
			if cached, ok := getOHLaoRevealedAPIKeyEntry(s.ChannelID, s.UpstreamKeyID, now); ok && isPlaintextAPIKey(cached.plain) {
				k.Key = cached.plain
			}
			snapsByChannel[s.ChannelID] = append(snapsByChannel[s.ChannelID], k)
			if secretIndexByChannel[s.ChannelID] == nil {
				secretIndexByChannel[s.ChannelID] = map[string]connector.APIKey{}
			}
			indexAPIKeySecret(secretIndexByChannel[s.ChannelID], k)
		}

		for _, nch := range loaded.Channels {
			secrets := splitNewAPIChannelSecrets(nch.Key)
			if len(secrets) == 0 {
				continue
			}
			groups := splitNewAPIList(nch.Group)
			for chID, keys := range snapsByChannel {
				upCh, ok := channelMeta[chID]
				sameHost := ok && newAPIHostMatchesChannel(upCh, nch.BaseURL)
				for _, secret := range secrets {
					baseline := ohlaoAccountKeyBaseline{
						ID:      nch.ID,
						Name:    nch.Name,
						BaseURL: nch.BaseURL,
						APIKey:  secret,
					}
					matchedKey, matched, matchSource := matchUpstreamAPIKey(baseline, keys, secretIndexByChannel[chID])
					if !matched || matchedKey.ID <= 0 {
						continue
					}
					// Multi-channel hub safety: allow masked-only matches strictly on same-domain channels.
					if matchSource != "精确 key 匹配" && !sameHost {
						continue
					}
					ref := upstreamKeyRef{chID, matchedKey.ID}
					link := links[ref]
					upsertLinkedNewAPIChannel(&link, newAPILinkedChannel{
						ID:          nch.ID,
						Name:        nch.Name,
						Status:      nch.Status,
						BaseURL:     nch.BaseURL,
						Groups:      groups,
						MatchSource: matchSource,
					})
					links[ref] = link
				}
			}
		}
	}

	// Hydrate all links with live NewAPI channel metadata & groups.
	for ref, link := range links {
		for i := range link.LinkedChannels {
			lc := &link.LinkedChannels[i]
			if live, ok := byID[lc.ID]; ok {
				lc.Name = live.Name
				lc.Status = live.Status
				lc.BaseURL = live.BaseURL
				for _, g := range splitNewAPIList(live.Group) {
					if g != "" && !slices.Contains(lc.Groups, g) {
						lc.Groups = append(lc.Groups, g)
					}
					if g != "" && !slices.Contains(link.SalesGroups, g) {
						link.SalesGroups = append(link.SalesGroups, g)
					}
				}
				sort.Strings(lc.Groups)
			}
		}
		sort.Slice(link.LinkedChannels, func(i, j int) bool { return link.LinkedChannels[i].ID < link.LinkedChannels[j].ID })
		sort.Slice(link.Channels, func(i, j int) bool { return link.Channels[i] < link.Channels[j] })
		sort.Strings(link.SalesGroups)
		links[ref] = link
	}
}

func updateChannelKeyNewAPILink(c *gin.Context, d *Deps) {
	owner := requestOwner(c)
	siteID, ok := parseOwnedSiteIDFromOwner(owner)
	if !ok {
		fail(c, http.StatusConflict, errors.New("当前为 Sub2API 主站实例，不支持 NewAPI 渠道关联"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if d == nil || d.DB == nil || d.Channels == nil {
		fail(c, http.StatusInternalServerError, errors.New("service unavailable"))
		return
	}
	ch, err := d.Channels.ForInstance(owner).FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in channelKeyNewAPILinkInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.UpstreamKeyID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("上游密钥 ID 无效"))
		return
	}
	if !ch.AllowsKey(in.UpstreamKeyID) {
		fail(c, http.StatusNotFound, errors.New("当前渠道未分配此 Key"))
		return
	}
	ctx := c.Request.Context()

	if in.Unlink {
		q := d.DB.WithContext(ctx).
			Where("site_id = ? AND channel_id = ? AND key_id = ? AND source LIKE ?", siteID, id, in.UpstreamKeyID, newAPIManualClaimPrefix+"%")
		if in.NewAPIChannelID > 0 {
			q = q.Where("account_id = ?", in.NewAPIChannelID)
		}
		if err := q.Delete(&storage.OHLaoSupplyEntry{}).Error; err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		invalidateChannelRelatedCaches(ctx, d, id)
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"unlinked": true}})
		return
	}

	if in.NewAPIChannelID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("请选择要关联的 NewAPI 渠道"))
		return
	}

	groups := splitNewAPIList(strings.Join(in.SalesGroups, ","))
	channelName := ""
	if len(groups) == 0 {
		loaded := loadNewAPILiveChannels(ctx, d, owner, nil)
		for _, live := range loaded.Channels {
			if live.ID == in.NewAPIChannelID {
				groups = splitNewAPIList(live.Group)
				channelName = live.Name
				break
			}
		}
	}

	entry := storage.OHLaoSupplyEntry{
		SiteID:     siteID,
		SalesGroup: strings.Join(groups, ","),
		Source:     manualClaimSource(siteID, id, in.UpstreamKeyID, in.NewAPIChannelID),
		ChannelID:  id,
		KeyID:      in.UpstreamKeyID,
		AccountID:  in.NewAPIChannelID,
		State:      "serving",
		History:    fmt.Sprintf("密钥工作台手动关联 NewAPI 渠道 #%d", in.NewAPIChannelID),
		UpdatedAt:  time.Now(),
	}
	if err := d.DB.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&entry).Error; err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	invalidateChannelRelatedCaches(ctx, d, id)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"channel_id":   in.NewAPIChannelID,
		"channel_name": channelName,
		"sales_groups": groups,
	}})
}

func pushChannelKeyToNewAPI(c *gin.Context, d *Deps) {
	owner := requestOwner(c)
	siteID, ok := parseOwnedSiteIDFromOwner(owner)
	if !ok {
		fail(c, http.StatusConflict, errors.New("当前为 Sub2API 主站实例，不支持推送至 NewAPI 渠道"))
		return
	}
	id, err := uintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if d == nil || d.DB == nil || d.Channels == nil || d.ChannelSvc == nil || d.OwnedSites == nil {
		fail(c, http.StatusInternalServerError, errors.New("service unavailable"))
		return
	}
	ch, err := d.Channels.ForInstance(owner).FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	var in channelKeyNewAPIPushInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.UpstreamKeyID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("上游密钥 ID 无效"))
		return
	}
	if !ch.AllowsKey(in.UpstreamKeyID) {
		fail(c, http.StatusNotFound, errors.New("当前渠道未分配此 Key"))
		return
	}

	site, err := d.OwnedSites.FindByID(siteID)
	if err != nil || !activeNewAPISite(site) {
		fail(c, http.StatusNotFound, errors.New("当前 NewAPI 实例不可用"))
		return
	}
	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if writable, reason := canWriteNewAPISite(cred); !writable {
		fail(c, http.StatusForbidden, errors.New(reason))
		return
	}

	groups := splitNewAPIList(in.Group)
	if len(groups) == 0 {
		fail(c, http.StatusBadRequest, errors.New("请至少选择一个 NewAPI 销售组"))
		return
	}
	groupJoined := strings.Join(groups, ",")

	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(strings.TrimSpace(ch.SiteURL), "/")
	}
	u, uErr := url.Parse(baseURL)
	if uErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		fail(c, http.StatusBadRequest, errors.New("上游 Base URL 格式无效"))
		return
	}

	ctx := c.Request.Context()
	// Resolve plaintext upstream key cleanly via list + reveal fallback.
	var targetMeta *connector.APIKey
	if allKeys, lErr := listAllChannelAPIKeys(ctx, d, id); lErr == nil {
		for i := range allKeys {
			if allKeys[i].ID == in.UpstreamKeyID {
				copyKey := allKeys[i]
				targetMeta = &copyKey
				break
			}
		}
	}
	plainKey := ""
	if targetMeta != nil {
		plainKey = normalizeChannelAPIKeySecret(ch.Type, targetMeta.Key)
	}
	if !isPlaintextAPIKey(plainKey) {
		revealed, rErr := d.ChannelSvc.RevealAPIKey(ctx, id, in.UpstreamKeyID)
		if rErr != nil {
			fail(c, http.StatusBadRequest, fmt.Errorf("无法读取上游完整密钥: %w", rErr))
			return
		}
		plainKey = normalizeChannelAPIKeySecret(ch.Type, revealed)
	}
	if !isPlaintextAPIKey(plainKey) {
		fail(c, http.StatusBadRequest, errors.New("上游未返回可用明文密钥，无法推送到 NewAPI"))
		return
	}
	setOHLaoRevealedAPIKeyEntry(id, in.UpstreamKeyID, ohlaoRevealedAPIKeyEntry{
		plain:     plainKey,
		expiresAt: time.Now().Add(ohlaoRevealedKeyPositiveTTL),
	}, time.Now())

	name := strings.TrimSpace(in.Name)
	if name == "" {
		label := ""
		if targetMeta != nil {
			label = strings.TrimSpace(targetMeta.Name)
		}
		if label != "" && ch.Name != "" {
			name = fmt.Sprintf("%s · %s", ch.Name, label)
		} else if ch.Name != "" {
			name = ch.Name
		} else {
			name = fmt.Sprintf("Key #%d", in.UpstreamKeyID)
		}
	}

	modelsList := splitNewAPIList(in.Models)
	if len(modelsList) == 0 && d.DB != nil {
		var modelNames []string
		q := d.DB.WithContext(ctx).Model(&storage.UpstreamModel{}).Where("channel_id = ?", id)
		if targetMeta != nil {
			grp := strings.TrimSpace(targetMeta.GroupName)
			if grp == "" {
				grp = strings.TrimSpace(targetMeta.Group)
			}
			if grp != "" {
				_ = q.Where("lower(group_name) = ?", strings.ToLower(grp)).Distinct("model_name").Limit(120).Pluck("model_name", &modelNames).Error
			}
		}
		if len(modelNames) == 0 {
			_ = d.DB.WithContext(ctx).Model(&storage.UpstreamModel{}).Where("channel_id = ?", id).Distinct("model_name").Limit(120).Pluck("model_name", &modelNames).Error
		}
		modelsList = splitNewAPIList(strings.Join(modelNames, ","))
	}
	modelsJoined := strings.Join(modelsList, ",")

	chType := in.Type
	if chType <= 0 {
		chType = 1 // OpenAI-compatible default
	}
	weight := in.Weight
	if weight <= 0 {
		weight = 1
	}
	status := int64(2) // disabled standby by default unless enabled=true
	if in.Enabled {
		status = 1
	}

	client := newNewAPIAdminClient(site.ID, cred, nil)
	body := gin.H{
		"mode": "single",
		"channel": gin.H{
			"name":     name,
			"type":     chType,
			"group":    groupJoined,
			"status":   status,
			"base_url": baseURL,
			"models":   modelsJoined,
			"key":      plainKey,
			"priority": in.Priority,
			"weight":   weight,
		},
	}
	_, env, pErr := client.doJSON(ctx, http.MethodPost, "/api/channel/", body, true)
	if pErr != nil {
		fail(c, http.StatusBadGateway, fmt.Errorf("推送 NewAPI 渠道失败: %w", pErr))
		return
	}

	createdID := extractNewAPICreatedChannelID(env.Data)
	if createdID == 0 {
		if list, lErr := client.listChannels(ctx, newAPIQuotaPerUnit); lErr == nil {
			for _, candidate := range list {
				if candidate.Name == name &&
					strings.TrimRight(candidate.BaseURL, "/") == baseURL &&
					candidate.Status == status &&
					candidate.ID > createdID {
					createdID = candidate.ID
				}
			}
		}
	}

	if createdID > 0 {
		state := "ready"
		if in.Enabled {
			state = "serving"
		}
		entry := storage.OHLaoSupplyEntry{
			SiteID:     siteID,
			SalesGroup: groupJoined,
			Source:     manualClaimSource(siteID, id, in.UpstreamKeyID, createdID),
			ChannelID:  id,
			KeyID:      in.UpstreamKeyID,
			AccountID:  createdID,
			State:      state,
			History:    fmt.Sprintf("密钥工作台一键推送新建 NewAPI 渠道 #%d（%s）", createdID, name),
			UpdatedAt:  time.Now(),
		}
		_ = d.DB.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&entry).Error
	}

	invalidateChannelRelatedCaches(ctx, d, id)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"channel_id":   createdID,
		"name":         name,
		"group":        groupJoined,
		"sales_groups": groups,
		"status":       status,
		"models_count": len(modelsList),
	}})
}

func extractNewAPICreatedChannelID(raw json.RawMessage) int64 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0
	}
	var direct struct {
		ID      int64 `json:"id"`
		Channel struct {
			ID int64 `json:"id"`
		} `json:"channel"`
	}
	if json.Unmarshal(raw, &direct) == nil {
		if direct.ID > 0 {
			return direct.ID
		}
		if direct.Channel.ID > 0 {
			return direct.Channel.ID
		}
	}
	var ids []int64
	if json.Unmarshal(raw, &ids) == nil && len(ids) > 0 && ids[0] > 0 {
		return ids[0]
	}
	return 0
}
