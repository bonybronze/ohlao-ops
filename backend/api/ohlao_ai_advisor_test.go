package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

type fakeAIAdvisorWriter struct {
	priorityCalls []int64
}

func (f *fakeAIAdvisorWriter) Mode() string { return "fake" }
func (f *fakeAIAdvisorWriter) SetAccountSchedulable(ctx context.Context, accountID int64, schedulable bool, reason string) (*sub2api.AccountSchedulableResult, error) {
	return &sub2api.AccountSchedulableResult{ID: accountID, Schedulable: schedulable}, nil
}
func (f *fakeAIAdvisorWriter) SetAccountActive(ctx context.Context, accountID int64, active bool, reason string) (*sub2api.AccountActiveResult, error) {
	return &sub2api.AccountActiveResult{ID: accountID, Active: active}, nil
}
func (f *fakeAIAdvisorWriter) SetAccountPriority(ctx context.Context, accountID int64, priority int64, reason string) (*sub2api.AccountPriorityResult, error) {
	f.priorityCalls = append(f.priorityCalls, accountID*1000+priority)
	return &sub2api.AccountPriorityResult{ID: accountID, Priority: priority}, nil
}
func (f *fakeAIAdvisorWriter) SetAccountTempPause(ctx context.Context, accountID int64, until time.Time, reason string) error {
	return nil
}
func (f *fakeAIAdvisorWriter) ClearAccountAutoPause(ctx context.Context, accountID int64, reasonPrefix string) (bool, error) {
	return true, nil
}
func (f *fakeAIAdvisorWriter) SetGroupRate(ctx context.Context, groupName string, rateMultiplier float64) (*sub2api.GroupRateResult, error) {
	return &sub2api.GroupRateResult{GroupName: groupName, RateMultiplier: rateMultiplier}, nil
}
func (f *fakeAIAdvisorWriter) RemoveAccountFromGroup(ctx context.Context, accountID, groupID int64, reason string, outboxPayload map[string]any) (bool, int, error) {
	return true, 0, nil
}
func (f *fakeAIAdvisorWriter) RestoreAccountToGroup(ctx context.Context, accountID, groupID int64, priority int, reason string, outboxPayload map[string]any) (bool, error) {
	return true, nil
}
func (f *fakeAIAdvisorWriter) ClearLegacyRateGuardPause(ctx context.Context, accountID int64, reasonPrefixes []string, invertedGroupIDs []int64, outboxPayload map[string]any) (bool, error) {
	return true, nil
}
func (f *fakeAIAdvisorWriter) UpsertSchedulerSettings(ctx context.Context, settings map[string]string, outboxPayload map[string]any) error {
	return nil
}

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
	defer SetAllowPrivateOutboundForTest(true)()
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

func TestAIAdvisorInputRankPrioritizesActiveErrorsAndRuleChanges(t *testing.T) {
	slow := int64(12000)
	errItem := aiAdvisorAccountInput{ID: 1, Errors1h: 2, Requests1h: 10, Priority: 100, RulePriority: 100, RuleAvailable: true, HealthState: "healthy"}
	slowItem := aiAdvisorAccountInput{ID: 2, TTFTP90Ms: &slow, Requests1h: 10, Priority: 100, RulePriority: 100, RuleAvailable: true, HealthState: "healthy"}
	ruleItem := aiAdvisorAccountInput{ID: 3, Requests1h: 10, Priority: 100, RulePriority: 20, RuleAvailable: true, HealthState: "healthy"}
	activeItem := aiAdvisorAccountInput{ID: 4, Requests1h: 10, Priority: 100, RulePriority: 100, RuleAvailable: true, HealthState: "healthy"}
	idleItem := aiAdvisorAccountInput{ID: 5, Requests1h: 0, Priority: 100, RulePriority: 100, RuleAvailable: true, HealthState: "healthy"}

	if aiAdvisorInputRank(errItem) != 0 || aiAdvisorInputRank(slowItem) != 0 {
		t.Fatalf("active error/slow items must rank 0")
	}
	if aiAdvisorInputRank(ruleItem) != 1 {
		t.Fatalf("rule change item rank = %d, want 1", aiAdvisorInputRank(ruleItem))
	}
	if aiAdvisorInputRank(activeItem) != 2 || aiAdvisorInputRank(idleItem) != 3 {
		t.Fatalf("active/idle ranks = (%d, %d), want (2, 3)", aiAdvisorInputRank(activeItem), aiAdvisorInputRank(idleItem))
	}
}

func TestAIAdvisorEffectiveAuthorityAndGuardedAutoApply(t *testing.T) {
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	db := openTestDB(t)
	now := time.Now()
	if err := db.Create(&storage.AIAdvisorConfig{
		ID:                  1,
		Authority:           "guarded_auto",
		ConfidenceThreshold: 0.75,
	}).Error; err != nil {
		t.Fatalf("seed advisor cfg: %v", err)
	}
	view, err := buildAIAdvisorConfigView(context.Background(), &Deps{DB: db})
	if err != nil {
		t.Fatalf("buildAIAdvisorConfigView: %v", err)
	}
	if view.EffectiveAuthority != "guarded_auto" || !view.AutomaticActionsEnabled {
		t.Fatalf("expected guarded_auto active, got effective=%q auto=%v", view.EffectiveAuthority, view.AutomaticActionsEnabled)
	}

	pGood := int64(40)
	pBigJump := int64(500)
	pDegraded := int64(60)
	ruleStates := map[int64]storage.AdaptiveDispatchState{
		1: {
			AccountID: 1, AccountName: "ACC-1", State: "healthy", RecommendedState: "healthy",
			BaselinePriority: 100, HasBaselinePriority: true, PlannedPriority: 80, PlannedAvailable: true,
		},
		2: {
			AccountID: 2, AccountName: "ACC-2", State: "healthy", RecommendedState: "healthy",
			BaselinePriority: 100, HasBaselinePriority: true, PlannedPriority: 100, PlannedAvailable: true,
		},
		3: {
			AccountID: 3, AccountName: "ACC-3", State: "degraded", RecommendedState: "degraded",
			BaselinePriority: 100, HasBaselinePriority: true, PlannedPriority: 600, PlannedAvailable: true,
		},
	}
	store := storage.NewAdaptiveDispatchStates(db)
	for _, st := range ruleStates {
		row := st
		_ = store.Save(context.Background(), &row)
	}
	accountByID := map[int64]ohlaoSchedulerAccount{
		1: {ID: 1, Name: "ACC-1", Status: "active", Schedulable: true, Priority: 100, Groups: []string{"g1"}},
		2: {ID: 2, Name: "ACC-2", Status: "active", Schedulable: true, Priority: 100, Groups: []string{"g1"}},
		3: {ID: 3, Name: "ACC-3", Status: "active", Schedulable: true, Priority: 100, Groups: []string{"g1"}},
	}
	eval := &aiAdvisorEvaluationResult{
		Recommendations: []aiAdvisorRecommendation{
			{AccountID: 1, Action: "prioritize", TargetPriority: &pGood, Eligible: true, Reason: "high margin"},
			{AccountID: 2, Action: "deprioritize", TargetPriority: &pBigJump, Eligible: true, Reason: "excessive jump"},
			{AccountID: 3, Action: "prioritize", TargetPriority: &pDegraded, Eligible: true, Reason: "degraded should block"},
		},
	}
	writer := &fakeAIAdvisorWriter{}
	applied := applyGuardedAutoAIRecommendations(context.Background(), db, writer, eval, ruleStates, accountByID, now)
	if applied != 1 || len(writer.priorityCalls) != 1 || writer.priorityCalls[0] != 1*1000+40 {
		t.Fatalf("guarded_auto applied = %d calls = %v, want 1 call [1040]", applied, writer.priorityCalls)
	}
	var updated storage.AdaptiveDispatchState
	if err := db.Where("account_id = ?", 1).First(&updated).Error; err != nil {
		t.Fatalf("reload state: %v", err)
	}
	if updated.BaselinePriority != 100 || !updated.PriorityApplied || updated.AutoPriority != 40 || updated.LastAction != "ai_auto_apply" {
		t.Fatalf("unexpected updated state (baseline must stay 100): %+v", updated)
	}
}
