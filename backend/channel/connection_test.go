package channel

import (
	"context"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

type preparedConnector struct {
	retryConnector
	httpConfig connector.HTTPConfig
	proxy      string
}

func (c *preparedConnector) SetHTTPConfig(cfg connector.HTTPConfig) { c.httpConfig = cfg }
func (c *preparedConnector) SetProxy(proxy string)                  { c.proxy = proxy }

func TestSharedPreparationPreservesConfigurationAndSessionRecovery(t *testing.T) {
	s, cipher := testService(t)
	conn := &preparedConnector{retryConnector: retryConnector{fail: true}}
	const kind = connector.ChannelType("shared-preparation-test")
	connector.Register(kind, func() connector.Connector { return conn })
	s.UpdateUpstreamConfig(config.UpstreamConfig{TimeoutSeconds: 12, UserAgent: "ops-fixture"})
	s.UpdateProxyConfig(config.ProxyConfig{Enabled: true, Protocol: "http", Host: "127.0.0.1", Port: 8080})
	credential, err := cipher.Encrypt("first-password")
	if err != nil {
		t.Fatal(err)
	}
	c := &storage.Channel{Name: "fixture", Type: storage.ChannelType(kind), SiteURL: "https://fixture.test", Username: "fixture", PasswordCipher: credential, ProxyEnabled: true}
	if err := s.Channels.Create(c); err != nil {
		t.Fatal(err)
	}
	resolved, _, err := PrepareConnector(context.Background(), s, c)
	if err != nil || resolved.ProxyURL != "http://127.0.0.1:8080" || conn.proxy != resolved.ProxyURL || conn.httpConfig.Timeout != 12*time.Second || conn.httpConfig.UserAgent != "ops-fixture" {
		t.Fatalf("shared configuration missing: resolved=%+v config=%+v err=%v", resolved, conn.httpConfig, err)
	}
	if conn.calls.Load() != 0 {
		t.Fatal("capability preparation must not log in")
	}
	for i := 0; i < 3; i++ {
		if _, _, _, err := PrepareSession(context.Background(), s, c); err == nil {
			t.Fatal("failed login reported success")
		}
	}
	if conn.calls.Load() != 1 {
		t.Fatal("collectors bypassed shared login backoff")
	}
	c.PasswordCipher, err = cipher.Encrypt("corrected-password")
	if err != nil {
		t.Fatal(err)
	}
	conn.fail = false
	if _, _, session, err := PrepareSession(context.Background(), s, c); err != nil || session == nil {
		t.Fatalf("credential correction did not recover: %v", err)
	}
	if _, _, _, err := PrepareSession(context.Background(), s, c); err != nil {
		t.Fatal(err)
	}
	if conn.calls.Load() != 2 {
		t.Fatal("successful session was not reused")
	}
}
