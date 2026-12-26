package security

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

func (e *Engine) detectSub2AuditAndLogins(sc *sub2ScanContext) {
	ctx, db, since, now, dur, qTimeout := sc.ctx, sc.db, sc.since, sc.now, sc.dur, sc.qTimeout
	has, policy, resp := sc.has, sc.policy, sc.resp
	isTrustedIP, getIP, addIPReason, appendAlert := sc.isTrustedIP, sc.getIP, sc.addIPReason, sc.appendAlert
	_, _, _, _, _, _, _, _, _, _, _, _, _ = ctx, db, since, now, dur, qTimeout, has, policy, resp, isTrustedIP, getIP, addIPReason, appendAlert
	// C. 审计日志：精确提取登录撞库目标账号（request_body.email + 联动 users 判定真实账号 vs 不存在默认邮箱）、
	//    命中路径、客户端 UA、成功次数，并将多 IP 盲扫不存在账号聚合成单条汇总避免刷屏；同时拆分 auth.token.refresh。
	if has["audit_logs"] {
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		authSQL := `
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
			SELECT agg.client_ip, agg.target_email, 0::bigint, '', '', false, agg.sample_path,
			       agg.login_fails, agg.login_ok, agg.refresh_fails, agg.active_mins, agg.sample_ua, agg.last_fail_at
			FROM agg`
		if has["users"] {
			userCols := sub2TableColumns(ctx, db, "users", []string{"subsite_id"})
			userOrderClause := "(u.deleted_at IS NULL) DESC, (LOWER(TRIM(COALESCE(u.status, ''))) = 'active') DESC, u.id ASC"
			if userCols["subsite_id"] {
				userOrderClause = "(u.deleted_at IS NULL) DESC, (LOWER(TRIM(COALESCE(u.status, ''))) = 'active') DESC, (COALESCE(u.subsite_id, 0) = 0) DESC, u.id ASC"
			}
			authSQL = buildSecurityAuthAttemptSQL(userOrderClause)
		}
		rows, err := db.QueryContext(qCtx, authSQL, since)
		if err == nil {
			type authAttemptRow struct {
				ip           string
				email        string
				userID       int64
				role         string
				status       string
				deleted      bool
				path         string
				loginFails   int64
				loginOK      int64
				refreshFails int64
				activeMins   int64
				ua           string
				lastFail     time.Time
			}
			type accountAgg struct {
				email            string
				userID           int64
				role             string
				status           string
				deleted          bool
				totalFails       int64
				totalOK          int64
				activeMins       int64
				ipFails          map[string]int64
				ipOK             map[string]int64
				uas              map[string]struct{}
				samplePath       string
				lastFail         time.Time
				suspiciousWinIPs []string
				hasNonBrowserUA  bool
			}
			type ipAuthAgg struct {
				ip                string
				loginFails        int64
				loginOK           int64
				refreshFails      int64
				activeMins        int64
				refreshActiveMins int64
				samplePath        string
				sampleUA          string
				lastFail          time.Time
				matchedUsers      map[string]int64
				disabledUsers     map[string]int64
				targetDetails     []authAttemptRow
				nonExistentFails  int64
			}

			byAccount := map[string]*accountAgg{}
			byIP := map[string]*ipAuthAgg{}
			for rows.Next() {
				var r authAttemptRow
				var latest sql.NullTime
				if err := rows.Scan(&r.ip, &r.email, &r.userID, &r.role, &r.status, &r.deleted, &r.path, &r.loginFails, &r.loginOK, &r.refreshFails, &r.activeMins, &r.ua, &latest); err != nil {
					continue
				}
				r.ip = strings.TrimSpace(r.ip)
				r.email = strings.TrimSpace(strings.ToLower(r.email))
				r.role = strings.TrimSpace(strings.ToLower(r.role))
				r.status = strings.TrimSpace(strings.ToLower(r.status))
				r.path = strings.TrimSpace(r.path)
				r.ua = strings.TrimSpace(r.ua)
				if latest.Valid {
					r.lastFail = latest.Time
				}
				if r.ip == "" || (isTrustedIP != nil && isTrustedIP(r.ip)) {
					continue
				}
				isRowInactive := isUserAccountInactive(r.status, r.deleted)
				ipSt := byIP[r.ip]
				if ipSt == nil {
					ipSt = &ipAuthAgg{
						ip:            r.ip,
						matchedUsers:  map[string]int64{},
						disabledUsers: map[string]int64{},
					}
					byIP[r.ip] = ipSt
				}
				ipSt.loginFails += r.loginFails
				ipSt.loginOK += r.loginOK
				ipSt.refreshFails += r.refreshFails
				if r.loginFails > 0 {
					ipSt.activeMins += r.activeMins
					ipSt.targetDetails = append(ipSt.targetDetails, r)
					if r.userID > 0 {
						ipSt.matchedUsers[r.email] = r.userID
						if isRowInactive {
							ipSt.disabledUsers[r.email] = r.userID
						}
					} else {
						ipSt.nonExistentFails += r.loginFails
					}
				}
				if r.refreshFails > 0 && r.activeMins > ipSt.refreshActiveMins {
					ipSt.refreshActiveMins = r.activeMins
				}
				if ipSt.samplePath == "" && r.path != "" {
					ipSt.samplePath = r.path
				}
				if r.ua != "" && (ipSt.sampleUA == "" || (!isLikelyBrowserUA(r.ua) && isLikelyBrowserUA(ipSt.sampleUA))) {
					ipSt.sampleUA = r.ua
				}
				if r.lastFail.After(ipSt.lastFail) {
					ipSt.lastFail = r.lastFail
				}

				if r.loginFails > 0 {
					accKey := r.email
					if accKey == "" {
						accKey = "(空邮箱/格式错误)"
					}
					acc := byAccount[accKey]
					if acc == nil {
						acc = &accountAgg{
							email:      accKey,
							userID:     r.userID,
							role:       r.role,
							status:     r.status,
							deleted:    r.deleted,
							ipFails:    map[string]int64{},
							ipOK:       map[string]int64{},
							uas:        map[string]struct{}{},
							samplePath: r.path,
						}
						byAccount[accKey] = acc
					}
					if r.userID > 0 && (acc.userID == 0 || (isUserAccountInactive(acc.status, acc.deleted) && !isRowInactive)) {
						acc.userID = r.userID
						acc.role = r.role
						acc.status = r.status
						acc.deleted = r.deleted
					}
					acc.totalFails += r.loginFails
					acc.totalOK += r.loginOK
					acc.activeMins += r.activeMins
					acc.ipFails[r.ip] += r.loginFails
					acc.ipOK[r.ip] += r.loginOK
					if r.ua != "" {
						acc.uas[shortUALabel(r.ua)] = struct{}{}
						if !isLikelyBrowserUA(r.ua) {
							acc.hasNonBrowserUA = true
						}
					}
					if r.lastFail.After(acc.lastFail) {
						acc.lastFail = r.lastFail
					}
					// 非浏览器脚本失败 >=8 且成功 >=1 判疑似撞破；正常浏览器 UA 需失败显著高于成功（>=12 且 >2×成功）避免把反复输错密码后正常登录的本人误判
					if r.loginOK > 0 && ((!isLikelyBrowserUA(r.ua) && r.loginFails >= 8) || (r.loginFails >= 12 && r.loginFails > r.loginOK*2)) {
						acc.suspiciousWinIPs = append(acc.suspiciousWinIPs, r.ip)
					}
				}
			}
			rowsErr := rows.Err()
			rows.Close()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query audit_logs auth rows", "err", rowsErr)
				}
			} else {
				// 1) 真实站内账号遭撞库：按目标账号聚合并标明站内用户 ID / 角色 / 是否撞破
				var nonExistTotalFails int64
				nonExistIPFails := map[string]int64{}
				nonExistAccFails := map[string]int64{}
				nonExistUAs := map[string]struct{}{}
				var nonExistLastSeen time.Time
				nonExistPath := "/api/v1/auth/login"

				realAccs := make([]*accountAgg, 0, len(byAccount))
				for _, acc := range byAccount {
					if acc.userID > 0 {
						realAccs = append(realAccs, acc)
					} else {
						nonExistTotalFails += acc.totalFails
						nonExistAccFails[acc.email] += acc.totalFails
						for ip, c := range acc.ipFails {
							nonExistIPFails[ip] += c
						}
						for ua := range acc.uas {
							nonExistUAs[ua] = struct{}{}
						}
						if acc.lastFail.After(nonExistLastSeen) {
							nonExistLastSeen = acc.lastFail
						}
						if acc.samplePath != "" {
							nonExistPath = acc.samplePath
						}
					}
				}
				sort.Slice(realAccs, func(i, j int) bool {
					if (realAccs[i].role == "admin") != (realAccs[j].role == "admin") {
						return realAccs[i].role == "admin"
					}
					return realAccs[i].totalFails > realAccs[j].totalFails
				})

				for _, acc := range realAccs {
					isAdmin := acc.role == "admin"
					isInactive := isUserAccountInactive(acc.status, acc.deleted)
					statusLabel := userAccountStatusLabel(acc.status, acc.deleted)
					// 跳过普通活跃用户浏览器偶发输错密码后多次正常登录的情况（如自动填表/切代理反复登录）
					if !isAdmin && !isInactive && !acc.hasNonBrowserUA && len(acc.suspiciousWinIPs) == 0 && (acc.totalOK >= 2 || (acc.totalFails < 15 && len(acc.ipFails) <= 1)) {
						continue
					}
					realThresh := int64(10)
					if isAdmin {
						realThresh = 5
					}
					if acc.totalFails < realThresh {
						continue
					}

					topIPs, rawIPs := formatTopCountEntries(acc.ipFails, 6)
					uaList := sortedMapKeys(acc.uas, 4)
					uaSummary := strings.Join(uaList, "、")
					if uaSummary == "" {
						uaSummary = "未知客户端"
					}
					roleText := acc.role
					if roleText == "" {
						roleText = "user"
					}
					suspectedCompromised := len(acc.suspiciousWinIPs) > 0
					sev := SeverityWarning
					if isInactive && !isAdmin {
						sev = SeverityInfo
					} else if suspectedCompromised || (isAdmin && (acc.totalOK > 0 || acc.totalFails >= 15)) {
						sev = SeverityCritical
					} else if isAdmin || acc.totalFails >= 20 || len(acc.ipFails) >= 3 || acc.hasNonBrowserUA {
						sev = SeverityHigh
					}

					titlePrefix := "真实账号登录撞库"
					if isAdmin {
						titlePrefix = "真实管理员账号撞库"
					} else if isInactive {
						titlePrefix = "已禁用账号登录异常"
						if acc.deleted {
							titlePrefix = "已删除账号登录异常"
						}
					}
					statusSuffix := ""
					if statusLabel != "" {
						statusSuffix = " · " + statusLabel
					}
					title := fmt.Sprintf("%s：%s（#%d · %s%s）", titlePrefix, acc.email, acc.userID, roleText, statusSuffix)
					if isInactive && !isAdmin {
						title += fmt.Sprintf("【%s】", statusLabel)
					} else if suspectedCompromised {
						title += "【疑似已撞破】"
					}
					targetTag := fmt.Sprintf("%s (用户 #%d · %s%s · 失败 %d / 成功 %d)", acc.email, acc.userID, roleText, statusSuffix, acc.totalFails, acc.totalOK)
					denySnippet := buildNginxDenySnippet(rawIPs)
					summary := fmt.Sprintf(
						"共 %d 个来源 IP 对 %s 发起 %d 次失败登录（同期成功 %d 次，活跃 %d 分钟）；目标为本站账号 #%d（%s%s）；主要客户端：%s。",
						len(acc.ipFails), acc.samplePath, acc.totalFails, acc.totalOK, acc.activeMins, acc.userID, roleText, statusSuffix, uaSummary,
					)
					plainExplain := fmt.Sprintf("攻击目标 %s 是本站%s账号（User #%d）。", acc.email, roleText, acc.userID)
					if isInactive {
						if suspectedCompromised {
							plainExplain += fmt.Sprintf("该账号当前已处于「%s」状态（无法继续登录）；历史上同 IP（%s）曾在多次失败后出现 200 成功登录，已自动降级为提示留档。", statusLabel, strings.Join(acc.suspiciousWinIPs, ", "))
						} else {
							plainExplain += fmt.Sprintf("该账号当前已处于「%s」状态，无法被继续登录，已自动降级为提示留档。", statusLabel)
						}
					} else if suspectedCompromised {
						plainExplain += fmt.Sprintf("同一来源 IP（%s）在多次密码失败后出现 200 登录成功，存在极高撞破风险！", strings.Join(acc.suspiciousWinIPs, ", "))
					} else {
						plainExplain += "暂未观测到攻击 IP 撞破成功，但目标账号已暴露在撞库名单中。"
					}
					actionGuide := fmt.Sprintf("立即核查用户 #%d（%s）的近期登录记录与余额/Key 变动，强制改密并开启 2FA；封禁来源：%s", acc.userID, acc.email, denySnippet)
					if isInactive {
						actionGuide = fmt.Sprintf("账号 #%d 已%s；如尚未拉黑来源 IP，可按需封禁以防换号再试：%s", acc.userID, statusLabel, denySnippet)
					}
					appendAlert(ThreatAlert{
						Fingerprint:      "sub2_auth_real_account:" + acc.email,
						Category:         CategoryBruteForce,
						Severity:         sev,
						Title:            title,
						Summary:          summary,
						PlainExplain:     plainExplain,
						ActionGuide:      actionGuide,
						Target:           acc.email,
						TargetAccounts:   []string{targetTag},
						SourceIPs:        topIPs,
						SamplePath:       acc.samplePath,
						SampleUserAgent:  uaSummary,
						NginxDenySnippet: denySnippet,
						MetricValue:      float64(acc.totalFails),
						Threshold:        float64(realThresh),
						LastSeenAt:       acc.lastFail,
					})
				}

				// 2) 不存在的默认/字典账号盲扫（如 admin@sub2api.local / admin@example.com）：全部聚合成 1 张清晰总览卡，绝不逐 IP 刷屏
				if nonExistTotalFails >= 20 {
					topAccs, rawAccs := formatTopCountEntries(nonExistAccFails, 6)
					targetTags := make([]string, 0, len(topAccs))
					for idx, accName := range rawAccs {
						if idx >= 6 {
							break
						}
						targetTags = append(targetTags, fmt.Sprintf("%s (不存在 ×%d)", accName, nonExistAccFails[accName]))
					}
					topIPs, rawIPs := formatTopCountEntries(nonExistIPFails, 6)
					uaList := sortedMapKeys(nonExistUAs, 4)
					uaSummary := strings.Join(uaList, "、")
					if uaSummary == "" {
						uaSummary = "未知客户端"
					}
					denySnippet := buildNginxDenySnippet(rawIPs)
					leadEmail := "默认邮箱"
					if len(rawAccs) > 0 {
						leadEmail = rawAccs[0]
					}
					sev := SeverityInfo
					activeNow := !nonExistLastSeen.IsZero() && now.Sub(nonExistLastSeen) <= 2*time.Hour
					if activeNow && nonExistTotalFails >= 100 {
						sev = SeverityWarning
					}
					statusNote := ""
					if !activeNow && dur > 2*time.Hour {
						statusNote = "（已平息超 2 小时）"
					}
					title := fmt.Sprintf("不存在账号撞库盲扫（%s 等 %d 个目标 · %d 个来源 IP）", leadEmail, len(nonExistAccFails), len(nonExistIPFails))
					summary := fmt.Sprintf(
						"%s内共 %d 个来源 IP 对 %s 发起 %d 次失败登录，所撞账号均不存在于本站（成功 0 次）%s；Top 目标：%s；客户端：%s。",
						resp.WindowLabel, len(nonExistIPFails), nonExistPath, nonExistTotalFails, statusNote,
						strings.Join(topAccs[:min(len(topAccs), 3)], "、"), uaSummary,
					)
					appendAlert(ThreatAlert{
						Fingerprint:      "sub2_auth_nonexistent_spray",
						Category:         CategoryBruteForce,
						Severity:         sev,
						Title:            title,
						Summary:          summary,
						PlainExplain:     "公网自动化脚本正在盲猜默认管理员/常见邮箱字典（如 admin@sub2api.local），这些账号在本站均不存在，实际不可能撞破登录，无真实入侵风险；已聚合展示避免逐 IP 刷屏。",
						ActionGuide:      fmt.Sprintf("无需恐慌；如需减少日志开销，可在 Nginx/Cloudflare 封禁主要来源网段：%s（完整 IP 见「可疑攻击 IP 榜」）。", denySnippet),
						Target:           leadEmail,
						TargetAccounts:   targetTags,
						SourceIPs:        topIPs,
						SamplePath:       nonExistPath,
						SampleUserAgent:  uaSummary,
						NginxDenySnippet: denySnippet,
						MetricValue:      float64(nonExistTotalFails),
						Threshold:        20,
						LastSeenAt:       nonExistLastSeen,
					})
				}

				// 3) 写入可疑 IP 榜（每 IP 带精确撞击账号、真实命中数、路径与客户端 UA）& 检测令牌刷新洪水
				refreshFloodThresh := scaleThresholdInt(policy.BruteForce401Threshold*4, dur)
				ipList := make([]*ipAuthAgg, 0, len(byIP))
				for _, ipSt := range byIP {
					ipList = append(ipList, ipSt)
				}
				sort.Slice(ipList, func(i, j int) bool {
					if len(ipList[i].matchedUsers) != len(ipList[j].matchedUsers) {
						return len(ipList[i].matchedUsers) > len(ipList[j].matchedUsers)
					}
					return ipList[i].loginFails > ipList[j].loginFails
				})

				for _, ipSt := range ipList {
					refreshAvgPerMin := float64(ipSt.refreshFails)
					if ipSt.refreshActiveMins > 0 {
						refreshAvgPerMin = float64(ipSt.refreshFails) / float64(ipSt.refreshActiveMins)
					}
					isRefreshFlood := ipSt.refreshFails >= refreshFloodThresh && refreshAvgPerMin >= 10
					hitsReal := len(ipSt.matchedUsers) > 0
					isNotableRealIP := hitsReal && ((!isLikelyBrowserUA(ipSt.sampleUA) && ipSt.loginFails >= 5) || (ipSt.loginFails >= 12 && ipSt.loginFails > ipSt.loginOK*2) || (ipSt.loginFails >= 8 && ipSt.loginOK == 0))
					isNotableSprayIP := !hitsReal && ipSt.loginFails >= 15
					if !isRefreshFlood && !isNotableRealIP && !isNotableSprayIP {
						continue
					}

					// 为每个 IP 生成清晰的目标账号摘要（最多 5 个）
					sort.Slice(ipSt.targetDetails, func(i, j int) bool {
						if (ipSt.targetDetails[i].userID > 0) != (ipSt.targetDetails[j].userID > 0) {
							return ipSt.targetDetails[i].userID > 0
						}
						return ipSt.targetDetails[i].loginFails > ipSt.targetDetails[j].loginFails
					})
					accTags := make([]string, 0, min(len(ipSt.targetDetails), 5))
					for idx, td := range ipSt.targetDetails {
						if idx >= 5 {
							break
						}
						em := td.email
						if em == "" {
							em = "(空邮箱)"
						}
						if td.userID > 0 {
							roleTag := td.role
							if roleTag == "" {
								roleTag = "user"
							}
							stTag := userAccountStatusLabel(td.status, td.deleted)
							if stTag != "" {
								roleTag += "·" + stTag
							}
							if td.loginOK > 0 {
								accTags = append(accTags, fmt.Sprintf("%s (#%d·%s 败%d/成%d)", em, td.userID, roleTag, td.loginFails, td.loginOK))
							} else {
								accTags = append(accTags, fmt.Sprintf("%s (#%d·%s ×%d)", em, td.userID, roleTag, td.loginFails))
							}
						} else {
							accTags = append(accTags, fmt.Sprintf("%s (不存在 ×%d)", em, td.loginFails))
						}
					}

					item := getIP(ipSt.ip)
					if item != nil {
						if isNotableRealIP || isNotableSprayIP {
							item.Auth401Hits += ipSt.loginFails
							item.LoginSuccessHits += ipSt.loginOK
							item.MatchedUserCount += int64(len(ipSt.matchedUsers))
							item.DisabledTargetCount += int64(len(ipSt.disabledUsers))
							item.TargetAccounts = mergeUniqueStrings(item.TargetAccounts, accTags)
							if ipSt.activeMins > item.ActiveMinutes {
								item.ActiveMinutes = ipSt.activeMins
							}
							if item.SamplePath == "" {
								item.SamplePath = ipSt.samplePath
							}
							if item.SampleUserAgent == "" {
								item.SampleUserAgent = shortUALabel(ipSt.sampleUA)
							}
							if hitsReal {
								addIPReason(item, fmt.Sprintf("撞击站内真实账号 %d 个（失败 %d 次）", len(ipSt.matchedUsers), ipSt.loginFails))
							} else {
								addIPReason(item, fmt.Sprintf("盲扫不存在账号 %d 次 (%s)", ipSt.loginFails, shortUALabel(ipSt.sampleUA)))
							}
						}
						if isRefreshFlood {
							item.Auth401Hits += ipSt.refreshFails
							addIPReason(item, fmt.Sprintf("令牌刷新接口高频失败 %d 次（均值 %.1f 次/分）", ipSt.refreshFails, refreshAvgPerMin))
						}
						if ipSt.lastFail.After(item.LastSeenAt) {
							item.LastSeenAt = ipSt.lastFail
						}
					}

					if isRefreshFlood {
						appendAlert(ThreatAlert{
							Fingerprint:      "sub2_refresh_flood:" + ipSt.ip,
							Category:         CategoryBruteForce,
							Severity:         SeverityWarning,
							Title:            fmt.Sprintf("令牌刷新接口异常洪水 (%s)", ipSt.ip),
							Summary:          fmt.Sprintf("IP %s 触发 auth.token.refresh 失败 %d 次（均值 %.1f 次/分，阈值 %d）。", ipSt.ip, ipSt.refreshFails, refreshAvgPerMin, refreshFloodThresh),
							PlainExplain:     "某客户端或脚本卡死在高频死循环刷新失效令牌，可能消耗认证入口资源。",
							ActionGuide:      fmt.Sprintf("如非已知客户端异常，建议临时限流或封禁 %s。", ipSt.ip),
							Target:           ipSt.ip,
							SourceIPs:        []string{fmt.Sprintf("%s (×%d)", ipSt.ip, ipSt.refreshFails)},
							SamplePath:       "/api/v1/auth/refresh",
							SampleUserAgent:  shortUALabel(ipSt.sampleUA),
							NginxDenySnippet: fmt.Sprintf("deny %s;", ipSt.ip),
							MetricValue:      float64(ipSt.refreshFails),
							Threshold:        float64(refreshFloodThresh),
							LastSeenAt:       ipSt.lastFail,
						})
					}
				}
			}
		}
		cancel()

		// 最近后台高危管理操作
		qCtx2, cancel2 := context.WithTimeout(ctx, qTimeout)
		arows, err2 := db.QueryContext(qCtx2, `
			SELECT COALESCE(actor_email, ''), COALESCE(action, ''), COALESCE(path, ''),
			       COALESCE(client_ip, ''), COALESCE(status_code, 0), created_at
			FROM audit_logs
			WHERE created_at >= $1
			  AND (action LIKE 'admin.%' OR action = 'keys.delete')
			ORDER BY created_at DESC
			LIMIT 25`, since)
		if err2 == nil {
			var deleteCount int64
			for arows.Next() {
				var actor, action, path, ip string
				var code int
				var created time.Time
				if err := arows.Scan(&actor, &action, &path, &ip, &code, &created); err != nil {
					continue
				}
				if action == "keys.delete" {
					deleteCount++
				}
				resp.AdminAudits = append(resp.AdminAudits, AdminAuditItem{
					ActorMasked: maskEmail(actor),
					Action:      action,
					Path:        path,
					ClientIP:    ip,
					StatusCode:  code,
					PlainLabel:  explainAuditAction(action),
					CreatedAt:   created,
				})
			}
			arowsErr := arows.Err()
			arows.Close()
			if arowsErr != nil {
				if e.log != nil {
					e.log.Warn("query audit_logs admin rows", "err", arowsErr)
				}
			} else if deleteCount >= 20 && dur <= 24*time.Hour {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_mass_key_delete",
					Category:     CategoryAdminAudit,
					Severity:     SeverityWarning,
					Title:        fmt.Sprintf("窗口内高频删除 API Key (%d 次)", deleteCount),
					Summary:      "短时间内发生大量 keys.delete 动作，需核对是否为脚本自动化操作或账号被盗删 Key。",
					PlainExplain: "正常个人用户很少一小时删几十个 Key；如果数量暴增，可能是有人盗号清理现场或客户端故障。",
					ActionGuide:  "在下方「后台高危审计」确认操作人与来源 IP 是否可信。",
					Target:       "keys.delete",
					MetricValue:  float64(deleteCount),
					Threshold:    20,
					LastSeenAt:   now,
				})
			}
		}
		cancel2()
	}

}

func (e *Engine) detectSub2Registrations(sc *sub2ScanContext) {
	ctx, db, since, now, dur, qTimeout := sc.ctx, sc.db, sc.since, sc.now, sc.dur, sc.qTimeout
	has, policy, resp := sc.has, sc.policy, sc.resp
	isTrustedIP, getIP, addIPReason, appendAlert := sc.isTrustedIP, sc.getIP, sc.addIPReason, sc.appendAlert
	_, _, _, _, _, _, _, _, _, _, _, _, _ = ctx, db, since, now, dur, qTimeout, has, policy, resp, isTrustedIP, getIP, addIPReason, appendAlert
	// D. 恶意注册与批量小号注册 (users)
	if has["users"] {
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, `
			SELECT COALESCE(email, ''), created_at
			FROM users
			WHERE created_at >= $1 AND deleted_at IS NULL
			ORDER BY created_at DESC
			LIMIT 500`, since)
		if err == nil {
			domainGroups := map[string][]struct {
				masked string
				at     time.Time
			}{}
			prefixGroups := map[string][]struct {
				masked string
				at     time.Time
			}{}
			var totalNew int64
			for rows.Next() {
				var email string
				var created time.Time
				if err := rows.Scan(&email, &created); err != nil {
					continue
				}
				totalNew++
				parts := strings.Split(strings.ToLower(strings.TrimSpace(email)), "@")
				if len(parts) != 2 {
					continue
				}
				local, domain := parts[0], parts[1]
				masked := maskEmail(email)
				domainGroups[domain] = append(domainGroups[domain], struct {
					masked string
					at     time.Time
				}{masked: masked, at: created})
				prefix := normalizeRegistrationPrefix(local)
				if len(prefix) >= 4 {
					prefixGroups[prefix] = append(prefixGroups[prefix], struct {
						masked string
						at     time.Time
					}{masked: masked, at: created})
				}
			}
			rowsErr := rows.Err()
			rows.Close()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query users registration rows", "err", rowsErr)
				}
			} else {
				commonDomainThresh := policy.BulkRegisterDomainThreshold * 2
				customDomainThresh := policy.BulkRegisterDomainThreshold
				prefixThresh := policy.BulkRegisterPrefixThreshold
				switch {
				case dur > 7*24*time.Hour:
					commonDomainThresh = max(commonDomainThresh*20, 200)
					customDomainThresh = max(customDomainThresh*5, 25)
					prefixThresh = max(prefixThresh*3, 12)
				case dur > 24*time.Hour:
					commonDomainThresh = max(commonDomainThresh*8, 80)
					customDomainThresh = max(customDomainThresh*3, 15)
					prefixThresh = max(prefixThresh*2, 8)
				case dur > 6*time.Hour:
					commonDomainThresh = max(commonDomainThresh*3, 30)
					customDomainThresh = max(customDomainThresh+3, 8)
					prefixThresh = max(prefixThresh+2, 6)
				}
				for domain, members := range domainGroups {
					effectiveThresh := customDomainThresh
					if isCommonMailProvider(domain) {
						effectiveThresh = commonDomainThresh
					}
					if int64(len(members)) < effectiveThresh {
						continue
					}
					samples := make([]string, 0, 4)
					for i := 0; i < len(members) && i < 4; i++ {
						samples = append(samples, members[i].masked)
					}
					latest := members[0].at
					resp.BulkRegistrations = append(resp.BulkRegistrations, BulkRegisterCluster{
						ClusterType:  "domain",
						Pattern:      "@" + domain,
						AccountCount: int64(len(members)),
						SampleEmails: samples,
						PlainExplain: fmt.Sprintf("同一邮箱域名 @%s 在%s内集中注册了 %d 个新账号，极可能是脚本接码/自建域名批量薅注册赠金。", domain, resp.WindowLabel, len(members)),
						Severity:     SeverityHigh,
						LatestAt:     latest,
					})
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_bulk_reg_domain:" + domain,
						Category:     CategoryBulkRegister,
						Severity:     SeverityHigh,
						Title:        fmt.Sprintf("疑似同域批量注册薅羊毛 (@%s · %d 个)", domain, len(members)),
						Summary:      fmt.Sprintf("域名 @%s 在 %s 内批量注册 %d 个新号（阈值 %d）。", domain, resp.WindowLabel, len(members), effectiveThresh),
						PlainExplain: "黑产喜欢自己解析一个域名生成无限个别名邮箱（xxx@abc.xyz），写脚本批量注册领免费试用额度。",
						ActionGuide:  "在 Sub2API 开启注册邮箱白名单或人机验证（Turnstile），并核查这批账号的赠金余额。",
						Target:       "@" + domain,
						MetricValue:  float64(len(members)),
						Threshold:    float64(effectiveThresh),
						LastSeenAt:   latest,
					})
				}

				for prefix, members := range prefixGroups {
					if int64(len(members)) < prefixThresh {
						continue
					}
					samples := make([]string, 0, 4)
					for i := 0; i < len(members) && i < 4; i++ {
						samples = append(samples, members[i].masked)
					}
					latest := members[0].at
					resp.BulkRegistrations = append(resp.BulkRegistrations, BulkRegisterCluster{
						ClusterType:  "prefix",
						Pattern:      prefix + "*",
						AccountCount: int64(len(members)),
						SampleEmails: samples,
						PlainExplain: fmt.Sprintf("发现高度相似前缀 %s*** 批量注册了 %d 个小号（典型机器递增编号注册特征）。", prefix, len(members)),
						Severity:     SeverityHigh,
						LatestAt:     latest,
					})
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_bulk_reg_prefix:" + prefix,
						Category:     CategoryBulkRegister,
						Severity:     SeverityHigh,
						Title:        fmt.Sprintf("发现递增前缀批量注册小号 (%s* · %d 个)", prefix, len(members)),
						Summary:      fmt.Sprintf("同规律前缀账号在 %s 内新增 %d 个（阈值 %d），疑似自动注册机。", resp.WindowLabel, len(members), prefixThresh),
						PlainExplain: "例如 bot001@、bot002@、bot003@... 这种规律性非常强的邮箱，几乎百分之百是自动注册机在刷号。",
						ActionGuide:  "立即在 Sub2API 注册设置中开启 Cloudflare Turnstile 验证码与同 IP 注册频率限制。",
						Target:       prefix + "*",
						MetricValue:  float64(len(members)),
						Threshold:    float64(prefixThresh),
						LastSeenAt:   latest,
					})
				}
			}
			_ = totalNew
		}
		cancel()
	}

}
