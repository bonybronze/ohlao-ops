package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ohlaoRateGuardStaleAfter = 3 * time.Minute

type ohlaoRateGuardChannelStatus struct {
	ChannelID           uint       `json:"channel_id"`
	ChannelName         string     `json:"channel_name"`
	Failed              bool       `json:"failed"`
	Error               string     `json:"error,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	FailureSince        *time.Time `json:"failure_since,omitempty"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
}

type ohlaoRateGuardUnknownBreakdown struct {
	ChannelDisabled      int `json:"channel_disabled"`
	ChannelFetchError    int `json:"channel_fetch_error"`
	NoChannelMatch       int `json:"no_channel_match"`
	UnmappedKey          int `json:"unmapped_key"`
	MissingUpstreamRatio int `json:"missing_upstream_ratio"`
}

type ohlaoRateGuardUnknownSample struct {
	AccountID   int64  `json:"account_id"`
	AccountName string `json:"account_name"`
	GroupID     int64  `json:"group_id"`
	GroupName   string `json:"group_name"`
	ChannelID   uint   `json:"channel_id,omitempty"`
	ChannelName string `json:"channel_name,omitempty"`
	Reason      string `json:"reason"`
	Detail      string `json:"detail,omitempty"`
}

const maxOHLaoRateGuardUnknownSamples = 30

type ohlaoRateGuardStatus struct {
	State                      string                         `json:"state"`
	LastRunAt                  *time.Time                     `json:"last_run_at,omitempty"`
	LastScanAt                 *time.Time                     `json:"last_scan_at,omitempty"`
	LastSuccessAt              *time.Time                     `json:"last_success_at,omitempty"`
	LastCompletedAt            *time.Time                     `json:"last_completed_at,omitempty"`
	NextScheduledAt            *time.Time                     `json:"next_scheduled_at,omitempty"`
	DurationMS                 int64                          `json:"duration_ms"`
	WriteDisabled              bool                           `json:"write_disabled"`
	WriteDisabledReason        string                         `json:"write_disabled_reason,omitempty"`
	RateGuardEnabled           bool                           `json:"rate_guard_enabled"`
	ConsecutiveFailures        int                            `json:"consecutive_failures"`
	TotalRelations             int                            `json:"total_relations"`
	CoveredRelations           int                            `json:"covered_relations"`
	UnknownRelations           int                            `json:"unknown_relations"`
	InvertedAccounts           int                            `json:"inverted_accounts"`
	UnknownBreakdown           ohlaoRateGuardUnknownBreakdown `json:"unknown_breakdown"`
	UnknownSamples             []ohlaoRateGuardUnknownSample  `json:"unknown_samples,omitempty"`
	ActiveRelations            int                            `json:"active_relations"`
	RecoveryRelations          int                            `json:"recovery_relations"`
	ExemptRelations            int                            `json:"exempt_relations"`
	CoveragePercent            *float64                       `json:"coverage_percent"`
	CandidateRelations         int                            `json:"candidate_relations"`
	AttemptedRelations         int                            `json:"attempted_relations"`
	DeferredRelations          int                            `json:"deferred_relations"`
	FailedRelations            int                            `json:"failed_relations"`
	PausedGroups               int                            `json:"paused_groups"`
	RecoveredGroups            int                            `json:"recovered_groups"`
	ResumeAfterAccountID       int64                          `json:"resume_after_account_id,omitempty"`
	ResumeAfterGroupID         int64                          `json:"resume_after_group_id,omitempty"`
	LegacyCandidateAccounts    int                            `json:"legacy_candidate_accounts"`
	LegacyAttemptedAccounts    int                            `json:"legacy_attempted_accounts"`
	LegacyDeferredAccounts     int                            `json:"legacy_deferred_accounts"`
	LegacyFailedAccounts       int                            `json:"legacy_failed_accounts"`
	LegacyResumeAfterAccountID int64                          `json:"legacy_resume_after_account_id,omitempty"`
	ChannelErrors              int                            `json:"channel_errors"`
	Channels                   []ohlaoRateGuardChannelStatus  `json:"channels"`
}

func buildOHLaoRateGuardScanStatus(channels []storage.Channel, accounts []ohlaoAccountKeyBaseline, items []ohlaoRateMonitorItem, scanErrors []ohlaoRateMonitorError, now time.Time) *ohlaoRateGuardStatus {
	status := &ohlaoRateGuardStatus{LastScanAt: &now, Channels: []ohlaoRateGuardChannelStatus{}}
	failed := map[uint]string{}
	for _, item := range scanErrors {
		failed[item.ChannelID] = item.Message
	}
	disabledChannels := make([]storage.Channel, 0)
	for _, ch := range channels {
		if !ch.MonitorEnabled {
			disabledChannels = append(disabledChannels, ch)
			continue
		}
		message, hasError := failed[ch.ID]
		row := ohlaoRateGuardChannelStatus{ChannelID: ch.ID, ChannelName: ch.Name, Failed: hasError, Error: message}
		if row.Failed {
			status.ChannelErrors++
		}
		status.Channels = append(status.Channels, row)
	}
	states := buildOHLaoRateGuardStates(items)
	itemsByKey := map[ohlaoRateGuardGroupKey][]ohlaoRateMonitorItem{}
	invertedAccountSet := map[int64]bool{}
	for _, item := range items {
		key := ohlaoRateGuardGroupKey{AccountID: item.AccountID, GroupID: item.LocalGroupID}
		if key.AccountID > 0 && key.GroupID > 0 {
			itemsByKey[key] = append(itemsByKey[key], item)
		}
		if item.RateGuardExempt || !item.ChannelMonitorEnabled {
			continue
		}
		margin := effectiveRateMonitorMargin(item)
		if margin != nil && *margin < -ohlaoRateGuardMarginEpsilon {
			invertedAccountSet[item.AccountID] = true
		}
	}
	status.InvertedAccounts = len(invertedAccountSet)

	seen := map[ohlaoRateGuardGroupKey]bool{}
	// Use the baseline as denominator, including relations with no channel match.
	// Duplicated key/channel matches must not inflate either side of the fraction.
	for _, account := range accounts {
		for _, group := range account.GroupRates {
			key := ohlaoRateGuardGroupKey{AccountID: account.ID, GroupID: group.ID}
			if key.AccountID <= 0 || key.GroupID <= 0 || seen[key] {
				continue
			}
			seen[key] = true
			if account.RateGuardExempt {
				status.ExemptRelations++
				continue
			}
			status.TotalRelations++
			if group.GuardPaused {
				status.RecoveryRelations++
			} else if account.Schedulable && account.Status == "active" {
				status.ActiveRelations++
			}
			if state := states[key]; state != nil && len(state.Observed) > 0 && state.Unknown == 0 {
				status.CoveredRelations++
				continue
			}

			reason, sample := classifyUnknownRateGuardRelation(account, group, itemsByKey[key], disabledChannels, failed)
			switch reason {
			case "channel_disabled":
				status.UnknownBreakdown.ChannelDisabled++
			case "channel_fetch_error":
				status.UnknownBreakdown.ChannelFetchError++
			case "no_channel_match":
				status.UnknownBreakdown.NoChannelMatch++
			case "missing_upstream_ratio":
				status.UnknownBreakdown.MissingUpstreamRatio++
			default:
				status.UnknownBreakdown.UnmappedKey++
			}
			if len(status.UnknownSamples) < maxOHLaoRateGuardUnknownSamples {
				status.UnknownSamples = append(status.UnknownSamples, sample)
			}
		}
	}
	status.UnknownRelations = status.TotalRelations - status.CoveredRelations
	if status.TotalRelations > 0 {
		coverage := 100 * float64(status.CoveredRelations) / float64(status.TotalRelations)
		status.CoveragePercent = &coverage
	}
	return status
}

func classifyUnknownRateGuardRelation(
	account ohlaoAccountKeyBaseline,
	group ohlaoSchedulerGroupRate,
	matchedItems []ohlaoRateMonitorItem,
	disabledChannels []storage.Channel,
	failed map[uint]string,
) (string, ohlaoRateGuardUnknownSample) {
	sample := ohlaoRateGuardUnknownSample{
		AccountID:   account.ID,
		AccountName: account.Name,
		GroupID:     group.ID,
		GroupName:   group.Name,
	}
	if len(matchedItems) == 0 {
		for _, ch := range disabledChannels {
			if accountKeyMatchesChannel(ch, account) {
				sample.ChannelID = ch.ID
				sample.ChannelName = ch.Name
				sample.Reason = "channel_disabled"
				sample.Detail = "所属渠道已关闭监控"
				return sample.Reason, sample
			}
		}
		sample.Reason = "no_channel_match"
		sample.Detail = "未匹配到任何 OPS 渠道（检查 BaseURL / Key）"
		return sample.Reason, sample
	}

	// Pick the most informative unknown item when multiple channel records exist.
	chosen := matchedItems[0]
	for _, candidate := range matchedItems {
		if candidate.Matched && candidate.UpstreamRatio == nil {
			chosen = candidate
			break
		}
		if failed[candidate.ChannelID] != "" || candidate.MatchSource == "上游 key 列表读取失败" {
			chosen = candidate
		}
	}
	sample.ChannelID = chosen.ChannelID
	sample.ChannelName = chosen.ChannelName

	switch {
	case !chosen.ChannelMonitorEnabled || chosen.MatchSource == "已关闭监控":
		sample.Reason = "channel_disabled"
		sample.Detail = "所属渠道已关闭监控"
	case failed[chosen.ChannelID] != "" || chosen.MatchSource == "上游 key 列表读取失败":
		sample.Reason = "channel_fetch_error"
		if errText := failed[chosen.ChannelID]; errText != "" {
			sample.Detail = errText
		} else {
			sample.Detail = "上游 key 列表读取失败"
		}
	case chosen.Matched && chosen.UpstreamRatio == nil:
		sample.Reason = "missing_upstream_ratio"
		sample.Detail = "已匹配 key，但上游组倍率缺失"
	default:
		sample.Reason = "unmapped_key"
		sample.Detail = chosen.MatchSource
		if sample.Detail == "" {
			sample.Detail = "本地 key 未在上游 key 列表找到"
		}
	}
	return sample.Reason, sample
}

func nextOHLaoRateGuardStatus(previous ohlaoRateGuardStatus, scan *ohlaoRateGuardStatus, runErr error, now time.Time) ohlaoRateGuardStatus {
	next := previous
	// A failure before scanning retains the previous scan and resume position,
	// but cannot borrow its executed actions as this round's progress.
	next.CandidateRelations, next.AttemptedRelations, next.DeferredRelations, next.FailedRelations = 0, 0, 0, 0
	next.PausedGroups, next.RecoveredGroups, next.DurationMS = 0, 0, 0
	next.LegacyCandidateAccounts, next.LegacyAttemptedAccounts, next.LegacyDeferredAccounts, next.LegacyFailedAccounts = 0, 0, 0, 0
	if scan != nil {
		next = *scan
		next.Channels = append([]ohlaoRateGuardChannelStatus{}, scan.Channels...)
		history := map[uint]ohlaoRateGuardChannelStatus{}
		for _, ch := range previous.Channels {
			history[ch.ChannelID] = ch
		}
		for i := range next.Channels {
			ch := &next.Channels[i]
			old := history[ch.ChannelID]
			if ch.Failed {
				ch.ConsecutiveFailures = min(old.ConsecutiveFailures+1, 1000000)
				ch.LastSuccessAt = old.LastSuccessAt
				ch.FailureSince = old.FailureSince
				if ch.FailureSince == nil {
					ch.FailureSince = next.LastScanAt
				}
			} else {
				ch.Error = ""
				ch.LastSuccessAt = next.LastScanAt
				ch.ConsecutiveFailures = 0
				ch.FailureSince = nil
			}
		}
	}
	next.LastRunAt = &now
	next.LastSuccessAt = previous.LastSuccessAt
	next.LastCompletedAt = previous.LastCompletedAt
	if scan != nil && runErr == nil && !next.WriteDisabled && next.DeferredRelations == 0 && next.FailedRelations == 0 &&
		next.LegacyDeferredAccounts == 0 && next.LegacyFailedAccounts == 0 {
		next.LastCompletedAt = &now
	}
	switch {
	case runErr != nil:
		next.State = "failed"
		if scan != nil && (next.DeferredRelations+next.LegacyDeferredAccounts > 0 || next.PausedGroups+next.RecoveredGroups > 0 ||
			next.AttemptedRelations+next.LegacyAttemptedAccounts > next.FailedRelations+next.LegacyFailedAccounts) {
			next.State = "partial"
		}
	case scan == nil:
		next.State = "unknown"
	case next.WriteDisabled:
		next.State = "disabled"
	case next.DeferredRelations > 0 || next.FailedRelations > 0 || next.LegacyDeferredAccounts > 0 || next.LegacyFailedAccounts > 0:
		next.State = "partial"
	case next.ChannelErrors > 0 || next.UnknownRelations > 0:
		next.State = "degraded"
	case next.TotalRelations == 0:
		next.State = "unknown"
	default:
		next.State = "healthy"
		next.LastSuccessAt = &now
	}
	if next.State == "failed" || next.State == "degraded" || next.State == "partial" {
		next.ConsecutiveFailures = min(previous.ConsecutiveFailures+1, 1000000)
	} else {
		next.ConsecutiveFailures = 0
	}
	if next.Channels == nil {
		next.Channels = []ohlaoRateGuardChannelStatus{}
	}
	return next
}

func loadOHLaoRateGuardStatus(ctx context.Context, db *gorm.DB) (ohlaoRateGuardStatus, error) {
	status := ohlaoRateGuardStatus{State: "unknown", Channels: []ohlaoRateGuardChannelStatus{}}
	if db == nil {
		return status, errors.New("rate guard status database is unavailable")
	}
	var row storage.OHLaoRateGuardStatus
	err := db.WithContext(ctx).First(&row, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	err = json.Unmarshal([]byte(row.PayloadJSON), &status)
	return status, err
}

func recordOHLaoRateGuardStatus(ctx context.Context, db *gorm.DB, scan *ohlaoRateGuardStatus, runErr error, now time.Time) error {
	if db == nil {
		return errors.New("rate guard status database is unavailable")
	}
	// One latest snapshot, bounded by the current channel inventory. Error text
	// reuses the rate-monitor diagnostic; no extra request or run history.
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Seed/lock the singleton so manual and scheduled completions cannot
		// overwrite each other's failure counters.
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&storage.OHLaoRateGuardStatus{
			ID: 1, PayloadJSON: `{"state":"unknown","channels":[]}`,
		}).Error; err != nil {
			return err
		}
		previous, err := loadOHLaoRateGuardStatus(ctx, tx.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		payload, err := json.Marshal(nextOHLaoRateGuardStatus(previous, scan, runErr, now))
		if err != nil {
			return err
		}
		return tx.Model(&storage.OHLaoRateGuardStatus{}).Where("id = ?", 1).Update("payload_json", string(payload)).Error
	})
}

func ohlaoRateGuardStatusView(status ohlaoRateGuardStatus, now time.Time, cronSpec string) ohlaoRateGuardStatus {
	parser := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	staleAt := time.Time{}
	if status.LastRunAt != nil {
		staleAt = status.LastRunAt.Add(ohlaoRateGuardStaleAfter)
	}
	if schedule, err := parser.Parse(cronSpec); err == nil {
		loc, err := time.LoadLocation("Asia/Shanghai")
		if err != nil {
			loc = time.FixedZone("Asia/Shanghai", 8*60*60)
		}
		// Match the scheduler timezone and allow its 75-second run timeout plus
		// persistence grace; a slower configured cadence is not a missed run.
		nextScheduled := schedule.Next(now.In(loc))
		status.NextScheduledAt = &nextScheduled
		if status.LastRunAt != nil {
			nextDeadline := schedule.Next(status.LastRunAt.In(loc)).Add(2 * time.Minute)
			if nextDeadline.After(staleAt) {
				staleAt = nextDeadline
			}
		}
	}
	if status.LastRunAt != nil && now.After(staleAt) {
		status.State = "stale"
	}
	return status
}

func getOHLaoRateGuardStatus(c *gin.Context, d *Deps) {
	if d == nil || d.DB == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("rate guard database unavailable"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	status, err := loadOHLaoRateGuardStatus(ctx, d.DB)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, fmt.Errorf("read rate guard status: %w", err))
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"data": ohlaoRateGuardStatusView(status, time.Now(), ohlaoSchedulerRateGuardCron(d))})
}
