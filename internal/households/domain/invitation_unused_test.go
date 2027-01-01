package domain_test

import (
	"slices"
	"testing"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

func TestEndedClaims(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")
	reissued := domain.InvitationReissued{CodeHash: domain.HashCode("second-code"), ExpiresAt: expiresAt}
	second := domain.InvitationClaimed{Issuer: issuer, Subject: "second"}
	deleted := domain.InvitationIdentityDeleted{Issuer: issuer, Subject: claimed}

	for _, tc := range []struct {
		name string
		past []domain.InvitationEvent
		open []string // before the expiry
		late []string // at the expiry
	}{
		{name: "never claimed", past: []domain.InvitationEvent{issued()}},
		{name: "claimed", past: []domain.InvitationEvent{issued(), claimedEvent()}, late: []string{claimed}},
		{
			name: "revoked", past: []domain.InvitationEvent{householdIssued(), claimedEvent(), domain.InvitationRevoked{}},
			open: []string{claimed}, late: []string{claimed},
		},
		{
			name: "redeemed",
			past: []domain.InvitationEvent{issued(), claimedEvent(), domain.InvitationRedeemed{UserID: user}},
		},
		{name: "released", past: []domain.InvitationEvent{issued(), claimedEvent(), domain.InvitationClaimReleased{}}},
		{name: "deleted", past: []domain.InvitationEvent{issued(), claimedEvent(), deleted}},
		{
			name: "reissued", past: []domain.InvitationEvent{issued(), claimedEvent(), reissued},
			open: []string{claimed}, late: []string{claimed},
		},
		{
			name: "reissued and claimed again", past: []domain.InvitationEvent{issued(), claimedEvent(), reissued, second},
			open: []string{claimed}, late: []string{claimed, "second"},
		},
		{
			name: "reissued, and the first identity deleted",
			past: []domain.InvitationEvent{issued(), claimedEvent(), reissued, second, deleted}, late: []string{"second"},
		},
		{
			name: "reissued after it was redeemed",
			past: []domain.InvitationEvent{recoveryIssued(), claimedEvent(), domain.InvitationRedeemed{UserID: user}, reissued},
		},
		{
			name: "reissued, then redeemed by someone else",
			past: []domain.InvitationEvent{issued(), claimedEvent(), reissued, domain.InvitationRedeemed{UserID: user}},
			open: []string{claimed}, late: []string{claimed},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			state := decidertest.Given(t, domain.Invitation, tc.past...).State()
			subjects := func(claims []domain.Claim) []string {
				var list []string

				for _, c := range claims {
					if c.Issuer != issuer || c.At.IsZero() {
						t.Errorf("claim = %+v, want its issuer and time", c)
					}

					list = append(list, c.Subject)
				}

				return list
			}

			if got := subjects(state.EndedClaims(beforeExpiry)); !slices.Equal(got, tc.open) {
				t.Errorf("before the expiry: %v, want %v", got, tc.open)
			}

			if got := subjects(state.EndedClaims(expiresAt)); !slices.Equal(got, tc.late) {
				t.Errorf("at the expiry: %v, want %v", got, tc.late)
			}
		})
	}
}

func TestRecordingADeletedIdentity(t *testing.T) {
	t.Parallel()

	user := sharedkernel.MustParseID("019a8b2c-0000-7000-8000-000000000001")
	reissued := domain.InvitationReissued{CodeHash: domain.HashCode("second-code"), ExpiresAt: expiresAt}
	record := domain.RecordIdentityDeleted{Issuer: issuer, Subject: claimed}
	deleted := domain.InvitationIdentityDeleted{Issuer: issuer, Subject: claimed}
	isClaimed := []domain.InvitationEvent{issued(), claimedEvent()}

	decidertest.Given(t, domain.Invitation, isClaimed...).When(record).Then(deleted)
	decidertest.Given(t, domain.Invitation, append(isClaimed, reissued)...).When(record).Then(deleted)

	// Nothing to record: no such claim, redeemed, or recorded before.
	decidertest.Given(t, domain.Invitation, issued()).When(record).Then()
	decidertest.Given(t, domain.Invitation, isClaimed...).
		When(domain.RecordIdentityDeleted{Issuer: "https://other.example", Subject: claimed}).Then()
	decidertest.Given(t, domain.Invitation, append(isClaimed, domain.InvitationRedeemed{UserID: user})...).
		When(record).Then()
	decidertest.Given(t, domain.Invitation, append(isClaimed, deleted)...).When(record).Then()
	decidertest.Given(t, domain.Invitation, append(isClaimed, reissued, deleted)...).When(record).Then()
}
