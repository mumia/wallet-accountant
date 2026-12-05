package app_test

import (
	"encoding/json"
	"testing"

	"github.com/mumia/wallet-accountant/internal/ledger/app"
	"github.com/mumia/wallet-accountant/internal/ledger/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// A Match removed before MatchRemoved had a reason was removed by reversing
// one of its legs, the only way there was, so it reads as reversed.
func TestAStoredMatchRemovedWithoutAReasonDecodesAsReversed(t *testing.T) {
	t.Parallel()
	codec := app.NewMatchAggregate(nil).Codec

	for data, want := range map[string]domain.MatchRemoval{
		`{}`:                    domain.MatchRemovalReversed,
		`{"reason":"reversed"}`: domain.MatchRemovalReversed,
		`{"reason":"user"}`:     domain.MatchRemovalUser,
	} {
		e, err := codec.Decode(eventstore.CloudEvent{Type: app.MatchRemovedType, Data: json.RawMessage(data)})
		if err != nil {
			t.Fatalf("decode %s: %v", data, err)
		}

		if got := e.Event; got != domain.MatchEvent(domain.MatchRemoved{Reason: want}) {
			t.Errorf("decode %s = %+v, want reason %q", data, got, want)
		}
	}
}

func TestMatchRemovedEncodesItsReason(t *testing.T) {
	t.Parallel()
	codec := app.NewMatchAggregate(nil).Codec

	ce, err := codec.Encode(eventstore.CloudEvent{}, domain.MatchRemoved{Reason: domain.MatchRemovalUser})
	if err != nil {
		t.Fatal(err)
	}

	if string(ce.Data) != `{"reason":"user"}` {
		t.Errorf("data = %s, want the reason", ce.Data)
	}
}
