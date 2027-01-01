// Package app holds the Households application services and their ports.
package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

var (
	// ErrRegistrationRequired is returned for a verified identity that is
	// Unregistered: it is no User, or its User has no Admission to any
	// Realm (ADR-0030).
	ErrRegistrationRequired = errors.New("registration required")
	// ErrInvalidInvitation is returned for an Invitation code that is
	// unknown, expired, superseded or already redeemed. The cases are not
	// told apart, so codes can't be probed.
	ErrInvalidInvitation = errors.New("invalid invitation code")
	// ErrAlreadyRegistered is returned for registering an identity that is
	// a User admitted to a Realm. Fold stores return it when the identity
	// lookup row's unique constraint rejects a second User.
	ErrAlreadyRegistered = errors.New("identity already registered")
	// ErrRealmNameRequired is returned for redeeming a bootstrap
	// Invitation without naming its Realm. Nothing is recorded, so the code
	// stays unused.
	ErrRealmNameRequired = errors.New("redeeming a bootstrap invitation names the realm")
	// ErrAlreadyAdmitted is returned for redeeming an Invitation to a Realm
	// alone that the User is already admitted to. Nothing is recorded, so
	// the code stays unused.
	ErrAlreadyAdmitted = errors.New("already admitted to the realm")
	// ErrAlreadyOperator is returned for redeeming a Realm's recovery
	// Invitation as one of its Operators. Nothing is recorded, so the code
	// stays unused.
	ErrAlreadyOperator = errors.New("already an operator of the realm")
	// ErrInvalidRealm is returned for a Realm name the domain refuses: one
	// of only spaces.
	ErrInvalidRealm = errors.New("invalid realm")
)

// User is a registered User as the API sees it.
type User struct {
	ID uuid.UUID
	// DisplayName is empty for a User who registered before display names
	// existed and hasn't set one.
	DisplayName string
}

// Lookups finds Invitations and Users by their lookup rows. All of them are
// in instance scope.
type Lookups interface {
	// InvitationByCode returns the Invitation whose current code has hash,
	// with the Realm and Household it admits to.
	InvitationByCode(ctx context.Context, tx *eventstore.Tx, hash domain.CodeHash) (InvitationCode, bool, error)
	// InvitationByClaim returns the Invitation the OIDC identity claimed,
	// with the Realm and Household it admits to. It may have been redeemed,
	// revoked or expired since.
	InvitationByClaim(ctx context.Context, tx *eventstore.Tx, id authn.Identity) (InvitationCode, bool, error)
	// WithUnsettledClaims returns every Invitation that may have a claim
	// that was neither redeemed nor released and whose identity was not
	// deleted. It runs in instance scope.
	WithUnsettledClaims(ctx context.Context, tx *eventstore.Tx) ([]InvitationCode, error)
	// UserByIdentity returns the User the OIDC identity registered as.
	UserByIdentity(ctx context.Context, tx *eventstore.Tx, id authn.Identity) (User, bool, error)
}

// InvitationCode is what an Invitation's lookup row leads to: the Invitation, the
// Realm it admits to, and the Household, uuid.Nil for a Realm-level
// Invitation such as the bootstrap one.
type InvitationCode struct {
	InvitationID uuid.UUID
	RealmID      uuid.UUID
	HouseholdID  uuid.UUID
}

// Redeemed is what redeeming an Invitation admitted the User to: the Realm
// and, for an Invitation to a Household, the Household, which has no ID for
// any other.
type Redeemed struct {
	Realm     Realm
	Household Household
}

// UserAggregates are the aggregates the Users service decides with.
type UserAggregates struct {
	Invitations InvitationAggregate
	Users       UserAggregate
	Households  HouseholdAggregate
	Realms      RealmAggregate
	Admissions  AdmissionAggregate
	// Notifications raises the Realm Notification of a recovery.
	Notifications NotificationAggregate
}

// Users admits identities as Users by Invitation, admits Users to Realms and
// joins them to Households by Invitation, and resolves identities to Users.
type Users struct {
	store   *eventstore.Store
	aggs    UserAggregates
	lookups Lookups
	realms  RealmLookups
	now     func() time.Time
}

// NewUsers returns the Users service. now is the clock commands are
// timestamped with, which judges Invitation expiry; the store's clock
// should be the same.
func NewUsers(store *eventstore.Store, aggs UserAggregates, lookups Lookups, realms RealmLookups, now func() time.Time,
) *Users {
	return &Users{store: store, aggs: aggs, lookups: lookups, realms: realms, now: now}
}

// Me returns the User the identity belongs to. An Unregistered identity
// gets ErrRegistrationRequired.
func (u *Users) Me(ctx context.Context, id authn.Identity) (User, error) {
	var user User

	err := u.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		var err error
		user, err = u.registered(ctx, tx, id)

		return err
	})
	if err != nil {
		return User{}, fmt.Errorf("me: %w", err)
	}

	return user, nil
}

// Rename changes the display name of the User the identity belongs to. It
// runs in instance scope, on the caller's own User only.
func (u *Users) Rename(ctx context.Context, id authn.Identity, displayName string) (User, error) {
	var user User

	err := u.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		found, err := u.registered(ctx, tx, id)
		if err != nil {
			return err
		}

		tx.SetActor(found.ID)

		renamed, err := u.aggs.Users.Execute(ctx, tx, found.ID, domain.RenameUser{DisplayName: displayName})
		if err != nil {
			return err //nolint:wrapcheck // the domain's or the runtime's error
		}

		user = found
		user.DisplayName = renamed.State.DisplayName

		return nil
	})
	if err != nil {
		return User{}, fmt.Errorf("rename user: %w", err)
	}

	return user, nil
}

// Register redeems the Invitation code for an Unregistered identity with
// the display name it chose: it registers the identity as a User, or gives
// that name to the User of one removed from every Realm, then redeems the
// code as Redeem does. Everything happens in one database transaction, in
// scope order (instance, Realm, Household), and any refusal rolls it all
// back, so two concurrent redemptions of one code can't both succeed: the
// loser retries and finds the Invitation redeemed (ADR-0017, ADR-0030). An
// identity whose User is admitted to a Realm gets ErrAlreadyRegistered.
// realmName names the Realm of a bootstrap Invitation; "" is none. An empty
// code redeems the Invitation the identity claimed (ADR-0031).
func (u *Users) Register(ctx context.Context, id authn.Identity, code, displayName, realmName string,
) (Redeemed, error) {
	userID, err := uuid.NewV7()
	if err != nil {
		return Redeemed{}, fmt.Errorf("user id: %w", err)
	}

	var redeemed Redeemed

	err = u.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		existing, exists, err := u.lookups.UserByIdentity(ctx, tx, id)
		if err != nil {
			return err //nolint:wrapcheck // the adapter's error
		}

		if exists {
			if admitted, err := u.admittedAnywhere(ctx, tx, existing.ID); err != nil {
				return err
			} else if admitted {
				return ErrAlreadyRegistered
			}
		}

		found, hash, err := u.invitation(ctx, tx, id, code)
		if err != nil {
			return err
		}

		if exists {
			// Removed from every Realm: the User stays, with the name given.
			userID = existing.ID
			tx.SetActor(userID)

			if _, err := u.aggs.Users.Execute(ctx, tx, userID, domain.RenameUser{DisplayName: displayName}); err != nil {
				return err //nolint:wrapcheck // the domain's or the runtime's error
			}
		} else {
			tx.SetActor(userID)

			if _, err := u.aggs.Users.Execute(ctx, tx, userID, domain.RegisterUser{
				Issuer:       id.Issuer,
				Subject:      id.Subject,
				InvitationID: found.InvitationID,
				DisplayName:  displayName,
			}); err != nil {
				return err //nolint:wrapcheck // already wrapped by the runtime
			}
		}

		redeemed, err = u.redeem(ctx, tx, u.redemption(id, userID, hash), found, realmName)

		return err
	})
	if err != nil {
		return Redeemed{}, fmt.Errorf("register: %w", err)
	}

	return redeemed, nil
}

// Redeem redeems an Invitation code of any kind for the User the identity
// belongs to, in one database transaction: the caller and the code are
// resolved in instance scope, then the transaction is set to the code's
// Realm and, for an Invitation to a Household, to that Household (ADR-0030).
// An Unregistered identity gets ErrRegistrationRequired; any code that
// can't be redeemed gets ErrInvalidInvitation. realmName names the Realm of
// a bootstrap Invitation; "" is none. An empty code redeems the Invitation
// the identity claimed (ADR-0031).
func (u *Users) Redeem(ctx context.Context, id authn.Identity, code, realmName string) (Redeemed, error) {
	var redeemed Redeemed

	err := u.store.InTx(ctx, eventstore.Scope{}, func(ctx context.Context, tx *eventstore.Tx) error {
		user, err := u.registered(ctx, tx, id)
		if err != nil {
			return err
		}

		found, hash, err := u.invitation(ctx, tx, id, code)
		if err != nil {
			return err
		}

		tx.SetActor(user.ID)

		redeemed, err = u.redeem(ctx, tx, u.redemption(id, user.ID, hash), found, realmName)

		return err
	})
	if err != nil {
		return Redeemed{}, fmt.Errorf("redeem invitation: %w", err)
	}

	return redeemed, nil
}

// invitation finds the Invitation the code belongs to, and the code's hash,
// or, for an empty code, the Invitation the identity claimed, with no hash.
// ErrInvalidInvitation is none. The transaction must be in instance scope.
func (u *Users) invitation(ctx context.Context, tx *eventstore.Tx, id authn.Identity, code string,
) (InvitationCode, domain.CodeHash, error) {
	var (
		found InvitationCode
		hash  domain.CodeHash
		ok    bool
		err   error
	)

	if code == "" {
		found, ok, err = u.lookups.InvitationByClaim(ctx, tx, id)
	} else {
		hash = domain.HashCode(code)
		found, ok, err = u.lookups.InvitationByCode(ctx, tx, hash)
	}

	if err != nil {
		return InvitationCode{}, "", err //nolint:wrapcheck // the adapter's error
	}

	if !ok {
		return InvitationCode{}, "", ErrInvalidInvitation
	}

	return found, hash, nil
}

// redemption is the command that redeems an Invitation for the User with
// the identity; hash is empty for the one it claimed.
func (u *Users) redemption(id authn.Identity, user uuid.UUID, hash domain.CodeHash) domain.RedeemInvitation {
	return domain.RedeemInvitation{CodeHash: hash, Issuer: id.Issuer, Subject: id.Subject, UserID: user, At: u.now()}
}

// redeem redeems the Invitation for the User, the transaction's actor, in scope
// order. The transaction must be in instance scope, with the User's
// instance-level events recorded. In the code's Realm it checks that a
// Realm-level code can be redeemed before recording anything, grants the
// Admission if the User has none, names the Realm and promotes the redeemer
// for a bootstrap code, promotes the redeemer and raises OPERATOR_PROMOTED,
// with no promoter, for a recovery code, and marks the Invitation redeemed.
// A code to the Realm alone gets ErrAlreadyAdmitted from a User already
// admitted to it, and a recovery code ErrAlreadyOperator from one of the
// Realm's Operators; the transaction's rollback leaves either unused. An Invitation to
// a Household is then redeemed in that Household's scope (ADR-0025).
func (u *Users) redeem(ctx context.Context, tx *eventstore.Tx, redemption domain.RedeemInvitation, code InvitationCode,
	realmName string,
) (Redeemed, error) {
	user := redemption.UserID

	if code.RealmID == uuid.Nil {
		return Redeemed{}, ErrInvalidInvitation
	}

	if err := tx.SetRealm(ctx, code.RealmID); err != nil {
		return Redeemed{}, err //nolint:wrapcheck // already wrapped by the runtime
	}

	kind := domain.KindHousehold

	if code.HouseholdID == uuid.Nil {
		fold, found, err := u.aggs.Invitations.Folds.Load(ctx, tx, code.InvitationID)
		if err != nil {
			return Redeemed{}, err //nolint:wrapcheck // the adapter's error
		}

		if !found {
			return Redeemed{}, ErrInvalidInvitation
		}

		// Only a code that can be redeemed may tell its redeemer anything
		// else, such as that its Realm needs a name.
		if _, err := domain.Invitation.Decide(fold.State, redemption); err != nil {
			return Redeemed{}, asInvalidInvitation(err)
		}

		kind = fold.State.Kind
	}

	admitted, err := u.admit(ctx, tx, code.RealmID, user)
	if err != nil {
		return Redeemed{}, err
	}

	if kind == domain.KindRealm && !admitted {
		// The code would do nothing: leave it for someone it admits.
		return Redeemed{}, ErrAlreadyAdmitted
	}

	var redeemed Redeemed

	switch kind {
	case domain.KindBootstrap:
		if err := u.found(ctx, tx, code.RealmID, user, realmName); err != nil {
			return Redeemed{}, err
		}
	case domain.KindRecovery:
		if err := u.recover(ctx, tx, code.RealmID, user); err != nil {
			return Redeemed{}, err
		}
	case domain.KindRealm:
	case domain.KindHousehold:
		joined, err := u.join(ctx, tx, redemption, code)
		if err != nil {
			return Redeemed{}, err
		}

		redeemed.Household = joined
	default:
		return Redeemed{}, ErrInvalidInvitation
	}

	if kind != domain.KindHousehold {
		if _, err := u.aggs.Invitations.Execute(ctx, tx, code.InvitationID, redemption); err != nil {
			return Redeemed{}, asInvalidInvitation(err)
		}
	}

	realm, _, err := u.aggs.Realms.Folds.Load(ctx, tx, code.RealmID)
	if err != nil {
		return Redeemed{}, fmt.Errorf("load realm: %w", err)
	}

	redeemed.Realm = Realm{ID: code.RealmID, Name: realm.State.Name, IsOperator: realm.State.IsOperator(user)}

	return redeemed, nil
}

// admit grants the User an Admission to the Realm the transaction is set
// to, unless they have one, and reports whether it granted one.
func (u *Users) admit(ctx context.Context, tx *eventstore.Tx, realm, user uuid.UUID) (bool, error) {
	id := AdmissionID(realm, user)

	// Held until the redemption commits, so a revocation waits for it and
	// then removes the User from the Household joined too.
	if err := u.realms.LockAdmission(ctx, tx, user, LockShared); err != nil {
		return false, err //nolint:wrapcheck // the adapter's error
	}

	admission, _, err := u.aggs.Admissions.Folds.Load(ctx, tx, id)
	if err != nil {
		return false, err //nolint:wrapcheck // the adapter's error
	}

	if admission.State.Granted {
		return false, nil
	}

	if _, err := u.aggs.Admissions.Execute(ctx, tx, id, domain.GrantAdmission{UserID: user}); err != nil {
		return false, err //nolint:wrapcheck // already wrapped by the runtime
	}

	return true, nil
}

// found names the Realm the transaction is set to and makes the User, who
// redeems its bootstrap Invitation, its first Operator.
func (u *Users) found(ctx context.Context, tx *eventstore.Tx, realm, user uuid.UUID, name string) error {
	if name == "" {
		return ErrRealmNameRequired
	}

	_, err := u.aggs.Realms.Execute(ctx, tx, realm, domain.NameRealm{Name: name})
	if errors.Is(err, domain.ErrRealmNameRequired) {
		return fmt.Errorf("%w: %w", ErrInvalidRealm, err)
	}

	if err != nil {
		return err //nolint:wrapcheck // the domain's or the runtime's error
	}

	_, err = u.aggs.Realms.Execute(ctx, tx, realm, domain.PromoteOperator{UserID: user, Admitted: true})

	return err //nolint:wrapcheck // the domain's or the runtime's error
}

// recover promotes the User, who redeems the recovery Invitation of the
// Realm the transaction is set to, and tells every Operator, naming no
// promoter: the operator issued the code (ADR-0030). It never demotes
// anyone. An Operator gets ErrAlreadyOperator.
func (u *Users) recover(ctx context.Context, tx *eventstore.Tx, realm, user uuid.UUID) error {
	res, err := u.aggs.Realms.Execute(ctx, tx, realm, domain.PromoteOperator{UserID: user, Admitted: true})
	if err != nil {
		return err //nolint:wrapcheck // the domain's or the runtime's error
	}

	if len(res.Events) == 0 {
		return ErrAlreadyOperator
	}

	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("notification id: %w", err)
	}

	if _, err := u.aggs.Notifications.Execute(ctx, tx, id, domain.RaiseOperatorPromoted{MemberID: user}); err != nil {
		return fmt.Errorf("raise realm notification: %w", err)
	}

	return nil
}

// registered resolves the identity to its User, who must be admitted to a
// Realm. The transaction must be in instance scope, and is left there.
func (u *Users) registered(ctx context.Context, tx *eventstore.Tx, id authn.Identity) (User, error) {
	user, ok, err := u.lookups.UserByIdentity(ctx, tx, id)
	if err != nil {
		return User{}, err //nolint:wrapcheck // the adapter's error
	}

	if !ok {
		return User{}, ErrRegistrationRequired
	}

	admitted, err := u.admittedAnywhere(ctx, tx, user.ID)
	if err != nil {
		return User{}, err
	}

	if !admitted {
		return User{}, ErrRegistrationRequired
	}

	return user, nil
}

func (u *Users) admittedAnywhere(ctx context.Context, tx *eventstore.Tx, user uuid.UUID) (bool, error) {
	return admittedAnywhere(ctx, tx, u.realms, user)
}

// admittedAnywhere reports whether the User has an Admission to any Realm:
// it lists the Realms in instance scope, then checks each in its own scope
// (ADR-0030). The transaction must be in instance scope, and is set back to
// it.
func admittedAnywhere(ctx context.Context, tx *eventstore.Tx, lookups RealmLookups, user uuid.UUID) (bool, error) {
	realms, err := lookups.AllRealms(ctx, tx)
	if err != nil {
		return false, err //nolint:wrapcheck // the adapter's error
	}

	admitted := false

	for _, realm := range realms {
		if err := tx.SetRealm(ctx, realm); err != nil {
			return false, err //nolint:wrapcheck // already wrapped by the runtime
		}

		if admitted, err = lookups.IsAdmitted(ctx, tx, user); err != nil {
			return false, err //nolint:wrapcheck // the adapter's error
		}

		if admitted {
			break
		}
	}

	if err := tx.SetRealm(ctx, uuid.Nil); err != nil {
		return false, err //nolint:wrapcheck // already wrapped by the runtime
	}

	return admitted, nil
}

// IssueInvitation issues a new Invitation to the Realm alone, expiring at
// expiresAt, as the operator, with no issuing User, so it is never listed
// among the Realm's open Invitations. Operators issue theirs through
// Invitations.IssueToRealm; tests use this to admit several identities
// without one.
func (u *Users) IssueInvitation(ctx context.Context, realm uuid.UUID, expiresAt time.Time) (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("invitation id: %w", err)
	}

	code := domain.NewInvitationCode()

	err = u.store.InTx(ctx, eventstore.Scope{RealmID: realm}, func(ctx context.Context, tx *eventstore.Tx) error {
		_, err := u.aggs.Invitations.Execute(ctx, tx, id, domain.IssueInvitation{
			Kind:      domain.KindRealm,
			CodeHash:  domain.HashCode(code),
			ExpiresAt: expiresAt,
			IssuedBy:  domain.IssuedByOperator,
		})

		return err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return "", fmt.Errorf("issue invitation: %w", err)
	}

	return code, nil
}

func asInvalidInvitation(err error) error {
	for _, refusal := range []error{
		domain.ErrInvitationNotIssued,
		domain.ErrWrongInvitationCode,
		domain.ErrInvitationExpired,
		domain.ErrInvitationAlreadyRedeemed,
	} {
		if errors.Is(err, refusal) {
			return fmt.Errorf("%w: %w", ErrInvalidInvitation, err)
		}
	}

	return err
}
