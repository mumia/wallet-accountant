//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mumia/wallet-accountant/internal/households/adapters/postgres"
	"github.com/mumia/wallet-accountant/internal/households/app"
	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/database/databasetest"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// An Invitation to a Household is stored in that Household's scope, a
// Realm-level Invitation in its Realm's scope, and only their code lookup
// rows in instance scope, naming the Realm (ADR-0030).

func newPool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()

	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	return pool
}

func TestAnInvitationToAHouseholdIsStoredInItsScopeWithItsLookupRowInInstanceScope(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	urls := databasetest.New(t)
	store := eventstore.NewStore(newPool(t, urls.App))
	invitations := app.NewInvitationAggregate(postgres.InvitationFolds{})
	realm, otherRealm := uuid.New(), uuid.New()
	household, other, issuer, id := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	code := domain.NewInvitationCode()

	databasetest.SeedHousehold(t, urls, realm, household)
	databasetest.SeedHousehold(t, urls, realm, other)
	databasetest.SeedRealm(t, urls, otherRealm)

	inHousehold := eventstore.Scope{RealmID: realm, HouseholdID: household}
	issuing := inHousehold
	issuing.ActorID = issuer

	err := store.InTx(ctx, issuing, func(ctx context.Context, tx *eventstore.Tx) error {
		_, err := invitations.Execute(ctx, tx, id, domain.IssueHouseholdInvitation{CodeHash: domain.HashCode(code), At: time.Now()})

		return err
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	loaded := func(scope eventstore.Scope) (domain.InvitationState, bool) {
		var (
			state domain.InvitationState
			found bool
		)

		err := store.InTx(ctx, scope, func(ctx context.Context, tx *eventstore.Tx) error {
			f, ok, err := invitations.Folds.Load(ctx, tx, id)
			state, found = f.State, ok

			return err
		})
		if err != nil {
			t.Fatalf("load in %+v: %v", scope, err)
		}

		return state, found
	}

	if s, ok := loaded(inHousehold); !ok || s.RealmID != realm || s.HouseholdID != household || s.IssuedBy != issuer ||
		s.Kind != domain.KindHousehold {
		t.Errorf("in its Household: %+v (found %t), want it issued by %s to %s", s, ok, issuer, household)
	}

	for name, scope := range map[string]eventstore.Scope{
		"another Household":                         {RealmID: realm, HouseholdID: other},
		"the Household's ID set with another Realm": {RealmID: otherRealm, HouseholdID: household},
		"its Realm's scope":                         {RealmID: realm},
		"instance scope":                            {},
	} {
		if _, ok := loaded(scope); ok {
			t.Errorf("%s loads the Invitation", name)
		}
	}

	lookup := func(scope eventstore.Scope) (app.InvitationCode, bool) {
		var (
			got   app.InvitationCode
			found bool
		)

		err := store.InTx(ctx, scope, func(ctx context.Context, tx *eventstore.Tx) error {
			var err error
			got, found, err = postgres.Lookups{}.InvitationByCode(ctx, tx, domain.HashCode(code))

			return err
		})
		if err != nil {
			t.Fatalf("look up in %+v: %v", scope, err)
		}

		return got, found
	}

	want := app.InvitationCode{InvitationID: id, RealmID: realm, HouseholdID: household}

	if got, ok := lookup(eventstore.Scope{}); !ok || got != want {
		t.Errorf("instance scope looks the code up as %+v (found %t), want %+v", got, ok, want)
	}

	if _, ok := lookup(inHousehold); ok {
		t.Error("the Household's scope sees the code lookup row")
	}

	databasetest.InScope(t, urls.App, uuid.Nil, uuid.Nil, func(tx pgx.Tx) {
		// Lose the lookup row, which the rebuild below brings back.
		if _, err := tx.Exec(ctx, `DELETE FROM invitation_codes WHERE invitation_id = $1`, id); err != nil {
			t.Fatal(err)
		}
	})

	if err := eventstore.Rebuild(ctx, newPool(t, urls.Reader), store, invitations.RebuildTarget()); err != nil {
		t.Fatalf("rebuild: %v", err)
	}

	if got, ok := lookup(eventstore.Scope{}); !ok || got != want {
		t.Errorf("after a rebuild, instance scope looks the code up as %+v (found %t), want %+v", got, ok, want)
	}

	if s, ok := loaded(inHousehold); !ok || s.IssuedBy != issuer {
		t.Errorf("after a rebuild, in its Household: %+v (found %t)", s, ok)
	}
}

func TestARealmsBootstrapInvitationIsStoredInItsScopeWithItsLookupRowInInstanceScope(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	urls := databasetest.New(t)
	store := eventstore.NewStore(newPool(t, urls.App))
	realms := app.NewRealms(store, app.NewRealmAggregate(postgres.RealmFolds{}), app.RealmAggregates{
		Invitations:   app.NewInvitationAggregate(postgres.InvitationFolds{}),
		Notifications: app.NewNotificationAggregate(postgres.NotificationFolds{}),
		Admissions:    app.NewAdmissionAggregate(postgres.AdmissionFolds{}),
		Households:    app.NewHouseholdAggregate(postgres.HouseholdFolds{}),
	}, postgres.Lookups{}, postgres.RealmLookups{}, postgres.HouseholdLookups{}, time.Now)
	invitations := app.NewInvitationAggregate(postgres.InvitationFolds{})

	created, err := realms.Create(ctx)
	if err != nil {
		t.Fatalf("create realm: %v", err)
	}

	otherRealm, err := realms.Create(ctx)
	if err != nil {
		t.Fatalf("create realm: %v", err)
	}

	id := app.BootstrapInvitationID(created.RealmID)

	loaded := func(scope eventstore.Scope) (domain.InvitationState, bool) {
		var (
			state domain.InvitationState
			found bool
		)

		err := store.InTx(ctx, scope, func(ctx context.Context, tx *eventstore.Tx) error {
			f, ok, err := invitations.Folds.Load(ctx, tx, id)
			state, found = f.State, ok

			return err
		})
		if err != nil {
			t.Fatalf("load in %+v: %v", scope, err)
		}

		return state, found
	}

	if s, ok := loaded(eventstore.Scope{RealmID: created.RealmID}); !ok || s.Kind != domain.KindBootstrap ||
		s.RealmID != created.RealmID || s.HouseholdID != uuid.Nil {
		t.Errorf("in its Realm: %+v (found %t), want the Realm's bootstrap Invitation", s, ok)
	}

	if _, ok := loaded(eventstore.Scope{RealmID: otherRealm.RealmID}); ok {
		t.Error("another Realm loads the Invitation")
	}

	if _, ok := loaded(eventstore.Scope{}); ok {
		t.Error("instance scope loads the Invitation")
	}

	var got app.InvitationCode

	err = store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		var err error
		got, _, err = postgres.Lookups{}.InvitationByCode(ctx, tx, domain.HashCode(created.Code))

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	if want := (app.InvitationCode{InvitationID: id, RealmID: created.RealmID}); got != want {
		t.Errorf("instance scope looks the code up as %+v, want %+v", got, want)
	}
}
