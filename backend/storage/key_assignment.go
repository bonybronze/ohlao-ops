package storage

import (
	"errors"
	"slices"

	"gorm.io/gorm"
)

// An empty assignment keeps the original single-owner account mode.
func (c Channel) AllowsKey(id int64) bool {
	return id > 0 && (len(c.AssignedKeyIDs) == 0 || slices.Contains(c.AssignedKeyIDs, id))
}

var ErrKeyInUse = errors.New("请先解除移出 Key 的销售关联、备用审批和号池绑定")

// Serialize configuration changes even when two sites create their first
// connector concurrently. No HTTP calls while holding this transaction.
type assignmentCheck func(*Channel, []Channel) error

func (r *Channels) SaveAssignment(c *Channel, check assignmentCheck) error {
	return r.writeAssignment(c, 0, check)
}

// Merge concurrent creations into the latest assignment without restoring a
// stale password, channel setting or key list after the upstream round trip.
func (r *Channels) AppendAssignedKey(c *Channel, keyID int64, check assignmentCheck) error {
	return r.writeAssignment(c, keyID, check)
}

func (r *Channels) writeAssignment(c *Channel, keyID int64, check assignmentCheck) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("LOCK TABLE channels IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
				return err
			}
		}
		var peers []Channel
		if err := tx.Where("instance_id <> ? AND id <> ?", c.InstanceID, c.ID).Find(&peers).Error; err != nil {
			return err
		}
		if keyID > 0 {
			var current Channel
			if err := tx.First(&current, c.ID).Error; err != nil {
				return err
			}
			if current.SiteURL != c.SiteURL || current.Type != c.Type || current.Username != c.Username || current.PasswordCipher != c.PasswordCipher || len(current.AssignedKeyIDs) == 0 || len(current.AssignedKeyIDs) >= 2000 {
				return errors.New("渠道已变化或已达到分配上限")
			}
			if current.AllowsKey(keyID) {
				return nil
			}
			current.AssignedKeyIDs = append(current.AssignedKeyIDs, keyID)
			slices.Sort(current.AssignedKeyIDs)
			if err := check(&current, peers); err != nil {
				return err
			}
			return tx.Model(&current).Select("AssignedKeyIDs").Updates(&current).Error
		}
		if err := check(c, peers); err != nil {
			return err
		}
		if c.ID == 0 {
			return tx.Create(c).Error
		}
		var prev Channel
		if err := tx.First(&prev, c.ID).Error; err != nil {
			return err
		}
		if len(c.AssignedKeyIDs) > 0 && !slices.Equal(prev.AssignedKeyIDs, c.AssignedKeyIDs) {
			// Remove only unlinked local snapshots. They must never count as
			// missing keys in a later stop-loss pass.
			q := tx.Where("channel_id = ? AND upstream_key_id NOT IN ?", c.ID, c.AssignedKeyIDs).Session(&gorm.Session{})
			var n int64
			if err := q.Model(&OHLaoUpstreamKeySnapshot{}).Where("standby_approved OR linked_account_ids_json NOT IN ?", []string{"[]", ""}).Count(&n).Error; err != nil {
				return err
			}
			if n != 0 {
				return ErrKeyInUse
			}
			if err := tx.Model(&OHLaoSupplyEntry{}).Where("channel_id = ? AND key_id > 0 AND key_id NOT IN ? AND state <> ?", c.ID, c.AssignedKeyIDs, "withdrawn").Count(&n).Error; err != nil {
				return err
			}
			if n != 0 {
				return ErrKeyInUse
			}
			var sites []OwnedSite
			if err := tx.Select("gateway_bindings").Find(&sites).Error; err != nil {
				return err
			}
			for _, site := range sites {
				for _, b := range site.GatewayBindings {
					if b.ChannelID == c.ID && b.UpstreamKeyID > 0 && !c.AllowsKey(b.UpstreamKeyID) {
						return ErrKeyInUse
					}
				}
			}
			if err := q.Delete(&OHLaoUpstreamKeySnapshot{}).Error; err != nil {
				return err
			}
		}
		return tx.Omit(channelTelemetryFields...).Save(c).Error
	})
}

// syncOHLaoUpstreamKeyGroupRename propagates upstream group renames recorded by
// Rates.SyncChannelRates into OHLaoUpstreamKeySnapshot rows inside the same tx.
func syncOHLaoUpstreamKeyGroupRename(tx *gorm.DB, channelID uint, rename RateRename) error {
	return tx.Model(&OHLaoUpstreamKeySnapshot{}).
		Where("channel_id = ? AND (upstream_group_id = ? OR (upstream_group_id = 0 AND upstream_group = ?))", channelID, rename.GroupID, rename.OldName).
		Updates(map[string]any{"upstream_group_id": rename.GroupID, "upstream_group": rename.NewName}).Error
}
