package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/global"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/gin-gonic/gin"
)

func TestIsVersionNewer(t *testing.T) {
	tests := []struct {
		latest  string
		current string
		want    bool
	}{
		{latest: "0.2.1", current: "0.2.0", want: true},
		{latest: "v0.2.1", current: "0.2.0", want: true},
		{latest: "0.2.0", current: "v0.2.0", want: false},
		{latest: "0.1.9", current: "0.2.0", want: false},
	}
	for _, tt := range tests {
		if got := isVersionNewer(tt.latest, tt.current); got != tt.want {
			t.Fatalf("isVersionNewer(%q, %q) = %v, want %v", tt.latest, tt.current, got, tt.want)
		}
	}
}

func TestVersionEndpointReportsUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)

	withGitHubReleaseServer(t, http.StatusOK, `{"tag_name":"v999.0.0","html_url":"https://github.com/Regert888/ohlao-ops/releases/tag/v999.0.0"}`)
	resp := requestVersion(t)

	if !resp.UpdateAvailable {
		t.Fatalf("update_available = false, want true")
	}
	if resp.LatestVersion != "v999.0.0" {
		t.Fatalf("latest_version = %q, want v999.0.0", resp.LatestVersion)
	}
	if resp.ReleaseURL == "" {
		t.Fatalf("release_url is empty")
	}
}

func TestVersionEndpointReportsNoUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)

	withGitHubReleaseServer(t, http.StatusOK, `{"tag_name":"`+global.VERSION+`","html_url":"https://github.com/Regert888/ohlao-ops/releases/tag/v`+global.VERSION+`"}`)
	resp := requestVersion(t)

	if resp.UpdateAvailable {
		t.Fatalf("update_available = true, want false")
	}
	if resp.LatestVersion != global.VERSION {
		t.Fatalf("latest_version = %q, want %s", resp.LatestVersion, global.VERSION)
	}
}

func TestVersionEndpointKeepsResponseOnGitHubError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	withGitHubReleaseServer(t, http.StatusInternalServerError, `{"message":"error"}`)
	resp := requestVersion(t)

	if resp.UpdateAvailable {
		t.Fatalf("update_available = true, want false")
	}
	if strings.TrimSpace(resp.UpdateError) == "" {
		t.Fatalf("update_error is empty")
	}
	if resp.Version != global.VERSION {
		t.Fatalf("version = %q, want %s", resp.Version, global.VERSION)
	}
}

func TestVersionEndpointExplainsPrivateRepoToken(t *testing.T) {
	gin.SetMode(gin.TestMode)

	withGitHubReleaseServer(t, http.StatusNotFound, `{"message":"not found"}`)
	resp := requestVersion(t)

	if !strings.Contains(resp.UpdateError, githubTokenEnv) {
		t.Fatalf("update_error = %q, want token hint", resp.UpdateError)
	}
}

func withGitHubReleaseServer(t *testing.T, status int, body string) {
	t.Helper()
	t.Cleanup(SetAllowPrivateOutboundForTest(true))
	resetVersionCache()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	oldURL := githubLatestReleaseURL
	oldClient := githubReleaseClient
	githubLatestReleaseURL = srv.URL
	githubReleaseClient = srv.Client()
	t.Cleanup(func() {
		githubLatestReleaseURL = oldURL
		githubReleaseClient = oldClient
	})
}

func requestVersion(t *testing.T) versionResponse {
	t.Helper()
	r := gin.New()
	registerVersion(r.Group("/api"), &Deps{})

	req := httptest.NewRequest(http.MethodGet, "/api/version", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp versionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp
}

func TestVersionEndpointCachesAndProtectsForce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(SetAllowPrivateOutboundForTest(true))
	resetVersionCache()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v999.0.` + string(rune('0'+n)) + `","html_url":"https://github.com/ohlao/ohlao-ops/releases"}`))
	}))
	t.Cleanup(srv.Close)

	oldURL := githubLatestReleaseURL
	oldClient := githubReleaseClient
	githubLatestReleaseURL = srv.URL
	githubReleaseClient = srv.Client()
	t.Cleanup(func() {
		githubLatestReleaseURL = oldURL
		githubReleaseClient = oldClient
		resetVersionCache()
	})

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Username: "admin", Password: "secret", SessionTTLHours: 1}}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.New("admin", "secret", "unit-secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mgr := runtimeconfig.New(cfgPath, "unit-secret", nil, nil, nil, nil, authSvc, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil)

	r := gin.New()
	registerVersion(r.Group("/api"), &Deps{Runtime: mgr})

	// 1. Initial call warms cache.
	rec1 := httptest.NewRecorder()
	r.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if rec1.Code != http.StatusOK || hits.Load() != 1 {
		t.Fatalf("first call code=%d hits=%d", rec1.Code, hits.Load())
	}

	// 2. Anonymous ?force=1 must still hit cache.
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/version?force=1", nil))
	if rec2.Code != http.StatusOK || hits.Load() != 1 {
		t.Fatalf("anonymous force bypassed cache: hits=%d", hits.Load())
	}

	// 3. Authenticated admin ?force=1 bypasses cache.
	tok, _, err := authSvc.Login("admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	req3 := httptest.NewRequest(http.MethodGet, "/api/version?force=1", nil)
	req3.Header.Set("Authorization", "Bearer "+tok)
	rec3 := httptest.NewRecorder()
	r.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || hits.Load() != 2 {
		t.Fatalf("authenticated force did not refresh: code=%d hits=%d", rec3.Code, hits.Load())
	}
}

func TestVersionEndpointSingleflightCoalescesConcurrentRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(SetAllowPrivateOutboundForTest(true))
	resetVersionCache()

	var hits atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(entered)
		}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v999.1.0","html_url":"https://github.com/ohlao/ohlao-ops/releases/tag/v999.1.0"}`))
	}))
	t.Cleanup(srv.Close)

	oldURL := githubLatestReleaseURL
	oldClient := githubReleaseClient
	githubLatestReleaseURL = srv.URL
	githubReleaseClient = srv.Client()
	t.Cleanup(func() {
		githubLatestReleaseURL = oldURL
		githubReleaseClient = oldClient
		resetVersionCache()
	})

	r := gin.New()
	registerVersion(r.Group("/api"), &Deps{})

	const callers = 6
	var wg sync.WaitGroup
	results := make([]versionResponse, callers)
	codes := make([]int, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
			codes[idx] = rec.Code
			_ = json.Unmarshal(rec.Body.Bytes(), &results[idx])
		}(i)
	}

	<-entered
	// Give other callers a brief moment to join the in-flight request.
	time.Sleep(30 * time.Millisecond)
	close(release)
	wg.Wait()

	if got := hits.Load(); got != 1 {
		t.Fatalf("upstream hits = %d, want 1 via singleflight", got)
	}
	for i := 0; i < callers; i++ {
		if codes[i] != http.StatusOK || results[i].LatestVersion != "v999.1.0" {
			t.Fatalf("caller %d got code=%d resp=%+v", i, codes[i], results[i])
		}
	}
}

func TestVersionEndpointSingleflightLeaderCancelDoesNotPoisonWaitersOrCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(SetAllowPrivateOutboundForTest(true))
	resetVersionCache()

	var hits atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(entered)
		}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v999.2.0","html_url":"https://github.com/ohlao/ohlao-ops/releases/tag/v999.2.0"}`))
	}))
	t.Cleanup(srv.Close)

	oldURL := githubLatestReleaseURL
	oldClient := githubReleaseClient
	githubLatestReleaseURL = srv.URL
	githubReleaseClient = srv.Client()
	t.Cleanup(func() {
		githubLatestReleaseURL = oldURL
		githubReleaseClient = oldClient
		resetVersionCache()
	})

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderDone := make(chan versionResponse, 1)
	go func() {
		leaderDone <- buildVersionResponse(leaderCtx, &Deps{}, false)
	}()

	<-entered

	waiterDone := make(chan versionResponse, 1)
	go func() {
		waiterDone <- buildVersionResponse(context.Background(), &Deps{}, false)
	}()

	time.Sleep(30 * time.Millisecond)
	cancelLeader()
	leaderResp := <-leaderDone
	if leaderResp.UpdateError == "" {
		t.Fatalf("expected canceled leader error, got %+v", leaderResp)
	}

	close(release)
	waiterResp := <-waiterDone
	if waiterResp.UpdateError != "" || waiterResp.LatestVersion != "v999.2.0" {
		t.Fatalf("waiter was poisoned by canceled leader: %+v", waiterResp)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1", hits.Load())
	}

	cachedResp := buildVersionResponse(context.Background(), &Deps{}, false)
	if cachedResp.UpdateError != "" || cachedResp.LatestVersion != "v999.2.0" {
		t.Fatalf("cached response poisoned: %+v", cachedResp)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected cache hit with hits=1, got %d", hits.Load())
	}
}

func TestVersionConfigSnapshotReloadsOnFileModification(t *testing.T) {
	resetVersionCache()
	t.Cleanup(resetVersionCache)

	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	cfg1 := &config.Config{
		App: config.AppConfig{Title: "OPS-A"},
	}
	cfg1.Instances.Main.APIBaseURL = "https://main-a.example.com/"
	if err := config.Save(cfgPath, cfg1); err != nil {
		t.Fatal(err)
	}
	snap1, ok := loadCachedRuntimeConfigSnapshot(cfgPath)
	if !ok || snap1.app.Title != "OPS-A" || snap1.mainAPIBaseURL != "https://main-a.example.com" {
		t.Fatalf("unexpected snap1: ok=%v snap=%+v", ok, snap1)
	}
	// Second read hits stat-validated cache.
	snap1Cached, ok := loadCachedRuntimeConfigSnapshot(cfgPath)
	if !ok || snap1Cached.app.Title != "OPS-A" {
		t.Fatalf("unexpected cached snap: %+v", snap1Cached)
	}

	// Updating file size/mtime refreshes snapshot immediately.
	cfg2 := &config.Config{
		App: config.AppConfig{Title: "OPS-UPDATED-TITLE"},
	}
	cfg2.Instances.Main.APIBaseURL = "https://main-updated.example.com/"
	if err := config.Save(cfgPath, cfg2); err != nil {
		t.Fatal(err)
	}
	snap2, ok := loadCachedRuntimeConfigSnapshot(cfgPath)
	if !ok || snap2.app.Title != "OPS-UPDATED-TITLE" || snap2.mainAPIBaseURL != "https://main-updated.example.com" {
		t.Fatalf("expected updated snapshot after config save, got %+v", snap2)
	}
}

func TestSelfUpdateEndpointValidationAndRequestGeneration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withGitHubReleaseServer(t, http.StatusOK, `{"tag_name":"v999.0.0","html_url":"https://github.com/ohlao/ohlao-ops/releases/tag/v999.0.0"}`)

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := config.Save(cfgPath, &config.Config{App: config.AppConfig{Title: "OPS"}}); err != nil {
		t.Fatal(err)
	}
	rt := runtimeconfig.New(cfgPath, "", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil)
	deps := &Deps{Runtime: rt}

	r := gin.New()
	apiGroup := r.Group("/api")
	registerVersion(apiGroup, deps)
	registerSettings(apiGroup, deps)

	// Without updater-ready.json, can_self_update is false and POST /settings/self-update returns 400.
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	var v1 versionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &v1); err != nil {
		t.Fatal(err)
	}
	if v1.CanSelfUpdate {
		t.Fatalf("expected can_self_update=false without updater-ready.json")
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/settings/self-update", bytes.NewBufferString(`{"target_tag":"v999.0.0"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST without updater-ready status = %d, want 400", rec.Code)
	}

	// Enable host updater marker.
	if err := os.WriteFile(filepath.Join(dir, updaterReadyFile), []byte(`{"enabled":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Arbitrary unverified tag must be rejected.
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/settings/self-update", bytes.NewBufferString(`{"target_tag":"v998.0.0"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST arbitrary tag status = %d, want 400", rec.Code)
	}

	// Valid latest tag queues update-request.json & update-status.json.
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/settings/self-update", bytes.NewBufferString(`{"target_tag":"v999.0.0"}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST valid self-update status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rawReq, err := os.ReadFile(filepath.Join(dir, updateRequestFile))
	if err != nil {
		t.Fatalf("expected update-request.json written: %v", err)
	}
	var reqFile selfUpdateRequest
	if err := json.Unmarshal(rawReq, &reqFile); err != nil || reqFile.TargetTag != "v999.0.0" {
		t.Fatalf("unexpected update-request.json: %s err=%v", string(rawReq), err)
	}

	// Duplicate trigger while queued must return 409 Conflict.
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/settings/self-update", bytes.NewBufferString(`{"target_tag":"v999.0.0"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate POST status = %d, want 409", rec.Code)
	}

	// GET /api/version exposes can_self_update=true and update_status.state="queued".
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	var v2 versionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &v2); err != nil {
		t.Fatal(err)
	}
	if !v2.CanSelfUpdate || v2.UpdateStatus == nil || v2.UpdateStatus.State != "queued" || v2.UpdateStatus.TargetTag != "v999.0.0" {
		t.Fatalf("unexpected /api/version self-update metadata: %+v", v2)
	}
}

func TestCalVerComparisonAndLegacyOrgAutoHeal(t *testing.T) {
	if !isVersionNewer("v26.1229.1", "2.7.11") {
		t.Fatalf("expected CalVer v26.1229.1 to be newer than legacy SemVer 2.7.11")
	}
	if !isVersionNewer("v26.1229.1", "26.12.1") {
		t.Fatalf("expected CalVer v26.1229.1 to be newer than 26.12.1")
	}
	if !isVersionNewer("v26.1229.2", "26.1229.1") {
		t.Fatalf("expected v26.1229.2 to be newer than 26.1229.1")
	}
	if isVersionNewer("v26.1229.1", "26.1229.1") {
		t.Fatalf("expected equal CalVer versions not to report update available")
	}
	if tag, ok := normalizeReleaseTag("26.1229.1"); !ok || tag != "v26.1229.1" {
		t.Fatalf("normalizeReleaseTag(26.1229.1) = (%q, %v), want (v26.1229.1, true)", tag, ok)
	}
	// Cross-year YY.MDD.N (strict SemVer 2.0.0 without leading month zero)
	if !isVersionNewer("v27.101.1", "26.1229.2") {
		t.Fatalf("expected cross-year v27.101.1 to be newer than 26.1229.2")
	}
	if !isVersionNewer("v27.1001.1", "27.930.1") {
		t.Fatalf("expected v27.1001.1 to be newer than 27.930.1")
	}
	if !isVersionNewer("v27.101.2", "27.101.1") {
		t.Fatalf("expected v27.101.2 to be newer than 27.101.1")
	}
	if tag, ok := normalizeReleaseTag("27.101.1"); !ok || tag != "v27.101.1" {
		t.Fatalf("normalizeReleaseTag(27.101.1) = (%q, %v), want (v27.101.1, true)", tag, ok)
	}
	if tag, ok := normalizeReleaseTag("27.0101.1"); ok {
		t.Fatalf("normalizeReleaseTag(27.0101.1) = (%q, true), want rejected leading zero", tag)
	}

	repo, latest := versionSource(config.AppConfig{
		RepoURL:          "https://github.com/margetrp-hub/ohlao-ops/",
		LatestReleaseURL: "https://api.github.com/repos/margetrp-hub/ohlao-ops/releases/latest",
	})
	if repo != defaultGitHubRepoURL || latest != defaultGitHubLatestRelease {
		t.Fatalf("expected legacy margetrp-hub URLs to auto-heal to ohlao org, got repo=%q latest=%q", repo, latest)
	}
}
