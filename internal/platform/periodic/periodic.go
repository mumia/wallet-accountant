// Package periodic runs time-driven work in the worker (ADR-0029): a task
// runs when the worker starts and then once every interval, until the
// worker stops. A run that fails is logged and the task runs again at the
// next tick, so a task must be idempotent.
package periodic

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// DefaultInterval is how often a task runs when its Interval is zero.
const DefaultInterval = time.Hour

// Task is time-driven work.
type Task struct {
	// Name names the task in logs and traces.
	Name string
	// Interval is how long to wait from the start of one run to the next
	// (default DefaultInterval). A run that takes longer delays the next
	// one rather than overlapping it.
	Interval time.Duration
	// Run does the work once. Its error is logged.
	Run func(ctx context.Context) error
}

// Config configures the runner.
type Config struct {
	// Logger defaults to slog.Default().
	Logger *slog.Logger
	// TracerProvider defaults to a no-op provider.
	TracerProvider trace.TracerProvider
}

// Run runs the tasks, each at start and then every interval, until ctx is
// cancelled. It returns nil once every task has stopped.
func Run(ctx context.Context, cfg Config, tasks ...Task) error {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	if cfg.TracerProvider == nil {
		cfg.TracerProvider = noop.NewTracerProvider()
	}

	tracer := cfg.TracerProvider.Tracer("github.com/mumia/wallet-accountant/internal/platform/periodic")

	done := make(chan struct{}, len(tasks))

	for _, task := range tasks {
		go func() {
			defer func() { done <- struct{}{} }()

			loop(ctx, task, tracer, cfg.Logger)
		}()
	}

	for range tasks {
		<-done
	}

	return nil
}

func loop(ctx context.Context, task Task, tracer trace.Tracer, logger *slog.Logger) {
	interval := task.Interval
	if interval <= 0 {
		interval = DefaultInterval
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		once(ctx, task, tracer, logger)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// once runs the task once in its own span. A run stopped because the worker
// is stopping isn't a failure.
func once(ctx context.Context, task Task, tracer trace.Tracer, logger *slog.Logger) {
	if ctx.Err() != nil {
		return
	}

	ctx, span := tracer.Start(ctx, "run "+task.Name, trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(attribute.String("periodic.task", task.Name)))
	defer span.End()

	err := task.Run(ctx)

	switch {
	case err == nil:
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
	default:
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		logger.ErrorContext(ctx, "periodic task failed", "task", task.Name, "error", err.Error())
	}
}
