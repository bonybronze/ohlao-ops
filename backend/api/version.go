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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/global"
	"github.com/gin-gonic/gin"
)

const (
	defaultGitHubRepoURL       = "https://github.com/margetrp-hub/ohlao-ops"
	defaultGitHubLatestRelease = "https://api.github.com/repos/margetrp-hub/ohlao-ops/releases/latest"
	githubTokenEnv             = "OPS_GITHUB_TOKEN"
	versionCacheTTL            = 15 * time.Minute
	versionErrorCacheTTL       = 60 * time.Second
)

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
	githubReleaseClient    = sharedOutboundClient(2 * time.Second)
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
	Name            string `json:"name"`
	Title           string `json:"title"`
	Author          string `json:"author"`
	Version         string `json:"version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	RepoURL         string `json:"repo_url"`
	ReleaseURL      string `json:"release_url"`
	UpdateError     string `json:"update_error"`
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
	if repoURL == "" {
		repoURL = defaultGitHubRepoURL
	}
	latestReleaseURL := strings.TrimSpace(app.LatestReleaseURL)
	if latestReleaseURL == "" {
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
	transport := getSharedOutboundTransport().Clone()
	transport.Proxy = http.ProxyURL(u)
	timeout := baseClient.Timeout
	if timeout <= 0 {
		timeout = githubReleaseClient.Timeout
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ops")
	if token := githubToken(); token != "" {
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
	for _, envName := range []string{githubTokenEnv, "GITHUB_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(envName)); token != "" {
			return token
		}
	}
	return ""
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
