package sub2api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

var (
	// ErrWriteDisabled is returned when SUB2API_SCHEDULER_WRITE_DISABLED enables read-only lock.
	ErrWriteDisabled = errors.New("scheduler write actions are disabled")
	// ErrNotFound is returned when the target account or group does not exist.
	ErrNotFound = errors.New("target record not found")
	// ErrUnsupportedAPIMutation is returned when a mutation is requested in API write mode without an Admin API endpoint.
	ErrUnsupportedAPIMutation = errors.New("sub2api admin api does not support this mutation; configure SUB2API_WRITE_MODE=db if direct database writes are intended")
)

// OutboxEnqueuer records scheduler change outbox notifications inside a DB transaction.
type OutboxEnqueuer func(ctx context.Context, tx *sql.Tx, accountID int64, payload any) error

// FullRebuildOutboxEnqueuer records scheduler full-rebuild outbox notifications inside a DB transaction.
type FullRebuildOutboxEnqueuer func(ctx context.Context, tx *sql.Tx, payload any) error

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
	RemoveAccountFromGroup(ctx context.Context, accountID, groupID int64, reason string, outboxPayload map[string]any) (removed bool, prevPriority int, err error)
	RestoreAccountToGroup(ctx context.Context, accountID, groupID int64, priority int, reason string, outboxPayload map[string]any) (restored bool, err error)
	ClearLegacyRateGuardPause(ctx context.Context, accountID int64, reasonPrefixes []string, invertedGroupIDs []int64, outboxPayload map[string]any) (cleared bool, err error)
	UpsertSchedulerSettings(ctx context.Context, settings map[string]string, outboxPayload map[string]any) error
}

// AccountRateResult describes the outcome of updating account cost multiplier.
type AccountRateResult struct {
	ID             int64
	RateMultiplier float64
}

// ExtendedWriter adds optional autopilot mutations (cost multiplier sync,
// per-group priority, and safe model_mapping updates) without breaking legacy
// Writer test stubs.
type ExtendedWriter interface {
	Writer
	SetAccountRateMultiplier(ctx context.Context, accountID int64, rateMultiplier float64, reason string) (*AccountRateResult, error)
	SetAccountModelMapping(ctx context.Context, accountID int64, mapping map[string]string, reason string) error
	SetAccountGroupPriority(ctx context.Context, accountID, groupID int64, priority int64, reason string) error
}

// WriterConfig configures API vs DB write routing.
type WriterConfig struct {
	Mode              string
	AdminURL          string
	AdminAPIKey       string
	HTTPClient        *http.Client
	OpenDB            func(context.Context) (*sql.DB, error)
	Outbox            OutboxEnqueuer
	FullRebuildOutbox FullRebuildOutboxEnqueuer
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
			client = &http.Client{
				Timeout:   8 * time.Second,
				Transport: connector.PooledTransport(),
			}
		}
		return &apiWriter{
			baseURL:           strings.TrimRight(cfg.AdminURL, "/"),
			apiKey:            cfg.AdminAPIKey,
			client:            client,
			openDB:            cfg.OpenDB,
			outbox:            cfg.Outbox,
			fullRebuildOutbox: cfg.FullRebuildOutbox,
		}
	}
	return &dbWriter{
		openDB:            cfg.OpenDB,
		outbox:            cfg.Outbox,
		fullRebuildOutbox: cfg.FullRebuildOutbox,
	}
}

// IsSchedulerWriteDisabled returns true when SUB2API_SCHEDULER_WRITE_DISABLED
// is configured as a truthy value ("true", "1", "yes", "on"), ignoring case and whitespace.
func IsSchedulerWriteDisabled() bool {
	v := strings.TrimSpace(os.Getenv("SUB2API_SCHEDULER_WRITE_DISABLED"))
	return strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "yes") || strings.EqualFold(v, "on")
}

// WriteDisabled returns true when Sub2API scheduler writes are disabled via env.
func WriteDisabled() bool {
	return IsSchedulerWriteDisabled()
}

// WriteScope* are fine-grained capabilities that can stay writable when the
// global scheduler write lock (SUB2API_SCHEDULER_WRITE_DISABLED=true) is on.
// Operators opt into only the scopes they need via
// SUB2API_SCHEDULER_WRITE_SCOPES=model_mapping,group_rates (comma separated).
const (
	WriteScopeAccountState        = "account_state"
	WriteScopeAccountPriority     = "account_priority"
	WriteScopeGroupRates          = "group_rates"
	WriteScopeGroupMembership     = "group_membership"
	WriteScopeRateGuard           = "rate_guard"
	WriteScopeAccountCost         = "account_cost"
	WriteScopeAccountProvisioning = "account_provisioning"
	WriteScopeModelMapping        = "model_mapping"
	WriteScopeSchedulerSettings   = "scheduler_settings"
)

// SchedulerWriteScopeList returns the documented scope names in a stable order.
func SchedulerWriteScopeList() []string {
	return []string{
		WriteScopeAccountState,
		WriteScopeAccountPriority,
		WriteScopeGroupRates,
		WriteScopeGroupMembership,
		WriteScopeRateGuard,
		WriteScopeAccountCost,
		WriteScopeAccountProvisioning,
		WriteScopeModelMapping,
		WriteScopeSchedulerSettings,
	}
}

// SchedulerWriteScopes returns the normalized set of scoped write capabilities
// explicitly allowed while the global lock is enabled.
func SchedulerWriteScopes() map[string]bool {
	out := make(map[string]bool)
	raw := os.Getenv("SUB2API_SCHEDULER_WRITE_SCOPES")
	for _, part := range strings.Split(raw, ",") {
		scope := strings.ToLower(strings.TrimSpace(part))
		if scope != "" {
			out[scope] = true
		}
	}
	return out
}

// WriteAllowed reports whether a write for the given capability is permitted.
// When the global lock is off every scope is allowed; when it is on only scopes
// explicitly listed in SUB2API_SCHEDULER_WRITE_SCOPES are allowed.
func WriteAllowed(scope string) bool {
	if !IsSchedulerWriteDisabled() {
		return true
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		return false
	}
	return SchedulerWriteScopes()[scope]
}

func checkSchedulerWrite(scope, method string) bool {
	if !IsSchedulerWriteDisabled() {
		return true
	}
	if !WriteAllowed(scope) {
		return false
	}
	// Scoped writes under the global lock are intentionally rare; log each one
	// so operators have an auditable trace of what bypassed the global lock.
	slog.Info("sub2api scoped write allowed while global write lock is enabled", "scope", scope, "method", method)
	return true
}

type apiWriter struct {
	baseURL           string
	apiKey            string
	client            *http.Client
	openDB            func(context.Context) (*sql.DB, error)
	outbox            OutboxEnqueuer
	fullRebuildOutbox FullRebuildOutboxEnqueuer
}

func (w *apiWriter) Mode() string { return "api" }

func (w *apiWriter) SetAccountSchedulable(ctx context.Context, accountID int64, schedulable bool, reason string) (*AccountSchedulableResult, error) {
	if !checkSchedulerWrite(WriteScopeAccountState, "SetAccountSchedulable") {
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
	if !checkSchedulerWrite(WriteScopeAccountState, "SetAccountActive") {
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
	if !checkSchedulerWrite(WriteScopeAccountPriority, "SetAccountPriority") {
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
// When DB access is available, it delegates to dbWriter to write
// temp_unschedulable_until/reason + outbox instead of toggling schedulable=false.
// When DB access is absent, API mode falls back to SetAccountSchedulable(false, reason).
func (w *apiWriter) SetAccountTempPause(ctx context.Context, accountID int64, until time.Time, reason string) error {
	if !checkSchedulerWrite(WriteScopeAccountState, "SetAccountTempPause") {
		return ErrWriteDisabled
	}
	if w.openDB != nil {
		return (&dbWriter{openDB: w.openDB, outbox: w.outbox, fullRebuildOutbox: w.fullRebuildOutbox}).SetAccountTempPause(ctx, accountID, until, reason)
	}
	_, err := w.SetAccountSchedulable(ctx, accountID, false, reason)
	return err
}

// ClearAccountAutoPause clears OPS auto-pause via dbWriter when DB access is available,
// otherwise restores schedulability via Sub2API Admin API.
func (w *apiWriter) ClearAccountAutoPause(ctx context.Context, accountID int64, reasonPrefix string) (bool, error) {
	if !checkSchedulerWrite(WriteScopeAccountState, "ClearAccountAutoPause") {
		return false, ErrWriteDisabled
	}
	if w.openDB != nil {
		return (&dbWriter{openDB: w.openDB, outbox: w.outbox, fullRebuildOutbox: w.fullRebuildOutbox}).ClearAccountAutoPause(ctx, accountID, reasonPrefix)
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
	if !checkSchedulerWrite(WriteScopeGroupRates, "SetGroupRate") {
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
			err = db.QueryRowContext(ctx, `select id from groups where name = $1 and deleted_at is null`, groupName).Scan(&id)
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

func (w *apiWriter) RemoveAccountFromGroup(ctx context.Context, accountID, groupID int64, reason string, outboxPayload map[string]any) (bool, int, error) {
	if !checkSchedulerWrite(WriteScopeGroupMembership, "RemoveAccountFromGroup") {
		return false, 0, ErrWriteDisabled
	}
	if w.openDB != nil {
		return (&dbWriter{openDB: w.openDB, outbox: w.outbox}).RemoveAccountFromGroup(ctx, accountID, groupID, reason, outboxPayload)
	}
	groupIDs, err := w.fetchAccountGroupIDs(ctx, accountID)
	if err != nil {
		return false, 0, err
	}
	found := false
	next := make([]int64, 0, len(groupIDs))
	for _, gid := range groupIDs {
		if gid == groupID {
			found = true
			continue
		}
		next = append(next, gid)
	}
	if !found {
		return false, 0, nil
	}
	prevPriority := 0
	if w.openDB != nil {
		if db, err := w.openDB(ctx); err == nil {
			_ = db.QueryRowContext(ctx, `select priority from account_groups where account_id = $1 and group_id = $2`, accountID, groupID).Scan(&prevPriority)
		}
	}
	if err := w.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), map[string]any{
		"group_ids": next,
	}, nil); err != nil {
		return false, 0, err
	}
	return true, prevPriority, nil
}

func (w *apiWriter) RestoreAccountToGroup(ctx context.Context, accountID, groupID int64, priority int, reason string, outboxPayload map[string]any) (bool, error) {
	if !checkSchedulerWrite(WriteScopeGroupMembership, "RestoreAccountToGroup") {
		return false, ErrWriteDisabled
	}
	if w.openDB != nil {
		return (&dbWriter{openDB: w.openDB, outbox: w.outbox}).RestoreAccountToGroup(ctx, accountID, groupID, priority, reason, outboxPayload)
	}
	groupIDs, err := w.fetchAccountGroupIDs(ctx, accountID)
	if err != nil {
		return false, err
	}
	for _, gid := range groupIDs {
		if gid == groupID {
			return false, nil
		}
	}
	next := append(groupIDs, groupID)
	if err := w.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), map[string]any{
		"group_ids": next,
	}, nil); err != nil {
		return false, err
	}
	return true, nil
}

func (w *apiWriter) SetAccountRateMultiplier(ctx context.Context, accountID int64, rateMultiplier float64, reason string) (*AccountRateResult, error) {
	if !checkSchedulerWrite(WriteScopeAccountCost, "SetAccountRateMultiplier") {
		return nil, ErrWriteDisabled
	}
	if accountID <= 0 {
		return nil, fmt.Errorf("%w: invalid account id", ErrNotFound)
	}
	if rateMultiplier < 0 {
		return nil, errors.New("rate_multiplier must be >= 0")
	}
	if err := w.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), map[string]any{
		"rate_multiplier": rateMultiplier,
	}, nil); err != nil {
		return nil, err
	}
	return &AccountRateResult{ID: accountID, RateMultiplier: rateMultiplier}, nil
}

func (w *apiWriter) SetAccountModelMapping(ctx context.Context, accountID int64, mapping map[string]string, reason string) error {
	if !checkSchedulerWrite(WriteScopeModelMapping, "SetAccountModelMapping") {
		return ErrWriteDisabled
	}
	if accountID <= 0 {
		return fmt.Errorf("%w: invalid account id", ErrNotFound)
	}
	if w.openDB != nil {
		return updateAccountModelMappingInDB(ctx, w.openDB, w.outbox, accountID, mapping, reason)
	}
	var current struct {
		Data struct {
			Credentials map[string]any `json:"credentials"`
		} `json:"data"`
	}
	if err := w.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), nil, &current); err != nil {
		return err
	}
	creds := current.Data.Credentials
	if creds == nil {
		creds = map[string]any{}
	}
	mapped := make(map[string]any, len(mapping))
	for k, v := range mapping {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			mapped[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	creds["model_mapping"] = mapped
	return w.doJSON(ctx, http.MethodPut, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), map[string]any{
		"credentials": creds,
	}, nil)
}

func (w *apiWriter) SetAccountGroupPriority(ctx context.Context, accountID, groupID int64, priority int64, reason string) error {
	if !checkSchedulerWrite(WriteScopeAccountPriority, "SetAccountGroupPriority") {
		return ErrWriteDisabled
	}
	if accountID <= 0 || groupID <= 0 {
		return fmt.Errorf("%w: invalid account or group id", ErrNotFound)
	}
	if w.openDB != nil {
		return updateAccountGroupPriorityInDB(ctx, w.openDB, w.outbox, accountID, groupID, priority, reason)
	}
	return ErrUnsupportedAPIMutation
}

func (w *apiWriter) ClearLegacyRateGuardPause(ctx context.Context, accountID int64, reasonPrefixes []string, invertedGroupIDs []int64, outboxPayload map[string]any) (bool, error) {
	if !checkSchedulerWrite(WriteScopeRateGuard, "ClearLegacyRateGuardPause") {
		return false, ErrWriteDisabled
	}
	var resp struct {
		Data struct {
			ID          int64   `json:"id"`
			Status      string  `json:"status"`
			Schedulable bool    `json:"schedulable"`
			GroupIDs    []int64 `json:"group_ids"`
		} `json:"data"`
	}
	if err := w.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), nil, &resp); err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if resp.Data.Status != "active" || resp.Data.Schedulable {
		return false, nil
	}
	assigned := make(map[int64]bool, len(resp.Data.GroupIDs))
	for _, gid := range resp.Data.GroupIDs {
		assigned[gid] = true
	}
	for _, invGID := range invertedGroupIDs {
		if assigned[invGID] {
			return false, nil
		}
	}
	_, err := w.SetAccountSchedulable(ctx, accountID, true, "migrated from account rate guard to group rate guard")
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (w *apiWriter) UpsertSchedulerSettings(ctx context.Context, settings map[string]string, outboxPayload map[string]any) error {
	if !checkSchedulerWrite(WriteScopeSchedulerSettings, "UpsertSchedulerSettings") {
		return ErrWriteDisabled
	}
	return ErrUnsupportedAPIMutation
}

func (w *apiWriter) fetchAccountGroupIDs(ctx context.Context, accountID int64) ([]int64, error) {
	var resp struct {
		Data struct {
			GroupIDs []int64 `json:"group_ids"`
		} `json:"data"`
	}
	if err := w.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/accounts/%d", accountID), nil, &resp); err != nil {
		return nil, err
	}
	if resp.Data.GroupIDs == nil {
		return []int64{}, nil
	}
	return append([]int64(nil), resp.Data.GroupIDs...), nil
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
	openDB            func(context.Context) (*sql.DB, error)
	outbox            OutboxEnqueuer
	fullRebuildOutbox FullRebuildOutboxEnqueuer
}

func (w *dbWriter) Mode() string { return "db" }

func (w *dbWriter) SetAccountSchedulable(ctx context.Context, accountID int64, schedulable bool, reason string) (*AccountSchedulableResult, error) {
	if !checkSchedulerWrite(WriteScopeAccountState, "SetAccountSchedulable") {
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
	if !checkSchedulerWrite(WriteScopeAccountState, "SetAccountActive") {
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
	if !checkSchedulerWrite(WriteScopeAccountPriority, "SetAccountPriority") {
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
	if !checkSchedulerWrite(WriteScopeAccountState, "SetAccountTempPause") {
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
			"source":                    "ohlao-ops",
			"adaptive":                  true,
			"pause":                     true,
			"temp_unschedulable_until":  until,
			"temp_unschedulable_reason": reason,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (w *dbWriter) ClearAccountAutoPause(ctx context.Context, accountID int64, reasonPrefix string) (bool, error) {
	if !checkSchedulerWrite(WriteScopeAccountState, "ClearAccountAutoPause") {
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
	if !checkSchedulerWrite(WriteScopeGroupRates, "SetGroupRate") {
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
	var updatedName string
	var updatedRate float64
	err = tx.QueryRowContext(ctx, `
		update groups
		set rate_multiplier = $2,
		    updated_at = now()
		where name = $1 and deleted_at is null
		returning id, name, rate_multiplier
	`, groupName, rateMultiplier).Scan(&updatedID, &updatedName, &updatedRate)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: group not found", ErrNotFound)
		}
		return nil, err
	}
	if w.fullRebuildOutbox != nil {
		if err := w.fullRebuildOutbox(ctx, tx, map[string]any{
			"source":          "ohlao-ops",
			"group_id":        updatedID,
			"group_name":      updatedName,
			"rate_multiplier": updatedRate,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &GroupRateResult{
		ID:             updatedID,
		GroupName:      updatedName,
		RateMultiplier: updatedRate,
	}, nil
}

func (w *dbWriter) RemoveAccountFromGroup(ctx context.Context, accountID, groupID int64, reason string, outboxPayload map[string]any) (bool, int, error) {
	if !checkSchedulerWrite(WriteScopeGroupMembership, "RemoveAccountFromGroup") {
		return false, 0, ErrWriteDisabled
	}
	db, err := w.openDB(ctx)
	if err != nil {
		return false, 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback()

	var status string
	if err := tx.QueryRowContext(ctx, `
		select coalesce(status, '')
		from accounts
		where id = $1 and deleted_at is null
		for update
	`, accountID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, 0, fmt.Errorf("%w: account not found", ErrNotFound)
		}
		return false, 0, err
	}
	if status != "active" {
		return false, 0, nil
	}

	var prevPrio int
	if err := tx.QueryRowContext(ctx, `
		select coalesce(priority, 0) from account_groups where account_id = $1 and group_id = $2 for update
	`, accountID, groupID).Scan(&prevPrio); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, 0, nil
		}
		return false, 0, err
	}

	if _, err := tx.ExecContext(ctx, `
		delete from account_groups where account_id = $1 and group_id = $2
	`, accountID, groupID); err != nil {
		return false, 0, err
	}

	if w.outbox != nil {
		payload := outboxPayload
		if payload == nil {
			payload = map[string]any{
				"source":        "ohlao-ops",
				"group_id":      groupID,
				"group_ids":     []int64{groupID},
				"assignment_on": false,
				"reason":        reason,
			}
		}
		if err := w.outbox(ctx, tx, accountID, payload); err != nil {
			return false, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, 0, err
	}
	return true, prevPrio, nil
}

func (w *dbWriter) RestoreAccountToGroup(ctx context.Context, accountID, groupID int64, priority int, reason string, outboxPayload map[string]any) (bool, error) {
	if !checkSchedulerWrite(WriteScopeGroupMembership, "RestoreAccountToGroup") {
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

	var exists bool
	if err := tx.QueryRowContext(ctx, `
		select exists(select 1 from accounts where id = $1 and deleted_at is null)
	`, accountID).Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		return false, fmt.Errorf("%w: account not found", ErrNotFound)
	}

	var insertedGroupID int64
	err = tx.QueryRowContext(ctx, `
		insert into account_groups (account_id, group_id, priority)
		values ($1, $2, $3)
		on conflict (account_id, group_id) do nothing
		returning group_id
	`, accountID, groupID, priority).Scan(&insertedGroupID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	if w.outbox != nil {
		payload := outboxPayload
		if payload == nil {
			payload = map[string]any{
				"source":        "ohlao-ops",
				"group_id":      groupID,
				"group_ids":     []int64{groupID},
				"assignment_on": true,
				"reason":        reason,
			}
		}
		if err := w.outbox(ctx, tx, accountID, payload); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (w *dbWriter) ClearLegacyRateGuardPause(ctx context.Context, accountID int64, reasonPrefixes []string, invertedGroupIDs []int64, outboxPayload map[string]any) (bool, error) {
	if !checkSchedulerWrite(WriteScopeRateGuard, "ClearLegacyRateGuardPause") {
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

	var status string
	var schedulable bool
	var reason sql.NullString
	err = tx.QueryRowContext(ctx, `
		select coalesce(status, ''), coalesce(schedulable, false), temp_unschedulable_reason
		from accounts where id = $1 and deleted_at is null for update
	`, accountID).Scan(&status, &schedulable, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	trimmedReason := strings.TrimSpace(reason.String)
	matchedPrefix := false
	for _, prefix := range reasonPrefixes {
		if prefix != "" && strings.HasPrefix(trimmedReason, prefix) {
			matchedPrefix = true
			break
		}
	}
	if status != "active" || schedulable || !matchedPrefix {
		return false, nil
	}
	for _, groupID := range invertedGroupIDs {
		var assigned bool
		if err := tx.QueryRowContext(ctx, `select exists (select 1 from account_groups where account_id = $1 and group_id = $2)`, accountID, groupID).Scan(&assigned); err != nil {
			return false, err
		}
		if assigned {
			return false, nil
		}
	}
	if _, err := tx.ExecContext(ctx, `
		update accounts set schedulable = true, temp_unschedulable_until = null,
		temp_unschedulable_reason = null, updated_at = now() where id = $1 and deleted_at is null
	`, accountID); err != nil {
		return false, err
	}
	if w.outbox != nil {
		if err := w.outbox(ctx, tx, accountID, outboxPayload); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (w *dbWriter) UpsertSchedulerSettings(ctx context.Context, settings map[string]string, outboxPayload map[string]any) error {
	if !checkSchedulerWrite(WriteScopeSchedulerSettings, "UpsertSchedulerSettings") {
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

	for key, value := range settings {
		if _, err := tx.ExecContext(ctx, `
			insert into settings (key, value, updated_at)
			values ($1, $2, now())
			on conflict (key) do update
			set value = excluded.value,
			    updated_at = now()
		`, key, value); err != nil {
			return err
		}
	}
	if w.fullRebuildOutbox != nil {
		if err := w.fullRebuildOutbox(ctx, tx, outboxPayload); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (w *dbWriter) SetAccountRateMultiplier(ctx context.Context, accountID int64, rateMultiplier float64, reason string) (*AccountRateResult, error) {
	if !checkSchedulerWrite(WriteScopeAccountCost, "SetAccountRateMultiplier") {
		return nil, ErrWriteDisabled
	}
	if accountID <= 0 {
		return nil, fmt.Errorf("%w: invalid account id", ErrNotFound)
	}
	if rateMultiplier < 0 {
		return nil, errors.New("rate_multiplier must be >= 0")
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
		set rate_multiplier = $2,
		    updated_at = now()
		where id = $1 and deleted_at is null
		returning id
	`, accountID, rateMultiplier).Scan(&updatedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: account not found", ErrNotFound)
		}
		return nil, err
	}
	if w.outbox != nil {
		if err := w.outbox(ctx, tx, updatedID, map[string]any{
			"source":          "ohlao-ops-autopilot",
			"rate_multiplier": rateMultiplier,
			"reason":          reason,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &AccountRateResult{ID: updatedID, RateMultiplier: rateMultiplier}, nil
}

func (w *dbWriter) SetAccountModelMapping(ctx context.Context, accountID int64, mapping map[string]string, reason string) error {
	if !checkSchedulerWrite(WriteScopeModelMapping, "SetAccountModelMapping") {
		return ErrWriteDisabled
	}
	return updateAccountModelMappingInDB(ctx, w.openDB, w.outbox, accountID, mapping, reason)
}

func (w *dbWriter) SetAccountGroupPriority(ctx context.Context, accountID, groupID int64, priority int64, reason string) error {
	if !checkSchedulerWrite(WriteScopeAccountPriority, "SetAccountGroupPriority") {
		return ErrWriteDisabled
	}
	return updateAccountGroupPriorityInDB(ctx, w.openDB, w.outbox, accountID, groupID, priority, reason)
}

func updateAccountModelMappingInDB(
	ctx context.Context,
	openDB func(context.Context) (*sql.DB, error),
	outbox OutboxEnqueuer,
	accountID int64,
	mapping map[string]string,
	reason string,
) error {
	if openDB == nil {
		return errors.New("sub2api db opener is not configured")
	}
	if accountID <= 0 {
		return fmt.Errorf("%w: invalid account id", ErrNotFound)
	}
	clean := make(map[string]string, len(mapping))
	for k, v := range mapping {
		tk, tv := strings.TrimSpace(k), strings.TrimSpace(v)
		if tk != "" && tv != "" {
			clean[tk] = tv
		}
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	db, err := openDB(ctx)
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
		set credentials = jsonb_set(coalesce(credentials, '{}'::jsonb), '{model_mapping}', $2::jsonb, true),
		    updated_at = now()
		where id = $1 and deleted_at is null
		returning id
	`, accountID, string(raw)).Scan(&updatedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: account not found", ErrNotFound)
		}
		return err
	}
	if outbox != nil {
		if err := outbox(ctx, tx, updatedID, map[string]any{
			"source":             "ohlao-ops-autopilot",
			"model_mapping_sync": true,
			"model_count":        len(clean),
			"reason":             reason,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func updateAccountGroupPriorityInDB(
	ctx context.Context,
	openDB func(context.Context) (*sql.DB, error),
	outbox OutboxEnqueuer,
	accountID, groupID, priority int64,
	reason string,
) error {
	if openDB == nil {
		return errors.New("sub2api db opener is not configured")
	}
	if accountID <= 0 || groupID <= 0 {
		return fmt.Errorf("%w: invalid account or group id", ErrNotFound)
	}
	db, err := openDB(ctx)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var updatedAccountID int64
	if err := tx.QueryRowContext(ctx, `
		update account_groups
		set priority = $3
		where account_id = $1 and group_id = $2
		returning account_id
	`, accountID, groupID, priority).Scan(&updatedAccountID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: account group assignment not found", ErrNotFound)
		}
		return err
	}
	if outbox != nil {
		if err := outbox(ctx, tx, updatedAccountID, map[string]any{
			"source":         "ohlao-ops-autopilot",
			"group_id":       groupID,
			"group_priority": priority,
			"group_ids":      []int64{groupID},
			"reason":         reason,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}
