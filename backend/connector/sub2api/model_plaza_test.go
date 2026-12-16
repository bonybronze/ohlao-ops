package sub2api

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
		name, body        string
		complete, wantErr bool
	}{
		{"groups not models", `{"code":0,"data":{"total":2,"groups":[{"models":[{"name":"one"}]},{"models":[]}]}}`, true, false},
		{"named empty group null models", `{"code":0,"data":{"groups":[{"id":1,"name":"g1","models":[{"name":"one"}]},{"id":2,"name":"empty","models":null}]}}`, true, false},
		{"business failure", `{"code":7,"data":{"groups":[{"models":[{"name":"one"}]}]}}`, false, true},
		{"missing code", `{"data":{"groups":[{"models":[{"name":"one"}]}]}}`, false, true},
		{"missing list on anonymous group", `{"code":0,"data":{"groups":[{"models":[{"name":"one"}]},{}]}}`, false, false},
		{"ambiguous total", `{"code":0,"data":{"total":20,"groups":[{"models":[{"name":"one"}]}]}}`, true, false},
		{"outer partial", `{"code":0,"partial":true,"data":{"groups":[{"models":[{"name":"one"}]}]}}`, false, false},
		{"more pages", `{"code":0,"data":{"page":1,"pages":2,"groups":[{"models":[{"name":"one"}]}]}}`, false, false},
		{"group incomplete", `{"code":0,"data":{"groups":[{"complete":false,"models":[{"name":"one"}]}]}}`, false, false},
		{"invalid", `{"code":0,"data":{"groups":[{"models":[{"name":"one"},null]}]}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-access" {
					t.Error("changed authorization")
				}
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			got, err := New().GetModelPlaza(context.Background(), &connector.Channel{SiteURL: server.URL}, &connector.AuthSession{AccessToken: "test-access", APIKey: "unused"})
			if (err != nil) != tc.wantErr || (err == nil && (got.Complete != tc.complete || len(got.Items) != 1)) {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}
