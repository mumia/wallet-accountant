package domain_test

import (
	"testing"

	"github.com/mumia/wallet-accountant/internal/households/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

var (
	ana = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000a1")
	bea = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000b1")
)

func TestCreatingARealm(t *testing.T) {
	t.Parallel()

	givenRealm(t).When(domain.CreateRealm{}).Then(domain.RealmCreated{})
}

func TestARealmIsCreatedOnce(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}).
		When(domain.CreateRealm{}).
		ThenError(domain.ErrRealmAlreadyCreated)
}

func TestNamingARealmTrimsTheName(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}).
		When(domain.NameRealm{Name: "  The Silvas \t"}).
		Then(domain.RealmNamed{Name: "The Silvas"})
}

func TestARealmNeedsANameThatIsNotBlank(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}).
		When(domain.NameRealm{Name: " \t "}).
		ThenError(domain.ErrRealmNameRequired)
}

func TestARealmIsNamedOnce(t *testing.T) {
	t.Parallel()

	// Renaming is its own command (ticket 03); naming is the bootstrap
	// redemption's, once.
	givenRealm(t, domain.RealmCreated{}, domain.RealmNamed{Name: "The Silvas"}).
		When(domain.NameRealm{Name: "The Costas"}).
		ThenError(domain.ErrRealmAlreadyNamed)
}

func TestRenamingARealmTrimsTheName(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}, domain.RealmNamed{Name: "The Silvas"}).
		When(domain.RenameRealm{Name: "  The Costas \t"}).
		Then(domain.RealmRenamed{Name: "The Costas"})
}

func TestRenamingARealmRefusesABlankName(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}, domain.RealmNamed{Name: "The Silvas"}).
		When(domain.RenameRealm{Name: " \t "}).
		ThenError(domain.ErrRealmNameRequired)
}

func TestRenamingARealmToItsNameRecordsNothing(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}, domain.RealmNamed{Name: "The Silvas"}).
		When(domain.RenameRealm{Name: " The Silvas "}).
		Then()
}

func TestARenamedRealmHasItsNewName(t *testing.T) {
	t.Parallel()

	s := givenRealm(t, domain.RealmCreated{}, domain.RealmNamed{Name: "The Silvas"},
		domain.RealmRenamed{Name: "The Costas"}).State()

	if s.Name != "The Costas" {
		t.Errorf("name = %q, want The Costas", s.Name)
	}
}

func TestARealmThatWasNeverCreatedCantBeRenamed(t *testing.T) {
	t.Parallel()

	givenRealm(t).
		When(domain.RenameRealm{Name: "The Silvas"}).
		ThenError(domain.ErrRealmNotCreated)
}

func TestARealmThatWasNeverCreatedCantBeNamed(t *testing.T) {
	t.Parallel()

	givenRealm(t).
		When(domain.NameRealm{Name: "The Silvas"}).
		ThenError(domain.ErrRealmNotCreated)
}

func TestPromotingAnAdmittedUserToOperator(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}).
		When(domain.PromoteOperator{UserID: ana, Admitted: true}).
		Then(domain.RealmOperatorPromoted{UserID: ana})
}

func TestPromotingNeedsAnAdmission(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}).
		When(domain.PromoteOperator{UserID: ana}).
		ThenError(domain.ErrNotAdmitted)
}

func TestPromotingAnOperatorAgainRecordsNothing(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}, domain.RealmOperatorPromoted{UserID: ana}).
		When(domain.PromoteOperator{UserID: ana, Admitted: true}).
		Then()
}

func TestTheRealmHoldsItsOperators(t *testing.T) {
	t.Parallel()

	s := givenRealm(t, domain.RealmCreated{}, domain.RealmNamed{Name: "The Silvas"},
		domain.RealmOperatorPromoted{UserID: ana}, domain.RealmOperatorPromoted{UserID: bea}).State()

	if !s.Created || s.Name != "The Silvas" || !s.IsOperator(ana) || !s.IsOperator(bea) || len(s.Operators) != 2 {
		t.Errorf("state = %+v, want the named Realm with Ana and Bea as Operators", s)
	}

	if s.IsOperator(sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000c1")) {
		t.Error("someone never promoted is an Operator")
	}
}

func TestDemotingAnOperator(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}, domain.RealmOperatorPromoted{UserID: ana},
		domain.RealmOperatorPromoted{UserID: bea}).
		When(domain.DemoteOperator{UserID: ana}).
		Then(domain.RealmOperatorDemoted{UserID: ana})
}

func TestTheLastOperatorCantBeDemoted(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}, domain.RealmOperatorPromoted{UserID: ana},
		domain.RealmOperatorPromoted{UserID: bea}, domain.RealmOperatorDemoted{UserID: bea}).
		When(domain.DemoteOperator{UserID: ana}).
		ThenError(domain.ErrLastOperator)
}

func TestDemotingSomeoneWhoIsNotAnOperatorIsRefused(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}, domain.RealmOperatorPromoted{UserID: ana}).
		When(domain.DemoteOperator{UserID: bea}).
		ThenError(domain.ErrNotAnOperator)
}

func TestADemotedOperatorIsNoLongerOne(t *testing.T) {
	t.Parallel()

	s := givenRealm(t, domain.RealmCreated{}, domain.RealmOperatorPromoted{UserID: ana},
		domain.RealmOperatorPromoted{UserID: bea}, domain.RealmOperatorDemoted{UserID: ana}).State()

	if s.IsOperator(ana) || !s.IsOperator(bea) || len(s.Operators) != 1 {
		t.Errorf("state = %+v, want Bea as the only Operator", s)
	}

	if _, ok := s.PromotedAt[ana]; ok {
		t.Error("the demoted Operator still has a promotion time")
	}
}

func TestADemotedOperatorCanBePromotedAgain(t *testing.T) {
	t.Parallel()

	givenRealm(t, domain.RealmCreated{}, domain.RealmOperatorPromoted{UserID: ana},
		domain.RealmOperatorPromoted{UserID: bea}, domain.RealmOperatorDemoted{UserID: ana}).
		When(domain.PromoteOperator{UserID: ana, Admitted: true}).
		Then(domain.RealmOperatorPromoted{UserID: ana})
}

func TestAdmittingAUser(t *testing.T) {
	t.Parallel()

	givenAdmission(t).
		When(domain.GrantAdmission{UserID: ana}).
		Then(domain.AdmissionGranted{UserID: ana})
}

func TestGrantingAnAdmissionTwiceIsRefused(t *testing.T) {
	t.Parallel()

	givenAdmission(t, domain.AdmissionGranted{UserID: ana}).
		When(domain.GrantAdmission{UserID: ana}).
		ThenError(domain.ErrAlreadyAdmitted)
}

func TestRevokingAnAdmission(t *testing.T) {
	t.Parallel()

	givenAdmission(t, domain.AdmissionGranted{UserID: ana}).
		When(domain.RevokeAdmission{}).
		Then(domain.AdmissionRevoked{UserID: ana})
}

func TestRevokingAnAdmissionTwiceIsRefused(t *testing.T) {
	t.Parallel()

	givenAdmission(t, domain.AdmissionGranted{UserID: ana}, domain.AdmissionRevoked{UserID: ana}).
		When(domain.RevokeAdmission{}).
		ThenError(domain.ErrNotAdmitted)
}

func TestRevokingAnAdmissionThatWasNeverGrantedIsRefused(t *testing.T) {
	t.Parallel()

	givenAdmission(t).When(domain.RevokeAdmission{}).ThenError(domain.ErrNotAdmitted)
}

// An Operator must be demoted before their Admission can be revoked
// (ADR-0030).
func TestAnOperatorsAdmissionIsNotRevoked(t *testing.T) {
	t.Parallel()

	givenAdmission(t, domain.AdmissionGranted{UserID: ana}).
		When(domain.RevokeAdmission{Operator: true}).
		ThenError(domain.ErrOperatorAdmission)
}

// A revoked Admission is granted again by redeeming a new code.
func TestARevokedAdmissionCanBeGrantedAgain(t *testing.T) {
	t.Parallel()

	givenAdmission(t, domain.AdmissionGranted{UserID: ana}, domain.AdmissionRevoked{UserID: ana}).
		When(domain.GrantAdmission{UserID: ana}).
		Then(domain.AdmissionGranted{UserID: ana})
}

func givenRealm(t *testing.T, past ...domain.RealmEvent,
) *decidertest.Scenario[domain.RealmState, domain.RealmCommand, domain.RealmEvent] {
	t.Helper()

	return decidertest.Given(t, domain.Realm, past...)
}

func givenAdmission(t *testing.T, past ...domain.AdmissionEvent,
) *decidertest.Scenario[domain.AdmissionState, domain.AdmissionCommand, domain.AdmissionEvent] {
	t.Helper()

	return decidertest.Given(t, domain.Admission, past...)
}
