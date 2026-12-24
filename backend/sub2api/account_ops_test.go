package sub2api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountOpsClientProbeAdminKeyCapabilities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-API-Key")
		switch r.URL.Path {
		case "/api/v1/admin/accounts":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[]}`))
		case "/api/v1/admin/account-health":
			if strings.HasPrefix(key, "adm_sc_restricted") {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"forbidden"}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":{"enabled":true}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Restricted scoped key detects missing health permission cleanly.
	restricted := NewAccountOpsClientWithConfig(srv.URL, "adm_sc_restricted_123", srv.Client())
	caps := restricted.ProbeAdminKeyCapabilities(context.Background(), true)
	if !caps.ScopedKey || !caps.AccountsRead || caps.AccountHealthRead {
		t.Fatalf("unexpected restricted caps: %+v", caps)
	}
	if !strings.Contains(caps.Summary, "受限 Scope Key") {
		t.Fatalf("expected scoped key hint in summary, got %q", caps.Summary)
	}

	// Full admin key unlocks all capabilities.
	full := NewAccountOpsClientWithConfig(srv.URL, "global-admin-key", srv.Client())
	fullCaps := full.ProbeAdminKeyCapabilities(context.Background(), true)
	if fullCaps.ScopedKey || !fullCaps.AccountsRead || !fullCaps.AccountHealthRead {
		t.Fatalf("unexpected full admin caps: %+v", fullCaps)
	}
}
