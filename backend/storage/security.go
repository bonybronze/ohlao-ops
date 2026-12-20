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
	// Status 是事件生命周期：open / acknowledged / resolved。
	// 旧数据的 acknowledged=true 会映射为 acknowledged，其余为 open。
	Status     string     `gorm:"size:16;not null;default:'open';index" json:"status"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	// NotifyCount 记录真正送达通道的次数（发送失败或没有订阅者不算）。
	NotifyCount     int       `gorm:"not null;default:0" json:"notify_count"`
	SuppressedCount int64     `gorm:"not null;default:0" json:"suppressed_count"`
	FirstSeenAt     time.Time `gorm:"not null" json:"first_seen_at"`
	LastSeenAt      time.Time `gorm:"not null;index" json:"last_seen_at"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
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

// SecurityEventChange 描述一次 Upsert 相对旧状态发生的变化，用于「只在状态变化时通知」。
type SecurityEventChange struct {
	Created          bool
	SeverityUpgraded bool
	Reopened         bool
}

func securitySeverityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return 4
	case "high":
		return 3
	case "warning":
		return 2
	default:
		return 1
	}
}

func (s *SecurityStore) UpsertEvent(in SecurityEvent) (*SecurityEvent, error) {
	saved, _, err := s.UpsertEventWithChange(in)
	return saved, err
}

// UpsertEventWithChange 幂等更新事件，并返回本次是否新建 / 升级 / 复发。
//
// 旧逻辑会在较高危事件确认后的 30 分钟再次强制「未确认」，导致同一个持续状态
// 每天反复推送。现在的规则：确认只在事件恢复后复发、或严重度升级时重新打开。
func (s *SecurityStore) UpsertEventWithChange(in SecurityEvent) (*SecurityEvent, SecurityEventChange, error) {
	if s == nil || s.db == nil {
		return &in, SecurityEventChange{Created: true}, nil
	}
	now := time.Now()
	explicitLastSeen := !in.LastSeenAt.IsZero()
	if in.LastSeenAt.IsZero() {
		in.LastSeenAt = now
	}
	if in.FirstSeenAt.IsZero() {
		in.FirstSeenAt = in.LastSeenAt
	}
	if in.OccurrenceCount <= 0 {
		in.OccurrenceCount = 1
	}
	in.UpdatedAt = now

	var existing SecurityEvent
	lookupErr := s.db.Where("fingerprint = ?", in.Fingerprint).First(&existing).Error
	exists := lookupErr == nil
	if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		return nil, SecurityEventChange{}, lookupErr
	}

	change := SecurityEventChange{Created: !exists}
	status := "open"
	var resolvedAt *time.Time
	acked := false
	var ackAt *time.Time
	var notifiedAt *time.Time
	if exists {
		status = existing.Status
		if status == "" {
			if existing.Acknowledged {
				status = "acknowledged"
			} else {
				status = "open"
			}
		}
		if status == "open" && existing.Acknowledged {
			status = "acknowledged"
		}
		resolvedAt = existing.ResolvedAt
		acked = existing.Acknowledged
		ackAt = existing.AcknowledgedAt
		notifiedAt = existing.NotifiedAt
		change.SeverityUpgraded = securitySeverityRank(in.Severity) > securitySeverityRank(existing.Severity)
		change.Reopened = status == "resolved"
		if change.Reopened {
			status = "open"
			resolvedAt = nil
			acked = false
			ackAt = nil
			notifiedAt = nil
		} else if change.SeverityUpgraded && (status == "acknowledged" || acked) {
			status = "open"
			acked = false
			ackAt = nil
		}
	}

	occurrenceExpr := any(gorm.Expr("security_events.occurrence_count + 1"))
	if explicitLastSeen {
		occurrenceExpr = gorm.Expr(
			"CASE WHEN security_events.status = 'resolved' OR security_events.last_seen_at < ? OR security_events.metric_value < ? THEN security_events.occurrence_count + 1 ELSE security_events.occurrence_count END",
			in.LastSeenAt,
			in.MetricValue,
		)
	}

	assignments := []clause.Assignment{
		{Column: clause.Column{Name: "category"}, Value: in.Category},
		{Column: clause.Column{Name: "severity"}, Value: in.Severity},
		{Column: clause.Column{Name: "title"}, Value: in.Title},
		{Column: clause.Column{Name: "summary"}, Value: in.Summary},
		{Column: clause.Column{Name: "plain_explain"}, Value: in.PlainExplain},
		{Column: clause.Column{Name: "action_guide"}, Value: in.ActionGuide},
		{Column: clause.Column{Name: "target"}, Value: in.Target},
		{Column: clause.Column{Name: "metric_value"}, Value: in.MetricValue},
		{Column: clause.Column{Name: "threshold"}, Value: in.Threshold},
		{Column: clause.Column{Name: "occurrence_count"}, Value: occurrenceExpr},
		{Column: clause.Column{Name: "last_seen_at"}, Value: in.LastSeenAt},
		{Column: clause.Column{Name: "updated_at"}, Value: now},
		{Column: clause.Column{Name: "acknowledged"}, Value: acked},
		{Column: clause.Column{Name: "acknowledged_at"}, Value: ackAt},
		{Column: clause.Column{Name: "notified_at"}, Value: notifiedAt},
		{Column: clause.Column{Name: "status"}, Value: status},
		{Column: clause.Column{Name: "resolved_at"}, Value: resolvedAt},
	}

	if err := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "fingerprint"}},
		DoUpdates: clause.Set(assignments),
	}).Create(&in).Error; err != nil {
		return nil, SecurityEventChange{}, err
	}

	var saved SecurityEvent
	if err := s.db.Where("fingerprint = ?", in.Fingerprint).First(&saved).Error; err != nil {
		return nil, SecurityEventChange{}, err
	}
	return &saved, change, nil
}

// ResolveMissingEvents 把本轮扫描中不再出现的 open/acknowledged 事件自动关闭。
// seen 为当前扫描产出的 fingerprint 集合；返回本次被关闭的事件（供恢复通知使用）。
func (s *SecurityStore) ResolveMissingEvents(seen map[string]struct{}, now time.Time) ([]SecurityEvent, error) {
	return s.ResolveMissingEventsWithPrefix(seen, "", now)
}

// ResolveMissingEventsWithPrefix 仅关闭 fingerprint 以 prefix 开头（prefix 为空时匹配全部）的缺失活跃事件。
// 当 Sub2API 暂时不可达时传入 "ops_"，避免误关 sub2_* 事件并误发恢复通知。
func (s *SecurityStore) ResolveMissingEventsWithPrefix(seen map[string]struct{}, prefix string, now time.Time) ([]SecurityEvent, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	var active []SecurityEvent
	if err := s.db.Where("status IS NULL OR status <> ?", "resolved").Find(&active).Error; err != nil {
		return nil, err
	}
	var resolved []SecurityEvent
	for i := range active {
		if prefix != "" && !strings.HasPrefix(active[i].Fingerprint, prefix) {
			continue
		}
		if _, ok := seen[active[i].Fingerprint]; ok {
			continue
		}
		if active[i].Status == "resolved" {
			continue
		}
		resolvedAt := now
		if err := s.db.Model(&SecurityEvent{}).Where("id = ?", active[i].ID).Updates(map[string]any{
			"status":      "resolved",
			"resolved_at": resolvedAt,
			"updated_at":  now,
		}).Error; err != nil {
			return resolved, err
		}
		active[i].Status = "resolved"
		active[i].ResolvedAt = &resolvedAt
		resolved = append(resolved, active[i])
	}
	return resolved, nil
}

func (s *SecurityStore) MarkNotified(id uint, at time.Time) error {
	if s == nil || s.db == nil || id == 0 {
		return nil
	}
	return s.db.Model(&SecurityEvent{}).Where("id = ?", id).Updates(map[string]any{
		"notified_at":  at,
		"notify_count": gorm.Expr("notify_count + 1"),
	}).Error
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
	updates := map[string]any{
		"acknowledged":    acknowledged,
		"acknowledged_at": ackAt,
	}
	// 已恢复的事件不会因为确认/取消确认而被重新打开。
	if item.Status != "resolved" {
		if acknowledged {
			updates["status"] = "acknowledged"
		} else if item.Status == "acknowledged" {
			updates["status"] = "open"
		}
	}
	if err := s.db.Model(&item).Updates(updates).Error; err != nil {
		return nil, err
	}
	item.Acknowledged = acknowledged
	item.AcknowledgedAt = ackAt
	if st, ok := updates["status"].(string); ok {
		item.Status = st
	}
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
	return s.db.Where("last_seen_at < ? AND (acknowledged = ? OR status = ?)", cutoff, true, "resolved").Delete(&SecurityEvent{}).Error
}
