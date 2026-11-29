package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewWriterModeSelection(t *testing.T) {
	if w := NewWriter(WriterConfig{}); w.Mode() != "db" {
		t.Fatalf("empty config mode=%s, want db", w.Mode())
	}
	if w := NewWriter(WriterConfig{AdminURL: "https://sub.example", AdminAPIKey: "k"}); w.Mode() != "api" {
		t.Fatalf("configured admin url/key mode=%s, want api", w.Mode())
	}
	if w := NewWriter(WriterConfig{Mode: "db", AdminURL: "https://sub.example", AdminAPIKey: "k"}); w.Mode() != "db" {
		t.Fatalf("explicit db override mode=%s, want db", w.Mode())
	}
}

func TestAPIWriterMutationsAndErrorMapping(t *testing.T) {
	var seen []string
	var payloads []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret-key" || r.Header.Get("Authorization") != "Bearer secret-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Body != nil && r.ContentLength != 0 {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
				payloads = append(payloads, body)
			}
		}
		switch r.URL.Path {
		case "/api/v1/admin/accounts/12/schedulable":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":12,"schedulable":false}}`))
		case "/api/v1/admin/accounts/12":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":12,"status":"active","schedulable":true}}`))
		case "/api/v1/admin/groups/all":
			_, _ = w.Write([]byte(`{"code":0,"data":[{"id":9,"name":"std-group"}]}`))
		case "/api/v1/admin/groups/9":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":9,"name":"std-group","rate_multiplier":0.12}}`))
		case "/api/v1/admin/accounts/404/schedulable":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	w := NewWriter(WriterConfig{
		Mode:        "api",
		AdminURL:    srv.URL,
		AdminAPIKey: "secret-key",
		HTTPClient:  srv.Client(),
	})

	ctx := context.Background()
	resSched, err := w.SetAccountSchedulable(ctx, 12, false, "test pause")
	if err != nil || resSched.ID != 12 || resSched.Schedulable {
		t.Fatalf("SetAccountSchedulable failed: %+v %v", resSched, err)
	}
	resActive, err := w.SetAccountActive(ctx, 12, true, "test active")
	if err != nil || !resActive.Active || resActive.Status != "active" || !resActive.Schedulable {
		t.Fatalf("SetAccountActive failed: %+v %v", resActive, err)
	}
	resPrio, err := w.SetAccountPriority(ctx, 12, 20, "test prio")
	if err != nil || resPrio.Priority != 20 {
		t.Fatalf("SetAccountPriority failed: %+v %v", resPrio, err)
	}
	resGroup, err := w.SetGroupRate(ctx, "std-group", 0.12)
	if err != nil || resGroup.ID != 9 || resGroup.RateMultiplier != 0.12 {
		t.Fatalf("SetGroupRate failed: %+v %v", resGroup, err)
	}
	if err := w.SetAccountTempPause(ctx, 12, time.Now().Add(5*time.Minute), "ohlao-auto: open"); err != nil {
		t.Fatalf("SetAccountTempPause failed: %v", err)
	}
	if cleared, err := w.ClearAccountAutoPause(ctx, 12, "ohlao-auto:"); err != nil || !cleared {
		t.Fatalf("ClearAccountAutoPause failed: cleared=%v err=%v", cleared, err)
	}
	if cleared, err := w.ClearAccountAutoPause(ctx, 404, "ohlao-auto:"); err != nil || cleared {
		t.Fatalf("ClearAccountAutoPause missing expected (false,nil), got (%v,%v)", cleared, err)
	}
	if _, err := w.SetAccountSchedulable(ctx, 404, true, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	wantPaths := []string{
		"POST /api/v1/admin/accounts/12/schedulable",
		"PUT /api/v1/admin/accounts/12",
		"PUT /api/v1/admin/accounts/12",
		"GET /api/v1/admin/groups/all",
		"PUT /api/v1/admin/groups/9",
		"POST /api/v1/admin/accounts/12/schedulable",
		"POST /api/v1/admin/accounts/12/schedulable",
		"POST /api/v1/admin/accounts/404/schedulable",
		"POST /api/v1/admin/accounts/404/schedulable",
	}
	if len(seen) != len(wantPaths) {
		t.Fatalf("seen=%v, want %v", seen, wantPaths)
	}
	for i := range wantPaths {
		if seen[i] != wantPaths[i] {
			t.Fatalf("step %d path=%q, want %q", i, seen[i], wantPaths[i])
		}
	}
}

func TestAPIWriterHonorsWriteDisabledFlag(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
	w := NewWriter(WriterConfig{Mode: "api", AdminURL: "https://sub.example", AdminAPIKey: "k"})
	if _, err := w.SetGroupRate(context.Background(), "g", 0.1); !errors.Is(err, ErrWriteDisabled) {
		t.Fatalf("expected ErrWriteDisabled, got %v", err)
	}
}
