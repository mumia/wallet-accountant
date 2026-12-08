package domain

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

var (
	// ErrRealmAlreadyCreated is returned for creating a Realm twice.
	ErrRealmAlreadyCreated = errors.New("realm already created")
	// ErrRealmNotCreated is returned for a command to a Realm that was never
	// created.
	ErrRealmNotCreated = errors.New("realm not created")
	// ErrRealmNameRequired is returned for a blank Realm name.
	ErrRealmNameRequired = errors.New("realm name required")
	// ErrRealmAlreadyNamed is returned for naming a Realm that has a name:
	// only redeeming its bootstrap Invitation names it.
	ErrRealmAlreadyNamed = errors.New("realm already named")
	// ErrNotAdmitted is returned for promoting a User who has no Admission
	// to the Realm.
	ErrNotAdmitted = errors.New("user not admitted to the realm")
	// ErrNotAnOperator is returned for demoting a User who isn't an
	// Operator of the Realm.
	ErrNotAnOperator = errors.New("user is not an operator of the realm")
	// ErrLastOperator is returned for demoting the Realm's last Operator: a
	// Realm always has one (ADR-0030).
	ErrLastOperator = errors.New("the realm's last operator can't be demoted")
)

// RealmState is a Realm's fold (ADR-0030): its name, when it was created,
// and its Operators. It holds the whole set of Operators, so it alone
// enforces that a Realm always has one.
type RealmState struct {
	Created   bool
	CreatedAt time.Time
	// Name is empty until the bootstrap Invitation is redeemed.
	Name string
	// Operators are the Realm's Operators, in the order they were
	// promoted, with when.
	Operators  []sharedkernel.ID
	PromotedAt map[sharedkernel.ID]time.Time
}

// IsOperator reports whether the User is an Operator of the Realm.
func (s RealmState) IsOperator(user sharedkernel.ID) bool { return slices.Contains(s.Operators, user) }

type (
	// RealmCommand is a command to a Realm.
	RealmCommand interface{ isRealmCommand() }

	// CreateRealm creates a Realm with no name and no Operator, as the
	// bootstrap run mode does.
	CreateRealm struct{}

	// NameRealm gives the Realm its name, as redeeming its bootstrap
	// Invitation does. The name is trimmed and must not be blank.
	NameRealm struct {
		Name string
	}

	// RenameRealm renames the Realm, as an Operator does. The name is
	// trimmed and must not be blank; the same name again records nothing.
	// Only Operators may rename a Realm, which the application checks
	// before it decides.
	RenameRealm struct {
		Name string
	}

	// PromoteOperator makes a User an Operator of the Realm. Admitted is
	// whether the User has an Admission to the Realm, which a promotion
	// needs: Admissions are streams of their own. Promoting an Operator
	// records nothing.
	PromoteOperator struct {
		UserID   sharedkernel.ID
		Admitted bool
	}

	// DemoteOperator makes an Operator of the Realm an admitted User only.
	// Any Operator may demote any Operator, themselves included, but never
	// the last one.
	DemoteOperator struct {
		UserID sharedkernel.ID
	}
)

func (CreateRealm) isRealmCommand()     {}
func (NameRealm) isRealmCommand()       {}
func (RenameRealm) isRealmCommand()     {}
func (PromoteOperator) isRealmCommand() {}
func (DemoteOperator) isRealmCommand()  {}

type (
	// RealmEvent is a Realm's event.
	RealmEvent interface{ isRealmEvent() }

	// RealmCreated is recorded when the bootstrap run mode creates a Realm.
	// It has no actor.
	RealmCreated struct{}

	// RealmNamed is recorded when the redeemer of the bootstrap Invitation
	// names the Realm.
	RealmNamed struct {
		Name string `json:"name"`
	}

	// RealmRenamed is recorded when an Operator renames the Realm. The
	// Operator is the event's actor.
	RealmRenamed struct {
		Name string `json:"name"`
	}

	// RealmOperatorPromoted is recorded when a User becomes an Operator.
	RealmOperatorPromoted struct {
		UserID sharedkernel.ID `json:"userid"`
	}

	// RealmOperatorDemoted is recorded when an Operator is demoted. The
	// Operator who demoted them is the event's actor.
	RealmOperatorDemoted struct {
		UserID sharedkernel.ID `json:"userid"`
	}
)

func (RealmCreated) isRealmEvent()          {}
func (RealmNamed) isRealmEvent()            {}
func (RealmRenamed) isRealmEvent()          {}
func (RealmOperatorPromoted) isRealmEvent() {}
func (RealmOperatorDemoted) isRealmEvent()  {}

// Realm is the Realm Decider, in its Realm's scope (ADR-0030).
var Realm = decider.Decider[RealmState, RealmCommand, RealmEvent]{
	Decide: decideRealm,
	Evolve: evolveRealm,
}

func decideRealm(s RealmState, c RealmCommand) ([]RealmEvent, error) {
	if _, creating := c.(CreateRealm); creating {
		if s.Created {
			return nil, ErrRealmAlreadyCreated
		}

		return []RealmEvent{RealmCreated{}}, nil
	}

	if !s.Created {
		return nil, ErrRealmNotCreated
	}

	switch c := c.(type) {
	case NameRealm:
		name := strings.TrimSpace(c.Name)

		switch {
		case name == "":
			return nil, ErrRealmNameRequired
		case s.Name != "":
			return nil, ErrRealmAlreadyNamed
		}

		return []RealmEvent{RealmNamed{Name: name}}, nil
	case RenameRealm:
		name := strings.TrimSpace(c.Name)

		switch name {
		case "":
			return nil, ErrRealmNameRequired
		case s.Name:
			return nil, nil
		}

		return []RealmEvent{RealmRenamed{Name: name}}, nil
	case PromoteOperator:
		switch {
		case !c.Admitted:
			return nil, ErrNotAdmitted
		case s.IsOperator(c.UserID):
			return nil, nil
		}

		return []RealmEvent{RealmOperatorPromoted{UserID: c.UserID}}, nil
	case DemoteOperator:
		switch {
		case !s.IsOperator(c.UserID):
			return nil, ErrNotAnOperator
		case len(s.Operators) == 1:
			return nil, ErrLastOperator
		}

		return []RealmEvent{RealmOperatorDemoted(c)}, nil
	default:
		return nil, nil
	}
}

func evolveRealm(s RealmState, e decider.Envelope[RealmEvent]) RealmState {
	switch ev := e.Event.(type) {
	case RealmCreated:
		s.Created, s.CreatedAt = true, e.Time
	case RealmNamed:
		s.Name = ev.Name
	case RealmRenamed:
		s.Name = ev.Name
	case RealmOperatorPromoted:
		s.Operators = append(slices.Clone(s.Operators), ev.UserID)

		promoted := make(map[sharedkernel.ID]time.Time, len(s.PromotedAt)+1)
		for user, at := range s.PromotedAt {
			promoted[user] = at
		}

		promoted[ev.UserID] = e.Time
		s.PromotedAt = promoted
	case RealmOperatorDemoted:
		s.Operators = slices.DeleteFunc(slices.Clone(s.Operators),
			func(user sharedkernel.ID) bool { return user == ev.UserID })

		promoted := make(map[sharedkernel.ID]time.Time, len(s.PromotedAt))
		for user, at := range s.PromotedAt {
			if user != ev.UserID {
				promoted[user] = at
			}
		}

		s.PromotedAt = promoted
	}

	return s
}
