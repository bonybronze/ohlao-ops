package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestNewAPISupplyLifecycle(t *testing.T) {
	for _, mode := range []string{"create", "reuse", "unconfirmed", "step-up"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("SUB2API_DATABASE_DSN", "")
			t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
			d, _, _ := newQuickBootstrapTestDeps(t)
			var mu sync.Mutex
			channels := []gin.H{{"id": 1, "name": "main", "type": 1, "status": 1, "group": "retail,vip", "base_url": "https://other.example", "models": "model-alpha"}}
			if mode == "reuse" {
				channels = append(channels, gin.H{"id": 23, "name": "already exists", "type": 1, "status": 2, "group": "retail", "base_url": "https://up.example", "models": "model-alpha"})
			}
			creates, imports, enabled := 0, 0, 0
			proofs := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				respond := func(v any) { _ = json.NewEncoder(w).Encode(gin.H{"success": true, "data": v}) }
				if r.URL.Path != "/api/channel/23/key" && r.Header.Get("X-Security-Proof") != "" {
					t.Error("misdirected proof")
				}
				switch {
				case r.URL.Path == "/api/verify/methods" && r.URL.Query().Get("scope") == "channel.key.read":
					respond(gin.H{"scope": "channel.key.read", "methods": []gin.H{{"method": "2fa", "available": true}}})
				case r.URL.Path == "/api/verify":
					var in struct {
						Scope, Method, Code string
						Context             struct {
							ID int64 `json:"channel_id"`
						}
					}
					if json.NewDecoder(r.Body).Decode(&in) != nil || in.Scope != "channel.key.read" || in.Method != "2fa" || in.Context.ID != 23 || in.Code != "012345" {
						t.Error("wrong proof request")
					}
					proofs++
					respond(gin.H{"scope": in.Scope, "method": in.Method, "proof_token": "single-use-test"})
				case r.URL.Path == "/api/group/":
					respond([]string{"retail", "vip", "empty"})
				case r.URL.Path == "/api/channel/" && r.Method == "GET":
					respond(gin.H{"items": channels, "total": len(channels)})
				case r.URL.Path == "/api/channel/" && r.Method == "POST":
					var req struct {
						Mode    string
						Channel gin.H
					}
					_ = json.NewDecoder(r.Body).Decode(&req)
					if req.Mode != "single" || req.Channel["key"] != "sk-synthetic-key" || req.Channel["status"] != float64(2) || req.Channel["group"] != "retail" {
						t.Error("unsafe channel creation")
					}
					imports++
					req.Channel["id"] = 23
					delete(req.Channel, "key")
					if mode != "unconfirmed" {
						channels = append(channels, req.Channel)
					}
					w.WriteHeader(504)
				case r.URL.Path == "/api/channel/23/key":
					if mode == "step-up" && r.Header.Get("X-Security-Proof") != "single-use-test" {
						w.WriteHeader(403)
						fmt.Fprint(w, `{"success":false,"code":"SECURITY_PROOF_REQUIRED"}`)
						return
					}
					respond(gin.H{"key": "sk-synthetic-key"})
				case r.URL.Path == "/api/channel/23/status":
					enabled++
					channels[1]["status"] = 1
					respond(true)
				case r.URL.Path == "/api/log/":
					respond([]any{})
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					w.WriteHeader(400)
				}
			}))
			defer server.Close()
			encrypted, _ := d.Cipher.Encrypt("1:synthetic-token")
			site := storage.OwnedSite{Name: "test", SiteRole: "site", SiteKind: "newapi", URL: server.URL, Enabled: true, CollectorSecretCipher: encrypted}
			if err := d.OwnedSites.Create(&site); err != nil {
				t.Fatal(err)
			}
			for _, v := range []any{&storage.Channel{ID: 7, InstanceID: ownedInstanceID(site.ID), Name: "upstream", Type: storage.ChannelTypeNewAPI, SiteURL: "https://up.example", DiscountRate: 1}, &storage.RateSnapshot{ChannelID: 7, ModelName: "vip", Ratio: .1, LastSeenAt: time.Now()}, &storage.UpstreamModel{ChannelID: 7, GroupName: "vip", ModelName: "model-alpha", BillingKind: storage.BillingKindToken, FetchedAt: time.Now()}} {
				if err := d.DB.Create(v).Error; err != nil {
					t.Fatal(err)
				}
			}
			svc := &channelKeysSvcStub{}
			d.ChannelSvc = svc
			svc.groups = []connector.APIKeyGroup{{Name: "vip", Ratio: .1}}
			setKey := func(name string) {
				svc.keysByQuery = []connector.APIKey{{ID: 22, Name: name, Group: "vip", Status: "active", Key: "***", UnlimitedQuota: true}}
			}
			if mode == "reuse" {
				setKey("existing")
				if err := d.DB.Create(&storage.OHLaoUpstreamKeySnapshot{ChannelID: 7, UpstreamKeyID: 22, UpstreamGroup: "vip", UpstreamStatus: 1, UnlimitedQuota: true, LinkedAccountIDsJSON: "[1]", LastSeenAt: time.Now()}).Error; err != nil {
					t.Fatal(err)
				}
			}
			svc.createFn = func(req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
				creates++
				if req.Quota == nil || *req.Quota != 10 {
					t.Fatal("quota missing")
				}
				setKey(req.Name)
				return nil, context.DeadlineExceeded
			}
			svc.revealFn = func(id int64) (string, error) { return "synthetic-key", nil }
			router := gin.New()
			router.Use(guardInstanceWrites(d))
			registerOwnedSites(router.Group("/api"), d)
			target := ownedInstanceID(site.ID)
			call := func(action string, in any, want int) []byte {
				t.Helper()
				method := "POST"
				if in == nil {
					method = "GET"
				}
				data, _ := json.Marshal(in)
				r := httptest.NewRequest(method, fmt.Sprintf("/api/owned-sites/%d/newapi/supply/%s", site.ID, action), bytes.NewReader(data))
				r.Header.Set("X-OPS-Instance", target)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				if w.Code != want || strings.Contains(w.Body.String(), "synthetic-key") || strings.Contains(w.Body.String(), "single-use-test") || strings.Contains(w.Body.String(), `"code":"012345"`) {
					t.Fatalf("%s got %d want %d: %s", action, w.Code, want, w.Body.String())
				}
				return w.Body.Bytes()
			}
			var matrix struct {
				Data struct{ Groups []OHLaoGroupEconomicsRow }
			}
			if err := json.Unmarshal(call("groups", nil, 200), &matrix); err != nil || len(matrix.Data.Groups) != 3 {
				t.Fatal("unexpected sales groups")
			}
			row := matrix.Data.Groups[1]
			if row.GroupName != "retail" || row.Coverage.Providers["model-alpha"] != 1 {
				t.Fatal("group coverage")
			}
			body := gin.H{"group_id": row.GroupID, "group_name": "retail", "manual_sell_rate": 1, "required_models": []string{"model-alpha"}}
			preview := func() supplyOffer {
				t.Helper()
				var res struct {
					Data struct{ Offers []supplyOffer }
				}
				if err := json.Unmarshal(call("preview", body, 200), &res); err != nil || len(res.Data.Offers) != 1 {
					t.Fatal("no preview")
				}
				o := res.Data.Offers[0]
				body["revision"] = o.Revision
				body["source"] = o.Source
				body["channel_id"] = o.ChannelID
				return o
			}
			if preview().Block == "" {
				t.Fatal("admission without price")
			}
			call("contract", body, 200)
			o := preview()
			if o.Block != "" {
				t.Fatal(o.Block)
			}
			body["max_cost"] = o.Cost
			body["create_key"] = true
			body["create_account"] = true
			target = "main"
			call("enroll", body, 409)
			target = ownedInstanceID(site.ID)
			t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "true")
			call("enroll", body, 403)
			t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
			if mode != "reuse" {
				call("enroll", body, 409)
				body["key_quota"] = 10
			}
			if mode == "unconfirmed" {
				call("enroll", body, 409)
				preview()
				call("enroll", body, 409)
				mu.Lock()
				defer mu.Unlock()
				if creates != 1 || imports != 1 || enabled != 0 {
					t.Fatal("repeated uncertain write")
				}
				return
			}
			challenge := func(action string) {
				t.Helper()
				var reply struct{ Verification newAPIKeyVerification }
				if json.Unmarshal(call(action, body, 409), &reply) != nil || reply.Verification.ChannelID != 23 || reply.Verification.Origin != server.URL || reply.Verification.Code != "" {
					t.Fatal("missing or invalid verification target")
				}
				if action == "enroll" {
					preview()
					body["create_account"] = false
					body["create_key"] = false
				}
				v := reply.Verification
				v.Code = "012345"
				v.ChannelID = 42
				body["verification"] = &v
				call(action, body, 409)
				v.ChannelID = 23
			}
			if mode == "step-up" {
				challenge("enroll")
			}
			call("enroll", body, 200)
			delete(body, "verification")
			o = preview()
			if o.Pool == nil || o.Pool.State != "ready" || o.Pool.AccountID != 23 {
				t.Fatal("standby not verified")
			}
			call("enroll", body, 200)
			t.Setenv("SUB2API_DATABASE_DSN", "postgres://offline.invalid/sub")
			if mode == "reuse" {
				call("withdraw", body, 200)
				if preview().Pool.State != "withdrawn" {
					t.Fatal("withdrawal failed")
				}
				mu.Lock()
				defer mu.Unlock()
				if creates+imports+enabled != 0 || len(svc.deletedIDs) != 0 {
					t.Fatal("reuse mutated resources")
				}
				return
			}
			call("promote", body, 409)
			body["traffic"] = true
			svc.groups[0].Ratio = 2
			call("promote", body, 409)
			svc.groups[0].Ratio = .1
			if mode == "step-up" {
				challenge("promote")
			}
			call("promote", body, 200)
			delete(body, "verification")
			call("promote", body, 409)
			if preview().Pool.State != "serving" {
				t.Fatal("promotion missing")
			}
			mu.Lock()
			defer mu.Unlock()
			if mode == "step-up" && proofs != 2 {
				t.Fatal("unexpected proof count", proofs)
			}
			if creates != 1 || imports != 1 || enabled != 1 {
				t.Fatal("duplicate writes")
			}
		})
	}
}
