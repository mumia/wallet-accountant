package wiring

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/platform/telemetry"
)

// Only a sweep with no failure moves the time of the last one, and the
// count of who never joined never falls with a failed one.
func TestWhatASweepOfUnusedIdentitiesReports(t *testing.T) {
	t.Parallel()

	reader := sdkmetric.NewManualReader()

	report, err := newUnusedIdentitiesReport(&telemetry.Telemetry{
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		MeterProvider: sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
	})
	if err != nil {
		t.Fatal(err)
	}

	// read returns the count, -1 when it isn't reported, and the time.
	read := func() (count int64, last float64) {
		t.Helper()

		var all metricdata.ResourceMetrics
		if err := reader.Collect(t.Context(), &all); err != nil {
			t.Fatal(err)
		}

		count, last = -1, -1

		for _, m := range all.ScopeMetrics[0].Metrics {
			switch data := m.Data.(type) {
			case metricdata.Gauge[int64]:
				count = data.DataPoints[0].Value
			case metricdata.Gauge[float64]:
				last = data.DataPoints[0].Value
			}
		}

		return count, last
	}
	down := errors.New("connection refused")
	kept := func(ids ...string) householdsapp.SweptIdentities {
		return householdsapp.SweptIdentities{NeverJoined: ids}
	}

	report.add(t.Context(), kept(), down)

	if count, last := read(); count != -1 || last != 0 {
		t.Errorf("after failing from the start: %d, %v, want no count and 0", count, last)
	}

	before := float64(time.Now().Add(-time.Second).Unix())

	report.add(t.Context(), kept("a", "b"), nil)

	count, succeeded := read()
	if count != 2 || succeeded < before {
		t.Errorf("after a success: %d, %v, want 2 and a time after %v", count, succeeded, before)
	}

	time.Sleep(5 * time.Millisecond) // a later time would differ

	report.add(t.Context(), kept("a"), down)

	if count, last := read(); count != 2 || last != succeeded {
		t.Errorf("after a failure: %d, %v, want 2 and %v still", count, last, succeeded)
	}

	report.add(t.Context(), kept("a", "b", "c"), down)

	if count, last := read(); count != 3 || last != succeeded {
		t.Errorf("after a failure that found more: %d, %v, want 3 and %v still", count, last, succeeded)
	}
}
