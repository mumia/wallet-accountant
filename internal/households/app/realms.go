package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/platform/tenancy"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

var (
	// ErrRealmNotFound is returned for a Realm the caller may not know
	// exists: one that doesn't exist and one they aren't admitted to. They
	// are not told apart, so Realms can't be discovered (ADR-0030).
	ErrRealmNotFound = errors.New("realm not found")
	// ErrUnknownRealm is returned to the bootstrap run mode for a Realm ID
	// that names no Realm.
	ErrUnknownRealm = errors.New("unknown realm")
	// ErrNotAdmitted is returned for promoting a User who has no Admission
	// to the Realm: whether or not they exist, they aren't found.
	ErrNotAdmitted = errors.New("user not admitted to the realm")
	// ErrNotAnOperator is returned for demoting a User who isn't an
	// Operator of the Realm.
	ErrNotAnOperator = errors.New("user is not an operator of the realm")
	// ErrLastOperator is returned for demoting the Realm's last Operator.
	ErrLastOperator = errors.New("the realm's last operator can't be demoted")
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
	// IsOperator reports whether the User is an Operator of the Realm the
	// transaction is set to.
	IsOperator(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) (bool, error)
	// LockAdmission locks the User's Admission to the Realm the
	// transaction is set to, if they have one or had one, until the
	// transaction ends, so that changes which check it and write elsewhere
	// are serialized (consistency map: Revoke Admission). It is exclusive
	// for revoking it and promoting its User, and shared for redeeming a
	// code that leaves it as it is.
	LockAdmission(ctx context.Context, tx *eventstore.Tx, user uuid.UUID, mode LockMode) error
	// AdmittedTo returns the Realm the transaction is set to as the User
	// sees it, with when they were admitted, if they have an Admission to
	// it.
	AdmittedTo(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) (AdmittedRealm, bool, error)
	// Admissions lists every User admitted to the Realm the transaction is
	// set to, oldest Admission first, with their display names.
	Admissions(ctx context.Context, tx *eventstore.Tx) ([]Admission, error)
	// Registry lists every Realm, oldest first, with its name and creation
	// time. It runs in instance scope.
	Registry(ctx context.Context, tx *eventstore.Tx) ([]RegisteredRealm, error)
}

// LockMode is how LockAdmission locks an Admission.
type LockMode int

// The modes of LockAdmission: shared locks only conflict with exclusive
// ones.
const (
	LockShared LockMode = iota
	LockExclusive
)

// RegisteredRealm is a Realm as the realms run mode lists it, from the
// instance-scope registry.
type RegisteredRealm struct {
	ID uuid.UUID
	// Name is empty until the bootstrap Invitation is redeemed.
	Name      string
	CreatedAt time.Time
}

// Admission is a User admitted to a Realm, as its Operators see it.
type Admission struct {
	User       UserRef
	AdmittedAt time.Time
	// IsOperator is whether the User is an Operator of the Realm.
	IsOperator bool
}

// AdmittedRealm is a Realm a User is admitted to, with when they were.
type AdmittedRealm struct {
	Realm
	AdmittedAt time.Time
}

// Stream ID namespaces of the streams one per Realm, or one per Realm and
// User, so that each is reissued or found rather than duplicated.
var (
	bootstrapInvitationStreams = uuid.MustParse("019afc6e-41d2-7a3b-9c05-6e8f1d2a4b71")
	admissionStreams           = uuid.MustParse("019afc6e-41d2-7a3b-9c05-6e8f1d2a4b72")
	recoveryInvitationStreams  = uuid.MustParse("019afc6e-41d2-7a3b-9c05-6e8f1d2a4b73")
)

// BootstrapInvitationID is the ID of the Realm's bootstrap Invitation: a
// name-based UUID (v5) of the Realm's ID, so only one bootstrap code per
// Realm is ever valid (ADR-0030).
func BootstrapInvitationID(realm uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(bootstrapInvitationStreams, realm[:])
}

// RecoveryInvitationID is the ID of the Realm's recovery Invitation: a
// name-based UUID (v5) of the Realm's ID, so only one recovery code per
// Realm is ever valid (ADR-0030).
func RecoveryInvitationID(realm uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(recoveryInvitationStreams, realm[:])
}

// AdmissionID is the ID of the User's Admission to the Realm: a name-based
// UUID (v5) of both IDs, one stream per Realm and User.
func AdmissionID(realm, user uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(admissionStreams, append(realm[:], user[:]...))
}

// Realms creates Realms and issues their bootstrap Invitations, for the
// bootstrap run mode, and lists, reads and renames them for their Users,
// lists and revokes their Admissions, and promotes and demotes their
// Operators, raising Realm Notifications (ADR-0030).
type Realms struct {
	store         *eventstore.Store
	realms        RealmAggregate
	invitations   InvitationAggregate
	notifications NotificationAggregate
	admissions    AdmissionAggregate
	households    HouseholdAggregate
	users         Lookups
	lookups       RealmLookups
	memberships   HouseholdLookups
	now           func() time.Time
}

// RealmAggregates are the aggregates the Realms service changes besides
// the Realm: revoking an Admission removes its User from their Households.
type RealmAggregates struct {
	Invitations   InvitationAggregate
	Notifications NotificationAggregate
	Admissions    AdmissionAggregate
	Households    HouseholdAggregate
}

// NewRealms returns the Realms service. now is the clock bootstrap codes
// expire by.
func NewRealms(store *eventstore.Store, realms RealmAggregate, aggs RealmAggregates, users Lookups,
	lookups RealmLookups, memberships HouseholdLookups, now func() time.Time,
) *Realms {
	return &Realms{
		store: store, realms: realms, invitations: aggs.Invitations, notifications: aggs.Notifications,
		admissions: aggs.Admissions, households: aggs.Households, users: users, lookups: lookups,
		memberships: memberships, now: now,
	}
}

// raise raises a Realm Notification in tx, which is set to the Realm and
// no Household, so it is raised with the change it tells about.
func (r *Realms) raise(ctx context.Context, tx *eventstore.Tx, raise domain.NotificationCommand) error {
	id, err := sharedkernel.NewID()
	if err != nil {
		return err //nolint:wrapcheck // already wrapped by the shared kernel
	}

	if _, err := r.notifications.Execute(ctx, tx, id, raise); err != nil {
		return fmt.Errorf("raise realm notification: %w", err)
	}

	return nil
}

func (r *Realms) access() realmAccess {
	return realmAccess{store: r.store, users: r.users, realms: r.lookups}
}

// List returns the Realms the caller is admitted to, in the order they
// were admitted. A Realm with no name yet never appears. It lists the
// registry in instance scope, then reads the caller's Admission to each
// Realm in that Realm's scope. An Unregistered caller gets
// ErrRegistrationRequired.
func (r *Realms) List(ctx context.Context, id authn.Identity) ([]Realm, error) {
	var admitted []AdmittedRealm

	err := r.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		admitted = nil // a retried attempt starts afresh

		user, ok, err := r.users.UserByIdentity(ctx, tx, id)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !ok {
			return ErrRegistrationRequired
		}

		realms, err := r.lookups.AllRealms(ctx, tx)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		registered := false

		for _, realm := range realms {
			if err := tx.SetRealm(ctx, realm); err != nil {
				return err //nolint:wrapcheck // already wrapped by the runtime
			}

			got, ok, err := r.lookups.AdmittedTo(ctx, tx, user.ID)
			if err != nil {
				return err //nolint:wrapcheck // the adapter's error
			}

			registered = registered || ok
			if ok && got.Name != "" {
				admitted = append(admitted, got)
			}
		}

		if !registered {
			return ErrRegistrationRequired
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list realms: %w", err)
	}

	slices.SortStableFunc(admitted, func(a, b AdmittedRealm) int { return a.AdmittedAt.Compare(b.AdmittedAt) })

	list := make([]Realm, 0, len(admitted))
	for _, a := range admitted {
		list = append(list, a.Realm)
	}

	return list, nil
}

// Get returns the Realm the request names, which the caller must be
// admitted to: any other gets ErrRealmNotFound, or ErrRegistrationRequired
// for an Unregistered caller.
func (r *Realms) Get(ctx context.Context, id authn.Identity) (Realm, error) {
	var got AdmittedRealm

	err := r.access().inRealm(ctx, id, func(ctx context.Context, tx *eventstore.Tx, _, user uuid.UUID) error {
		var (
			ok  bool
			err error
		)

		got, ok, err = r.lookups.AdmittedTo(ctx, tx, user)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if !ok || got.Name == "" {
			return ErrRealmNotFound
		}

		return nil
	})
	if err != nil {
		return Realm{}, fmt.Errorf("get realm: %w", err)
	}

	return got.Realm, nil
}

// Rename renames the Realm the request names, with the trimmed name, as
// one of its Operators (consistency map: Rename Realm). A caller who isn't
// one gets ErrOperatorRequired, and a blank name ErrInvalidRealm.
func (r *Realms) Rename(ctx context.Context, id authn.Identity, name string) (Realm, error) {
	var renamed Realm

	err := r.access().asOperator(ctx, id, func(ctx context.Context, tx *eventstore.Tx, realm, _ uuid.UUID) error {
		res, err := r.realms.Execute(ctx, tx, realm, domain.RenameRealm{Name: name})
		if errors.Is(err, domain.ErrRealmNameRequired) {
			return fmt.Errorf("%w: %w", ErrInvalidRealm, err)
		}

		if err != nil {
			return err //nolint:wrapcheck // the domain's or the runtime's error
		}

		renamed = Realm{ID: realm, Name: res.State.Name, IsOperator: true}

		return nil
	})
	if err != nil {
		return Realm{}, fmt.Errorf("rename realm: %w", err)
	}

	return renamed, nil
}

// Admissions lists everyone admitted to the Realm the request names,
// oldest first, for one of its Operators. A caller who isn't one gets
// ErrOperatorRequired.
func (r *Realms) Admissions(ctx context.Context, id authn.Identity) ([]Admission, error) {
	var list []Admission

	err := r.access().asOperator(ctx, id, func(ctx context.Context, tx *eventstore.Tx, _, _ uuid.UUID) error {
		var err error
		list, err = r.lookups.Admissions(ctx, tx)

		return err //nolint:wrapcheck // the adapter's error
	})
	if err != nil {
		return nil, fmt.Errorf("list admissions: %w", err)
	}

	return list, nil
}

// Promote makes the User an Operator of the Realm the request names, as
// one of its Operators (consistency map: Promote Operator). A User with
// no Admission to it gets ErrNotAdmitted; promoting an Operator again
// records nothing.
func (r *Realms) Promote(ctx context.Context, id authn.Identity, user uuid.UUID) error {
	err := r.access().asOperator(ctx, id, func(ctx context.Context, tx *eventstore.Tx, realm, operator uuid.UUID) error {
		// Serialized with a revocation, which checks the Realm's Operators.
		if err := r.lookups.LockAdmission(ctx, tx, user, LockExclusive); err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		admitted, err := r.lookups.IsAdmitted(ctx, tx, user)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		res, err := r.realms.Execute(ctx, tx, realm, domain.PromoteOperator{UserID: user, Admitted: admitted})

		switch {
		case errors.Is(err, domain.ErrNotAdmitted):
			return ErrNotAdmitted
		case err != nil:
			return err //nolint:wrapcheck // the runtime's error
		case len(res.Events) == 0:
			return nil
		}

		return r.raise(ctx, tx, domain.RaiseOperatorPromoted{MemberID: user, PromotedBy: operator})
	})
	if err != nil {
		return fmt.Errorf("promote %s: %w", user, err)
	}

	return nil
}

// Demote makes an Operator of the Realm the request names an admitted
// User only, as one of its Operators, who may be that Operator
// (consistency map: Demote Operator). A User who isn't one gets
// ErrNotAnOperator, and the last one ErrLastOperator.
func (r *Realms) Demote(ctx context.Context, id authn.Identity, user uuid.UUID) error {
	err := r.access().asOperator(ctx, id, func(ctx context.Context, tx *eventstore.Tx, realm, operator uuid.UUID) error {
		_, err := r.realms.Execute(ctx, tx, realm, domain.DemoteOperator{UserID: user})

		switch {
		case errors.Is(err, domain.ErrNotAnOperator):
			return ErrNotAnOperator
		case errors.Is(err, domain.ErrLastOperator):
			return ErrLastOperator
		case err != nil:
			return err //nolint:wrapcheck // the runtime's error
		}

		return r.raise(ctx, tx, domain.RaiseOperatorDemoted{MemberID: user, DemotedBy: operator})
	})
	if err != nil {
		return fmt.Errorf("demote %s: %w", user, err)
	}

	return nil
}

// BootstrapCode is a Realm's bootstrap or recovery Invitation code as the
// bootstrap run mode prints it, once.
type BootstrapCode struct {
	RealmID   uuid.UUID
	Code      string
	ExpiresAt time.Time
	// Recovery is whether the code is the Realm's recovery code, issued
	// because the Realm already has an Operator.
	Recovery bool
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
	return r.issue(ctx, realm, true)
}

// Reissue issues the Realm's code again, as the operator: its bootstrap
// Invitation with a new code while it is unredeemed, or, once the Realm has
// an Operator, its recovery Invitation, issued or reissued with a new code,
// so only the newest works (ADR-0030). A Realm that doesn't exist gets
// ErrUnknownRealm.
func (r *Realms) Reissue(ctx context.Context, realm uuid.UUID) (BootstrapCode, error) {
	return r.issue(ctx, realm, false)
}

func (r *Realms) issue(ctx context.Context, realm uuid.UUID, create bool) (BootstrapCode, error) {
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

		bootstrap := domain.IssueInvitation{
			Kind:      domain.KindBootstrap,
			CodeHash:  domain.HashCode(code),
			ExpiresAt: issued.ExpiresAt,
			IssuedBy:  domain.IssuedByOperator,
		}

		_, err := r.invitations.Execute(ctx, tx, BootstrapInvitationID(realm), bootstrap)
		if !errors.Is(err, domain.ErrInvitationAlreadyRedeemed) {
			return err //nolint:wrapcheck // wrapped below
		}

		// The Realm has an Operator: recover it instead.
		issued.Recovery = true
		recovery := bootstrap
		recovery.Kind = domain.KindRecovery

		_, err = r.invitations.Execute(ctx, tx, RecoveryInvitationID(realm), recovery)

		return err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return BootstrapCode{}, fmt.Errorf("bootstrap realm %s: %w", realm, err)
	}

	return issued, nil
}

// Registry lists every Realm, oldest first, with its name, empty until it
// is founded, and its creation time, for the realms run mode. It only
// reads, in instance scope.
func (r *Realms) Registry(ctx context.Context) ([]RegisteredRealm, error) {
	var list []RegisteredRealm

	err := r.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		var err error
		list, err = r.lookups.Registry(ctx, tx)

		return err //nolint:wrapcheck // the adapter's error
	})
	if err != nil {
		return nil, fmt.Errorf("list realm registry: %w", err)
	}

	return list, nil
}

// realmFrom returns the Realm the request of ctx names in its path.
func realmFrom(ctx context.Context) (uuid.UUID, error) {
	realm, ok := tenancy.RealmFrom(ctx)
	if !ok {
		return uuid.Nil, ErrRealmNotFound
	}

	return realm, nil
}
