package storage

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

func NormalizeCaptchaCurrency(raw string, providerType CaptchaProviderType, fallbackUnit string) string {
	parse := func(v string) string {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "usd", "$":
			return "usd"
		case "cny", "rmb", "¥":
			return "cny"
		case "points", "point", "pts":
			return "points"
		default:
			return ""
		}
	}
	if u := parse(raw); u != "" {
		return u
	}
	if u := parse(fallbackUnit); u != "" {
		return u
	}
	if providerType == CaptchaYesCaptcha {
		return "points"
	}
	return "usd"
}

type Captchas struct{ db *gorm.DB }

func NewCaptchas(db *gorm.DB) *Captchas { return &Captchas{db: db} }

type CaptchaSpendStats struct {
	TodaySpend    float64    `json:"today_spend"`
	SevenDaySpend float64    `json:"seven_day_spend"`
	TotalSpend    float64    `json:"total_spend"`
	LastSpend     *float64   `json:"last_spend,omitempty"`
	LastSpendAt   *time.Time `json:"last_spend_at,omitempty"`
	SpendUnit     string     `json:"spend_unit,omitempty"`
	Samples       int        `json:"samples"`
}

func (r *Captchas) List() ([]CaptchaConfig, error) {
	var list []CaptchaConfig
	if err := r.db.Order("id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *Captchas) FindByID(id uint) (*CaptchaConfig, error) {
	var c CaptchaConfig
	if err := r.db.First(&c, id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *Captchas) Create(c *CaptchaConfig) error { return r.db.Create(c).Error }
func (r *Captchas) Update(c *CaptchaConfig) error {
	return r.db.Omit("LastBalance", "BalanceAt", "BalanceError").Save(c).Error
}
func (r *Captchas) Delete(id uint) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("captcha_config_id = ?", id).Delete(&CaptchaBalanceSnapshot{}).Error; err != nil {
			return err
		}
		return tx.Delete(&CaptchaConfig{}, id).Error
	})
}

func (r *Captchas) UpdateBalance(id uint, balance *float64, unit string, errText string, at time.Time) error {
	normalizedUnit := strings.ToLower(strings.TrimSpace(unit))
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&CaptchaConfig{}).Where("id = ?", id).Updates(map[string]any{
			"last_balance":  balance,
			"balance_unit":  normalizedUnit,
			"balance_at":    at,
			"balance_error": errText,
		}).Error; err != nil {
			return err
		}
		if balance == nil || errText != "" {
			return nil
		}
		return tx.Create(&CaptchaBalanceSnapshot{
			CaptchaConfigID: id,
			Balance:         *balance,
			Unit:            normalizedUnit,
			SampledAt:       at,
		}).Error
	})
}

// ReassignSnapshotUnits updates unit tags on historical balance snapshots for a
// captcha config without altering any recorded balance numbers (e.g. fixing a
// 2Captcha RMB account that was previously stored as "usd").
func (r *Captchas) ReassignSnapshotUnits(id uint, unit string) error {
	normalizedUnit := strings.ToLower(strings.TrimSpace(unit))
	if normalizedUnit == "" {
		return nil
	}
	return r.db.Model(&CaptchaBalanceSnapshot{}).
		Where("captcha_config_id = ?", id).
		Update("unit", normalizedUnit).Error
}

func (r *Captchas) SpendStats(id uint, now time.Time) (*CaptchaSpendStats, error) {
	var snapshots []CaptchaBalanceSnapshot
	if err := r.db.
		Where("captcha_config_id = ?", id).
		Order("sampled_at ASC").
		Find(&snapshots).Error; err != nil {
		return nil, err
	}
	return computeCaptchaSpendStats(snapshots, now), nil
}

// SpendStatsBatch computes spend statistics for multiple captcha configs in a
// single query, avoiding N+1 queries on list endpoints.
func (r *Captchas) SpendStatsBatch(ids []uint, now time.Time) (map[uint]*CaptchaSpendStats, error) {
	out := make(map[uint]*CaptchaSpendStats, len(ids))
	if r == nil || r.db == nil || len(ids) == 0 {
		return out, nil
	}
	var snapshots []CaptchaBalanceSnapshot
	if err := r.db.
		Where("captcha_config_id IN ?", ids).
		Order("captcha_config_id ASC, sampled_at ASC").
		Find(&snapshots).Error; err != nil {
		return nil, err
	}
	grouped := make(map[uint][]CaptchaBalanceSnapshot, len(ids))
	for _, snap := range snapshots {
		grouped[snap.CaptchaConfigID] = append(grouped[snap.CaptchaConfigID], snap)
	}
	for _, id := range ids {
		out[id] = computeCaptchaSpendStats(grouped[id], now)
	}
	return out, nil
}

func computeCaptchaSpendStats(snapshots []CaptchaBalanceSnapshot, now time.Time) *CaptchaSpendStats {
	stats := &CaptchaSpendStats{Samples: len(snapshots)}
	if len(snapshots) == 0 {
		return stats
	}
	stats.SpendUnit = strings.ToLower(strings.TrimSpace(snapshots[len(snapshots)-1].Unit))
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	sevenDayStart := now.AddDate(0, 0, -7)

	for i := 1; i < len(snapshots); i++ {
		prev := snapshots[i-1]
		cur := snapshots[i]
		prevUnit := strings.ToLower(strings.TrimSpace(prev.Unit))
		curUnit := strings.ToLower(strings.TrimSpace(cur.Unit))
		if prevUnit != curUnit {
			continue
		}
		spend := prev.Balance - cur.Balance
		if spend <= 0 {
			continue
		}
		spendCopy := spend
		stats.TotalSpend += spend
		if !cur.SampledAt.Before(todayStart) {
			stats.TodaySpend += spend
		}
		if !cur.SampledAt.Before(sevenDayStart) {
			stats.SevenDaySpend += spend
		}
		stats.LastSpend = &spendCopy
		lastAt := cur.SampledAt
		stats.LastSpendAt = &lastAt
		stats.SpendUnit = curUnit
	}
	return stats
}

func (r *Captchas) DeleteBalanceSnapshotsBefore(cutoff time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res := r.db.Where("sampled_at < ?", cutoff).Delete(&CaptchaBalanceSnapshot{})
	return res.RowsAffected, res.Error
}
