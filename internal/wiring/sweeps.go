package wiring

import (
	"context"
	"fmt"
	"log/slog"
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

// The metrics of the households.unused-identities sweep (ADR-0031). Alerts
// in the env repo read them, so renaming one breaks its alert.
const (
	// NeverJoinedMetric is the gauge of the identities the last sweep kept:
	// their owners set a password and never joined.
	NeverJoinedMetric = "households.identities.never_joined"
	// LastSweepMetric is the gauge of when a sweep last succeeded in full,
	// in Unix seconds, or 0 if none has since the worker started.
	LastSweepMetric = "households.identities.last_successful_sweep"
)

// unusedIdentities runs the sweep and reports it.
func unusedIdentities(sweep *householdsapp.UnusedIdentities, tel *telemetry.Telemetry) (func(context.Context) error, error) {
	report, err := newUnusedIdentitiesReport(tel)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context) error {
		swept, err := sweep.Sweep(ctx)
		report.add(ctx, swept, err)

		return err //nolint:wrapcheck // already wrapped by Households
	}, nil
}

// unusedIdentitiesReport logs and measures sweeps. The logs name the
// identities by their ID at the provider, so that the operator can find
// them there, and the metrics hold no ID.
type unusedIdentitiesReport struct {
	logger      *slog.Logger
	neverJoined metric.Int64Gauge
	lastSweep   metric.Float64Gauge
	// reported is what neverJoined says now. The runner never overlaps two
	// runs.
	reported int
}

func newUnusedIdentitiesReport(tel *telemetry.Telemetry) (*unusedIdentitiesReport, error) {
	meter := tel.MeterProvider.Meter("github.com/mumia/wallet-accountant/internal/wiring")

	neverJoined, err := meter.Int64Gauge(NeverJoinedMetric, metric.WithUnit("{identity}"),
		metric.WithDescription("Identities created from an Invitation that have a credential but never joined"))
	if err != nil {
		return nil, fmt.Errorf("create metric %s: %w", NeverJoinedMetric, err)
	}

	lastSweep, err := meter.Float64Gauge(LastSweepMetric, metric.WithUnit("s"),
		metric.WithDescription("When the sweep of unused identities last succeeded, in Unix time; 0 if not since the start"))
	if err != nil {
		return nil, fmt.Errorf("create metric %s: %w", LastSweepMetric, err)
	}

	// Without it, a worker whose sweeps have all failed would report nothing.
	lastSweep.Record(context.Background(), 0)

	return &unusedIdentitiesReport{logger: tel.Logger, neverJoined: neverJoined, lastSweep: lastSweep}, nil
}

// add reports one sweep and its error.
func (r *unusedIdentitiesReport) add(ctx context.Context, swept householdsapp.SweptIdentities, err error) {
	for _, id := range swept.Deleted {
		r.logger.InfoContext(ctx, "unused identity deleted", "identity_id", id)
	}

	for _, id := range swept.NeverJoined {
		r.logger.WarnContext(ctx, "identity has a credential but never joined", "identity_id", id)
	}

	// A sweep that failed may have missed some, and a lower count would
	// resolve the alert.
	if n := len(swept.NeverJoined); err == nil || n > r.reported {
		r.reported = n
		r.neverJoined.Record(ctx, int64(n))
	}

	if err == nil {
		// The real time, whatever clock the sweep judges by: alerts compare
		// it with Prometheus's.
		r.lastSweep.Record(ctx, float64(time.Now().UnixMilli())/1000)
	}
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
