package domain_test

import (
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

const (
	issuer  = "https://issuer.example"
	claimed = "claimant"
)

var beforeExpiry = expiresAt.Add(-time.Second)

func claim() domain.ClaimInvitation {
	return domain.ClaimInvitation{CodeHash: firstHash, Issuer: issuer, Subject: claimed, At: beforeExpiry}
}

func claimedEvent() domain.InvitationEvent {
	return domain.InvitationClaimed{Issuer: issuer, Subject: claimed}
}

func TestClaimingAnInvitationOfAnyKind(t *testing.T) {
	t.Parallel()

	for _, past := range []domain.InvitationEvent{
		issued(), recoveryIssued(), householdIssued(),
		domain.InvitationIssued{Kind: domain.KindRealm, CodeHash: firstHash, ExpiresAt: expiresAt},
	} {
		decidertest.Given(t, domain.Invitation, past).When(claim()).Then(claimedEvent())
	}
}

func TestClaimRefusals(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")
	wrong, late := claim(), claim()
	wrong.CodeHash = domain.HashCode("guess")
	late.At = expiresAt

	for _, tc := range []struct {
		name string
		past []domain.InvitationEvent
		cmd  domain.ClaimInvitation
		want error
	}{
		{name: "never issued", cmd: claim(), want: domain.ErrInvitationNotIssued},
		{name: "wrong code", past: []domain.InvitationEvent{issued()}, cmd: wrong, want: domain.ErrWrongInvitationCode},
		{name: "at the expiry", past: []domain.InvitationEvent{issued()}, cmd: late, want: domain.ErrInvitationExpired},
		{
			name: "redeemed", past: []domain.InvitationEvent{issued(), domain.InvitationRedeemed{UserID: user}},
			cmd: claim(), want: domain.ErrInvitationAlreadyRedeemed,
		},
		{
			name: "revoked", past: []domain.InvitationEvent{householdIssued(), domain.InvitationRevoked{}},
			cmd: claim(), want: domain.ErrWrongInvitationCode,
		},
		{
			name: "already claimed", past: []domain.InvitationEvent{issued(), claimedEvent()},
			cmd: claim(), want: domain.ErrInvitationAlreadyClaimed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decidertest.Given(t, domain.Invitation, tc.past...).When(tc.cmd).ThenError(tc.want)
		})
	}
}

func TestRedeemingAClaimedInvitation(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")
	secondHash := domain.HashCode("second-code")
	isClaimed := []domain.InvitationEvent{issued(), claimedEvent()}
	with := func(hash domain.CodeHash, iss, subject string, at time.Time) domain.RedeemInvitation {
		return domain.RedeemInvitation{CodeHash: hash, Issuer: iss, Subject: subject, UserID: user, At: at}
	}

	for _, tc := range []struct {
		name string
		past []domain.InvitationEvent
		cmd  domain.RedeemInvitation
		want error // nil: redeemed
	}{
		{name: "the claimant without the code", past: isClaimed, cmd: with("", issuer, claimed, beforeExpiry)},
		{name: "the claimant with the code", past: isClaimed, cmd: with(firstHash, issuer, claimed, beforeExpiry)},
		{
			name: "the claimant with a wrong code", past: isClaimed,
			cmd: with(secondHash, issuer, claimed, beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
		{
			name: "another subject with the code", past: isClaimed,
			cmd: with(firstHash, issuer, "other", beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
		{
			name: "the same subject of another issuer", past: isClaimed,
			cmd: with(firstHash, "https://other.example", claimed, beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
		{
			name: "another subject without the code", past: isClaimed,
			cmd: with("", issuer, "other", beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
		{
			name: "no code and no claim", past: []domain.InvitationEvent{issued()},
			cmd: with("", issuer, claimed, beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
		{
			// An identity with neither must not match an unclaimed one.
			name: "no code, no claim and no identity", past: []domain.InvitationEvent{issued()},
			cmd: with("", "", "", beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
		{
			name: "the claimant at the expiry, which the claim didn't extend", past: isClaimed,
			cmd: with("", issuer, claimed, expiresAt), want: domain.ErrInvitationExpired,
		},
		{
			name: "the claimant of a revoked one",
			past: []domain.InvitationEvent{householdIssued(), claimedEvent(), domain.InvitationRevoked{}},
			cmd:  with("", issuer, claimed, beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
		{
			name: "the claimant twice",
			past: []domain.InvitationEvent{issued(), claimedEvent(), domain.InvitationRedeemed{UserID: user}},
			cmd:  with("", issuer, claimed, beforeExpiry), want: domain.ErrInvitationAlreadyRedeemed,
		},
		{
			name: "the claimant once released",
			past: []domain.InvitationEvent{issued(), claimedEvent(), domain.InvitationClaimReleased{}},
			cmd:  with("", issuer, claimed, beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
		{
			name: "another subject with the code once released",
			past: []domain.InvitationEvent{issued(), claimedEvent(), domain.InvitationClaimReleased{}},
			cmd:  with(firstHash, issuer, "other", beforeExpiry),
		},
		{
			name: "another subject with the code a reissue made",
			past: []domain.InvitationEvent{
				issued(), claimedEvent(), domain.InvitationReissued{CodeHash: secondHash, ExpiresAt: expiresAt},
			},
			cmd: with(secondHash, issuer, "other", beforeExpiry),
		},
		{
			name: "the claimant of a code a reissue replaced",
			past: []domain.InvitationEvent{
				issued(), claimedEvent(), domain.InvitationReissued{CodeHash: secondHash, ExpiresAt: expiresAt},
			},
			cmd: with("", issuer, claimed, beforeExpiry), want: domain.ErrWrongInvitationCode,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			when := decidertest.Given(t, domain.Invitation, tc.past...).When(tc.cmd)
			if tc.want != nil {
				when.ThenError(tc.want)

				return
			}

			when.Then(domain.InvitationRedeemed{UserID: user})
		})
	}
}

func TestAClaimedInvitationCanBeRevoked(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Invitation, []domain.InvitationEvent{householdIssued(), claimedEvent()}...).
		When(domain.RevokeInvitation{}).
		Then(domain.InvitationRevoked{})
}

func TestReleasingAClaim(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")
	release := domain.ReleaseInvitationClaim{Issuer: issuer, Subject: claimed}
	isClaimed := []domain.InvitationEvent{issued(), claimedEvent()}

	decidertest.Given(t, domain.Invitation, isClaimed...).When(release).Then(domain.InvitationClaimReleased{})

	// Nothing to release: not claimed, claimed by someone else, or redeemed.
	decidertest.Given(t, domain.Invitation, issued()).When(release).Then()
	decidertest.Given(t, domain.Invitation, isClaimed...).
		When(domain.ReleaseInvitationClaim{Issuer: issuer, Subject: "other"}).Then()
	decidertest.Given(t, domain.Invitation, append(isClaimed, domain.InvitationRedeemed{UserID: user})...).
		When(release).Then()
}
