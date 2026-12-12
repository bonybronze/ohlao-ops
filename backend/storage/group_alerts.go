package storage

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// The rate scan owns recovery. It must work even with all notification targets off.
func reconcileGroupAlerts(tx *gorm.DB, channelID uint, now time.Time) error {
	var alerts []OHLaoAutopilotAction
	if err := tx.Where("channel_id = ? AND kind = ? AND status = ?", channelID, "upstream_removed", "pending").Find(&alerts).Error; err != nil || len(alerts) == 0 {
		return err
	}
	var rates []RateSnapshot
	if err := tx.Where("channel_id = ? AND upstream_group_id > 0", channelID).Find(&rates).Error; err != nil {
		return err
	}
	byID := make(map[int64]RateSnapshot, len(rates))
	for _, rate := range rates {
		byID[rate.UpstreamGroupID] = rate
	}
	var keys []OHLaoUpstreamKeySnapshot
	if err := tx.Where("channel_id = ? AND upstream_status = 1 AND missing_streak = 0", channelID).Find(&keys).Error; err != nil {
		return err
	}
	for _, alert := range alerts {
		current, present := byID[alert.UpstreamGroupID]
		keyID := alert.UpstreamKeyID
		// v1.7.5 recorded only the key name in its summary. Match that exact key,
		// never another key serving the same local group. A rebind is not proof of a rename.
		if !present {
			var matched *OHLaoUpstreamKeySnapshot
			for i := range keys {
				key := &keys[i]
				if keyID != 0 && keyID != key.UpstreamKeyID {
					continue
				}
				if keyID == 0 && (key.KeyName == "" || !strings.HasPrefix(alert.Summary, "在用密钥 "+key.KeyName+" 绑定的")) {
					continue
				}
				if matched != nil {
					matched = nil
					break
				}
				matched = key
			}
			if matched == nil || matched.LastSeenAt.Before(alert.CreatedAt) || matched.UpstreamGroupID <= 0 {
				continue
			}
			keyID = matched.UpstreamKeyID
			current, present = byID[matched.UpstreamGroupID]
			if !present {
				if alert.UpstreamGroupID == 0 {
					before, _ := json.Marshal(map[string]any{"title": alert.Title, "summary": alert.Summary, "status": alert.Status})
					if err := tx.Model(&OHLaoAutopilotAction{}).Where("id = ? AND status = ?", alert.ID, "pending").Updates(map[string]any{
						"upstream_key_id": keyID, "upstream_group_id": matched.UpstreamGroupID, "before_json": string(before),
						"title":   fmt.Sprintf("上游分组已移除：%s #%d 影响 [%s]", alert.ChannelName, matched.UpstreamGroupID, alert.GroupName),
						"summary": fmt.Sprintf("在用密钥 %s 绑定的分组 #%d 已从渠道可用分组中移除。", matched.KeyName, matched.UpstreamGroupID),
					}).Error; err != nil {
						return err
					}
				}
				continue
			}
		}
		before := alert.BeforeJSON
		if before == "" || before == "{}" {
			data, _ := json.Marshal(map[string]any{"status": alert.Status, "title": alert.Title, "summary": alert.Summary})
			before = string(data)
		}
		after, _ := json.Marshal(map[string]any{"resolution": "upstream_group_available", "upstream_key_id": keyID, "upstream_group_id": current.UpstreamGroupID, "name": current.ModelName})
		if err := tx.Model(&OHLaoAutopilotAction{}).Where("id = ? AND status = ?", alert.ID, "pending").Updates(map[string]any{
			"status": "resolved", "updated_at": now, "before_json": before, "after_json": string(after),
			"title":   fmt.Sprintf("上游分组可用：%s · %s", alert.ChannelName, current.ModelName),
			"summary": fmt.Sprintf("当前可用分组 #%d「%s」已同步，原告警已自动结案。", current.UpstreamGroupID, current.ModelName),
		}).Error; err != nil {
			return err
		}
	}
	return nil
}
