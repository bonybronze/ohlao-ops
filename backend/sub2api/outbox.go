package sub2api

import (
	"context"
	"database/sql"
	"encoding/json"
)

// SQLExecer abstracts *sql.DB, *sql.Conn, and *sql.Tx for scheduler_outbox writes.
type SQLExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// EnqueueAccountChanged records an account_changed event in Sub2API's scheduler_outbox table.
func EnqueueAccountChanged(ctx context.Context, exec SQLExecer, accountID int64, payload any) error {
	return EnqueueOutbox(ctx, exec, "account_changed", &accountID, nil, payload)
}

// EnqueueFullRebuild records a full_rebuild event in Sub2API's scheduler_outbox table.
func EnqueueFullRebuild(ctx context.Context, exec SQLExecer, payload any) error {
	return EnqueueOutbox(ctx, exec, "full_rebuild", nil, nil, payload)
}

// EnqueueOutbox inserts a scheduler_outbox event row inside the caller's DB/Tx handle.
func EnqueueOutbox(ctx context.Context, exec SQLExecer, eventType string, accountID *int64, groupID *int64, payload any) error {
	if exec == nil {
		return nil
	}
	var payloadArg any
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		payloadArg = encoded
	}
	_, err := exec.ExecContext(ctx, `
		insert into scheduler_outbox (event_type, account_id, group_id, payload)
		values ($1, $2, $3, $4)
	`, eventType, accountID, groupID, payloadArg)
	return err
}
