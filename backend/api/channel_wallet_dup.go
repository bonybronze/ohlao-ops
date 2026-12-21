package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type channelWalletDupWarning struct {
	ChannelID      uint   `json:"channel_id"`
	ChannelName    string `json:"channel_name"`
	MonitorEnabled bool   `json:"monitor_enabled"`
	Level          string `json:"level"`  // "confirmed" | "possible"
	Reason         string `json:"reason"` // Masked, human-readable evidence only.
}

type channelWalletDupCheckInput struct {
	ExcludeChannelID uint                   `json:"exclude_channel_id"`
	Type             storage.ChannelType    `json:"type"`
	SiteURL          string                 `json:"site_url"`
	URLAliases       []string               `json:"url_aliases"`
	Username         string                 `json:"username"`
	CredentialMode   storage.CredentialMode `json:"credential_mode"`
	TokenCredential  string                 `json:"token_credential"`
}

type channelWalletFingerprint struct {
	ChannelID      uint
	ChannelName    string
	MonitorEnabled bool
	Hosts          []string
	BaseURLs       []string
	Username       string
	UserID         string
	APIKey         string
	AccessToken    string
}

func normalizeWalletHost(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || strings.TrimSpace(u.Host) == "" {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return ""
	}
	port := strings.TrimSpace(u.Port())
	if port != "" && !((u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80")) {
		return host + ":" + port
	}
	return host
}

func normalizeWalletHostsAndURLs(siteURL string, aliases []string) ([]string, []string) {
	seenHost := make(map[string]struct{})
	seenURL := make(map[string]struct{})
	hosts := make([]string, 0, 1+len(aliases))
	urls := make([]string, 0, 1+len(aliases))
	add := func(raw string) {
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		if trimmed == "" {
			return
		}
		if h := normalizeWalletHost(trimmed); h != "" {
			if _, ok := seenHost[h]; !ok {
				seenHost[h] = struct{}{}
				hosts = append(hosts, h)
			}
			for _, candidate := range []string{trimmed, "https://" + h, "http://" + h} {
				if _, ok := seenURL[candidate]; !ok {
					seenURL[candidate] = struct{}{}
					urls = append(urls, candidate)
				}
			}
		}
	}
	add(siteURL)
	for _, a := range aliases {
		add(a)
	}
	return hosts, urls
}

func walletHostsIntersect(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, h := range a {
		set[h] = struct{}{}
	}
	for _, h := range b {
		if _, ok := set[h]; ok {
			return true
		}
	}
	return false
}

func normalizeComparableAPIKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return strings.TrimPrefix(trimmed, "sk-")
}

func maskWalletID(id string) string {
	s := strings.TrimSpace(id)
	if len(s) <= 2 {
		return s
	}
	if len(s) <= 4 {
		return s[:1] + "***" + s[len(s)-1:]
	}
	return s[:2] + "***" + s[len(s)-2:]
}

func maskWalletUsername(username string) string {
	s := strings.TrimSpace(username)
	if s == "" {
		return ""
	}
	if at := strings.IndexByte(s, '@'); at > 0 {
		local := s[:at]
		domain := s[at:]
		if len(local) <= 2 {
			return local[:1] + "***" + domain
		}
		return local[:2] + "***" + domain
	}
	runes := []rune(s)
	if len(runes) <= 2 {
		return string(runes[:1]) + "***"
	}
	if len(runes) <= 4 {
		return string(runes[:1]) + "***" + string(runes[len(runes)-1:])
	}
	return string(runes[:2]) + "***" + string(runes[len(runes)-2:])
}

func maskWalletSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "****" + s[len(s)-4:]
}

func maskedKeyMatchesRaw(masked, raw string) bool {
	m := strings.TrimSpace(masked)
	r := strings.TrimSpace(raw)
	if m == "" || len(r) < 10 {
		return false
	}
	// Strip standard sk- prefix variations for comparison when needed.
	candidates := []string{r}
	if strings.HasPrefix(r, "sk-") {
		candidates = append(candidates, strings.TrimPrefix(r, "sk-"))
	} else {
		candidates = append(candidates, "sk-"+r)
	}
	var prefix, suffix string
	switch {
	case strings.Contains(m, "****"):
		parts := strings.SplitN(m, "****", 2)
		prefix, suffix = strings.TrimRight(parts[0], "*"), strings.TrimLeft(parts[1], "*")
	case strings.Contains(m, "***"):
		parts := strings.SplitN(m, "***", 2)
		prefix, suffix = strings.TrimRight(parts[0], "*"), strings.TrimLeft(parts[1], "*")
	case strings.Contains(m, "..."):
		parts := strings.SplitN(m, "...", 2)
		prefix, suffix = parts[0], parts[1]
	case strings.Contains(m, "…"):
		parts := strings.SplitN(m, "…", 2)
		prefix, suffix = parts[0], parts[1]
	default:
		return false
	}
	prefix = strings.TrimSpace(prefix)
	suffix = strings.TrimSpace(suffix)
	if len(prefix) < 4 || len(suffix) < 4 {
		return false
	}
	for _, cand := range candidates {
		if len(cand) >= len(prefix)+len(suffix) && strings.HasPrefix(cand, prefix) && strings.HasSuffix(cand, suffix) {
			return true
		}
	}
	return false
}

func parseTokenCredentialFields(chType storage.ChannelType, rawJSON string) (apiKey, accessToken, userID string) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" {
		return "", "", ""
	}
	switch chType {
	case storage.ChannelTypeNewAPI:
		var cred channel.NewAPITokenCredential
		if json.Unmarshal([]byte(trimmed), &cred) == nil {
			return strings.TrimSpace(cred.APIKey), strings.TrimSpace(cred.AccessToken), strings.TrimSpace(cred.UserID)
		}
	case storage.ChannelTypeSub2API:
		var cred channel.Sub2APITokenCredential
		if json.Unmarshal([]byte(trimmed), &cred) == nil {
			return strings.TrimSpace(cred.APIKey), strings.TrimSpace(cred.AccessToken), ""
		}
	case storage.ChannelTypeThirdPartyMedia:
		var cred channel.ThirdPartyMediaTokenCredential
		if json.Unmarshal([]byte(trimmed), &cred) == nil {
			return strings.TrimSpace(cred.APIKey), "", ""
		}
	case storage.ChannelTypeOllama:
		var cred channel.OllamaTokenCredential
		if json.Unmarshal([]byte(trimmed), &cred) == nil {
			return strings.TrimSpace(cred.APIKey), "", ""
		}
	case storage.ChannelTypeAPICompat:
		var cred channel.APICompatTokenCredential
		if json.Unmarshal([]byte(trimmed), &cred) == nil {
			return strings.TrimSpace(cred.APIKey), "", ""
		}
	case storage.ChannelTypeThirdPartyRelay:
		var cred channel.ThirdPartyRelayTokenCredential
		if json.Unmarshal([]byte(trimmed), &cred) == nil {
			return strings.TrimSpace(cred.APIKey), strings.TrimSpace(cred.ManagementKey), ""
		}
	}
	var generic struct {
		APIKey      string `json:"api_key"`
		AccessToken string `json:"access_token"`
		UserID      string `json:"user_id"`
	}
	if json.Unmarshal([]byte(trimmed), &generic) == nil {
		return strings.TrimSpace(generic.APIKey), strings.TrimSpace(generic.AccessToken), strings.TrimSpace(generic.UserID)
	}
	return "", "", ""
}

func buildChannelWalletFingerprint(d *Deps, ch storage.Channel, cachedUserID string) channelWalletFingerprint {
	hosts, urls := normalizeWalletHostsAndURLs(ch.SiteURL, storage.DecodeChannelURLAliases(ch.URLAliasesJSON))
	fp := channelWalletFingerprint{
		ChannelID:      ch.ID,
		ChannelName:    ch.Name,
		MonitorEnabled: ch.MonitorEnabled,
		Hosts:          hosts,
		BaseURLs:       urls,
		Username:       strings.ToLower(strings.TrimSpace(ch.Username)),
		UserID:         strings.TrimSpace(cachedUserID),
	}
	if ch.CredentialMode == storage.CredentialModeToken && d != nil && d.Cipher != nil && ch.PasswordCipher != "" {
		if raw, err := d.Cipher.Decrypt(ch.PasswordCipher); err == nil {
			apiKey, accessToken, uid := parseTokenCredentialFields(ch.Type, raw)
			fp.APIKey = apiKey
			fp.AccessToken = accessToken
			if fp.UserID == "" && uid != "" {
				fp.UserID = uid
			}
		}
	}
	return fp
}

func snapshotMatchesAPIKey(snap storage.OHLaoUpstreamKeySnapshot, apiKey string, baseURLs []string) (level string, ok bool) {
	trimmed := strings.TrimSpace(apiKey)
	if trimmed == "" || snap.MissingStreak != 0 {
		return "", false
	}
	keyVariants := []string{trimmed}
	if strings.HasPrefix(trimmed, "sk-") {
		keyVariants = append(keyVariants, strings.TrimPrefix(trimmed, "sk-"))
	} else {
		keyVariants = append(keyVariants, "sk-"+trimmed)
	}
	if strings.TrimSpace(snap.LinkedCredentialsJSON) != "" && snap.LinkedCredentialsJSON != "{}" {
		var linked map[int64]string
		if json.Unmarshal([]byte(snap.LinkedCredentialsJSON), &linked) == nil && len(linked) > 0 {
			wanted := make(map[string]struct{}, len(baseURLs)*len(keyVariants))
			for _, u := range baseURLs {
				for _, k := range keyVariants {
					wanted[autopilotAccountIdentity(ohlaoAccountKeyBaseline{BaseURL: u, APIKey: k})] = struct{}{}
				}
			}
			for _, hash := range linked {
				if _, hit := wanted[hash]; hit {
					return "confirmed", true
				}
			}
		}
	}
	if maskedKeyMatchesRaw(snap.KeyMasked, trimmed) {
		return "possible", true
	}
	return "", false
}

func matchWalletPair(a, b channelWalletFingerprint, snapsByChannel map[uint][]storage.OHLaoUpstreamKeySnapshot) *channelWalletDupWarning {
	if !walletHostsIntersect(a.Hosts, b.Hosts) {
		return nil
	}
	if a.UserID != "" && b.UserID != "" && a.UserID == b.UserID {
		return &channelWalletDupWarning{
			ChannelID:      b.ChannelID,
			ChannelName:    b.ChannelName,
			MonitorEnabled: b.MonitorEnabled,
			Level:          "confirmed",
			Reason:         "同供应商站点且上游用户 ID 相同（#" + maskWalletID(a.UserID) + "）",
		}
	}
	if a.Username != "" && b.Username != "" && a.Username == b.Username {
		return &channelWalletDupWarning{
			ChannelID:      b.ChannelID,
			ChannelName:    b.ChannelName,
			MonitorEnabled: b.MonitorEnabled,
			Level:          "confirmed",
			Reason:         "同供应商站点且登录账号相同（" + maskWalletUsername(a.Username) + "）",
		}
	}
	if a.APIKey != "" && b.APIKey != "" && normalizeComparableAPIKey(a.APIKey) == normalizeComparableAPIKey(b.APIKey) {
		return &channelWalletDupWarning{
			ChannelID:      b.ChannelID,
			ChannelName:    b.ChannelName,
			MonitorEnabled: b.MonitorEnabled,
			Level:          "confirmed",
			Reason:         "同供应商站点且使用同一 API Key（" + maskWalletSecret(a.APIKey) + "）",
		}
	}
	if a.AccessToken != "" && b.AccessToken != "" && a.AccessToken == b.AccessToken {
		return &channelWalletDupWarning{
			ChannelID:      b.ChannelID,
			ChannelName:    b.ChannelName,
			MonitorEnabled: b.MonitorEnabled,
			Level:          "confirmed",
			Reason:         "同供应商站点且使用同一访问令牌（" + maskWalletSecret(a.AccessToken) + "）",
		}
	}

	// Cross-mode check: Candidate A's API key belongs to existing channel B's key snapshots.
	if a.APIKey != "" {
		allURLs := append(append([]string{}, a.BaseURLs...), b.BaseURLs...)
		var possibleSnap *storage.OHLaoUpstreamKeySnapshot
		for i := range snapsByChannel[b.ChannelID] {
			snap := &snapsByChannel[b.ChannelID][i]
			if lvl, hit := snapshotMatchesAPIKey(*snap, a.APIKey, allURLs); hit {
				if lvl == "confirmed" {
					return &channelWalletDupWarning{
						ChannelID:      b.ChannelID,
						ChannelName:    b.ChannelName,
						MonitorEnabled: b.MonitorEnabled,
						Level:          "confirmed",
						Reason:         "该 API Key 已归属同站点渠道「" + b.ChannelName + "」名下密钥 #" + strconv.FormatInt(snap.UpstreamKeyID, 10),
					}
				}
				if possibleSnap == nil {
					possibleSnap = snap
				}
			}
		}
		if possibleSnap != nil {
			return &channelWalletDupWarning{
				ChannelID:      b.ChannelID,
				ChannelName:    b.ChannelName,
				MonitorEnabled: b.MonitorEnabled,
				Level:          "possible",
				Reason:         "API Key 掩码（" + possibleSnap.KeyMasked + "）命中同站点渠道「" + b.ChannelName + "」的密钥 #" + strconv.FormatInt(possibleSnap.UpstreamKeyID, 10) + "，可能对应同一钱包",
			}
		}
	}

	// Reverse cross-mode check: existing channel B's API key belongs to channel A's key snapshots.
	if b.APIKey != "" && a.ChannelID > 0 {
		allURLs := append(append([]string{}, a.BaseURLs...), b.BaseURLs...)
		var possibleSnap *storage.OHLaoUpstreamKeySnapshot
		for i := range snapsByChannel[a.ChannelID] {
			snap := &snapsByChannel[a.ChannelID][i]
			if lvl, hit := snapshotMatchesAPIKey(*snap, b.APIKey, allURLs); hit {
				if lvl == "confirmed" {
					return &channelWalletDupWarning{
						ChannelID:      b.ChannelID,
						ChannelName:    b.ChannelName,
						MonitorEnabled: b.MonitorEnabled,
						Level:          "confirmed",
						Reason:         "同站点渠道「" + b.ChannelName + "」使用的 API Key 归属本渠道名下密钥 #" + strconv.FormatInt(snap.UpstreamKeyID, 10),
					}
				}
				if possibleSnap == nil {
					possibleSnap = snap
				}
			}
		}
		if possibleSnap != nil {
			return &channelWalletDupWarning{
				ChannelID:      b.ChannelID,
				ChannelName:    b.ChannelName,
				MonitorEnabled: b.MonitorEnabled,
				Level:          "possible",
				Reason:         "同站点渠道「" + b.ChannelName + "」的 API Key 掩码命中本渠道密钥 #" + strconv.FormatInt(possibleSnap.UpstreamKeyID, 10) + "（" + possibleSnap.KeyMasked + "），可能对应同一钱包",
			}
		}
	}
	return nil
}

func loadKeySnapshotsByChannelIDs(d *Deps, ids []uint) map[uint][]storage.OHLaoUpstreamKeySnapshot {
	out := make(map[uint][]storage.OHLaoUpstreamKeySnapshot)
	if d == nil || d.DB == nil || len(ids) == 0 {
		return out
	}
	var snaps []storage.OHLaoUpstreamKeySnapshot
	if err := d.DB.Select("channel_id,upstream_key_id,key_masked,linked_credentials_json,missing_streak").
		Where("channel_id IN ? AND missing_streak = 0", ids).
		Find(&snaps).Error; err != nil {
		return out
	}
	for _, s := range snaps {
		out[s.ChannelID] = append(out[s.ChannelID], s)
	}
	return out
}

func attachDuplicateWalletWarnings(d *Deps, list []storage.Channel, out []channelOutput) {
	if d == nil || len(list) < 2 || len(list) != len(out) {
		return
	}
	ids := make([]uint, 0, len(list))
	fps := make([]channelWalletFingerprint, len(list))
	for i := range list {
		ids = append(ids, list[i].ID)
		fps[i] = buildChannelWalletFingerprint(d, list[i], out[i].UserID)
	}
	snaps := loadKeySnapshotsByChannelIDs(d, ids)
	for i := range fps {
		var warnings []channelWalletDupWarning
		for j := range fps {
			if i == j {
				continue
			}
			if w := matchWalletPair(fps[i], fps[j], snaps); w != nil {
				warnings = append(warnings, *w)
			}
		}
		if len(warnings) > 0 {
			out[i].DuplicateWalletWarnings = warnings
		}
	}
}

func checkDuplicateChannelWallet(c *gin.Context, d *Deps) {
	var in channelWalletDupCheckInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if d == nil || d.Channels == nil {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"warnings": []channelWalletDupWarning{}}})
		return
	}
	list, err := d.Channels.ForInstance(requestOwner(c)).List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	hosts, urls := normalizeWalletHostsAndURLs(in.SiteURL, in.URLAliases)
	cand := channelWalletFingerprint{
		ChannelID: in.ExcludeChannelID,
		Hosts:     hosts,
		BaseURLs:  urls,
		Username:  strings.ToLower(strings.TrimSpace(in.Username)),
	}
	mode := in.CredentialMode
	if mode == "" {
		mode = storage.CredentialModePassword
	}
	if mode == storage.CredentialModeToken && strings.TrimSpace(in.TokenCredential) != "" {
		apiKey, accessToken, uid := parseTokenCredentialFields(in.Type, in.TokenCredential)
		cand.APIKey = apiKey
		cand.AccessToken = accessToken
		cand.UserID = uid
	}

	// If editing an existing channel without re-entering credentials, inherit saved credential markers.
	if in.ExcludeChannelID > 0 {
		for _, ch := range list {
			if ch.ID != in.ExcludeChannelID {
				continue
			}
			existingFP := buildChannelWalletFingerprint(d, ch, channelUserID(d, &ch))
			if cand.UserID == "" {
				cand.UserID = existingFP.UserID
			}
			if mode == storage.CredentialModeToken && strings.TrimSpace(in.TokenCredential) == "" {
				cand.APIKey = existingFP.APIKey
				cand.AccessToken = existingFP.AccessToken
			}
			break
		}
	}

	outs := channelOutputsWithoutDup(d, list)
	ids := make([]uint, 0, len(list))
	for _, ch := range list {
		ids = append(ids, ch.ID)
	}
	snaps := loadKeySnapshotsByChannelIDs(d, ids)

	warnings := make([]channelWalletDupWarning, 0)
	for i, ch := range list {
		if ch.ID == in.ExcludeChannelID {
			continue
		}
		otherFP := buildChannelWalletFingerprint(d, ch, outs[i].UserID)
		if w := matchWalletPair(cand, otherFP, snaps); w != nil {
			warnings = append(warnings, *w)
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"warnings": warnings}})
}
