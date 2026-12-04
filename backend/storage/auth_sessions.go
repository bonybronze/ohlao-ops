package storage

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AuthSessions struct{ db *gorm.DB }

func NewAuthSessions(db *gorm.DB) *AuthSessions { return &AuthSessions{db: db} }

// FindByChannel 取渠道的会话凭据。返回 (nil, nil) 表示尚无 session。
func (r *AuthSessions) FindByChannel(channelID uint) (*AuthSession, error) {
	var s AuthSession
	err := r.db.First(&s, "channel_id = ?", channelID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// FindUserIDsByChannelIDs 批量读取渠道的 session user_id，避免列表场景 N+1 查询。
func (r *AuthSessions) FindUserIDsByChannelIDs(channelIDs []uint) (map[uint]string, error) {
	out := make(map[uint]string, len(channelIDs))
	if len(channelIDs) == 0 {
		return out, nil
	}
	type row struct {
		ChannelID uint
		UserID    string
	}
	var rows []row
	if err := r.db.Model(&AuthSession{}).
		Select("channel_id, user_id").
		Where("channel_id IN ?", channelIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, item := range rows {
		out[item.ChannelID] = item.UserID
	}
	return out, nil
}

// Upsert 写入或更新会话。
func (r *AuthSessions) Upsert(s *AuthSession) error {
	if s == nil {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "channel_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"user_id",
			"access_token_cipher",
			"refresh_token_cipher",
			"cookie_cipher",
			"csrf_token_cipher",
			"expires_at",
			"last_login_at",
			"updated_at",
		}),
	}).Create(s).Error
}

// Delete 删除渠道的 session（例如手动重置）。
func (r *AuthSessions) Delete(channelID uint) error {
	return r.db.Delete(&AuthSession{}, "channel_id = ?", channelID).Error
}
