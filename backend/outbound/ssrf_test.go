package outbound

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateTargetIPAndURLBlocksSSRF(t *testing.T) {
	defer SetAllowPrivateTargetsForTest(false)()

	blockedIPs := []string{
		"127.0.0.1",
		"127.255.255.254",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.10",
		"169.254.169.254",
		"0.0.0.0",
		"::1",
		"fe80::1",
		"fc00::1",
		"::ffff:127.0.0.1",
		"::ffff:169.254.169.254",
	}
	for _, raw := range blockedIPs {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("failed to parse test IP %q", raw)
		}
		if err := ValidateTargetIP(ip); err == nil {
			t.Fatalf("expected ValidateTargetIP(%s) to be blocked", raw)
		}
	}

	if err := ValidateTargetIP(net.ParseIP("93.184.216.34")); err != nil {
		t.Fatalf("expected public IP to pass, got %v", err)
	}

	blockedURLs := []string{
		"http://localhost/admin",
		"https://sub.localhost/api",
		"http://db.internal:5432/",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]:8080/",
		"ftp://example.com/file",
		"file:///etc/passwd",
	}
	for _, u := range blockedURLs {
		if _, err := ValidateOutboundURL(u); err == nil {
			t.Fatalf("expected ValidateOutboundURL(%q) to fail", u)
		}
	}
	if _, err := ValidateOutboundURL("https://api.example.com/v1/chat/completions"); err != nil {
		t.Fatalf("expected valid public HTTPS url to pass, got %v", err)
	}
}

func TestSafeDialContextBlocksLoopbackAndAllowsWhenHookEnabled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	client := &http.Client{
		Timeout:       3 * time.Second,
		Transport:     NewSafeTransport(2*time.Second, 2*time.Second, 2*time.Second),
		CheckRedirect: SafeRedirectCheck,
	}

	SetAllowPrivateTargetsForTest(false)
	resp, err := client.Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("expected safe transport to block loopback httptest server %s", srv.URL)
	}
	if !strings.Contains(err.Error(), "SSRF") {
		t.Fatalf("expected SSRF error, got %v", err)
	}

	defer SetAllowPrivateTargetsForTest(true)()
	resp, err = client.Get(srv.URL)
	if err != nil {
		t.Fatalf("expected test hook to allow httptest server, got %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
}

func TestSafeDialContextRejectsInvalidHostOrPort(t *testing.T) {
	defer SetAllowPrivateTargetsForTest(false)()
	dial := NewSafeDialContext(nil, nil)
	if _, err := dial(context.Background(), "tcp", "localhost:80"); err == nil {
		t.Fatal("expected localhost dial to be rejected")
	}
	if _, err := dial(context.Background(), "tcp", "169.254.169.254:80"); err == nil {
		t.Fatal("expected metadata IP dial to be rejected")
	}
}
