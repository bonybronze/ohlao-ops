package dispatch

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestDispatchSignalsIgnoreOtherInstancesAndArchivedChannels(t *testing.T) {
	db := openDispatchTestDB(t)
	now := time.Now().UTC()
	lowBal := 1.0
	highBal := 500.0

	// 1. Main active channel with healthy balance and 0.5 discount.
	mainCh := storage.Channel{
		InstanceID:       "main",
		Name:             "SharedHost",
		Type:             storage.ChannelTypeSub2API,
		SiteURL:          "https://shared.example.com",
		Username:         "u1",
		PasswordCipher:   "p1",
		DiscountRate:     0.5,
		BalanceThreshold: 10,
		LastBalance:      &highBal,
		MonitorEnabled:   true,
	}
	if err := db.Create(&mainCh).Error; err != nil {
		t.Fatalf("create main channel: %v", err)
	}

	// 2. Archived main channel with low balance and 0.9 discount (must be ignored).
	archivedMain := storage.Channel{
		InstanceID:       "main",
		Name:             "ArchivedMain",
		Type:             storage.ChannelTypeSub2API,
		SiteURL:          "https://shared.example.com",
		Username:         "u2",
		PasswordCipher:   "p2",
		DiscountRate:     0.9,
		BalanceThreshold: 10,
		LastBalance:      &lowBal,
		MonitorEnabled:   true,
		ArchivedAt:       &now,
	}
	if err := db.Create(&archivedMain).Error; err != nil {
		t.Fatalf("create archived channel: %v", err)
	}

	// 3. Secondary instance channel with low balance and 0.85 discount on same host (must be ignored).
	otherSiteCh := storage.Channel{
		InstanceID:       "site:9",
		Name:             "SharedHost",
		Type:             storage.ChannelTypeNewAPI,
		SiteURL:          "https://shared.example.com",
		Username:         "u3",
		PasswordCipher:   "p3",
		DiscountRate:     0.85,
		BalanceThreshold: 10,
		LastBalance:      &lowBal,
		MonitorEnabled:   true,
	}
	if err := db.Create(&otherSiteCh).Error; err != nil {
		t.Fatalf("create site:9 channel: %v", err)
	}

	accounts := []accountSnapshot{
		{ID: 101, Name: "SharedHost-1", BaseURL: "https://shared.example.com"},
		{ID: 102, Name: "ArchivedMain-1", BaseURL: "https://archived-only.example.com"},
	}

	// applyLowBalanceSignals must NOT mark either account LowBalance.
	svc := &Service{opsDB: db}
	metrics := map[int64]Metrics{101: {}, 102: {}}
	svc.applyLowBalanceSignals(context.Background(), accounts, metrics)
	if metrics[101].LowBalance {
		t.Fatalf("site:9 low-balance channel leaked into main account 101")
	}
	if metrics[102].LowBalance {
		t.Fatalf("archived channel leaked into main account 102")
	}

	// loadEconomicSignals must use main active channel's 0.5 discount, not site:9's 0.85 or archived 0.9.
	econ, err := loadEconomicSignals(context.Background(), db, accounts, now)
	if err != nil {
		t.Fatalf("loadEconomicSignals: %v", err)
	}
	if math.Abs(econ.AccountDiscounts[101]-0.5) > 1e-6 {
		t.Fatalf("AccountDiscounts[101] = %v, want 0.5", econ.AccountDiscounts[101])
	}
}
