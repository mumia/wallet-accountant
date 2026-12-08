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

// AdmissionState is an Admission's fold: one per Realm and User, in the
// Realm's scope (ADR-0030). A User with none in any Realm is Unregistered.
type AdmissionState struct {
	Granted   bool
	UserID    sharedkernel.ID
	GrantedAt time.Time
}

type (
	// AdmissionCommand is a command to an Admission.
	AdmissionCommand interface{ isAdmissionCommand() }

	// GrantAdmission admits the User to the Realm of the command's
	// transaction, as redeeming any Invitation to it does.
	GrantAdmission struct {
		UserID sharedkernel.ID
	}
)

func (GrantAdmission) isAdmissionCommand() {}

type (
	// AdmissionEvent is an Admission's event.
	AdmissionEvent interface{ isAdmissionEvent() }

	// AdmissionGranted is recorded when a User is admitted to a Realm.
	AdmissionGranted struct {
		UserID sharedkernel.ID `json:"userid"`
	}
)

func (AdmissionGranted) isAdmissionEvent() {}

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
	default:
		return nil, nil
	}
}

func evolveAdmission(s AdmissionState, e decider.Envelope[AdmissionEvent]) AdmissionState {
	if ev, ok := e.Event.(AdmissionGranted); ok {
		s.Granted, s.UserID, s.GrantedAt = true, ev.UserID, e.Time
	}

	return s
}
