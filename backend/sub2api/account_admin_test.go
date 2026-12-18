package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountAdminClientCreateUpdateStatusDelete(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")

	var gotIdem string
	var gotCreateBody map[string]any
	var gotUpdateBody map[string]any
	var gotDeletePath string
	var returnConflict bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "adm-key" || r.Header.Get("Authorization") != "Bearer adm-key" {
			t.Fatalf("missing auth headers: x-api-key=%q auth=%q", r.Header.Get("X-API-Key"), r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/accounts":
			gotIdem = r.Header.Get("Idempotency-Key")
			if err := json.NewDecoder(r.Body).Decode(&gotCreateBody); err != nil {
				t.Fatalf("decode create body: %v", err)
			}
			if returnConflict {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"mixed_channel_warning","message":"该分组存在混合渠道风险"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":701,"name":"XT · Plus","platform":"openai","type":"apikey","status":"active","schedulable":true,"group_ids":[11,12]}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/admin/accounts/701":
			if err := json.NewDecoder(r.Body).Decode(&gotUpdateBody); err != nil {
				t.Fatalf("decode update body: %v", err)
			}
			if returnConflict {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"mixed_channel_warning","message":"该分组存在混合渠道风险"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":701,"name":"XT · Plus","platform":"openai","type":"apikey","status":"inactive","schedulable":false,"group_ids":[]}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/admin/accounts/701":
			gotDeletePath = r.URL.Path
			_, _ = w.Write([]byte(`{"code":0,"message":"deleted"}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()

	client := NewAccountAdminClient(srv.URL, "adm-key", nil)
	ctx := context.Background()

	// CreateAccount normal path + idempotency key
	created, err := client.CreateAccount(ctx, CreateAccountRequest{
		Name:        "XT · Plus",
		Platform:    "openai",
		Type:        "apikey",
		Credentials: map[string]any{"api_key": "sk-secret-plain", "base_url": "https://xt.example.com/v1"},
		Concurrency: 5,
		Priority:    10,
		GroupIDs:    []int64{11, 12},
	}, "ohlao-ops-provision-3-99")
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if created.ID != 701 || len(created.GroupIDs) != 2 {
		t.Fatalf("created = %#v", created)
	}
	if gotIdem != "ohlao-ops-provision-3-99" {
		t.Fatalf("Idempotency-Key = %q", gotIdem)
	}
	if gotCreateBody["platform"] != "openai" {
		t.Fatalf("create body = %#v", gotCreateBody)
	}

	// UpdateAccountGroups returns MixedChannelConflictError on 409
	returnConflict = true
	_, err = client.UpdateAccountGroups(ctx, 701, []int64{11, 99}, false)
	var conflictErr *MixedChannelConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("expected MixedChannelConflictError, got %v", err)
	}

	// Retry with confirmMixedChannel = true succeeds
	returnConflict = false
	updated, err := client.UpdateAccountGroups(ctx, 701, []int64{11, 11, 99}, true)
	if err != nil {
		t.Fatalf("UpdateAccountGroups retry: %v", err)
	}
	if updated.ID != 701 {
		t.Fatalf("updated = %#v", updated)
	}
	if gotUpdateBody["confirm_mixed_channel_risk"] != true {
		t.Fatalf("expected confirm_mixed_channel_risk=true, got %#v", gotUpdateBody)
	}
	gids := gotUpdateBody["group_ids"].([]any)
	if len(gids) != 2 {
		t.Fatalf("expected deduplicated group_ids, got %#v", gids)
	}

	// SetAccountStatus inactive + empty groups
	emptyGroups := []int64{}
	disabled, err := client.SetAccountStatus(ctx, 701, "inactive", &emptyGroups)
	if err != nil {
		t.Fatalf("SetAccountStatus: %v", err)
	}
	if disabled.Status != "inactive" {
		t.Fatalf("disabled status = %q", disabled.Status)
	}

	// DeleteAccount
	if err := client.DeleteAccount(ctx, 701); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	if gotDeletePath != "/api/v1/admin/accounts/701" {
		t.Fatalf("delete path = %q", gotDeletePath)
	}
}

func TestAccountAdminClientWriteDisabledAndSecretSafeErrors(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	client := NewAccountAdminClient("http://127.0.0.1:9999", "adm-key", nil)
	ctx := context.Background()

	if _, err := client.CreateAccount(ctx, CreateAccountRequest{
		Name:        "a",
		Platform:    "openai",
		Credentials: map[string]any{"api_key": "sk-do-not-leak"},
	}, "k"); !errors.Is(err, ErrWriteDisabled) {
		t.Fatalf("CreateAccount write disabled err = %v", err)
	}
	if _, err := client.UpdateAccountGroups(ctx, 1, []int64{2}, false); !errors.Is(err, ErrWriteDisabled) {
		t.Fatalf("UpdateAccountGroups write disabled err = %v", err)
	}
	if _, err := client.SetAccountStatus(ctx, 1, "inactive", nil); !errors.Is(err, ErrWriteDisabled) {
		t.Fatalf("SetAccountStatus write disabled err = %v", err)
	}
	if err := client.DeleteAccount(ctx, 1); !errors.Is(err, ErrWriteDisabled) {
		t.Fatalf("DeleteAccount write disabled err = %v", err)
	}

	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"bad base_url"}`))
	}))
	defer srv.Close()

	client2 := NewAccountAdminClient(srv.URL, "adm-key", nil)
	_, err := client2.CreateAccount(ctx, CreateAccountRequest{
		Name:        "a",
		Platform:    "openai",
		Credentials: map[string]any{"api_key": "sk-top-secret-xyz"},
	}, "")
	if err == nil || strings.Contains(err.Error(), "sk-top-secret-xyz") {
		t.Fatalf("error must exist and not leak plaintext api_key: %v", err)
	}
}

func TestImportStandbyPreventsDefaultGroupBinding(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/api/v1/admin/accounts/data" || r.Header.Get("Idempotency-Key") != "source" || body["skip_default_group_bind"] != true || len(body["group_ids"].([]any)) > 0 {
			t.Error("unexpected binding")
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"account_created":1}}`))
	}))
	defer srv.Close()
	client := NewAccountAdminClient(srv.URL, "fixture", srv.Client()).(*httpAccountAdminClient)
	if err := client.ImportStandby(context.Background(), CreateAccountRequest{Type: "apikey"}, "source"); err != nil {
		t.Fatal(err)
	}
	if err := client.ImportStandby(context.Background(), CreateAccountRequest{Type: "apikey", GroupIDs: []int64{1}}, "source"); err == nil || calls != 1 {
		t.Fatal("live membership must be rejected")
	}
}
