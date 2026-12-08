package domain_test

import (
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

var (
	issuedAt  = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)
	expiresAt = issuedAt.Add(24 * time.Hour)
	firstHash = domain.HashCode("first-code")
)

func issued() domain.InvitationEvent {
	return domain.InvitationIssued{
		Kind:      domain.KindBootstrap,
		CodeHash:  firstHash,
		ExpiresAt: expiresAt,
		IssuedBy:  domain.IssuedByOperator,
	}
}

func TestIssuingANewInvitation(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Invitation).
		When(domain.IssueInvitation{
			Kind:      domain.KindBootstrap,
			CodeHash:  firstHash,
			ExpiresAt: expiresAt,
			IssuedBy:  domain.IssuedByOperator,
		}).
		Then(issued())
}

func TestRedeemingWithTheCurrentCodeBeforeItExpires(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")

	decidertest.Given(t, domain.Invitation, issued()).
		When(domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: expiresAt.Add(-time.Second)}).
		Then(domain.InvitationRedeemed{UserID: user})
}

func TestRedemptionRefusals(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")
	other := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000002")
	beforeExpiry := expiresAt.Add(-time.Minute)
	reissued := domain.InvitationReissued{CodeHash: domain.HashCode("second-code"), ExpiresAt: expiresAt}

	for _, tc := range []struct {
		name string
		past []domain.InvitationEvent
		cmd  domain.RedeemInvitation
		want error
	}{
		{
			name: "never issued",
			cmd:  domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: beforeExpiry},
			want: domain.ErrInvitationNotIssued,
		},
		{
			name: "wrong code",
			past: []domain.InvitationEvent{issued()},
			cmd:  domain.RedeemInvitation{CodeHash: domain.HashCode("guess"), UserID: user, At: beforeExpiry},
			want: domain.ErrWrongInvitationCode,
		},
		{
			name: "code superseded by a reissue",
			past: []domain.InvitationEvent{issued(), reissued},
			cmd:  domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: beforeExpiry},
			want: domain.ErrWrongInvitationCode,
		},
		{
			name: "at the expiry",
			past: []domain.InvitationEvent{issued()},
			cmd:  domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: expiresAt},
			want: domain.ErrInvitationExpired,
		},
		{
			name: "after the expiry",
			past: []domain.InvitationEvent{issued()},
			cmd:  domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: expiresAt.Add(time.Hour)},
			want: domain.ErrInvitationExpired,
		},
		{
			name: "already redeemed",
			past: []domain.InvitationEvent{issued(), domain.InvitationRedeemed{UserID: other}},
			cmd:  domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: beforeExpiry},
			want: domain.ErrInvitationAlreadyRedeemed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decidertest.Given(t, domain.Invitation, tc.past...).When(tc.cmd).ThenError(tc.want)
		})
	}
}

func TestIssuingARedeemedInvitationIsRefused(t *testing.T) {
	t.Parallel()

	past := []domain.InvitationEvent{issued(), domain.InvitationRedeemed{UserID: sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000003")}}

	decidertest.Given(t, domain.Invitation, past...).
		When(domain.IssueInvitation{
			Kind:      domain.KindBootstrap,
			CodeHash:  domain.HashCode("second-code"),
			ExpiresAt: expiresAt,
			IssuedBy:  domain.IssuedByOperator,
		}).
		ThenError(domain.ErrInvitationAlreadyRedeemed)
}

func TestIssuingAnUnredeemedInvitationAgainReissuesItWithANewCodeAndExpiry(t *testing.T) {
	t.Parallel()

	later := expiresAt.Add(time.Hour)

	decidertest.Given(t, domain.Invitation, issued()).
		When(domain.IssueInvitation{
			Kind:      domain.KindBootstrap,
			CodeHash:  domain.HashCode("second-code"),
			ExpiresAt: later,
			IssuedBy:  domain.IssuedByOperator,
		}).
		Then(domain.InvitationReissued{
			CodeHash:  domain.HashCode("second-code"),
			ExpiresAt: later,
			IssuedBy:  domain.IssuedByOperator,
		})
}

func TestIssuingAnInvitationToAHousehold(t *testing.T) {
	t.Parallel()

	// Its kind is household and the code expires CodeLifetime (24 hours)
	// after the command's timestamp. The Household and the issuing User come
	// from the envelope, so the event names neither.
	decidertest.Given(t, domain.Invitation).
		When(domain.IssueHouseholdInvitation{CodeHash: firstHash, At: issuedAt}).
		Then(domain.InvitationIssued{
			Kind:      domain.KindHousehold,
			CodeHash:  firstHash,
			ExpiresAt: time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC),
		})
}

func TestAnInvitationToAHouseholdIsNeverReissued(t *testing.T) {
	t.Parallel()

	var past domain.InvitationEvent = domain.InvitationIssued{Kind: domain.KindHousehold, CodeHash: firstHash, ExpiresAt: expiresAt}

	decidertest.Given(t, domain.Invitation, past).
		When(domain.IssueHouseholdInvitation{CodeHash: domain.HashCode("second-code"), At: issuedAt}).
		ThenError(domain.ErrInvitationAlreadyIssued)
}

func TestAnInvitationToAHouseholdExpiresAtExactly24Hours(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")
	var past domain.InvitationEvent = domain.InvitationIssued{Kind: domain.KindHousehold, CodeHash: firstHash, ExpiresAt: expiresAt}

	decidertest.Given(t, domain.Invitation, past).
		When(domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: issuedAt.Add(24*time.Hour - time.Nanosecond)}).
		Then(domain.InvitationRedeemed{UserID: user})

	decidertest.Given(t, domain.Invitation, past).
		When(domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: issuedAt.Add(24 * time.Hour)}).
		ThenError(domain.ErrInvitationExpired)
}

func TestIssuingAnInvitationToTheRealm(t *testing.T) {
	t.Parallel()

	// An Operator's Invitation to the Realm alone expires CodeLifetime after
	// the command's timestamp. The Realm and the Operator come from the
	// envelope, so the event names neither.
	decidertest.Given(t, domain.Invitation).
		When(domain.IssueRealmInvitation{CodeHash: firstHash, At: issuedAt}).
		Then(domain.InvitationIssued{
			Kind:      domain.KindRealm,
			CodeHash:  firstHash,
			ExpiresAt: time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC),
		})
}

func TestAnInvitationToTheRealmIsNeverReissued(t *testing.T) {
	t.Parallel()

	var past domain.InvitationEvent = domain.InvitationIssued{Kind: domain.KindRealm, CodeHash: firstHash, ExpiresAt: expiresAt}

	decidertest.Given(t, domain.Invitation, past).
		When(domain.IssueRealmInvitation{CodeHash: domain.HashCode("second-code"), At: issuedAt}).
		ThenError(domain.ErrInvitationAlreadyIssued)
}

func householdIssued() domain.InvitationEvent {
	return domain.InvitationIssued{Kind: domain.KindHousehold, CodeHash: firstHash, ExpiresAt: expiresAt}
}

func TestRevokingAnUnredeemedInvitation(t *testing.T) {
	t.Parallel()

	// Revoking judges no expiry, so an Invitation that has expired but was
	// never redeemed can be revoked too: that does no harm.
	decidertest.Given(t, domain.Invitation, householdIssued()).
		When(domain.RevokeInvitation{}).
		Then(domain.InvitationRevoked{})
}

func TestRevocationRefusals(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")

	for _, tc := range []struct {
		name string
		past []domain.InvitationEvent
		want error
	}{
		{name: "never issued", want: domain.ErrInvitationNotIssued},
		{
			name: "already revoked",
			past: []domain.InvitationEvent{householdIssued(), domain.InvitationRevoked{}},
			want: domain.ErrInvitationRevoked,
		},
		{
			name: "already redeemed",
			past: []domain.InvitationEvent{householdIssued(), domain.InvitationRedeemed{UserID: user}},
			want: domain.ErrInvitationAlreadyRedeemed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decidertest.Given(t, domain.Invitation, tc.past...).When(domain.RevokeInvitation{}).ThenError(tc.want)
		})
	}
}

func TestRedeemingARevokedInvitationIsRefusedLikeAWrongCode(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")

	decidertest.Given(t, domain.Invitation, []domain.InvitationEvent{householdIssued(), domain.InvitationRevoked{}}...).
		When(domain.RedeemInvitation{CodeHash: firstHash, UserID: user, At: issuedAt.Add(time.Hour)}).
		ThenError(domain.ErrWrongInvitationCode)
}

func TestARedeemedRecoveryInvitationIsReissuedWithANewCode(t *testing.T) {
	t.Parallel()

	redeemer := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000003")
	later := expiresAt.Add(time.Hour)

	past := []domain.InvitationEvent{recoveryIssued(), domain.InvitationRedeemed{UserID: redeemer}}

	decidertest.Given(t, domain.Invitation, past...).
		When(domain.IssueInvitation{
			Kind:      domain.KindRecovery,
			CodeHash:  domain.HashCode("second-code"),
			ExpiresAt: later,
			IssuedBy:  domain.IssuedByOperator,
		}).
		Then(domain.InvitationReissued{
			CodeHash:  domain.HashCode("second-code"),
			ExpiresAt: later,
			IssuedBy:  domain.IssuedByOperator,
		})
}

func TestAReissuedRecoveryInvitationCanBeRedeemedAgain(t *testing.T) {
	t.Parallel()

	first := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000003")
	second := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000004")
	secondHash := domain.HashCode("second-code")
	later := expiresAt.Add(time.Hour)

	past := []domain.InvitationEvent{
		recoveryIssued(),
		domain.InvitationRedeemed{UserID: first},
		domain.InvitationReissued{CodeHash: secondHash, ExpiresAt: later, IssuedBy: domain.IssuedByOperator},
	}

	decidertest.Given(t, domain.Invitation, past...).
		When(domain.RedeemInvitation{CodeHash: secondHash, UserID: second, At: later.Add(-time.Minute)}).
		Then(domain.InvitationRedeemed{UserID: second})
}

func recoveryIssued() domain.InvitationEvent {
	return domain.InvitationIssued{
		Kind:      domain.KindRecovery,
		CodeHash:  firstHash,
		ExpiresAt: expiresAt,
		IssuedBy:  domain.IssuedByOperator,
	}
}
