package api

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

// augmentSub2ModelPlazaFromKeys supplements Sub2API's public model plaza with
// the models actually exposed by a group's API key (/v1/models). Some Sub2API
// deployments publish only a subset of models (or omit groups entirely) in
// /api/v1/model-plaza, while the real per-group model list is available from
// the OpenAI-compatible /v1/models endpoint.
func augmentSub2ModelPlazaFromKeys(ctx context.Context, d *Deps, ch *storage.Channel, plaza *connector.ModelPlazaResult) {
	if plaza == nil || ch == nil || d == nil || d.ChannelSvc == nil || ch.Type != storage.ChannelTypeSub2API {
		return
	}
	groups, err := d.ChannelSvc.ListAPIKeyGroups(ctx, ch.ID)
	if err != nil || len(groups) == 0 {
		return
	}
	keys, err := listAllChannelAPIKeys(ctx, d, ch.ID)
	if err != nil || len(keys) == 0 {
		return
	}
	groupKeyID := func(g connector.APIKeyGroup) string {
		if g.ID != nil && *g.ID > 0 {
			return fmt.Sprintf("id:%d", *g.ID)
		}
		return "name:" + strings.ToLower(strings.TrimSpace(g.Name))
	}
	modelKey := func(group, name string) string {
		return strings.ToLower(strings.TrimSpace(group)) + "\x00" + strings.ToLower(strings.TrimSpace(name))
	}
	existing := map[string]bool{}
	for _, item := range plaza.Items {
		existing[modelKey(item.GroupName, item.Name)] = true
	}
	existingByGroup := map[string]int{}
	for _, item := range plaza.Items {
		existingByGroup[strings.ToLower(strings.TrimSpace(item.GroupName))]++
	}

	type targetGroup struct {
		group connector.APIKeyGroup
		key   connector.APIKey
		plat  string
	}
	targets := []targetGroup{}
	for _, g := range groups {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			continue
		}
		// Public plaza already has a rich model list for this group: keep it.
		if existingByGroup[strings.ToLower(name)] >= 5 {
			continue
		}
		var chosen *connector.APIKey
		for i := range keys {
			k := keys[i]
			if !upstreamKeyBelongsToGroup(k, g) {
				continue
			}
			if chosen == nil || (strings.EqualFold(strings.TrimSpace(k.Status), "active") && !strings.EqualFold(strings.TrimSpace(chosen.Status), "active")) {
				copied := k
				chosen = &copied
			}
		}
		if chosen == nil {
			continue
		}
		targets = append(targets, targetGroup{
			group: g,
			key:   *chosen,
			plat:  inferPlatformFromUpstreamGroup(name, g.Description),
		})
	}
	if len(targets) == 0 {
		return
	}

	const workers = 3
	const maxAugmentGroups = 12
	if len(targets) > maxAugmentGroups {
		targets = targets[:maxAugmentGroups]
	}
	sem := make(chan struct{}, workers)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(tg targetGroup) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			plain := normalizeChannelAPIKeySecret(ch.Type, tg.key.Key)
			if !isPlaintextAPIKey(plain) {
				if cached, ok := getOHLaoRevealedAPIKeyEntry(ch.ID, tg.key.ID, time.Now()); ok && isPlaintextAPIKey(cached.plain) {
					plain = cached.plain
				} else {
					revealed, rErr := d.ChannelSvc.RevealAPIKey(reqCtx, ch.ID, tg.key.ID)
					if rErr != nil || strings.TrimSpace(revealed) == "" {
						return
					}
					plain = normalizeChannelAPIKeySecret(ch.Type, revealed)
					if isPlaintextAPIKey(plain) {
						setOHLaoRevealedAPIKeyEntry(ch.ID, tg.key.ID, ohlaoRevealedAPIKeyEntry{
							plain:     plain,
							expiresAt: time.Now().Add(ohlaoRevealedKeyPositiveTTL),
						}, time.Now())
					}
				}
			}
			if !isPlaintextAPIKey(plain) {
				return
			}
			modelIDs, lErr := fetchUpstreamModelsList(reqCtx, tg.plat, ch.SiteURL, plain)
			if lErr != nil || len(modelIDs) == 0 {
				return
			}
			groupName := strings.TrimSpace(tg.group.Name)
			groupIdentity := groupKeyID(tg.group)
			ratio := tg.group.Ratio
			if ratio <= 0 {
				ratio = 1
			}
			mu.Lock()
			added := 0
			for _, id := range modelIDs {
				name := strings.TrimSpace(id)
				if name == "" {
					continue
				}
				mk := modelKey(groupName, name)
				if existing[mk] {
					continue
				}
				existing[mk] = true
				entry := connector.ModelPlazaModel{
					GroupName:   groupName,
					Platform:    tg.plat,
					Name:        name,
					Description: strings.TrimSpace(tg.group.Description),
					Groups:      []string{groupName},
					Pricing:     map[string]any{"group_ratio": ratio, "source": "models_api"},
					Raw: map[string]any{
						"source": "models_api",
						"group":  groupIdentity,
						"model":  name,
					},
				}
				if tg.group.ID != nil && *tg.group.ID > 0 {
					entry.GroupID = *tg.group.ID
				}
				plaza.Items = append(plaza.Items, entry)
				added++
			}
			if added > 0 {
				plaza.Models = len(plaza.Items)
				distinctGroups := map[string]struct{}{}
				for _, it := range plaza.Items {
					if gn := strings.ToLower(strings.TrimSpace(it.GroupName)); gn != "" {
						distinctGroups[gn] = struct{}{}
					}
				}
				if len(distinctGroups) > plaza.Groups {
					plaza.Groups = len(distinctGroups)
				}
			}
			mu.Unlock()
		}(target)
	}
	wg.Wait()
}
