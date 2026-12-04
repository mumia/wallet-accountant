package wiring

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	planningapp "github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/platform/periodic"
	"github.com/mumia/wallet-accountant/internal/platform/telemetry"
)

// sweeps lists the worker's time-driven work (ADR-0029), each run at start
// and then every interval (default 1h; none when it is negative). Each
// bounded context adds its sweeps here; each is idempotent, so a run that
// fails is simply run again.
func sweeps(contexts Contexts, tel *telemetry.Telemetry, interval time.Duration) []periodic.Task {
	if interval < 0 {
		return nil
	}

	return []periodic.Task{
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
}

// SweepMissingPayments runs the planning.missing-payments sweep once on
// pool, which connects as wa_app, with now as the clock, and returns how
// many Notifications it raised. It is for tests, which sweep when they
// choose instead of waiting for the worker's hour.
func SweepMissingPayments(ctx context.Context, pool *pgxpool.Pool, now func() time.Time) (int, error) {
	return NewContexts(pool, now).MissingPayments.Sweep(ctx) //nolint:wrapcheck // already wrapped by Planning
}
