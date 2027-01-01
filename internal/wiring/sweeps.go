package wiring

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"

	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	planningapp "github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/platform/periodic"
	"github.com/mumia/wallet-accountant/internal/platform/telemetry"
)

// sweeps lists the worker's time-driven work (ADR-0029), each run at start
// and then every interval (default 1h; none when it is negative). Each
// bounded context adds its sweeps here; each is idempotent, so a run that
// fails is simply run again. unused is nil when identity provisioning is
// off, and its sweep then isn't there.
func sweeps(contexts Contexts, unused *householdsapp.UnusedIdentities, tel *telemetry.Telemetry, interval time.Duration,
) ([]periodic.Task, error) {
	if interval < 0 {
		return nil, nil
	}

	tasks := []periodic.Task{
		{
			Name:     planningapp.MissingPaymentsSweep,
			Interval: interval,
			Run: func(ctx context.Context) error {
				raised, err := contexts.MissingPayments.Sweep(ctx)
				if raised > 0 {
					tel.Logger.InfoContext(ctx, "missing payments raised", "notifications", raised)
				}

				return err //nolint:wrapcheck // already wrapped by Planning
			},
		},
	}

	if unused != nil {
		run, err := unusedIdentities(unused, tel)
		if err != nil {
			return nil, err
		}

		tasks = append(tasks, periodic.Task{Name: householdsapp.UnusedIdentitiesSweep, Interval: interval, Run: run})
	}

	return tasks, nil
}

// NeverJoinedMetric is the gauge of the identities the last
// households.unused-identities sweep kept: their owners set a password and
// never joined. An alert fires while it is above 0 (ADR-0031), so renaming
// it breaks that alert, in the env repo.
const NeverJoinedMetric = "households.identities.never_joined"

// unusedIdentities runs the sweep and reports it. The logs name the
// identities by their ID at the provider, so that the operator can find
// them there, and the metric only counts them.
func unusedIdentities(sweep *householdsapp.UnusedIdentities, tel *telemetry.Telemetry) (func(context.Context) error, error) {
	gauge, err := tel.MeterProvider.Meter("github.com/mumia/wallet-accountant/internal/wiring").
		Int64Gauge(NeverJoinedMetric, metric.WithUnit("{identity}"),
			metric.WithDescription("Identities created from an Invitation that have a credential but never joined"))
	if err != nil {
		return nil, fmt.Errorf("create metric %s: %w", NeverJoinedMetric, err)
	}

	// What the gauge says now. The runner never overlaps two runs.
	reported := 0

	return func(ctx context.Context) error {
		swept, err := sweep.Sweep(ctx)

		for _, id := range swept.Deleted {
			tel.Logger.InfoContext(ctx, "unused identity deleted", "identity_id", id)
		}

		for _, id := range swept.NeverJoined {
			tel.Logger.WarnContext(ctx, "identity has a credential but never joined", "identity_id", id)
		}

		// A sweep that failed may have missed some, and a lower count would
		// resolve the alert.
		if n := len(swept.NeverJoined); err == nil || n > reported {
			reported = n
			gauge.Record(ctx, int64(n))
		}

		return err //nolint:wrapcheck // already wrapped by Households
	}, nil
}

// SweepUnusedIdentities runs the households.unused-identities sweep once,
// as SweepMissingPayments does for its own. provisioner and issuer are the
// application's.
func SweepUnusedIdentities(ctx context.Context, pool *pgxpool.Pool, provisioner householdsapp.IdentityProvisioner,
	issuer string, now func() time.Time,
) (householdsapp.SweptIdentities, error) {
	//nolint:wrapcheck // already wrapped by Households
	return NewUnusedIdentities(pool, provisioner, issuer, now).Sweep(ctx)
}

// SweepMissingPayments runs the planning.missing-payments sweep once on
// pool, which connects as wa_app, with now as the clock, and returns how
// many Notifications it raised. It is for tests, which sweep when they
// choose instead of waiting for the worker's hour.
func SweepMissingPayments(ctx context.Context, pool *pgxpool.Pool, now func() time.Time) (int, error) {
	return NewContexts(pool, now).MissingPayments.Sweep(ctx) //nolint:wrapcheck // already wrapped by Planning
}
