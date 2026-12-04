package periodic_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/platform/periodic"
)

// runUntil runs the tasks until stop is closed, then returns what Run
// returned.
func runUntil(t *testing.T, cfg periodic.Config, stop <-chan struct{}, tasks ...periodic.Task) error {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- periodic.Run(ctx, cfg, tasks...) }()

	<-stop
	cancel()

	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't stop with its context")

		return nil
	}
}

func TestATaskRunsAtStartThenEveryInterval(t *testing.T) {
	t.Parallel()

	var runs atomic.Int32

	stop := make(chan struct{})

	err := runUntil(t, periodic.Config{}, stop, periodic.Task{
		Name: "count", Interval: 5 * time.Millisecond,
		Run: func(context.Context) error {
			if runs.Add(1) == 3 {
				close(stop)
			}

			return nil
		},
	})
	if err != nil {
		t.Errorf("Run = %v, want nil once stopped", err)
	}

	if got := runs.Load(); got < 3 {
		t.Errorf("runs = %d, want at least 3", got)
	}
}

func TestATaskRunsAtStartWithoutWaitingForTheInterval(t *testing.T) {
	t.Parallel()

	stop := make(chan struct{})

	start := time.Now()

	_ = runUntil(t, periodic.Config{}, stop, periodic.Task{
		Name: "once", Interval: time.Hour,
		Run: func(context.Context) error {
			close(stop)

			return nil
		},
	})

	if waited := time.Since(start); waited > time.Minute {
		t.Errorf("first run after %v, want it at start", waited)
	}
}

// syncBuffer is a log destination safe for the runner's goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func TestAFailedRunIsLoggedAndTheTaskRunsAgain(t *testing.T) {
	t.Parallel()

	var (
		runs atomic.Int32
		logs syncBuffer
	)

	stop := make(chan struct{})

	_ = runUntil(t, periodic.Config{Logger: slog.New(slog.NewTextHandler(&logs, nil))}, stop, periodic.Task{
		Name: "flaky", Interval: 5 * time.Millisecond,
		Run: func(context.Context) error {
			if runs.Add(1) == 2 {
				close(stop)
			}

			return errors.New("database is down")
		},
	})

	if got := runs.Load(); got < 2 {
		t.Errorf("runs = %d, want the task to run again after failing", got)
	}

	if out := logs.String(); !strings.Contains(out, "periodic task failed") || !strings.Contains(out, "task=flaky") ||
		!strings.Contains(out, "database is down") {
		t.Errorf("logs = %q, want the failure logged with the task's name", out)
	}
}

func TestEveryTaskRunsOnItsOwnInterval(t *testing.T) {
	t.Parallel()

	var fast, slow atomic.Int32

	stop := make(chan struct{})

	_ = runUntil(t, periodic.Config{}, stop,
		periodic.Task{Name: "fast", Interval: 5 * time.Millisecond, Run: func(context.Context) error {
			if fast.Add(1) == 3 {
				close(stop)
			}

			return nil
		}},
		periodic.Task{Name: "slow", Interval: time.Hour, Run: func(context.Context) error {
			slow.Add(1)

			return nil
		}},
	)

	if got := slow.Load(); got != 1 {
		t.Errorf("slow runs = %d, want 1: at start only", got)
	}
}

func TestRunStopsAtOnceWhenItsContextIsCancelled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	done := make(chan error, 1)

	go func() {
		done <- periodic.Run(ctx, periodic.Config{}, periodic.Task{
			Name: "never", Run: func(context.Context) error { return nil },
		})
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't stop with its context")
	}
}
