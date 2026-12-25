package api

import (
	"testing"
	"time"
)

func TestQuotaToCurrency(t *testing.T) {
	if got := quotaToCurrencyWithUnit(750000, 0); got != 1.5 {
		t.Fatalf("quotaToCurrencyWithUnit = %v, want 1.5", got)
	}
}

func TestStartOfShanghaiDay(t *testing.T) {
	now := time.Date(2026, 8, 12, 1, 30, 0, 0, time.UTC)
	got := startOfShanghaiDay(now)
	if got.Hour() != 0 || got.Day() != 12 || got.Location().String() != "Asia/Shanghai" {
		t.Fatalf("startOfShanghaiDay = %v", got)
	}
}
