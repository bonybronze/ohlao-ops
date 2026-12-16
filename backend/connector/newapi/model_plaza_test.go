package newapi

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
		items      int
		complete   bool
	}{
		{"expanded", `{"success":true,"total":1,"data":[{"model_name":"one","enable_groups":["a","b"]}]}`, 2, true},
		{"business failure", `{"success":false,"data":[{"model_name":"one"}]}`, 0, false},
		{"partial", `{"success":true,"partial":true,"data":[{"model_name":"one"}]}`, 1, false},
		{"nested outer", `{"success":true,"complete":false,"data":{"data":[{"model_name":"one"}]}}`, 1, false},
		{"nested inner", `{"success":true,"data":{"has_more":true,"data":[{"model_name":"one"}]}}`, 1, false},
		{"nested complete", `{"success":true,"data":{"data":[{"model_name":"one"}]}}`, 1, true},
		{"more pages", `{"success":true,"page":1,"pages":2,"data":[{"model_name":"one"}]}`, 1, false},
		{"raw count", `{"success":true,"total":2,"data":[{"model_name":"one","enable_groups":["a","b"]}]}`, 2, false},
		{"invalid", `{"success":true,"data":[{"model_name":"one"},{"model_name":" "}]}`, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			got, err := New().GetModelPlaza(context.Background(), &connector.Channel{SiteURL: server.URL}, nil)
			if tc.items == 0 {
				if err == nil || got != nil {
					t.Fatal("expected business failure")
				}
				return
			}
			if err != nil || got.Complete != tc.complete || len(got.Items) != tc.items {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}
