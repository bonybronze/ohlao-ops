package thirdpartyrelay

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestThirdPartyRelayBalanceUsagePricingAndKeys(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/skills/balance":
			if auth != "Bearer sk-user" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"balance":144.0,"unit":"算力","api_key_quota":{"limit":720,"remaining":360,"used":360}}`)
		case "/v1/skills/usage":
			if auth != "Bearer sk-user" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if r.URL.Query().Get("scope") == "user" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, `{"grand_total":{"cost":14.4,"count":10,"success_count":9,"failed_count":1,"refunded_cost":1.6},"unit":"算力"}`)
		case "/v1/skills/models":
			_, _ = io.WriteString(w, `{"models":[{"name":"seedance-2.5","display_name":"SD 2.5","type":"video","api_format":"openai","api_endpoint":"/v1/media/generate"},{"name":"gpt-5","display_name":"GPT 5","type":"chat","api_format":"openai","api_endpoint":"/v1/chat/completions"}]}`)
		case "/v1/skills/models/-/pricing":
			switch r.URL.Query().Get("model") {
			case "seedance-2.5":
				_, _ = io.WriteString(w, `{"name":"seedance-2.5","channel_groups":[{"group_id":1632,"group_name":"官方特惠","base_price":1.107,"min_price":0.459,"billing_method":"按秒","is_active":true}]}`)
			case "gpt-5":
				_, _ = io.WriteString(w, `{"name":"gpt-5","channel_groups":[{"group_id":101,"group_name":"极速","billing_method":"按token","final_input_token_price":2.5,"final_output_token_price":10.0,"is_active":true}]}`)
			default:
				http.NotFound(w, r)
			}
		case "/v1/keys":
			if auth != "Bearer sk-mgmt-admin" {
				http.Error(w, "management_key_required", http.StatusForbidden)
				return
			}
			if r.Method == http.MethodPost {
				var req map[string]any
				_ = json.NewDecoder(r.Body).Decode(&req)
				_, _ = io.WriteString(w, `{"id":99,"name":"ops-new","api_key":"sk-created-secret","status":"active","limit":100}`)
				return
			}
			_, _ = io.WriteString(w, `{"keys":[{"id":1,"name":"main-key","api_key":"sk-****1234","status":"active","limit":500,"used":50}],"total":1,"page":1,"page_size":20,"has_more":false}`)
		case "/v1/keys/99":
			if auth != "Bearer sk-mgmt-admin" {
				http.Error(w, "management_key_required", http.StatusForbidden)
				return
			}
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, `{"ok":true}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":99,"name":"ops-renamed","status":"disabled","limit":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New()
	mult := 7.2
	ch := &connector.Channel{
		SiteURL:                srv.URL + "/v1",
		RechargeMultiplier:     &mult,
		RechargeMultiplierMode: connector.RechargeMultiplierModeDivide,
	}
	sess := &connector.AuthSession{
		APIKey:      "sk-user",
		AccessToken: "sk-mgmt-admin",
	}

	if err := c.CheckAuth(context.Background(), ch, sess); err != nil {
		t.Fatalf("CheckAuth failed: %v", err)
	}

	bal, err := c.GetBalance(context.Background(), ch, sess)
	if err != nil {
		t.Fatalf("GetBalance failed: %v", err)
	}
	if bal.Balance != 20 || bal.Detail == nil || *bal.Detail.AllowanceUSD != 100 || *bal.Detail.IncludedUSD != 50 {
		t.Fatalf("unexpected balance result: %+v detail=%+v", bal, bal.Detail)
	}

	costs, err := c.GetCosts(context.Background(), ch, sess)
	if err != nil {
		t.Fatalf("GetCosts failed: %v", err)
	}
	if costs.TodayCost != 2 || !costs.PreserveTotalCost {
		t.Fatalf("unexpected costs result: %+v", costs)
	}

	plaza, err := c.GetModelPlaza(context.Background(), ch, sess)
	if err != nil {
		t.Fatalf("GetModelPlaza failed: %v", err)
	}
	if !plaza.Complete || plaza.Models != 2 || plaza.Groups != 2 {
		t.Fatalf("unexpected plaza summary: %+v", plaza)
	}
	byName := map[string]connector.ModelPlazaModel{}
	for _, it := range plaza.Items {
		byName[it.Name] = it
	}
	if byName["seedance-2.5"].BillingMode != "per_second" || byName["seedance-2.5"].PerRequestPrice != 1.107 {
		t.Fatalf("unexpected seedance pricing: %+v", byName["seedance-2.5"])
	}
	if byName["gpt-5"].BillingMode != "token" || byName["gpt-5"].InputPrice != 2.5 || byName["gpt-5"].OutputPrice != 10.0 {
		t.Fatalf("unexpected gpt-5 pricing: %+v", byName["gpt-5"])
	}

	// Keys management with sk-mgmt key.
	page, err := c.ListAPIKeys(context.Background(), ch, sess, connector.APIKeyQuery{Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 || page.Items[0].Name != "main-key" {
		t.Fatalf("unexpected list keys: %+v err=%v", page, err)
	}
	created, err := c.CreateAPIKey(context.Background(), ch, sess, connector.APIKeyCreateRequest{Name: "ops-new"})
	if err != nil || created.ID != 99 || created.Key != "sk-created-secret" {
		t.Fatalf("unexpected create key: %+v err=%v", created, err)
	}
	newName := "ops-renamed"
	updated, err := c.UpdateAPIKey(context.Background(), ch, sess, 99, connector.APIKeyUpdateRequest{Name: &newName})
	if err != nil || updated.Name != "ops-renamed" || !updated.UnlimitedQuota {
		t.Fatalf("unexpected update key: %+v err=%v", updated, err)
	}
	if err := c.DeleteAPIKey(context.Background(), ch, sess, 99); err != nil {
		t.Fatalf("DeleteAPIKey failed: %v", err)
	}

	// Without management key -> ErrUnsupported.
	if _, err := c.ListAPIKeys(context.Background(), ch, &connector.AuthSession{APIKey: "sk-user"}, connector.APIKeyQuery{}); !connector.IsUnsupportedError(err) {
		t.Fatalf("expected ErrUnsupported without management key, got %v", err)
	}
}
