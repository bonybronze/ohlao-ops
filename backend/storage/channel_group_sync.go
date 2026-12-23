package storage

import "time"

// OHLaoChannelGroupSyncPolicy stores one optional auto-provision rule per
// upstream channel. When enabled, newly discovered upstream API-key groups can
// get a fresh upstream key and a linked Sub2API account in the configured local
// sales groups.
type OHLaoChannelGroupSyncPolicy struct {
	ChannelID                uint       `gorm:"primaryKey;autoIncrement:false" json:"channel_id"`
	Enabled                  bool       `gorm:"not null;default:false" json:"enabled"`
	Mode                     string     `gorm:"size:16;not null;default:observe" json:"mode"` // observe | apply
	GroupPattern             string     `gorm:"type:text" json:"group_pattern"`               // optional regexp matched against upstream group name
	GroupNamesJSON           string     `gorm:"type:text" json:"group_names_json"`            // optional exact upstream group names selected by operator
	IntervalMinutes          int        `gorm:"not null;default:0" json:"interval_minutes"`
	AutoRenameKeys           bool       `gorm:"not null;default:false" json:"auto_rename_keys"`
	AutoCleanupStaleAccounts bool       `gorm:"not null;default:false" json:"auto_cleanup_stale_accounts"`
	Platform                 string     `gorm:"size:32;not null;default:openai" json:"platform"`
	BaseURL                  string     `gorm:"type:text" json:"base_url"`
	GroupIDsJSON             string     `gorm:"type:text" json:"group_ids_json"`
	Priority                 int        `gorm:"not null;default:10" json:"priority"`
	Concurrency              int        `gorm:"not null;default:10" json:"concurrency"`
	KeyPrefix                string     `gorm:"size:64" json:"key_prefix"`
	ConfirmMixedChannelRisk  bool       `gorm:"not null;default:false" json:"confirm_mixed_channel_risk"`
	AutoDeleteOrphanKeys     bool       `gorm:"not null;default:false" json:"auto_delete_orphan_keys"`
	LastRunAt                *time.Time `json:"last_run_at,omitempty"`
	LastResultJSON           string     `gorm:"type:text" json:"last_result_json"`
	UpdatedAt                time.Time  `json:"updated_at"`
}

func (OHLaoChannelGroupSyncPolicy) TableName() string {
	return "ohlao_channel_group_sync_policies"
}
