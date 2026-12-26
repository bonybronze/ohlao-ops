package security

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/lib/pq"
)

func maskEmail(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	parts := strings.Split(s, "@")
	if len(parts) != 2 {
		return truncateRunes(s, 6) + "***"
	}
	local, domain := []rune(parts[0]), parts[1]
	if len(local) <= 2 {
		return string(local[:1]) + "***@" + domain
	}
	return string(local[:2]) + "***" + string(local[len(local)-1:]) + "@" + domain
}

func normalizeRegistrationPrefix(local string) string {
	// 去除末尾纯数字和常见分隔符 (+别名按基础名算)，用于捕捉 bot001/bot002 批号
	if idx := strings.IndexByte(local, '+'); idx > 0 {
		local = local[:idx]
	}
	runes := []rune(strings.TrimSpace(local))
	end := len(runes)
	for end > 0 && (unicode.IsDigit(runes[end-1]) || runes[end-1] == '_' || runes[end-1] == '-' || runes[end-1] == '.') {
		end--
	}
	return string(runes[:end])
}

func isCommonMailProvider(domain string) bool {
	switch domain {
	case "gmail.com", "qq.com", "163.com", "126.com", "outlook.com", "hotmail.com", "icloud.com", "foxmail.com", "yahoo.com":
		return true
	default:
		return false
	}
}

func explainAuditAction(action string) string {
	switch action {
	case "keys.delete":
		return "删除用户 API Key"
	case "admin.accounts.update":
		return "管理员修改账号池配置"
	case "admin.accounts.bulk_update.create":
		return "管理员批量修改账号配置"
	case "admin.accounts.delete":
		return "管理员删除上游账号"
	case "admin.users.update":
		return "管理员修改用户资料/额度"
	case "admin.settings.update":
		return "管理员修改系统核心配置"
	default:
		return action
	}
}

func hasIPReasonPrefix(reasons []string, prefix string) bool {
	for _, reason := range reasons {
		if strings.HasPrefix(reason, prefix) {
			return true
		}
	}
	return false
}

type ipKeyErrorEvidence struct {
	distinctKeyPrefixes int64
	deletedKeyHits      int64
	sampleTargets       []string
	samplePath          string
	sampleUA            string
}

func isLikelyBrowserUA(ua string) bool {
	low := strings.ToLower(strings.TrimSpace(ua))
	if low == "" {
		return false
	}
	for _, bot := range []string{"go-http-client", "curl/", "python-requests", "python-urllib", "httpx", "wget", "okhttp", "axios", "node-fetch", "undici", "scrapy"} {
		if strings.Contains(low, bot) {
			return false
		}
	}
	return strings.HasPrefix(low, "mozilla/5.0") && (strings.Contains(low, "chrome/") || strings.Contains(low, "safari/") || strings.Contains(low, "firefox/") || strings.Contains(low, "edg/"))
}

func shortUALabel(ua string) string {
	trimmed := strings.TrimSpace(ua)
	if trimmed == "" {
		return ""
	}
	low := strings.ToLower(trimmed)
	switch {
	case strings.Contains(low, "go-http-client"):
		return strings.SplitN(trimmed, " ", 2)[0]
	case strings.Contains(low, "curl/"):
		return strings.SplitN(trimmed, " ", 2)[0]
	case strings.Contains(low, "python-requests"):
		return strings.SplitN(trimmed, " ", 2)[0]
	case strings.Contains(low, "python-urllib"):
		return strings.SplitN(trimmed, " ", 2)[0]
	case isLikelyBrowserUA(trimmed):
		if strings.Contains(low, "edg/") {
			return "Edge 浏览器"
		}
		if strings.Contains(low, "chrome/") {
			return "Chrome 浏览器"
		}
		if strings.Contains(low, "firefox/") {
			return "Firefox 浏览器"
		}
		if strings.Contains(low, "safari/") {
			return "Safari 浏览器"
		}
		return "浏览器"
	default:
		return truncateRunes(trimmed, 36)
	}
}

func formatTopCountEntries(counts map[string]int64, limit int) (formatted []string, rawKeys []string) {
	type kv struct {
		k string
		v int64
	}
	items := make([]kv, 0, len(counts))
	for k, v := range counts {
		items = append(items, kv{k: k, v: v})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].v != items[j].v {
			return items[i].v > items[j].v
		}
		return items[i].k < items[j].k
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	formatted = make([]string, 0, len(items))
	rawKeys = make([]string, 0, len(items))
	for _, it := range items {
		formatted = append(formatted, fmt.Sprintf("%s (×%d)", it.k, it.v))
		rawKeys = append(rawKeys, it.k)
	}
	return formatted, rawKeys
}

func sortedMapKeys(m map[string]struct{}, limit int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// buildNginxDenySnippet 将同 /24 IPv4 网段 (>=3 个来源 IP) 自动归并为 CIDR 封禁规则，减少逐条复制噪音。
func buildNginxDenySnippet(ips []string) string {
	if len(ips) == 0 {
		return ""
	}
	subnetMembers := map[string][]string{}
	order := make([]string, 0, len(ips))
	seenIP := map[string]bool{}
	for _, raw := range ips {
		ip := strings.TrimSpace(raw)
		if ip == "" || seenIP[ip] {
			continue
		}
		seenIP[ip] = true
		order = append(order, ip)
		sub := ipSubnetKey(ip)
		if strings.HasSuffix(sub, "/24") {
			subnetMembers[sub] = append(subnetMembers[sub], ip)
		}
	}
	rules := make([]string, 0, 8)
	emittedSub := map[string]bool{}
	for _, ip := range order {
		if len(rules) >= 6 {
			break
		}
		sub := ipSubnetKey(ip)
		if len(subnetMembers[sub]) >= 3 {
			if !emittedSub[sub] {
				emittedSub[sub] = true
				rules = append(rules, fmt.Sprintf("deny %s;", sub))
			}
			continue
		}
		rules = append(rules, fmt.Sprintf("deny %s;", ip))
	}
	return strings.Join(rules, " ")
}

func buildSQLInPlaceholders(startIdx, count int) string {
	parts := make([]string, count)
	for i := 0; i < count; i++ {
		parts[i] = fmt.Sprintf("$%d", startIdx+i)
	}
	return strings.Join(parts, ",")
}

func mergeUniqueStrings(existing, extra []string) []string {
	seen := make(map[string]bool, len(existing)+len(extra))
	out := make([]string, 0, len(existing)+len(extra))
	for _, s := range existing {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range extra {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func buildSecurityAuthAttemptSQL(userOrderClause string) string {
	if strings.TrimSpace(userOrderClause) == "" {
		userOrderClause = "(u.deleted_at IS NULL) DESC, (LOWER(TRIM(COALESCE(u.status, ''))) = 'active') DESC, u.id ASC"
	}
	return fmt.Sprintf(`
			WITH agg AS (
				SELECT
					COALESCE(a.client_ip, '') AS client_ip,
					CASE
						WHEN a.action IN ('auth.login', 'auth.login.2fa') THEN COALESCE(
							NULLIF(LOWER(TRIM(a.actor_email)), ''),
							NULLIF(LOWER(TRIM((regexp_match(a.request_body, '"(?:email|username|account)"\s*:\s*"([^"]{1,160})"'))[1])), ''),
							''
						)
						ELSE ''
					END AS target_email,
					COALESCE(MAX(NULLIF(TRIM(a.path), '')) FILTER (WHERE a.status_code IN (401, 403, 429)), '/api/v1/auth/login') AS sample_path,
					COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code IN (401, 403, 429))::bigint AS login_fails,
					COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code = 200)::bigint AS login_ok,
					COUNT(*) FILTER (WHERE a.action = 'auth.token.refresh' AND a.status_code IN (401, 403, 429))::bigint AS refresh_fails,
					COUNT(DISTINCT date_trunc('minute', a.created_at)) FILTER (WHERE a.status_code IN (401, 403, 429))::bigint AS active_mins,
					COALESCE(MAX(NULLIF(LEFT(TRIM(a.user_agent), 160), '')) FILTER (WHERE a.status_code IN (401, 403, 429)), '') AS sample_ua,
					MAX(a.created_at) FILTER (WHERE a.status_code IN (401, 403, 429)) AS last_fail_at
				FROM audit_logs a
				WHERE a.created_at >= $1
				  AND a.action IN ('auth.login', 'auth.login.2fa', 'auth.token.refresh')
				  AND a.status_code IN (200, 401, 403, 429)
				  AND COALESCE(a.client_ip, '') <> ''
				GROUP BY 1, 2
				HAVING COUNT(*) FILTER (WHERE a.action IN ('auth.login', 'auth.login.2fa') AND a.status_code IN (401, 403, 429)) >= 2
				    OR COUNT(*) FILTER (WHERE a.action = 'auth.token.refresh' AND a.status_code IN (401, 403, 429)) >= 60
				ORDER BY login_fails DESC, refresh_fails DESC
				LIMIT 300
			)
			SELECT agg.client_ip, agg.target_email,
			       COALESCE(u.id, 0)::bigint, COALESCE(u.role, ''),
			       COALESCE(LOWER(TRIM(u.status)), ''), COALESCE(u.is_deleted, false),
			       agg.sample_path, agg.login_fails, agg.login_ok, agg.refresh_fails,
			       agg.active_mins, agg.sample_ua, agg.last_fail_at
			FROM agg
			LEFT JOIN LATERAL (
				SELECT u.id, u.role, u.status, (u.deleted_at IS NOT NULL) AS is_deleted
				FROM users u
				WHERE agg.target_email <> '' AND LOWER(u.email) = agg.target_email
				ORDER BY %s
				LIMIT 1
			) u ON TRUE`, userOrderClause)
}

func normalizeValidIPStrings(ips []string, limit int) []string {
	if len(ips) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ips))
	out := make([]string, 0, len(ips))
	for _, raw := range ips {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || net.ParseIP(trimmed) == nil {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func enrichIngressBucketPeaks(ctx context.Context, db *sql.DB, since time.Time, timeout time.Duration, ips []string, apply func(ip string, activeMins, peakPerMin int64)) {
	if db == nil || len(ips) == 0 {
		return
	}
	validIPs := normalizeValidIPStrings(ips, 40)
	if len(validIPs) == 0 {
		return
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	const query = `
		SELECT ip, COUNT(*)::bigint AS active_mins, MAX(bucket_hits)::bigint AS peak_per_min
		FROM (
			SELECT host(client_ip)::text AS ip, bucket_start, SUM(request_count)::bigint AS bucket_hits
			FROM ops_ingress_reject_aggregates
			WHERE bucket_start >= $1 AND client_ip = ANY($2::inet[])
			GROUP BY 1, 2
		) t
		GROUP BY 1`
	rows, err := db.QueryContext(qCtx, query, since, pq.Array(validIPs))
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		var activeMins, peak int64
		if err := rows.Scan(&ip, &activeMins, &peak); err == nil {
			apply(ip, activeMins, peak)
		}
	}
}

func fetchHistoricalUsageByIPs(ctx context.Context, db *sql.DB, since time.Time, timeout time.Duration, ips []string) map[string]int64 {
	out := map[string]int64{}
	if db == nil || len(ips) == 0 {
		return out
	}
	if len(ips) > 40 {
		ips = ips[:40]
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := make([]any, 0, len(ips)+1)
	args = append(args, since)
	for _, ip := range ips {
		args = append(args, ip)
	}
	query := fmt.Sprintf(`
		SELECT COALESCE(ip_address, ''), COUNT(*)::bigint
		FROM usage_logs
		WHERE created_at >= $1 AND ip_address IN (%s)
		GROUP BY 1`, buildSQLInPlaceholders(2, len(ips)))
	rows, err := db.QueryContext(qCtx, query, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ip string
		var cnt int64
		if err := rows.Scan(&ip, &cnt); err == nil && ip != "" {
			out[ip] = cnt
		}
	}
	return out
}

type ipAuditUserEvidence struct {
	activeUsers   []string
	disabledUsers []string
	activeOKHits  int64
}

func isUserAccountInactive(status string, deleted bool) bool {
	if deleted {
		return true
	}
	s := strings.ToLower(strings.TrimSpace(status))
	return s != "" && s != "active"
}

func userAccountStatusLabel(status string, deleted bool) string {
	if deleted {
		return "已删除"
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "active":
		return ""
	case "disabled", "banned":
		return "已禁用"
	default:
		return strings.TrimSpace(status)
	}
}

func buildKnownAuditUsersByIPsSQL(ipCount int, hasUsers bool) string {
	placeholders := buildSQLInPlaceholders(2, ipCount)
	if hasUsers {
		return fmt.Sprintf(`
		SELECT COALESCE(a.client_ip, ''), a.actor_user_id::bigint,
		       COALESCE(NULLIF(TRIM(u.email), ''), NULLIF(TRIM(a.actor_email), ''), '') AS email,
		       COALESCE(LOWER(TRIM(u.status)), '') AS status,
		       (u.deleted_at IS NOT NULL) AS is_deleted,
		       COUNT(*)::bigint AS ok_cnt
		FROM audit_logs a
		LEFT JOIN users u ON u.id = a.actor_user_id
		WHERE a.created_at >= $1 AND a.client_ip IN (%s) AND a.status_code = 200 AND a.actor_user_id > 0
		GROUP BY 1, 2, 3, 4, 5
		ORDER BY 1, ok_cnt DESC`, placeholders)
	}
	return fmt.Sprintf(`
		SELECT COALESCE(a.client_ip, ''), a.actor_user_id::bigint,
		       COALESCE(NULLIF(TRIM(a.actor_email), ''), '') AS email,
		       'active' AS status, false AS is_deleted,
		       COUNT(*)::bigint AS ok_cnt
		FROM audit_logs a
		WHERE a.created_at >= $1 AND a.client_ip IN (%s) AND a.status_code = 200 AND a.actor_user_id > 0
		GROUP BY 1, 2, 3
		ORDER BY 1, ok_cnt DESC`, placeholders)
}

// fetchKnownAuditUsersByIPs 关联 audit_logs 中 status_code=200 的历史已认证操作记录与 users 状态，
// 区分活跃老客户 IP（防误封）与曾关联已禁用/已删除账号的 IP（绝不用于豁免）。
func fetchKnownAuditUsersByIPs(ctx context.Context, db *sql.DB, timeout time.Duration, ips []string, hasUsers bool) map[string]ipAuditUserEvidence {
	out := map[string]ipAuditUserEvidence{}
	if db == nil || len(ips) == 0 {
		return out
	}
	if len(ips) > 40 {
		ips = ips[:40]
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	args := make([]any, 0, len(ips)+1)
	args = append(args, cutoff)
	for _, ip := range ips {
		args = append(args, ip)
	}
	q := buildKnownAuditUsersByIPsSQL(len(ips), hasUsers)
	rows, err := db.QueryContext(qCtx, q, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ip, email, status string
		var uid, okCnt int64
		var deleted bool
		if rows.Scan(&ip, &uid, &email, &status, &deleted, &okCnt) != nil || ip == "" {
			continue
		}
		ev := out[ip]
		label := fmt.Sprintf("用户 #%d", uid)
		if email != "" {
			label = fmt.Sprintf("%s (#%d)", email, uid)
		}
		if isUserAccountInactive(status, deleted) {
			if stLabel := userAccountStatusLabel(status, deleted); stLabel != "" {
				label += " · " + stLabel
			}
			if len(ev.disabledUsers) < 4 {
				ev.disabledUsers = append(ev.disabledUsers, label)
			}
		} else {
			ev.activeOKHits += okCnt
			if len(ev.activeUsers) < 4 {
				ev.activeUsers = append(ev.activeUsers, label)
			}
		}
		out[ip] = ev
	}
	return out
}

func fetchUserEmailMap(ctx context.Context, db *sql.DB, timeout time.Duration, ids []int64) map[int64]string {
	out := map[int64]string{}
	if db == nil || len(ids) == 0 {
		return out
	}
	uniq := make([]any, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
			if len(uniq) >= 50 {
				break
			}
		}
	}
	if len(uniq) == 0 {
		return out
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	q := fmt.Sprintf("SELECT id, COALESCE(email, '') FROM users WHERE id IN (%s)", buildSQLInPlaceholders(1, len(uniq)))
	rows, err := db.QueryContext(qCtx, q, uniq...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var em string
		if rows.Scan(&id, &em) == nil && em != "" {
			out[id] = strings.TrimSpace(em)
		}
	}
	return out
}

func fetchAPIKeyNameMap(ctx context.Context, db *sql.DB, timeout time.Duration, ids []int64) map[int64]string {
	out := map[int64]string{}
	if db == nil || len(ids) == 0 {
		return out
	}
	uniq := make([]any, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
			if len(uniq) >= 50 {
				break
			}
		}
	}
	if len(uniq) == 0 {
		return out
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	q := fmt.Sprintf("SELECT id, COALESCE(name, '') FROM api_keys WHERE id IN (%s)", buildSQLInPlaceholders(1, len(uniq)))
	rows, err := db.QueryContext(qCtx, q, uniq...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		if rows.Scan(&id, &name) == nil && strings.TrimSpace(name) != "" {
			out[id] = strings.TrimSpace(name)
		}
	}
	return out
}

func fetchIngressRejectAccountsByIPs(ctx context.Context, db *sql.DB, since time.Time, timeout time.Duration, ips []string, hasUsers, hasKeys bool) map[string][]string {
	out := map[string][]string{}
	if db == nil || len(ips) == 0 {
		return out
	}
	validIPs := normalizeValidIPStrings(ips, 40)
	if len(validIPs) == 0 {
		return out
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	const q = `
		SELECT host(client_ip)::text, COALESCE(user_id, 0)::bigint, COALESCE(api_key_id, 0)::bigint, SUM(request_count)::bigint
		FROM ops_ingress_reject_aggregates
		WHERE bucket_start >= $1 AND client_ip = ANY($2::inet[])
		  AND (COALESCE(user_id, 0) > 0 OR COALESCE(api_key_id, 0) > 0)
		GROUP BY 1, 2, 3
		ORDER BY 4 DESC
		LIMIT 60`
	rows, err := db.QueryContext(qCtx, q, since, pq.Array(validIPs))
	if err != nil {
		return out
	}
	type rowItem struct {
		ip    string
		uid   int64
		keyID int64
		cnt   int64
	}
	var items []rowItem
	var uids, kids []int64
	for rows.Next() {
		var it rowItem
		if rows.Scan(&it.ip, &it.uid, &it.keyID, &it.cnt) == nil && it.ip != "" {
			items = append(items, it)
			if it.uid > 0 {
				uids = append(uids, it.uid)
			}
			if it.keyID > 0 {
				kids = append(kids, it.keyID)
			}
		}
	}
	rows.Close()
	if len(items) == 0 {
		return out
	}
	emails := map[int64]string{}
	if hasUsers && len(uids) > 0 {
		emails = fetchUserEmailMap(ctx, db, timeout, uids)
	}
	knames := map[int64]string{}
	if hasKeys && len(kids) > 0 {
		knames = fetchAPIKeyNameMap(ctx, db, timeout, kids)
	}
	for _, it := range items {
		if len(out[it.ip]) >= 4 {
			continue
		}
		parts := []string{}
		if it.uid > 0 {
			if em := emails[it.uid]; em != "" {
				parts = append(parts, fmt.Sprintf("%s (#%d)", em, it.uid))
			} else {
				parts = append(parts, fmt.Sprintf("用户 #%d", it.uid))
			}
		}
		if it.keyID > 0 {
			if kn := knames[it.keyID]; kn != "" {
				parts = append(parts, fmt.Sprintf("Key #%d (%s)", it.keyID, kn))
			} else {
				parts = append(parts, fmt.Sprintf("Key #%d", it.keyID))
			}
		}
		if len(parts) > 0 {
			out[it.ip] = append(out[it.ip], fmt.Sprintf("%s ×%d", strings.Join(parts, " / "), it.cnt))
		}
	}
	return out
}

func fetchKeyErrorEvidenceByIPs(ctx context.Context, db *sql.DB, since time.Time, timeout time.Duration, ips []string) map[string]ipKeyErrorEvidence {
	out := map[string]ipKeyErrorEvidence{}
	if db == nil || len(ips) == 0 {
		return out
	}
	if len(ips) > 40 {
		ips = ips[:40]
	}
	colCtx, colCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	colRows, err := db.QueryContext(colCtx, `
		SELECT column_name
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'ops_error_logs'
		  AND column_name IN ('attempted_key_prefix', 'deleted_key_owner_user_id', 'deleted_key_name', 'request_path', 'user_agent')`)
	colCancel()
	if err != nil {
		return out
	}
	hasPrefix, hasDeletedOwner, hasDeletedName, hasPath, hasUA := false, false, false, false, false
	for colRows.Next() {
		var col string
		if colRows.Scan(&col) == nil {
			switch col {
			case "attempted_key_prefix":
				hasPrefix = true
			case "deleted_key_owner_user_id":
				hasDeletedOwner = true
			case "deleted_key_name":
				hasDeletedName = true
			case "request_path":
				hasPath = true
			case "user_agent":
				hasUA = true
			}
		}
	}
	colRows.Close()
	if !hasPrefix && !hasDeletedOwner {
		return out
	}

	prefixExpr := "0::bigint"
	samplePrefixExpr := "''"
	if hasPrefix {
		prefixExpr = "COUNT(DISTINCT NULLIF(attempted_key_prefix, ''))::bigint"
		samplePrefixExpr = "COALESCE(MAX(NULLIF(attempted_key_prefix, '')), '')"
	}
	deletedExpr := "0::bigint"
	if hasDeletedOwner {
		deletedExpr = "COUNT(*) FILTER (WHERE deleted_key_owner_user_id IS NOT NULL)::bigint"
	}
	deletedNameExpr := "''"
	if hasDeletedName {
		deletedNameExpr = "COALESCE(MAX(NULLIF(deleted_key_name, '')), '')"
	}
	pathExpr := "''"
	if hasPath {
		pathExpr = "COALESCE(MAX(NULLIF(request_path, '')), '')"
	}
	uaExpr := "''"
	if hasUA {
		uaExpr = "COALESCE(MAX(NULLIF(LEFT(TRIM(user_agent), 160), '')), '')"
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := make([]any, 0, len(ips)+1)
	args = append(args, since)
	for _, ip := range ips {
		args = append(args, ip)
	}
	query := fmt.Sprintf(`
		SELECT host(client_ip)::text, %s, %s, %s, %s, %s, %s
		FROM ops_error_logs
		WHERE created_at >= $1 AND client_ip IS NOT NULL AND host(client_ip)::text IN (%s)
		GROUP BY 1`, prefixExpr, deletedExpr, samplePrefixExpr, deletedNameExpr, pathExpr, uaExpr, buildSQLInPlaceholders(2, len(ips)))
	rows, err := db.QueryContext(qCtx, query, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ip, samplePrefix, deletedName, samplePath, sampleUA string
		var distinctPrefixes, deletedHits int64
		if rows.Scan(&ip, &distinctPrefixes, &deletedHits, &samplePrefix, &deletedName, &samplePath, &sampleUA) == nil && ip != "" {
			targets := []string{}
			if deletedName != "" {
				targets = append(targets, "已删 Key: "+deletedName)
			}
			if samplePrefix != "" {
				targets = append(targets, "试探 Key 前缀: "+samplePrefix)
			}
			out[ip] = ipKeyErrorEvidence{
				distinctKeyPrefixes: distinctPrefixes,
				deletedKeyHits:      deletedHits,
				sampleTargets:       targets,
				samplePath:          strings.TrimSpace(samplePath),
				sampleUA:            shortUALabel(sampleUA),
			}
		}
	}
	return out
}

// isBenignRegularClientReject 识别已验证的正常付费/老客户偶发少量配置拒绝（缺 Key、旧分组、失效旧设备），
// 避免把占比极低且无突发速率的正常客户噪声误报成攻击。
func isBenignRegularClientReject(totalRejects, peakPerMin, distinctKeys, windowUsage, histUsage30d, burstThresh int64) bool {
	if windowUsage < 50 && histUsage30d < 200 {
		return false
	}
	if peakPerMin >= 30 || distinctKeys >= 3 || totalRejects >= burstThresh {
		return false
	}
	if windowUsage > 0 && totalRejects*5 > windowUsage {
		return false
	}
	if histUsage30d > 0 && totalRejects*10 > histUsage30d {
		return false
	}
	return true
}

func classifySuspiciousIPRiskForWindow(item *SuspiciousIPItem, policy SecurityPolicy, dur time.Duration) string {
	if item == nil {
		return SeverityWarning
	}
	burstThresh := scaleThresholdInt(policy.IPBurstRequestsThreshold, dur)
	invalidThresh := scaleThresholdInt(policy.InvalidKeyRejectThreshold, dur)
	if item.VerdictKind == "auth_real_account_compromise" {
		return SeverityCritical
	}
	if item.VerdictKind == "nonexistent_account_spray" || item.VerdictKind == "auth_disabled_account" {
		if item.LastSeenAt.IsZero() || time.Since(item.LastSeenAt) > 2*time.Hour {
			return SeverityInfo
		}
		return SeverityWarning
	}
	if item.VerdictKind == "old_client_burst" {
		if item.LastSeenAt.IsZero() || time.Since(item.LastSeenAt) > 2*time.Hour {
			return SeverityInfo
		}
		return SeverityWarning
	}
	// 明确的高危/严重攻击：后台爆破已封锁、真实账号高强度登录密码爆破、高并发 CC 洪水、或已实证的高频 Key 爆破
	if item.OPSBlocked || (item.MatchedUserCount > 0 && item.Auth401Hits >= policy.BruteForce401Threshold) || (item.RejectHits >= burstThresh && item.PeakHitsPerMin >= 30) {
		return SeverityCritical
	}
	if item.VerdictKind == "auth_real_account_brute" {
		if item.Auth401Hits >= 20 {
			return SeverityHigh
		}
		return SeverityWarning
	}
	if item.VerdictKind == "key_brute_force" {
		if item.InvalidKeyHits >= policy.InvalidKeyRejectThreshold*2 || item.PeakHitsPerMin >= 40 {
			return SeverityCritical
		}
		return SeverityHigh
	}
	if item.Auth401Hits >= policy.BruteForce401Threshold && item.MatchedUserCount > 0 {
		return SeverityHigh
	}
	// 低速匀速重试、老客户失效 Key、无鉴权探活默认归为预警，绝不因正常付费调用量或长窗口慢速累积误标为高危/严重
	if item.VerdictKind == "steady_script_retry" || item.VerdictKind == "old_client_retry" || item.VerdictKind == "disabled_known_key" || item.VerdictKind == "missing_key_probe" {
		return SeverityWarning
	}
	if item.InvalidKeyHits >= invalidThresh*2 && item.PeakHitsPerMin >= 20 {
		return SeverityCritical
	}
	if item.InvalidKeyHits >= invalidThresh && item.PeakHitsPerMin >= 10 {
		return SeverityHigh
	}
	return SeverityWarning
}

func formatIPCadenceNote(item *SuspiciousIPItem, hits int64) string {
	parts := make([]string, 0, 4)
	if item.ActiveMinutes > 0 {
		avg := float64(hits) / float64(item.ActiveMinutes)
		if item.PeakHitsPerMin > 0 {
			parts = append(parts, fmt.Sprintf("分布在 %d 个分钟桶（峰值 %d 次/分，均值 %.1f 次/分）", item.ActiveMinutes, item.PeakHitsPerMin, avg))
		} else {
			parts = append(parts, fmt.Sprintf("分布在 %d 个分钟桶（均值 %.1f 次/分）", item.ActiveMinutes, avg))
		}
	} else if item.PeakHitsPerMin > 0 {
		parts = append(parts, fmt.Sprintf("单分钟峰值 %d 次", item.PeakHitsPerMin))
	}
	if len(item.RouteFamilies) > 0 {
		parts = append(parts, "路径 "+strings.Join(item.RouteFamilies, "/"))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "，")
}

// buildIPSuspicionVerdict 基于真实可核验字段（拒绝原因拆分、速率分布、30 天历史正常调用、Key 去重证据）给出确定性归因。
func buildIPSuspicionVerdict(item *SuspiciousIPItem) (kind, label, hint string) {
	if item == nil {
		return "observe", "待观察", ""
	}
	if hasIPReasonPrefix(item.Reasons, "高频创建未支付/取消订单") {
		return "unpaid_order_spam", "未支付订单刷单", "该 IP 在窗口内高频创建未支付或取消订单，疑似占用库存/刷单；建议限制下单频率或直接封禁。"
	}
	if item.OPSBlocked || item.OPSLoginFailures > 0 {
		if item.OPSBlocked {
			return "ops_login_brute", "OPS 后台登录爆破（已拦截）", fmt.Sprintf("该 IP 对 OPS 管理后台连续登录失败 %d 次，已触发自动 429 拦截；建议在 Nginx/Cloudflare 彻底封禁。", item.OPSLoginFailures)
		}
		return "ops_login_brute", "OPS 后台登录爆破", fmt.Sprintf("该 IP 对 OPS 管理后台连续登录失败 %d 次；建议确认密码强度并尽快封禁。", item.OPSLoginFailures)
	}
	if hasIPReasonPrefix(item.Reasons, "令牌刷新接口") {
		return "refresh_flood", "令牌刷新异常洪水", fmt.Sprintf("该 IP 令牌刷新接口返回 401/429 共 %d 次，正常 API 调用 %d 次；多为客户端或脚本卡死在死循环刷新失效令牌。", item.Auth401Hits, item.UsageRequests)
	}
	if hasIPReasonPrefix(item.Reasons, "撞击站内真实账号") || (item.Auth401Hits > 0 && item.MatchedUserCount > 0) {
		targetsNote := ""
		if len(item.TargetAccounts) > 0 {
			targetsNote = "，目标账号：" + strings.Join(item.TargetAccounts, "、")
		}
		uaNote := ""
		if item.SampleUserAgent != "" {
			uaNote = "，客户端 " + item.SampleUserAgent
		}
		if item.MatchedUserCount > 0 && item.DisabledTargetCount >= item.MatchedUserCount {
			return "auth_disabled_account", "已禁用账号历史异常", fmt.Sprintf("该 IP 曾对 %d 个现已禁用/删除的账号触发登录失败 %d 次（成功 %d 次）%s%s；目标账号已无法登录，可按需封禁来源 IP 防止换号再试。", item.MatchedUserCount, item.Auth401Hits, item.LoginSuccessHits, targetsNote, uaNote)
		}
		if item.LoginSuccessHits > 0 && item.Auth401Hits >= 8 {
			return "auth_real_account_compromise", "疑似撞破真实账号", fmt.Sprintf("该 IP 对站内 %d 个真实账号尝试登录失败 %d 次并出现 %d 次成功登录%s%s；存在极高被撞破风险，请立即核查账号安全！", item.MatchedUserCount, item.Auth401Hits, item.LoginSuccessHits, targetsNote, uaNote)
		}
		return "auth_real_account_brute", "真实账号撞库爆破", fmt.Sprintf("该 IP 对站内 %d 个真实账号连续尝试登录失败 %d 次（成功 %d 次）%s%s；建议尽快通知用户改密并封禁来源。", item.MatchedUserCount, item.Auth401Hits, item.LoginSuccessHits, targetsNote, uaNote)
	}
	if hasIPReasonPrefix(item.Reasons, "盲扫不存在账号") {
		targetsNote := ""
		if len(item.TargetAccounts) > 0 {
			targetsNote = "（试探：" + strings.Join(item.TargetAccounts, "、") + "）"
		}
		uaNote := ""
		if item.SampleUserAgent != "" {
			uaNote = "，客户端 " + item.SampleUserAgent
		}
		return "nonexistent_account_spray", "盲扫不存在账号", fmt.Sprintf("该 IP 发起 %d 次失败登录，所撞账号在本站均不存在%s%s，无实际撞破风险；如需降噪可直接封禁。", item.Auth401Hits, targetsNote, uaNote)
	}
	if hasIPReasonPrefix(item.Reasons, "登录密码接口") || hasIPReasonPrefix(item.Reasons, "登录/令牌接口") || item.Auth401Hits >= 15 {
		return "auth_brute", "登录密码撞库爆破", fmt.Sprintf("该 IP 登录密码接口返回 401/429 共 %d 次，正常 API 调用 %d 次；%s", item.Auth401Hits, item.UsageRequests, func() string {
			if item.UsageRequests == 0 && item.HistoricalUsage30d == 0 {
				return "近 30 天无任何正常调用，可判定为账号密码撞库爆破，建议直接封禁。"
			}
			return "该 IP 存在正常业务调用记录，可能是客户端登录凭据失效后循环重试，建议先核对用户再处理。"
		}())
	}
	groupHits := item.GroupDeletedHits + item.ModelNotAllowedHits
	invalid := item.InvalidKeyHits
	disabled := item.DisabledKeyHits
	missing := item.MissingKeyHits
	onlyInvalid := invalid - disabled - missing
	if onlyInvalid < 0 {
		onlyInvalid = 0
	}
	rejects := item.RejectHits
	usage := item.UsageRequests
	cadence := formatIPCadenceNote(item, invalid)
	switch {
	case rejects > 0 && invalid > 0 && groupHits > 0:
		kind = "mixed_probe"
		label = "混合型 Key/分组探测"
		if invalid >= groupHits*3 {
			label = "失效 Key 重试（含少量旧分组探测）"
		} else if groupHits >= invalid*3 {
			label = "旧分组/非法模型探测（含少量失效 Key）"
		}
		extra := ""
		if cadence != "" {
			extra = "，" + cadence
		}
		hint = fmt.Sprintf("网关拒绝 %d 次（无效/停用 Key %d 次、废弃分组 %d 次、非法模型 %d 次%s）；30 天正常调用 %d 次。建议结合历史调用决定通知客户或直接封禁。", rejects, invalid, item.GroupDeletedHits, item.ModelNotAllowedHits, extra, item.HistoricalUsage30d+usage)
	case rejects > 0 && missing > 0 && onlyInvalid == 0 && disabled == 0:
		kind = "missing_key_probe"
		label = "无鉴权裸请求/探活"
		extra := ""
		if cadence != "" {
			extra = "，" + cadence
		}
		hint = fmt.Sprintf("共 %d 次未携带 API Key 的请求被拒（api_key_required%s），并非 Key 字典爆破，通常为外部探活脚本、爬虫或忘记填 Key 的客户端。", missing, extra)
	case rejects > 0 && disabled > 0 && disabled >= onlyInvalid:
		kind = "disabled_known_key"
		label = "已停用 Key 持续调用"
		ownerNote := ""
		if item.DistinctKeyCount > 0 || item.DistinctUserCount > 0 {
			ownerNote = fmt.Sprintf("（命中站内 %d 个已停用 Key / %d 个用户）", item.DistinctKeyCount, item.DistinctUserCount)
		}
		extra := ""
		if cadence != "" {
			extra = "，" + cadence
		}
		hint = fmt.Sprintf("已确认为站内被停用的已知 Key 仍在调用%s：api_key_disabled %d 次%s。非外部字典扫描，建议通知对应用户更换 Key 或停掉旧进程。", ownerNote, disabled, extra)
	case rejects > 0 && invalid > 0:
		// 基于真实客观信号精准判定，不再给出模糊猜测：
		// 1) 历史/当前有正常调用或命中已删 Key 归属 -> 老客户/旧设备 Key 失效重试
		// 2) 短时高并发突刺（峰值 >= 20 次/分）或观测到 >= 3 个不同 Key 前缀 -> 高频 Key 爆破/字典扫描
		// 3) 陌生 IP + 低频匀速跨分钟桶 -> 失效脚本/旧客户端低速定时重试（非高频字典爆破）
		extra := ""
		if cadence != "" {
			extra = "，" + cadence
		}
		switch {
		case len(item.KnownAuditUsers) > 0 && (item.PeakHitsPerMin >= 60 || item.DistinctKeyCount >= 3):
			kind = "old_client_burst"
			label = "关联老客户 IP 高频报错（慎封）"
			hint = fmt.Sprintf("该 IP 在 audit_logs 中存在活跃用户正常登录/操作记录（%s），但窗口内短时爆发 invalid_api_key %d 次%s。可能是该老客户脚本填错 Key 并发重试，或与他人共用代理/机场节点，请先核实再决定是否封禁以免误伤。", strings.Join(item.KnownAuditUsers, "、"), invalid, extra)
		case item.HistoricalUsage30d > 0 || usage > 0 || item.DeletedKeyHits > 0 || len(item.KnownAuditUsers) > 0:
			kind = "old_client_retry"
			label = "老客户端失效 Key 重试"
			evidenceParts := make([]string, 0, 4)
			if usage > 0 {
				evidenceParts = append(evidenceParts, fmt.Sprintf("当前窗口正常调用 %d 次", usage))
			}
			if item.HistoricalUsage30d > 0 {
				evidenceParts = append(evidenceParts, fmt.Sprintf("近 30 天正常调用 %d 次", item.HistoricalUsage30d))
			}
			if len(item.KnownAuditUsers) > 0 {
				evidenceParts = append(evidenceParts, fmt.Sprintf("审计日志关联活跃用户：%s", strings.Join(item.KnownAuditUsers, "、")))
			}
			if item.DeletedKeyHits > 0 {
				evidenceParts = append(evidenceParts, fmt.Sprintf("命中已删 Key 记录 %d 次", item.DeletedKeyHits))
			}
			hint = fmt.Sprintf("已核实为历史正常来源（%s），当前触发 invalid_api_key %d 次%s。可判定为老客户旧设备/脚本拿着过期或已删 Key 循环重试，非外部字典扫描，请勿直接误封。", strings.Join(evidenceParts, "，"), invalid, extra)
		case item.DistinctKeyCount >= 3 || item.PeakHitsPerMin >= 20 || (item.ActiveMinutes > 0 && item.ActiveMinutes <= 3 && invalid >= 40):
			kind = "key_brute_force"
			label = "高频 Key 爆破/字典扫描"
			keyNote := ""
			if item.DistinctKeyCount >= 3 {
				keyNote = fmt.Sprintf("（捕获 %d 个不同 Key 前缀）", item.DistinctKeyCount)
			}
			hint = fmt.Sprintf("近 30 天无任何正常调用，窗口内短时集中爆发 invalid_api_key %d 次%s%s。具备明显高频爆破/扫 Key 特征，建议立即封禁。", invalid, keyNote, extra)
		default:
			kind = "steady_script_retry"
			label = "失效 Key 匀速重试（陌生 IP）"
			if item.ActiveMinutes > 0 {
				hint = fmt.Sprintf("近 30 天无正常调用，%d 次 invalid_api_key %s。速率平稳无高并发突刺，符合未停机脚本或失效客户端定时轮询，非高频字典爆破（入口聚合表不保存原始 Key，无法统计不同 Key 个数）；若确认非本人服务可直接封禁降噪。", invalid, cadence)
			} else {
				hint = fmt.Sprintf("近 30 天无正常调用，累计 invalid_api_key %d 次%s。无高频突刺特征，更接近失效客户端持续重试而非并发爆破；若非本人服务可直接封禁。", invalid, extra)
			}
		}
	case rejects > 0 && groupHits > 0:
		kind = "deleted_group_probe"
		label = "旧分组/非法模型探测"
		hint = fmt.Sprintf("网关拒绝 %d 次（废弃分组 %d 次、非法模型 %d 次），正常调用 %d 次，30 天历史正常调用 %d 次。该来源在持续请求已删除分组或未授权模型名，建议核对旧订阅配置或封禁。", rejects, item.GroupDeletedHits, item.ModelNotAllowedHits, usage, item.HistoricalUsage30d)
	case rejects > 0:
		kind = "gateway_reject_other"
		label = "网关拒绝（非 Key 原因）"
		extra := ""
		if cadence != "" {
			extra = "（" + cadence + "）"
		}
		hint = fmt.Sprintf("网关拒绝 %d 次%s，未归类为无效 Key、废弃分组或登录失败，多为限流、IP 限制或特定路由被拒。", rejects, extra)
	case usage > 0:
		kind = "high_usage"
		label = "高频 API 调用（已放行）"
		hint = fmt.Sprintf("该 IP 正常调用 API %d 次，网关拒绝 0 次，请求全部被放行；若非已知大客户共享出口，建议核对 Key 归属。", usage)
	default:
		kind = "observe"
		label = "待观察"
		hint = "该 IP 仅有少量异常记录，未命中明确的攻击特征；建议结合日志继续观察。"
	}
	return kind, label, hint
}
