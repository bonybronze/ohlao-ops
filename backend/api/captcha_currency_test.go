package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestCaptchaCurrencyCreateAndReassignPreservesHistoryNumbers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret-key-for-captcha-currency")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	captchas := storage.NewCaptchas(db)
	deps := &Deps{DB: db, Captchas: captchas, Cipher: cipher}

	r := gin.New()
	registerCaptchas(r.Group("/api"), deps)

	// Create 2Captcha config initially with default USD.
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/captcha-configs", bytes.NewBufferString(`{
		"name":"2Cap-RMB",
		"type":"2captcha",
		"api_key":"secret-key",
		"enabled":true
	}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("create captcha status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data storage.CaptchaConfig `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Data.Currency != "usd" || created.Data.BalanceUnit != "usd" {
		t.Fatalf("default currency = %q / unit = %q, want usd", created.Data.Currency, created.Data.BalanceUnit)
	}

	// Record historical balance snapshots (actual RMB numbers previously stored under usd).
	now := time.Now()
	b1, b2 := 100.0, 88.5
	if err := captchas.UpdateBalance(created.Data.ID, &b1, "usd", "", now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := captchas.UpdateBalance(created.Data.ID, &b2, "usd", "", now.Add(-1*time.Hour)); err != nil {
		t.Fatal(err)
	}

	// Fix currency to CNY via PUT; historical numbers MUST stay 100.0 and 88.5 while units become cny.
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/captcha-configs/1", bytes.NewBufferString(`{
		"name":"2Cap-RMB",
		"type":"2captcha",
		"currency":"cny",
		"enabled":true
	}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("update captcha status = %d, body = %s", rec.Code, rec.Body.String())
	}

	statsMap, err := captchas.SpendStatsBatch([]uint{created.Data.ID}, now)
	if err != nil {
		t.Fatal(err)
	}
	stats := statsMap[created.Data.ID]
	if stats.SpendUnit != "cny" || stats.TotalSpend != 11.5 || stats.Samples != 2 {
		t.Fatalf("unexpected spend stats after currency fix: %+v", stats)
	}
	var snaps []storage.CaptchaBalanceSnapshot
	if err := db.Where("captcha_config_id = ?", created.Data.ID).Order("sampled_at ASC").Find(&snaps).Error; err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 2 || snaps[0].Balance != 100.0 || snaps[1].Balance != 88.5 || snaps[0].Unit != "cny" || snaps[1].Unit != "cny" {
		t.Fatalf("historical snapshots mutated unexpectedly: %+v", snaps)
	}
}
