package sub2api

import (
	"context"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestAccountSessionGuardsRejectNilAndKeyOnlySessions(t *testing.T) {
	c := New()
	ch := &connector.Channel{SiteURL: "https://sub.example.com"}

	sessions := []struct {
		name string
		sess *connector.AuthSession
	}{
		{"nil session", nil},
		{"api-key only session", &connector.AuthSession{APIKey: "sk-key-only"}},
		{"empty access token", &connector.AuthSession{AccessToken: "   "}},
	}

	for _, tc := range sessions {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := c.CreateRecharge(context.Background(), ch, tc.sess, connector.RechargeRequest{PaymentMethod: "alipay", Amount: 10}); err == nil {
				t.Fatal("CreateRecharge should reject invalid session")
			}
			if _, err := c.CreateSubscription(context.Background(), ch, tc.sess, connector.SubscriptionRequest{PlanID: "1", PaymentMethod: "alipay"}); err == nil {
				t.Fatal("CreateSubscription should reject invalid session")
			}
			if _, err := c.CreateAPIKey(context.Background(), ch, tc.sess, connector.APIKeyCreateRequest{Name: "k"}); err == nil {
				t.Fatal("CreateAPIKey should reject invalid session")
			}
			name := "k2"
			if _, err := c.UpdateAPIKey(context.Background(), ch, tc.sess, 1, connector.APIKeyUpdateRequest{Name: &name}); err == nil {
				t.Fatal("UpdateAPIKey should reject invalid session")
			}
			if err := c.DeleteAPIKey(context.Background(), ch, tc.sess, 1); err == nil {
				t.Fatal("DeleteAPIKey should reject invalid session")
			}
		})
	}
}
