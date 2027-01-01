package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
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
	// ErrInvitationAlreadyClaimed is returned for claiming an Invitation
	// that an identity already claimed.
	ErrInvitationAlreadyClaimed = errors.New("invitation already claimed")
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

	// ClaimedIssuer and ClaimedSubject are the OIDC identity the Invitation
	// is claimed for (ADR-0031), or empty: only that identity can redeem it.
	// ClaimedAt is when it was claimed.
	ClaimedIssuer  string
	ClaimedSubject string
	ClaimedAt      time.Time

	// SupersededClaims are the claims a reissue ended, oldest first, until
	// their identities are deleted. Nothing can be redeemed with them: they
	// are kept so that the identities can be found (ADR-0031).
	SupersededClaims []Claim
}

// Claim is an identity an Invitation is or was claimed for, and when.
type Claim struct {
	Issuer  string    `json:"issuer"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
}

func (c Claim) of(issuer, subject string) bool { return c.Issuer == issuer && c.Subject == subject }

// Claimed reports whether the Invitation is claimed for an identity.
func (s InvitationState) Claimed() bool { return s.ClaimedSubject != "" }

// claimedBy reports whether the Invitation is claimed for this identity.
func (s InvitationState) claimedBy(issuer, subject string) bool {
	return s.Claimed() && s.ClaimedIssuer == issuer && s.ClaimedSubject == subject
}

// UnsettledClaims returns the claims that were neither redeemed nor
// released and whose identity was not deleted, oldest first.
func (s InvitationState) UnsettledClaims() []Claim {
	claims := slices.Clone(s.SupersededClaims)
	if s.Claimed() && !s.Redeemed() {
		claims = append(claims, Claim{Issuer: s.ClaimedIssuer, Subject: s.ClaimedSubject, At: s.ClaimedAt})
	}

	return claims
}

// EndedClaims returns the unsettled claims that nobody can redeem the
// Invitation with any more at the given time: it expired or was revoked, or
// a reissue replaced the code they were made with.
func (s InvitationState) EndedClaims(at time.Time) []Claim {
	if s.checkOpen(at) == nil {
		return slices.Clone(s.SupersededClaims)
	}

	return s.UnsettledClaims()
}

// CheckCode returns why the holder of a code with this hash can't use the
// Invitation at the given time, or nil. It doesn't judge a claim, which
// only matters once the holder's identity is known.
func (s InvitationState) CheckCode(hash CodeHash, at time.Time) error {
	switch {
	case !s.Issued:
		return ErrInvitationNotIssued
	case subtle.ConstantTimeCompare([]byte(s.CodeHash), []byte(hash)) != 1:
		return ErrWrongInvitationCode
	}

	return s.checkOpen(at)
}

// checkOpen returns why nobody can redeem the issued Invitation at the
// given time, or nil.
func (s InvitationState) checkOpen(at time.Time) error {
	switch {
	case s.Revoked():
		return ErrWrongInvitationCode
	case s.Redeemed():
		return ErrInvitationAlreadyRedeemed
	case !at.Before(s.ExpiresAt):
		return ErrInvitationExpired
	}

	return nil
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

// RedeemInvitation redeems the Invitation for the User with the OIDC
// identity Issuer and Subject. At is the command's timestamp, which judges
// expiry, so no expiry event is needed. CodeHash is empty for an identity
// that redeems the Invitation it claimed, which needs no code (ADR-0031). A
// claimed Invitation is refused to any other identity like a wrong code.
type RedeemInvitation struct {
	CodeHash CodeHash
	Issuer   string
	Subject  string
	UserID   sharedkernel.ID
	At       time.Time
}

// ClaimInvitation reserves the Invitation for the OIDC identity about to be
// created from it (ADR-0031). It doesn't extend the expiry, which At
// judges, or stop a revocation.
type ClaimInvitation struct {
	CodeHash CodeHash
	Issuer   string
	Subject  string
	At       time.Time
}

// ReleaseInvitationClaim gives up the identity's claim, because it could
// not be created. It records nothing if that identity holds no claim.
type ReleaseInvitationClaim struct {
	Issuer  string
	Subject string
}

// RecordIdentityDeleted records that the identity of an unsettled claim no
// longer exists at the OpenID Connect provider. It records nothing if that
// identity holds no such claim, for example because it was recorded before.
type RecordIdentityDeleted struct {
	Issuer  string
	Subject string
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
func (ClaimInvitation) isInvitationCommand()          {}
func (ReleaseInvitationClaim) isInvitationCommand()   {}
func (RecordIdentityDeleted) isInvitationCommand()    {}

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

	// InvitationClaimed is recorded when an account is about to be created
	// from the Invitation: the OIDC identity it is reserved for. It has no
	// actor, because that identity has no User yet, and never the email.
	InvitationClaimed struct {
		Issuer  string `json:"issuer"`
		Subject string `json:"subject"`
	}

	// InvitationClaimReleased is recorded when the identity the Invitation
	// was claimed for could not be created, so anyone with the code can use
	// it again.
	InvitationClaimReleased struct{}

	// InvitationIdentityDeleted is recorded when the identity of a claim
	// that nobody can redeem any more is gone from the OpenID Connect
	// provider. It names the identity, because a reissued Invitation can
	// have had several.
	InvitationIdentityDeleted struct {
		Issuer  string `json:"issuer"`
		Subject string `json:"subject"`
	}
)

func (InvitationIssued) isInvitationEvent()          {}
func (InvitationReissued) isInvitationEvent()        {}
func (InvitationRedeemed) isInvitationEvent()        {}
func (InvitationRevoked) isInvitationEvent()         {}
func (InvitationClaimed) isInvitationEvent()         {}
func (InvitationClaimReleased) isInvitationEvent()   {}
func (InvitationIdentityDeleted) isInvitationEvent() {}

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
		if err := checkRedeemer(s, c); err != nil {
			return nil, err
		}

		return []InvitationEvent{InvitationRedeemed{UserID: c.UserID}}, nil
	case ClaimInvitation:
		if err := s.CheckCode(c.CodeHash, c.At); err != nil {
			return nil, err
		}

		if s.Claimed() {
			return nil, ErrInvitationAlreadyClaimed
		}

		return []InvitationEvent{InvitationClaimed{Issuer: c.Issuer, Subject: c.Subject}}, nil
	case ReleaseInvitationClaim:
		if s.Redeemed() || !s.claimedBy(c.Issuer, c.Subject) {
			return nil, nil
		}

		return []InvitationEvent{InvitationClaimReleased{}}, nil
	case RecordIdentityDeleted:
		if !slices.ContainsFunc(s.UnsettledClaims(), func(cl Claim) bool { return cl.of(c.Issuer, c.Subject) }) {
			return nil, nil
		}

		return []InvitationEvent{InvitationIdentityDeleted(c)}, nil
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

// checkRedeemer returns why the command's identity can't redeem the
// Invitation, or nil: it needs the code, unless it claimed the Invitation,
// and nobody else can redeem a claimed one.
func checkRedeemer(s InvitationState, c RedeemInvitation) error {
	claimant := s.claimedBy(c.Issuer, c.Subject)

	if c.CodeHash == "" && claimant {
		return s.checkOpen(c.At)
	}

	if err := s.CheckCode(c.CodeHash, c.At); err != nil {
		return err
	}

	if s.Claimed() && !claimant {
		return ErrWrongInvitationCode
	}

	return nil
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
		// code. Whoever claimed the old code loses the claim with it, so a
		// claim under a mistyped email doesn't block the Realm's only
		// bootstrap or recovery Invitation. A claim that was not redeemed is
		// kept aside, because its identity may be left unused.
		s.SupersededClaims = s.UnsettledClaims()
		s.CodeHash, s.ExpiresAt = ev.CodeHash, ev.ExpiresAt
		s.RedeemedBy, s.RedeemedAt = sharedkernel.NilID, time.Time{}
		s = s.unclaimed()
	case InvitationRedeemed:
		s.RedeemedBy, s.RedeemedAt = ev.UserID, e.Time
	case InvitationRevoked:
		s.RevokedAt = e.Time
	case InvitationClaimed:
		s.ClaimedIssuer, s.ClaimedSubject, s.ClaimedAt = ev.Issuer, ev.Subject, e.Time
	case InvitationClaimReleased:
		s = s.unclaimed()
	case InvitationIdentityDeleted:
		if s.claimedBy(ev.Issuer, ev.Subject) {
			s = s.unclaimed()
		}

		s.SupersededClaims = slices.DeleteFunc(slices.Clone(s.SupersededClaims),
			func(c Claim) bool { return c.of(ev.Issuer, ev.Subject) })
	}

	return s
}

// unclaimed returns the state with no current claim.
func (s InvitationState) unclaimed() InvitationState {
	s.ClaimedIssuer, s.ClaimedSubject, s.ClaimedAt = "", "", time.Time{}

	return s
}
