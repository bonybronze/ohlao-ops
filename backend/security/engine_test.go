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

func TestEngineDetectsOPSLoginBruteForceAndChannelExhaustion(t *testing.T) {
	store, channels, dispatcher := openTestSecurityDB(t)
	limiter := auth.NewLoginRateLimiter(3, 10*time.Minute)
	for i := 0; i < 5; i++ {
		limiter.RecordFailure("203.0.113.88")
	}

	bal := 0.0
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
	if overview.CriticalCount < 2 {
		t.Fatalf("expected at least 2 critical alerts, got %d (%+v)", overview.CriticalCount, overview.Alerts)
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
	if err != nil || total < 2 || len(events) < 2 {
		t.Fatalf("expected persisted events, total=%d err=%v", total, err)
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
	saved, err := SavePolicy(store, in)
	if err != nil {
		t.Fatalf("save policy: %v", err)
	}
	if saved.CooldownMinutes != 30 || saved.BruteForce401Threshold != 120 {
		t.Fatalf("unexpected saved policy: %+v", saved)
	}
	loaded := LoadPolicy(store)
	if loaded.CooldownMinutes != 30 || loaded.BruteForce401Threshold != 120 {
		t.Fatalf("unexpected loaded policy: %+v", loaded)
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
