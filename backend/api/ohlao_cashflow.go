package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

const (
	cashflowCacheTTL        = 30 * time.Second
	cashflowCacheMaxEntries = 32
)

var (
	ohlaoCashflowFlights        = &singleflightGroup[ohlaoCashflowSummarySnapshot]{}
	buildOHLaoCashflowSummaryFn = buildOHLaoCashflowSummary
)

func cloneOHLaoCashflowSnapshot(src ohlaoCashflowSummarySnapshot) ohlaoCashflowSummarySnapshot {
	out := src
	out.Channels = cloneSliceNonNil(src.Channels)
	return out
}

type ohlaoCashflowCacheEntry struct {
	snapshot ohlaoCashflowSummarySnapshot
	cachedAt time.Time
}

func init() {
	registerChannelCacheInvalidator(func(_ context.Context, d *Deps, _ uint) {
		clearOHLaoCashflowCache(d)
	})
}

func clearOHLaoCashflowCache(d *Deps) {
	if d == nil {
		return
	}
	d.cashflowMu.Lock()
	d.cashflowCache = nil
	d.cashflowMu.Unlock()
}

type ohlaoCashflowCashIn struct {
	BalanceRechargeRevenue  float64 `json:"balance_recharge_revenue"`
	BalanceOrders           int64   `json:"balance_orders"`
	SubscriptionRevenue     float64 `json:"subscription_revenue"`
	SubscriptionOrders      int64   `json:"subscription_orders"`
	OnlineRevenue           float64 `json:"online_revenue"`
	OnlineOrders            int64   `json:"online_orders"`
	CDKRedeemRevenue        float64 `json:"cdk_redeem_revenue"`
	CDKRedeemOrders         int64   `json:"cdk_redeem_orders"`
	AdminManualRevenue      float64 `json:"admin_manual_revenue"`
	AdminManualOrders       int64   `json:"admin_manual_orders"`
	OrderBonusAmount        float64 `json:"order_bonus_amount"`
	PromoBonusAmount        float64 `json:"promo_bonus_amount"`
	PromoBonusRecords       int64   `json:"promo_bonus_records"`
	AffiliateTransferAmount float64 `json:"affiliate_transfer_amount"`
	AffiliateTransferOrders int64   `json:"affiliate_transfer_records"`
	AffiliateAccruedAmount  float64 `json:"affiliate_accrued_amount"`
	BonusCreditTotal        float64 `json:"bonus_credit_total"`
	BonusCreditRecords      int64   `json:"bonus_credit_records"`
	TotalRevenue            float64 `json:"total_revenue"`
	TotalOrders             int64   `json:"total_orders"`
}

type ohlaoCashflowCashOut struct {
	RawChannelRecharge        float64 `json:"raw_channel_recharge"`
	DiscountedChannelRecharge float64 `json:"discounted_channel_recharge"`
	RechargeRecords           int64   `json:"recharge_records"`
	ExternalPurchaseCost      float64 `json:"external_purchase_cost"`
	ExternalCostRecords       int64   `json:"external_cost_records"`
	TotalPaid                 float64 `json:"total_paid"`
}

type ohlaoCashflowChannelItem struct {
	ChannelID      uint    `json:"channel_id"`
	ChannelName    string  `json:"channel_name"`
	DiscountRate   float64 `json:"discount_rate"`
	RawRecharge    float64 `json:"raw_recharge"`
	DiscountedPaid float64 `json:"discounted_paid"`
	Records        int64   `json:"records"`
}

type ohlaoCashflowSummarySnapshot struct {
	RangeKey         string                     `json:"range_key"`
	RangeLabel       string                     `json:"range_label"`
	RangeStart       string                     `json:"range_start"`
	RangeEnd         string                     `json:"range_end"`
	GeneratedAt      time.Time                  `json:"generated_at"`
	Sub2APIConnected bool                       `json:"sub2api_connected"`
	Sub2APIError     string                     `json:"sub2api_error,omitempty"`
	CashIn           ohlaoCashflowCashIn        `json:"cash_in"`
	CashOut          ohlaoCashflowCashOut       `json:"cash_out"`
	NetCashflow      float64                    `json:"net_cashflow"`
	Channels         []ohlaoCashflowChannelItem `json:"channels"`
}

func roundCashflowAmount(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func readOHLaoCashflowCache(d *Deps, cacheKey string) (ohlaoCashflowSummarySnapshot, bool) {
	if d == nil {
		return ohlaoCashflowSummarySnapshot{}, false
	}
	d.cashflowMu.Lock()
	defer d.cashflowMu.Unlock()
	entry, ok := d.cashflowCache[cacheKey]
	if !ok || time.Since(entry.cachedAt) >= cashflowCacheTTL {
		return ohlaoCashflowSummarySnapshot{}, false
	}
	return cloneOHLaoCashflowSnapshot(entry.snapshot), true
}

func storeOHLaoCashflowCache(d *Deps, cacheKey string, snapshot ohlaoCashflowSummarySnapshot) {
	if d == nil {
		return
	}
	now := time.Now()
	stored := cloneOHLaoCashflowSnapshot(snapshot)
	d.cashflowMu.Lock()
	defer d.cashflowMu.Unlock()
	if d.cashflowCache == nil {
		d.cashflowCache = make(map[string]ohlaoCashflowCacheEntry)
	}
	for k, existing := range d.cashflowCache {
		if now.Sub(existing.cachedAt) >= cashflowCacheTTL {
			delete(d.cashflowCache, k)
		}
	}
	if _, exists := d.cashflowCache[cacheKey]; !exists && len(d.cashflowCache) >= cashflowCacheMaxEntries {
		oldestKey := ""
		var oldestAt time.Time
		for k, existing := range d.cashflowCache {
			if oldestKey == "" || existing.cachedAt.Before(oldestAt) {
				oldestKey = k
				oldestAt = existing.cachedAt
			}
		}
		if oldestKey != "" {
			delete(d.cashflowCache, oldestKey)
		}
	}
	d.cashflowCache[cacheKey] = ohlaoCashflowCacheEntry{
		snapshot: stored,
		cachedAt: now,
	}
}

func ohlaoCashflowSummary(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	r := ohlaoBillingRangeFromQuery(c)
	force := isRuntimeForceRefresh(c)
	cacheKey := r.Key + ":" + r.StartLabel + ":" + r.EndLabel
	if !force {
		if cached, ok := readOHLaoCashflowCache(d, cacheKey); ok {
			c.JSON(http.StatusOK, gin.H{"data": cached})
			return
		}
	}

	flightKey := fmt.Sprintf("%p|%s", d, cacheKey)
	tryCache := func() (ohlaoCashflowSummarySnapshot, bool) {
		return readOHLaoCashflowCache(d, cacheKey)
	}
	snapshot, err := ohlaoCashflowFlights.Do(
		c.Request.Context(),
		flightKey,
		force,
		tryCache,
		cloneOHLaoCashflowSnapshot,
		func() (ohlaoCashflowSummarySnapshot, error) {
			baseCtx := c.Request.Context()
			if !force {
				baseCtx = context.WithoutCancel(baseCtx)
			}
			ctx, cancel := context.WithTimeout(baseCtx, 8*time.Second)
			defer cancel()

			snap, buildErr := buildOHLaoCashflowSummaryFn(ctx, d, r)
			if buildErr != nil {
				return ohlaoCashflowSummarySnapshot{}, buildErr
			}
			storeOHLaoCashflowCache(d, cacheKey, snap)
			return snap, nil
		},
	)
	if err != nil {
		if c.Request.Context().Err() != nil && errors.Is(err, c.Request.Context().Err()) {
			c.AbortWithStatus(499)
			return
		}
		fail(c, http.StatusInternalServerError, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func buildOHLaoCashflowSummary(ctx context.Context, d *Deps, r ohlaoBillingRange) (ohlaoCashflowSummarySnapshot, error) {
	out := ohlaoCashflowSummarySnapshot{
		RangeKey:    r.Key,
		RangeLabel:  r.Label,
		RangeStart:  r.StartLabel,
		RangeEnd:    r.EndLabel,
		GeneratedAt: time.Now(),
		Channels:    []ohlaoCashflowChannelItem{},
	}

	var (
		sub2CashIn    ohlaoCashflowCashIn
		sub2Err       error
		channels      []storage.Channel
		snapshots     []storage.ChannelRechargeSnapshot
		reconcilSnaps []storage.ChannelReconciliationSnapshot
		rechargeTots  []storage.ChannelRechargeTotal
		extCosts      []storage.OHLaoBusinessExternalCost
		localErr      error
	)
	closeBoundaryDate := r.End.Format("2006-01-02")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		db, err := openSub2DB(ctx)
		if err != nil {
			sub2Err = err
			return
		}
		cashIn, qErr := querySub2CashIn(ctx, db, r.Start, r.End)
		if qErr != nil {
			sub2Err = qErr
			return
		}
		sub2CashIn = cashIn
	}()
	go func() {
		defer wg.Done()
		if err := d.DB.WithContext(ctx).Where("instance_id = ?", "main").Find(&channels).Error; err != nil {
			localErr = err
			return
		}
		if err := d.DB.WithContext(ctx).
			Where("sampled_at >= ? AND sampled_at < ?", r.Start, r.End).
			Order("sampled_at ASC, id ASC").
			Find(&snapshots).Error; err != nil {
			localErr = err
			return
		}
		if err := d.DB.WithContext(ctx).
			Where("boundary_date IN ?", []string{r.StartLabel, closeBoundaryDate}).
			Find(&reconcilSnaps).Error; err != nil {
			localErr = err
			return
		}
		if err := d.DB.WithContext(ctx).Find(&rechargeTots).Error; err != nil {
			localErr = err
			return
		}
		extQuery := d.DB.WithContext(ctx).
			Where("cost_date >= ? AND cost_date <= ?", r.StartLabel, r.EndLabel)
		if !isClosedOHLaoCalendarMonth(r) {
			extQuery = extQuery.Where("cost_category <> ? AND entity_kind <> ?", "monthly_adjustment", "monthly_close_evidence")
		}
		if err := extQuery.Find(&extCosts).Error; err != nil {
			localErr = err
			return
		}
	}()
	wg.Wait()

	if localErr != nil {
		return out, localErr
	}
	if sub2Err != nil {
		out.Sub2APIConnected = false
		out.Sub2APIError = sub2Err.Error()
	} else {
		out.Sub2APIConnected = true
		out.CashIn = sub2CashIn
	}

	channelMap := make(map[uint]storage.Channel, len(channels))
	for _, ch := range channels {
		channelMap[ch.ID] = ch
	}

	openBoundary := map[uint]storage.ChannelReconciliationSnapshot{}
	closeBoundary := map[uint]storage.ChannelReconciliationSnapshot{}
	for _, rs := range reconcilSnaps {
		if rs.BoundaryDate == r.StartLabel {
			openBoundary[rs.ChannelID] = rs
		}
		if rs.BoundaryDate == closeBoundaryDate {
			closeBoundary[rs.ChannelID] = rs
		}
	}
	latestTotals := map[uint]storage.ChannelRechargeTotal{}
	for _, rt := range rechargeTots {
		latestTotals[rt.ChannelID] = rt
	}
	snapsByChannel := map[uint][]storage.ChannelRechargeSnapshot{}
	for _, snap := range snapshots {
		snapsByChannel[snap.ChannelID] = append(snapsByChannel[snap.ChannelID], snap)
	}

	candidateChannelIDs := map[uint]bool{}
	for cid := range openBoundary {
		candidateChannelIDs[cid] = true
	}
	for cid := range snapsByChannel {
		candidateChannelIDs[cid] = true
	}

	todayLabel := time.Now().In(ohlaoBillingLocation()).Format("2006-01-02")
	includesToday := r.EndLabel >= todayLabel

	const rechargeEps = 0.0001
	byChannel := map[uint]*ohlaoCashflowChannelItem{}
	for cid := range candidateChannelIDs {
		ch, hasChannel := channelMap[cid]
		if !hasChannel {
			continue
		}
		discountRate := 1.0
		name := ""
		if hasChannel {
			discountRate = effectiveChannelDiscountRate(ch.DiscountRate)
			name = ch.Name
		}
		chSnaps := snapsByChannel[cid]
		if name == "" && len(chSnaps) > 0 {
			name = chSnaps[0].ChannelName
		}

		rawRecharge := 0.0
		var records int64
		usedBoundary := false

		// Prefer daily 00:00 reconciliation boundary deltas so the 00:01 cron
		// capture for the previous business day is never attributed to today,
		// and transient mid-day source switches (e.g. redeem_history fallback)
		// cannot inflate cumulative recharge totals.
		if openSnap, hasOpen := openBoundary[cid]; hasOpen {
			if !includesToday {
				if closeSnap, hasClose := closeBoundary[cid]; hasClose && closeSnap.TotalCompletedRecharge >= openSnap.TotalCompletedRecharge-rechargeEps {
					rawRecharge = math.Max(closeSnap.TotalCompletedRecharge-openSnap.TotalCompletedRecharge, 0)
					for _, snap := range chSnaps {
						if snap.Kind == "recharge" && snap.DeltaAmount > 0 && snap.SampledAt.After(openSnap.SampledAt) && !snap.SampledAt.After(closeSnap.SampledAt) {
							records++
						}
					}
					if rawRecharge > rechargeEps && records == 0 {
						records = 1
					}
					usedBoundary = true
				}
			} else {
				endTotal := openSnap.TotalCompletedRecharge
				var endAt time.Time
				if rt, hasRT := latestTotals[cid]; hasRT && !rt.SampledAt.Before(openSnap.SampledAt) && rt.TotalAmount >= openSnap.TotalCompletedRecharge-rechargeEps {
					endTotal = rt.TotalAmount
					endAt = rt.SampledAt
				}
				for _, snap := range chSnaps {
					if snap.Complete && snap.SampledAt.After(openSnap.SampledAt) && snap.SampledAt.After(endAt) && snap.TotalAmount >= openSnap.TotalCompletedRecharge-rechargeEps {
						endTotal = snap.TotalAmount
						endAt = snap.SampledAt
					}
					if snap.Kind == "recharge" && snap.DeltaAmount > 0 && snap.SampledAt.After(openSnap.SampledAt) {
						records++
					}
				}
				rawRecharge = math.Max(endTotal-openSnap.TotalCompletedRecharge, 0)
				if rawRecharge > rechargeEps && records == 0 {
					records = 1
				}
				usedBoundary = true
			}
		}

		if !usedBoundary {
			var prev *storage.ChannelRechargeSnapshot
			lastBySource := map[string]float64{}
			for i := range chSnaps {
				snap := chSnaps[i]
				if snap.Kind == "recharge" && snap.DeltaAmount > 0 {
					delta := snap.DeltaAmount
					// Guard against false jump when switching back from an incomplete fallback source.
					if prev != nil && prev.Source != snap.Source && !prev.Complete && prev.Kind == "correction" {
						if prevSame, ok := lastBySource[snap.Source]; ok {
							delta = math.Max(snap.TotalAmount-prevSame, 0)
						} else {
							delta = 0
						}
					}
					if delta > rechargeEps {
						rawRecharge += delta
						records++
					}
				}
				if snap.Complete || snap.Source != "" {
					lastBySource[snap.Source] = snap.TotalAmount
				}
				sCopy := snap
				prev = &sCopy
			}
		}

		if rawRecharge <= rechargeEps {
			continue
		}
		paid := rawRecharge * discountRate
		out.CashOut.RawChannelRecharge += rawRecharge
		out.CashOut.DiscountedChannelRecharge += paid
		out.CashOut.RechargeRecords += records
		byChannel[cid] = &ohlaoCashflowChannelItem{
			ChannelID:      cid,
			ChannelName:    name,
			DiscountRate:   discountRate,
			RawRecharge:    rawRecharge,
			DiscountedPaid: paid,
			Records:        records,
		}
	}

	for _, row := range extCosts {
		out.CashOut.ExternalPurchaseCost += row.Amount
		out.CashOut.ExternalCostRecords++
	}

	out.CashOut.RawChannelRecharge = roundCashflowAmount(out.CashOut.RawChannelRecharge)
	out.CashOut.DiscountedChannelRecharge = roundCashflowAmount(out.CashOut.DiscountedChannelRecharge)
	out.CashOut.ExternalPurchaseCost = roundCashflowAmount(out.CashOut.ExternalPurchaseCost)
	out.CashOut.TotalPaid = roundCashflowAmount(out.CashOut.DiscountedChannelRecharge + out.CashOut.ExternalPurchaseCost)
	out.NetCashflow = roundCashflowAmount(out.CashIn.TotalRevenue - out.CashOut.TotalPaid)

	items := make([]ohlaoCashflowChannelItem, 0, len(byChannel))
	for _, item := range byChannel {
		item.RawRecharge = roundCashflowAmount(item.RawRecharge)
		item.DiscountedPaid = roundCashflowAmount(item.DiscountedPaid)
		items = append(items, *item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].DiscountedPaid != items[j].DiscountedPaid {
			return items[i].DiscountedPaid > items[j].DiscountedPaid
		}
		return items[i].ChannelID < items[j].ChannelID
	})
	out.Channels = items

	return out, nil
}

func finalizeCashflowCashIn(result *ohlaoCashflowCashIn, orderBonusRecords int64) {
	if result == nil {
		return
	}
	result.BalanceRechargeRevenue = roundCashflowAmount(result.BalanceRechargeRevenue)
	result.SubscriptionRevenue = roundCashflowAmount(result.SubscriptionRevenue)
	result.OnlineRevenue = roundCashflowAmount(result.BalanceRechargeRevenue + result.SubscriptionRevenue)
	result.OnlineOrders = result.BalanceOrders + result.SubscriptionOrders
	result.CDKRedeemRevenue = roundCashflowAmount(result.CDKRedeemRevenue)
	result.AdminManualRevenue = roundCashflowAmount(result.AdminManualRevenue)
	result.OrderBonusAmount = roundCashflowAmount(result.OrderBonusAmount)
	result.PromoBonusAmount = roundCashflowAmount(result.PromoBonusAmount)
	result.AffiliateTransferAmount = roundCashflowAmount(result.AffiliateTransferAmount)
	result.AffiliateAccruedAmount = roundCashflowAmount(result.AffiliateAccruedAmount)
	result.BonusCreditTotal = roundCashflowAmount(result.OrderBonusAmount + result.PromoBonusAmount + result.AffiliateTransferAmount)
	result.BonusCreditRecords = orderBonusRecords + result.PromoBonusRecords + result.AffiliateTransferOrders
	// Online payment, CDK redemption, and admin manual credits count toward real cash-in by default; bonuses remain separate.
	result.TotalRevenue = roundCashflowAmount(result.OnlineRevenue + result.CDKRedeemRevenue + result.AdminManualRevenue)
	result.TotalOrders = result.OnlineOrders + result.CDKRedeemOrders + result.AdminManualOrders
}

func querySub2CashIn(ctx context.Context, db *sql.DB, start, end time.Time) (ohlaoCashflowCashIn, error) {
	var (
		subRev, balRev, orderBonus float64
		subOrd, balOrd, bonusRecs  int64
		payErr                     error

		adminRev, cdkRev float64
		adminOrd, cdkOrd int64

		promoSum float64
		promoCnt int64

		affTransferAmt, affAccruedAmt float64
		affTransferCnt                int64
	)

	var wg sync.WaitGroup
	wg.Add(4)

	go func() {
		defer wg.Done()
		// Sub2API records refunds in credited units (amount), including bonus.
		// Apply the retained fraction to pay_amount per order, as in its payment stats.
		const paymentSQL = `
			select
				case when lower(coalesce(order_type, 'balance')) = 'subscription' then 'subscription' else 'balance' end as order_kind,
				sum(case
					when amount > 0 and refund_amount > 0 then
						round(greatest(pay_amount, 0) * greatest(amount - refund_amount, 0) / amount, 2)
					else greatest(pay_amount, 0)
				end),
				count(*),
				%s
			from payment_orders
			where upper(status) in ('COMPLETED', 'PARTIALLY_REFUNDED')
			  and completed_at >= $1 and completed_at < $2
			group by 1
		`
		const bonuses = `coalesce(sum(bonus_amount), 0), count(*) filter (where bonus_amount > 0)`
		rows, err := db.QueryContext(ctx, fmt.Sprintf(paymentSQL, bonuses), start, end)
		var pgErr *pq.Error
		if errors.As(err, &pgErr) && pgErr.Code == "42703" {
			// Older Sub2API schemas lack bonus_amount, but still record pay_amount.
			rows, err = db.QueryContext(ctx, fmt.Sprintf(paymentSQL, "0::numeric, 0::bigint"), start, end)
		}
		if err != nil {
			payErr = err
			return
		}
		defer rows.Close()
		for rows.Next() {
			var kind string
			var amount, bonus float64
			var orders, bonusCnt int64
			if scanErr := rows.Scan(&kind, &amount, &orders, &bonus, &bonusCnt); scanErr != nil {
				payErr = scanErr
				return
			}
			if kind == "subscription" {
				subRev += amount
				subOrd += orders
			} else {
				balRev += amount
				balOrd += orders
			}
			orderBonus += bonus
			bonusRecs += bonusCnt
		}
		if rowErr := rows.Err(); rowErr != nil {
			payErr = rowErr
		}
	}()

	// CDK redemption & admin manual balance adjustments (strictly positive credits for non-admin users).
	go func() {
		defer wg.Done()
		rcRows, rcErr := db.QueryContext(ctx, `
			select
				case
					when rc.type = 'admin_balance' then 'admin_manual'
					when rc.type = 'balance' and coalesce(rc.code, '') not like 'PAY-%' then 'cdk_redeem'
					else 'other'
				end as kind,
				coalesce(sum(rc.value), 0),
				count(*)
			from redeem_codes rc
			left join users u on u.id = rc.used_by
			where rc.used_at >= $1 and rc.used_at < $2
			  and rc.value > 0
			  and coalesce(u.role, '') <> 'admin'
			  and (rc.type = 'admin_balance' or (rc.type = 'balance' and coalesce(rc.code, '') not like 'PAY-%'))
			group by 1
		`, start, end)
		if rcErr != nil {
			return
		}
		defer rcRows.Close()
		for rcRows.Next() {
			var kind string
			var amount float64
			var cnt int64
			if scanErr := rcRows.Scan(&kind, &amount, &cnt); scanErr == nil {
				if kind == "admin_manual" {
					adminRev += amount
					adminOrd += cnt
				} else if kind == "cdk_redeem" {
					cdkRev += amount
					cdkOrd += cnt
				}
			}
		}
	}()

	// Promo code bonus grants (non-admin users).
	go func() {
		defer wg.Done()
		_ = db.QueryRowContext(ctx, `
			select coalesce(sum(p.bonus_amount), 0), count(*)
			from promo_code_usages p
			left join users u on u.id = p.user_id
			where p.used_at >= $1 and p.used_at < $2
			  and coalesce(p.bonus_amount, 0) > 0
			  and coalesce(u.role, '') <> 'admin'
		`, start, end).Scan(&promoSum, &promoCnt)
	}()

	// Affiliate rebate credits (transfer = credited into user wallet; accrue = accrued pending/earned).
	go func() {
		defer wg.Done()
		affRows, affErr := db.QueryContext(ctx, `
			select lower(coalesce(a.action, '')), coalesce(sum(a.amount), 0), count(*)
			from user_affiliate_ledger a
			left join users u on u.id = a.user_id
			where a.created_at >= $1 and a.created_at < $2
			  and coalesce(a.amount, 0) > 0
			  and coalesce(u.role, '') <> 'admin'
			group by 1
		`, start, end)
		if affErr != nil {
			return
		}
		defer affRows.Close()
		for affRows.Next() {
			var action string
			var amount float64
			var cnt int64
			if scanErr := affRows.Scan(&action, &amount, &cnt); scanErr == nil {
				if action == "transfer" {
					affTransferAmt += amount
					affTransferCnt += cnt
				} else if action == "accrue" {
					affAccruedAmt += amount
				}
			}
		}
	}()

	wg.Wait()
	if payErr != nil {
		return ohlaoCashflowCashIn{}, payErr
	}

	result := ohlaoCashflowCashIn{
		BalanceRechargeRevenue:  balRev,
		BalanceOrders:           balOrd,
		SubscriptionRevenue:     subRev,
		SubscriptionOrders:      subOrd,
		CDKRedeemRevenue:        cdkRev,
		CDKRedeemOrders:         cdkOrd,
		AdminManualRevenue:      adminRev,
		AdminManualOrders:       adminOrd,
		OrderBonusAmount:        orderBonus,
		PromoBonusAmount:        promoSum,
		PromoBonusRecords:       promoCnt,
		AffiliateTransferAmount: affTransferAmt,
		AffiliateTransferOrders: affTransferCnt,
		AffiliateAccruedAmount:  affAccruedAmt,
	}
	finalizeCashflowCashIn(&result, bonusRecs)
	return result, nil
}
