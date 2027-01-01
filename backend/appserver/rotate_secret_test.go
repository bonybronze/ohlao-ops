package appserver

import (
	"path/filepath"
	"testing"

	"github.com/ohlao/ohlao-ops/backend/crypto"
	"github.com/ohlao/ohlao-ops/backend/storage"
)

func TestRotateAppSecretDBAtomicAndDryRun(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rotate.db")
	db, err := storage.Open(storage.DBConfig{Driver: storage.DBDriverSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	})
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}

	oldSecret := "old-secret-key-000000000000000001"
	newSecret := "new-secret-key-999999999999999999"
	oldCipher, _ := crypto.NewCipher(oldSecret)
	newCipher, _ := crypto.NewCipher(newSecret)

	mustEnc := func(plain string) string {
		s, err := oldCipher.Encrypt(plain)
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		return s
	}

	ch := &storage.Channel{
		Name:           "Ch1",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://ch1.example.com",
		Username:       "u1",
		PasswordCipher: mustEnc("ch-secret-pass"),
	}
	if err := db.Create(ch).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	totp := &storage.AdminTOTPState{
		ID:           1,
		Enabled:      true,
		SecretCipher: mustEnc("JBSWY3DPEHPK3PXP"),
	}
	if err := storage.NewAdminSecurityStore(db).SaveTOTPState(totp); err != nil {
		t.Fatalf("save totp: %v", err)
	}
	nc := &storage.NotificationChannel{
		Name:         "tg",
		Type:         storage.NotifyFeishu,
		ConfigCipher: mustEnc(`{"webhook_url":"https://example.invalid/hook"}`),
	}
	if err := db.Create(nc).Error; err != nil {
		t.Fatalf("create notification: %v", err)
	}

	// 1. Dry-run verifies all 3 fields without mutating DB.
	dryReport, err := RotateAppSecretDB(db, oldSecret, newSecret, true)
	if err != nil {
		t.Fatalf("dry-run rotate: %v", err)
	}
	if !dryReport.DryRun || dryReport.TotalFields != 3 {
		t.Fatalf("unexpected dry-run report: %+v", dryReport)
	}
	var chAfterDry storage.Channel
	db.First(&chAfterDry, ch.ID)
	if got, err := oldCipher.Decrypt(chAfterDry.PasswordCipher); err != nil || got != "ch-secret-pass" {
		t.Fatalf("dry-run mutated channel ciphertext: got=%q err=%v", got, err)
	}

	// 2. Real rotation re-encrypts all rows under newSecret.
	report, err := RotateAppSecretDB(db, oldSecret, newSecret, false)
	if err != nil {
		t.Fatalf("real rotate: %v", err)
	}
	if report.TotalFields != 3 {
		t.Fatalf("expected 3 rotated fields, got %+v", report)
	}
	var chAfter storage.Channel
	db.First(&chAfter, ch.ID)
	if _, err := oldCipher.Decrypt(chAfter.PasswordCipher); err == nil {
		t.Fatalf("old cipher should no longer decrypt rotated channel")
	}
	if got, err := newCipher.Decrypt(chAfter.PasswordCipher); err != nil || got != "ch-secret-pass" {
		t.Fatalf("new cipher failed decrypting channel: got=%q err=%v", got, err)
	}
	totpAfter, _ := storage.NewAdminSecurityStore(db).GetTOTPState()
	if got, err := newCipher.Decrypt(totpAfter.SecretCipher); err != nil || got != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("new cipher failed decrypting TOTP secret: got=%q err=%v", got, err)
	}

	// 3. Wrong old secret fails cleanly without corrupting data.
	if _, err := RotateAppSecretDB(db, "wrong-old-secret", "another-secret", false); err == nil {
		t.Fatalf("expected failure with wrong old secret")
	}
}
