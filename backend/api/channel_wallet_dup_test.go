package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func urlParseForTest(rawDSN string) (func(user, pass string) string, error) {
	u, err := url.Parse(rawDSN)
	if err != nil || u.Scheme == "" {
		return nil, err
	}
	return func(user, pass string) string {
		clone := *u
		clone.User = url.UserPassword(user, pass)
		return clone.String()
	}, nil
}

func TestCheckDuplicateChannelWallet(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d := openTestSQLiteGorm(t)
	cipher, err := crypto.NewCipher("test-wallet-dup-secret-32-bytes!!")
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	d.Cipher = cipher
	d.Channels = storage.NewChannels(d.DB)

	rawTokenFull, _ := json.Marshal(map[string]string{
		"access_token": "tok-full-account-1234567890",
		"user_id":      "88421",
	})
	encFull, err := cipher.Encrypt(string(rawTokenFull))
	if err != nil {
		t.Fatal(err)
	}
	fullCh := storage.Channel{
		InstanceID:     "main",
		Name:           "Supplier Full",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://api.vendor.example/",
		Username:       "ops@vendor.example",
		CredentialMode: storage.CredentialModeToken,
		PasswordCipher: encFull,
		MonitorEnabled: true,
	}
	if err := d.DB.Create(&fullCh).Error; err != nil {
		t.Fatal(err)
	}

	rawAPIKey := "sk-abcd1234567890wxyz"
	identityHash := autopilotAccountIdentity(ohlaoAccountKeyBaseline{
		BaseURL: "https://api.vendor.example",
		APIKey:  rawAPIKey,
	})
	linkedJSON, _ := json.Marshal(map[int64]string{101: identityHash})
	snap := storage.OHLaoUpstreamKeySnapshot{
		ChannelID:             fullCh.ID,
		UpstreamKeyID:         55,
		ChannelName:           fullCh.Name,
		KeyName:               "main-key",
		KeyMasked:             "sk-abcd****wxyz",
		UpstreamGroup:         "default",
		UpstreamStatus:        1,
		LinkedCredentialsJSON: string(linkedJSON),
		LastSeenAt:            time.Now(),
		FirstSeenAt:           time.Now(),
	}
	if err := d.DB.Create(&snap).Error; err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	registerChannels(router.Group("/api"), d)

	postCheck := func(payload map[string]any) []channelWalletDupWarning {
		t.Helper()
		b, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/channels/check-duplicate-wallet", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			Data struct {
				Warnings []channelWalletDupWarning `json:"warnings"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Data.Warnings
	}

	// 1. Same domain but completely different wallet/account -> zero warnings.
	if ws := postCheck(map[string]any{
		"type":            "newapi",
		"site_url":        "https://api.vendor.example",
		"username":        "other@vendor.example",
		"credential_mode": "password",
	}); len(ws) != 0 {
		t.Fatalf("same host different account must not warn: %+v", ws)
	}

	// 2. Same domain + same username -> confirmed, masked username.
	ws := postCheck(map[string]any{
		"type":            "newapi",
		"site_url":        "https://API.VENDOR.EXAMPLE/",
		"username":        "OPS@vendor.example",
		"credential_mode": "password",
	})
	if len(ws) != 1 || ws[0].Level != "confirmed" || strings.Contains(ws[0].Reason, "ops@vendor.example") {
		t.Fatalf("expected confirmed masked username warning, got %+v", ws)
	}

	// 3. Same domain + same user_id -> confirmed, masked user_id.
	tokSameUID, _ := json.Marshal(map[string]string{"access_token": "tok-other-0000000000", "user_id": "88421"})
	ws = postCheck(map[string]any{
		"type":             "newapi",
		"site_url":         "https://api.vendor.example",
		"credential_mode":  "token",
		"token_credential": string(tokSameUID),
	})
	if len(ws) != 1 || ws[0].Level != "confirmed" || strings.Contains(ws[0].Reason, "88421") {
		t.Fatalf("expected confirmed masked user_id warning, got %+v", ws)
	}

	// 4. Cross-login mode: Key-Only candidate matches full-login channel's snapshot hash -> confirmed, zero raw secret leak.
	tokExactKey, _ := json.Marshal(map[string]string{"api_key": rawAPIKey})
	ws = postCheck(map[string]any{
		"type":             "newapi",
		"site_url":         "https://api.vendor.example",
		"credential_mode":  "token",
		"token_credential": string(tokExactKey),
	})
	if len(ws) != 1 || ws[0].Level != "confirmed" || strings.Contains(ws[0].Reason, rawAPIKey) {
		t.Fatalf("expected confirmed cross-mode key warning without secret leak, got %+v", ws)
	}

	// 5. Cross-login mode mask-only match -> possible, zero raw secret leak.
	maskOnlyKey := "sk-abcd9999999999wxyz"
	tokMaskKey, _ := json.Marshal(map[string]string{"api_key": maskOnlyKey})
	ws = postCheck(map[string]any{
		"type":             "newapi",
		"site_url":         "https://api.vendor.example",
		"credential_mode":  "token",
		"token_credential": string(tokMaskKey),
	})
	if len(ws) != 1 || ws[0].Level != "possible" || strings.Contains(ws[0].Reason, maskOnlyKey) {
		t.Fatalf("expected possible mask warning without secret leak, got %+v", ws)
	}

	// 6. Existing Key-Only channel + full-login channel both listed by GET /api/channels surface duplicate_wallet_warnings.
	encKeyOnly, err := cipher.Encrypt(string(tokExactKey))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Create(&storage.Channel{
		InstanceID:     "main",
		Name:           "Supplier KeyOnly",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://api.vendor.example",
		CredentialMode: storage.CredentialModeToken,
		PasswordCipher: encKeyOnly,
		MonitorEnabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, httptest.NewRequest(http.MethodGet, "/api/channels", nil))
	if wList.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", wList.Code, wList.Body.String())
	}
	var listResp struct {
		Data []channelOutput `json:"data"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data) != 2 || len(listResp.Data[0].DuplicateWalletWarnings) == 0 || len(listResp.Data[1].DuplicateWalletWarnings) == 0 {
		t.Fatalf("expected bidirectional duplicate_wallet_warnings on GET /api/channels, got %+v", listResp.Data)
	}
}
