package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestChannelGridRatesRead(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	for _, item := range []storage.Channel{{ID: 1, Name: "active", MonitorEnabled: true}, {ID: 2, Name: "paused"}} {
		if err := channels.Create(&item); err != nil {
			t.Fatal(err)
		}
	}
	rates := storage.NewRates(db)
	for _, item := range []storage.RateSnapshot{{ChannelID: 2, ModelName: "B", Ratio: .2}, {ChannelID: 1, ModelName: "A", Ratio: .1}, {ChannelID: 99, ModelName: "orphan", Ratio: .3}} {
		if _, err := rates.Upsert(&item); err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	registerChannels(router.Group("/api"), &Deps{Channels: channels, Rates: rates})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/channels/rates", nil))
	if w.Code != 200 {
		t.Fatalf("rates status: %d", w.Code)
	}
	var response struct {
		Data []storage.RateSnapshot `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) != 2 || response.Data[0].ChannelID != 1 || response.Data[1].ChannelID != 2 {
		t.Fatalf("grid must retain paused channels and exclude orphan snapshots: %+v", response.Data)
	}
	if err := db.Migrator().DropTable(&storage.RateSnapshot{}); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/channels/rates", nil))
	if w.Code != 500 {
		t.Fatalf("failed read must be visible, got %d", w.Code)
	}
}
