package domain_test

import (
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

var (
	statementImport = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000a1")
	connection      = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000a2")
	account         = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000a3")
	member          = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000c2")
)

func suspectedDuplicatesFound() domain.NotificationEvent {
	return domain.NotificationRaised{
		Kind:                domain.SuspectedDuplicatesFound,
		StatementImportID:   statementImport,
		ConnectionID:        connection,
		AccountID:           account,
		SuspectedDuplicates: 2,
	}
}

func readBy(user sharedkernel.ID) domain.NotificationEvent {
	return domain.NotificationRead{UserID: user}
}

func TestSuspectedDuplicatesRaiseANotificationLinkingToTheImport(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseSuspectedDuplicatesFound{
			StatementImportID: statementImport, ConnectionID: connection, AccountID: account, SuspectedDuplicates: 2,
		}).
		Then(suspectedDuplicatesFound())
}

func TestANotificationIsRaisedOnce(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification, suspectedDuplicatesFound()).
		When(domain.RaiseSuspectedDuplicatesFound{
			StatementImportID: statementImport, ConnectionID: connection, AccountID: account, SuspectedDuplicates: 2,
		}).
		ThenError(domain.ErrNotificationAlreadyRaised)
}

func TestANotificationNeedsSuspectedDuplicates(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseSuspectedDuplicatesFound{
			StatementImportID: statementImport, ConnectionID: connection, AccountID: account,
		}).
		ThenError(domain.ErrNoSuspectedDuplicates)
}

func TestAMemberMarksANotificationRead(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification, suspectedDuplicatesFound()).
		When(domain.MarkNotificationRead{UserID: creator}).
		Then(domain.NotificationRead{UserID: creator})
}

func TestMarkingReadAgainRecordsNothing(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification, suspectedDuplicatesFound(), readBy(creator)).
		When(domain.MarkNotificationRead{UserID: creator}).
		Then()
}

func TestOnlyANotificationThatWasRaisedCanBeRead(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.MarkNotificationRead{UserID: creator}).
		ThenError(domain.ErrNotificationNotRaised)
}

// Read state is per User: one member reading it leaves it unread for the
// others.
func TestReadStateIsPerUser(t *testing.T) {
	t.Parallel()

	s := decidertest.Given(t, domain.Notification, suspectedDuplicatesFound(), readBy(creator)).State()

	if !s.Raised || s.Kind != domain.SuspectedDuplicatesFound || s.StatementImportID != statementImport ||
		s.ConnectionID != connection || s.AccountID != account || s.SuspectedDuplicates != 2 || s.RaisedAt.IsZero() {
		t.Errorf("state = %+v, want the raised Notification linking to the import", s)
	}

	if !s.IsReadBy(creator) {
		t.Error("the member who read it sees it unread")
	}

	if s.IsReadBy(member) {
		t.Error("another member sees it read")
	}

	decidertest.Given(t, domain.Notification, suspectedDuplicatesFound(), readBy(creator)).
		When(domain.MarkNotificationRead{UserID: member}).
		Then(domain.NotificationRead{UserID: member})
}

// Joining, leaving and removal tell the Household who it was about
// (join-household spec, "Households: Notifications").

func TestAJoiningMemberRaisesAMemberJoinedNotification(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseMemberJoined{MemberID: member}).
		Then(domain.NotificationRaised{Kind: domain.MemberJoined, MemberID: member})
}

func TestALeavingMemberRaisesAMemberLeftNotification(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseMemberLeft{MemberID: member}).
		Then(domain.NotificationRaised{Kind: domain.MemberLeft, MemberID: member})
}

func TestARemovedMemberRaisesAMemberRemovedNotificationNamingTheRemover(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseMemberRemoved{MemberID: member, RemovedBy: creator}).
		Then(domain.NotificationRaised{Kind: domain.MemberRemoved, MemberID: member, RemovedBy: creator})
}

func TestAMembershipNotificationIsRaisedOnce(t *testing.T) {
	t.Parallel()

	var raised domain.NotificationEvent = domain.NotificationRaised{Kind: domain.MemberJoined, MemberID: member}

	for _, c := range []domain.NotificationCommand{
		domain.RaiseMemberJoined{MemberID: member},
		domain.RaiseMemberLeft{MemberID: member},
		domain.RaiseMemberRemoved{MemberID: member, RemovedBy: creator},
	} {
		decidertest.Given(t, domain.Notification, raised).When(c).ThenError(domain.ErrNotificationAlreadyRaised)
	}
}

func TestAMemberRemovedNotificationKeepsTheMemberAndTheRemover(t *testing.T) {
	t.Parallel()

	var removed domain.NotificationEvent = domain.NotificationRaised{
		Kind: domain.MemberRemoved, MemberID: member, RemovedBy: creator,
	}

	s := decidertest.Given(t, domain.Notification, removed).State()

	if !s.Raised || s.Kind != domain.MemberRemoved || s.MemberID != member || s.RemovedBy != creator {
		t.Errorf("state = %+v, want %s removed by %s", s, member, creator)
	}
}

// An Overdue Occurrence tells the Household what was expected, once
// (scheduled-transactions spec "Missing-payment Notifications").

func missingOccurrence() domain.MissingOccurrence {
	return domain.MissingOccurrence{
		ScheduledTransactionID: sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000d1"),
		OccurrenceDate:         time.Date(2027, 2, 25, 0, 0, 0, 0, time.UTC),
		ExpectedAmount:         sharedkernel.DecimalFromInt(-850),
		Currency:               "EUR",
		Name:                   "Rent",
	}
}

func TestAnOverdueOccurrenceRaisesAMissingPaymentNotification(t *testing.T) {
	t.Parallel()

	missing := missingOccurrence()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseMissingPayment{AccountID: account, Occurrence: missing}).
		Then(domain.NotificationRaised{Kind: domain.MissingPayment, AccountID: account, Missing: &missing})
}

func TestAMissingPaymentNotificationIsRaisedOnce(t *testing.T) {
	t.Parallel()

	missing := missingOccurrence()

	var raised domain.NotificationEvent = domain.NotificationRaised{
		Kind: domain.MissingPayment, AccountID: account, Missing: &missing,
	}

	decidertest.Given(t, domain.Notification, raised).
		When(domain.RaiseMissingPayment{AccountID: account, Occurrence: missing}).
		ThenError(domain.ErrNotificationAlreadyRaised)
}

// Promotions and demotions tell every Operator of the Realm who was
// promoted or demoted, and by whom (ADR-0030).

func TestAPromotionRaisesAnOperatorPromotedNotificationNamingThePromoter(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseOperatorPromoted{MemberID: member, PromotedBy: creator}).
		Then(domain.NotificationRaised{Kind: domain.OperatorPromoted, MemberID: member, PromotedBy: creator})
}

func TestARevocationRaisesAnAdmissionRevokedNotificationNamingTheRevoker(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseAdmissionRevoked{MemberID: member, RevokedBy: creator}).
		Then(domain.NotificationRaised{Kind: domain.RevokedAdmission, MemberID: member, RevokedBy: creator})
}

func TestADemotionRaisesAnOperatorDemotedNotificationNamingTheDemoter(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.Notification).
		When(domain.RaiseOperatorDemoted{MemberID: member, DemotedBy: creator}).
		Then(domain.NotificationRaised{Kind: domain.OperatorDemoted, MemberID: member, DemotedBy: creator})
}

func TestAnOperatorNotificationKeepsWhoItIsAboutAndWhoDidIt(t *testing.T) {
	t.Parallel()

	var promoted domain.NotificationEvent = domain.NotificationRaised{
		Kind: domain.OperatorPromoted, MemberID: member, PromotedBy: creator,
	}

	s := decidertest.Given(t, domain.Notification, promoted).State()
	if !s.Raised || s.Kind != domain.OperatorPromoted || s.MemberID != member || s.PromotedBy != creator {
		t.Errorf("state = %+v, want %s promoted by %s", s, member, creator)
	}

	var demoted domain.NotificationEvent = domain.NotificationRaised{
		Kind: domain.OperatorDemoted, MemberID: member, DemotedBy: creator,
	}

	s = decidertest.Given(t, domain.Notification, demoted).State()
	if !s.Raised || s.Kind != domain.OperatorDemoted || s.MemberID != member || s.DemotedBy != creator {
		t.Errorf("state = %+v, want %s demoted by %s", s, member, creator)
	}

	var revoked domain.NotificationEvent = domain.NotificationRaised{
		Kind: domain.RevokedAdmission, MemberID: member, RevokedBy: creator,
	}

	s = decidertest.Given(t, domain.Notification, revoked).State()
	if !s.Raised || s.Kind != domain.RevokedAdmission || s.MemberID != member || s.RevokedBy != creator {
		t.Errorf("state = %+v, want %s's Admission revoked by %s", s, member, creator)
	}
}

func TestAnOperatorNotificationIsRaisedOnce(t *testing.T) {
	t.Parallel()

	var raised domain.NotificationEvent = domain.NotificationRaised{Kind: domain.OperatorPromoted, MemberID: member}

	for _, c := range []domain.NotificationCommand{
		domain.RaiseOperatorPromoted{MemberID: member, PromotedBy: creator},
		domain.RaiseOperatorDemoted{MemberID: member, DemotedBy: creator},
	} {
		decidertest.Given(t, domain.Notification, raised).When(c).ThenError(domain.ErrNotificationAlreadyRaised)
	}
}
