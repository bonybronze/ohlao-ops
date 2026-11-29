package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const newAPIQuotaPerUnit = 500000.0

var newAPIDBCache = struct {
	sync.Mutex
	dsn string
	db  *sql.DB
}{}

type ownedSiteNewAPISnapshot struct {
	GeneratedAt time.Time                    `json:"generated_at"`
	Source      ohlaoSourceState             `json:"source"`
	SiteID      uint                         `json:"site_id"`
	SiteName    string                       `json:"site_name"`
	Summary     ownedSiteNewAPISummary       `json:"summary"`
	Channels    []ownedSiteNewAPIChannel     `json:"channels"`
	RecentUsage []ownedSiteNewAPIRecentUsage `json:"recent_usage"`
}

type ownedSiteNewAPISummary struct {
	Customers       int64   `json:"customers"`
	ActiveCustomers int64   `json:"active_customers"`
	Channels        int64   `json:"channels"`
	ActiveChannels  int64   `json:"active_channels"`
	Tokens          int64   `json:"tokens"`
	TodayRequests   int64   `json:"today_requests"`
	TodayRevenue    float64 `json:"today_revenue"`
	TodayErrors     int64   `json:"today_errors"`
}

type ownedSiteNewAPIChannel struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Status       int64   `json:"status"`
	Balance      float64 `json:"balance"`
	UsedQuota    float64 `json:"used_quota"`
	ResponseTime int64   `json:"response_time"`
	Models       string  `json:"models"`
}

type ownedSiteNewAPIRecentUsage struct {
	ID          int64   `json:"id"`
	CreatedAt   int64   `json:"created_at"`
	Username    string  `json:"username"`
	Model       string  `json:"model"`
	ChannelName string  `json:"channel_name"`
	Amount      float64 `json:"amount"`
	DurationMS  int64   `json:"duration_ms"`
	Stream      bool    `json:"stream"`
}

func getOwnedSiteNewAPIInstanceSnapshot(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	site, err := d.OwnedSites.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if strings.ToLower(strings.TrimSpace(site.SiteKind)) != "newapi" {
		fail(c, http.StatusBadRequest, errors.New("selected site is not a NewAPI instance"))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	db, err := openNewAPIInstanceDB(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	snapshot, err := loadOwnedSiteNewAPISnapshot(ctx, db, id, site.Name)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

func openNewAPIInstanceDB(ctx context.Context) (*sql.DB, error) {
	dsn := strings.TrimSpace(os.Getenv("NEWAPI_DATABASE_DSN"))
	if dsn == "" {
		return nil, errors.New("NewAPI instance data source is not configured")
	}
	newAPIDBCache.Lock()
	defer newAPIDBCache.Unlock()
	if newAPIDBCache.db != nil && newAPIDBCache.dsn == dsn {
		return newAPIDBCache.db, nil
	}
	if newAPIDBCache.db != nil {
		_ = newAPIDBCache.db.Close()
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	newAPIDBCache.dsn = dsn
	newAPIDBCache.db = db
	return db, nil
}

func loadOwnedSiteNewAPISnapshot(ctx context.Context, db *sql.DB, siteID uint, siteName string) (ownedSiteNewAPISnapshot, error) {
	out := ownedSiteNewAPISnapshot{
		GeneratedAt: time.Now(),
		Source:      ohlaoSourceState{Connected: true},
		SiteID:      siteID,
		SiteName:    siteName,
		Channels:    []ownedSiteNewAPIChannel{},
		RecentUsage: []ownedSiteNewAPIRecentUsage{},
	}
	start := startOfShanghaiDay(time.Now()).Unix()
	if err := db.QueryRowContext(ctx, `
		select
			count(*) filter (where role <> 100 and deleted_at is null),
			count(*) filter (where role <> 100 and deleted_at is null and status = 1)
		from users
	`).Scan(&out.Summary.Customers, &out.Summary.ActiveCustomers); err != nil {
		return out, err
	}
	if err := db.QueryRowContext(ctx, `
		select count(*), count(*) filter (where status = 1) from channels
	`).Scan(&out.Summary.Channels, &out.Summary.ActiveChannels); err != nil {
		return out, err
	}
	if err := db.QueryRowContext(ctx, `
		select count(*) from tokens where deleted_at is null and status = 1
	`).Scan(&out.Summary.Tokens); err != nil {
		return out, err
	}
	var todayQuota int64
	if err := db.QueryRowContext(ctx, `
		select
			count(*) filter (where channel_id > 0),
			coalesce(sum(quota) filter (where channel_id > 0), 0),
			count(*) filter (where channel_id > 0 and type = 5)
		from logs where created_at >= $1
	`, start).Scan(&out.Summary.TodayRequests, &todayQuota, &out.Summary.TodayErrors); err != nil {
		return out, err
	}
	out.Summary.TodayRevenue = quotaToCurrency(todayQuota)

	rows, err := db.QueryContext(ctx, `
		select id, coalesce(name, ''), status, coalesce(balance, 0), used_quota,
		       response_time, coalesce(models, '')
		from channels order by status desc, priority asc, id asc
	`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var item ownedSiteNewAPIChannel
		var balance float64
		var usedQuota int64
		if err := rows.Scan(&item.ID, &item.Name, &item.Status, &balance, &usedQuota, &item.ResponseTime, &item.Models); err != nil {
			rows.Close()
			return out, err
		}
		item.Balance = balance
		item.UsedQuota = quotaToCurrency(usedQuota)
		out.Channels = append(out.Channels, item)
	}
	if err := rows.Close(); err != nil {
		return out, err
	}

	usageRows, err := db.QueryContext(ctx, `
		select id, created_at, coalesce(username, ''), coalesce(model_name, ''),
		       coalesce(channel_name, ''), quota, use_time, is_stream
		from logs where channel_id > 0 order by id desc limit 20
	`)
	if err != nil {
		return out, err
	}
	for usageRows.Next() {
		var item ownedSiteNewAPIRecentUsage
		var quota int64
		if err := usageRows.Scan(&item.ID, &item.CreatedAt, &item.Username, &item.Model, &item.ChannelName, &quota, &item.DurationMS, &item.Stream); err != nil {
			usageRows.Close()
			return out, err
		}
		item.Amount = quotaToCurrency(quota)
		out.RecentUsage = append(out.RecentUsage, item)
	}
	if err := usageRows.Close(); err != nil {
		return out, err
	}
	sort.SliceStable(out.Channels, func(i, j int) bool {
		if out.Channels[i].Status != out.Channels[j].Status {
			return out.Channels[i].Status > out.Channels[j].Status
		}
		return out.Channels[i].ID < out.Channels[j].ID
	})
	return out, nil
}

func startOfShanghaiDay(now time.Time) time.Time {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*60*60)
	}
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

func quotaToCurrency(quota int64) float64 {
	return float64(quota) / newAPIQuotaPerUnit
}
