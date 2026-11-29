package api

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/gin-gonic/gin"
)

const (
	sub2APIAdminKeySetting = "admin_api_key"
	sub2APIBaseURLSetting  = "api_base_url"
)

type ohlaoSchedulerGroupHealthAccount struct {
	ID          int64
	Name        string
	Platform    string
	Schedulable bool
	Priority    int64
	Credentials string
}

type ohlaoSchedulerGroupAccountCheckResult struct {
	GroupID     int64     `json:"group_id"`
	GroupName   string    `json:"group_name"`
	AccountID   int64     `json:"account_id"`
	AccountName string    `json:"account_name"`
	Platform    string    `json:"platform"`
	Schedulable bool      `json:"schedulable"`
	ModelID     string    `json:"model_id,omitempty"`
	Status      string    `json:"status"`
	OK          bool      `json:"ok"`
	LatencyMS   int64     `json:"latency_ms"`
	Error       string    `json:"error,omitempty"`
	CheckedAt   time.Time `json:"checked_at"`
}

type ohlaoSchedulerGroupAccountCheckSummary struct {
	GroupID   int64     `json:"group_id"`
	GroupName string    `json:"group_name"`
	ModelID   string    `json:"model_id,omitempty"`
	Total     int       `json:"total"`
	Healthy   int       `json:"healthy"`
	Failed    int       `json:"failed"`
	CheckedAt time.Time `json:"checked_at"`
}

type sub2APIAccountTestEvent struct {
	Type    string `json:"type"`
	Model   string `json:"model"`
	Error   string `json:"error"`
	Success bool   `json:"success"`
}

func ohlaoCheckSchedulerGroupAccounts(c *gin.Context, d *Deps) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid group id"))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Minute)
	defer cancel()
	db, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	group, accounts, err := loadOHLaoSchedulerGroupHealthTargets(ctx, db, groupID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, errors.New("active group not found"))
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}
	configPath := ""
	if d != nil && d.Runtime != nil {
		configPath = d.Runtime.ConfigPath()
	}
	baseURL, adminKey, err := loadSub2APIAdminTestConfig(ctx, db, configPath)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}

	obs := setupSSE(c)
	total := len(accounts)
	if total == 0 {
		now := time.Now()
		obs.Emit(progress.Event{
			Stage:   progress.StageDone,
			Message: "检查完成：该分组没有 active 账号",
			Data: ohlaoSchedulerGroupAccountCheckSummary{
				GroupID: group.ID, GroupName: group.Name, ModelID: group.DefaultMappedModel, CheckedAt: now,
			},
			Time: now,
		})
		return
	}

	client := &http.Client{Timeout: 75 * time.Second}
	type job struct {
		index   int
		account ohlaoSchedulerGroupHealthAccount
	}
	jobs := make(chan job, total)
	workerCount := min(total, 4)
	var workers sync.WaitGroup
	var countsMu sync.Mutex
	healthy, failed := 0, 0

	for range workerCount {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for item := range jobs {
				modelID := resolveSub2APIProbeModel(ctx, db, item.account, group.DefaultMappedModel)
				acctGroup := group
				acctGroup.DefaultMappedModel = modelID

				checking := ohlaoSchedulerGroupAccountCheckResult{
					GroupID: group.ID, GroupName: group.Name,
					AccountID: item.account.ID, AccountName: item.account.Name,
					Platform: item.account.Platform, Schedulable: item.account.Schedulable,
					ModelID: modelID, Status: "checking",
				}
				obs.Emit(progress.Event{
					Stage: progress.StageHealth, Message: "正在测试账号", Data: checking,
					Time: time.Now(), Index: item.index, Total: total,
				})

				result := testSub2APIAccount(ctx, client, baseURL, adminKey, acctGroup, item.account)
				stage := progress.StageDone
				message := fmt.Sprintf("账号可用 · %dms", result.LatencyMS)
				countsMu.Lock()
				if result.OK {
					healthy++
				} else {
					failed++
					stage = progress.StageError
					message = result.Error
				}
				countsMu.Unlock()
				ok := result.OK
				obs.Emit(progress.Event{
					Stage: stage, Message: message, OK: &ok, Data: result,
					Time: result.CheckedAt, Index: item.index, Total: total,
				})
			}
		}()
	}
	for i := range accounts {
		jobs <- job{index: i + 1, account: accounts[i]}
	}
	close(jobs)
	workers.Wait()

	now := time.Now()
	stage := progress.StageDone
	if failed > 0 {
		stage = progress.StageError
	}
	obs.Emit(progress.Event{
		Stage:   stage,
		Message: fmt.Sprintf("%s 检查完成：可用 %d，异常 %d", group.Name, healthy, failed),
		Data: ohlaoSchedulerGroupAccountCheckSummary{
			GroupID: group.ID, GroupName: group.Name, ModelID: group.DefaultMappedModel,
			Total: total, Healthy: healthy, Failed: failed, CheckedAt: now,
		},
		Time: now,
	})
}

func loadOHLaoSchedulerGroupHealthTargets(ctx context.Context, db *sql.DB, groupID int64) (ohlaoSchedulerGroup, []ohlaoSchedulerGroupHealthAccount, error) {
	var group ohlaoSchedulerGroup
	err := db.QueryRowContext(ctx, `
		select id, coalesce(name, ''), coalesce(platform, ''), coalesce(status, ''),
		       coalesce(rate_multiplier, 0), coalesce(default_mapped_model, '')
		from groups
		where id = $1 and deleted_at is null and status = 'active'
	`, groupID).Scan(
		&group.ID, &group.Name, &group.Platform, &group.Status,
		&group.RateMultiplier, &group.DefaultMappedModel,
	)
	if err != nil {
		return ohlaoSchedulerGroup{}, nil, err
	}

	rows, err := db.QueryContext(ctx, `
		select a.id, coalesce(a.name, ''), coalesce(a.platform, ''),
		       coalesce(a.schedulable, false), coalesce(ag.priority, a.priority, 0),
		       coalesce(a.credentials::text, '')
		from account_groups ag
		join accounts a on a.id = ag.account_id
		where ag.group_id = $1
		  and a.deleted_at is null
		  and a.status = 'active'
		order by coalesce(ag.priority, a.priority, 0) asc, a.id asc
	`, groupID)
	if err != nil {
		return ohlaoSchedulerGroup{}, nil, err
	}
	defer rows.Close()

	accounts := []ohlaoSchedulerGroupHealthAccount{}
	for rows.Next() {
		var account ohlaoSchedulerGroupHealthAccount
		if err := rows.Scan(&account.ID, &account.Name, &account.Platform, &account.Schedulable, &account.Priority, &account.Credentials); err != nil {
			return ohlaoSchedulerGroup{}, nil, err
		}
		accounts = append(accounts, account)
	}
	return group, accounts, rows.Err()
}

func loadSub2APIAdminSettings(ctx context.Context, db *sql.DB) (map[string]string, error) {
	values := map[string]string{}
	rows, err := db.QueryContext(ctx, `
		select key, coalesce(value, '')
		from settings
		where key in ($1, $2)
	`, sub2APIAdminKeySetting, sub2APIBaseURLSetting)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		values[key] = strings.TrimSpace(value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

// ProbeSub2APIAccountByID runs a single low-cost model probe against one account.
// It returns (false, "") when Sub2API Admin API settings are unavailable so callers
// can skip probing without raising spurious failures.
func ProbeSub2APIAccountByID(ctx context.Context, db *sql.DB, configPath string, accountID int64) (bool, string) {
	if db == nil || accountID <= 0 {
		return false, ""
	}
	baseURL, adminKey, err := loadSub2APIAdminTestConfig(ctx, db, configPath)
	if err != nil {
		return false, ""
	}
	var account ohlaoSchedulerGroupHealthAccount
	var group ohlaoSchedulerGroup
	err = db.QueryRowContext(ctx, `
		select a.id, coalesce(a.name, ''), coalesce(a.platform, ''),
		       coalesce(a.schedulable, false), coalesce(a.priority, 0),
		       coalesce(a.credentials::text, ''),
		       coalesce(g.id, 0), coalesce(g.name, ''), coalesce(g.default_mapped_model, '')
		from accounts a
		left join account_groups ag on ag.account_id = a.id
		left join groups g on g.id = ag.group_id and g.deleted_at is null and g.status = 'active'
		where a.id = $1 and a.deleted_at is null
		order by coalesce(g.id, 0) asc
		limit 1
	`, accountID).Scan(
		&account.ID, &account.Name, &account.Platform,
		&account.Schedulable, &account.Priority, &account.Credentials,
		&group.ID, &group.Name, &group.DefaultMappedModel,
	)
	if err != nil {
		return false, ""
	}
	modelID := resolveSub2APIProbeModel(ctx, db, account, group.DefaultMappedModel)
	if modelID == "" {
		return false, ""
	}
	group.DefaultMappedModel = modelID
	client := &http.Client{Timeout: 12 * time.Second}
	res := testSub2APIAccount(ctx, client, baseURL, adminKey, group, account)
	if res.OK {
		return true, "ok"
	}
	return false, res.Error
}

func parseSub2APIModelMappingKeys(credentialsJSON string) []string {
	raw := strings.TrimSpace(credentialsJSON)
	if raw == "" {
		return nil
	}
	var payload struct {
		ModelMapping map[string]string `json:"model_mapping"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || len(payload.ModelMapping) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(payload.ModelMapping))
	keys := make([]string, 0, len(payload.ModelMapping))
	for k := range payload.ModelMapping {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" || strings.Contains(trimmed, "*") {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		keys = append(keys, trimmed)
	}
	sort.Strings(keys)
	return keys
}

func pickPreferredSub2APIProbeModel(mappingKeys []string, groupDefault string) string {
	groupDefault = strings.TrimSpace(groupDefault)
	if len(mappingKeys) > 0 {
		if groupDefault != "" {
			for _, key := range mappingKeys {
				if strings.EqualFold(key, groupDefault) {
					return key
				}
			}
		}
		for _, kw := range []string{"flash-lite", "flash", "mini", "haiku", "nano", "lite", "turbo"} {
			for _, key := range mappingKeys {
				if strings.Contains(strings.ToLower(key), kw) {
					return key
				}
			}
		}
		return mappingKeys[0]
	}
	return groupDefault
}

func resolveSub2APIProbeModel(ctx context.Context, db *sql.DB, account ohlaoSchedulerGroupHealthAccount, groupDefault string) string {
	if model := pickPreferredSub2APIProbeModel(parseSub2APIModelMappingKeys(account.Credentials), groupDefault); model != "" {
		return model
	}
	if db == nil || account.ID <= 0 {
		return ""
	}
	var recent string
	err := db.QueryRowContext(ctx, `
		select model
		from usage_logs
		where account_id = $1
		  and created_at > now() - interval '7 days'
		  and coalesce(model, '') <> ''
		group by model
		order by count(*) desc, max(created_at) desc
		limit 1
	`, account.ID).Scan(&recent)
	if err == nil {
		return strings.TrimSpace(recent)
	}
	return ""
}

func loadSub2APIAdminTestConfig(ctx context.Context, db *sql.DB, configPath string) (string, string, error) {
	values, err := loadSub2APIAdminSettings(ctx, db)
	if err != nil {
		return "", "", err
	}

	configured := config.InstanceConfig{}
	if strings.TrimSpace(configPath) != "" {
		cfg, loadErr := config.LoadFile(configPath)
		if loadErr != nil {
			return "", "", loadErr
		}
		configured = cfg.Instances.Main
	}

	baseURL := strings.TrimSpace(configured.APIBaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_BASE_URL"))
	}
	if baseURL == "" {
		baseURL = values[sub2APIBaseURLSetting]
	}
	adminKey := strings.TrimSpace(configured.AdminAPIKey)
	if adminKey == "" {
		adminKey = strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY"))
	}
	if adminKey == "" {
		adminKey = values[sub2APIAdminKeySetting]
	}
	if baseURL == "" {
		return "", "", errors.New("Sub2API API 端点未配置，请先在 Sub2API 设置中填写 API 端点")
	}
	if adminKey == "" {
		return "", "", errors.New("Sub2API Admin API Key 未配置，请先在 Sub2API 管理后台生成")
	}
	if _, err := sub2APIAccountTestURL(baseURL, 1); err != nil {
		return "", "", err
	}
	return baseURL, adminKey, nil
}

func testSub2APIAccount(ctx context.Context, client *http.Client, baseURL, adminKey string, group ohlaoSchedulerGroup, account ohlaoSchedulerGroupHealthAccount) ohlaoSchedulerGroupAccountCheckResult {
	startedAt := time.Now()
	result := ohlaoSchedulerGroupAccountCheckResult{
		GroupID: group.ID, GroupName: group.Name,
		AccountID: account.ID, AccountName: account.Name,
		Platform: account.Platform, Schedulable: account.Schedulable,
		ModelID: strings.TrimSpace(group.DefaultMappedModel), Status: "failed",
	}
	finish := func() ohlaoSchedulerGroupAccountCheckResult {
		result.LatencyMS = time.Since(startedAt).Milliseconds()
		result.CheckedAt = time.Now()
		return result
	}

	if result.ModelID == "" {
		result.Error = "未解析到该账号可用模型（缺少 model_mapping 且无近期调用记录），已跳过以免触发 Sub2API 默认模型误测"
		return finish()
	}

	endpoint, err := sub2APIAccountTestURL(baseURL, account.ID)
	if err != nil {
		result.Error = err.Error()
		return finish()
	}
	body, err := json.Marshal(map[string]string{
		"model_id": result.ModelID,
		"prompt":   "Reply OK",
	})
	if err != nil {
		result.Error = "创建测试请求失败"
		return finish()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		result.Error = "创建测试请求失败"
		return finish()
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", adminKey)

	resp, err := client.Do(req)
	if err != nil {
		result.Error = "请求 Sub2API 失败：" + compactHealthError(err.Error())
		return finish()
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		detail := compactHealthError(string(raw))
		if detail == "" {
			detail = resp.Status
		}
		result.Error = fmt.Sprintf("Sub2API 测试接口返回 %d：%s", resp.StatusCode, detail)
		return finish()
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	completed := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var event sub2APIAccountTestEvent
		if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &event); err != nil {
			continue
		}
		if event.Model != "" {
			result.ModelID = event.Model
		}
		switch event.Type {
		case "error":
			result.Error = compactHealthError(event.Error)
			return finish()
		case "test_complete":
			completed = event.Success
		}
	}
	if err := scanner.Err(); err != nil {
		result.Error = "读取测试结果失败：" + compactHealthError(err.Error())
		return finish()
	}
	if !completed {
		result.Error = "Sub2API 测试流结束但未返回成功结果"
		return finish()
	}
	result.OK = true
	result.Status = "healthy"
	return finish()
}

func sub2APIAccountTestURL(baseURL string, accountID int64) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("Sub2API API 端点不是有效的 HTTP 地址")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("Sub2API API 端点只支持 HTTP 或 HTTPS")
	}
	if parsed.User != nil {
		return "", errors.New("Sub2API API 端点不能包含用户名或密码")
	}
	path := strings.TrimRight(parsed.Path, "/")
	for _, suffix := range []string{"/api/v1", "/v1"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimSuffix(path, suffix)
			break
		}
	}
	parsed.Path = path + fmt.Sprintf("/api/v1/admin/accounts/%d/test", accountID)
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func compactHealthError(value string) string {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	if len(value) > 320 {
		return value[:320] + "..."
	}
	return value
}
