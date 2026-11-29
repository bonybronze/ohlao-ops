package sub2api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrWriteDisabled is returned when SUB2API_SCHEDULER_WRITE_DISABLED=true.
	ErrWriteDisabled = errors.New("scheduler write actions are disabled")
	// ErrNotFound is returned when the target account or group does not exist.
	ErrNotFound = errors.New("target record not found")
)

// OutboxEnqueuer records scheduler change outbox notifications inside a DB transaction.
type OutboxEnqueuer func(ctx context.Context, tx *sql.Tx, accountID int64, payload any) error

// AccountSchedulableResult describes the outcome of updating schedulable state.
type AccountSchedulableResult struct {
	ID          int64
	Schedulable bool
}

// AccountActiveResult describes the outcome of updating account status.
type AccountActiveResult struct {
	ID          int64
	Active      bool
	Status      string
	Schedulable bool
}

// AccountPriorityResult describes the outcome of updating account priority.
type AccountPriorityResult struct {
	ID       int64
	Priority int64
}

// GroupRateResult describes the outcome of updating group rate multiplier.
type GroupRateResult struct {
	ID             int64
	GroupName      string
	RateMultiplier float64
}

// Writer abstracts mutating operations on Sub2API accounts and groups.
type Writer interface {
	Mode() string
	SetAccountSchedulable(ctx context.Context, accountID int64, schedulable bool, reason string) (*AccountSchedulableResult, error)
	SetAccountActive(ctx context.Context, accountID int64, active bool, reason string) (*AccountActiveResult, error)
	SetAccountPriority(ctx context.Context, accountID int64, priority int64, reason string) (*AccountPriorityResult, error)
	SetAccountTempPause(ctx context.Context, accountID int64, until time.Time, reason string) error
	ClearAccountAutoPause(ctx context.Context, accountID int64, reasonPrefix string) (bool, error)
	SetGroupRate(ctx context.Context, groupName string, rateMultiplier float64) (*GroupRateResult, error)
}

// WriterConfig configures API vs DB write routing.
type WriterConfig struct {
	Mode        string
	AdminURL    string
	AdminAPIKey string
	HTTPClient  *http.Client
	OpenDB      func(context.Context) (*sql.DB, error)
	Outbox      OutboxEnqueuer
}

// WriterConfigFromEnv constructs a WriterConfig from runtime environment variables.
func WriterConfigFromEnv(openDB func(context.Context) (*sql.DB, error), outbox OutboxEnqueuer) WriterConfig {
	return WriterConfig{
		Mode:        strings.TrimSpace(os.Getenv("SUB2API_WRITE_MODE")),
		AdminURL:    strings.TrimRight(strings.TrimSpace(os.Getenv("SUB2API_ADMIN_URL")), "/"),
		AdminAPIKey: strings.TrimSpace(os.Getenv("SUB2API_ADMIN_API_KEY")),
		OpenDB:      openDB,
		Outbox:      outbox,
	}
}

// NewWriter creates a dual-mode Sub2API writer.
// When Mode is "api", or Mode is empty and both AdminURL and AdminAPIKey are set,
// writes go through Sub2API's Admin HTTP API so Sub2API updates PG + Redis + audit logs.
// Otherwise it falls back to transactional DB writes with scheduler outbox enqueueing.
func NewWriter(cfg WriterConfig) Writer {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "api" || (mode == "" && cfg.AdminURL != "" && cfg.AdminAPIKey != "") {
		client := cfg.HTTPClient
		if client == nil {
			client = &http.Client{Timeout: 8 * time.Second}
		}
		return &apiWriter{
			baseURL: strings.TrimRight(cfg.AdminURL, "/"),
			apiKey:  cfg.AdminAPIKey,
			client:  client,
			openDB:  cfg.OpenDB,
		}
	}
	return &dbWriter{
		openDB: cfg.OpenDB,
		outbox: cfg.Outbox,
	}
}

// WriteDisabled returns true when Sub2API scheduler writes are disabled via env.
func WriteDisabled() bool {
	return os.Getenv("SUB2API_SCHEDULER_WRITE_DISABLED") == "true"
}

type apiWriter struct {
	baseURL string
	apiKey  string
	client  *http.Client
	openDB  func(context.Context) (*sql.DB, error)
}

func (w *apiWriter) Mode() string { return "api" }

func (w *apiWriter) SetAccountSchedulable(ctx context.Context, accountID int64, schedulable bool, reason string) (*AccountSchedulableResult, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if err := w.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/accounts/%d/schedulable", accountID), map[string]any{
		"schedulable": schedulable,
		"reason":      reason,
	}, nil); err != nil {
		return nil, err
	}
	return &AccountSchedulableResult{ID: accountID, Schedulable: schedulable}, nil
}

func (w *apiWriter) SetAccountActive(ctx context.Context, accountID int64, active bool, reason string) (*AccountActiveResult, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	status := "inactive"
	if active {
		status = "active"
	}
	var resp struct {
		Data struct {
			ID          int64  `json:"id"`
			Status      string `json:"status"`
			Schedulable bool   `json:"schedulable"`
		} `json:"data"`
	}
	if err := w.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), map[string]any{
		"status": status,
	}, &resp); err != nil {
		return nil, err
	}
	outID := resp.Data.ID
	if outID == 0 {
		outID = accountID
	}
	outStatus := resp.Data.Status
	if outStatus == "" {
		outStatus = status
	}
	return &AccountActiveResult{
		ID:          outID,
		Active:      active,
		Status:      outStatus,
		Schedulable: resp.Data.Schedulable,
	}, nil
}

func (w *apiWriter) SetAccountPriority(ctx context.Context, accountID int64, priority int64, reason string) (*AccountPriorityResult, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	if err := w.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), map[string]any{
		"priority": priority,
	}, nil); err != nil {
		return nil, err
	}
	return &AccountPriorityResult{ID: accountID, Priority: priority}, nil
}

// SetAccountTempPause pauses an account temporarily.
// Sub2API Admin API currently exposes schedulable toggle rather than temporary
// cooldown TTL, so API mode falls back to SetAccountSchedulable(false, reason).
func (w *apiWriter) SetAccountTempPause(ctx context.Context, accountID int64, until time.Time, reason string) error {
	_, err := w.SetAccountSchedulable(ctx, accountID, false, reason)
	return err
}

// ClearAccountAutoPause restores schedulability via Sub2API Admin API when clearing auto-pause.
func (w *apiWriter) ClearAccountAutoPause(ctx context.Context, accountID int64, reasonPrefix string) (bool, error) {
	if WriteDisabled() {
		return false, ErrWriteDisabled
	}
	_, err := w.SetAccountSchedulable(ctx, accountID, true, "")
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (w *apiWriter) SetGroupRate(ctx context.Context, groupName string, rateMultiplier float64) (*GroupRateResult, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	groupID, err := w.resolveGroupID(ctx, groupName)
	if err != nil {
		return nil, err
	}
	if err := w.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/groups/%d", groupID), map[string]any{
		"rate_multiplier": rateMultiplier,
	}, nil); err != nil {
		return nil, err
	}
	return &GroupRateResult{
		ID:             groupID,
		GroupName:      groupName,
		RateMultiplier: rateMultiplier,
	}, nil
}

func (w *apiWriter) resolveGroupID(ctx context.Context, groupName string) (int64, error) {
	if w.openDB != nil {
		if db, err := w.openDB(ctx); err == nil {
			var id int64
			err = db.QueryRowContext(ctx, `select id from groups where name = $1`, groupName).Scan(&id)
			if err == nil && id > 0 {
				return id, nil
			}
			if errors.Is(err, sql.ErrNoRows) {
				return 0, fmt.Errorf("%w: group not found", ErrNotFound)
			}
		}
	}
	var resp struct {
		Data []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := w.doJSON(ctx, http.MethodGet, "/api/v1/admin/groups/all", nil, &resp); err != nil {
		return 0, err
	}
	for _, g := range resp.Data {
		if g.Name == groupName && g.ID > 0 {
			return g.ID, nil
		}
	}
	return 0, fmt.Errorf("%w: group not found", ErrNotFound)
}

func (w *apiWriter) doJSON(ctx context.Context, method, path string, body any, out any) error {
	if w.baseURL == "" || w.apiKey == "" {
		return errors.New("SUB2API_ADMIN_URL and SUB2API_ADMIN_API_KEY are required for api write mode")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, w.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", w.apiKey)
	req.Header.Set("Authorization", "Bearer "+w.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return fmt.Errorf("sub2api admin api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read sub2api response: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrNotFound, strings.TrimSpace(string(respBytes)))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if msg == "" {
			msg = strconv.Itoa(resp.StatusCode)
		}
		return fmt.Errorf("sub2api admin api HTTP %d: %s", resp.StatusCode, msg)
	}
	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode sub2api response: %w", err)
		}
	}
	return nil
}

type dbWriter struct {
	openDB func(context.Context) (*sql.DB, error)
	outbox OutboxEnqueuer
}

func (w *dbWriter) Mode() string { return "db" }

func (w *dbWriter) SetAccountSchedulable(ctx context.Context, accountID int64, schedulable bool, reason string) (*AccountSchedulableResult, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	db, err := w.openDB(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var row *sql.Row
	if schedulable {
		row = tx.QueryRowContext(ctx, `
			update accounts
			set schedulable = true,
			    temp_unschedulable_until = null,
			    temp_unschedulable_reason = null,
			    updated_at = now()
			where id = $1 and deleted_at is null
			returning id
		`, accountID)
	} else {
		row = tx.QueryRowContext(ctx, `
			update accounts
			set schedulable = false,
			    temp_unschedulable_until = null,
			    temp_unschedulable_reason = $2,
			    updated_at = now()
			where id = $1 and deleted_at is null
			returning id
		`, accountID, reason)
	}

	var updatedID int64
	if err := row.Scan(&updatedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: account not found", ErrNotFound)
		}
		return nil, err
	}
	if w.outbox != nil {
		if err := w.outbox(ctx, tx, updatedID, map[string]any{
			"source":      "ohlao-ops",
			"schedulable": schedulable,
			"reason":      reason,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &AccountSchedulableResult{ID: updatedID, Schedulable: schedulable}, nil
}

func (w *dbWriter) SetAccountActive(ctx context.Context, accountID int64, active bool, reason string) (*AccountActiveResult, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	db, err := w.openDB(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	status := "inactive"
	if active {
		status = "active"
	}
	var updatedID int64
	var schedulable bool
	if err := tx.QueryRowContext(ctx, `
		update accounts
		set status = $2,
		    updated_at = now()
		where id = $1 and deleted_at is null
		returning id, coalesce(schedulable, false)
	`, accountID, status).Scan(&updatedID, &schedulable); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: account not found", ErrNotFound)
		}
		return nil, err
	}
	if w.outbox != nil {
		if err := w.outbox(ctx, tx, updatedID, map[string]any{
			"source": "ohlao-ops",
			"active": active,
			"status": status,
			"reason": reason,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &AccountActiveResult{
		ID:          updatedID,
		Active:      active,
		Status:      status,
		Schedulable: schedulable,
	}, nil
}

func (w *dbWriter) SetAccountPriority(ctx context.Context, accountID int64, priority int64, reason string) (*AccountPriorityResult, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	db, err := w.openDB(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var updatedID int64
	if err := tx.QueryRowContext(ctx, `
		update accounts
		set priority = $2,
		    updated_at = now()
		where id = $1 and deleted_at is null
		returning id
	`, accountID, priority).Scan(&updatedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: account not found", ErrNotFound)
		}
		return nil, err
	}
	if w.outbox != nil {
		if err := w.outbox(ctx, tx, updatedID, map[string]any{
			"source":   "ohlao-ops",
			"priority": priority,
			"reason":   reason,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &AccountPriorityResult{ID: updatedID, Priority: priority}, nil
}

func (w *dbWriter) SetAccountTempPause(ctx context.Context, accountID int64, until time.Time, reason string) error {
	if WriteDisabled() {
		return ErrWriteDisabled
	}
	db, err := w.openDB(ctx)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var updatedID int64
	if err := tx.QueryRowContext(ctx, `
		update accounts
		set temp_unschedulable_until = $2,
		    temp_unschedulable_reason = $3,
		    updated_at = now()
		where id = $1 and deleted_at is null and status = 'active' and schedulable = true
		  and (temp_unschedulable_until is null or temp_unschedulable_until <= now() or temp_unschedulable_reason like 'ohlao-auto:%')
		returning id
	`, accountID, until, reason).Scan(&updatedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("account %d pause was not applied", accountID)
		}
		return err
	}
	if w.outbox != nil {
		if err := w.outbox(ctx, tx, updatedID, map[string]any{
			"source":                   "ohlao-ops",
			"adaptive":                 true,
			"pause":                    true,
			"temp_unschedulable_until": until,
			"temp_unschedulable_reason": reason,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (w *dbWriter) ClearAccountAutoPause(ctx context.Context, accountID int64, reasonPrefix string) (bool, error) {
	if WriteDisabled() {
		return false, ErrWriteDisabled
	}
	db, err := w.openDB(ctx)
	if err != nil {
		return false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	prefix := strings.TrimSpace(reasonPrefix)
	if prefix == "" {
		prefix = "ohlao-auto:"
	}
	var updatedID int64
	if err := tx.QueryRowContext(ctx, `
		update accounts
		set temp_unschedulable_until = null,
		    temp_unschedulable_reason = null,
		    updated_at = now()
		where id = $1 and deleted_at is null and schedulable = true
		  and temp_unschedulable_reason like $2
		returning id
	`, accountID, prefix+"%").Scan(&updatedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if w.outbox != nil {
		if err := w.outbox(ctx, tx, updatedID, map[string]any{
			"source":        "ohlao-ops",
			"adaptive":      true,
			"recover_pause": true,
			"recovered":     true,
		}); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (w *dbWriter) SetGroupRate(ctx context.Context, groupName string, rateMultiplier float64) (*GroupRateResult, error) {
	if WriteDisabled() {
		return nil, ErrWriteDisabled
	}
	db, err := w.openDB(ctx)
	if err != nil {
		return nil, err
	}
	var updatedID int64
	var updatedName string
	var updatedRate float64
	err = db.QueryRowContext(ctx, `
		update groups
		set rate_multiplier = $2,
		    updated_at = now()
		where name = $1
		returning id, name, rate_multiplier
	`, groupName, rateMultiplier).Scan(&updatedID, &updatedName, &updatedRate)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: group not found", ErrNotFound)
		}
		return nil, err
	}
	return &GroupRateResult{
		ID:             updatedID,
		GroupName:      updatedName,
		RateMultiplier: updatedRate,
	}, nil
}
