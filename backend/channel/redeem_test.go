package channel

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	_ "github.com/bejix/upstream-ops/backend/connector/sub2api"
	"github.com/bejix/upstream-ops/backend/storage"
)

func TestRedeemCodeRefreshesRejectedSessionOnly(t *testing.T) {
	for _, mode := range []storage.CredentialMode{storage.CredentialModePassword, storage.CredentialModeToken} {
		for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusBadGateway} {
			t.Run(fmt.Sprintf("%s/%d", mode, status), func(t *testing.T) {
				refreshes, redeems := 0, 0
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/api/v1/auth/login":
						fmt.Fprint(w, `{"code":0,"data":{"access_token":"old-session","refresh_token":"test-refresh","expires_in":3600}}`)
					case "/api/v1/auth/me":
						// A read endpoint can still accept a token rejected by the write endpoint.
						fmt.Fprint(w, `{"code":0,"data":{"balance":10}}`)
					case "/api/v1/auth/refresh":
						refreshes++
						fmt.Fprint(w, `{"code":0,"data":{"access_token":"fresh-session","refresh_token":"test-refresh","expires_in":3600}}`)
					case "/api/v1/redeem":
						redeems++
						if r.Header.Get("Authorization") != "Bearer fresh-session" {
							w.WriteHeader(status)
							fmt.Fprint(w, `{"message":"credential rejected"}`)
							return
						}
						fmt.Fprint(w, `{"code":0,"data":{"type":"subscription","value":1}}`)
					default:
						http.NotFound(w, r)
					}
				}))
				defer srv.Close()
				svc, _ := testService(t)
				ch, err := svc.Create(CreateInput{Name: "redeem-test", Type: storage.ChannelTypeSub2API, SiteURL: srv.URL, Username: "test@example.test", Password: "test-password", CredentialMode: mode, TokenCredential: `{"access_token":"old-session","refresh_token":"test-refresh"}`})
				if err != nil {
					t.Fatal(err)
				}
				result, err := svc.RedeemCode(context.Background(), ch.ID, "TEST-CODE")
				if status == http.StatusUnauthorized {
					if err != nil || result == nil || refreshes != 1 || redeems != 2 {
						t.Fatalf("401 must refresh even if CheckAuth accepts old token: result=%+v err=%v refreshes=%d redeems=%d", result, err, refreshes, redeems)
					}
				} else if err == nil || refreshes != 0 || redeems != 1 {
					t.Fatalf("non-401 redemption retried: err=%v refreshes=%d redeems=%d", err, refreshes, redeems)
				}
			})
		}
	}
}
