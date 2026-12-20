package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

// The subscription ledger deliberately has no profit field. A package sale is
// revenue on the successful payment date; later subscription usage is shown
// as usage only and is excluded from the normal operating dashboard.
type ohlaoSubscriptionLedgerDay struct {
	Date           string  `json:"date"`
	PaymentRevenue float64 `json:"payment_revenue"`
	UsageCost      float64 `json:"usage_cost"`
	UsageRequests  int64   `json:"usage_requests"`
	Orders         int64   `json:"orders"`
}

type ohlaoSubscriptionLedgerOrder struct {
	ID                  int64      `json:"id"`
	UserEmail           string     `json:"user_email"`
	PlanID              *int64     `json:"plan_id,omitempty"`
	SubscriptionGroupID *int64     `json:"subscription_group_id,omitempty"`
	PlanName            string     `json:"plan_name,omitempty"`
	Amount              float64    `json:"amount"`
	RefundAmount        float64    `json:"refund_amount"`
	CompletedAt         *time.Time `json:"completed_at,omitempty"`
}

type ohlaoActiveSubscription struct {
	ID              int64      `json:"id"`
	UserEmail       string     `json:"user_email"`
	GroupName       string     `json:"group_name,omitempty"`
	Status          string     `json:"status"`
	DailyUsageUSD   float64    `json:"daily_usage_usd"`
	WeeklyUsageUSD  float64    `json:"weekly_usage_usd"`
	MonthlyUsageUSD float64    `json:"monthly_usage_usd"`
	DailyLimitUSD   *float64   `json:"daily_limit_usd,omitempty"`
	WeeklyLimitUSD  *float64   `json:"weekly_limit_usd,omitempty"`
	MonthlyLimitUSD *float64   `json:"monthly_limit_usd,omitempty"`
	StartsAt        *time.Time `json:"starts_at,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	Notes           string     `json:"notes,omitempty"`
}

type ohlaoSubscriptionLedgerSnapshot struct {
	RangeKey            string                         `json:"range_key"`
	RangeLabel          string                         `json:"range_label"`
	RangeStart          string                         `json:"range_start"`
	RangeEnd            string                         `json:"range_end"`
	GeneratedAt         time.Time                      `json:"generated_at"`
	Summary             ohlaoSubscriptionLedgerSummary `json:"summary"`
	Days                []ohlaoSubscriptionLedgerDay   `json:"days"`
	Orders              []ohlaoSubscriptionLedgerOrder `json:"orders"`
	ActiveSubscriptions []ohlaoActiveSubscription      `json:"active_subscriptions"`
}

type ohlaoSubscriptionLedgerSummary struct {
	PaymentRevenue      float64 `json:"payment_revenue"`
	UsageCost           float64 `json:"usage_cost"`
	UsageRequests       int64   `json:"usage_requests"`
	Orders              int64   `json:"orders"`
	ActiveSubscriptions int64   `json:"active_subscriptions"`
}

const (
	subscriptionLedgerCacheTTL        = 30 * time.Second
	subscriptionLedgerCacheMaxEntries = 32
)

type subscriptionLedgerCacheEntry struct {
	snapshot ohlaoSubscriptionLedgerSnapshot
	cachedAt time.Time
}

var subscriptionLedgerCache = struct {
	sync.Mutex
	entries map[string]subscriptionLedgerCacheEntry
}{entries: map[string]subscriptionLedgerCacheEntry{}}

func readSubscriptionLedgerCache(cacheKey string, now time.Time) (ohlaoSubscriptionLedgerSnapshot, bool) {
	subscriptionLedgerCache.Lock()
	defer subscriptionLedgerCache.Unlock()
	entry, ok := subscriptionLedgerCache.entries[cacheKey]
	if !ok {
		return ohlaoSubscriptionLedgerSnapshot{}, false
	}
	if now.Sub(entry.cachedAt) >= subscriptionLedgerCacheTTL {
		delete(subscriptionLedgerCache.entries, cacheKey)
		return ohlaoSubscriptionLedgerSnapshot{}, false
	}
	return entry.snapshot, true
}

func storeSubscriptionLedgerCache(cacheKey string, snapshot ohlaoSubscriptionLedgerSnapshot, now time.Time) {
	subscriptionLedgerCache.Lock()
	defer subscriptionLedgerCache.Unlock()
	if subscriptionLedgerCache.entries == nil {
		subscriptionLedgerCache.entries = make(map[string]subscriptionLedgerCacheEntry)
	}
	for k, existing := range subscriptionLedgerCache.entries {
		if now.Sub(existing.cachedAt) >= subscriptionLedgerCacheTTL {
			delete(subscriptionLedgerCache.entries, k)
		}
	}
	if _, exists := subscriptionLedgerCache.entries[cacheKey]; !exists {
		for len(subscriptionLedgerCache.entries) >= subscriptionLedgerCacheMaxEntries {
			oldestKey := ""
			var oldestAt time.Time
			for k, existing := range subscriptionLedgerCache.entries {
				if oldestKey == "" || existing.cachedAt.Before(oldestAt) {
					oldestKey = k
					oldestAt = existing.cachedAt
				}
			}
			if oldestKey == "" {
				break
			}
			delete(subscriptionLedgerCache.entries, oldestKey)
		}
	}
	subscriptionLedgerCache.entries[cacheKey] = subscriptionLedgerCacheEntry{snapshot: snapshot, cachedAt: now}
}

func ohlaoSubscriptionLedger(c *gin.Context, d *Deps) {
	if d == nil {
		fail(c, http.StatusInternalServerError, errors.New("ops services are not configured"))
		return
	}
	r := ohlaoBillingRangeFromQuery(c)
	force := strings.EqualFold(strings.TrimSpace(c.Query("force")), "1") ||
		strings.EqualFold(strings.TrimSpace(c.Query("force")), "true")
	cacheKey := r.Key + ":" + r.StartLabel + ":" + r.EndLabel
	if !force {
		if cached, ok := readSubscriptionLedgerCache(cacheKey, time.Now()); ok {
			c.JSON(http.StatusOK, gin.H{"data": cached})
			return
		}
	}

	ctx, cancel := contextWithTimeout(c, 8*time.Second)
	defer cancel()
	db, err := openSub2DB(ctx)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}

	days := map[string]*ohlaoSubscriptionLedgerDay{}
	ensureDay := func(date string) *ohlaoSubscriptionLedgerDay {
		day := days[date]
		if day == nil {
			day = &ohlaoSubscriptionLedgerDay{Date: date}
			days[date] = day
		}
		return day
	}

	paymentRows, err := db.QueryContext(ctx, `
		select
			to_char(completed_at at time zone 'Asia/Shanghai', 'YYYY-MM-DD') as business_date,
			coalesce(sum(case
				when amount > 0 and coalesce(refund_amount, 0) > 0 then
					round(greatest(coalesce(pay_amount, amount), 0) * greatest(amount - coalesce(refund_amount, 0), 0) / amount, 2)
				else greatest(coalesce(pay_amount, amount), 0)
			end), 0),
			count(*)
		from payment_orders
		where upper(status) in ('COMPLETED', 'PARTIALLY_REFUNDED')
		  and lower(coalesce(order_type, 'balance')) = 'subscription'
		  and completed_at >= $1 and completed_at < $2
		group by 1
	`, r.Start, r.End)
	var pgErr *pq.Error
	if errors.As(err, &pgErr) && pgErr.Code == "42703" {
		paymentRows, err = db.QueryContext(ctx, `
			select
				to_char(completed_at at time zone 'Asia/Shanghai', 'YYYY-MM-DD') as business_date,
				coalesce(sum(greatest(amount - coalesce(refund_amount, 0), 0)), 0),
				count(*)
			from payment_orders
			where upper(status) in ('COMPLETED', 'PARTIALLY_REFUNDED')
			  and lower(coalesce(order_type, 'balance')) = 'subscription'
			  and completed_at >= $1 and completed_at < $2
			group by 1
		`, r.Start, r.End)
	}
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	for paymentRows.Next() {
		var date string
		var revenue float64
		var orders int64
		if err := paymentRows.Scan(&date, &revenue, &orders); err != nil {
			_ = paymentRows.Close()
			fail(c, http.StatusBadGateway, err)
			return
		}
		day := ensureDay(date)
		day.PaymentRevenue = revenue
		day.Orders = orders
	}
	if err := paymentRows.Err(); err != nil {
		_ = paymentRows.Close()
		fail(c, http.StatusBadGateway, err)
		return
	}
	_ = paymentRows.Close()

	usageRows, err := db.QueryContext(ctx, `
		select
			to_char(created_at at time zone 'Asia/Shanghai', 'YYYY-MM-DD') as business_date,
			coalesce(sum(actual_cost), 0),
			count(*)
		from usage_logs
		where subscription_id is not null
		  and created_at >= $1 and created_at < $2
		group by 1
	`, r.Start, r.End)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	for usageRows.Next() {
		var date string
		var usage float64
		var requests int64
		if err := usageRows.Scan(&date, &usage, &requests); err != nil {
			_ = usageRows.Close()
			fail(c, http.StatusBadGateway, err)
			return
		}
		day := ensureDay(date)
		day.UsageCost = usage
		day.UsageRequests = requests
	}
	if err := usageRows.Err(); err != nil {
		_ = usageRows.Close()
		fail(c, http.StatusBadGateway, err)
		return
	}
	_ = usageRows.Close()

	ordersRows, err := db.QueryContext(ctx, `
		select
			po.id,
			coalesce(po.user_email, ''),
			po.plan_id,
			po.subscription_group_id,
			coalesce(sp.name, ''),
			greatest(coalesce(po.pay_amount, po.amount), 0),
			case
				when po.amount > 0 and coalesce(po.refund_amount, 0) > 0 then
					round(greatest(coalesce(po.pay_amount, po.amount), 0) - round(greatest(coalesce(po.pay_amount, po.amount), 0) * greatest(po.amount - coalesce(po.refund_amount, 0), 0) / po.amount, 2), 2)
				else 0
			end,
			po.completed_at
		from payment_orders po
		left join subscription_plans sp on sp.id = po.plan_id
		where upper(po.status) in ('COMPLETED', 'PARTIALLY_REFUNDED')
		  and lower(coalesce(po.order_type, 'balance')) = 'subscription'
		  and po.completed_at >= $1 and po.completed_at < $2
		order by po.completed_at desc, po.id desc
		limit 2000
	`, r.Start, r.End)
	var ordersPGErr *pq.Error
	if errors.As(err, &ordersPGErr) && ordersPGErr.Code == "42703" {
		ordersRows, err = db.QueryContext(ctx, `
			select
				po.id,
				coalesce(po.user_email, ''),
				po.plan_id,
				po.subscription_group_id,
				coalesce(sp.name, ''),
				po.amount,
				coalesce(po.refund_amount, 0),
				po.completed_at
			from payment_orders po
			left join subscription_plans sp on sp.id = po.plan_id
			where upper(po.status) in ('COMPLETED', 'PARTIALLY_REFUNDED')
			  and lower(coalesce(po.order_type, 'balance')) = 'subscription'
			  and po.completed_at >= $1 and po.completed_at < $2
			order by po.completed_at desc, po.id desc
			limit 2000
		`, r.Start, r.End)
	}
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	orders := []ohlaoSubscriptionLedgerOrder{}
	for ordersRows.Next() {
		var item ohlaoSubscriptionLedgerOrder
		var completed sql.NullTime
		if err := ordersRows.Scan(&item.ID, &item.UserEmail, &item.PlanID, &item.SubscriptionGroupID, &item.PlanName, &item.Amount, &item.RefundAmount, &completed); err != nil {
			_ = ordersRows.Close()
			fail(c, http.StatusBadGateway, err)
			return
		}
		if completed.Valid {
			value := completed.Time
			item.CompletedAt = &value
		}
		orders = append(orders, item)
	}
	if err := ordersRows.Err(); err != nil {
		_ = ordersRows.Close()
		fail(c, http.StatusBadGateway, err)
		return
	}
	_ = ordersRows.Close()

	activeSubscriptions, activeSubscriptionCount, err := loadActiveSub2APISubscriptions(ctx, db)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}

	dayList := make([]ohlaoSubscriptionLedgerDay, 0, len(days))
	var summary ohlaoSubscriptionLedgerSummary
	for _, day := range days {
		dayList = append(dayList, *day)
		summary.PaymentRevenue += day.PaymentRevenue
		summary.UsageCost += day.UsageCost
		summary.UsageRequests += day.UsageRequests
		summary.Orders += day.Orders
	}
	summary.ActiveSubscriptions = activeSubscriptionCount
	sort.Slice(dayList, func(i, j int) bool { return dayList[i].Date > dayList[j].Date })

	snapshot := ohlaoSubscriptionLedgerSnapshot{
		RangeKey: r.Key, RangeLabel: r.Label, RangeStart: r.StartLabel, RangeEnd: r.EndLabel,
		GeneratedAt: time.Now(), Summary: summary, Days: dayList, Orders: orders, ActiveSubscriptions: activeSubscriptions,
	}
	storeSubscriptionLedgerCache(cacheKey, snapshot, time.Now())

	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func loadActiveSub2APISubscriptions(ctx context.Context, db *sql.DB) ([]ohlaoActiveSubscription, int64, error) {
	var total int64
	rows, err := db.QueryContext(ctx, `
		select
			count(*) over (),
			us.id,
			coalesce(u.email, ''),
			coalesce(g.name, ''),
			coalesce(us.status, ''),
			coalesce(us.daily_usage_usd, 0),
			coalesce(us.weekly_usage_usd, 0),
			coalesce(us.monthly_usage_usd, 0),
			g.daily_limit_usd,
			g.weekly_limit_usd,
			g.monthly_limit_usd,
			us.starts_at,
			us.expires_at,
			coalesce(us.notes, '')
		from public.user_subscriptions us
		left join public.users u on u.id = us.user_id
		left join public.groups g on g.id = us.group_id
		where us.deleted_at is null
		  and lower(coalesce(us.status, '')) = 'active'
		  and (us.starts_at is null or us.starts_at <= now())
		  and (us.expires_at is null or us.expires_at > now())
		order by us.monthly_usage_usd desc, us.id desc
		limit 200
	`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []ohlaoActiveSubscription{}
	for rows.Next() {
		var item ohlaoActiveSubscription
		var dailyLimit, weeklyLimit, monthlyLimit sql.NullFloat64
		var startsAt, expiresAt sql.NullTime
		if err := rows.Scan(
			&total,
			&item.ID,
			&item.UserEmail,
			&item.GroupName,
			&item.Status,
			&item.DailyUsageUSD,
			&item.WeeklyUsageUSD,
			&item.MonthlyUsageUSD,
			&dailyLimit,
			&weeklyLimit,
			&monthlyLimit,
			&startsAt,
			&expiresAt,
			&item.Notes,
		); err != nil {
			return nil, 0, err
		}
		if dailyLimit.Valid {
			v := dailyLimit.Float64
			item.DailyLimitUSD = &v
		}
		if weeklyLimit.Valid {
			v := weeklyLimit.Float64
			item.WeeklyLimitUSD = &v
		}
		if monthlyLimit.Valid {
			v := monthlyLimit.Float64
			item.MonthlyLimitUSD = &v
		}
		if startsAt.Valid {
			v := startsAt.Time
			item.StartsAt = &v
		}
		if expiresAt.Valid {
			v := expiresAt.Time
			item.ExpiresAt = &v
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}
