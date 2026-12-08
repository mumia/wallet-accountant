package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/platform/tenancy"
)

var (
	// ErrRealmNotFound is returned for a Realm the caller may not know
	// exists: one that doesn't exist and one they aren't admitted to. They
	// are not told apart, so Realms can't be discovered (ADR-0030).
	ErrRealmNotFound = errors.New("realm not found")
	// ErrUnknownRealm is returned to the bootstrap run mode for a Realm ID
	// that names no Realm.
	ErrUnknownRealm = errors.New("unknown realm")
	// ErrBootstrapRefused is returned for reissuing a Realm's bootstrap
	// Invitation once it was redeemed: the Realm has its first Operator.
	ErrBootstrapRefused = errors.New("the bootstrap Invitation was already redeemed: the Realm has an Operator")
)

// Realm is a Realm as the API sees it.
type Realm struct {
	ID   uuid.UUID
	Name string
	// IsOperator is whether the caller is an Operator of the Realm.
	IsOperator bool
}

// RealmLookups reads the Realm registry and Admissions.
type RealmLookups interface {
	// AllRealms returns every Realm, oldest first. It runs in instance
	// scope.
	AllRealms(ctx context.Context, tx *eventstore.Tx) ([]uuid.UUID, error)
	// IsAdmitted reports whether the User has an Admission to the Realm the
	// transaction is set to.
	IsAdmitted(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) (bool, error)
}

// Stream ID namespaces of the streams one per Realm, or one per Realm and
// User, so that each is reissued or found rather than duplicated.
var (
	bootstrapInvitationStreams = uuid.MustParse("019afc6e-41d2-7a3b-9c05-6e8f1d2a4b71")
	admissionStreams           = uuid.MustParse("019afc6e-41d2-7a3b-9c05-6e8f1d2a4b72")
)

// BootstrapInvitationID is the ID of the Realm's bootstrap Invitation: a
// name-based UUID (v5) of the Realm's ID, so only one bootstrap code per
// Realm is ever valid (ADR-0030).
func BootstrapInvitationID(realm uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(bootstrapInvitationStreams, realm[:])
}

// AdmissionID is the ID of the User's Admission to the Realm: a name-based
// UUID (v5) of both IDs, one stream per Realm and User.
func AdmissionID(realm, user uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(admissionStreams, append(realm[:], user[:]...))
}

// Realms creates Realms and issues their bootstrap Invitations, for the
// bootstrap run mode (ADR-0030).
type Realms struct {
	store       *eventstore.Store
	realms      RealmAggregate
	invitations InvitationAggregate
	now         func() time.Time
}

// NewRealms returns the Realms service. now is the clock bootstrap codes
// expire by.
func NewRealms(store *eventstore.Store, realms RealmAggregate, invitations InvitationAggregate, now func() time.Time) *Realms {
	return &Realms{store: store, realms: realms, invitations: invitations, now: now}
}

// BootstrapCode is a Realm's bootstrap Invitation code as the bootstrap run
// mode prints it, once.
type BootstrapCode struct {
	RealmID   uuid.UUID
	Code      string
	ExpiresAt time.Time
}

// Create creates a Realm with no name, and issues its bootstrap
// Invitation, as the operator: the Realm's events have no actor.
func (r *Realms) Create(ctx context.Context) (BootstrapCode, error) {
	realm, err := uuid.NewV7()
	if err != nil {
		return BootstrapCode{}, fmt.Errorf("realm id: %w", err)
	}

	return r.CreateWithID(ctx, realm)
}

// CreateWithID is Create for a Realm whose ID the caller chose, as the test
// harness does to name its Realm in paths.
func (r *Realms) CreateWithID(ctx context.Context, realm uuid.UUID) (BootstrapCode, error) {
	return r.issueBootstrap(ctx, realm, true)
}

// ReissueBootstrap reissues the Realm's bootstrap Invitation with a new
// code while it is unredeemed. A Realm that doesn't exist gets
// ErrUnknownRealm, and one whose code was redeemed ErrBootstrapRefused.
func (r *Realms) ReissueBootstrap(ctx context.Context, realm uuid.UUID) (BootstrapCode, error) {
	return r.issueBootstrap(ctx, realm, false)
}

func (r *Realms) issueBootstrap(ctx context.Context, realm uuid.UUID, create bool) (BootstrapCode, error) {
	code := domain.NewInvitationCode()
	issued := BootstrapCode{RealmID: realm, Code: code, ExpiresAt: r.now().Add(domain.CodeLifetime)}

	err := r.store.InTx(ctx, eventstore.Scope{RealmID: realm}, func(ctx context.Context, tx *eventstore.Tx) error {
		if create {
			if _, err := r.realms.Execute(ctx, tx, realm, domain.CreateRealm{}); err != nil {
				return err //nolint:wrapcheck // wrapped below
			}
		} else if _, found, err := r.realms.Folds.Load(ctx, tx, realm); err != nil {
			return err //nolint:wrapcheck // the adapter's error
		} else if !found {
			return ErrUnknownRealm
		}

		_, err := r.invitations.Execute(ctx, tx, BootstrapInvitationID(realm), domain.IssueInvitation{
			Kind:      domain.KindBootstrap,
			CodeHash:  domain.HashCode(code),
			ExpiresAt: issued.ExpiresAt,
			IssuedBy:  domain.IssuedByOperator,
		})
		if errors.Is(err, domain.ErrInvitationAlreadyRedeemed) {
			return ErrBootstrapRefused
		}

		return err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return BootstrapCode{}, fmt.Errorf("bootstrap realm %s: %w", realm, err)
	}

	return issued, nil
}

// realmFrom returns the Realm the request of ctx names in its path.
func realmFrom(ctx context.Context) (uuid.UUID, error) {
	realm, ok := tenancy.RealmFrom(ctx)
	if !ok {
		return uuid.Nil, ErrRealmNotFound
	}

	return realm, nil
}
