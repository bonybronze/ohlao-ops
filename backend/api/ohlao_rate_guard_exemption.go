package api

import (
	"context"
	"database/sql"
)

// nil desired means reconciling an existing exemption, not creating one from
// an earlier scan. The account lock is shared with automatic group mutations.
// A caller retrying an uncertain commit cannot restore or notify twice.
func reconcileOHLaoRateGuardExemption(ctx context.Context, db *sql.DB, accountID int64, desired *bool, reason string) (string, int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback()
	var accountName string
	if err := tx.QueryRowContext(ctx, `select coalesce(name, '') from accounts where id = $1 and deleted_at is null for update`, accountID).Scan(&accountName); err != nil {
		return "", 0, err
	}
	var exempt bool
	if desired != nil {
		exempt = *desired
		if exempt {
			_, err = tx.ExecContext(ctx, `
				insert into ohlao_rate_guard_account_exemptions(account_id, reason, created_at, updated_at)
				values($1, $2, now(), now()) on conflict(account_id) do update set reason=excluded.reason, updated_at=now()
			`, accountID, reason)
		} else {
			_, err = tx.ExecContext(ctx, `delete from ohlao_rate_guard_account_exemptions where account_id=$1`, accountID)
		}
		if err != nil {
			return "", 0, err
		}
	} else {
		if err := tx.QueryRowContext(ctx, `select exists(select 1 from ohlao_rate_guard_account_exemptions where account_id=$1)`, accountID).Scan(&exempt); err != nil {
			return "", 0, err
		}
	}
	var restored int
	if exempt {
		rows, err := tx.QueryContext(ctx, `
			with released as (
				delete from ohlao_rate_guard_group_pauses where account_id=$1 returning group_id, priority
			)
			insert into account_groups(account_id, group_id, priority)
			select $1, group_id, priority from released
			on conflict(account_id,group_id) do nothing returning group_id
		`, accountID)
		if err != nil {
			return "", 0, err
		}
		groupIDs := []int64{}
		for rows.Next() {
			var groupID int64
			if err := rows.Scan(&groupID); err != nil {
				rows.Close()
				return "", 0, err
			}
			groupIDs = append(groupIDs, groupID)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return "", 0, err
		}
		restored = len(groupIDs)
		if restored > 0 {
			if err := enqueueOHLaoSchedulerAccountChanged(ctx, tx, accountID, map[string]any{
				"source": ohlaoRateGuardSource, "exempt": true, "assignment_on": true, "restored_groups": restored, "group_ids": groupIDs,
			}); err != nil {
				return "", 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return "", 0, err
	}
	return accountName, restored, nil
}
