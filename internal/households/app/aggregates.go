package app

import (
	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
)

// Stream types and event types of the Households aggregates (ADR-0015,
// ADR-0017).
const (
	Source = "/households"

	InvitationStreamType   = "households.invitation"
	InvitationIssuedType   = "io.walletaccountant.households.invitation.issued.v1"
	InvitationReissuedType = "io.walletaccountant.households.invitation.reissued.v1"
	InvitationRedeemedType = "io.walletaccountant.households.invitation.redeemed.v1"
	InvitationRevokedType  = "io.walletaccountant.households.invitation.revoked.v1"
	InvitationClaimedType  = "io.walletaccountant.households.invitation.claimed.v1"
	// InvitationClaimReleasedType is for a claim given up because its
	// identity could not be created (ADR-0031).
	InvitationClaimReleasedType = "io.walletaccountant.households.invitation.claimreleased.v1"
	// InvitationIdentityDeletedType is for the identity of a claim that is
	// gone from the OpenID Connect provider (ADR-0031).
	InvitationIdentityDeletedType = "io.walletaccountant.households.invitation.identitydeleted.v1"

	UserStreamType     = "households.user"
	UserRegisteredType = "io.walletaccountant.households.user.registered.v1"
	UserRenamedType    = "io.walletaccountant.households.user.renamed.v1"

	HouseholdStreamType        = "households.household"
	HouseholdCreatedType       = "io.walletaccountant.households.household.created.v1"
	HouseholdMemberAddedType   = "io.walletaccountant.households.household.memberadded.v1"
	HouseholdMemberRemovedType = "io.walletaccountant.households.household.memberremoved.v1"

	RealmStreamType           = "households.realm"
	RealmCreatedType          = "io.walletaccountant.households.realm.created.v1"
	RealmNamedType            = "io.walletaccountant.households.realm.named.v1"
	RealmRenamedType          = "io.walletaccountant.households.realm.renamed.v1"
	RealmOperatorPromotedType = "io.walletaccountant.households.realm.operatorpromoted.v1"
	RealmOperatorDemotedType  = "io.walletaccountant.households.realm.operatordemoted.v1"
	AdmissionStreamType       = "households.admission"
	AdmissionGrantedType      = "io.walletaccountant.households.admission.granted.v1"
	AdmissionRevokedType      = "io.walletaccountant.households.admission.revoked.v1"

	NotificationStreamType = "households.notification"
	NotificationRaisedType = "io.walletaccountant.households.notification.raised.v1"
	NotificationReadType   = "io.walletaccountant.households.notification.read.v1"
)

// NotificationAggregate is the Notification Decider wired to the runtime.
type NotificationAggregate = eventstore.Aggregate[domain.NotificationState, domain.NotificationCommand, domain.NotificationEvent]

// NewNotificationAggregate wires the Notification Decider to its fold store.
func NewNotificationAggregate(folds eventstore.FoldStore[domain.NotificationState]) NotificationAggregate {
	codec := eventstore.NewCodec[domain.NotificationEvent](Source)
	eventstore.Register[domain.NotificationEvent, domain.NotificationRaised](codec, NotificationRaisedType)
	eventstore.Register[domain.NotificationEvent, domain.NotificationRead](codec, NotificationReadType)

	return NotificationAggregate{
		StreamType:        NotificationStreamType,
		Decider:           domain.Notification,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 1,
	}
}

type (
	// InvitationAggregate is the Invitation Decider wired to the runtime.
	InvitationAggregate = eventstore.Aggregate[domain.InvitationState, domain.InvitationCommand, domain.InvitationEvent]
	// UserAggregate is the User Decider wired to the runtime.
	UserAggregate = eventstore.Aggregate[domain.UserState, domain.UserCommand, domain.UserEvent]
	// HouseholdAggregate is the Household Decider wired to the runtime.
	HouseholdAggregate = eventstore.Aggregate[domain.HouseholdState, domain.HouseholdCommand, domain.HouseholdEvent]
	// RealmAggregate is the Realm Decider wired to the runtime.
	RealmAggregate = eventstore.Aggregate[domain.RealmState, domain.RealmCommand, domain.RealmEvent]
	// AdmissionAggregate is the Admission Decider wired to the runtime.
	AdmissionAggregate = eventstore.Aggregate[domain.AdmissionState, domain.AdmissionCommand, domain.AdmissionEvent]
)

// NewRealmAggregate wires the Realm Decider to its fold store.
func NewRealmAggregate(folds eventstore.FoldStore[domain.RealmState]) RealmAggregate {
	codec := eventstore.NewCodec[domain.RealmEvent](Source)
	eventstore.Register[domain.RealmEvent, domain.RealmCreated](codec, RealmCreatedType)
	eventstore.Register[domain.RealmEvent, domain.RealmNamed](codec, RealmNamedType)
	eventstore.Register[domain.RealmEvent, domain.RealmRenamed](codec, RealmRenamedType)
	eventstore.Register[domain.RealmEvent, domain.RealmOperatorPromoted](codec, RealmOperatorPromotedType)
	eventstore.Register[domain.RealmEvent, domain.RealmOperatorDemoted](codec, RealmOperatorDemotedType)

	return RealmAggregate{
		StreamType:        RealmStreamType,
		Decider:           domain.Realm,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 1,
	}
}

// NewAdmissionAggregate wires the Admission Decider to its fold store.
func NewAdmissionAggregate(folds eventstore.FoldStore[domain.AdmissionState]) AdmissionAggregate {
	codec := eventstore.NewCodec[domain.AdmissionEvent](Source)
	eventstore.Register[domain.AdmissionEvent, domain.AdmissionGranted](codec, AdmissionGrantedType)
	eventstore.Register[domain.AdmissionEvent, domain.AdmissionRevoked](codec, AdmissionRevokedType)

	return AdmissionAggregate{
		StreamType:        AdmissionStreamType,
		Decider:           domain.Admission,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 1,
	}
}

// NewInvitationAggregate wires the Invitation Decider to its fold store.
func NewInvitationAggregate(folds eventstore.FoldStore[domain.InvitationState]) InvitationAggregate {
	codec := eventstore.NewCodec[domain.InvitationEvent](Source)
	eventstore.Register[domain.InvitationEvent, domain.InvitationIssued](codec, InvitationIssuedType)
	eventstore.Register[domain.InvitationEvent, domain.InvitationReissued](codec, InvitationReissuedType)
	eventstore.Register[domain.InvitationEvent, domain.InvitationRedeemed](codec, InvitationRedeemedType)
	eventstore.Register[domain.InvitationEvent, domain.InvitationRevoked](codec, InvitationRevokedType)
	eventstore.Register[domain.InvitationEvent, domain.InvitationClaimed](codec, InvitationClaimedType)
	eventstore.Register[domain.InvitationEvent, domain.InvitationClaimReleased](codec, InvitationClaimReleasedType)
	eventstore.Register[domain.InvitationEvent, domain.InvitationIdentityDeleted](codec, InvitationIdentityDeletedType)

	return InvitationAggregate{
		StreamType:        InvitationStreamType,
		Decider:           domain.Invitation,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 3, // 2: the claim; 3: its time, and superseded claims
	}
}

// NewUserAggregate wires the User Decider to its fold store.
func NewUserAggregate(folds eventstore.FoldStore[domain.UserState]) UserAggregate {
	codec := eventstore.NewCodec[domain.UserEvent](Source)
	eventstore.Register[domain.UserEvent, domain.UserRegistered](codec, UserRegisteredType)
	eventstore.Register[domain.UserEvent, domain.UserRenamed](codec, UserRenamedType)

	return UserAggregate{
		StreamType:        UserStreamType,
		Decider:           domain.User,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 2, // 2: display name
	}
}

// NewHouseholdAggregate wires the Household Decider to its fold store.
func NewHouseholdAggregate(folds eventstore.FoldStore[domain.HouseholdState]) HouseholdAggregate {
	codec := eventstore.NewCodec[domain.HouseholdEvent](Source)
	eventstore.Register[domain.HouseholdEvent, domain.HouseholdCreated](codec, HouseholdCreatedType)
	eventstore.Register[domain.HouseholdEvent, domain.HouseholdMemberAdded](codec, HouseholdMemberAddedType)
	eventstore.Register[domain.HouseholdEvent, domain.HouseholdMemberRemoved](codec, HouseholdMemberRemovedType)

	return HouseholdAggregate{
		StreamType:        HouseholdStreamType,
		Decider:           domain.Household,
		Codec:             codec,
		Folds:             folds,
		FoldSchemaVersion: 1,
	}
}
