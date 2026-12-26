package api

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/sub2api"
)

// BackgroundRunner exposes a cohesive lifecycle facade for appserver,
// scheduler, and background job runners without scattering 17+ package-level
// callbacks and late-bound nil closures across startup wiring.
type BackgroundRunner struct {
	deps       *Deps
	configPath string
}

// NewBackgroundRunner binds background operational jobs to an already-built
// Deps container and resolved config file path.
func NewBackgroundRunner(d *Deps, configPath string) *BackgroundRunner {
	return &BackgroundRunner{
		deps:       d,
		configPath: strings.TrimSpace(configPath),
	}
}

func (b *BackgroundRunner) ConfigureModelPlazaAutoSync(cronExpr string) {
	ConfigureModelPlazaAutoSync(strings.TrimSpace(cronExpr) != "", cronExpr)
}

func (b *BackgroundRunner) NewSub2APIWriter() sub2api.Writer {
	return NewSub2APIWriter()
}

func (b *BackgroundRunner) ProbeSub2APIAccount(ctx context.Context, accountID int64) (bool, string) {
	subDB, err := OpenSub2Database(ctx)
	if err != nil {
		return false, ""
	}
	return ProbeSub2APIAccountByID(ctx, subDB, b.configPath, accountID)
}

func (b *BackgroundRunner) RunRateMarginGuard(ctx context.Context) error {
	return RunOHLaoRateMarginGuard(ctx, b.deps)
}

func (b *BackgroundRunner) SyncAdaptiveAccountCostLedger(ctx context.Context) error {
	return SyncOHLaoAdaptiveAccountCostLedger(ctx, b.deps)
}

func (b *BackgroundRunner) RunDailyAccountingFreeze(ctx context.Context, date time.Time, collectionErr error) error {
	return RunOHLaoDailyAccountingFreeze(ctx, b.deps, date, collectionErr)
}

func (b *BackgroundRunner) RunSecurityGuard(ctx context.Context) error {
	return RunScheduledSecurityGuard(ctx, b.deps)
}

func (b *BackgroundRunner) RunAutopilotAndGroupSync(ctx context.Context) error {
	_ = ForEachChannelInstance(ctx, b.deps, func(ctx context.Context) error {
		_, err := SyncOHLaoUpstreamKeyHub(ctx, b.deps)
		return err
	})
	_, err := RunOHLaoAutopilotCycle(ctx, b.deps, "cron")
	RunScheduledUpstreamGroupSync(ctx, b.deps)
	return err
}

func (b *BackgroundRunner) RunOwnedSiteProbes(ctx context.Context) error {
	return RunScheduledOwnedSiteProbes(ctx, b.deps)
}

func (b *BackgroundRunner) RunModelPlazaSync(ctx context.Context, log *slog.Logger) error {
	return ForEachChannelInstance(ctx, b.deps, func(ctx context.Context) error {
		result, err := RunOHLaoModelPlazaSync(ctx, b.deps, nil)
		if result != nil && log != nil {
			log.Info("model plaza auto sync finished", "ok", result.OK, "failed", result.Failed, "saved", result.Saved, "elapsed", result.Elapsed)
		}
		return err
	})
}

func (b *BackgroundRunner) RunAutopilotDigest(ctx context.Context, kind string) error {
	_, err := RunOHLaoAutopilotDigest(ctx, b.deps, kind, true)
	return err
}

func (b *BackgroundRunner) RunAIAdvisorTick(ctx context.Context) error {
	return RunScheduledAIAdvisorTick(ctx, b.deps)
}

func (b *BackgroundRunner) RegisterRuntimeHotStateJob(runner interface {
	RegisterPeriodic(name string, initialDelay, interval time.Duration, fn func(context.Context) error)
}, log *slog.Logger) {
	RegisterRuntimeHotStateJob(runner, log)
}

func (b *BackgroundRunner) AssignLegacyChannels() error {
	return AssignLegacyChannels(b.deps)
}

func (b *BackgroundRunner) RateImpactEnricher() notify.RateImpactEnricher {
	return BuildOHLaoRateImpactEnricher(b.deps)
}

func (b *BackgroundRunner) CloseExternalDatabases() {
	CloseExternalDatabases()
}
