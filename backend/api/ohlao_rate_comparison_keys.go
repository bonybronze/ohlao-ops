package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	channelservice "github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"golang.org/x/sync/singleflight"
)

func buildOHLaoRateMonitorItems(
	ctx context.Context,
	d *Deps,
	channels []storage.Channel,
	accounts []ohlaoAccountKeyBaseline,
	channelIDs map[uint]bool,
) ([]ohlaoRateMonitorItem, []ohlaoRateMonitorError) {
	items := []ohlaoRateMonitorItem{}
	itemErrors := []ohlaoRateMonitorError{}
	type channelAPIKeyResult struct {
		keys       []connector.APIKey
		costFactor float64
		err        error
	}
	keyResults := make(map[uint]channelAPIKeyResult)
	selected := make([]storage.Channel, 0, len(channels))
	var keyResultsMu sync.Mutex
	for _, channel := range channels {
		if !channel.MonitorEnabled {
			continue
		}
		if channel.Type == storage.ChannelTypeThirdPartyMedia || channel.Type == storage.ChannelTypeOllama || channel.Type == storage.ChannelTypeAPICompat || channel.Type == storage.ChannelTypeThirdPartyRelay {
			continue
		}
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		selected = append(selected, channel)
	}
	runChannelBatch(ctx, d, selected, func(channel storage.Channel) {
		channelCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
		defer cancel()
		keys, err := listAllChannelAPIKeys(channelCtx, d, channel.ID)
		factor := 1.0
		if err == nil {
			factor, err = channelQuotaCostFactor(channelCtx, d, channel)
		}
		keyResultsMu.Lock()
		keyResults[channel.ID] = channelAPIKeyResult{keys: keys, costFactor: factor, err: err}
		keyResultsMu.Unlock()
	})

	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()

	for _, channel := range channels {
		if len(channelIDs) > 0 && !channelIDs[channel.ID] {
			continue
		}
		if channel.Type == storage.ChannelTypeThirdPartyMedia || channel.Type == storage.ChannelTypeOllama || channel.Type == storage.ChannelTypeAPICompat || channel.Type == storage.ChannelTypeThirdPartyRelay {
			continue
		}

		keyResult, collected := keyResults[channel.ID]
		if channel.MonitorEnabled && !collected {
			keyResult.err = ctx.Err()
		}
		upstreamKeys, upstreamErr := keyResult.keys, keyResult.err
		if upstreamErr != nil && !connector.IsUnsupportedError(upstreamErr) {
			itemErrors = append(itemErrors, ohlaoRateMonitorError{
				ChannelID:   channel.ID,
				ChannelName: channel.Name,
				Message:     upstreamErr.Error(),
			})
		}
		keyBySecret := make(map[string]connector.APIKey, len(upstreamKeys)*2)
		for _, key := range upstreamKeys {
			indexAPIKeySecret(keyBySecret, key)
		}

		channelAccounts := make([]ohlaoAccountKeyBaseline, 0)
		for _, account := range accounts {
			if len(account.GroupRates) == 0 {
				continue
			}
			// URL matching is the normal path. Exact upstream-key and unique masked-key matching
			// are also authoritative because account IDs and base URLs can change
			// when the Sub2API database is migrated.
			if accountKeyMatchesChannel(channel, account) || (upstreamErr == nil && accountMatchesChannelUpstreamKeys(account, upstreamKeys, keyBySecret)) {
				channelAccounts = append(channelAccounts, account)
			}
		}
		if len(channelAccounts) == 0 {
			continue
		}
		if !channel.MonitorEnabled {
			for _, account := range channelAccounts {
				for _, group := range account.GroupRates {
					items = append(items, baseRateMonitorItem(channel, account, group, "已关闭监控"))
				}
			}
			continue
		}

		if upstreamErr != nil {
			for _, account := range channelAccounts {
				for _, group := range account.GroupRates {
					items = append(items, baseRateMonitorItem(channel, account, group, "上游 key 列表读取失败"))
				}
			}
			continue
		}

		for _, account := range channelAccounts {
			upstreamKey, matched, matchSource := matchUpstreamAPIKey(account, upstreamKeys, keyBySecret)
			for _, group := range account.GroupRates {
				item := baseRateMonitorItem(channel, account, group, "本地 key 未在上游 key 列表找到")
				if matched && upstreamErr == nil {
					item.Matched = true
					item.MatchSource = matchSource
					item.UpstreamKeyID = upstreamKey.ID
					item.UpstreamKeyName = upstreamKey.Name
					item.UpstreamGroup = upstreamAPIKeyGroupName(upstreamKey)
					item.UpstreamGroupDescription = upstreamKey.GroupDescription
					if upstreamKey.GroupRatio > 0 {
						ratio := upstreamKey.GroupRatio
						margin := group.RateMultiplier - ratio
						discountRate := effectiveChannelDiscountRate(channel.DiscountRate)
						quotaCNYRate := effectiveChannelQuotaCNYRate(channel, defaultQuotaCNY)
						exchangeFactor := discountRate
						if localQuotaCNY > 0 {
							exchangeFactor = quotaCNYRate / localQuotaCNY
						}
						effectiveRatio := math.Round(ratio*exchangeFactor*keyResult.costFactor*10000) / 10000
						effectiveMargin := math.Round((group.RateMultiplier-effectiveRatio)*10000) / 10000
						item.UpstreamRatio = &ratio
						item.Margin = &margin
						item.ChannelDiscountRate = discountRate
						item.ChannelQuotaCNYRate = quotaCNYRate
						item.EffectiveUpstreamRatio = &effectiveRatio
						item.EffectiveMargin = &effectiveMargin
					} else {
						item.MatchSource = "已匹配 key，但上游组倍率缺失"
					}
				}
				items = append(items, item)
			}
		}
	}

	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		riskA, riskB := rateMonitorRiskRank(a), rateMonitorRiskRank(b)
		if riskA != riskB {
			return riskA < riskB
		}
		if a.LocalGroup != b.LocalGroup {
			return a.LocalGroup < b.LocalGroup
		}
		if a.ChannelName != b.ChannelName {
			return a.ChannelName < b.ChannelName
		}
		return a.AccountName < b.AccountName
	})
	return items, itemErrors
}

func accountKeyMatchesUpstreamKey(account ohlaoAccountKeyBaseline, keyBySecret map[string]connector.APIKey) bool {
	secret := strings.TrimSpace(account.APIKey)
	if secret == "" {
		return false
	}
	_, ok := keyBySecret[secret]
	return ok
}

func accountMatchesChannelUpstreamKeys(account ohlaoAccountKeyBaseline, upstreamKeys []connector.APIKey, keyBySecret map[string]connector.APIKey) bool {
	_, ok, _ := matchUpstreamAPIKey(account, upstreamKeys, keyBySecret)
	return ok
}

// matchUpstreamAPIKey resolves a local account's API key against upstream keys,
// preferring exact secret matches and falling back to unique masked-prefix/suffix
// fingerprints for upstream panels that never return plaintext keys.
func matchUpstreamAPIKey(
	account ohlaoAccountKeyBaseline,
	upstreamKeys []connector.APIKey,
	keyBySecret map[string]connector.APIKey,
) (connector.APIKey, bool, string) {
	secret := strings.TrimSpace(account.APIKey)
	if secret == "" {
		return connector.APIKey{}, false, ""
	}
	if key, ok := lookupAPIKeyBySecret(keyBySecret, secret); ok {
		return key, true, "精确 key 匹配"
	}
	if len(upstreamKeys) == 0 {
		return connector.APIKey{}, false, ""
	}
	cands := make([]connector.APIKey, 0, 2)
	for _, key := range upstreamKeys {
		if secretMatchesUpstreamMask(secret, key) {
			cands = append(cands, key)
		}
	}
	if len(cands) == 1 {
		return cands[0], true, "掩码 key 匹配"
	}
	if len(cands) > 1 {
		accName := strings.TrimSpace(account.Name)
		if accName != "" {
			named := make([]connector.APIKey, 0, len(cands))
			for _, cand := range cands {
				if strings.EqualFold(strings.TrimSpace(cand.Name), accName) {
					named = append(named, cand)
				}
			}
			if len(named) == 1 {
				return named[0], true, "掩码 key 匹配"
			}
		}
	}
	return connector.APIKey{}, false, ""
}

func indexAPIKeySecret(index map[string]connector.APIKey, key connector.APIKey) {
	if index == nil {
		return
	}
	s := strings.TrimSpace(key.Key)
	if !isPlaintextAPIKey(s) {
		return
	}
	index[s] = key
	if strings.HasPrefix(s, "sk-") && len(s) > 3 {
		index[strings.TrimPrefix(s, "sk-")] = key
	} else {
		index["sk-"+s] = key
	}
}

func lookupAPIKeyBySecret(index map[string]connector.APIKey, secret string) (connector.APIKey, bool) {
	s := strings.TrimSpace(secret)
	if s == "" || len(index) == 0 {
		return connector.APIKey{}, false
	}
	if key, ok := index[s]; ok {
		return key, true
	}
	if strings.HasPrefix(s, "sk-") && len(s) > 3 {
		if key, ok := index[strings.TrimPrefix(s, "sk-")]; ok {
			return key, true
		}
	} else {
		if key, ok := index["sk-"+s]; ok {
			return key, true
		}
	}
	return connector.APIKey{}, false
}

func secretMatchesUpstreamMask(secret string, key connector.APIKey) bool {
	secretVariants := []string{secret}
	if strings.HasPrefix(secret, "sk-") && len(secret) > 3 {
		secretVariants = append(secretVariants, strings.TrimPrefix(secret, "sk-"))
	} else if secret != "" {
		secretVariants = append(secretVariants, "sk-"+secret)
	}
	candidates := []string{
		strings.TrimSpace(key.KeyMasked),
		strings.TrimSpace(key.Key),
		strings.TrimSpace(key.KeyPrefix),
	}
	for idx, raw := range candidates {
		if raw == "" {
			continue
		}
		if idx == 1 && isPlaintextAPIKey(raw) {
			continue
		}
		if pre, suf, masked := splitMaskedAPIKeyPattern(raw); masked {
			for _, candidateSecret := range secretVariants {
				if suf != "" {
					if len(pre) >= 4 && len(suf) >= 3 && len(candidateSecret) >= len(pre)+len(suf) &&
						strings.HasPrefix(candidateSecret, pre) && strings.HasSuffix(candidateSecret, suf) {
						return true
					}
				} else if len(pre) >= 6 && strings.HasPrefix(candidateSecret, pre) {
					return true
				}
			}
			continue
		}
		if len(raw) >= 6 {
			for _, candidateSecret := range secretVariants {
				if strings.HasPrefix(candidateSecret, raw) {
					return true
				}
			}
		}
	}
	return false
}

func splitMaskedAPIKeyPattern(raw string) (prefix, suffix string, masked bool) {
	firstIdx := -1
	lastEnd := -1
	for i, r := range raw {
		if r == '*' || r == '.' || r == '…' {
			if firstIdx == -1 {
				firstIdx = i
			}
			lastEnd = i + len(string(r))
		}
	}
	if firstIdx < 0 {
		return "", "", false
	}
	return raw[:firstIdx], raw[lastEnd:], true
}

func effectiveChannelDiscountRate(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 1
	}
	return v
}

func baseRateMonitorItem(channel storage.Channel, account ohlaoAccountKeyBaseline, group ohlaoSchedulerGroupRate, matchSource string) ohlaoRateMonitorItem {
	defaultQuotaCNY, _, _ := ohlaoQuotaExchangeRates()
	return ohlaoRateMonitorItem{
		ChannelID:             channel.ID,
		ChannelName:           channel.Name,
		ChannelType:           string(channel.Type),
		ChannelURL:            channel.SiteURL,
		ChannelMonitorEnabled: channel.MonitorEnabled,
		ChannelDiscountRate:   effectiveChannelDiscountRate(channel.DiscountRate),
		ChannelQuotaCNYRate:   effectiveChannelQuotaCNYRate(channel, defaultQuotaCNY),
		AccountID:             account.ID,
		AccountName:           account.Name,
		AccountStatus:         account.Status,
		Schedulable:           account.Schedulable,
		RateGuardExempt:       account.RateGuardExempt,
		Platform:              account.Platform,
		BaseURL:               account.BaseURL,
		LocalGroupID:          group.ID,
		LocalGroup:            group.Name,
		LocalRatio:            group.RateMultiplier,
		GuardPaused:           group.GuardPaused,
		KeyTail:               secretTail(account.APIKey),
		MatchSource:           matchSource,
	}
}

type cachedChannelAPIKeysEntry struct {
	keys      []connector.APIKey
	expiresAt time.Time
}

type channelAPIKeysCacheKey struct {
	scope     string
	svc       any
	channelID uint
}

var (
	channelAPIKeysCacheMu sync.RWMutex
	channelAPIKeysCache   = map[channelAPIKeysCacheKey]cachedChannelAPIKeysEntry{}
	channelAPIKeysSF      singleflight.Group
)

const channelAPIKeysCacheTTL = 4 * time.Minute

func init() {
	registerChannelCacheInvalidator(func(_ context.Context, _ *Deps, channelID uint) {
		invalidateChannelAPIKeysCache(channelID)
		ohlaoRevealedAPIKeyCache.mu.Lock()
		defer ohlaoRevealedAPIKeyCache.mu.Unlock()
		for id := range ohlaoRevealedAPIKeyCache.entries {
			if channelID == 0 || id.channelID == channelID {
				delete(ohlaoRevealedAPIKeyCache.entries, id)
			}
		}
	})
}

func invalidateChannelAPIKeysCache(channelID uint) {
	channelAPIKeysCacheMu.Lock()
	defer channelAPIKeysCacheMu.Unlock()
	if channelID == 0 {
		clear(channelAPIKeysCache)
		return
	}
	for k := range channelAPIKeysCache {
		if k.channelID == channelID {
			delete(channelAPIKeysCache, k)
		}
	}
}

func listAllChannelAPIKeys(ctx context.Context, d *Deps, channelID uint) ([]connector.APIKey, error) {
	if d == nil || d.ChannelSvc == nil {
		return nil, errors.New("channel service unavailable")
	}
	// Only cache concrete *channelservice.Service instances (production runtime), keeping test stubs deterministic.
	realSvc, cacheable := d.ChannelSvc.(*channelservice.Service)
	if !cacheable {
		return fetchAllChannelAPIKeysUncached(ctx, d, channelID)
	}

	ch, err := realSvc.Channels.FindByID(channelID)
	if err != nil {
		return nil, err
	}
	cacheKey := channelAPIKeysCacheKey{svc: realSvc, channelID: channelID, scope: fmt.Sprint(ch.AssignedKeyIDs)}
	channelAPIKeysCacheMu.RLock()
	if entry, ok := channelAPIKeysCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		copied := append([]connector.APIKey{}, entry.keys...)
		channelAPIKeysCacheMu.RUnlock()
		return copied, nil
	}
	channelAPIKeysCacheMu.RUnlock()

	sfKey := fmt.Sprintf("%p:%d:%s", realSvc, channelID, cacheKey.scope)
	val, err, _ := channelAPIKeysSF.Do(sfKey, func() (any, error) {
		keys, fErr := fetchAllChannelAPIKeysUncached(ctx, d, channelID)
		if fErr != nil {
			return nil, fErr
		}
		channelAPIKeysCacheMu.Lock()
		channelAPIKeysCache[cacheKey] = cachedChannelAPIKeysEntry{
			keys:      append([]connector.APIKey{}, keys...),
			expiresAt: time.Now().Add(channelAPIKeysCacheTTL),
		}
		channelAPIKeysCacheMu.Unlock()
		return keys, nil
	})
	if err != nil {
		return nil, err
	}
	if keys, ok := val.([]connector.APIKey); ok {
		return append([]connector.APIKey{}, keys...), nil
	}
	return []connector.APIKey{}, nil
}

func fetchAllChannelAPIKeysUncached(ctx context.Context, d *Deps, channelID uint) ([]connector.APIKey, error) {
	const pageSize = 100
	keys := []connector.APIKey{}
	seenIDs := map[int64]bool{}
	complete := false
	for page := 1; page <= 20; page++ {
		res, err := d.ChannelSvc.ListAPIKeys(ctx, channelID, connector.APIKeyQuery{
			Page:     page,
			PageSize: pageSize,
		})
		if err != nil {
			return nil, err
		}
		if res == nil {
			return nil, errors.New("upstream key inventory returned no receipt")
		}
		for _, key := range res.Items {
			if key.ID <= 0 || seenIDs[key.ID] {
				return nil, errors.New("upstream key inventory contains invalid or repeated key IDs")
			}
			seenIDs[key.ID] = true
			keys = append(keys, key)
		}
		if len(res.Items) == 0 {
			if res.Total > int64(len(keys)) {
				return nil, errors.New("upstream key inventory ended before its reported total")
			}
			complete = true
			break
		}
		if res.Pages > 0 && page >= res.Pages {
			if res.Total > int64(len(keys)) {
				return nil, errors.New("upstream key inventory page count contradicts its reported total")
			}
			complete = true
			break
		}
		if res.Total > 0 && int64(len(keys)) >= res.Total {
			complete = true
			break
		}
	}
	if !complete {
		return nil, errors.New("upstream key inventory exceeded the page limit; deletion detection skipped")
	}
	hydrateMaskedChannelAPIKeys(ctx, d, channelID, keys)
	if d.Rates != nil {
		if rates, err := d.Rates.ListByChannel(channelID); err == nil {
			applyKeyGroupSnapshots(keys, rates)
		}
	}
	return keys, nil
}

func applyKeyGroupSnapshots(keys []connector.APIKey, rates []storage.RateSnapshot) {
	byID := make(map[int64]storage.RateSnapshot, len(rates))
	byName := make(map[string]storage.RateSnapshot, len(rates))
	for _, rate := range rates {
		if rate.UpstreamGroupID > 0 {
			byID[rate.UpstreamGroupID] = rate
		}
		byName[strings.ToLower(strings.TrimSpace(rate.ModelName))] = rate
	}
	for i := range keys {
		key := &keys[i]
		rate, ok := byName[strings.ToLower(upstreamAPIKeyGroupName(*key))]
		if key.GroupID != nil && *key.GroupID > 0 {
			rate, ok = byID[*key.GroupID]
		}
		if !ok {
			continue
		}
		key.GroupName = strings.TrimSpace(rate.ModelName)
		if key.GroupRatio <= 0 {
			key.GroupRatio = rate.Ratio
		}
		if key.GroupDescription == "" {
			key.GroupDescription = strings.TrimSpace(rate.Description)
		}
	}
}

const (
	ohlaoRevealedKeyPositiveTTL     = 6 * time.Hour
	ohlaoRevealedKeyNegativeTTL     = 30 * time.Minute
	ohlaoRevealedKeyMaxCacheEntries = 4096
	ohlaoRevealedKeyProbeTimeout    = 1500 * time.Millisecond
	ohlaoRevealedKeyRevealWorkers   = 4
)

type ohlaoChannelKeyID struct {
	channelID uint
	keyID     int64
}

type ohlaoRevealedAPIKeyEntry struct {
	plain       string
	unavailable bool
	expiresAt   time.Time
}

var ohlaoRevealedAPIKeyCache = struct {
	mu                      sync.RWMutex
	entries                 map[ohlaoChannelKeyID]ohlaoRevealedAPIKeyEntry
	channelUnsupportedUntil map[uint]time.Time
}{
	entries:                 make(map[ohlaoChannelKeyID]ohlaoRevealedAPIKeyEntry),
	channelUnsupportedUntil: make(map[uint]time.Time),
}

func resetOHLaoRevealedAPIKeyCacheForTest() {
	ohlaoRevealedAPIKeyCache.mu.Lock()
	ohlaoRevealedAPIKeyCache.entries = make(map[ohlaoChannelKeyID]ohlaoRevealedAPIKeyEntry)
	ohlaoRevealedAPIKeyCache.channelUnsupportedUntil = make(map[uint]time.Time)
	ohlaoRevealedAPIKeyCache.mu.Unlock()
}

func isPlaintextAPIKey(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	return !strings.Contains(s, "*") && !strings.Contains(s, "...") && !strings.Contains(s, "…")
}

func isRevealUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	return connector.IsUnsupportedError(err) || strings.Contains(err.Error(), "未返回完整密钥")
}

func getOHLaoRevealedAPIKeyEntry(channelID uint, keyID int64, now time.Time) (ohlaoRevealedAPIKeyEntry, bool) {
	ohlaoRevealedAPIKeyCache.mu.RLock()
	entry, ok := ohlaoRevealedAPIKeyCache.entries[ohlaoChannelKeyID{channelID: channelID, keyID: keyID}]
	ohlaoRevealedAPIKeyCache.mu.RUnlock()
	if !ok || !entry.expiresAt.After(now) {
		return ohlaoRevealedAPIKeyEntry{}, false
	}
	return entry, true
}

func isChannelRevealUnsupported(channelID uint, now time.Time) bool {
	ohlaoRevealedAPIKeyCache.mu.RLock()
	until, ok := ohlaoRevealedAPIKeyCache.channelUnsupportedUntil[channelID]
	ohlaoRevealedAPIKeyCache.mu.RUnlock()
	return ok && until.After(now)
}

func markChannelRevealUnsupported(channelID uint, now time.Time) {
	ohlaoRevealedAPIKeyCache.mu.Lock()
	ohlaoRevealedAPIKeyCache.channelUnsupportedUntil[channelID] = now.Add(ohlaoRevealedKeyNegativeTTL)
	ohlaoRevealedAPIKeyCache.mu.Unlock()
}

func setOHLaoRevealedAPIKeyEntry(channelID uint, keyID int64, entry ohlaoRevealedAPIKeyEntry, now time.Time) {
	ohlaoRevealedAPIKeyCache.mu.Lock()
	defer ohlaoRevealedAPIKeyCache.mu.Unlock()
	for k, v := range ohlaoRevealedAPIKeyCache.entries {
		if !v.expiresAt.After(now) {
			delete(ohlaoRevealedAPIKeyCache.entries, k)
		}
	}
	if len(ohlaoRevealedAPIKeyCache.entries) >= ohlaoRevealedKeyMaxCacheEntries {
		var oldestKey ohlaoChannelKeyID
		var oldestTime time.Time
		first := true
		for k, v := range ohlaoRevealedAPIKeyCache.entries {
			if first || v.expiresAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.expiresAt
				first = false
			}
		}
		if !first {
			delete(ohlaoRevealedAPIKeyCache.entries, oldestKey)
		}
	}
	ohlaoRevealedAPIKeyCache.entries[ohlaoChannelKeyID{channelID: channelID, keyID: keyID}] = entry
}

// hydrateMaskedChannelAPIKeys resolves masked keys returned by /api/v1/keys via
// /api/v1/keys/{id} with a dual-state TTL cache and probe-first short circuit
// so hashed upstreams never trigger a storm of futile single-key lookups.
func hydrateMaskedChannelAPIKeys(ctx context.Context, d *Deps, channelID uint, keys []connector.APIKey) {
	if d == nil || d.ChannelSvc == nil || len(keys) == 0 || ctx.Err() != nil {
		return
	}
	now := time.Now()
	pending := make([]int, 0)
	for i := range keys {
		if isPlaintextAPIKey(keys[i].Key) || keys[i].ID <= 0 {
			continue
		}
		if entry, ok := getOHLaoRevealedAPIKeyEntry(channelID, keys[i].ID, now); ok {
			if !entry.unavailable && entry.plain != "" {
				keys[i].Key = entry.plain
			}
			continue
		}
		pending = append(pending, i)
	}
	if len(pending) == 0 || isChannelRevealUnsupported(channelID, now) {
		return
	}

	probeReveal := func(idx int) (plain string, unsupported bool, transientErr bool) {
		probeCtx, cancel := context.WithTimeout(ctx, ohlaoRevealedKeyProbeTimeout)
		defer cancel()
		raw, err := d.ChannelSvc.RevealAPIKey(probeCtx, channelID, keys[idx].ID)
		now := time.Now()
		trimmed := strings.TrimSpace(raw)
		if err == nil && isPlaintextAPIKey(trimmed) {
			setOHLaoRevealedAPIKeyEntry(channelID, keys[idx].ID, ohlaoRevealedAPIKeyEntry{
				plain:     trimmed,
				expiresAt: now.Add(ohlaoRevealedKeyPositiveTTL),
			}, now)
			return trimmed, false, false
		}
		if (err == nil && trimmed == "") || isRevealUnsupportedError(err) {
			setOHLaoRevealedAPIKeyEntry(channelID, keys[idx].ID, ohlaoRevealedAPIKeyEntry{
				unavailable: true,
				expiresAt:   now.Add(ohlaoRevealedKeyNegativeTTL),
			}, now)
			return "", true, false
		}
		return "", false, true
	}

	// Probe one key first to detect hashed-only upstreams before fanning out.
	firstPlain, unsupported, transientErr := probeReveal(pending[0])
	if unsupported {
		markChannelRevealUnsupported(channelID, time.Now())
		return
	}
	if transientErr {
		return
	}
	if firstPlain != "" {
		keys[pending[0]].Key = firstPlain
	}
	if len(pending) == 1 || ctx.Err() != nil {
		return
	}

	rest := pending[1:]
	results := make([]string, len(rest))
	sem := make(chan struct{}, ohlaoRevealedKeyRevealWorkers)
	var wg sync.WaitGroup
	for pos, keyIdx := range rest {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(pos, keyIdx int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			plain, _, _ := probeReveal(keyIdx)
			if plain != "" {
				results[pos] = plain
			}
		}(pos, keyIdx)
	}
	wg.Wait()
	for pos, plain := range results {
		if plain != "" {
			keys[rest[pos]].Key = plain
		}
	}
}

func accountKeyMatchesChannel(channel storage.Channel, account ohlaoAccountKeyBaseline) bool {
	accountHost := normalizeOHLaoHost(extractOHLaoHost(account.BaseURL))
	channelHosts := channelMatchHosts(channel)
	for _, channelHost := range channelHosts {
		if channelHost != "" && accountHost != "" && (channelHost == accountHost || strings.HasSuffix(channelHost, "."+accountHost) || strings.HasSuffix(accountHost, "."+channelHost)) {
			return true
		}
	}

	channelNeedle := compactOHLaoText(channel.Name + " " + strings.Join(channelHosts, " "))
	accountHaystack := compactOHLaoText(account.Name + " " + account.BaseURL)
	return len(channelNeedle) > 3 && strings.Contains(accountHaystack, channelNeedle)
}

func channelMatchHosts(channel storage.Channel) []string {
	values := append([]string{channel.SiteURL}, storage.DecodeChannelURLAliases(channel.URLAliasesJSON)...)
	hosts := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		host := normalizeOHLaoHost(extractOHLaoHost(value))
		if host == "" || seen[host] {
			continue
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	return hosts
}

func parseChannelIDSet(raw string) map[uint]bool {
	out := map[uint]bool{}
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64)
		if err == nil && id > 0 {
			out[uint(id)] = true
		}
	}
	return out
}

func upstreamAPIKeyGroupName(key connector.APIKey) string {
	if strings.TrimSpace(key.GroupName) != "" {
		return strings.TrimSpace(key.GroupName)
	}
	if strings.TrimSpace(key.Group) != "" {
		return strings.TrimSpace(key.Group)
	}
	if key.GroupID != nil {
		return fmt.Sprintf("分组 #%d", *key.GroupID)
	}
	return ""
}

func rateMonitorRiskRank(item ohlaoRateMonitorItem) int {
	if item.Margin == nil {
		return 1
	}
	if isActiveRateMonitorInversion(item) {
		return 0
	}
	return 2
}

func effectiveRateMonitorMargin(item ohlaoRateMonitorItem) *float64 {
	if item.EffectiveMargin != nil {
		return item.EffectiveMargin
	}
	return item.Margin
}

func isActiveRateMonitorInversion(item ohlaoRateMonitorItem) bool {
	margin := effectiveRateMonitorMargin(item)
	return item.ChannelMonitorEnabled &&
		(item.AccountStatus == "" || item.AccountStatus == "active") &&
		!item.RateGuardExempt &&
		!item.GuardPaused &&
		item.Matched &&
		margin != nil &&
		*margin < -0.01
}

func dispatchOHLaoRateMarginAlerts(d *Deps, items []ohlaoRateMonitorItem) {
	if d == nil || d.Dispatcher == nil {
		return
	}
	byChannel := make(map[uint][]ohlaoRateMonitorItem)
	for _, item := range items {
		if isActiveRateMonitorInversion(item) {
			byChannel[item.ChannelID] = append(byChannel[item.ChannelID], item)
		}
	}
	if len(byChannel) == 0 {
		return
	}

	for channelID, channelItems := range byChannel {
		items := append([]ohlaoRateMonitorItem(nil), channelItems...)
		sort.SliceStable(items, func(i, j int) bool {
			a, b := items[i], items[j]
			if a.LocalGroup != b.LocalGroup {
				return a.LocalGroup < b.LocalGroup
			}
			if a.Margin != nil && b.Margin != nil && *a.Margin != *b.Margin {
				return *a.Margin < *b.Margin
			}
			return a.AccountName < b.AccountName
		})
		channelName := items[0].ChannelName
		modelName := strings.TrimSpace(items[0].UpstreamGroup)
		if modelName == "" {
			modelName = items[0].LocalGroup
		}
		chID, chName, mName, chItems := channelID, channelName, modelName, items
		d.launchAsync(20*time.Second, func(ctx context.Context) {
			body := buildOHLaoRateMarginAlertBody(chName, chItems)
			_ = d.Dispatcher.Dispatch(ctx, notify.Message{
				Event:     storage.EventRateMarginInverted,
				ChannelID: chID,
				ModelName: mName,
				Subject:   fmt.Sprintf("%s 启用分组出现倍率倒挂", chName),
				Body:      body,
			})
		})
	}
}

func buildOHLaoRateMarginAlertBody(channelName string, items []ohlaoRateMonitorItem) string {
	var b strings.Builder
	fmt.Fprintf(&b, "渠道：%s\n状态：仅统计渠道开启且账号仍启用、未被倍率守卫移除的倒挂项\n", channelName)
	limit := len(items)
	if limit > 10 {
		limit = 10
	}
	for i := 0; i < limit; i++ {
		item := items[i]
		fmt.Fprintf(&b, "· 我方 %s %s < 上游 %s %s，差额 %s，账号 %s\n",
			item.LocalGroup,
			formatOHLaoRateRatio(item.LocalRatio),
			emptyAsDash(item.UpstreamGroup),
			formatOHLaoRateRatioPtr(item.UpstreamRatio),
			formatOHLaoRateMargin(item.Margin),
			emptyAsDash(item.AccountName),
		)
	}
	if len(items) > limit {
		fmt.Fprintf(&b, "另有 %d 条启用倒挂项未展开。\n", len(items)-limit)
	}
	fmt.Fprintf(&b, "时间：%s", time.Now().Format("2006-01-02 15:04"))
	return b.String()
}
