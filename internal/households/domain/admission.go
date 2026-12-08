package domain

import (
	"errors"
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

// ErrAlreadyAdmitted is returned for granting an Admission the User
// already has.
var ErrAlreadyAdmitted = errors.New("user already admitted to the realm")

// ErrOperatorAdmission is returned for revoking an Operator's Admission:
// they must be demoted first, so no Operator is removed by surprise
// (ADR-0030).
var ErrOperatorAdmission = errors.New("an operator's admission can't be revoked")

// AdmissionState is an Admission's fold: one per Realm and User, in the
// Realm's scope (ADR-0030). A User with none in any Realm is Unregistered.
// A revoked Admission keeps its stream, and is granted again on it.
type AdmissionState struct {
	Granted   bool
	UserID    sharedkernel.ID
	GrantedAt time.Time
	// RevokedAt is when it was last revoked, zero while it is granted.
	RevokedAt time.Time
}

type (
	// AdmissionCommand is a command to an Admission.
	AdmissionCommand interface{ isAdmissionCommand() }

	// GrantAdmission admits the User to the Realm of the command's
	// transaction, as redeeming any Invitation to it does.
	GrantAdmission struct {
		UserID sharedkernel.ID
	}

	// RevokeAdmission revokes the Admission. Operator is whether its User
	// is an Operator of the Realm, which the Realm's stream knows, not
	// this one: an Operator's Admission is never revoked.
	RevokeAdmission struct {
		Operator bool
	}
)

func (GrantAdmission) isAdmissionCommand()  {}
func (RevokeAdmission) isAdmissionCommand() {}

type (
	// AdmissionEvent is an Admission's event.
	AdmissionEvent interface{ isAdmissionEvent() }

	// AdmissionGranted is recorded when a User is admitted to a Realm.
	AdmissionGranted struct {
		UserID sharedkernel.ID `json:"userid"`
	}

	// AdmissionRevoked is recorded when an Operator revokes a User's
	// Admission to a Realm.
	AdmissionRevoked struct {
		UserID sharedkernel.ID `json:"userid"`
	}
)

func (AdmissionGranted) isAdmissionEvent() {}
func (AdmissionRevoked) isAdmissionEvent() {}

// Admission is the Admission Decider, in its Realm's scope (ADR-0030).
var Admission = decider.Decider[AdmissionState, AdmissionCommand, AdmissionEvent]{
	Decide: decideAdmission,
	Evolve: evolveAdmission,
}

func decideAdmission(s AdmissionState, c AdmissionCommand) ([]AdmissionEvent, error) {
	switch c := c.(type) {
	case GrantAdmission:
		if s.Granted {
			return nil, ErrAlreadyAdmitted
		}

		return []AdmissionEvent{AdmissionGranted(c)}, nil
	case RevokeAdmission:
		switch {
		case !s.Granted:
			return nil, ErrNotAdmitted
		case c.Operator:
			return nil, ErrOperatorAdmission
		}

		return []AdmissionEvent{AdmissionRevoked{UserID: s.UserID}}, nil
	default:
		return nil, nil
	}
}

func evolveAdmission(s AdmissionState, e decider.Envelope[AdmissionEvent]) AdmissionState {
	switch ev := e.Event.(type) {
	case AdmissionGranted:
		s.Granted, s.UserID, s.GrantedAt, s.RevokedAt = true, ev.UserID, e.Time, time.Time{}
	case AdmissionRevoked:
		s.Granted, s.RevokedAt = false, e.Time
	}

	return s
}
