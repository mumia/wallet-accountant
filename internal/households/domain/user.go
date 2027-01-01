package domain

import (
	"errors"
	"strings"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider"
)

var (
	// ErrUserAlreadyRegistered is returned for registering a User twice.
	ErrUserAlreadyRegistered = errors.New("user already registered")
	// ErrDisplayNameRequired is returned for a blank display name.
	ErrDisplayNameRequired = errors.New("display name required")
	// ErrUserNotRegistered is returned for renaming a User who was never
	// registered.
	ErrUserNotRegistered = errors.New("user not registered")
)

// UserState is a User's fold.
type UserState struct {
	Registered   bool
	Issuer       string
	Subject      string
	InvitationID sharedkernel.ID
	// DisplayName is what other members see; empty for a User who
	// registered before display names existed and hasn't set one.
	DisplayName string
}

type (
	// UserCommand is a command to a User.
	UserCommand interface{ isUserCommand() }

	// RegisterUser registers the OIDC identity as a User, with the
	// Invitation it redeemed first and the display name it chose. What the
	// User may do comes from their Admissions, not the User (ADR-0030).
	RegisterUser struct {
		Issuer       string
		Subject      string
		InvitationID sharedkernel.ID
		DisplayName  string
	}

	// RenameUser changes the User's display name, or sets one for a User
	// who registered before display names existed. The same name again
	// records nothing.
	RenameUser struct {
		DisplayName string
	}
)

func (RegisterUser) isUserCommand() {}
func (RenameUser) isUserCommand()   {}

type (
	// UserEvent is a User's event.
	UserEvent interface{ isUserEvent() }

	// UserRegistered is recorded when an identity becomes a User by
	// redeeming an Invitation.
	UserRegistered struct {
		Issuer       string          `json:"issuer"`
		Subject      string          `json:"subject"`
		InvitationID sharedkernel.ID `json:"invitationid"`
		// DisplayName is absent on events recorded before display names
		// existed.
		DisplayName string `json:"displayname,omitempty"`
	}

	// UserRenamed is recorded when a User changes their display name.
	UserRenamed struct {
		DisplayName string `json:"displayname"`
	}
)

func (UserRegistered) isUserEvent() {}
func (UserRenamed) isUserEvent()    {}

// User is the User Decider (instance scope, ADR-0017).
var User = decider.Decider[UserState, UserCommand, UserEvent]{
	Decide: decideUser,
	Evolve: evolveUser,
}

// NormalizeDisplayName trims a display name as a User's is stored, or
// returns ErrDisplayNameRequired for one of only spaces.
func NormalizeDisplayName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ErrDisplayNameRequired
	}

	return name, nil
}

func decideUser(s UserState, c UserCommand) ([]UserEvent, error) {
	switch c := c.(type) {
	case RegisterUser:
		if s.Registered {
			return nil, ErrUserAlreadyRegistered
		}

		name, err := NormalizeDisplayName(c.DisplayName)
		if err != nil {
			return nil, err
		}

		c.DisplayName = name

		return []UserEvent{UserRegistered(c)}, nil
	case RenameUser:
		if !s.Registered {
			return nil, ErrUserNotRegistered
		}

		name, err := NormalizeDisplayName(c.DisplayName)
		if err != nil {
			return nil, err
		}

		if name == s.DisplayName {
			return nil, nil
		}

		return []UserEvent{UserRenamed{DisplayName: name}}, nil
	default:
		return nil, nil
	}
}

func evolveUser(s UserState, e decider.Envelope[UserEvent]) UserState {
	switch ev := e.Event.(type) {
	case UserRegistered:
		s.Registered = true
		s.Issuer, s.Subject, s.InvitationID = ev.Issuer, ev.Subject, ev.InvitationID
		s.DisplayName = ev.DisplayName
	case UserRenamed:
		s.DisplayName = ev.DisplayName
	}

	return s
}
