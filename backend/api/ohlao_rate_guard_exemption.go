package api

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// nil desired means reconciling an existing exemption, not creating one from
// an earlier scan. The account lock is shared with automatic group mutations.
func reconcileOHLaoRateGuardExemption(ctx context.Context, opsDB *gorm.DB, subDB *sql.DB, writer sub2api.Writer, accountID int64, desired *bool, reason string) (string, int, error) {
	if opsDB == nil {
		return "", 0, errors.New("ops database is unavailable")
	}
	if subDB == nil {
		return "", 0, errors.New("sub2api database is unavailable")
	}
	if writer == nil {
		return "", 0, errors.New("sub2api writer is unavailable")
	}
	if err := ensureOHLaoRateGuardLocalStorage(opsDB); err != nil {
		return "", 0, err
	}

	unlock := rateGuardAccountLock(accountID)
	defer unlock()

	var accountName string
	if err := subDB.QueryRowContext(ctx, `select coalesce(name, '') from accounts where id = $1 and deleted_at is null`, accountID).Scan(&accountName); err != nil {
		return "", 0, err
	}

	now := time.Now()
	var exempt bool
	if desired != nil {
		exempt = *desired
		if exempt {
			record := storage.OHLaoRateGuardAccountExemption{
				AccountID: accountID,
				Reason:    reason,
				CreatedAt: now,
				UpdatedAt: now,
			}
			if err := opsDB.WithContext(ctx).Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "account_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"reason", "updated_at"}),
			}).Create(&record).Error; err != nil {
				return "", 0, err
			}
		} else {
			if err := opsDB.WithContext(ctx).Where("account_id = ?", accountID).Delete(&storage.OHLaoRateGuardAccountExemption{}).Error; err != nil {
				return "", 0, err
			}
		}
	} else {
		var count int64
		if err := opsDB.WithContext(ctx).Model(&storage.OHLaoRateGuardAccountExemption{}).Where("account_id = ?", accountID).Count(&count).Error; err != nil {
			return "", 0, err
		}
		exempt = count > 0
	}

	var restored int
	if exempt {
		var pauses []storage.OHLaoRateGuardGroupPause
		if err := opsDB.WithContext(ctx).Where("account_id = ?", accountID).Order("group_id ASC").Find(&pauses).Error; err != nil {
			return "", 0, err
		}
		for _, pause := range pauses {
			changed, err := writer.RestoreAccountToGroup(ctx, accountID, pause.GroupID, pause.Priority, "rate guard exemption restored group assignment", map[string]any{
				"source":        ohlaoRateGuardSource,
				"exempt":        true,
				"assignment_on": true,
				"group_id":      pause.GroupID,
				"group_ids":     []int64{pause.GroupID},
			})
			if err != nil {
				return "", restored, err
			}
			if err := opsDB.WithContext(ctx).Where("account_id = ? AND group_id = ?", accountID, pause.GroupID).Delete(&storage.OHLaoRateGuardGroupPause{}).Error; err != nil {
				return "", restored, err
			}
			if changed {
				restored++
			}
		}
	}
	return accountName, restored, nil
}
