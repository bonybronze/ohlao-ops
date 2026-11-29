package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

// The existing history page can explicitly retry a day without waiting for the
// next scheduled round. Progress streams while other pages remain usable.
func ohlaoRetryDailyAccounting(c *gin.Context, d *Deps) {
	var in struct {
		Date string `json:"business_date"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	date, ok := parseOHLaoBillingDate(in.Date, ohlaoBillingLocation())
	if !ok || !date.Before(ohlaoBillingDayStart(time.Now().In(ohlaoBillingLocation()))) {
		fail(c, http.StatusBadRequest, errors.New("只能补采今天之前的业务日期"))
		return
	}
	collector, ok := d.Monitor.(interface {
		CaptureDailyReconciliation(context.Context, time.Time) error
	})
	if !ok {
		fail(c, http.StatusServiceUnavailable, errors.New("账目采集服务尚未就绪"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Minute)
	defer cancel()
	ctx = progress.WithObserver(ctx, setupSSE(c))
	progress.Start(ctx, progress.StageCost, "正在补采 "+in.Date)
	collectionErr := collector.CaptureDailyReconciliation(ctx, date.AddDate(0, 0, 1))
	progress.Start(ctx, progress.StageCost, "正在核对完整性并保存账目")
	if err := RunOHLaoDailyAccountingFreeze(ctx, d, date, collectionErr); err != nil {
		progress.Fail(ctx, progress.StageError, err.Error())
		return
	}
	var raw storage.OHLaoDailyAccountingRawSnapshot
	if err := d.DB.WithContext(ctx).Where("business_date = ?", in.Date).First(&raw).Error; err != nil {
		progress.Fail(ctx, progress.StageError, err.Error())
		return
	}
	status, message := raw.CollectionStatus, raw.CollectionError
	if raw.LatestStatus != "" {
		status, message = raw.LatestStatus, raw.LatestError
	}
	if status != "success" {
		progress.Fail(ctx, progress.StageError, "已保存采集证据，仍需补采核对："+message)
		return
	}
	progress.OK(ctx, progress.StageDone, "补采和核账完成", map[string]string{"business_date": in.Date})
}
