package api

// Grouping only adds product-compatible memberships. Under-margin and unknown
// relationships remain visible for the operator, as requested; no account is enabled.
import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

type groupingBinding struct {
	ChannelID  uint    `json:"channel_id"`
	GroupID    int64   `json:"group_id"`
	KeyID      int64   `json:"key_id"`
	GroupName  string  `json:"group_name"`
	Platform   string  `json:"platform"`
	Category   string  `json:"category"`
	Source     string  `json:"source"`
	Compatible []int64 `json:"compatible_group_ids"`
	Manual     bool    `json:"requires_manual_pricing"`
}
type groupingMembership struct {
	ID       int64 `json:"id"`
	Priority int   `json:"priority"`
}
type groupingAccount struct {
	ID          int64                `json:"id"`
	Name        string               `json:"name"`
	Platform    string               `json:"platform"`
	Status      string               `json:"status"`
	Schedulable bool                 `json:"schedulable"`
	Cost        float64              `json:"cost"`
	Revision    string               `json:"revision"`
	Secret      string               `json:"secret"`
	Binding     groupingBinding      `json:"binding"`
	Groups      []groupingMembership `json:"groups"`
	Paused      []int64              `json:"paused"`
}
type groupingGroup struct {
	ID               int64   `json:"id"`
	Name             string  `json:"name"`
	Platform         string  `json:"platform"`
	Status           string  `json:"status"`
	SubscriptionType string  `json:"subscription_type"`
	Rate             float64 `json:"rate_multiplier"`
}
type groupingTarget struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	Rate   float64 `json:"rate"`
	Margin float64 `json:"margin"`
	Action string  `json:"action"`
	Reason string  `json:"reason,omitempty"`
}
type groupingRow struct {
	AccountID     int64            `json:"account_id"`
	AccountName   string           `json:"account_name"`
	ChannelID     uint             `json:"channel_id"`
	ChannelName   string           `json:"channel_name"`
	Platform      string           `json:"platform"`
	UpstreamGroup string           `json:"upstream_group"`
	UpstreamKeyID int64            `json:"upstream_key_id"`
	Cost          float64          `json:"cost"`
	UpstreamRate  *float64         `json:"upstream_rate"`
	Schedulable   bool             `json:"schedulable"`
	State         string           `json:"state"`
	Reason        string           `json:"reason,omitempty"`
	NeedsReview   bool             `json:"needs_review"`
	Targets       []groupingTarget `json:"targets"`
}
type groupingPlan struct {
	Digest      string        `json:"digest"`
	GeneratedAt time.Time     `json:"generated_at"`
	CanWrite    bool          `json:"can_write"`
	Additions   int           `json:"additions"`
	Manual      int           `json:"manual"`
	Unbound     int           `json:"unbound"`
	Rows        []groupingRow `json:"rows"`
}
type groupingChange struct {
	AccountID int64                `json:"account_id"`
	Revision  string               `json:"revision"`
	Before    []groupingMembership `json:"before"`
	After     []groupingMembership `json:"after"`
	Added     []int64              `json:"added"`
}
type groupingOperation struct {
	ID        string           `json:"id"`
	Digest    string           `json:"digest"`
	State     string           `json:"state"`
	CreatedAt time.Time        `json:"created_at"`
	UndoneAt  *time.Time       `json:"undone_at,omitempty"`
	Changes   []groupingChange `json:"changes"`
}
type groupingQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func groupingHash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func loadGroupingAccounts(ctx context.Context, q groupingQuery) ([]groupingAccount, error) {
	var raw []byte
	err := q.QueryRowContext(ctx, `select coalesce(jsonb_agg(jsonb_build_object(
 'id',a.id,'name',a.name,'platform',a.platform,'status',a.status,'schedulable',a.schedulable,
 'cost',a.rate_multiplier,'secret',a.credentials->>'api_key','binding',a.extra->'ohlao_upstream_binding',
 'revision',md5(jsonb_build_object('credentials',a.credentials,'extra',a.extra,'status',a.status,'schedulable',a.schedulable,'cost',a.rate_multiplier,'proxy',a.proxy_id)::text),
 'groups',(select coalesce(jsonb_agg(jsonb_build_object('id',group_id,'priority',priority) order by group_id),'[]') from account_groups where account_id=a.id),
 'paused',(select coalesce(jsonb_agg(group_id order by group_id),'[]') from ohlao_rate_guard_group_pauses where account_id=a.id)
 ) order by a.id),'[]') from accounts a where a.deleted_at is null and a.type='apikey' and a.extra ? 'ohlao_upstream_binding'`).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var out []groupingAccount
	err = json.Unmarshal(raw, &out)
	return out, err
}
func loadGroupingGroups(ctx context.Context, q groupingQuery) ([]groupingGroup, error) {
	var raw []byte
	err := q.QueryRowContext(ctx, `select coalesce(jsonb_agg(jsonb_build_object('id',id,'name',name,'platform',platform,'status',status,'subscription_type',subscription_type,'rate_multiplier',rate_multiplier) order by id),'[]') from groups where deleted_at is null`).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var out []groupingGroup
	err = json.Unmarshal(raw, &out)
	return out, err
}

func planGroupingRow(a groupingAccount, groups []groupingGroup, keys []connector.APIKey, upstreamErr error) groupingRow {
	r := groupingRow{AccountID: a.ID, AccountName: a.Name, ChannelID: a.Binding.ChannelID, Platform: a.Platform, UpstreamGroup: a.Binding.GroupName, UpstreamKeyID: a.Binding.KeyID, Cost: a.Cost, Schedulable: a.Schedulable, State: "unchanged", Targets: []groupingTarget{}}
	var key *connector.APIKey
	if upstreamErr == nil {
		for i := range keys {
			k := &keys[i]
			if k.ID == a.Binding.KeyID && k.Key == a.Secret && k.GroupID != nil && *k.GroupID == a.Binding.GroupID {
				key = k
				break
			}
		}
	}
	rate := 0.0
	if key != nil {
		rate = math.Max(key.GroupRatio, key.GroupMaxRatio)
	}
	switch {
	case upstreamErr != nil:
		r.State = "unknown"
		r.Reason = "上游读取失败，重试预览"
	case key == nil:
		r.State = "manual"
		r.Reason = "Key 或固定分组已改变，重新核对绑定"
	case a.Binding.Source != "fixed_upstream_group" || a.Binding.Platform != a.Platform:
		r.State = "manual"
		r.Reason = "绑定信息不完整"
	case key.Status != "active" || key.ExpiresAt != nil && !key.ExpiresAt.After(time.Now()):
		r.State = "manual"
		r.Reason = "上游 Key 已停用或过期"
	case key.GroupName != a.Binding.GroupName:
		r.State = "manual"
		r.Reason = "上游分组名称已改变，需核对用途"
	case a.Binding.Manual || len(a.Binding.Compatible) == 0:
		r.State = "manual"
		r.Reason = "按次计价、特殊用途或尚未确认兼容分组"
	case a.Status != "active" || !a.Schedulable:
		r.State = "paused"
		r.Reason = "保留账号暂停状态"
	case !key.GroupRateVerified || rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0):
		r.State = "unknown"
		r.Reason = "未取得完整有效的上游倍率"
	case math.Abs(a.Cost-rate) > 0.000001:
		r.State = "manual"
		r.Reason = "成本倍率与上游不一致，请先核准成本"
	}
	if key != nil && key.GroupRateVerified && rate > 0 && !math.IsNaN(rate) && !math.IsInf(rate, 0) {
		r.UpstreamRate = &rate
	}
	current := map[int64]bool{}
	compatible := map[int64]bool{}
	paused := map[int64]bool{}
	for _, g := range a.Groups {
		current[g.ID] = true
	}
	for _, id := range a.Binding.Compatible {
		compatible[id] = true
	}
	for _, id := range a.Paused {
		paused[id] = true
	}
	for _, g := range groups {
		if !compatible[g.ID] && !current[g.ID] {
			continue
		}
		t := groupingTarget{ID: g.ID, Name: g.Name, Rate: g.Rate, Action: "skip"}
		if r.UpstreamRate != nil {
			t.Margin = math.Round((g.Rate-rate)*1e6) / 1e6
		}
		switch {
		case current[g.ID]:
			t.Action = "keep"
			if r.UpstreamRate != nil && g.Rate-rate+1e-9 < 0.01 {
				t.Reason = "差额不足 0.01，交管理员处理"
				r.NeedsReview = true
			}
		case r.State != "unchanged":
			t.Reason = r.Reason
		case !compatible[g.ID] || g.Platform != a.Platform || g.SubscriptionType != "standard" || g.Status != "active":
			t.Reason = "用途、平台或分组状态不匹配"
		case paused[g.ID]:
			t.Reason = "倍率守护暂停关系，由守护恢复"
		case g.Rate-rate+1e-9 < 0.01:
			t.Reason = "差额不足 0.01，交管理员处理"
			r.NeedsReview = true
		default:
			t.Action = "add"
		}
		r.Targets = append(r.Targets, t)
	}
	if r.State == "unchanged" {
		for _, t := range r.Targets {
			if t.Action == "add" {
				r.State = "ready"
				break
			}
		}
		if r.State == "unchanged" && r.NeedsReview {
			r.State = "manual"
			r.Reason = "存在差额不足的关系，请核对明细"
		}
	}
	r.NeedsReview = r.NeedsReview || r.State == "manual" || r.State == "unknown"
	return r
}

func buildGroupingPlan(ctx context.Context, db *sql.DB, d *Deps) (groupingPlan, []groupingAccount, []groupingGroup, error) {
	p := groupingPlan{GeneratedAt: time.Now(), CanWrite: os.Getenv("SUB2API_SCHEDULER_WRITE_DISABLED") != "true", Rows: []groupingRow{}}
	accounts, err := loadGroupingAccounts(ctx, db)
	if err != nil {
		return p, nil, nil, err
	}
	groups, err := loadGroupingGroups(ctx, db)
	if err != nil {
		return p, nil, nil, err
	}
	if err = db.QueryRowContext(ctx, `select count(*) from accounts where deleted_at is null and type='apikey' and not coalesce(extra ? 'ohlao_upstream_binding',false)`).Scan(&p.Unbound); err != nil {
		return p, nil, nil, err
	}
	channels, err := d.Channels.List()
	if err != nil {
		return p, nil, nil, err
	}
	type result struct {
		keys []connector.APIKey
		err  error
		name string
	}
	results := map[uint]result{}
	needed := map[uint]bool{}
	for _, a := range accounts {
		needed[a.Binding.ChannelID] = true
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	slots := make(chan struct{}, 4)
	for _, ch := range channels {
		if !needed[ch.ID] {
			continue
		}
		wg.Add(1)
		go func(id uint, name string) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			c, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			keys, e := listAllChannelAPIKeys(c, d, id)
			mu.Lock()
			results[id] = result{keys, e, name}
			mu.Unlock()
		}(ch.ID, ch.Name)
	}
	wg.Wait()
	revisions := []string{}
	for _, a := range accounts {
		source, ok := results[a.Binding.ChannelID]
		if !ok {
			source.err = errors.New("channel missing")
		}
		row := planGroupingRow(a, groups, source.keys, source.err)
		row.ChannelName = source.name
		for _, t := range row.Targets {
			if t.Action == "add" {
				p.Additions++
			}
		}
		if row.NeedsReview {
			p.Manual++
		}
		p.Rows = append(p.Rows, row)
		revisions = append(revisions, a.Revision)
	}
	p.Digest = groupingHash([]any{p.Rows, revisions, groups})
	return p, accounts, groups, nil
}

var groupingJournalReady sync.Map

func ensureGroupingJournal(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("sub2api database is unavailable")
	}
	if _, ok := groupingJournalReady.Load(db); ok {
		return nil
	}
	_, err := db.ExecContext(ctx, `create table if not exists ohlao_grouping_operations(id text primary key,digest text not null,state text not null check(state in ('applied','undone')),created_at timestamptz not null default now(),undone_at timestamptz,changes jsonb not null)`)
	if err == nil {
		groupingJournalReady.Store(db, struct{}{})
	}
	return err
}
func readGroupingOperation(ctx context.Context, q groupingQuery, id string) (groupingOperation, error) {
	var op groupingOperation
	var raw []byte
	err := q.QueryRowContext(ctx, `select id,digest,state,created_at,undone_at,changes from ohlao_grouping_operations where id=$1`, id).Scan(&op.ID, &op.Digest, &op.State, &op.CreatedAt, &op.UndoneAt, &raw)
	if err == nil {
		err = json.Unmarshal(raw, &op.Changes)
	}
	return op, err
}
func groupingError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": message})
}
func registerOHLaoGrouping(g *gin.RouterGroup, d *Deps) {
	g.GET("/ohlao/grouping/preview", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
		defer cancel()
		db, e := openSub2DB(ctx)
		if e != nil {
			groupingError(c, 503, "主站数据库不可用")
			return
		}
		p, _, _, e := buildGroupingPlan(ctx, db, d)
		if e != nil {
			groupingError(c, 503, "读取分组失败，请重试")
			return
		}
		c.JSON(200, gin.H{"data": p})
	})
	g.GET("/ohlao/grouping/history", func(c *gin.Context) {
		ctx := c.Request.Context()
		db, e := openSub2DB(ctx)
		if e != nil {
			groupingError(c, 503, "主站数据库不可用")
			return
		}
		var exists bool
		if e = db.QueryRowContext(ctx, `select to_regclass('ohlao_grouping_operations') is not null`).Scan(&exists); e != nil {
			groupingError(c, 503, "读取历史失败")
			return
		}
		out := []groupingOperation{}
		if exists {
			rows, e := db.QueryContext(ctx, `select id,digest,state,created_at,undone_at,changes from ohlao_grouping_operations where ($1='' or id=$1) order by created_at desc limit 30`, c.Query("id"))
			if e != nil {
				groupingError(c, 503, "读取历史失败")
				return
			}
			defer rows.Close()
			for rows.Next() {
				var op groupingOperation
				var raw []byte
				if e = rows.Scan(&op.ID, &op.Digest, &op.State, &op.CreatedAt, &op.UndoneAt, &raw); e != nil {
					groupingError(c, 503, "读取历史失败")
					return
				}
				if e = json.Unmarshal(raw, &op.Changes); e != nil {
					groupingError(c, 503, "读取历史失败")
					return
				}
				out = append(out, op)
			}
			if rows.Err() != nil {
				groupingError(c, 503, "读取历史失败")
				return
			}
		}
		c.JSON(200, gin.H{"data": out})
	})
	g.POST("/ohlao/grouping/apply", func(c *gin.Context) { changeGrouping(c, d, false) })
	g.POST("/ohlao/grouping/undo", func(c *gin.Context) { changeGrouping(c, d, true) })
}

func changeGrouping(c *gin.Context, d *Deps, undo bool) {
	if os.Getenv("SUB2API_SCHEDULER_WRITE_DISABLED") == "true" {
		groupingError(c, 403, "当前实例只读")
		return
	}
	var req struct {
		ID     string `json:"id"`
		Digest string `json:"digest"`
	}
	if c.ShouldBindJSON(&req) != nil {
		groupingError(c, 400, "请求格式不正确")
		return
	}
	if _, e := uuid.Parse(req.ID); e != nil {
		groupingError(c, 400, "无效操作编号")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 50*time.Second)
	defer cancel()
	db, e := openSub2DB(ctx)
	if e != nil {
		groupingError(c, 503, "主站数据库不可用")
		return
	}
	if e = ensureGroupingJournal(ctx, db); e != nil {
		groupingError(c, 503, "操作记录不可用")
		return
	}
	old, e := readGroupingOperation(ctx, db, req.ID)
	if !undo && e == nil {
		if old.Digest != req.Digest {
			groupingError(c, 409, "操作编号已用于另一份预览")
			return
		}
		c.JSON(200, gin.H{"data": old})
		return
	}
	if undo && errors.Is(e, sql.ErrNoRows) {
		groupingError(c, 404, "尚无成功回执；可使用原操作编号重试执行")
		return
	}
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		groupingError(c, 503, "无法确认操作结果，请重试相同操作编号")
		return
	}
	var accounts []groupingAccount
	var groups []groupingGroup
	var plan groupingPlan
	if !undo {
		plan, accounts, groups, e = buildGroupingPlan(ctx, db, d)
		if e != nil {
			groupingError(c, 503, "读取失败，可重试预览")
			return
		}
		if plan.Digest != req.Digest {
			groupingError(c, 409, "价格、账号或分组已改变，请刷新预览")
			return
		}
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		groupingError(c, 503, "操作未开始，请重试")
		return
	}
	defer tx.Rollback()
	// Serialize duplicate submissions; the journal and all memberships commit together.
	if _, e = tx.ExecContext(ctx, `select pg_advisory_xact_lock(hashtextextended($1,0))`, req.ID); e != nil {
		groupingError(c, 503, "操作繁忙，请重试相同编号")
		return
	}
	found, readErr := readGroupingOperation(ctx, tx, req.ID)
	if readErr != nil && !errors.Is(readErr, sql.ErrNoRows) {
		groupingError(c, 503, "无法确认操作记录，请重试相同编号")
		return
	}
	if !undo && readErr == nil {
		if found.Digest != req.Digest {
			groupingError(c, 409, "操作编号冲突")
			return
		}
		c.JSON(200, gin.H{"data": found})
		return
	}
	if undo {
		if readErr != nil {
			groupingError(c, 503, "读取操作失败")
			return
		}
		old = found
		if old.State == "undone" {
			c.JSON(200, gin.H{"data": old})
			return
		}
	}
	var changes []groupingChange
	if undo {
		changes = old.Changes
	} else {
		byID := map[int64]groupingAccount{}
		for _, a := range accounts {
			byID[a.ID] = a
		}
		for _, r := range plan.Rows {
			if r.State != "ready" {
				continue
			}
			a := byID[r.AccountID]
			ch := groupingChange{AccountID: a.ID, Revision: a.Revision, Before: a.Groups, After: append([]groupingMembership{}, a.Groups...), Added: []int64{}}
			for _, t := range r.Targets {
				if t.Action == "add" {
					ch.Added = append(ch.Added, t.ID)
					ch.After = append(ch.After, groupingMembership{ID: t.ID, Priority: 50})
				}
			}
			sort.Slice(ch.After, func(i, j int) bool { return ch.After[i].ID < ch.After[j].ID })
			changes = append(changes, ch)
		}
	}
	if len(changes) == 0 {
		groupingError(c, 409, "没有需要补齐的分组")
		return
	}
	ids := []int64{}
	gids := []int64{}
	for _, ch := range changes {
		ids = append(ids, ch.AccountID)
		gids = append(gids, ch.Added...)
	}
	if _, e = tx.ExecContext(ctx, `set local lock_timeout='3s'`); e != nil {
		groupingError(c, 503, "无法获得锁")
		return
	}
	if e = lockGroupingRows(ctx, tx, ids, gids); e != nil {
		groupingError(c, 409, "账号正在变更，请刷新后重试")
		return
	}
	live, e := loadGroupingAccounts(ctx, tx)
	if e != nil {
		groupingError(c, 503, "核对账号失败")
		return
	}
	liveByID := map[int64]groupingAccount{}
	for _, a := range live {
		liveByID[a.ID] = a
	}
	if !undo {
		lg, e := loadGroupingGroups(ctx, tx)
		if e != nil || groupingHash(lg) != groupingHash(groups) {
			groupingError(c, 409, "客户分组已变更，请刷新预览")
			return
		}
	}
	for _, ch := range changes {
		a, ok := liveByID[ch.AccountID]
		expected := ch.Before
		if undo {
			expected = ch.After
		}
		if !ok || a.Revision != ch.Revision || groupingHash(a.Groups) != groupingHash(expected) {
			groupingError(c, 409, "账号已被其他操作修改，请检查当前关系；未覆盖人工改动")
			return
		}
		for _, id := range ch.Added {
			for _, p := range a.Paused {
				if p == id {
					groupingError(c, 409, "倍率守护已接管该关系，请刷新后核对")
					return
				}
			}
		}
		for _, id := range ch.Added {
			if undo {
				_, e = tx.ExecContext(ctx, `delete from account_groups where account_id=$1 and group_id=$2`, ch.AccountID, id)
			} else {
				_, e = tx.ExecContext(ctx, `insert into account_groups(account_id,group_id,priority) values($1,$2,50)`, ch.AccountID, id)
			}
			if e != nil {
				groupingError(c, 409, "关系已改变，整批未提交，请刷新")
				return
			}
		}
		if e = enqueueOHLaoSchedulerAccountChanged(ctx, tx, ch.AccountID, map[string]any{"source": "ohlao-one-click-grouping", "operation_id": req.ID, "undo": undo, "group_ids": ch.Added}); e != nil {
			groupingError(c, 503, "调度更新未提交，请重试")
			return
		}
	}
	if undo {
		_, e = tx.ExecContext(ctx, `update ohlao_grouping_operations set state='undone',undone_at=now() where id=$1`, req.ID)
	} else {
		raw, _ := json.Marshal(changes)
		_, e = tx.ExecContext(ctx, `insert into ohlao_grouping_operations(id,digest,state,changes) values($1,$2,'applied',$3)`, req.ID, req.Digest, string(raw))
	}
	if e != nil {
		groupingError(c, 503, "操作记录未提交，请重试")
		return
	}
	if e = tx.Commit(); e != nil {
		groupingError(c, 503, "结果尚未确认，请查看操作记录或使用相同编号重试")
		return
	}
	op, e := readGroupingOperation(ctx, db, req.ID)
	if e != nil {
		groupingError(c, 503, "提交后回执读取失败，请使用相同编号重试")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": op})
}

func lockGroupingRows(ctx context.Context, tx *sql.Tx, ids, gids []int64) error {
	for _, query := range []struct {
		sql string
		ids []int64
	}{
		{`select id from accounts where id=any($1) order by id for update`, ids},
		{`select id from groups where id=any($1) order by id for share`, gids},
	} {
		rows, e := tx.QueryContext(ctx, query.sql, pq.Array(query.ids))
		if e != nil {
			return e
		}
		for rows.Next() {
			var id int64
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return e
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return fmt.Errorf("lock grouping: %w", e)
		}
	}
	return nil
}
