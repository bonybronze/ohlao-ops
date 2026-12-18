package api

import (
	"context"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type instanceTotals struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Revenue      *float64 `json:"revenue"`
	Requests     int64    `json:"requests"`
	AssignedCost float64  `json:"assigned_cost"`
}

type overviewCosts struct {
	Recorded     float64 `json:"recorded"`
	Pending      float64 `json:"pending"`
	EvidenceDays int     `json:"evidence_days"`
	PendingDays  int     `json:"pending_days"`
	assigned     map[string]float64
}

type costDay struct {
	ChannelID uint
	CostDate  string
}

type keyDayCost struct {
	ChannelID uint
	CostDate  string
	APIKeyID  int64
	Amount    float64
}

// The database enforces a unique daily total per channel and unique upstream
// usage IDs per channel. A daily total and its details are alternative evidence.
func attributeOverviewCosts(sites []storage.OwnedSite, instances map[string]*storage.OwnedSite, channels []storage.Channel, days []storage.ChannelCostDaily, usage []keyDayCost) overviewCosts {
	result := overviewCosts{assigned: map[string]float64{}}
	factors := map[uint]float64{}
	for _, ch := range channels {
		factors[ch.ID] = effectiveChannelDiscountRate(ch.DiscountRate)
	}
	// An empty owner marks conflicting or retired bindings. Never give a
	// retired site's costs to a remaining site just because it is online.
	owners := map[uint]map[int64]string{}
	for i := range sites {
		if !ownedSiteIsPool(&sites[i]) {
			continue
		}
		for _, b := range sites[i].GatewayBindings {
			if b.ChannelID == 0 {
				continue
			}
			if owners[b.ChannelID] == nil {
				owners[b.ChannelID] = map[int64]string{}
			}
			owner := b.InstanceID
			if _, ok := instances[owner]; !ok || !sites[i].Enabled {
				owner = ""
			}
			keys := owners[b.ChannelID]
			if prev, ok := keys[b.UpstreamKeyID]; ok && prev != owner {
				owner = ""
			}
			keys[b.UpstreamKeyID] = owner
		}
	}
	details := map[costDay][]keyDayCost{}
	totals := map[costDay]float64{}
	for _, u := range usage {
		day := costDay{u.ChannelID, u.CostDate}
		details[day] = append(details[day], u)
		totals[day] += u.Amount
	}
	for _, row := range days {
		totals[costDay{row.ChannelID, row.CostDate}] = row.Cost
	}
	for day, amount := range totals {
		factor, known := factors[day.ChannelID]
		if !known {
			factor = 1
		}
		keys := owners[day.ChannelID]
		result.EvidenceDays++
		result.Recorded += amount * factor
		pending := false
		add := func(owner string, cost float64) {
			if owner == "" || !known {
				result.Pending += cost * factor
				pending = true
				return
			}
			result.assigned[owner] += cost * factor
		}
		// A channel-wide binding is sufficient only when no other owner
		// claims a key on this channel. Key-only bindings need actual usage.
		sole := keys[0]
		for _, v := range keys {
			if v != sole {
				sole = ""
				break
			}
		}
		rows := details[day]
		sum := 0.0
		for _, u := range rows {
			sum += u.Amount
		}
		switch {
		case sole != "":
			add(sole, amount)
		case len(rows) == 0 || math.Abs(sum-amount) > 0.000001:
			add("", amount)
		default:
			for _, u := range rows {
				owner := keys[u.APIKeyID]
				if u.APIKeyID <= 0 {
					owner = ""
				}
				add(owner, u.Amount)
			}
		}
		if pending {
			result.PendingDays++
		}
	}
	return result
}

func readOverviewCosts(ctx context.Context, d *Deps, r ohlaoBillingRange, sites []storage.OwnedSite, instances map[string]*storage.OwnedSite) (*overviewCosts, error) {
	channels, err := d.Channels.List()
	if err != nil {
		return nil, err
	}
	var days []storage.ChannelCostDaily
	var usage []keyDayCost
	db := d.DB.WithContext(ctx)
	if err = db.Where("cost_date >= ? AND cost_date <= ?", r.StartLabel, r.EndLabel).Find(&days).Error; err != nil {
		return nil, err
	}
	if err = db.Model(&storage.ChannelUsageRecord{}).Select("channel_id, cost_date, api_key_id, sum(actual_cost) AS amount").Where("cost_date >= ? AND cost_date <= ?", r.StartLabel, r.EndLabel).Group("channel_id, cost_date, api_key_id").Scan(&usage).Error; err != nil {
		return nil, err
	}
	result := attributeOverviewCosts(sites, instances, channels, days, usage)
	return &result, nil
}

func getInstanceOverview(c *gin.Context, d *Deps) {
	sites, err := d.OwnedSites.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	instances := billingInstances(sites)
	r := ohlaoBillingRangeFromQuery(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	// One unavailable main site must not consume the other site's deadline.
	rows := make([]instanceTotals, len(instances))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	index := 0
	for id, site := range instances {
		i := index
		index++
		rows[i] = instanceTotals{ID: id, Name: "Sub2API"}
		if site != nil {
			rows[i].Name = site.Name
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			row := &rows[i]
			if site == nil {
				data := loadOHLaoBillingSummary(ctx, d, r)
				if data.Source.Connected {
					row.Revenue = &data.TodayCustomerRevenue
					row.Requests = data.TodayRequests
				}
			} else {
				if raw, readErr := readNewAPIBilling(ctx, d, site, r); readErr == nil {
					var quota int64
					for _, item := range raw.Rows {
						quota += item.CustomerQuota
						row.Requests += item.CustomerRequests
					}
					revenue := quotaToCurrencyWithUnit(quota, raw.QuotaPerUnit)
					row.Revenue = &revenue
				}
			}
		}()
	}
	costs, err := readOverviewCosts(ctx, d, r, sites, instances)
	wg.Wait()
	if err == nil {
		for i := range rows {
			rows[i].AssignedCost = costs.assigned[rows[i].ID]
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"instances": rows, "costs": costs, "start_date": r.StartLabel, "end_date": r.EndLabel}})
}
