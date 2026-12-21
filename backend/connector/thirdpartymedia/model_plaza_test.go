package thirdpartymedia

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestModelPlazaCompleteness(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		complete   bool
	}{
		{"display name", `{"models":[{"displayName":"one"}],"total":1}`, true},
		{"partial", `{"models":[{"name":"one"}],"complete":false}`, false},
		{"has more", `{"models":[{"name":"one"}],"hasMore":true}`, false},
		{"last page only", `{"models":[{"name":"one"}],"page":2,"totalPages":2}`, false},
		{"invalid", `{"models":[{"name":"one"},{"name":" "}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			got, err := New().GetModelPlaza(context.Background(), &connector.Channel{SiteURL: server.URL}, &connector.AuthSession{APIKey: "test"})
			if err != nil || got.Complete != tc.complete || len(got.Items) != 1 || got.Items[0].Name != "one" {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}
