package storage

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SecurityEvent 持久化安全防护中心识别到的实时威胁事件，支持聚合计数与人工确认。
type SecurityEvent struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	Fingerprint     string     `gorm:"size:128;uniqueIndex;not null" json:"fingerprint"`
	Category        string     `gorm:"size:48;index;not null" json:"category"`
	Severity        string     `gorm:"size:24;index;not null" json:"severity"`
	Title           string     `gorm:"size:255;not null" json:"title"`
	Summary         string     `gorm:"type:text" json:"summary"`
	PlainExplain    string     `gorm:"type:text" json:"plain_explain"`
	ActionGuide     string     `gorm:"type:text" json:"action_guide"`
	Target          string     `gorm:"size:255" json:"target"`
	MetricValue     float64    `json:"metric_value"`
	Threshold       float64    `json:"threshold"`
	OccurrenceCount int64      `gorm:"not null;default:1" json:"occurrence_count"`
	Acknowledged    bool       `gorm:"not null;default:false;index" json:"acknowledged"`
	AcknowledgedAt  *time.Time `json:"acknowledged_at,omitempty"`
	NotifiedAt      *time.Time `json:"notified_at,omitempty"`
	FirstSeenAt     time.Time  `gorm:"not null" json:"first_seen_at"`
	LastSeenAt      time.Time  `gorm:"not null;index" json:"last_seen_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (SecurityEvent) TableName() string { return "security_events" }

// SecurityPolicyRecord 保存安全防护策略阈值与通知开关（单行 ID=1）。
type SecurityPolicyRecord struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Config    string    `gorm:"type:text;not null" json:"config"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (SecurityPolicyRecord) TableName() string { return "security_policies" }

type SecurityStore struct {
	db *gorm.DB
}

func NewSecurityStore(db *gorm.DB) *SecurityStore {
	return &SecurityStore{db: db}
}

func (s *SecurityStore) GetPolicyJSON() (string, error) {
	if s == nil || s.db == nil {
		return "", nil
	}
	var rec SecurityPolicyRecord
	err := s.db.Where("id = ?", 1).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return rec.Config, nil
}

func (s *SecurityStore) SavePolicyJSON(raw string) error {
	if s == nil || s.db == nil {
		return nil
	}
	rec := SecurityPolicyRecord{
		ID:        1,
		Config:    raw,
		UpdatedAt: time.Now(),
	}
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"config", "updated_at"}),
	}).Create(&rec).Error
}

func (s *SecurityStore) UpsertEvent(in SecurityEvent) (*SecurityEvent, error) {
	if s == nil || s.db == nil {
		return &in, nil
	}
	now := time.Now()
	if in.LastSeenAt.IsZero() {
		in.LastSeenAt = now
	}
	if in.FirstSeenAt.IsZero() {
		in.FirstSeenAt = in.LastSeenAt
	}
	if in.OccurrenceCount <= 0 {
		in.OccurrenceCount = 1
	}

	var existing SecurityEvent
	err := s.db.Where("fingerprint = ?", in.Fingerprint).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if err := s.db.Create(&in).Error; err != nil {
			return nil, err
		}
		return &in, nil
	}
	if err != nil {
		return nil, err
	}

	updates := map[string]any{
		"category":         in.Category,
		"severity":         in.Severity,
		"title":            in.Title,
		"summary":          in.Summary,
		"plain_explain":    in.PlainExplain,
		"action_guide":     in.ActionGuide,
		"target":           in.Target,
		"metric_value":     in.MetricValue,
		"threshold":        in.Threshold,
		"occurrence_count": existing.OccurrenceCount + 1,
		"last_seen_at":     in.LastSeenAt,
	}
	if existing.Acknowledged && (in.Severity == "critical" || in.Severity == "high") {
		// 若高危问题持续复现（距上次确认已超过 30 分钟），重新唤醒待处理状态
		if existing.AcknowledgedAt == nil || now.Sub(*existing.AcknowledgedAt) > 30*time.Minute {
			updates["acknowledged"] = false
			updates["acknowledged_at"] = nil
		}
	}
	if err := s.db.Model(&existing).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := s.db.Where("id = ?", existing.ID).First(&existing).Error; err != nil {
		return nil, err
	}
	return &existing, nil
}

func (s *SecurityStore) MarkNotified(id uint, at time.Time) error {
	if s == nil || s.db == nil || id == 0 {
		return nil
	}
	return s.db.Model(&SecurityEvent{}).Where("id = ?", id).Update("notified_at", at).Error
}

func (s *SecurityStore) AcknowledgeEvent(id uint, acknowledged bool) (*SecurityEvent, error) {
	if s == nil || s.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	var item SecurityEvent
	if err := s.db.Where("id = ?", id).First(&item).Error; err != nil {
		return nil, err
	}
	var ackAt *time.Time
	if acknowledged {
		now := time.Now()
		ackAt = &now
	}
	if err := s.db.Model(&item).Updates(map[string]any{
		"acknowledged":    acknowledged,
		"acknowledged_at": ackAt,
	}).Error; err != nil {
		return nil, err
	}
	item.Acknowledged = acknowledged
	item.AcknowledgedAt = ackAt
	return &item, nil
}

type SecurityEventFilter struct {
	Category     string
	Severity     string
	Acknowledged *bool
	Page         int
	PageSize     int
}

func (s *SecurityStore) ListEvents(f SecurityEventFilter) ([]SecurityEvent, int64, error) {
	if s == nil || s.db == nil {
		return nil, 0, nil
	}
	if f.Page <= 0 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 200 {
		f.PageSize = 50
	}
	q := s.db.Model(&SecurityEvent{})
	if cat := strings.TrimSpace(f.Category); cat != "" && cat != "all" {
		q = q.Where("category = ?", cat)
	}
	if sev := strings.TrimSpace(f.Severity); sev != "" && sev != "all" {
		q = q.Where("severity = ?", sev)
	}
	if f.Acknowledged != nil {
		q = q.Where("acknowledged = ?", *f.Acknowledged)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []SecurityEvent
	err := q.Order("acknowledged ASC, last_seen_at DESC").
		Offset((f.Page - 1) * f.PageSize).
		Limit(f.PageSize).
		Find(&items).Error
	return items, total, err
}

func (s *SecurityStore) PruneOldEvents(keepDays int) error {
	if s == nil || s.db == nil || keepDays <= 0 {
		return nil
	}
	cutoff := time.Now().AddDate(0, 0, -keepDays)
	return s.db.Where("last_seen_at < ? AND acknowledged = ?", cutoff, true).Delete(&SecurityEvent{}).Error
}
