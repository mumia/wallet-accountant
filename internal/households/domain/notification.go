package domain

import (
	"errors"
	"slices"
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

var (
	// ErrNotificationAlreadyRaised is returned for raising a Notification
	// twice.
	ErrNotificationAlreadyRaised = errors.New("notification already raised")
	// ErrNoSuspectedDuplicates is returned for a "suspected duplicates
	// found" Notification about an import without Suspected duplicates.
	ErrNoSuspectedDuplicates = errors.New("statement import has no suspected duplicates")
	// ErrNotificationNotRaised is returned for marking read a Notification
	// that was never raised.
	ErrNotificationNotRaised = errors.New("notification not raised")
)

// NotificationKind is what a Notification is about.
type NotificationKind string

// SuspectedDuplicatesFound is a Statement import that produced Suspected
// duplicates, which someone in the Household should review (spec story 40a).
const SuspectedDuplicatesFound NotificationKind = "suspected_duplicates_found"

// Kinds about the Household's members (join-household spec, "Households:
// Notifications").
const (
	// MemberJoined is a User who joined the Household through an
	// Invitation.
	MemberJoined NotificationKind = "member_joined"
	// MemberLeft is a member who left the Household.
	MemberLeft NotificationKind = "member_left"
	// MemberRemoved is a member another member removed.
	MemberRemoved NotificationKind = "member_removed"
)

// MissingPayment is an Overdue Occurrence of a Scheduled transaction with no
// suggested Match (scheduled-transactions spec "Missing-payment
// Notifications").
const MissingPayment NotificationKind = "missing_payment"

// Realm-scope kinds, about admission, which every Operator of the Realm
// sees (ADR-0030). They have a Realm and no Household.
const (
	// OperatorPromoted is a User who became an Operator.
	OperatorPromoted NotificationKind = "operator_promoted"
	// OperatorDemoted is an Operator who was demoted.
	OperatorDemoted NotificationKind = "operator_demoted"
	// RevokedAdmission is a User whose Admission an Operator revoked.
	RevokedAdmission NotificationKind = "admission_revoked"
)

// NotificationState is a Notification's fold: a Household-level message
// every member sees, with read state per User. A "suspected duplicates
// found" one links to the Statement import; one about a member names the
// member and, for removal, the remover; a "missing payment" one names the
// Overdue Occurrence and what was expected on it.
type NotificationState struct {
	Raised              bool
	Kind                NotificationKind
	StatementImportID   sharedkernel.ID
	ConnectionID        sharedkernel.ID
	AccountID           sharedkernel.ID
	SuspectedDuplicates int
	MemberID            sharedkernel.ID
	RemovedBy           sharedkernel.ID
	PromotedBy          sharedkernel.ID
	DemotedBy           sharedkernel.ID
	RevokedBy           sharedkernel.ID
	Missing             *MissingOccurrence
	RaisedAt            time.Time
	ReadBy              []sharedkernel.ID
}

// MissingOccurrence is the Overdue Occurrence a "missing payment"
// Notification is about: its Scheduled transaction and date, the amount
// expected on it in the Account's currency, and the Scheduled transaction's
// name when it was raised. The Notification's AccountID is the Account.
type MissingOccurrence struct {
	ScheduledTransactionID sharedkernel.ID      `json:"scheduledtransactionid"`
	OccurrenceDate         time.Time            `json:"occurrencedate"`
	ExpectedAmount         sharedkernel.Decimal `json:"expectedamount"`
	Currency               string               `json:"currency"`
	Name                   string               `json:"name"`
}

// IsReadBy reports whether the User has marked the Notification read.
func (s NotificationState) IsReadBy(user sharedkernel.ID) bool {
	return slices.Contains(s.ReadBy, user)
}

type (
	// NotificationCommand is a command to a Notification.
	NotificationCommand interface{ isNotificationCommand() }

	// RaiseSuspectedDuplicatesFound tells the Household that a Statement
	// import produced Suspected duplicates.
	RaiseSuspectedDuplicatesFound struct {
		StatementImportID   sharedkernel.ID
		ConnectionID        sharedkernel.ID
		AccountID           sharedkernel.ID
		SuspectedDuplicates int
	}

	// RaiseMemberJoined tells the Household that a User joined it.
	RaiseMemberJoined struct {
		MemberID sharedkernel.ID
	}

	// RaiseMemberLeft tells the Household that a member left it.
	RaiseMemberLeft struct {
		MemberID sharedkernel.ID
	}

	// RaiseMemberRemoved tells the Household that a member was removed,
	// and by whom.
	RaiseMemberRemoved struct {
		MemberID  sharedkernel.ID
		RemovedBy sharedkernel.ID
	}

	// RaiseMissingPayment tells the Household that an Occurrence of a
	// Scheduled transaction on the Account is Overdue.
	RaiseMissingPayment struct {
		AccountID  sharedkernel.ID
		Occurrence MissingOccurrence
	}

	// RaiseOperatorPromoted tells the Realm's Operators that a User became
	// an Operator, and who promoted them.
	RaiseOperatorPromoted struct {
		MemberID   sharedkernel.ID
		PromotedBy sharedkernel.ID
	}

	// RaiseOperatorDemoted tells the Realm's Operators that an Operator was
	// demoted, and by whom.
	RaiseOperatorDemoted struct {
		MemberID  sharedkernel.ID
		DemotedBy sharedkernel.ID
	}

	// RaiseAdmissionRevoked tells the Realm's Operators that a User's
	// Admission was revoked, and by whom.
	RaiseAdmissionRevoked struct {
		MemberID  sharedkernel.ID
		RevokedBy sharedkernel.ID
	}

	// MarkNotificationRead marks the Notification read for one User.
	MarkNotificationRead struct {
		UserID sharedkernel.ID
	}
)

func (RaiseSuspectedDuplicatesFound) isNotificationCommand() {}
func (RaiseMemberJoined) isNotificationCommand()             {}
func (RaiseMemberLeft) isNotificationCommand()               {}
func (RaiseMemberRemoved) isNotificationCommand()            {}
func (RaiseMissingPayment) isNotificationCommand()           {}
func (RaiseOperatorPromoted) isNotificationCommand()         {}
func (RaiseOperatorDemoted) isNotificationCommand()          {}
func (RaiseAdmissionRevoked) isNotificationCommand()         {}
func (MarkNotificationRead) isNotificationCommand()          {}

type (
	// NotificationEvent is a Notification's event.
	NotificationEvent interface{ isNotificationEvent() }

	// NotificationRaised is recorded when a Notification is raised. Fields
	// of other kinds are absent.
	NotificationRaised struct {
		Kind                NotificationKind   `json:"kind"`
		StatementImportID   sharedkernel.ID    `json:"statementimportid,omitzero"`
		ConnectionID        sharedkernel.ID    `json:"connectionid,omitzero"`
		AccountID           sharedkernel.ID    `json:"accountid,omitzero"`
		SuspectedDuplicates int                `json:"suspectedduplicates,omitzero"`
		MemberID            sharedkernel.ID    `json:"memberid,omitzero"`
		RemovedBy           sharedkernel.ID    `json:"removedby,omitzero"`
		PromotedBy          sharedkernel.ID    `json:"promotedby,omitzero"`
		DemotedBy           sharedkernel.ID    `json:"demotedby,omitzero"`
		RevokedBy           sharedkernel.ID    `json:"revokedby,omitzero"`
		Missing             *MissingOccurrence `json:"missing,omitempty"`
	}

	// NotificationRead is recorded when a User marks a Notification read.
	NotificationRead struct {
		UserID sharedkernel.ID `json:"userid"`
	}
)

func (NotificationRaised) isNotificationEvent() {}
func (NotificationRead) isNotificationEvent()   {}

// Notification is the Notification Decider.
var Notification = decider.Decider[NotificationState, NotificationCommand, NotificationEvent]{
	Decide: decideNotification,
	Evolve: evolveNotification,
}

func decideNotification(s NotificationState, c NotificationCommand) ([]NotificationEvent, error) {
	switch c := c.(type) {
	case RaiseSuspectedDuplicatesFound:
		if s.Raised {
			return nil, ErrNotificationAlreadyRaised
		}

		if c.SuspectedDuplicates <= 0 {
			return nil, ErrNoSuspectedDuplicates
		}

		return []NotificationEvent{NotificationRaised{
			Kind:                SuspectedDuplicatesFound,
			StatementImportID:   c.StatementImportID,
			ConnectionID:        c.ConnectionID,
			AccountID:           c.AccountID,
			SuspectedDuplicates: c.SuspectedDuplicates,
		}}, nil
	case RaiseMemberJoined:
		return raise(s, NotificationRaised{Kind: MemberJoined, MemberID: c.MemberID})
	case RaiseMemberLeft:
		return raise(s, NotificationRaised{Kind: MemberLeft, MemberID: c.MemberID})
	case RaiseMemberRemoved:
		return raise(s, NotificationRaised{Kind: MemberRemoved, MemberID: c.MemberID, RemovedBy: c.RemovedBy})
	case RaiseMissingPayment:
		missing := c.Occurrence

		return raise(s, NotificationRaised{Kind: MissingPayment, AccountID: c.AccountID, Missing: &missing})
	case RaiseOperatorPromoted:
		return raise(s, NotificationRaised{Kind: OperatorPromoted, MemberID: c.MemberID, PromotedBy: c.PromotedBy})
	case RaiseOperatorDemoted:
		return raise(s, NotificationRaised{Kind: OperatorDemoted, MemberID: c.MemberID, DemotedBy: c.DemotedBy})
	case RaiseAdmissionRevoked:
		return raise(s, NotificationRaised{Kind: RevokedAdmission, MemberID: c.MemberID, RevokedBy: c.RevokedBy})
	case MarkNotificationRead:
		if !s.Raised {
			return nil, ErrNotificationNotRaised
		}

		if s.IsReadBy(c.UserID) {
			return nil, nil
		}

		return []NotificationEvent{NotificationRead(c)}, nil
	default:
		return nil, nil
	}
}

func raise(s NotificationState, raised NotificationRaised) ([]NotificationEvent, error) {
	if s.Raised {
		return nil, ErrNotificationAlreadyRaised
	}

	return []NotificationEvent{raised}, nil
}

func evolveNotification(s NotificationState, e decider.Envelope[NotificationEvent]) NotificationState {
	switch ev := e.Event.(type) {
	case NotificationRaised:
		s.Raised = true
		s.Kind = ev.Kind
		s.StatementImportID, s.ConnectionID, s.AccountID = ev.StatementImportID, ev.ConnectionID, ev.AccountID
		s.SuspectedDuplicates = ev.SuspectedDuplicates
		s.MemberID, s.RemovedBy = ev.MemberID, ev.RemovedBy
		s.PromotedBy, s.DemotedBy, s.RevokedBy = ev.PromotedBy, ev.DemotedBy, ev.RevokedBy
		s.Missing = ev.Missing
		s.RaisedAt = e.Time
	case NotificationRead:
		if !s.IsReadBy(ev.UserID) {
			s.ReadBy = append(slices.Clone(s.ReadBy), ev.UserID)
		}
	}

	return s
}
