package api

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

const cashflowCacheTTL = 30 * time.Second

type ohlaoCashflowCacheEntry struct {
	snapshot ohlaoCashflowSummarySnapshot
	cachedAt time.Time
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

func ohlaoCashflowSummary(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	r := ohlaoBillingRangeFromQuery(c)
	force := strings.EqualFold(strings.TrimSpace(c.Query("force")), "1") ||
		strings.EqualFold(strings.TrimSpace(c.Query("force")), "true")
	cacheKey := r.Key + ":" + r.StartLabel + ":" + r.EndLabel
	if !force {
		d.cashflowMu.Lock()
		entry, ok := d.cashflowCache[cacheKey]
		d.cashflowMu.Unlock()
		if ok && time.Since(entry.cachedAt) < cashflowCacheTTL {
			c.JSON(http.StatusOK, gin.H{"data": entry.snapshot})
			return
		}
	}

	ctx, cancel := contextWithTimeout(c, 8*time.Second)
	defer cancel()

	snapshot, err := buildOHLaoCashflowSummary(ctx, d, r)
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}

	d.cashflowMu.Lock()
	if d.cashflowCache == nil {
		d.cashflowCache = make(map[string]ohlaoCashflowCacheEntry)
	}
	d.cashflowCache[cacheKey] = ohlaoCashflowCacheEntry{
		snapshot: snapshot,
		cachedAt: time.Now(),
	}
	d.cashflowMu.Unlock()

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

	if db, err := openSub2DB(ctx); err != nil {
		out.Sub2APIConnected = false
		out.Sub2APIError = err.Error()
	} else if cashIn, qErr := querySub2CashIn(ctx, db, r.Start, r.End); qErr != nil {
		out.Sub2APIConnected = false
		out.Sub2APIError = qErr.Error()
	} else {
		out.Sub2APIConnected = true
		out.CashIn = cashIn
	}

	var channels []storage.Channel
	if err := d.DB.WithContext(ctx).Find(&channels).Error; err != nil {
		return out, err
	}
	channelMap := make(map[uint]storage.Channel, len(channels))
	for _, ch := range channels {
		channelMap[ch.ID] = ch
	}

	var snapshots []storage.ChannelRechargeSnapshot
	if err := d.DB.WithContext(ctx).
		Where("kind = ? AND delta_amount > 0 AND sampled_at >= ? AND sampled_at < ?", "recharge", r.Start, r.End).
		Find(&snapshots).Error; err != nil {
		return out, err
	}

	byChannel := map[uint]*ohlaoCashflowChannelItem{}
	for _, snap := range snapshots {
		ch, hasChannel := channelMap[snap.ChannelID]
		discountRate := 1.0
		name := snap.ChannelName
		if hasChannel {
			discountRate = effectiveChannelDiscountRate(ch.DiscountRate)
			if ch.Name != "" {
				name = ch.Name
			}
		}
		paid := snap.DeltaAmount * discountRate
		out.CashOut.RawChannelRecharge += snap.DeltaAmount
		out.CashOut.DiscountedChannelRecharge += paid
		out.CashOut.RechargeRecords++

		item := byChannel[snap.ChannelID]
		if item == nil {
			item = &ohlaoCashflowChannelItem{
				ChannelID:    snap.ChannelID,
				ChannelName:  name,
				DiscountRate: discountRate,
			}
			byChannel[snap.ChannelID] = item
		}
		item.RawRecharge += snap.DeltaAmount
		item.DiscountedPaid += paid
		item.Records++
	}

	extQuery := d.DB.WithContext(ctx).
		Where("cost_date >= ? AND cost_date <= ?", r.StartLabel, r.EndLabel)
	if !isClosedOHLaoCalendarMonth(r) {
		extQuery = extQuery.Where("cost_category <> ? AND entity_kind <> ?", "monthly_adjustment", "monthly_close_evidence")
	}
	var extCosts []storage.OHLaoBusinessExternalCost
	if err := extQuery.Find(&extCosts).Error; err != nil {
		return out, err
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
	var result ohlaoCashflowCashIn
	var orderBonusRecords int64

	rows, err := db.QueryContext(ctx, `
		select
			case when lower(coalesce(order_type, 'balance')) = 'subscription' then 'subscription' else 'balance' end as order_kind,
			coalesce(sum(greatest(amount - coalesce(refund_amount, 0), 0)), 0),
			count(*),
			coalesce(sum(coalesce(bonus_amount, 0)), 0),
			coalesce(sum(case when coalesce(bonus_amount, 0) > 0 then 1 else 0 end), 0)
		from payment_orders
		where upper(status) = 'COMPLETED'
		  and completed_at >= $1 and completed_at < $2
		group by 1
	`, start, end)
	if err != nil {
		// Backward-compatible fallback for older schemas without bonus_amount.
		rows, err = db.QueryContext(ctx, `
			select
				case when lower(coalesce(order_type, 'balance')) = 'subscription' then 'subscription' else 'balance' end as order_kind,
				coalesce(sum(greatest(amount - coalesce(refund_amount, 0), 0)), 0),
				count(*),
				0::numeric,
				0::bigint
			from payment_orders
			where upper(status) = 'COMPLETED'
			  and completed_at >= $1 and completed_at < $2
			group by 1
		`, start, end)
		if err != nil {
			return ohlaoCashflowCashIn{}, err
		}
	}
	for rows.Next() {
		var kind string
		var amount, bonus float64
		var orders, bonusCnt int64
		if scanErr := rows.Scan(&kind, &amount, &orders, &bonus, &bonusCnt); scanErr != nil {
			rows.Close()
			return ohlaoCashflowCashIn{}, scanErr
		}
		if kind == "subscription" {
			result.SubscriptionRevenue += amount
			result.SubscriptionOrders += orders
		} else {
			result.BalanceRechargeRevenue += amount
			result.BalanceOrders += orders
		}
		result.OrderBonusAmount += bonus
		orderBonusRecords += bonusCnt
	}
	if rowErr := rows.Err(); rowErr != nil {
		rows.Close()
		return ohlaoCashflowCashIn{}, rowErr
	}
	rows.Close()

	// CDK redemption & admin manual balance adjustments (strictly positive credits for non-admin users).
	if rcRows, rcErr := db.QueryContext(ctx, `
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
	`, start, end); rcErr == nil {
		for rcRows.Next() {
			var kind string
			var amount float64
			var cnt int64
			if scanErr := rcRows.Scan(&kind, &amount, &cnt); scanErr == nil {
				if kind == "admin_manual" {
					result.AdminManualRevenue += amount
					result.AdminManualOrders += cnt
				} else if kind == "cdk_redeem" {
					result.CDKRedeemRevenue += amount
					result.CDKRedeemOrders += cnt
				}
			}
		}
		rcRows.Close()
	}

	// Promo code bonus grants (non-admin users).
	var promoSum float64
	var promoCnt int64
	if err := db.QueryRowContext(ctx, `
		select coalesce(sum(p.bonus_amount), 0), count(*)
		from promo_code_usages p
		left join users u on u.id = p.user_id
		where p.used_at >= $1 and p.used_at < $2
		  and coalesce(p.bonus_amount, 0) > 0
		  and coalesce(u.role, '') <> 'admin'
	`, start, end).Scan(&promoSum, &promoCnt); err == nil {
		result.PromoBonusAmount = promoSum
		result.PromoBonusRecords = promoCnt
	}

	// Affiliate rebate credits (transfer = credited into user wallet; accrue = accrued pending/earned).
	if affRows, affErr := db.QueryContext(ctx, `
		select lower(coalesce(a.action, '')), coalesce(sum(a.amount), 0), count(*)
		from user_affiliate_ledger a
		left join users u on u.id = a.user_id
		where a.created_at >= $1 and a.created_at < $2
		  and coalesce(a.amount, 0) > 0
		  and coalesce(u.role, '') <> 'admin'
		group by 1
	`, start, end); affErr == nil {
		for affRows.Next() {
			var action string
			var amount float64
			var cnt int64
			if scanErr := affRows.Scan(&action, &amount, &cnt); scanErr == nil {
				if action == "transfer" {
					result.AffiliateTransferAmount += amount
					result.AffiliateTransferOrders += cnt
				} else if action == "accrue" {
					result.AffiliateAccruedAmount += amount
				}
			}
		}
		affRows.Close()
	}

	finalizeCashflowCashIn(&result, orderBonusRecords)
	return result, nil
}
