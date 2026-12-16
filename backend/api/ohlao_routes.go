package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func registerOHLao(g *gin.RouterGroup, d *Deps) {
	registerUpstreamModels(g, d)
	g.GET("/ohlao/runtime", ohlaoRuntime)
	g.GET("/ohlao/runtime-hot-state", ohlaoRuntimeHotState)
	g.GET("/ohlao/system/cpu-guard", func(c *gin.Context) {
		if d == nil || d.CPUGuard == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "cpu guard is unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": d.CPUGuard.Status()})
	})
	g.GET("/ohlao/group-status", func(c *gin.Context) { ohlaoGroupStatuses(c, d) })
	g.GET("/ohlao/admin/group-status", func(c *gin.Context) { ohlaoAdminGroupStatuses(c, d) })
	g.GET("/ohlao/telemetry/official-status", func(c *gin.Context) { ohlaoGetOfficialTelemetry(c, d) })
	g.GET("/ohlao/affiliate/summary", ohlaoAffiliateSummary)
	g.GET("/ohlao/scheduler/accounts", func(c *gin.Context) { ohlaoSchedulerAccounts(c, d) })
	g.GET("/ohlao/scheduler/adaptive", func(c *gin.Context) { ohlaoAdaptiveDispatch(c, d) })
	g.PATCH("/ohlao/scheduler/adaptive", func(c *gin.Context) { ohlaoSetAdaptiveDispatch(c, d) })
	g.POST("/ohlao/scheduler/adaptive/run", func(c *gin.Context) { ohlaoRunAdaptiveDispatch(c, d) })
	g.POST("/ohlao/scheduler/adaptive/rollback", func(c *gin.Context) { ohlaoRollbackAdaptiveDispatch(c, d) })
	g.POST("/ohlao/scheduler/adaptive/recalibrate", func(c *gin.Context) { ohlaoRecalibrateAdaptiveDispatch(c, d) })
	g.GET("/ohlao/scheduler/ai-advisor", func(c *gin.Context) { ohlaoAIAdvisorConfig(c, d) })
	g.PUT("/ohlao/scheduler/ai-advisor", func(c *gin.Context) { ohlaoSaveAIAdvisorConfig(c, d) })
	g.POST("/ohlao/scheduler/ai-advisor/test", func(c *gin.Context) { ohlaoTestAIAdvisor(c, d) })
	g.POST("/ohlao/scheduler/ai-advisor/evaluate", func(c *gin.Context) { ohlaoRunAIAdvisor(c, d) })
	g.POST("/ohlao/scheduler/ai-advisor/apply", func(c *gin.Context) { ohlaoApplyAIAdvisorRecommendation(c, d) })
	g.PATCH("/ohlao/scheduler/strategy", ohlaoSetSchedulerStrategy)
	g.GET("/ohlao/billing-summary", func(c *gin.Context) { ohlaoBillingSummaryView(c, d) })
	g.GET("/ohlao/rate-monitor", func(c *gin.Context) { ohlaoRateMonitor(c, d) })
	g.GET("/ohlao/real-model-pricing", func(c *gin.Context) { ohlaoRealModelPricing(c, d) })
	g.GET("/ohlao/auto-pricing/overview", func(c *gin.Context) { ohlaoGetAutoPricingOverview(c, d) })
	g.PUT("/ohlao/auto-pricing/policy", func(c *gin.Context) { ohlaoSaveAutoPricingPolicy(c, d) })
	g.POST("/ohlao/auto-pricing/run", func(c *gin.Context) { ohlaoRunAutoPricing(c, d) })
	g.POST("/ohlao/auto-pricing/groups/:id/restore-baseline", func(c *gin.Context) { ohlaoRestoreAutoPricingBaseline(c, d) })
	g.POST("/ohlao/quick-bootstrap", func(c *gin.Context) { ohlaoQuickBootstrap(c, d) })
	g.GET("/ohlao/rate-guard/status", func(c *gin.Context) { getOHLaoRateGuardStatus(c, d) })
	g.GET("/ohlao/recharge-ledger", func(c *gin.Context) { ohlaoRechargeLedger(c, d) })
	g.POST("/ohlao/recharge-ledger/sync", func(c *gin.Context) { ohlaoRechargeLedgerSync(c, d) })
	g.GET("/ohlao/subscription-ledger", func(c *gin.Context) { ohlaoSubscriptionLedger(c, d) })
	g.GET("/ohlao/cashflow-summary", func(c *gin.Context) { ohlaoCashflowSummary(c, d) })
	g.GET("/ohlao/business-attributions", func(c *gin.Context) { ohlaoListBusinessAttributions(c, d) })
	g.POST("/ohlao/business-attributions", func(c *gin.Context) { ohlaoSaveBusinessAttribution(c, d) })
	g.DELETE("/ohlao/business-attributions", func(c *gin.Context) { ohlaoDeleteBusinessAttribution(c, d) })
	g.GET("/ohlao/business-external-costs", func(c *gin.Context) { ohlaoListBusinessExternalCosts(c, d) })
	g.POST("/ohlao/business-external-costs", func(c *gin.Context) { ohlaoCreateBusinessExternalCost(c, d) })
	g.DELETE("/ohlao/business-external-costs/:id", func(c *gin.Context) { ohlaoDeleteBusinessExternalCost(c, d) })
	g.POST("/ohlao/channel-profit-reconciliations", func(c *gin.Context) { ohlaoSaveChannelProfitReconciliation(c, d) })
	g.DELETE("/ohlao/channel-profit-reconciliations/:id", func(c *gin.Context) { ohlaoDeleteChannelProfitReconciliation(c, d) })
	g.GET("/ohlao/daily-accounting-closures", func(c *gin.Context) { ohlaoListDailyAccountingClosures(c, d) })
	g.GET("/ohlao/daily-accounting-closures.xlsx", func(c *gin.Context) { ohlaoExportDailyAccountingClosures(c, d) })
	g.GET("/ohlao/daily-accounting-closures/:id", func(c *gin.Context) { ohlaoGetDailyAccountingClosure(c, d) })
	g.POST("/ohlao/daily-accounting/upstream-stats", func(c *gin.Context) { ohlaoCollectDailyAccountingUpstreamStats(c, d) })
	g.POST("/ohlao/daily-accounting/retry", func(c *gin.Context) { ohlaoRetryDailyAccounting(c, d) })
	g.POST("/ohlao/daily-accounting-closures", func(c *gin.Context) { ohlaoCreateDailyAccountingClosure(c, d) })
	g.PUT("/ohlao/daily-accounting-closures/:id", func(c *gin.Context) { ohlaoUpdateDailyAccountingClosure(c, d) })
	g.POST("/ohlao/daily-accounting-closures/:id/raw-snapshot", func(c *gin.Context) { ohlaoSaveDailyAccountingRawSnapshot(c, d) })
	g.POST("/ohlao/daily-accounting-closures/:id/adopt-raw", func(c *gin.Context) { ohlaoAdoptDailyAccountingRawSnapshot(c, d) })
	g.PATCH("/ohlao/groups/rate", ohlaoSetGroupRate)
	g.PATCH("/ohlao/scheduler/accounts/:id/priority", ohlaoSetAccountPriority)
	g.PATCH("/ohlao/scheduler/accounts/:id/active", ohlaoSetAccountActive)
	g.POST("/ohlao/scheduler/groups/:id/check-accounts", func(c *gin.Context) { ohlaoCheckSchedulerGroupAccounts(c, d) })
	g.PATCH("/ohlao/scheduler/accounts/:id/rate-guard-exemption", func(c *gin.Context) {
		ohlaoSetAccountRateGuardExemption(c, d)
	})
	g.POST("/ohlao/scheduler/accounts/:id/pause", func(c *gin.Context) {
		ohlaoSetAccountSchedulable(c, false)
	})
	g.POST("/ohlao/scheduler/accounts/:id/resume", func(c *gin.Context) {
		ohlaoSetAccountSchedulable(c, true)
	})
	g.GET("/ohlao/security/overview", func(c *gin.Context) { ohlaoSecurityOverview(c, d) })
	g.GET("/ohlao/security/events", func(c *gin.Context) { ohlaoSecurityEvents(c, d) })
	g.POST("/ohlao/security/events/:id/ack", func(c *gin.Context) { ohlaoAckSecurityEvent(c, d) })
	g.POST("/ohlao/security/scan", func(c *gin.Context) { ohlaoScanSecurity(c, d) })
	g.GET("/ohlao/security/policy", func(c *gin.Context) { ohlaoGetSecurityPolicy(c, d) })
	g.PUT("/ohlao/security/policy", func(c *gin.Context) { ohlaoSaveSecurityPolicy(c, d) })

	// Autopilot unmanned stop-loss, profit/redundancy matrix, action inbox & digest.
	g.GET("/ohlao/autopilot/overview", func(c *gin.Context) { ohlaoGetAutopilotOverview(c, d) })
	g.PUT("/ohlao/autopilot/policy", func(c *gin.Context) { ohlaoSaveAutopilotPolicy(c, d) })
	g.PUT("/ohlao/autopilot/contracts/:group_id", func(c *gin.Context) { ohlaoSaveGroupSupplyContract(c, d) })
	g.POST("/ohlao/autopilot/run", func(c *gin.Context) { ohlaoRunAutopilot(c, d) })
	g.POST("/ohlao/autopilot/actions/:id/apply", func(c *gin.Context) { ohlaoApplyAutopilotAction(c, d) })
	g.POST("/ohlao/autopilot/actions/:id/rollback", func(c *gin.Context) { ohlaoRollbackAutopilotAction(c, d) })
	g.POST("/ohlao/autopilot/clear", func(c *gin.Context) { ohlaoClearAutopilotActions(c, d) })
	g.POST("/ohlao/autopilot/actions/:id/dismiss", func(c *gin.Context) { ohlaoDismissAutopilotAction(c, d) })
	g.POST("/ohlao/autopilot/digest/send", func(c *gin.Context) { ohlaoSendAutopilotDigest(c, d) })

	// Cross-channel unified Key Hub, standby approval & safe /v1/models sync.
	g.GET("/ohlao/key-hub/overview", func(c *gin.Context) { ohlaoGetKeyHubOverview(c, d) })
	g.POST("/ohlao/key-hub/sync", func(c *gin.Context) { ohlaoSyncKeyHub(c, d) })
	g.POST("/ohlao/key-hub/keys/:channel_id/:key_id/standby", func(c *gin.Context) { ohlaoSetKeyHubStandby(c, d) })
	g.POST("/ohlao/key-hub/sync-models", func(c *gin.Context) { ohlaoSyncKeyHubModels(c, d) })
}
