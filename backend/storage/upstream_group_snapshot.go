package storage

import "time"

// OHLaoUpstreamGroupSnapshot caches the upstream API-key group catalog fetched
// during key-hub synchronization. It lets scheduler/account views distinguish
// "upstream group was deleted" from "upstream group still exists but the key
// or account is unhealthy" without calling every upstream on each page load.
type OHLaoUpstreamGroupSnapshot struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	ChannelID    uint      `gorm:"not null;index:idx_ohlao_upstream_group_ch" json:"channel_id"`
	ChannelName  string    `gorm:"size:191;not null;default:''" json:"channel_name"`
	GroupID      int64     `gorm:"not null;default:0;index:idx_ohlao_upstream_group_ch" json:"group_id"`
	Name         string    `gorm:"size:191;not null;default:'';index" json:"name"`
	// PreviousName keeps the last known upstream label when the provider
	// renames a group while keeping the same group ID.
	PreviousName string    `gorm:"size:191;not null;default:''" json:"previous_name"`
	Description  string    `gorm:"type:text;not null;default:''" json:"description"`
	Ratio        float64   `gorm:"not null;default:0" json:"ratio"`
	RateVerified bool      `gorm:"not null;default:false" json:"rate_verified"`
	FirstSeenAt  time.Time `gorm:"not null" json:"first_seen_at"`
	LastSeenAt   time.Time `gorm:"not null;index" json:"last_seen_at"`
	VerifiedAt   time.Time `gorm:"not null" json:"verified_at"`
	UpdatedAt    time.Time `gorm:"not null" json:"updated_at"`
}

func (OHLaoUpstreamGroupSnapshot) TableName() string {
	return "ohlao_upstream_group_snapshots"
}
