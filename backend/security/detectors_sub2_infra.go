package security

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

type sub2ScanContext struct {
	ctx         context.Context
	db          *sql.DB
	since       time.Time
	now         time.Time
	dur         time.Duration
	qTimeout    time.Duration
	has         map[string]bool
	policy      SecurityPolicy
	resp        *OverviewResponse
	isTrustedIP func(string) bool
	getIP       func(string) *SuspiciousIPItem
	addIPReason func(*SuspiciousIPItem, string)
	appendAlert func(ThreatAlert)
}

func (e *Engine) collectSub2Risks(
	ctx context.Context,
	db *sql.DB,
	since, now time.Time,
	dur time.Duration,
	policy SecurityPolicy,
	resp *OverviewResponse,
	isTrustedIP func(string) bool,
	getIP func(string) *SuspiciousIPItem,
	addIPReason func(*SuspiciousIPItem, string),
	appendAlert func(ThreatAlert),
) {
	checkTables := []string{
		"ops_system_metrics",
		"ops_ingress_reject_aggregates",
		"audit_logs",
		"users",
		"api_keys",
		"redeem_codes",
		"payment_orders",
		"payment_audit_logs",
		"usage_logs",
	}
	has := resolveSub2Tables(ctx, db, checkTables)
	for _, tbl := range checkTables {
		if has[tbl] {
			resp.Capabilities.AvailableTables = append(resp.Capabilities.AvailableTables, tbl)
		} else {
			resp.Capabilities.MissingTables = append(resp.Capabilities.MissingTables, tbl)
		}
	}
	sc := &sub2ScanContext{
		ctx:         ctx,
		db:          db,
		since:       since,
		now:         now,
		dur:         dur,
		qTimeout:    sub2QueryTimeout(dur),
		has:         has,
		policy:      policy,
		resp:        resp,
		isTrustedIP: isTrustedIP,
		getIP:       getIP,
		addIPReason: addIPReason,
		appendAlert: appendAlert,
	}
	e.detectSub2InfraMetrics(sc)
	e.detectSub2IngressRejects(sc)
	e.detectSub2AuditAndLogins(sc)
	e.detectSub2Registrations(sc)
	e.detectSub2FundAnomalies(sc)
	e.detectSub2PaymentAnomalies(sc)
	e.detectSub2UsageAnomalies(sc)
}

func (e *Engine) detectSub2InfraMetrics(sc *sub2ScanContext) {
	ctx, db, since, now, dur, qTimeout := sc.ctx, sc.db, sc.since, sc.now, sc.dur, sc.qTimeout
	has, policy, resp := sc.has, sc.policy, sc.resp
	isTrustedIP, getIP, addIPReason, appendAlert := sc.isTrustedIP, sc.getIP, sc.addIPReason, sc.appendAlert
	_, _, _, _, _, _, _, _, _, _, _, _, _ = ctx, db, since, now, dur, qTimeout, has, policy, resp, isTrustedIP, getIP, addIPReason, appendAlert
	// A. 服务器资源与基础设施异常 (ops_system_metrics)
	if has["ops_system_metrics"] {
		var sampledAt sql.NullTime
		var cpu, mem, qps sql.NullFloat64
		var dbOK, redisOK sql.NullBool
		var dbWait, qDepth, goroutines sql.NullInt64
		var u429, u529 sql.NullInt64

		err := queryRowTimeout(ctx, db, `
			SELECT created_at, cpu_usage_percent, memory_usage_percent, db_ok, redis_ok,
			       db_conn_waiting, concurrency_queue_depth, goroutine_count, qps,
			       upstream_429_count, upstream_529_count
			FROM ops_system_metrics
			WHERE created_at >= $1
			ORDER BY created_at DESC
			LIMIT 1`,
			[]any{now.Add(-5 * time.Minute)},
			&sampledAt, &cpu, &mem, &dbOK, &redisOK, &dbWait, &qDepth, &goroutines, &qps, &u429, &u529,
		)
		if err == nil && sampledAt.Valid {
			t := sampledAt.Time
			resp.ServerHealth.SampledAt = &t
			resp.ServerHealth.CPUUsagePercent = cpu.Float64
			resp.ServerHealth.MemoryUsagePercent = mem.Float64
			resp.ServerHealth.DBOK = !dbOK.Valid || dbOK.Bool
			resp.ServerHealth.RedisOK = !redisOK.Valid || redisOK.Bool
			resp.ServerHealth.DBConnWaiting = int(dbWait.Int64)
			resp.ServerHealth.ConcurrencyQueueDepth = int(qDepth.Int64)
			resp.ServerHealth.GoroutineCount = int(goroutines.Int64)
			resp.ServerHealth.QPS = qps.Float64
			resp.ServerHealth.Upstream429Count = u429.Int64
			resp.ServerHealth.Upstream529Count = u529.Int64
			resp.ServerHealth.Healthy = resp.ServerHealth.DBOK && resp.ServerHealth.RedisOK &&
				cpu.Float64 < policy.CPUPercentThreshold && mem.Float64 < policy.MemoryPercentThreshold

			if !resp.ServerHealth.DBOK || !resp.ServerHealth.RedisOK {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_infra_down",
					Category:     CategoryServerAnomaly,
					Severity:     SeverityCritical,
					Title:        "Sub2API 数据库或 Redis 健康异常",
					Summary:      fmt.Sprintf("db_ok=%v, redis_ok=%v", resp.ServerHealth.DBOK, resp.ServerHealth.RedisOK),
					PlainExplain: "数据库或 Redis 缓存掉线/卡顿，这会直接导致全站登录失效、无法扣费、所有 API 请求返回 500。",
					ActionGuide:  "立即 SSH 到主站服务器执行 docker ps 与 docker logs 检查 PostgreSQL 和 Redis 容器状态及磁盘空间。",
					Target:       "Sub2API Core",
					MetricValue:  1,
					Threshold:    1,
					LastSeenAt:   t,
				})
			}
			if cpu.Float64 >= policy.CPUPercentThreshold {
				sev := SeverityHigh
				if cpu.Float64 >= 95 {
					sev = SeverityCritical
				}
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_cpu_high",
					Category:     CategoryServerAnomaly,
					Severity:     sev,
					Title:        fmt.Sprintf("服务器 CPU 持续飙高 (%.1f%%)", cpu.Float64),
					Summary:      fmt.Sprintf("当前 CPU 使用率 %.1f%%，超过警戒阈值 %.1f%%。", cpu.Float64, policy.CPUPercentThreshold),
					PlainExplain: "CPU 跑满通常要么是遭到高频 CC 洪水攻击，要么是并发流式转发太多、数据库慢查询拖垮了机器。",
					ActionGuide:  "查看本页「可疑攻击 IP 榜」确认是否被刷流量，必要时开启 Cloudflare 质询 / 五秒盾。",
					Target:       "CPU",
					MetricValue:  cpu.Float64,
					Threshold:    policy.CPUPercentThreshold,
					LastSeenAt:   t,
				})
			}
			if mem.Float64 >= policy.MemoryPercentThreshold {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_mem_high",
					Category:     CategoryServerAnomaly,
					Severity:     SeverityHigh,
					Title:        fmt.Sprintf("服务器内存占用过高 (%.1f%%)", mem.Float64),
					Summary:      fmt.Sprintf("当前内存 %.1f%%（阈值 %.1f%%），存在 OOM 强杀风险。", mem.Float64, policy.MemoryPercentThreshold),
					PlainExplain: "内存快耗尽时 Linux 系统会直接杀掉最耗内存的容器（通常是数据库或 Sub2API），导致整站闪断重启。",
					ActionGuide:  "检查是否有超长上下文流式堆积或日志未限制大小，必要时适当扩容内存或重启释放内存泄漏。",
					Target:       "Memory",
					MetricValue:  mem.Float64,
					Threshold:    policy.MemoryPercentThreshold,
					LastSeenAt:   t,
				})
			}
			if int(qDepth.Int64) >= policy.QueueDepthThreshold || int(dbWait.Int64) >= policy.DBWaitingThreshold {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_queue_congestion",
					Category:     CategoryServerAnomaly,
					Severity:     SeverityWarning,
					Title:        fmt.Sprintf("请求并发排队/数据库连接阻塞 (队列 %d, DB等待 %d)", qDepth.Int64, dbWait.Int64),
					Summary:      "主站处理池出现积压，用户端会感到首字极慢甚至 504 超时。",
					PlainExplain: "大白话就是同时进来太多请求，账号并发坑位或数据库连接不够用了，请求只能在门口排队等待。",
					ActionGuide:  "检查是否遭遇单一 IP 疯狂刷接口，或查看上游账号池是不是大量被 429 冷却导致坑位变少。",
					Target:       "Concurrency Queue",
					MetricValue:  float64(qDepth.Int64),
					Threshold:    float64(policy.QueueDepthThreshold),
					LastSeenAt:   t,
				})
			}
			if qps.Float64 >= policy.QPSAnomalyThreshold {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_qps_spike",
					Category:     CategoryDDoSFlood,
					Severity:     SeverityHigh,
					Title:        fmt.Sprintf("检测到高并发流量冲击 (当前 QPS %.1f)", qps.Float64),
					Summary:      fmt.Sprintf("瞬时每秒请求 %.1f 次（阈值 %.1f），伴随上游 429:%d / 529:%d。", qps.Float64, policy.QPSAnomalyThreshold, u429.Int64, u529.Int64),
					PlainExplain: "每秒请求量突然高于平时正常水位，可能是有人在用脚本高并发压测你的站、或者大客户突发跑批。",
					ActionGuide:  "去下方「可疑攻击 IP 榜」和「Key 盗刷复用」确认是否为异常脚本，可针对高频 IP 限流或临时停用异常 Key。",
					Target:       "Gateway QPS",
					MetricValue:  qps.Float64,
					Threshold:    policy.QPSAnomalyThreshold,
					LastSeenAt:   t,
				})
			}
		}
	}

}

func (e *Engine) detectSub2IngressRejects(sc *sub2ScanContext) {
	ctx, db, since, now, dur, qTimeout := sc.ctx, sc.db, sc.since, sc.now, sc.dur, sc.qTimeout
	has, policy, resp := sc.has, sc.policy, sc.resp
	isTrustedIP, getIP, addIPReason, appendAlert := sc.isTrustedIP, sc.getIP, sc.addIPReason, sc.appendAlert
	_, _, _, _, _, _, _, _, _, _, _, _, _ = ctx, db, since, now, dur, qTimeout, has, policy, resp, isTrustedIP, getIP, addIPReason, appendAlert
	// B. 入口拒绝聚合：DDoS 洪水 / 无效 Key 探测 / 停用 Key / 无鉴权探活 / 删除资源撞库 (ops_ingress_reject_aggregates)
	if has["ops_ingress_reject_aggregates"] {
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, `
			SELECT COALESCE(host(client_ip)::text, ''),
			       COALESCE(reject_reason, ''),
			       COALESCE(route_family, ''),
			       SUM(request_count)::bigint AS cnt,
			       COUNT(DISTINCT bucket_start)::bigint AS active_mins,
			       MAX(request_count)::bigint AS max_bucket_cnt,
			       COUNT(DISTINCT NULLIF(api_key_id, 0))::bigint AS distinct_keys,
			       COUNT(DISTINCT NULLIF(user_id, 0))::bigint AS distinct_users,
			       MAX(last_seen) AS latest
			FROM ops_ingress_reject_aggregates
			WHERE bucket_start >= $1 AND client_ip IS NOT NULL
			GROUP BY 1, 2, 3
			ORDER BY cnt DESC
			LIMIT 120`, since)
		if err == nil {
			type ipRejectStat struct {
				total           int64
				invalidKey      int64
				onlyInvalid     int64
				disabledKey     int64
				missingKey      int64
				deletedGrp      int64
				groupDeleted    int64
				modelNotAllowed int64
				activeMins      int64
				peakPerMin      int64
				distinctKeys    int64
				distinctUsers   int64
				routeSet        map[string]bool
				lastSeen        time.Time
			}
			perIP := map[string]*ipRejectStat{}
			var deletedProbeTotal int64
			for rows.Next() {
				var ip, reason, family string
				var cnt, activeMins, maxBucket, distinctKeys, distinctUsers int64
				var latest sql.NullTime
				if err := rows.Scan(&ip, &reason, &family, &cnt, &activeMins, &maxBucket, &distinctKeys, &distinctUsers, &latest); err != nil {
					continue
				}
				st := perIP[ip]
				if st == nil {
					st = &ipRejectStat{routeSet: map[string]bool{}}
					perIP[ip] = st
				}
				st.total += cnt
				if activeMins > st.activeMins {
					st.activeMins = activeMins
				}
				if maxBucket > st.peakPerMin {
					st.peakPerMin = maxBucket
				}
				if distinctKeys > st.distinctKeys {
					st.distinctKeys = distinctKeys
				}
				if distinctUsers > st.distinctUsers {
					st.distinctUsers = distinctUsers
				}
				if trimmedFam := strings.TrimSpace(family); trimmedFam != "" {
					st.routeSet[trimmedFam] = true
				}
				if latest.Valid && latest.Time.After(st.lastSeen) {
					st.lastSeen = latest.Time
				}
				switch reason {
				case "invalid_api_key":
					st.invalidKey += cnt
					st.onlyInvalid += cnt
				case "api_key_disabled":
					st.invalidKey += cnt
					st.disabledKey += cnt
				case "api_key_required":
					st.invalidKey += cnt
					st.missingKey += cnt
				case "group_deleted":
					st.deletedGrp += cnt
					st.groupDeleted += cnt
					deletedProbeTotal += cnt
				case "model_not_allowed":
					st.deletedGrp += cnt
					st.modelNotAllowed += cnt
					deletedProbeTotal += cnt
				}
			}
			rowsErr := rows.Err()
			rows.Close()
			cancel()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query ops_ingress_reject_aggregates rows", "err", rowsErr)
				}
			} else {
				candidateIPs := make([]string, 0, len(perIP))
				for ip, st := range perIP {
					if (st.total < 20 && st.invalidKey < 15) || (isTrustedIP != nil && isTrustedIP(ip)) {
						continue
					}
					candidateIPs = append(candidateIPs, ip)
				}
				// 精确计算候选 IP 在所有路径族合并后的单分钟真实峰值与活跃分钟数
				if len(candidateIPs) > 0 {
					enrichIngressBucketPeaks(ctx, db, since, qTimeout, candidateIPs, func(ip string, activeMins, peakPerMin int64) {
						if st := perIP[ip]; st != nil {
							if activeMins > 0 {
								st.activeMins = activeMins
							}
							if peakPerMin > 0 {
								st.peakPerMin = peakPerMin
							}
						}
					})
				}
				// 批量补充当前窗口与近 30 天历史正常调用记录及 ops_error_logs 的 Key 前缀/已删 Key 归属
				windowUsageByIP := map[string]int64{}
				histUsageByIP := map[string]int64{}
				if has["usage_logs"] && len(candidateIPs) > 0 {
					windowUsageByIP = fetchHistoricalUsageByIPs(ctx, db, since, qTimeout, candidateIPs)
					if dur >= 30*24*time.Hour {
						histUsageByIP = windowUsageByIP
					} else {
						histUsageByIP = fetchHistoricalUsageByIPs(ctx, db, now.Add(-30*24*time.Hour), qTimeout, candidateIPs)
					}
				}
				keyEvidenceByIP := map[string]ipKeyErrorEvidence{}
				if len(candidateIPs) > 0 {
					keyEvidenceByIP = fetchKeyErrorEvidenceByIPs(ctx, db, since, qTimeout, candidateIPs)
				}
				rejectAccountsByIP := map[string][]string{}
				if len(candidateIPs) > 0 {
					rejectAccountsByIP = fetchIngressRejectAccountsByIPs(ctx, db, since, qTimeout, candidateIPs, has["users"], has["api_keys"])
				}
				auditUsersByIP := map[string]ipAuditUserEvidence{}
				if has["audit_logs"] && len(candidateIPs) > 0 {
					auditUsersByIP = fetchKnownAuditUsersByIPs(ctx, db, qTimeout, candidateIPs, has["users"])
				}

				invalidThresh := scaleThresholdInt(policy.InvalidKeyRejectThreshold, dur)
				burstThresh := scaleThresholdInt(policy.IPBurstRequestsThreshold, dur)
				deletedProbeThresh := scaleThresholdInt(200, dur)
				deletedProbeTotal = 0

				for ip, st := range perIP {
					if st.total < 20 && st.invalidKey < 15 {
						continue
					}
					if isTrustedIP != nil && isTrustedIP(ip) {
						continue
					}
					routes := make([]string, 0, len(st.routeSet))
					for r := range st.routeSet {
						routes = append(routes, r)
					}
					sort.Strings(routes)
					winUsage := windowUsageByIP[ip]
					histUsage := histUsageByIP[ip]
					keyEv := keyEvidenceByIP[ip]
					auditEv := auditUsersByIP[ip]
					distinctKeys := st.distinctKeys
					if keyEv.distinctKeyPrefixes > distinctKeys {
						distinctKeys = keyEv.distinctKeyPrefixes
					}

					// 已验证的正常付费/活跃老客户偶发少量配置偏差（如缺 Key、旧分组、失效旧设备）不报攻击也不入可疑榜
					if isBenignRegularClientReject(st.total, st.peakPerMin, distinctKeys, winUsage, histUsage, burstThresh) {
						continue
					}

					probeItem := &SuspiciousIPItem{
						ClientIP:            ip,
						RejectHits:          st.total,
						InvalidKeyHits:      st.invalidKey,
						DisabledKeyHits:     st.disabledKey,
						MissingKeyHits:      st.missingKey,
						DistinctKeyCount:    distinctKeys,
						DistinctUserCount:   st.distinctUsers,
						DeletedKeyHits:      keyEv.deletedKeyHits,
						ActiveMinutes:       st.activeMins,
						PeakHitsPerMin:      st.peakPerMin,
						HistoricalUsage30d:  histUsage,
						UsageRequests:       winUsage,
						RouteFamilies:       routes,
						KnownAuditUsers:     auditEv.activeUsers,
						GroupDeletedHits:    st.groupDeleted,
						ModelNotAllowedHits: st.modelNotAllowed,
						LastSeenAt:          st.lastSeen,
					}
					verdictKind, verdictLabel, verdictHint := buildIPSuspicionVerdict(probeItem)

					// 仅真正具备爆发速率或多 Key 枚举的恶意行为才触发爆破/洪水告警；
					// 若 IP 在 audit_logs 有活跃老客户后台登录记录，高频突刺单独标为「关联老客户 IP 高频报错（慎封）」，避免误封；
					// 低速匀速失效脚本（1-4 次/分）高累计时仅收入可疑 IP 榜作降噪参考，不误报爆破或严重 DDoS。
					isRealKeyBrute := verdictKind == "key_brute_force" && st.invalidKey >= policy.InvalidKeyRejectThreshold
					isKnownClientBurst := verdictKind == "old_client_burst" && st.invalidKey >= policy.InvalidKeyRejectThreshold
					isRealFlood := st.total >= burstThresh && st.peakPerMin >= 30
					isModelEnum := st.modelNotAllowed >= 30 || (st.groupDeleted >= invalidThresh && winUsage == 0 && histUsage == 0 && st.peakPerMin >= 10)
					isNotableNoise := st.total >= invalidThresh

					if st.modelNotAllowed > 0 {
						deletedProbeTotal += st.modelNotAllowed
					}
					if st.groupDeleted > 0 && winUsage == 0 && histUsage == 0 && (st.peakPerMin >= 10 || st.groupDeleted >= invalidThresh) {
						deletedProbeTotal += st.groupDeleted
					}

					if !isRealKeyBrute && !isKnownClientBurst && !isRealFlood && !isModelEnum && !isNotableNoise {
						continue
					}

					item := getIP(ip)
					if item != nil {
						item.RejectHits += st.total
						item.InvalidKeyHits += st.invalidKey
						item.DisabledKeyHits += st.disabledKey
						item.MissingKeyHits += st.missingKey
						if distinctKeys > item.DistinctKeyCount {
							item.DistinctKeyCount = distinctKeys
						}
						if st.distinctUsers > item.DistinctUserCount {
							item.DistinctUserCount = st.distinctUsers
						}
						item.DeletedKeyHits += keyEv.deletedKeyHits
						if st.activeMins > item.ActiveMinutes {
							item.ActiveMinutes = st.activeMins
						}
						if st.peakPerMin > item.PeakHitsPerMin {
							item.PeakHitsPerMin = st.peakPerMin
						}
						if winUsage > item.UsageRequests {
							item.UsageRequests = winUsage
						}
						if histUsage > item.HistoricalUsage30d {
							item.HistoricalUsage30d = histUsage
						}
						if len(routes) > 0 {
							item.RouteFamilies = mergeUniqueStrings(item.RouteFamilies, routes)
						}
						if accs := rejectAccountsByIP[ip]; len(accs) > 0 {
							item.TargetAccounts = mergeUniqueStrings(item.TargetAccounts, accs)
						}
						if len(keyEv.sampleTargets) > 0 {
							item.TargetAccounts = mergeUniqueStrings(item.TargetAccounts, keyEv.sampleTargets)
						}
						if len(auditEv.disabledUsers) > 0 {
							item.TargetAccounts = mergeUniqueStrings(item.TargetAccounts, auditEv.disabledUsers)
						}
						if len(auditEv.activeUsers) > 0 {
							item.KnownAuditUsers = mergeUniqueStrings(item.KnownAuditUsers, auditEv.activeUsers)
						}
						if item.SamplePath == "" && keyEv.samplePath != "" {
							item.SamplePath = keyEv.samplePath
						}
						if item.SampleUserAgent == "" && keyEv.sampleUA != "" {
							item.SampleUserAgent = keyEv.sampleUA
						}
						item.GroupDeletedHits += st.groupDeleted
						item.ModelNotAllowedHits += st.modelNotAllowed
						if st.lastSeen.After(item.LastSeenAt) {
							item.LastSeenAt = st.lastSeen
						}
						if st.onlyInvalid >= invalidThresh || isRealKeyBrute || isKnownClientBurst {
							addIPReason(item, fmt.Sprintf("无效 Key 请求 %d 次（峰值 %d/分）", st.onlyInvalid, st.peakPerMin))
						} else if st.invalidKey >= invalidThresh {
							switch {
							case st.disabledKey >= st.missingKey && st.disabledKey > 0:
								addIPReason(item, fmt.Sprintf("已停用 Key 请求 %d 次", st.disabledKey))
							case st.missingKey > 0 && st.onlyInvalid == 0 && st.disabledKey == 0:
								addIPReason(item, fmt.Sprintf("未携带 Key 请求 %d 次", st.missingKey))
							default:
								addIPReason(item, fmt.Sprintf("无效/停用 Key 请求 %d 次", st.invalidKey))
							}
						}
						if isRealFlood {
							addIPReason(item, fmt.Sprintf("网关拒绝洪水 %d 次（峰值 %d/分）", st.total, st.peakPerMin))
						}
						if isModelEnum {
							addIPReason(item, fmt.Sprintf("废弃分组/非法模型探测 %d 次", st.deletedGrp))
						}
					}
					if isRealKeyBrute {
						sev := SeverityHigh
						if st.peakPerMin >= 40 || st.invalidKey >= policy.InvalidKeyRejectThreshold*3 {
							sev = SeverityCritical
						}
						title := fmt.Sprintf("%s（%s）", verdictLabel, ip)
						actionGuide := fmt.Sprintf("该来源表现为短时高频爆发或尝试多个不同 Key，建议立即在 Nginx/Cloudflare 封禁：deny %s;。", ip)
						samplePath := keyEv.samplePath
						if samplePath == "" && len(routes) > 0 {
							samplePath = strings.Join(routes, "/")
						}
						appendAlert(ThreatAlert{
							Fingerprint:      "sub2_invalid_key_brute:" + ip,
							Category:         CategoryBruteForce,
							Severity:         sev,
							Title:            title,
							Summary:          fmt.Sprintf("窗口内累计鉴权拒绝 %d 次（峰值 %d 次/分，活跃 %d 分钟，30天历史正常调用 %d 次）。", st.invalidKey, st.peakPerMin, st.activeMins, histUsage),
							PlainExplain:     verdictHint,
							ActionGuide:      actionGuide,
							Target:           ip,
							TargetAccounts:   mergeUniqueStrings(mergeUniqueStrings(rejectAccountsByIP[ip], keyEv.sampleTargets), auditEv.disabledUsers),
							SourceIPs:        []string{fmt.Sprintf("%s (×%d)", ip, st.invalidKey)},
							SamplePath:       samplePath,
							SampleUserAgent:  keyEv.sampleUA,
							NginxDenySnippet: fmt.Sprintf("deny %s;", ip),
							MetricValue:      float64(st.invalidKey),
							Threshold:        float64(policy.InvalidKeyRejectThreshold),
							LastSeenAt:       st.lastSeen,
						})
					} else if isKnownClientBurst {
						sev := SeverityInfo
						activeNow := !st.lastSeen.IsZero() && now.Sub(st.lastSeen) <= 2*time.Hour
						if activeNow {
							sev = SeverityWarning
						}
						samplePath := keyEv.samplePath
						if samplePath == "" && len(routes) > 0 {
							samplePath = strings.Join(routes, "/")
						}
						knownLabel := strings.Join(auditEv.activeUsers, "、")
						appendAlert(ThreatAlert{
							Fingerprint:      "sub2_known_client_key_burst:" + ip,
							Category:         CategoryBruteForce,
							Severity:         sev,
							Title:            fmt.Sprintf("关联老客户 IP 高频失效 Key 报错（%s · 慎封）", ip),
							Summary:          fmt.Sprintf("窗口内累计鉴权拒绝 %d 次（峰值 %d 次/分，活跃 %d 分钟）；该 IP 在审计日志中曾关联活跃用户：%s。", st.invalidKey, st.peakPerMin, st.activeMins, knownLabel),
							PlainExplain:     verdictHint,
							ActionGuide:      fmt.Sprintf("请勿直接盲封，先核实 %s 是否填错 Key 并发重试或与他人共用代理节点；确认异常后再执行 deny %s;。", knownLabel, ip),
							Target:           ip,
							TargetAccounts:   mergeUniqueStrings(auditEv.activeUsers, auditEv.disabledUsers),
							SourceIPs:        []string{fmt.Sprintf("%s (×%d)", ip, st.invalidKey)},
							SamplePath:       samplePath,
							SampleUserAgent:  keyEv.sampleUA,
							NginxDenySnippet: fmt.Sprintf("deny %s;", ip),
							MetricValue:      float64(st.invalidKey),
							Threshold:        float64(policy.InvalidKeyRejectThreshold),
							LastSeenAt:       st.lastSeen,
						})
					}
					if isRealFlood {
						samplePath := keyEv.samplePath
						if samplePath == "" && len(routes) > 0 {
							samplePath = strings.Join(routes, "/")
						}
						appendAlert(ThreatAlert{
							Fingerprint:      "sub2_cc_reject_flood:" + ip,
							Category:         CategoryDDoSFlood,
							Severity:         SeverityCritical,
							Title:            fmt.Sprintf("检测到单 IP 高频无效请求洪水攻击 (%s)", ip),
							Summary:          fmt.Sprintf("该 IP 被入口拦截高达 %d 次（阈值 %d，单分钟峰值 %d 次/分）。", st.total, burstThresh, st.peakPerMin),
							PlainExplain:     "典型的应用层 CC/DDoS 攻击或失控机器人，以高并发速率持续撞击入口防火墙。",
							ActionGuide:      fmt.Sprintf("建议立即在 Nginx 或 Cloudflare WAF 封堵 IP：deny %s;。", ip),
							Target:           ip,
							TargetAccounts:   mergeUniqueStrings(rejectAccountsByIP[ip], keyEv.sampleTargets),
							SourceIPs:        []string{fmt.Sprintf("%s (×%d)", ip, st.total)},
							SamplePath:       samplePath,
							SampleUserAgent:  keyEv.sampleUA,
							NginxDenySnippet: fmt.Sprintf("deny %s;", ip),
							MetricValue:      float64(st.total),
							Threshold:        float64(burstThresh),
							LastSeenAt:       st.lastSeen,
						})
					}
				}
				if deletedProbeTotal >= deletedProbeThresh {
					appendAlert(ThreatAlert{
						Fingerprint:  "sub2_scanner_deleted_probe",
						Category:     CategoryScannerProbe,
						Severity:     SeverityWarning,
						Title:        fmt.Sprintf("陌生来源非法模型/废弃分组探测累计 %d 次", deletedProbeTotal),
						Summary:      "大量陌生来源请求指向未授权模型（model_not_allowed）或高频探测已删除分组（group_deleted）。",
						PlainExplain: "说明外界有人在用字典枚举你站里隐藏的模型名/分组（已自动过滤老客户端低频残余请求）。",
						ActionGuide:  "对照可疑 IP 榜排查来源，如为匿名扫描请开启 Cloudflare 拦截。",
						Target:       "Ingress Scanner",
						MetricValue:  float64(deletedProbeTotal),
						Threshold:    float64(deletedProbeThresh),
						LastSeenAt:   now,
					})
				}
			}
		} else {
			cancel()
		}
	}

}
