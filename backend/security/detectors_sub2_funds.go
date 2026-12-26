package security

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

func (e *Engine) detectSub2FundAnomalies(sc *sub2ScanContext) {
	ctx, db, since, now, dur, qTimeout := sc.ctx, sc.db, sc.since, sc.now, sc.dur, sc.qTimeout
	has, policy, resp := sc.has, sc.policy, sc.resp
	isTrustedIP, getIP, addIPReason, appendAlert := sc.isTrustedIP, sc.getIP, sc.addIPReason, sc.appendAlert
	_, _, _, _, _, _, _, _, _, _, _, _, _ = ctx, db, since, now, dur, qTimeout, has, policy, resp, isTrustedIP, getIP, addIPReason, appendAlert
	// E. 资金异常变动：手动加款 / 大额兑换码 / 单用户异常消耗
	if has["redeem_codes"] {
		poCols := map[string]bool{}
		if has["payment_orders"] {
			poCols = sub2TableColumns(ctx, db, "payment_orders", []string{"recharge_code", "user_id", "amount", "bonus_amount", "status"})
		}
		hasOrderCrossCheck := poCols["recharge_code"] && poCols["user_id"] && poCols["amount"] && poCols["status"]
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, buildRedeemAnomalyQuery(hasOrderCrossCheck, poCols["bonus_amount"]), since, policy.HighValueRedeemUSDThreshold)
		if err == nil {
			var adminAdjustCount int64
			var adminAdjustTotal float64
			for rows.Next() {
				var id, usedBy int64
				var code, rtype, status, notes string
				var val float64
				var at time.Time
				if err := rows.Scan(&id, &code, &rtype, &val, &status, &usedBy, &at, &notes); err != nil {
					continue
				}
				if rtype == "admin_balance" {
					adminAdjustCount++
					adminAdjustTotal += val
				}
				kind, sev, explain := classifyRedeemAnomaly(id, code, rtype, val, policy.HighValueRedeemUSDThreshold, hasOrderCrossCheck)
				resp.FundAnomalies = append(resp.FundAnomalies, FundAnomalyItem{
					Source:       "sub2api_redeem",
					Kind:         kind,
					Subject:      fmt.Sprintf("Redeem #%d (User #%d)", id, usedBy),
					AmountUSD:    val,
					Detail:       fmt.Sprintf("类型=%s 状态=%s 备注=%s", rtype, status, truncateRunes(notes, 48)),
					PlainExplain: explain,
					Severity:     sev,
					OccurredAt:   at,
				})
			}
			rowsErr := rows.Err()
			rows.Close()
			var adminCountThresh int64
			switch {
			case dur <= 15*time.Minute:
				adminCountThresh = 3
			case dur <= time.Hour:
				adminCountThresh = 5
			case dur <= 6*time.Hour:
				adminCountThresh = 12
			case dur <= 24*time.Hour:
				adminCountThresh = 20
			case dur <= 7*24*time.Hour:
				adminCountThresh = 40
			default:
				adminCountThresh = 80
			}
			adminTotalThresh := scaleThresholdFloat(policy.HighValueRedeemUSDThreshold*5, dur)
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query redeem_codes rows", "err", rowsErr)
				}
			} else if adminAdjustCount >= adminCountThresh || adminAdjustTotal >= adminTotalThresh {
				sev := SeverityWarning
				if adminAdjustTotal >= adminTotalThresh*2 || adminAdjustCount >= adminCountThresh*2 {
					sev = SeverityHigh
				}
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_admin_balance_surge",
					Category:     CategoryFundAnomaly,
					Severity:     sev,
					Title:        fmt.Sprintf("窗口内高频/大额后台人工调账 (%d 笔 · 合计 $%.2f)", adminAdjustCount, adminAdjustTotal),
					Summary:      fmt.Sprintf("%s内存在 %d 笔 admin_balance 人工余额变动（合计 $%.2f，告警线 $%.0f）。", resp.WindowLabel, adminAdjustCount, adminAdjustTotal, adminTotalThresh),
					PlainExplain: "人工给用户加减余额是不经过支付网关直接发钱的高敏动作，需要确认是否为站长本人操作。",
					ActionGuide:  "核对「资金与支付异动」页签与 Sub2API 后台「用户管理 -> 余额记录」，如有非本人调账立即修改管理员密码。",
					Target:       "admin_balance",
					MetricValue:  adminAdjustTotal,
					Threshold:    adminTotalThresh,
					LastSeenAt:   now,
				})
			}
		}
		cancel()
	}

}

func (e *Engine) detectSub2PaymentAnomalies(sc *sub2ScanContext) {
	ctx, db, since, now, dur, qTimeout := sc.ctx, sc.db, sc.since, sc.now, sc.dur, sc.qTimeout
	has, policy, resp := sc.has, sc.policy, sc.resp
	isTrustedIP, getIP, addIPReason, appendAlert := sc.isTrustedIP, sc.getIP, sc.addIPReason, sc.appendAlert
	_, _, _, _, _, _, _, _, _, _, _, _, _ = ctx, db, since, now, dur, qTimeout, has, policy, resp, isTrustedIP, getIP, addIPReason, appendAlert
	// F. 支付回调与订单异常 (payment_orders & payment_audit_logs)
	if has["payment_orders"] {
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, `
			SELECT id, COALESCE(order_type, ''), COALESCE(payment_type, ''), COALESCE(status, ''),
			       COALESCE(amount, 0), COALESCE(refund_amount, 0), COALESCE(force_refund, false),
			       COALESCE(client_ip, ''), COALESCE(user_email, ''), COALESCE(failed_reason, ''), created_at
			FROM payment_orders
			WHERE created_at >= $1
			  AND (status = 'FAILED' OR refund_amount > 0 OR force_refund = true OR amount >= $2)
			ORDER BY created_at DESC
			LIMIT 25`, since, policy.LargePaymentUSDThreshold)
		if err == nil {
			var failedCount int64
			for rows.Next() {
				var id int64
				var oType, pType, status, ip, email, failReason string
				var amt, refund float64
				var forceRefund bool
				var created time.Time
				if err := rows.Scan(&id, &oType, &pType, &status, &amt, &refund, &forceRefund, &ip, &email, &failReason, &created); err != nil {
					continue
				}
				sev := SeverityWarning
				kind := "large_order"
				explain := fmt.Sprintf("检测到单笔大额订单 #%d（$%.2f），建议确认资金正常到账且无刷单欺诈。", id, amt)
				if status == "FAILED" {
					failedCount++
					kind = "callback_failed"
					sev = SeverityHigh
					explain = "支付网关或回调验证失败（常见原因：支付密钥配置错、回调验签未通过、网络超时或伪造假回调请求）。"
				} else if forceRefund || refund > 0 {
					kind = "order_refund"
					sev = SeverityHigh
					explain = fmt.Sprintf("发生订单退款或强制退款 ($%.2f)，需确认支付通道是否真的完成原路退回且未重复扣款。", refund)
				}
				resp.PaymentAnomalies = append(resp.PaymentAnomalies, PaymentAnomalyItem{
					OrderID:      id,
					Kind:         kind,
					Status:       status,
					PaymentType:  pType,
					ClientIP:     ip,
					UserMasked:   maskEmail(email),
					Amount:       amt,
					RefundAmount: refund,
					Detail:       truncateRunes(strings.TrimSpace(failReason), 80),
					PlainExplain: explain,
					Severity:     sev,
					OccurredAt:   created,
				})
			}
			rowsErr := rows.Err()
			rows.Close()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query payment_orders anomaly rows", "err", rowsErr)
				}
			} else if failedCount > 0 {
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_payment_failed",
					Category:     CategoryPaymentAnomaly,
					Severity:     SeverityHigh,
					Title:        fmt.Sprintf("检测到 %d 笔支付回调/下单失败订单 (FAILED)", failedCount),
					Summary:      fmt.Sprintf("%s内共有 %d 笔支付订单处于 FAILED 状态，可能影响用户充值体验或存在异常回调。", resp.WindowLabel, failedCount),
					PlainExplain: "用户付了钱但系统没收到合法回调，或有人故意发假回调探测支付接口。",
					ActionGuide:  "去下方「资金与支付异动」查看具体订单号和 failed_reason，排查 AlimPay/Stripe/易支付异步通知地址是否通畅、签名密钥是否一致。",
					Target:       "payment_orders",
					MetricValue:  float64(failedCount),
					Threshold:    1,
					LastSeenAt:   now,
				})
			}
		}
		cancel()

		// 同 IP 恶意取消/超时刷单检测
		cancelBurstThresh := scaleThresholdInt(policy.PaymentCancelBurstThreshold, dur)
		if cancelBurstThresh < policy.PaymentCancelBurstThreshold {
			cancelBurstThresh = policy.PaymentCancelBurstThreshold
		}
		qCtx2, cancel2 := context.WithTimeout(ctx, qTimeout)
		crows, err2 := db.QueryContext(qCtx2, `
			SELECT COALESCE(client_ip, ''), COUNT(*)::bigint, MAX(created_at)
			FROM payment_orders
			WHERE created_at >= $1
			  AND status IN ('CANCELLED', 'EXPIRED')
			  AND COALESCE(client_ip, '') <> ''
			GROUP BY 1
			HAVING COUNT(*) >= $2
			ORDER BY 2 DESC
			LIMIT 15`, since, cancelBurstThresh)
		if err2 == nil {
			for crows.Next() {
				var ip string
				var cnt int64
				var latest time.Time
				if err := crows.Scan(&ip, &cnt, &latest); err != nil {
					continue
				}
				if isTrustedIP != nil && isTrustedIP(ip) {
					continue
				}
				item := getIP(ip)
				addIPReason(item, fmt.Sprintf("高频创建未支付/取消订单 (%d 笔)", cnt))
				resp.PaymentAnomalies = append(resp.PaymentAnomalies, PaymentAnomalyItem{
					Kind:         "cancel_burst",
					Status:       "CANCELLED/EXPIRED",
					ClientIP:     ip,
					Detail:       fmt.Sprintf("同一 IP 创建 %d 笔未完成订单", cnt),
					PlainExplain: "有人在反复拉起支付二维码又不付款，用来占满支付网关限流额度或恶意扫单。",
					Severity:     SeverityWarning,
					OccurredAt:   latest,
				})
				appendAlert(ThreatAlert{
					Fingerprint:  "sub2_payment_cancel_burst:" + ip,
					Category:     CategoryPaymentAnomaly,
					Severity:     SeverityWarning,
					Title:        fmt.Sprintf("同 IP 高频拉起支付未付款/取消 (%s · %d 笔)", ip, cnt),
					Summary:      fmt.Sprintf("IP %s 在 %s 内产生 %d 笔 CANCELLED/EXPIRED 订单。", ip, resp.WindowLabel, cnt),
					PlainExplain: "常见于脚本恶意占用支付二维码通道额度或试图寻找支付并发漏洞。",
					ActionGuide:  fmt.Sprintf("核查该 IP 用户行为，必要时在 Nginx 限流或封禁 %s。", ip),
					Target:       ip,
					MetricValue:  float64(cnt),
					Threshold:    float64(policy.PaymentCancelBurstThreshold),
					LastSeenAt:   latest,
				})
			}
			if crowsErr := crows.Err(); crowsErr != nil && e.log != nil {
				e.log.Warn("query payment_orders cancel burst rows", "err", crowsErr)
			}
			crows.Close()
		}
		cancel2()
	}

}

func (e *Engine) detectSub2UsageAnomalies(sc *sub2ScanContext) {
	ctx, db, since, now, dur, qTimeout := sc.ctx, sc.db, sc.since, sc.now, sc.dur, sc.qTimeout
	has, policy, resp := sc.has, sc.policy, sc.resp
	isTrustedIP, getIP, addIPReason, appendAlert := sc.isTrustedIP, sc.getIP, sc.addIPReason, sc.appendAlert
	_, _, _, _, _, _, _, _, _, _, _, _, _ = ctx, db, since, now, dur, qTimeout, has, policy, resp, isTrustedIP, getIP, addIPReason, appendAlert
	// G. API Key 多 IP 并发盗刷 & 单用户高额消耗 (usage_logs)
	// 注：正常付费用户的纯放行调用不再无条件打入「可疑攻击 IP 榜」
	if has["usage_logs"] {
		// 1. Key 多 IP 盗刷：过滤 Cloudflare 边缘代理网段与白名单 IP，按 /24(/48) 独立网段评估真实泄漏风险
		effectiveKeyThresh := policy.KeyMultiIPThreshold
		switch {
		case dur > 7*24*time.Hour:
			effectiveKeyThresh = policy.KeyMultiIPThreshold * 6
		case dur > 24*time.Hour:
			effectiveKeyThresh = policy.KeyMultiIPThreshold * 4
		case dur > time.Hour:
			effectiveKeyThresh = policy.KeyMultiIPThreshold * 2
		}
		qCtx, cancel := context.WithTimeout(ctx, qTimeout)
		rows, err := db.QueryContext(qCtx, `
			WITH cand AS (
				SELECT api_key_id, user_id
				FROM usage_logs
				WHERE created_at >= $1 AND api_key_id > 0 AND COALESCE(ip_address, '') <> ''
				GROUP BY api_key_id, user_id
				HAVING COUNT(DISTINCT ip_address) >= $2
				   AND COUNT(*) >= $3
				ORDER BY COUNT(DISTINCT ip_address) DESC
				LIMIT 25
			)
			SELECT u.api_key_id, u.user_id, u.ip_address,
			       COUNT(*)::bigint AS reqs,
			       COALESCE(SUM(u.actual_cost), 0) AS cost_usd,
			       MAX(u.created_at) AS latest
			FROM usage_logs u
			JOIN cand c ON c.api_key_id = u.api_key_id AND c.user_id = u.user_id
			WHERE u.created_at >= $1 AND COALESCE(u.ip_address, '') <> ''
			GROUP BY u.api_key_id, u.user_id, u.ip_address`, since, effectiveKeyThresh, effectiveKeyThresh*4)
		if err == nil {
			type keyIPAgg struct {
				keyID   int64
				userID  int64
				subnets map[string]struct{}
				reqs    int64
				costUSD float64
				latest  time.Time
			}
			perKey := map[int64]*keyIPAgg{}
			for rows.Next() {
				var keyID, userID, reqs int64
				var ip string
				var costUSD float64
				var latest time.Time
				if err := rows.Scan(&keyID, &userID, &ip, &reqs, &costUSD, &latest); err != nil {
					continue
				}
				if (isTrustedIP != nil && isTrustedIP(ip)) || IsCloudflareEdgeIP(ip) {
					continue
				}
				agg := perKey[keyID]
				if agg == nil {
					agg = &keyIPAgg{keyID: keyID, userID: userID, subnets: map[string]struct{}{}}
					perKey[keyID] = agg
				}
				agg.subnets[ipSubnetKey(ip)] = struct{}{}
				agg.reqs += reqs
				agg.costUSD += costUSD
				if latest.After(agg.latest) {
					agg.latest = latest
				}
			}
			rowsErr := rows.Err()
			rows.Close()
			if rowsErr != nil {
				if e.log != nil {
					e.log.Warn("query usage_logs key multi-ip rows", "err", rowsErr)
				}
			} else {
				sortedKeys := make([]*keyIPAgg, 0, len(perKey))
				keyUserIDs := make([]int64, 0, len(perKey))
				keyIDs := make([]int64, 0, len(perKey))
				for _, agg := range perKey {
					sortedKeys = append(sortedKeys, agg)
					keyUserIDs = append(keyUserIDs, agg.userID)
					keyIDs = append(keyIDs, agg.keyID)
				}
				userEmails := map[int64]string{}
				if has["users"] && len(keyUserIDs) > 0 {
					userEmails = fetchUserEmailMap(ctx, db, qTimeout, keyUserIDs)
				}
				keyNames := map[int64]string{}
				if has["api_keys"] && len(keyIDs) > 0 {
					keyNames = fetchAPIKeyNameMap(ctx, db, qTimeout, keyIDs)
				}
				sort.Slice(sortedKeys, func(i, j int) bool {
					if len(sortedKeys[i].subnets) != len(sortedKeys[j].subnets) {
						return len(sortedKeys[i].subnets) > len(sortedKeys[j].subnets)
					}
					return sortedKeys[i].costUSD > sortedKeys[j].costUSD
				})
				for _, agg := range sortedKeys {
					distinctSubnets := int64(len(agg.subnets))
					if distinctSubnets < effectiveKeyThresh || agg.reqs < effectiveKeyThresh*4 {
						continue
					}
					// 低额代理节点切换（例如 24h 内仅花几毛钱）不误报盗刷，除非网段离散度极高
					if agg.costUSD < 2.0 && distinctSubnets < effectiveKeyThresh*2 {
						continue
					}
					uEmail := userEmails[agg.userID]
					kName := keyNames[agg.keyID]
					ownerLabel := fmt.Sprintf("用户 #%d", agg.userID)
					if uEmail != "" {
						ownerLabel = fmt.Sprintf("%s (#%d)", uEmail, agg.userID)
					}
					keyLabel := fmt.Sprintf("Key #%d", agg.keyID)
					if kName != "" {
						keyLabel = fmt.Sprintf("Key #%d (%s)", agg.keyID, kName)
					}
					resp.KeyAbuses = append(resp.KeyAbuses, KeyAbuseItem{
						APIKeyID:      agg.keyID,
						APIKeyName:    kName,
						UserID:        agg.userID,
						UserEmail:     uEmail,
						DistinctIPs:   distinctSubnets,
						Requests:      agg.reqs,
						ActualCostUSD: agg.costUSD,
						PlainExplain:  fmt.Sprintf("%s 的 %s 在%s内跨越 %d 个独立非 CDN 网段（已自动排除 Cloudflare 边缘轮换 IP）并发调用 %d 次、消耗 $%.2f，疑似泄漏或多人共享。", ownerLabel, keyLabel, resp.WindowLabel, distinctSubnets, agg.reqs, agg.costUSD),
						LastSeenAt:    agg.latest,
					})
					sev := SeverityWarning
					if distinctSubnets >= effectiveKeyThresh*2 || agg.costUSD >= scaleThresholdFloat(policy.HighCostUserUSDThreshold, dur) {
						sev = SeverityHigh
					}
					appendAlert(ThreatAlert{
						Fingerprint:    fmt.Sprintf("sub2_key_multi_ip:%d", agg.keyID),
						Category:       CategoryKeyAbuse,
						Severity:       sev,
						Title:          fmt.Sprintf("API %s 疑似泄漏或多人并发盗刷 (%d 个独立网段)", keyLabel, distinctSubnets),
						Summary:        fmt.Sprintf("%s 的 %s 在 %s 内跨越 %d 个独立非 CDN 网段，消耗 $%.2f（%d 次）。", ownerLabel, keyLabel, resp.WindowLabel, distinctSubnets, agg.costUSD, agg.reqs),
						PlainExplain:   "已剔除 Cloudflare 边缘代理轮换 IP 并按 /24 网段归并，仍出现大量分散出口并发扣费，通常是 Key 泄漏或被转卖共享。",
						ActionGuide:    "在 Sub2API 用户管理找到该用户与对应 Key ID，配置 IP 白名单或通知客户立即重置密钥。",
						Target:         fmt.Sprintf("%s · %s", keyLabel, ownerLabel),
						TargetAccounts: []string{fmt.Sprintf("%s · %s", ownerLabel, keyLabel)},
						MetricValue:    float64(distinctSubnets),
						Threshold:      float64(effectiveKeyThresh),
						LastSeenAt:     agg.latest,
					})
				}
			}
		}
		cancel()

		// 2. 单用户高额消耗异常 (资金异动，按窗口缩比避免大客户日常正常消费刷屏)
		highSpendThresh := scaleThresholdFloat(policy.HighCostUserUSDThreshold, dur)
		qCtx2, cancel2 := context.WithTimeout(ctx, qTimeout)
		urows, err2 := db.QueryContext(qCtx2, `
			SELECT user_id, COUNT(*)::bigint, COALESCE(SUM(actual_cost), 0), MAX(created_at)
			FROM usage_logs
			WHERE created_at >= $1
			GROUP BY user_id
			HAVING COALESCE(SUM(actual_cost), 0) >= $2
			ORDER BY 3 DESC
			LIMIT 15`, since, highSpendThresh)
		if err2 == nil {
			type spendRow struct {
				uid     int64
				reqs    int64
				costUSD float64
				latest  time.Time
			}
			var spendRows []spendRow
			var spendUIDs []int64
			for urows.Next() {
				var r spendRow
				if err := urows.Scan(&r.uid, &r.reqs, &r.costUSD, &r.latest); err != nil {
					continue
				}
				spendRows = append(spendRows, r)
				spendUIDs = append(spendUIDs, r.uid)
			}
			urowsErr := urows.Err()
			urows.Close()
			if urowsErr != nil {
				if e.log != nil {
					e.log.Warn("query usage_logs high-spend rows", "err", urowsErr)
				}
			} else {
				spendEmails := map[int64]string{}
				if has["users"] && len(spendUIDs) > 0 {
					spendEmails = fetchUserEmailMap(ctx, db, qTimeout, spendUIDs)
				}
				for _, r := range spendRows {
					subj := fmt.Sprintf("User #%d", r.uid)
					if em := spendEmails[r.uid]; em != "" {
						subj = fmt.Sprintf("User #%d (%s)", r.uid, em)
					}
					resp.FundAnomalies = append(resp.FundAnomalies, FundAnomalyItem{
						Source:       "sub2api_usage",
						Kind:         "high_spend_user",
						Subject:      subj,
						AmountUSD:    r.costUSD,
						Detail:       fmt.Sprintf("%s内消耗 $%.2f（共 %d 次请求，窗口参考线 $%.0f）", resp.WindowLabel, r.costUSD, r.reqs, highSpendThresh),
						PlainExplain: "单一用户在当前窗口内消费显著高于常规水平。如果是正常大客户请忽略；如果是优惠号或 Key 被盗刷需及时止损。",
						Severity:     SeverityWarning,
						OccurredAt:   r.latest,
					})
				}
			}
		}
		cancel2()
	}
}

func isPaymentFulfillmentRedeemCode(code, rtype string) bool {
	return rtype == "balance" && strings.HasPrefix(strings.TrimSpace(code), "PAY-")
}

func classifyRedeemAnomaly(id int64, code, rtype string, val, threshold float64, hasOrderCrossCheck bool) (kind, sev, explain string) {
	if rtype == "admin_balance" {
		sev = SeverityWarning
		if val >= threshold || val < 0 {
			sev = SeverityHigh
		}
		return "admin_balance_adjust", sev, "管理员人工调整用户余额（非在线支付自动入账）。若非你本人操作，说明管理账号存在越权或盗用风险！"
	}
	if hasOrderCrossCheck && isPaymentFulfillmentRedeemCode(code, rtype) {
		return "unmatched_payment_redeem", SeverityHigh, fmt.Sprintf("监测到在线充值入账码 #%d（PAY-*，面值 $%.2f），但未匹配到同用户的已支付/已完成订单或金额不符，请核实是否存在异常补单或伪造入账！", id, val)
	}
	sev = SeverityWarning
	if val >= threshold*3 {
		sev = SeverityHigh
	}
	return "high_value_redeem", sev, fmt.Sprintf("监测到高额兑换码 #%d 变动（面值 $%.2f），请核实确系运营发卡活动。", id, val)
}

func buildRedeemAnomalyQuery(hasOrderCrossCheck, hasBonusAmount bool) string {
	// Sub2API writes internal PAY-* balance rows into redeem_codes when an online payment order
	// completes. Those are normal online recharges (already monitored via payment_orders), not
	// manual/CDK redeem codes. Cross-check against payment_orders when available so an orphan or
	// tampered PAY-* row without a matching paid/completed order is still flagged.
	excludePayClause := `AND NOT (rc.type = 'balance' AND COALESCE(rc.code, '') LIKE 'PAY-%' AND COALESCE(rc.status, '') = 'used')`
	if hasOrderCrossCheck {
		maxAllowedExpr := "COALESCE(po.amount, 0)"
		if hasBonusAmount {
			maxAllowedExpr = "COALESCE(po.amount, 0) + COALESCE(po.bonus_amount, 0)"
		}
		excludePayClause = fmt.Sprintf(`AND NOT (
				rc.type = 'balance'
				AND COALESCE(rc.code, '') LIKE 'PAY-%%'
				AND COALESCE(rc.status, '') = 'used'
				AND rc.used_by IS NOT NULL
				AND rc.used_by > 0
				AND EXISTS (
					SELECT 1
					FROM payment_orders po
					WHERE po.user_id = rc.used_by
					  AND po.recharge_code = rc.code
					  AND UPPER(COALESCE(po.status, '')) IN ('COMPLETED', 'PAID', 'REFUNDED')
					  AND rc.value <= %s + 0.01
				)
			)`, maxAllowedExpr)
	}
	return fmt.Sprintf(`
			SELECT rc.id, COALESCE(rc.code, ''), COALESCE(rc.type, ''), COALESCE(rc.value, 0),
			       COALESCE(rc.status, ''), COALESCE(rc.used_by, 0),
			       COALESCE(rc.used_at, rc.created_at), COALESCE(rc.notes, '')
			FROM redeem_codes rc
			WHERE rc.created_at >= $1
			  AND (rc.type = 'admin_balance' OR rc.value >= $2)
			  %s
			ORDER BY COALESCE(rc.used_at, rc.created_at) DESC
			LIMIT 25`, excludePayClause)
}
