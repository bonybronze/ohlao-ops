package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/gin-gonic/gin"
)

func TestLoginRememberMeRequest(t *testing.T) {
	authSvc, err := auth.New("admin", "test-password", "test-secret", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	d := &Deps{Runtime: runtimeconfig.New("", "", nil, nil, nil, nil, authSvc, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil)}
	router := gin.New()
	group := router.Group("/api")
	group.Use(d.Runtime.AuthMiddleware())
	registerAuth(group, d)
	for _, tc := range []struct {
		name   string
		body   string
		status int
		days   int
	}{
		{"legacy", `{"username":"admin","password":"test-password"}`, 200, 7},
		{"unchecked", `{"username":"admin","password":"test-password","remember_me":false}`, 200, 7},
		{"remembered", `{"username":"admin","password":"test-password","remember_me":true}`, 200, 30},
		{"bad password", `{"username":"admin","password":"wrong","remember_me":true}`, 401, 0},
		{"missing password", `{"username":"admin","remember_me":true}`, 400, 0},
		{"invalid flag", `{"username":"admin","password":"test-password","remember_me":"yes"}`, 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != tc.status {
				t.Fatalf("login status=%d want=%d", response.Code, tc.status)
			}
			if tc.status != http.StatusOK {
				return
			}
			var body struct {
				Data struct {
					Token     string `json:"token"`
					ExpiresAt int64  `json:"expires_at"`
				} `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			remaining := time.Until(time.Unix(body.Data.ExpiresAt, 0))
			want := time.Duration(tc.days) * 24 * time.Hour
			if remaining > want || remaining < want-2*time.Second {
				t.Fatalf("wrong lifetime: %s", remaining)
			}
			me := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
			me.Header.Set("Authorization", "Bearer "+body.Data.Token)
			meResponse := httptest.NewRecorder()
			router.ServeHTTP(meResponse, me)
			if meResponse.Code != http.StatusOK {
				t.Fatalf("new login rejected: %d", meResponse.Code)
			}
		})
	}
}
