package api

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestAIAdvisorConfigDoesNotExposeAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	r := gin.New()
	registerOHLao(r.Group("/api"), &Deps{DB: db, Cipher: cipher})

	secret := "sk-test-do-not-leak"
	body := `{"enabled":false,"base_url":"https://api.example.com/v1","model":"test-model","api_key":"` + secret + `","authority":"advisory","interval_minutes":5,"timeout_seconds":30,"max_output_tokens":800,"daily_token_budget":500000,"confidence_threshold":0.75}`
	req := httptest.NewRequest(http.MethodPut, "/api/ohlao/scheduler/ai-advisor", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("save response leaked API key: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"api_key_configured":true`) {
		t.Fatalf("save response did not report configured key: %s", rec.Body.String())
	}

	var saved storage.AIAdvisorConfig
	if err := db.First(&saved, 1).Error; err != nil {
		t.Fatalf("load config: %v", err)
	}
	plain, err := cipher.Decrypt(saved.APIKeyCipher)
	if err != nil {
		t.Fatalf("decrypt saved key: %v", err)
	}
	if plain != secret {
		t.Fatalf("saved key = %q, want original secret", plain)
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/scheduler/ai-advisor", nil)
	getRec := httptest.NewRecorder()
	r.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), secret) || strings.Contains(getRec.Body.String(), saved.APIKeyCipher) {
		t.Fatalf("get response leaked key material: %s", getRec.Body.String())
	}
}

func TestAIAdvisorConnectionTestUsesDraftKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	providerKey := "draft-key-" + hex.EncodeToString([]byte("secret"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+providerKey {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"test-model","choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer server.Close()

	db := openTestDB(t)
	cipher, err := crypto.NewCipher("test-secret")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	r := gin.New()
	registerOHLao(r.Group("/api"), &Deps{DB: db, Cipher: cipher})
	body := `{"base_url":"` + server.URL + `","model":"test-model","api_key":"` + providerKey + `","timeout_seconds":5}`
	req := httptest.NewRequest(http.MethodPost, "/api/ohlao/scheduler/ai-advisor/test", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("test status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), providerKey) {
		t.Fatalf("test response leaked API key: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("unexpected test response: %s", rec.Body.String())
	}
}

func TestParseAIAdvisorEvaluationEnforcesReviewBoundaries(t *testing.T) {
	manualDisabled := false
	accounts := map[int64]ohlaoSchedulerAccount{
		1: {ID: 1, Name: "active", Status: "active", Schedulable: true, Priority: 100},
		2: {ID: 2, Name: "manual-disabled", Status: "active", Schedulable: manualDisabled},
	}
	result, err := parseAIAdvisorEvaluation(`{"summary":"check","confidence":0.9,"recommendations":[{"account_id":1,"action":"prioritize","target_priority":20,"confidence":0.9,"reason":"healthy"},{"account_id":2,"action":"recover_candidate","confidence":0.99,"reason":"do not restore"},{"account_id":99,"action":"prioritize","confidence":1,"reason":"unknown"}]}`, accounts, 0.75)
	if err != nil {
		t.Fatalf("parse result: %v", err)
	}
	if len(result.Recommendations) != 2 {
		t.Fatalf("recommendation count = %d, want 2", len(result.Recommendations))
	}
	if !result.Recommendations[0].Eligible {
		t.Fatal("active priority recommendation should be eligible")
	}
	if result.Recommendations[1].Eligible || !result.Recommendations[1].RequiresApproval {
		t.Fatalf("manual-disabled recovery recommendation was not protected: %#v", result.Recommendations[1])
	}
}

func TestParseAIAdvisorEvaluationRejectsReversedPriorityDirection(t *testing.T) {
	accounts := map[int64]ohlaoSchedulerAccount{
		1: {ID: 1, Name: "bad-deprioritize", Status: "active", Schedulable: true, Priority: 100},
		2: {ID: 2, Name: "bad-prioritize", Status: "active", Schedulable: true, Priority: 100},
		3: {ID: 3, Name: "good-deprioritize", Status: "active", Schedulable: true, Priority: 100},
		4: {ID: 4, Name: "good-prioritize", Status: "active", Schedulable: true, Priority: 100},
	}
	result, err := parseAIAdvisorEvaluation(`{"summary":"check","confidence":0.9,"recommendations":[{"account_id":1,"action":"deprioritize","target_priority":0,"confidence":0.99,"reason":"wrong direction"},{"account_id":2,"action":"prioritize","target_priority":200,"confidence":0.99,"reason":"wrong direction"},{"account_id":3,"action":"deprioritize","target_priority":200,"confidence":0.99,"reason":"correct direction"},{"account_id":4,"action":"prioritize","target_priority":20,"confidence":0.99,"reason":"correct direction"}]}`, accounts, 0.75)
	if err != nil {
		t.Fatalf("parse result: %v", err)
	}
	if len(result.Recommendations) != 4 {
		t.Fatalf("recommendation count = %d, want 4", len(result.Recommendations))
	}
	if result.Recommendations[0].Eligible || result.Recommendations[1].Eligible {
		t.Fatalf("reversed priority recommendations must be ineligible: %#v", result.Recommendations[:2])
	}
	if !result.Recommendations[2].Eligible || !result.Recommendations[3].Eligible {
		t.Fatalf("correct priority recommendations should be eligible: %#v", result.Recommendations[2:])
	}
}

func TestAIAdvisorResultJSONRemainsStructured(t *testing.T) {
	result := &aiAdvisorEvaluationResult{Summary: "ok", Recommendations: []aiAdvisorRecommendation{}}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if strings.Contains(string(raw), "API key") {
		t.Fatalf("unexpected secret-like field in result: %s", raw)
	}
}
