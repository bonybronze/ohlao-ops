package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/global"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/gin-gonic/gin"
)

const (
	defaultGitHubRepoURL       = "https://github.com/ohlao/ohlao-ops"
	defaultGitHubLatestRelease = "https://api.github.com/repos/ohlao/ohlao-ops/releases/latest"
	legacyGitHubRepoURL        = "https://github.com/margetrp-hub/ohlao-ops"
	legacyGitHubLatestRelease  = "https://api.github.com/repos/margetrp-hub/ohlao-ops/releases/latest"
	githubTokenEnv             = "OPS_GITHUB_TOKEN"
	versionCacheTTL            = 15 * time.Minute
	versionErrorCacheTTL       = 60 * time.Second
	updaterReadyFile           = "updater-ready.json"
	updateRequestFile          = "update-request.json"
	updateStatusFile           = "update-status.json"
	selfUpdateStaleTimeout     = 15 * time.Minute
)

var (
	releaseTagRE = regexp.MustCompile(`^v(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)$`)
	selfUpdateMu sync.Mutex
)

type selfUpdateStatus struct {
	RequestID   string `json:"request_id,omitempty"`
	State       string `json:"state"`
	TargetTag   string `json:"target_tag,omitempty"`
	FromVersion string `json:"from_version,omitempty"`
	Message     string `json:"message,omitempty"`
	RequestedAt string `json:"requested_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

type selfUpdateRequest struct {
	RequestID   string `json:"request_id"`
	TargetTag   string `json:"target_tag"`
	FromVersion string `json:"from_version"`
	RequestedAt string `json:"requested_at"`
}

type selfUpdateReadyMarker struct {
	Enabled bool `json:"enabled"`
}

type selfUpdateTriggerInput struct {
	TargetTag string `json:"target_tag"`
}

type versionCacheEntry struct {
	latest     string
	releaseURL string
	errMsg     string
	cachedAt   time.Time
}

type versionFlight struct {
	done       chan struct{}
	latest     string
	releaseURL string
	err        error
}

var (
	githubLatestReleaseURL = defaultGitHubLatestRelease
	githubReleaseClient    = safeOutboundClient(2 * time.Second)
	versionCacheMu         sync.Mutex
	versionCache           = map[string]versionCacheEntry{}
	versionFlights         = map[string]*versionFlight{}
	proxyVersionClientMu   sync.Mutex
	proxyVersionClients    = map[string]*http.Client{}
	runtimeCfgSnapMu       sync.RWMutex
	runtimeCfgSnapshots    = map[string]cachedRuntimeConfigSnapshot{}
)

type cachedRuntimeConfigSnapshot struct {
	modTime        time.Time
	size           int64
	app            config.AppConfig
	mainAPIBaseURL string
}

func loadCachedRuntimeConfigSnapshot(path string) (cachedRuntimeConfigSnapshot, bool) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return cachedRuntimeConfigSnapshot{}, false
	}
	info, err := os.Stat(trimmed)
	if err != nil {
		return cachedRuntimeConfigSnapshot{}, false
	}
	runtimeCfgSnapMu.RLock()
	if snap, ok := runtimeCfgSnapshots[trimmed]; ok && snap.modTime.Equal(info.ModTime()) && snap.size == info.Size() {
		runtimeCfgSnapMu.RUnlock()
		return snap, true
	}
	runtimeCfgSnapMu.RUnlock()

	cfg, err := config.LoadFile(trimmed)
	if err != nil || cfg == nil {
		return cachedRuntimeConfigSnapshot{}, false
	}
	snap := cachedRuntimeConfigSnapshot{
		modTime:        info.ModTime(),
		size:           info.Size(),
		app:            cfg.App,
		mainAPIBaseURL: strings.TrimRight(strings.TrimSpace(cfg.Instances.Main.APIBaseURL), "/"),
	}
	runtimeCfgSnapMu.Lock()
	if len(runtimeCfgSnapshots) >= 16 {
		clear(runtimeCfgSnapshots)
	}
	runtimeCfgSnapshots[trimmed] = snap
	runtimeCfgSnapMu.Unlock()
	return snap, true
}

func resetVersionCache() {
	versionCacheMu.Lock()
	versionCache = map[string]versionCacheEntry{}
	versionFlights = map[string]*versionFlight{}
	versionCacheMu.Unlock()

	runtimeCfgSnapMu.Lock()
	runtimeCfgSnapshots = map[string]cachedRuntimeConfigSnapshot{}
	runtimeCfgSnapMu.Unlock()

	proxyVersionClientMu.Lock()
	for _, client := range proxyVersionClients {
		if tr, ok := client.Transport.(*http.Transport); ok {
			tr.CloseIdleConnections()
		}
	}
	proxyVersionClients = map[string]*http.Client{}
	proxyVersionClientMu.Unlock()
}

type versionResponse struct {
	Name            string            `json:"name"`
	Title           string            `json:"title"`
	Author          string            `json:"author"`
	Version         string            `json:"version"`
	LatestVersion   string            `json:"latest_version"`
	UpdateAvailable bool              `json:"update_available"`
	RepoURL         string            `json:"repo_url"`
	ReleaseURL      string            `json:"release_url"`
	UpdateError     string            `json:"update_error"`
	CanSelfUpdate   bool              `json:"can_self_update"`
	UpdateStatus    *selfUpdateStatus `json:"update_status,omitempty"`
}

type githubReleaseResponse struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
}

func registerVersion(api *gin.RouterGroup, d *Deps) {
	api.GET("/version", func(c *gin.Context) {
		wantForce := c.Query("force") == "1" || strings.EqualFold(c.Query("force"), "true")
		force := wantForce && canForceVersionRefresh(c, d)
		c.JSON(http.StatusOK, buildVersionResponse(c.Request.Context(), d, force))
	})
}

func canForceVersionRefresh(c *gin.Context, d *Deps) bool {
	if d == nil || d.Runtime == nil {
		return false
	}
	authSvc := d.Runtime.CurrentAuth()
	if authSvc == nil {
		return true
	}
	if tok := auth.ExtractToken(c.Request); tok != "" {
		if _, err := authSvc.Verify(tok); err == nil {
			return true
		}
	}
	return false
}

func buildVersionResponse(ctx context.Context, d *Deps, force bool) versionResponse {
	app := config.AppConfig{Title: "OPS"}
	proxyCfg := config.ProxyConfig{}
	if d != nil && d.Runtime != nil {
		if snap, ok := loadCachedRuntimeConfigSnapshot(d.Runtime.ConfigPath()); ok {
			app = snap.app
		}
		proxyCfg = d.Runtime.CurrentProxy()
	}
	repoURL, latestReleaseURL := versionSource(app)
	cacheKey := repoURL + "|" + latestReleaseURL

	resp := versionResponse{
		Name:    "ops",
		Title:   app.Title,
		Author:  global.AUTHOR,
		Version: global.VERSION,
		RepoURL: repoURL,
	}
	attachSelfUpdateMetadata(&resp, d)

	versionCacheMu.Lock()
	if !force {
		if entry, ok := versionCache[cacheKey]; ok {
			ttl := versionCacheTTL
			if entry.errMsg != "" {
				ttl = versionErrorCacheTTL
			}
			if time.Since(entry.cachedAt) < ttl {
				versionCacheMu.Unlock()
				if entry.errMsg != "" {
					resp.UpdateError = entry.errMsg
					return resp
				}
				resp.LatestVersion = entry.latest
				resp.ReleaseURL = entry.releaseURL
				resp.UpdateAvailable = isVersionNewer(entry.latest, global.VERSION)
				return resp
			}
		}
		if fl, ok := versionFlights[cacheKey]; ok {
			versionCacheMu.Unlock()
			select {
			case <-fl.done:
			case <-ctx.Done():
				resp.UpdateError = ctx.Err().Error()
				return resp
			}
			if fl.err != nil {
				resp.UpdateError = fl.err.Error()
				return resp
			}
			resp.LatestVersion = fl.latest
			resp.ReleaseURL = fl.releaseURL
			resp.UpdateAvailable = isVersionNewer(fl.latest, global.VERSION)
			return resp
		}
	}

	fl := &versionFlight{done: make(chan struct{})}
	if !force {
		versionFlights[cacheKey] = fl
	}
	baseClient := githubReleaseClient
	versionCacheMu.Unlock()

	runFetch := func(runCtx context.Context) {
		var (
			latest     string
			releaseURL string
			err        error
		)
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("version check panic: %v", r)
			}
			fl.latest = latest
			fl.releaseURL = releaseURL
			fl.err = err

			versionCacheMu.Lock()
			if !force && versionFlights[cacheKey] == fl {
				delete(versionFlights, cacheKey)
			}
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					versionCache[cacheKey] = versionCacheEntry{errMsg: err.Error(), cachedAt: time.Now()}
				}
			} else {
				versionCache[cacheKey] = versionCacheEntry{latest: latest, releaseURL: releaseURL, cachedAt: time.Now()}
			}
			versionCacheMu.Unlock()
			close(fl.done)
		}()

		client, ephemeral := versionCheckClient(proxyCfg, baseClient, force)
		if ephemeral && client != nil {
			if tr, ok := client.Transport.(*http.Transport); ok {
				defer tr.CloseIdleConnections()
			}
		}
		latest, releaseURL, err = fetchLatestGitHubRelease(runCtx, client, latestReleaseURL, repoURL)
		if err != nil && client != baseClient {
			// A stale or unavailable egress proxy must not make GitHub update checks
			// look broken when the OPS host can reach GitHub directly.
			latest, releaseURL, err = fetchLatestGitHubRelease(runCtx, baseClient, latestReleaseURL, repoURL)
		}
	}

	if !force {
		go func() {
			flightCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			runFetch(flightCtx)
		}()
		select {
		case <-fl.done:
		case <-ctx.Done():
			resp.UpdateError = ctx.Err().Error()
			return resp
		}
	} else {
		runFetch(ctx)
	}

	if fl.err != nil {
		resp.UpdateError = fl.err.Error()
		return resp
	}
	resp.LatestVersion = fl.latest
	resp.ReleaseURL = fl.releaseURL
	resp.UpdateAvailable = isVersionNewer(fl.latest, global.VERSION)
	return resp
}

func versionSource(app config.AppConfig) (string, string) {
	repoURL := strings.TrimSpace(app.RepoURL)
	if repoURL == "" || strings.EqualFold(strings.TrimRight(repoURL, "/"), legacyGitHubRepoURL) {
		repoURL = defaultGitHubRepoURL
	}
	latestReleaseURL := strings.TrimSpace(app.LatestReleaseURL)
	if latestReleaseURL == "" || strings.EqualFold(strings.TrimRight(latestReleaseURL, "/"), legacyGitHubLatestRelease) {
		latestReleaseURL = githubLatestReleaseURL
	}
	return repoURL, latestReleaseURL
}

func versionCheckClient(proxyCfg config.ProxyConfig, baseClient *http.Client, force bool) (*http.Client, bool) {
	if baseClient == nil {
		baseClient = githubReleaseClient
	}
	if !proxyCfg.VersionCheckEnabled && !force {
		return baseClient, false
	}
	proxyURL, err := proxyCfg.ActiveURL()
	if err != nil || proxyURL == "" {
		return baseClient, false
	}
	u, err := url.Parse(proxyURL)
	if err != nil {
		return baseClient, false
	}
	normalizedProxy := u.String()
	proxyVersionClientMu.Lock()
	defer proxyVersionClientMu.Unlock()
	if client, ok := proxyVersionClients[normalizedProxy]; ok {
		return client, false
	}
	timeout := baseClient.Timeout
	if timeout <= 0 {
		timeout = githubReleaseClient.Timeout
	}
	client := safeOutboundProxyClient(timeout, normalizedProxy)
	if len(proxyVersionClients) < 8 {
		proxyVersionClients[normalizedProxy] = client
		return client, false
	}
	return client, true
}

func fetchLatestGitHubRelease(ctx context.Context, client *http.Client, latestReleaseURL, repoURL string) (string, string, error) {
	if client == nil {
		client = githubReleaseClient
	}
	if _, err := outbound.ValidateOutboundURL(latestReleaseURL); err != nil {
		return "", "", fmt.Errorf("invalid latest release url: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ops")
	if token := githubToken(); token != "" && strings.EqualFold(req.URL.Hostname(), "api.github.com") {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound && githubToken() == "" {
			return "", "", fmt.Errorf("github latest release status %d; private repo needs %s", resp.StatusCode, githubTokenEnv)
		}
		return "", "", fmt.Errorf("github latest release status %d", resp.StatusCode)
	}

	var release githubReleaseResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return "", "", err
	}
	if strings.TrimSpace(release.TagName) == "" {
		return "", "", errors.New("github latest release missing tag_name")
	}
	if strings.TrimSpace(release.HTMLURL) == "" {
		release.HTMLURL = repoURL
	}
	return release.TagName, release.HTMLURL, nil
}

func githubToken() string {
	return config.OpsGitHubTokenEnv(githubTokenEnv)
}

func isVersionNewer(latest, current string) bool {
	lv, ok := parseVersion(latest)
	if !ok {
		return false
	}
	cv, ok := parseVersion(current)
	if !ok {
		return false
	}
	for i := range lv {
		if lv[i] > cv[i] {
			return true
		}
		if lv[i] < cv[i] {
			return false
		}
	}
	return false
}

func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func selfUpdateDataDir(d *Deps) string {
	if d == nil || d.Runtime == nil {
		return ""
	}
	cfgPath := strings.TrimSpace(d.Runtime.ConfigPath())
	if cfgPath == "" {
		return ""
	}
	dir := filepath.Dir(cfgPath)
	if dir == "" || dir == "." {
		return ""
	}
	return dir
}

func canSelfUpdate(d *Deps) bool {
	dir := selfUpdateDataDir(d)
	if dir == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(dir, updaterReadyFile))
	if err != nil {
		return false
	}
	var marker selfUpdateReadyMarker
	if err := json.Unmarshal(raw, &marker); err != nil {
		return false
	}
	return marker.Enabled
}

func isSelfUpdateActiveState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "queued", "pulling", "deploying":
		return true
	default:
		return false
	}
}

func readSelfUpdateStatus(d *Deps) *selfUpdateStatus {
	dir := selfUpdateDataDir(d)
	if dir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, updateStatusFile))
	if err != nil {
		return nil
	}
	var status selfUpdateStatus
	if err := json.Unmarshal(raw, &status); err != nil {
		return nil
	}
	status.State = strings.ToLower(strings.TrimSpace(status.State))
	if status.State == "" {
		return nil
	}
	if isSelfUpdateActiveState(status.State) {
		if status.TargetTag != "" && !isVersionNewer(status.TargetTag, global.VERSION) {
			status.State = "succeeded"
			if strings.TrimSpace(status.Message) == "" || strings.Contains(status.Message, "正在") || strings.Contains(status.Message, "已提交") {
				status.Message = fmt.Sprintf("已更新至 %s", status.TargetTag)
			}
			return &status
		}
		tsRaw := strings.TrimSpace(status.UpdatedAt)
		if tsRaw == "" {
			tsRaw = strings.TrimSpace(status.RequestedAt)
		}
		if ts, err := time.Parse(time.RFC3339, tsRaw); err == nil && time.Since(ts) > selfUpdateStaleTimeout {
			status.State = "failed"
			status.Message = "宿主机更新器超时未响应，请检查 ops-self-update.path 服务状态"
		}
	}
	return &status
}

func attachSelfUpdateMetadata(resp *versionResponse, d *Deps) {
	if resp == nil {
		return
	}
	resp.CanSelfUpdate = canSelfUpdate(d)
	resp.UpdateStatus = readSelfUpdateStatus(d)
}

func normalizeReleaseTag(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if !strings.HasPrefix(trimmed, "v") {
		trimmed = "v" + trimmed
	}
	if !releaseTagRE.MatchString(trimmed) {
		return "", false
	}
	return trimmed, true
}

func writeJSONAtomic(path string, v any, perm os.FileMode) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmpPath := fmt.Sprintf("%s.tmp-%d", path, time.Now().UnixNano())
	if err := os.WriteFile(tmpPath, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func triggerSelfUpdate(c *gin.Context, d *Deps) {
	if !canSelfUpdate(d) {
		fail(c, http.StatusBadRequest, errors.New("当前实例未启用宿主机一键更新守护（ops-self-update.path），请使用升级命令或先执行 install-host-updater.sh"))
		return
	}
	dir := selfUpdateDataDir(d)
	if dir == "" {
		fail(c, http.StatusBadRequest, errors.New("未解析到数据目录，无法提交一键更新请求"))
		return
	}

	var in selfUpdateTriggerInput
	if c.Request != nil && c.Request.Body != nil {
		if err := c.ShouldBindJSON(&in); err != nil && !errors.Is(err, io.EOF) {
			fail(c, http.StatusBadRequest, err)
			return
		}
	}

	selfUpdateMu.Lock()
	defer selfUpdateMu.Unlock()

	if existing := readSelfUpdateStatus(d); existing != nil && isSelfUpdateActiveState(existing.State) {
		fail(c, http.StatusConflict, fmt.Errorf("已有更新任务正在执行（%s，状态：%s）", existing.TargetTag, existing.State))
		return
	}

	ver := buildVersionResponse(c.Request.Context(), d, true)
	if strings.TrimSpace(ver.UpdateError) != "" {
		fail(c, http.StatusBadGateway, fmt.Errorf("检测最新版本失败：%s", ver.UpdateError))
		return
	}
	latestTag, ok := normalizeReleaseTag(ver.LatestVersion)
	if !ok {
		fail(c, http.StatusBadGateway, fmt.Errorf("最新版本号格式不受支持：%q", ver.LatestVersion))
		return
	}
	targetTag := latestTag
	if strings.TrimSpace(in.TargetTag) != "" {
		normalized, valid := normalizeReleaseTag(in.TargetTag)
		if !valid {
			fail(c, http.StatusBadRequest, fmt.Errorf("目标版本格式不合法：%q", in.TargetTag))
			return
		}
		if normalized != latestTag {
			fail(c, http.StatusBadRequest, fmt.Errorf("仅允许更新至官方最新版本 %s（收到 %s）", latestTag, normalized))
			return
		}
		targetTag = normalized
	}
	if !isVersionNewer(targetTag, global.VERSION) {
		fail(c, http.StatusConflict, fmt.Errorf("当前版本 v%s 已是最新（目标 %s）", strings.TrimPrefix(global.VERSION, "v"), targetTag))
		return
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	reqID := fmt.Sprintf("upd-%d", time.Now().UnixNano())
	status := selfUpdateStatus{
		RequestID:   reqID,
		State:       "queued",
		TargetTag:   targetTag,
		FromVersion: global.VERSION,
		Message:     fmt.Sprintf("已提交更新至 %s，正在唤醒宿主机更新器…", targetTag),
		RequestedAt: nowStr,
		UpdatedAt:   nowStr,
	}
	reqPayload := selfUpdateRequest{
		RequestID:   reqID,
		TargetTag:   targetTag,
		FromVersion: global.VERSION,
		RequestedAt: nowStr,
	}

	if err := writeJSONAtomic(filepath.Join(dir, updateStatusFile), status, 0o644); err != nil {
		fail(c, http.StatusInternalServerError, fmt.Errorf("写入更新状态失败：%w", err))
		return
	}
	if err := writeJSONAtomic(filepath.Join(dir, updateRequestFile), reqPayload, 0o644); err != nil {
		fail(c, http.StatusInternalServerError, fmt.Errorf("写入更新请求失败：%w", err))
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"data": status})
}
