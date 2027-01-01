package storage

import (
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AdminTOTPState persists encrypted single-admin TOTP 2FA configuration and
// SHA-256 hashed one-time recovery codes (row ID is always 1).
type AdminTOTPState struct {
	ID                  uint       `gorm:"primaryKey" json:"id"`
	Enabled             bool       `gorm:"not null;default:false" json:"enabled"`
	SecretCipher        string     `gorm:"type:text" json:"-"`
	PendingSecretCipher string     `gorm:"type:text" json:"-"`
	RecoveryHashesJSON  string     `gorm:"type:text" json:"-"`
	LastUsedStep        int64      `gorm:"not null;default:0" json:"-"`
	EnabledAt           *time.Time `json:"enabled_at,omitempty"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// OperationAuditLog records sensitive OPS admin mutations, logins, key reveals,
// and backup exports without storing any plaintext credentials or secrets.
type OperationAuditLog struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	CreatedAt    time.Time `gorm:"index" json:"created_at"`
	Actor        string    `gorm:"size:128;index" json:"actor"`
	ActorRole    string    `gorm:"size:32;index" json:"actor_role"`
	Action       string    `gorm:"size:96;index" json:"action"`
	Method       string    `gorm:"size:16" json:"method"`
	Path         string    `gorm:"size:255" json:"path"`
	ResourceType string    `gorm:"size:64;index" json:"resource_type"`
	ResourceID   string    `gorm:"size:64" json:"resource_id"`
	StatusCode   int       `gorm:"index" json:"status_code"`
	Success      bool      `gorm:"index" json:"success"`
	ClientIP     string    `gorm:"size:64" json:"client_ip"`
	UserAgent    string    `gorm:"size:255" json:"user_agent"`
	DurationMs   int64     `json:"duration_ms"`
	Summary      string    `gorm:"size:512" json:"summary"`
}

// AuditLogFilter controls pagination and filtering for OperationAuditLog queries.
type AuditLogFilter struct {
	Page     int
	PageSize int
	Actor    string
	Action   string
	Status   string // "all" | "success" | "failed"
	Query    string
}

type AdminSecurityStore struct {
	db *gorm.DB
}

func NewAdminSecurityStore(db *gorm.DB) *AdminSecurityStore {
	if db == nil {
		return nil
	}
	return &AdminSecurityStore{db: db}
}

func (s *AdminSecurityStore) GetTOTPState() (*AdminTOTPState, error) {
	if s == nil || s.db == nil {
		return &AdminTOTPState{ID: 1}, nil
	}
	var rec AdminTOTPState
	err := s.db.First(&rec, 1).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return &AdminTOTPState{ID: 1}, nil
		}
		return nil, err
	}
	return &rec, nil
}

func (s *AdminSecurityStore) SaveTOTPState(rec *AdminTOTPState) error {
	if s == nil || s.db == nil || rec == nil {
		return nil
	}
	rec.ID = 1
	rec.UpdatedAt = time.Now().UTC()
	return s.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"enabled",
			"secret_cipher",
			"pending_secret_cipher",
			"recovery_hashes_json",
			"last_used_step",
			"enabled_at",
			"updated_at",
		}),
	}).Create(rec).Error
}

func (s *AdminSecurityStore) RecordAuditLog(entry *OperationAuditLog) error {
	if s == nil || s.db == nil || entry == nil {
		return nil
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if len(entry.UserAgent) > 240 {
		entry.UserAgent = entry.UserAgent[:240]
	}
	if len(entry.Path) > 240 {
		entry.Path = entry.Path[:240]
	}
	if len(entry.Summary) > 480 {
		entry.Summary = entry.Summary[:480]
	}
	return s.db.Create(entry).Error
}

func (s *AdminSecurityStore) ListAuditLogs(filter AuditLogFilter) ([]OperationAuditLog, int64, error) {
	if s == nil || s.db == nil {
		return []OperationAuditLog{}, 0, nil
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 30
	}
	if pageSize > 200 {
		pageSize = 200
	}

	q := s.db.Model(&OperationAuditLog{})
	if actor := strings.TrimSpace(filter.Actor); actor != "" {
		q = q.Where("actor = ?", actor)
	}
	if action := strings.TrimSpace(filter.Action); action != "" && action != "all" {
		if strings.HasSuffix(action, ".*") {
			prefix := strings.TrimSuffix(action, "*")
			q = q.Where("action LIKE ?", prefix+"%")
		} else {
			q = q.Where("action = ?", action)
		}
	}
	switch strings.ToLower(strings.TrimSpace(filter.Status)) {
	case "success":
		q = q.Where("success = ?", true)
	case "failed":
		q = q.Where("success = ?", false)
	}
	if kw := strings.ToLower(strings.TrimSpace(filter.Query)); kw != "" {
		like := "%" + kw + "%"
		q = q.Where(
			"LOWER(action) LIKE ? OR LOWER(path) LIKE ? OR LOWER(summary) LIKE ? OR LOWER(actor) LIKE ? OR LOWER(client_ip) LIKE ? OR LOWER(resource_id) LIKE ?",
			like, like, like, like, like, like,
		)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]OperationAuditLog, 0, pageSize)
	if err := q.Order("created_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *AdminSecurityStore) PruneAuditLogsBefore(cutoff time.Time) (int64, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	return BatchDeleteByID(s.db, &OperationAuditLog{}, "created_at < ?", cutoff)
}
