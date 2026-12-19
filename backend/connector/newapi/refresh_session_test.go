package newapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestRefreshSessionSendsOriginAndClassifiesAuthRejection(t *testing.T) {
	t.Run("sends same-origin Origin header and rotates refresh cookie", func(t *testing.T) {
		var gotOrigin, gotCookie, gotUser string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/subpath/api/user/auth/refresh" {
				http.NotFound(w, r)
				return
			}
			gotOrigin = r.Header.Get("Origin")
			gotCookie = r.Header.Get("Cookie")
			gotUser = r.Header.Get("New-Api-User")
			http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "rot-2", HttpOnly: true})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true,"data":{"access_token":"jwt-new","access_expires_at":4102444800}}`))
		}))
		defer srv.Close()

		client := New()
		ch := &connector.Channel{SiteURL: srv.URL + "/subpath"}
		refreshed, err := client.RefreshSession(context.Background(), ch, &connector.AuthSession{
			UserID:       "42",
			RefreshToken: "new_api_refresh=rot-1",
		})
		if err != nil {
			t.Fatalf("RefreshSession: %v", err)
		}
		if gotOrigin != srv.URL {
			t.Fatalf("Origin = %q, want %q", gotOrigin, srv.URL)
		}
		if gotCookie != "new_api_refresh=rot-1" || gotUser != "42" {
			t.Fatalf("unexpected headers cookie=%q user=%q", gotCookie, gotUser)
		}
		if refreshed.AccessToken != "jwt-new" || refreshed.RefreshToken != "new_api_refresh=rot-2" {
			t.Fatalf("unexpected refreshed session: %+v", refreshed)
		}
	})

	t.Run("HTTP 200 expired refresh message is auth rejected while busy is transient", func(t *testing.T) {
		msg := "refresh token expired"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":false,"message":"` + msg + `"}`))
		}))
		defer srv.Close()

		client := New()
		ch := &connector.Channel{SiteURL: srv.URL}
		sess := &connector.AuthSession{UserID: "1", RefreshToken: "new_api_refresh=abc"}

		_, err := client.RefreshSession(context.Background(), ch, sess)
		if !connector.IsAuthRejectedError(err) {
			t.Fatalf("expected expired message to be auth rejected, got %v", err)
		}

		msg = "concurrent refresh in progress, please retry"
		_, err = client.RefreshSession(context.Background(), ch, sess)
		if connector.IsAuthRejectedError(err) {
			t.Fatalf("expected busy message NOT to be auth rejected, got %v", err)
		}
	})
}
