package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/monitor"
	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type batchTestMonitor struct {
	stubMonitor
	runner  monitor.Service
	started chan uint
	release chan struct{}
	fail    atomic.Bool
}

func (m *batchTestMonitor) RunChannelBatch(ctx context.Context, channels []storage.Channel, work func(storage.Channel)) {
	m.runner.RunChannelBatch(ctx, channels, work)
}
func (m *batchTestMonitor) RefreshBalance(ctx context.Context, c *storage.Channel) error {
	m.started <- c.ID
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.release:
	}
	if c.Name == "failed" && m.fail.Load() {
		return errors.New("upstream unavailable")
	}
	return nil
}

func TestCollectionParallelSSEOverlapAndRecovery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	for _, name := range []string{"first", "failed", "third"} {
		if err := channels.Create(&storage.Channel{Name: name, Type: storage.ChannelTypeNewAPI, SiteURL: "https://example.test", Username: "test", PasswordCipher: "test", MonitorEnabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	m := &batchTestMonitor{started: make(chan uint, 10), release: make(chan struct{})}
	m.runner.ConfigureConcurrency(2)
	m.fail.Store(true)
	r := gin.New()
	registerChannels(r.Group("/api"), &Deps{Channels: channels, Monitor: m})
	result := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		r.ServeHTTP(result, httptest.NewRequest(http.MethodPost, "/api/channels/sync-all", nil))
		close(done)
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-m.started:
		case <-time.After(2 * time.Second):
			close(m.release)
			t.Fatal("configured batch did not start concurrently")
		}
	}
	overlap := httptest.NewRecorder()
	r.ServeHTTP(overlap, httptest.NewRequest(http.MethodPost, "/api/channels/sync-all", nil))
	if overlap.Code != http.StatusConflict {
		t.Fatalf("overlapping round accepted: %d", overlap.Code)
	}
	close(m.release)
	<-done
	if result.Code != http.StatusOK {
		t.Fatalf("batch status %d", result.Code)
	}
	events := []progress.Event{}
	for _, line := range strings.Split(result.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev progress.Event
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatalf("interleaved SSE: %v", err)
		}
		events = append(events, ev)
	}
	if len(events) != 4 {
		t.Fatalf("missing terminal receipts: %#v", events)
	}
	last := events[len(events)-1]
	if last.ChannelID != 0 || last.Stage != progress.StageError || !strings.Contains(last.Message, "成功 2，失败 1") {
		t.Fatalf("incorrect final accounting: %#v", last)
	}
	seen := map[uint]bool{}
	for _, ev := range events[:3] {
		if ev.ChannelID == 0 || ev.Total != 3 || seen[ev.ChannelID] {
			t.Fatalf("invalid per-channel receipt: %#v", ev)
		}
		seen[ev.ChannelID] = true
	}
	m.fail.Store(false)
	recovered := httptest.NewRecorder()
	r.ServeHTTP(recovered, httptest.NewRequest(http.MethodPost, "/api/channels/sync-all", nil))
	if recovered.Code != http.StatusOK || !strings.Contains(recovered.Body.String(), "成功 3，失败 0") {
		t.Fatalf("retry did not recover: %s", recovered.Body.String())
	}
}
