package storage

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Channels 渠道仓库。
type Channels struct{ db *gorm.DB }

func NewChannels(db *gorm.DB) *Channels { return &Channels{db: db} }

// Empty is reserved for pre-migration rows. Channel ownership is immutable.
func (c *Channel) BeforeCreate(_ *gorm.DB) error {
	if c.InstanceID == "" {
		c.InstanceID = "main"
	}
	return nil
}

func (r *Channels) ForInstance(id string) *Channels {
	if id == "" {
		id = "main"
	}
	return NewChannels(r.db.Where("channels.instance_id = ?", id).Session(&gorm.Session{}))
}

// InstanceRows scopes tables keyed by channel_id, including totals and facets.
// A station without channels always yields an empty set.
func InstanceRows(db *gorm.DB, id string) *gorm.DB {
	ids := db.Model(&Channel{}).Select("id").Where("instance_id = ? AND archived_at IS NULL", id)
	return db.Where("channel_id IN (?)", ids).Session(&gorm.Session{})
}

func EncodeChannelURLAliases(values []string) string {
	aliases := NormalizeChannelURLAliases(values)
	if len(aliases) == 0 {
		return ""
	}
	encoded, err := json.Marshal(aliases)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func DecodeChannelURLAliases(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err == nil {
		return NormalizeChannelURLAliases(values)
	}
	return NormalizeChannelURLAliases(strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';' || r == '\t'
	}))
}

func NormalizeChannelURLAliases(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimRight(strings.TrimSpace(value), "/")
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	return out
}

// channelTelemetryFields lists status, telemetry, backoff, and archive columns
// managed by dedicated update helpers so config edits never clobber concurrent
// collector writes.
var channelTelemetryFields = []string{
	"LastBalance",
	"LastBalanceAt",
	"LastBalanceDetail",
	"BalanceAlertState",
	"TodayCost",
	"TotalCost",
	"LastError",
	"LoginFailCount",
	"LoginFailureKind",
	"LoginRetryAt",
	"LoginBackoffFp",
	"ArchivedAt",
	"ArchiveReason",
}

func (r *Channels) Create(c *Channel) error { return r.db.Create(c).Error }
func (r *Channels) Update(c *Channel) error {
	omit := make([]string, 0, len(channelTelemetryFields)+1)
	omit = append(omit, "AssignedKeyIDs")
	omit = append(omit, channelTelemetryFields...)
	return r.db.Omit(omit...).Save(c).Error
}
func (r *Channels) UpdatePasswordCipher(id uint, cipher string) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Update("password_cipher", cipher).Error
}
func (r *Channels) ResetChannelTelemetry(id uint) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Updates(map[string]any{
		"last_balance":        nil,
		"last_balance_at":     nil,
		"last_balance_detail": "",
		"balance_alert_state": "",
		"today_cost":          nil,
		"total_cost":          nil,
		"last_error":          "",
	}).Error
}
func (r *Channels) Delete(id uint) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var channel Channel
		if err := tx.Select("id", "name").First(&channel, id).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Where("channel_id = ?", id).Delete(&AuthSession{}).Error; err != nil {
			return err
		}
		for _, model := range []any{
			&RateSnapshot{},
			&RateChangeLog{},
			&BalanceSnapshot{},
			&CostSnapshot{},
			&ChannelCostDaily{},
			&ChannelUsageRecord{},
			&ChannelUsageCapture{},
			&ChannelReconciliationSnapshot{},
			&ChannelRechargeTotal{},
			&ChannelRechargeSnapshot{},
			&OHLaoAdaptiveAccountCostDaily{},
			&OHLaoUpstreamKeySnapshot{},
			&OHLaoUpstreamGroupSnapshot{},
			&OHLaoChannelGroupSyncPolicy{},
			&OHLaoAutopilotAction{},
			&OHLaoChannelProfitReconciliation{},
			&MonitorLog{},
			&NotificationCooldown{},
			&UpstreamAnnouncement{},
			&UpstreamModel{},
			&UpstreamModelChange{},
		} {
			if !tx.Migrator().HasTable(model) {
				continue
			}
			if err := tx.Where("channel_id = ?", id).Delete(model).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("upstream_channel_id = ?", id).Delete(&NotificationLog{}).Error; err != nil {
			return err
		}
		if channel.Name != "" {
			pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(channel.Name) + "%"
			if err := tx.Where("upstream_channel_id = 0 AND (subject LIKE ? ESCAPE '!' OR body LIKE ? ESCAPE '!')", pattern, pattern).
				Delete(&NotificationLog{}).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&Channel{}, id).Error
	})
}
func (r *Channels) FindByID(id uint) (*Channel, error) {
	var c Channel
	if err := r.db.First(&c, id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// FindByName returns the channel occupying a unique name, including archived rows.
func (r *Channels) FindByName(name string) (*Channel, error) {
	var c Channel
	if err := r.db.Where("name = ?", name).First(&c).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}
func (r *Channels) List() ([]Channel, error) {
	var list []Channel
	if err := r.db.Where("archived_at IS NULL").Order("sort_order DESC").Order("id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}
func (r *Channels) ListPage(page, pageSize int) ([]Channel, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 && pageSize != -1 {
		pageSize = 20
	}
	var total int64
	if err := r.db.Model(&Channel{}).Where("archived_at IS NULL").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []Channel
	q := r.db.Where("archived_at IS NULL").Order("sort_order DESC").Order("id ASC")
	if pageSize != -1 {
		q = q.Offset((page - 1) * pageSize).Limit(pageSize)
	}
	if err := q.Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}
func (r *Channels) ListMonitorEnabled() ([]Channel, error) {
	var list []Channel
	if err := r.db.Where("monitor_enabled = ? AND archived_at IS NULL", true).Order("sort_order DESC").Order("id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}
func (r *Channels) UpdateBalance(id uint, balance float64, at any, lastErr string) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Updates(map[string]any{
		"last_balance":    balance,
		"last_balance_at": at,
		"last_error":      lastErr,
	}).Error
}

func (r *Channels) UpdateBalanceDetail(id uint, detailJSON string) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Update("last_balance_detail", detailJSON).Error
}

// UpdateBalanceAlertState 记录余额提醒状态，避免同一个低余额状态每小时重复提醒。
func (r *Channels) UpdateBalanceAlertState(id uint, state string) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Update("balance_alert_state", state).Error
}

func (r *Channels) UpdateCosts(id uint, todayCost float64, totalCost float64) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Updates(map[string]any{
		"today_cost": todayCost,
		"total_cost": totalCost,
	}).Error
}
func (r *Channels) SetLastError(id uint, msg string) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Update("last_error", msg).Error
}

func (r *Channels) UpdateLoginBackoff(id uint, failCount int, kind string, retryAt *time.Time, fp string, lastErr string) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Updates(map[string]any{
		"login_fail_count":   failCount,
		"login_failure_kind": kind,
		"login_retry_at":     retryAt,
		"login_backoff_fp":   fp,
		"last_error":         lastErr,
	}).Error
}

func (r *Channels) ClearLoginBackoff(id uint) error {
	return r.db.Model(&Channel{}).Where("id = ?", id).Updates(map[string]any{
		"login_fail_count":   0,
		"login_failure_kind": "",
		"login_retry_at":     nil,
		"login_backoff_fp":   "",
	}).Error
}
