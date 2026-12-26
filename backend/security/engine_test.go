package security

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
)

func openTestSecurityDB(t *testing.T) (*storage.SecurityStore, *storage.Channels, *notify.Dispatcher) {
	t.Helper()
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "sec.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	cipher, _ := crypto.NewCipher("test-secret-0123456789")
	notifies := storage.NewNotifications(db)
	dispatcher := notify.NewDispatcher(notifies, cipher, slog.New(slog.NewTextHandler(io.Discard, nil)), notify.Policy{
		SecurityAlertCooldown: 15 * time.Minute,
		SendMaxAttempts:       1,
	})
	return storage.NewSecurityStore(db), storage.NewChannels(db), dispatcher
}

func TestNormalizeRegistrationPrefixAndMask(t *testing.T) {
	if got := normalizeRegistrationPrefix("botuser0012"); got != "botuser" {
		t.Fatalf("expected botuser, got %q", got)
	}
	if got := normalizeRegistrationPrefix("alpha+alias99"); got != "alpha" {
		t.Fatalf("expected alpha, got %q", got)
	}
	masked := maskEmail("attacker123@tempmail.org")
	if masked != "at***3@tempmail.org" {
		t.Fatalf("unexpected mask %q", masked)
	}
}

func TestEngineDetectsOPSLoginBruteForceAndIgnoresChannelBalanceExhaustion(t *testing.T) {
	store, channels, dispatcher := openTestSecurityDB(t)
	limiter := auth.NewLoginRateLimiter(3, 10*time.Minute)
	for i := 0; i < 5; i++ {
		limiter.RecordFailure("203.0.113.88")
	}

	bal := -1.63
	err := channels.Create(&storage.Channel{
		Name:           "Empty-Upstream",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://empty.example.com",
		MonitorEnabled: true,
		LastBalance:    &bal,
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}

	eng := NewEngine(
		nil,
		nil,
		channels,
		store,
		dispatcher,
		limiter,
		func() bool { return true },
		func() string { return "observe" },
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)

	overview, err := eng.EvaluateAndNotify(context.Background(), "1h", false)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if overview.CriticalCount != 1 {
		t.Fatalf("expected exactly 1 critical alert (login brute force only), got %d (%+v)", overview.CriticalCount, overview.Alerts)
	}
	if len(overview.FundAnomalies) != 0 {
		t.Fatalf("channel balance exhaustion must not appear in security fund anomalies, got %+v", overview.FundAnomalies)
	}
	for _, a := range overview.Alerts {
		if a.Fingerprint == "ops_channels_exhausted" || a.Category == CategoryFundAnomaly {
			t.Fatalf("channel balance exhaustion must not emit security alert, got %+v", a)
		}
	}
	if len(overview.SuspiciousIPs) != 1 || overview.SuspiciousIPs[0].ClientIP != "203.0.113.88" || !overview.SuspiciousIPs[0].OPSBlocked {
		t.Fatalf("unexpected suspicious IPs: %+v", overview.SuspiciousIPs)
	}
	if len(overview.Glossary) < 6 {
		t.Fatalf("expected beginner glossary entries, got %d", len(overview.Glossary))
	}
	if overview.Score >= 80 {
		t.Fatalf("expected penalized security score < 80, got %d", overview.Score)
	}

	// Verify event persisted and ack works
	events, total, err := store.ListEvents(storage.SecurityEventFilter{})
	if err != nil || total != 1 || len(events) != 1 {
		t.Fatalf("expected 1 persisted event, total=%d err=%v", total, err)
	}
	if _, err := store.AcknowledgeEvent(events[0].ID, true); err != nil {
		t.Fatalf("ack event: %v", err)
	}
	reloaded, err := eng.Scan(context.Background(), "1h")
	if err != nil {
		t.Fatalf("rescan: %v", err)
	}
	if reloaded.ActiveAlertCount >= overview.ActiveAlertCount {
		t.Fatalf("expected active alerts to decrease after ack, before=%d after=%d", overview.ActiveAlertCount, reloaded.ActiveAlertCount)
	}
}

func TestEngineScanJSONSlicesNonNull(t *testing.T) {
	store, channels, dispatcher := openTestSecurityDB(t)
	eng := NewEngine(
		nil,
		nil,
		channels,
		store,
		dispatcher,
		nil,
		func() bool { return true },
		func() string { return "observe" },
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	overview, err := eng.Scan(context.Background(), "1h")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	raw, err := json.Marshal(overview)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	text := string(raw)
	for _, field := range []string{
		`"defense_cards":null`,
		`"alerts":null`,
		`"suspicious_ips":null`,
		`"fund_anomalies":null`,
		`"payment_anomalies":null`,
		`"bulk_registrations":null`,
		`"key_abuses":null`,
		`"admin_audits":null`,
		`"posture_checks":null`,
		`"glossary":null`,
	} {
		if strings.Contains(text, field) {
			t.Fatalf("expected non-null array for %s, got json: %s", field, text)
		}
	}
}

func TestSecurityPolicyRoundTrip(t *testing.T) {
	store, _, _ := openTestSecurityDB(t)
	in := DefaultPolicy()
	in.CooldownMinutes = 30
	in.BruteForce401Threshold = 120
	in.TrustedIPs = []string{"198.51.100.10", "10.20.0.0/16, 198.51.100.10", "not-an-ip"}
	saved, err := SavePolicy(store, in)
	if err != nil {
		t.Fatalf("save policy: %v", err)
	}
	if saved.CooldownMinutes != 30 || saved.BruteForce401Threshold != 120 {
		t.Fatalf("unexpected saved policy: %+v", saved)
	}
	if len(saved.TrustedIPs) != 2 || saved.TrustedIPs[0] != "198.51.100.10" || saved.TrustedIPs[1] != "10.20.0.0/16" {
		t.Fatalf("unexpected normalized trusted IPs: %+v", saved.TrustedIPs)
	}
	loaded := LoadPolicy(store)
	if loaded.CooldownMinutes != 30 || loaded.BruteForce401Threshold != 120 || len(loaded.TrustedIPs) != 2 {
		t.Fatalf("unexpected loaded policy: %+v", loaded)
	}

	raw, err := json.Marshal(DefaultPolicy())
	if err != nil {
		t.Fatalf("marshal default policy: %v", err)
	}
	if !strings.Contains(string(raw), `"trusted_ips":[]`) {
		t.Fatalf("expected non-nil trusted_ips array in default policy json, got: %s", string(raw))
	}
}

func TestTrustedIPWhitelistSkipsSuspiciousAndAlerts(t *testing.T) {
	store, channels, dispatcher := openTestSecurityDB(t)
	in := DefaultPolicy()
	in.TrustedIPs = []string{"198.51.100.10", "192.0.2.0/24"}
	if _, err := SavePolicy(store, in); err != nil {
		t.Fatalf("save policy: %v", err)
	}

	t.Setenv("OPS_SECURITY_TRUSTED_IPS", "203.0.113.55")
	matcher := NewTrustedIPMatcher(in.TrustedIPs, "203.0.113.55")
	if !matcher.Match("127.0.0.1") || !matcher.Match("::1") || !matcher.Match("198.51.100.10/32") || !matcher.Match("192.0.2.77") || !matcher.Match("203.0.113.55") {
		t.Fatalf("expected loopback, policy IP/CIDR, and env IP to match")
	}
	if matcher.Match("203.0.113.99") {
		t.Fatalf("unexpected match for untrusted IP")
	}

	limiter := auth.NewLoginRateLimiter(3, 10*time.Minute)
	for i := 0; i < 6; i++ {
		limiter.RecordFailure("198.51.100.10")
		limiter.RecordFailure("203.0.113.55")
		limiter.RecordFailure("198.51.100.99")
	}

	eng := NewEngine(
		nil,
		nil,
		channels,
		store,
		dispatcher,
		limiter,
		func() bool { return true },
		func() string { return "observe" },
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	overview, err := eng.Scan(context.Background(), "1h")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(overview.SuspiciousIPs) != 1 || overview.SuspiciousIPs[0].ClientIP != "198.51.100.99" {
		t.Fatalf("expected only untrusted IP in SuspiciousIPs, got: %+v", overview.SuspiciousIPs)
	}
	for _, a := range overview.Alerts {
		if a.Target == "198.51.100.10" || a.Target == "203.0.113.55" {
			t.Fatalf("unexpected alert for whitelisted IP: %+v", a)
		}
	}
}

func TestBuildGlossaryCoversCommonStatusCodes(t *testing.T) {
	entries := BuildGlossary()
	if len(entries) < 30 {
		t.Fatalf("expected expanded glossary >= 30 entries, got %d", len(entries))
	}
	seenTerms := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if strings.TrimSpace(entry.Term) == "" ||
			strings.TrimSpace(entry.Category) == "" ||
			strings.TrimSpace(entry.PlainTitle) == "" ||
			strings.TrimSpace(entry.Explanation) == "" ||
			strings.TrimSpace(entry.ActionTip) == "" {
			t.Fatalf("glossary entry has empty field: %+v", entry)
		}
		if seenTerms[entry.Term] {
			t.Fatalf("duplicate glossary term: %s", entry.Term)
		}
		seenTerms[entry.Term] = true
	}

	requiredTokens := []string{"400", "401", "402", "403", "404", "405", "413", "422", "429", "499", "500", "502", "503", "504", "524", "529"}
	for _, token := range requiredTokens {
		found := false
		for _, entry := range entries {
			if strings.Contains(entry.Term, token) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected glossary to cover HTTP status %s", token)
		}
	}
}

func TestBuildIPSuspicionVerdictEvidenceBased(t *testing.T) {
	policy := DefaultPolicy()

	t.Run("old client with 30d history", func(t *testing.T) {
		item := &SuspiciousIPItem{
			ClientIP:           "198.51.100.11",
			RejectHits:         80,
			InvalidKeyHits:     80,
			ActiveMinutes:      40,
			PeakHitsPerMin:     3,
			HistoricalUsage30d: 1200,
			RouteFamilies:      []string{"other"},
		}
		kind, label, hint := buildIPSuspicionVerdict(item)
		item.VerdictKind = kind
		if kind != "old_client_retry" || !strings.Contains(label, "老客户端") || !strings.Contains(hint, "近 30 天正常调用 1200 次") {
			t.Fatalf("unexpected verdict: kind=%s label=%s hint=%s", kind, label, hint)
		}
		if risk := classifySuspiciousIPRiskForWindow(item, policy, time.Hour); risk != SeverityWarning {
			t.Fatalf("expected warning risk for old client retry, got %s", risk)
		}
	})

	t.Run("stranger steady polling script", func(t *testing.T) {
		item := &SuspiciousIPItem{
			ClientIP:       "198.51.100.12",
			RejectHits:     100,
			InvalidKeyHits: 100,
			ActiveMinutes:  48,
			PeakHitsPerMin: 3,
			RouteFamilies:  []string{"other"},
		}
		kind, label, hint := buildIPSuspicionVerdict(item)
		item.VerdictKind = kind
		if kind != "steady_script_retry" || !strings.Contains(label, "匀速重试") || !strings.Contains(hint, "峰值 3 次/分") || strings.Contains(hint, "多为旧客户端") {
			t.Fatalf("unexpected verdict: kind=%s label=%s hint=%s", kind, label, hint)
		}
		if risk := classifySuspiciousIPRiskForWindow(item, policy, time.Hour); risk != SeverityWarning {
			t.Fatalf("expected warning risk for steady low-rate retry, got %s", risk)
		}
	})

	t.Run("high-rate dictionary brute force", func(t *testing.T) {
		item := &SuspiciousIPItem{
			ClientIP:       "198.51.100.13",
			RejectHits:     120,
			InvalidKeyHits: 120,
			ActiveMinutes:  3,
			PeakHitsPerMin: 55,
			RouteFamilies:  []string{"chat_completions", "models"},
		}
		kind, label, hint := buildIPSuspicionVerdict(item)
		item.VerdictKind = kind
		if kind != "key_brute_force" || !strings.Contains(label, "爆破") || !strings.Contains(hint, "峰值 55 次/分") {
			t.Fatalf("unexpected verdict: kind=%s label=%s hint=%s", kind, label, hint)
		}
		if risk := classifySuspiciousIPRiskForWindow(item, policy, time.Hour); risk != SeverityCritical {
			t.Fatalf("expected critical risk for high-rate brute force, got %s", risk)
		}
	})

	t.Run("disabled known key", func(t *testing.T) {
		item := &SuspiciousIPItem{
			ClientIP:          "198.51.100.14",
			RejectHits:        40,
			InvalidKeyHits:    40,
			DisabledKeyHits:   40,
			DistinctKeyCount:  1,
			DistinctUserCount: 1,
		}
		kind, label, hint := buildIPSuspicionVerdict(item)
		if kind != "disabled_known_key" || !strings.Contains(label, "已停用 Key") || !strings.Contains(hint, "1 个已停用 Key") {
			t.Fatalf("unexpected verdict: kind=%s label=%s hint=%s", kind, label, hint)
		}
	})

	t.Run("missing key probe", func(t *testing.T) {
		item := &SuspiciousIPItem{
			ClientIP:       "198.51.100.15",
			RejectHits:     36,
			InvalidKeyHits: 36,
			MissingKeyHits: 36,
			RouteFamilies:  []string{"models"},
		}
		kind, label, hint := buildIPSuspicionVerdict(item)
		if kind != "missing_key_probe" || !strings.Contains(label, "无鉴权") || !strings.Contains(hint, "api_key_required") {
			t.Fatalf("unexpected verdict: kind=%s label=%s hint=%s", kind, label, hint)
		}
	})

	t.Run("login password brute force", func(t *testing.T) {
		item := &SuspiciousIPItem{
			ClientIP:    "43.255.119.17",
			Auth401Hits: 29,
			Reasons:     []string{"登录密码接口连续失败 29 次 (401/429)"},
		}
		kind, label, hint := buildIPSuspicionVerdict(item)
		if kind != "auth_brute" || !strings.Contains(label, "撞库爆破") || !strings.Contains(hint, "登录密码接口返回 401/429 共 29 次") {
			t.Fatalf("unexpected verdict: kind=%s label=%s hint=%s", kind, label, hint)
		}
	})

	t.Run("token refresh flood", func(t *testing.T) {
		item := &SuspiciousIPItem{
			ClientIP:    "198.51.100.16",
			Auth401Hits: 300,
			Reasons:     []string{"令牌刷新接口高频失败 300 次（均值 30.0 次/分）"},
		}
		kind, label, hint := buildIPSuspicionVerdict(item)
		if kind != "refresh_flood" || !strings.Contains(label, "令牌刷新") || !strings.Contains(hint, "300 次") {
			t.Fatalf("unexpected verdict: kind=%s label=%s hint=%s", kind, label, hint)
		}
	})
}

func TestDefaultWindow24hAndNoiseCalibration(t *testing.T) {
	if key, _, dur := ParseWindow(""); key != "24h" || dur != 24*time.Hour {
		t.Fatalf("expected default window 24h, got %s (%v)", key, dur)
	}
	if key, _, dur := ParseWindow("1h"); key != "1h" || dur != time.Hour {
		t.Fatalf("expected explicit 1h window, got %s (%v)", key, dur)
	}
	if key, label, dur := ParseWindow("7d"); key != "7d" || label != "近 7 天" || dur != 7*24*time.Hour {
		t.Fatalf("expected 7d window, got %s %s (%v)", key, label, dur)
	}
	if key, label, dur := ParseWindow("30d"); key != "30d" || label != "近 30 天" || dur != 30*24*time.Hour {
		t.Fatalf("expected 30d window, got %s %s (%v)", key, label, dur)
	}

	// Nginx CIDR aggregation collapses >=3 IPs in the same /24 into a single subnet rule.
	deny := buildNginxDenySnippet([]string{
		"198.51.100.1", "198.51.100.2", "198.51.100.3", "198.51.100.4", "203.0.113.9",
	})
	if deny != "deny 198.51.100.0/24; deny 203.0.113.9;" {
		t.Fatalf("unexpected aggregated nginx deny snippet: %q", deny)
	}
	if !isLikelyBrowserUA("Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/159.0.0.0 Safari/537.36") {
		t.Fatalf("expected browser UA to be detected as browser")
	}
	if isLikelyBrowserUA("Go-http-client/2.0") || isLikelyBrowserUA("curl/8.19.0") || isLikelyBrowserUA("python-requests/2.34.2") {
		t.Fatalf("expected CLI/script UA not to be classified as browser")
	}

	// Non-existent account spray vs real account compromise verdicts & risk levels.
	sprayIP := &SuspiciousIPItem{
		ClientIP:        "198.51.100.55",
		Auth401Hits:     29,
		TargetAccounts:  []string{"admin@sub2api.local (不存在 ×29)"},
		SampleUserAgent: "Go-http-client/2.0",
		Reasons:         []string{"盲扫不存在账号 29 次 (Go-http-client/2.0)"},
		LastSeenAt:      time.Now().Add(-5 * time.Hour),
	}
	kind, label, hint := buildIPSuspicionVerdict(sprayIP)
	sprayIP.VerdictKind = kind
	if kind != "nonexistent_account_spray" || !strings.Contains(label, "不存在账号") || !strings.Contains(hint, "admin@sub2api.local") {
		t.Fatalf("unexpected nonexistent spray verdict: kind=%s label=%s hint=%s", kind, label, hint)
	}
	if risk := classifySuspiciousIPRiskForWindow(sprayIP, DefaultPolicy(), 24*time.Hour); risk != SeverityInfo {
		t.Fatalf("expected subsided nonexistent spray IP to be info, got %s", risk)
	}

	realCompromised := &SuspiciousIPItem{
		ClientIP:         "203.0.113.44",
		Auth401Hits:      12,
		LoginSuccessHits: 2,
		MatchedUserCount: 1,
		TargetAccounts:   []string{"victim@example.com (#42·user 败12/成2)"},
		SampleUserAgent:  "python-requests/2.34.2",
		Reasons:          []string{"撞击站内真实账号 1 个（失败 12 次）"},
		LastSeenAt:       time.Now(),
	}
	kind, label, _ = buildIPSuspicionVerdict(realCompromised)
	realCompromised.VerdictKind = kind
	if kind != "auth_real_account_compromise" || !strings.Contains(label, "撞破") {
		t.Fatalf("expected real compromise verdict, got kind=%s label=%s", kind, label)
	}
	if risk := classifySuspiciousIPRiskForWindow(realCompromised, DefaultPolicy(), 24*time.Hour); risk != SeverityCritical {
		t.Fatalf("expected critical risk for suspected account compromise, got %s", risk)
	}

	// Known active audit user IP with moderate invalid-key spike (e.g. Codex Desktop stale key) -> old_client_retry (not brute force).
	knownClientModerate := &SuspiciousIPItem{
		ClientIP:        "198.51.100.74",
		RejectHits:      181,
		InvalidKeyHits:  181,
		PeakHitsPerMin:  21,
		ActiveMinutes:   140,
		KnownAuditUsers: []string{"regular@example.com (#772)"},
	}
	kind, label, hint = buildIPSuspicionVerdict(knownClientModerate)
	if kind != "old_client_retry" || !strings.Contains(label, "老客户端") || !strings.Contains(hint, "regular@example.com") {
		t.Fatalf("expected old_client_retry for known audit user IP, got kind=%s label=%s hint=%s", kind, label, hint)
	}

	// Known active audit user IP with sudden >=60/min burst -> old_client_burst (warn/info, never critical brute force).
	knownClientBurst := &SuspiciousIPItem{
		ClientIP:        "198.51.100.84",
		RejectHits:      196,
		InvalidKeyHits:  121,
		PeakHitsPerMin:  121,
		ActiveMinutes:   1,
		KnownAuditUsers: []string{"owner@example.com (#1023)"},
		LastSeenAt:      time.Now().Add(-48 * time.Hour),
	}
	kind, label, _ = buildIPSuspicionVerdict(knownClientBurst)
	knownClientBurst.VerdictKind = kind
	if kind != "old_client_burst" || !strings.Contains(label, "慎封") {
		t.Fatalf("expected old_client_burst for known audit user burst, got kind=%s label=%s", kind, label)
	}
	if risk := classifySuspiciousIPRiskForWindow(knownClientBurst, DefaultPolicy(), 7*24*time.Hour); risk != SeverityInfo {
		t.Fatalf("expected info for subsided old_client_burst, got %s", risk)
	}

	// Disabled target account -> auth_disabled_account (not critical compromise).
	disabledTarget := &SuspiciousIPItem{
		ClientIP:            "203.0.113.204",
		Auth401Hits:         10,
		LoginSuccessHits:    4,
		MatchedUserCount:    1,
		DisabledTargetCount: 1,
		TargetAccounts:      []string{"probe@example.invalid (#1434·user·已禁用 败10/成4)"},
		Reasons:             []string{"撞击站内真实账号 1 个（失败 10 次）"},
		LastSeenAt:          time.Now().Add(-72 * time.Hour),
	}
	kind, label, _ = buildIPSuspicionVerdict(disabledTarget)
	disabledTarget.VerdictKind = kind
	if kind != "auth_disabled_account" || !strings.Contains(label, "已禁用") {
		t.Fatalf("expected auth_disabled_account verdict, got kind=%s label=%s", kind, label)
	}
	if risk := classifySuspiciousIPRiskForWindow(disabledTarget, DefaultPolicy(), 7*24*time.Hour); risk != SeverityInfo {
		t.Fatalf("expected info for subsided disabled-account IP, got %s", risk)
	}

	// Cloudflare edge IPs must be recognized so CF Worker / CDN IP rotation does not false-positive Key abuse.
	for _, cfIP := range []string{"104.22.197.120", "162.159.108.88", "172.64.213.40", "172.70.123.11"} {
		if !IsCloudflareEdgeIP(cfIP) {
			t.Fatalf("expected %s to be detected as Cloudflare edge IP", cfIP)
		}
	}
	for _, nonCF := range []string{"51.81.246.245", "173.254.217.135", "198.51.100.10"} {
		if IsCloudflareEdgeIP(nonCF) {
			t.Fatalf("unexpected Cloudflare match for %s", nonCF)
		}
	}
	if ipSubnetKey("198.51.100.12") != ipSubnetKey("198.51.100.240") {
		t.Fatalf("expected same /24 subnet key, got %s vs %s", ipSubnetKey("198.51.100.12"), ipSubnetKey("198.51.100.240"))
	}

	// Regular paying clients with low reject ratio must be suppressed.
	burst24h := scaleThresholdInt(DefaultPolicy().IPBurstRequestsThreshold, 24*time.Hour)
	if !isBenignRegularClientReject(24, 24, 0, 13607, 21910, burst24h) {
		t.Fatalf("expected active reseller with 24/13607 missing-key rejects to be treated as benign")
	}
	if !isBenignRegularClientReject(96, 6, 0, 0, 13802, burst24h) {
		t.Fatalf("expected regular 30d customer with 96 low-rate retries to be treated as benign")
	}
	if isBenignRegularClientReject(1515, 4, 0, 0, 0, burst24h) {
		t.Fatalf("stranger with 0 normal usage must not be treated as benign regular client")
	}
	if isBenignRegularClientReject(150, 45, 0, 1000, 5000, burst24h) {
		t.Fatalf("high-velocity 45/min spike must not be suppressed even for known client")
	}

	// Slow 4/min polling script over 24h must NOT be classified as critical DDoS flood;
	// pure normal usage must NOT be escalated to High risk.
	policy := DefaultPolicy()
	slowScript := &SuspiciousIPItem{
		ClientIP:       "79.127.245.216",
		RejectHits:     1515,
		InvalidKeyHits: 1515,
		ActiveMinutes:  617,
		PeakHitsPerMin: 4,
		VerdictKind:    "steady_script_retry",
	}
	if risk := classifySuspiciousIPRiskForWindow(slowScript, policy, 24*time.Hour); risk != SeverityWarning {
		t.Fatalf("expected warning for 4/min slow script over 24h, got %s", risk)
	}
	normalHeavy := &SuspiciousIPItem{
		ClientIP:      "173.254.217.135",
		UsageRequests: 1870,
		VerdictKind:   "high_usage",
	}
	if risk := classifySuspiciousIPRiskForWindow(normalHeavy, policy, 24*time.Hour); risk == SeverityHigh || risk == SeverityCritical {
		t.Fatalf("normal paid usage must not be classified high/critical, got %s", risk)
	}
	realFlood := &SuspiciousIPItem{
		ClientIP:       "203.0.113.77",
		RejectHits:     4000,
		PeakHitsPerMin: 60,
		VerdictKind:    "key_brute_force",
	}
	if risk := classifySuspiciousIPRiskForWindow(realFlood, policy, 24*time.Hour); risk != SeverityCritical {
		t.Fatalf("expected critical for real 60/min 4000-hit flood, got %s", risk)
	}
}

func TestRedeemAnomalyClassificationAndQuery(t *testing.T) {
	if !isPaymentFulfillmentRedeemCode("PAY-100-99999", "balance") {
		t.Fatalf("expected PAY-* balance code to be recognized as payment fulfillment")
	}
	if isPaymentFulfillmentRedeemCode("PAY-100-99999", "admin_balance") {
		t.Fatalf("admin_balance must never be treated as payment fulfillment")
	}
	if isPaymentFulfillmentRedeemCode("abcdef0123456789", "balance") {
		t.Fatalf("regular CDK code must not be treated as payment fulfillment")
	}

	kind, sev, explain := classifyRedeemAnomaly(101, "PAY-100-99999", "balance", 102, 100, true)
	if kind != "unmatched_payment_redeem" || sev != SeverityHigh || !strings.Contains(explain, "未匹配") {
		t.Fatalf("expected unmatched_payment_redeem high severity, got kind=%s sev=%s explain=%s", kind, sev, explain)
	}
	if strings.Contains(explain, "PAY-100-99999") {
		t.Fatalf("explain must not echo raw redeem code")
	}

	kind, sev, _ = classifyRedeemAnomaly(102, "PAY-100-99999", "admin_balance", 200, 100, true)
	if kind != "admin_balance_adjust" || sev != SeverityHigh {
		t.Fatalf("expected admin_balance_adjust high severity, got kind=%s sev=%s", kind, sev)
	}

	kind, sev, _ = classifyRedeemAnomaly(103, "abcdef0123456789", "balance", 150, 100, true)
	if kind != "high_value_redeem" || sev != SeverityWarning {
		t.Fatalf("expected high_value_redeem warning, got kind=%s sev=%s", kind, sev)
	}

	qChecked := buildRedeemAnomalyQuery(true, true)
	for _, want := range []string{"FROM payment_orders po", "po.user_id = rc.used_by", "po.recharge_code = rc.code", "bonus_amount", "LIKE 'PAY-%'"} {
		if !strings.Contains(qChecked, want) {
			t.Fatalf("expected cross-checked query to contain %q", want)
		}
	}

	qFallback := buildRedeemAnomalyQuery(false, false)
	if strings.Contains(qFallback, "payment_orders") || !strings.Contains(qFallback, "LIKE 'PAY-%'") {
		t.Fatalf("unexpected fallback query: %s", qFallback)
	}
}

func TestSecurityQueryBuildersApplyCutoffLateralAndInetFilter(t *testing.T) {
	for _, hasUsers := range []bool{false, true} {
		q := buildKnownAuditUsersByIPsSQL(2, hasUsers)
		if !strings.Contains(q, "a.created_at >= $1") || !strings.Contains(q, "($2,$3)") {
			t.Fatalf("expected 30d created_at cutoff and shifted placeholders (hasUsers=%v), got:\n%s", hasUsers, q)
		}
	}

	authLateral := buildSecurityAuthAttemptSQL("(u.deleted_at IS NULL) DESC, (COALESCE(u.subsite_id, 0) = 0) DESC, u.id ASC")
	for _, want := range []string{"LEFT JOIN LATERAL (", "COALESCE(u.subsite_id, 0) = 0", "LIMIT 1", ") u ON TRUE"} {
		if !strings.Contains(authLateral, want) {
			t.Fatalf("authSQL missing %q:\n%s", want, authLateral)
		}
	}

	ips := normalizeValidIPStrings([]string{"", "not-an-ip", " 203.0.113.5 ", "2001:db8::1", "203.0.113.5", "198.51.100.9"}, 2)
	if len(ips) != 2 || ips[0] != "203.0.113.5" || ips[1] != "2001:db8::1" {
		t.Fatalf("unexpected normalized IPs: %v", ips)
	}
}

func TestSecurityEnginePreservesSub2EventsWhenDisconnectedAndClearsNotifiedOnReopen(t *testing.T) {
	store, channels, dispatcher := openTestSecurityDB(t)
	now := time.Now()

	// Seed one active sub2_* event and one active ops_* event.
	sub2Ev, _, err := store.UpsertEventWithChange(storage.SecurityEvent{
		Fingerprint: "sub2_cpu_high",
		Category:    CategoryServerAnomaly,
		Severity:    SeverityCritical,
		Title:       "CPU High",
		LastSeenAt:  now,
	})
	if err != nil {
		t.Fatal(err)
	}
	opsEv, _, err := store.UpsertEventWithChange(storage.SecurityEvent{
		Fingerprint: "ops_channels_sync_failed",
		Category:    CategoryServerAnomaly,
		Severity:    SeverityWarning,
		Title:       "Sync Failed",
		LastSeenAt:  now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkNotified(opsEv.ID, now); err != nil {
		t.Fatal(err)
	}
	legacyExhausted, _, err := store.UpsertEventWithChange(storage.SecurityEvent{
		Fingerprint: "ops_channels_exhausted",
		Category:    CategoryFundAnomaly,
		Severity:    SeverityCritical,
		Title:       "Legacy Exhausted",
		LastSeenAt:  now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkNotified(legacyExhausted.ID, now); err != nil {
		t.Fatal(err)
	}

	// Sub2API is disconnected (openSub2DB == nil): EvaluateAndNotify must resolve missing ops_*
	// events while preserving active sub2_* events.
	eng := NewEngine(nil, nil, channels, store, dispatcher, nil, func() bool { return true }, func() string { return "observe" }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := eng.EvaluateAndNotify(context.Background(), "1h", false); err != nil {
		t.Fatalf("EvaluateAndNotify: %v", err)
	}

	events, _, err := store.ListEvents(storage.SecurityEventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	byFP := map[string]storage.SecurityEvent{}
	for _, ev := range events {
		byFP[ev.Fingerprint] = ev
	}
	if byFP[sub2Ev.Fingerprint].Status == "resolved" {
		t.Fatalf("sub2_* event must be preserved when Sub2API is disconnected: %+v", byFP[sub2Ev.Fingerprint])
	}
	if byFP[opsEv.Fingerprint].Status != "resolved" {
		t.Fatalf("missing ops_* event should be resolved: %+v", byFP[opsEv.Fingerprint])
	}
	if byFP[legacyExhausted.Fingerprint].Status != "resolved" {
		t.Fatalf("legacy ops_channels_exhausted event should be resolved silently: %+v", byFP[legacyExhausted.Fingerprint])
	}

	// Reopening the resolved event must clear notified_at = nil so it can notify immediately.
	reopened, change, err := store.UpsertEventWithChange(storage.SecurityEvent{
		Fingerprint: "ops_channels_sync_failed",
		Category:    CategoryServerAnomaly,
		Severity:    SeverityWarning,
		Title:       "Sync Failed again",
		LastSeenAt:  now.Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !change.Reopened || reopened.NotifiedAt != nil || reopened.Status != "open" {
		t.Fatalf("reopened event should clear notified_at and reopen: change=%+v ev=%+v", change, reopened)
	}
}
