package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

// Kind is what an Invitation admits to, and what redeeming it makes its
// User (ADR-0030).
type Kind string

// The kinds of Invitation.
const (
	// KindBootstrap admits to a new Realm and makes the first Operator, who
	// names the Realm.
	KindBootstrap Kind = "bootstrap"
	// KindRecovery admits to the Realm if needed and promotes to Operator.
	KindRecovery Kind = "recovery"
	// KindRealm admits to the Realm only.
	KindRealm Kind = "realm"
	// KindHousehold admits to the Realm and makes the redeemer a member of
	// the Household (ADR-0025).
	KindHousehold Kind = "household"
)

// IssuedByOperator records that an operator run mode issued an Invitation,
// since there is no User to name as its actor (ADR-0017).
const IssuedByOperator = "operator"

// CodeLifetime is how long an Invitation code is valid after it is issued.
const CodeLifetime = 24 * time.Hour

var (
	// ErrInvitationAlreadyRedeemed is returned for issuing or redeeming an
	// Invitation that was already redeemed.
	ErrInvitationAlreadyRedeemed = errors.New("invitation already redeemed")
	// ErrInvitationNotIssued is returned for redeeming an Invitation that was
	// never issued.
	ErrInvitationNotIssued = errors.New("invitation not issued")
	// ErrWrongInvitationCode is returned for redeeming with a code that is
	// not the Invitation's current one, for example one a reissue replaced.
	ErrWrongInvitationCode = errors.New("wrong invitation code")
	// ErrInvitationExpired is returned for redeeming at or after the code's
	// expiry.
	ErrInvitationExpired = errors.New("invitation expired")
	// ErrInvitationAlreadyIssued is returned for issuing an Invitation to a
	// Household on a stream that already has one: each issue is a new
	// stream, never a reissue.
	ErrInvitationAlreadyIssued = errors.New("invitation already issued")
	// ErrInvitationRevoked is returned for revoking an Invitation that was
	// already revoked. Redeeming a revoked one gets ErrWrongInvitationCode,
	// so a revoked code can't be told from a wrong one.
	ErrInvitationRevoked = errors.New("invitation revoked")
)

// CodeHash is the SHA-256 hash of an Invitation code, hex-encoded. Only the
// hash is stored: 256 random bits need no slower hash.
type CodeHash string

// NewInvitationCode returns a new Invitation code of 256 random bits.
func NewInvitationCode() string {
	var b [32]byte

	_, _ = rand.Read(b[:]) // crypto/rand never fails

	return base64.RawURLEncoding.EncodeToString(b[:])
}

// HashCode returns the hash of an Invitation code.
func HashCode(code string) CodeHash {
	sum := sha256.Sum256([]byte(code))

	return CodeHash(hex.EncodeToString(sum[:]))
}

// InvitationState is an Invitation's fold.
type InvitationState struct {
	Issued     bool
	Kind       Kind
	CodeHash   CodeHash
	ExpiresAt  time.Time
	RedeemedBy sharedkernel.ID
	RedeemedAt time.Time
	RevokedAt  time.Time

	// RealmID is the Realm the Invitation admits to, from its issue's
	// envelope.
	RealmID sharedkernel.ID
	// HouseholdID is the Household an Invitation to a Household admits to,
	// from its issue's envelope; sharedkernel.NilID for a Realm-level
	// Invitation such as the bootstrap one.
	HouseholdID sharedkernel.ID
	// IssuedBy and IssuedAt are the User who issued the Invitation, and
	// when, from its issue's envelope: the Member who issued an Invitation
	// to a Household, or the Operator who issued one to the Realm alone.
	// They are kept only for those two kinds.
	IssuedBy sharedkernel.ID
	IssuedAt time.Time
}

// Redeemed reports whether the Invitation was redeemed.
func (s InvitationState) Redeemed() bool { return s.RedeemedBy != sharedkernel.NilID }

// Revoked reports whether the Invitation was revoked.
func (s InvitationState) Revoked() bool { return !s.RevokedAt.IsZero() }

type (
	// InvitationCommand is a command to an Invitation.
	InvitationCommand interface{ isInvitationCommand() }

	// IssueInvitation issues a Realm-level Invitation to the Realm of the
	// command's transaction, or reissues it with a new code and expiry while
	// it is unredeemed. A recovery Invitation is reissued even once
	// redeemed.
	IssueInvitation struct {
		Kind      Kind
		CodeHash  CodeHash
		ExpiresAt time.Time
		IssuedBy  string
	}
)

// IssueHouseholdInvitation issues an Invitation to the Household of the
// command's transaction, as the member who is its actor. Its kind is
// household and its code expires CodeLifetime after At, the command's
// timestamp.
type IssueHouseholdInvitation struct {
	CodeHash CodeHash
	At       time.Time
}

// IssueRealmInvitation issues an Invitation to the Realm alone, of the
// command's transaction, as the Operator who is its actor (ADR-0030). Its
// kind is realm and its code expires CodeLifetime after At, the command's
// timestamp. Like an Invitation to a Household, each issue is a new
// stream, never a reissue.
type IssueRealmInvitation struct {
	CodeHash CodeHash
	At       time.Time
}

// RedeemInvitation redeems the Invitation for a new User. At is the
// command's timestamp, which judges expiry, so no expiry event is needed.
type RedeemInvitation struct {
	CodeHash CodeHash
	UserID   sharedkernel.ID
	At       time.Time
}

// RevokeInvitation revokes the Invitation while it is unredeemed, whichever
// member issued it. It judges no expiry: revoking an expired code does no
// harm.
type RevokeInvitation struct{}

func (IssueInvitation) isInvitationCommand()          {}
func (IssueHouseholdInvitation) isInvitationCommand() {}
func (IssueRealmInvitation) isInvitationCommand()     {}
func (RedeemInvitation) isInvitationCommand()         {}
func (RevokeInvitation) isInvitationCommand()         {}

type (
	// InvitationEvent is an Invitation's event.
	InvitationEvent interface{ isInvitationEvent() }

	// InvitationIssued is recorded when an Invitation is first issued.
	InvitationIssued struct {
		Kind      Kind      `json:"kind"`
		CodeHash  CodeHash  `json:"codehash"`
		ExpiresAt time.Time `json:"expiresat"`
		IssuedBy  string    `json:"issuedby,omitempty"`
	}

	// InvitationReissued is recorded when an unredeemed Invitation is issued
	// again: the new code replaces the old one, which no longer works.
	InvitationReissued struct {
		CodeHash  CodeHash  `json:"codehash"`
		ExpiresAt time.Time `json:"expiresat"`
		IssuedBy  string    `json:"issuedby,omitempty"`
	}

	// InvitationRedeemed is recorded when a User redeems the Invitation.
	InvitationRedeemed struct {
		UserID sharedkernel.ID `json:"userid"`
	}

	// InvitationRevoked is recorded when a member revokes the Invitation.
	// The member is the envelope's actor and the time its time.
	InvitationRevoked struct{}
)

func (InvitationIssued) isInvitationEvent()   {}
func (InvitationReissued) isInvitationEvent() {}
func (InvitationRedeemed) isInvitationEvent() {}
func (InvitationRevoked) isInvitationEvent()  {}

// Invitation is the Invitation Decider: the bootstrap Invitation of a Realm
// in that Realm's scope (ADR-0030), and Invitations to a Household in that
// Household's scope.
var Invitation = decider.Decider[InvitationState, InvitationCommand, InvitationEvent]{
	Decide: decideInvitation,
	Evolve: evolveInvitation,
}

func decideInvitation(s InvitationState, c InvitationCommand) ([]InvitationEvent, error) {
	switch c := c.(type) {
	case IssueInvitation:
		// A Realm's recovery Invitation is one stream that is issued again
		// whenever the Realm needs recovering, even after it was redeemed
		// (ADR-0030). A bootstrap one is redeemed once and for all.
		if s.Redeemed() && s.Kind != KindRecovery {
			return nil, ErrInvitationAlreadyRedeemed
		}

		if s.Issued {
			return []InvitationEvent{InvitationReissued{CodeHash: c.CodeHash, ExpiresAt: c.ExpiresAt, IssuedBy: c.IssuedBy}}, nil
		}

		return []InvitationEvent{InvitationIssued(c)}, nil
	case IssueHouseholdInvitation:
		if s.Issued {
			return nil, ErrInvitationAlreadyIssued
		}

		return []InvitationEvent{InvitationIssued{Kind: KindHousehold, CodeHash: c.CodeHash, ExpiresAt: c.At.Add(CodeLifetime)}}, nil
	case IssueRealmInvitation:
		if s.Issued {
			return nil, ErrInvitationAlreadyIssued
		}

		return []InvitationEvent{InvitationIssued{Kind: KindRealm, CodeHash: c.CodeHash, ExpiresAt: c.At.Add(CodeLifetime)}}, nil
	case RedeemInvitation:
		switch {
		case !s.Issued:
			return nil, ErrInvitationNotIssued
		case subtle.ConstantTimeCompare([]byte(s.CodeHash), []byte(c.CodeHash)) != 1:
			return nil, ErrWrongInvitationCode
		case s.Revoked():
			return nil, ErrWrongInvitationCode
		case s.Redeemed():
			return nil, ErrInvitationAlreadyRedeemed
		case !c.At.Before(s.ExpiresAt):
			return nil, ErrInvitationExpired
		}

		return []InvitationEvent{InvitationRedeemed{UserID: c.UserID}}, nil
	case RevokeInvitation:
		switch {
		case !s.Issued:
			return nil, ErrInvitationNotIssued
		case s.Redeemed():
			return nil, ErrInvitationAlreadyRedeemed
		case s.Revoked():
			return nil, ErrInvitationRevoked
		}

		return []InvitationEvent{InvitationRevoked{}}, nil
	default:
		return nil, nil
	}
}

func evolveInvitation(s InvitationState, e decider.Envelope[InvitationEvent]) InvitationState {
	switch ev := e.Event.(type) {
	case InvitationIssued:
		s.Issued, s.Kind, s.CodeHash, s.ExpiresAt = true, ev.Kind, ev.CodeHash, ev.ExpiresAt
		s.RealmID = e.RealmID

		s.HouseholdID = e.HouseholdID

		// A User issued it: a Member, or an Operator to the Realm alone,
		// not the operator run mode.
		if ev.IssuedBy != IssuedByOperator && (ev.Kind == KindHousehold || ev.Kind == KindRealm) {
			s.IssuedBy, s.IssuedAt = e.ActorID, e.Time
		}
	case InvitationReissued:
		// A reissued recovery Invitation is unredeemed again, with its new
		// code.
		s.CodeHash, s.ExpiresAt = ev.CodeHash, ev.ExpiresAt
		s.RedeemedBy, s.RedeemedAt = sharedkernel.NilID, time.Time{}
	case InvitationRedeemed:
		s.RedeemedBy, s.RedeemedAt = ev.UserID, e.Time
	case InvitationRevoked:
		s.RevokedAt = e.Time
	}

	return s
}
