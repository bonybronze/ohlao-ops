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

type ohlaoCashflowCashIn struct {
	BalanceRechargeRevenue float64 `json:"balance_recharge_revenue"`
	BalanceOrders          int64   `json:"balance_orders"`
	SubscriptionRevenue    float64 `json:"subscription_revenue"`
	SubscriptionOrders     int64   `json:"subscription_orders"`
	TotalRevenue           float64 `json:"total_revenue"`
	TotalOrders            int64   `json:"total_orders"`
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

func querySub2CashIn(ctx context.Context, db *sql.DB, start, end time.Time) (ohlaoCashflowCashIn, error) {
	rows, err := db.QueryContext(ctx, `
		select
			case when lower(coalesce(order_type, 'balance')) = 'subscription' then 'subscription' else 'balance' end as order_kind,
			coalesce(sum(greatest(amount - coalesce(refund_amount, 0), 0)), 0),
			count(*)
		from payment_orders
		where upper(status) = 'COMPLETED'
		  and completed_at >= $1 and completed_at < $2
		group by 1
	`, start, end)
	if err != nil {
		return ohlaoCashflowCashIn{}, err
	}
	defer rows.Close()

	var result ohlaoCashflowCashIn
	for rows.Next() {
		var kind string
		var amount float64
		var orders int64
		if err := rows.Scan(&kind, &amount, &orders); err != nil {
			return ohlaoCashflowCashIn{}, err
		}
		if kind == "subscription" {
			result.SubscriptionRevenue += amount
			result.SubscriptionOrders += orders
		} else {
			result.BalanceRechargeRevenue += amount
			result.BalanceOrders += orders
		}
	}
	if err := rows.Err(); err != nil {
		return ohlaoCashflowCashIn{}, err
	}
	result.BalanceRechargeRevenue = roundCashflowAmount(result.BalanceRechargeRevenue)
	result.SubscriptionRevenue = roundCashflowAmount(result.SubscriptionRevenue)
	result.TotalRevenue = roundCashflowAmount(result.BalanceRechargeRevenue + result.SubscriptionRevenue)
	result.TotalOrders = result.BalanceOrders + result.SubscriptionOrders
	return result, nil
}
