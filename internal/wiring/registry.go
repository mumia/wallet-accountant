package wiring

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	householdspg "github.com/mumia/wallet-accountant/internal/households/adapters/postgres"
	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	ingestionpg "github.com/mumia/wallet-accountant/internal/ingestion/adapters/postgres"
	ingestionapp "github.com/mumia/wallet-accountant/internal/ingestion/app"
	ledgerpg "github.com/mumia/wallet-accountant/internal/ledger/adapters/postgres"
	ledgerapp "github.com/mumia/wallet-accountant/internal/ledger/app"
	planningpg "github.com/mumia/wallet-accountant/internal/planning/adapters/postgres"
	planningapp "github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/platform/forwarding"
)

// NewUsers builds the Households Users service on pool, which connects as
// wa_app. now is the clock its transactions read and that judges Invitation
// expiry, time.Now outside tests.
func NewUsers(pool *pgxpool.Pool, now func() time.Time) *householdsapp.Users {
	return householdsapp.NewUsers(eventstore.NewStore(pool, eventstore.WithClock(now)),
		householdsapp.UserAggregates{
			Invitations:   householdsapp.NewInvitationAggregate(householdspg.InvitationFolds{}),
			Users:         householdsapp.NewUserAggregate(householdspg.UserFolds{}),
			Households:    householdsapp.NewHouseholdAggregate(householdspg.HouseholdFolds{}),
			Realms:        householdsapp.NewRealmAggregate(householdspg.RealmFolds{}),
			Admissions:    householdsapp.NewAdmissionAggregate(householdspg.AdmissionFolds{}),
			Notifications: householdsapp.NewNotificationAggregate(householdspg.NotificationFolds{}),
		},
		householdspg.Lookups{},
		householdspg.RealmLookups{},
		now,
	)
}

// NewInvitationAccounts builds the Households InvitationAccounts service on
// pool, which connects as wa_app. provisioner creates identities at issuer,
// the OpenID Connect issuer whose tokens the API accepts, and now is the
// clock that judges Invitation expiry.
func NewInvitationAccounts(pool *pgxpool.Pool, provisioner householdsapp.IdentityProvisioner, issuer string,
	now func() time.Time,
) *householdsapp.InvitationAccounts {
	return householdsapp.NewInvitationAccounts(eventstore.NewStore(pool, eventstore.WithClock(now)),
		householdsapp.NewInvitationAggregate(householdspg.InvitationFolds{}), householdspg.Lookups{},
		provisioner, issuer, now)
}

// NewUnusedIdentities builds the worker's households.unused-identities sweep
// on pool, which connects as wa_app. provisioner and issuer are those
// NewInvitationAccounts gets, and now is the clock that judges how old a
// claim is.
func NewUnusedIdentities(pool *pgxpool.Pool, provisioner householdsapp.IdentityProvisioner, issuer string,
	now func() time.Time,
) *householdsapp.UnusedIdentities {
	return householdsapp.NewUnusedIdentities(eventstore.NewStore(pool, eventstore.WithClock(now)),
		householdsapp.NewInvitationAggregate(householdspg.InvitationFolds{}), householdspg.Lookups{},
		provisioner, issuer, now)
}

// NewRealms builds the Households Realms service, which the bootstrap run
// mode creates Realms with and the API lists, reads and renames them, and
// manages their Admissions and Operators with,
// on pool, which connects as wa_app. now is the clock bootstrap codes
// expire by.
func NewRealms(pool *pgxpool.Pool, now func() time.Time) *householdsapp.Realms {
	return householdsapp.NewRealms(eventstore.NewStore(pool, eventstore.WithClock(now)),
		householdsapp.NewRealmAggregate(householdspg.RealmFolds{}),
		householdsapp.RealmAggregates{
			Invitations:   householdsapp.NewInvitationAggregate(householdspg.InvitationFolds{}),
			Notifications: householdsapp.NewNotificationAggregate(householdspg.NotificationFolds{}),
			Admissions:    householdsapp.NewAdmissionAggregate(householdspg.AdmissionFolds{}),
			Households:    householdsapp.NewHouseholdAggregate(householdspg.HouseholdFolds{}),
		},
		householdspg.Lookups{},
		householdspg.RealmLookups{},
		householdspg.HouseholdLookups{},
		now,
	)
}

// Contexts are the bounded contexts' application services, built on one
// wa_app pool.
type Contexts struct {
	Users *householdsapp.Users
	// Realms lists, reads and renames the caller's Realms.
	Realms     *householdsapp.Realms
	Households *householdsapp.Households
	Categories *ledgerapp.Categories
	Accounts   *ledgerapp.Accounts
	// Connections checks Accounts through the Ledger.
	Connections *ingestionapp.Connections
	// Transactions lists Accounts' Transactions, with their Match badge read
	// through Planning, records Opening balances, and recategorises and
	// reverses Transactions, returning reversed Imported transactions to
	// pending through Ingestion.
	Transactions *ledgerapp.Transactions
	// StatementImports records the first import's Opening balance through
	// the Ledger.
	StatementImports     *ingestionapp.StatementImports
	ImportedTransactions *ingestionapp.ImportedTransactions
	// Rules checks Accounts and reads Categories through the Ledger, and
	// applying one recategorises through it.
	Rules *ingestionapp.Rules
	// RuleApplications undoes through the Ledger.
	RuleApplications *ingestionapp.RuleApplications
	// Months shows and closes Accounts' months, reading unresolved Imported
	// transactions and Balance checks through Ingestion.
	Months        *ledgerapp.Months
	Notifications *householdsapp.Notifications
	// Invitations issues and lists Invitations to a Household.
	Invitations *householdsapp.Invitations
	// Budgets reads the Category tree through the Ledger and the Base
	// currency through Households.
	Budgets *planningapp.Budgets
	// ScheduledTransactions reads Accounts, the Category tree and
	// Matching's candidates through the Ledger.
	ScheduledTransactions *planningapp.ScheduledTransactions
	// Forecasts reads Accounts and their balances through the Ledger, the
	// Base currency through Households and pending rows through Ingestion.
	Forecasts *planningapp.Forecasts
	// MissingPayments is the worker's planning.missing-payments sweep: it
	// runs in each Household through Households, reads Scheduled
	// transactions as ScheduledTransactions does, and raises Households
	// Notifications.
	MissingPayments *planningapp.MissingPayments
}

// NewContexts builds every bounded context's application services on pool,
// which connects as wa_app, wiring each cross-context port. now is the
// clock their transactions read (tx.Now), time.Now outside tests.
func NewContexts(pool *pgxpool.Pool, now func() time.Time) Contexts {
	store := eventstore.NewStore(pool, eventstore.WithClock(now))

	// Households seeds Internal Categories through the Ledger, and the Ledger
	// runs its requests through Households' request transaction.
	categories := &ledgerapp.Categories{}
	households := householdsapp.NewHouseholds(store,
		householdsapp.NewHouseholdAggregate(householdspg.HouseholdFolds{}),
		householdspg.Lookups{},
		householdspg.RealmLookups{},
		householdspg.HouseholdLookups{},
		categories,
	)
	*categories = *ledgerapp.NewCategories(households,
		ledgerapp.NewCategoryAggregate(ledgerpg.CategoryFolds{}),
		ledgerpg.CategoryReader{},
	)

	// Accepting books through the Ledger, and reversing returns Imported
	// transactions to pending through Ingestion: imported is filled in once
	// the Ledger port exists.
	imported := &ingestionapp.ImportedTransactions{}
	accountAggregate := ledgerapp.NewAccountAggregate(ledgerpg.AccountFolds{})
	transactions := ledgerapp.NewTransactions(households, accountAggregate,
		ledgerapp.NewTransactionAggregate(ledgerpg.TransactionFolds{}),
		ledgerapp.NewCategoryAggregate(ledgerpg.CategoryFolds{}), ledgerapp.NewMatchAggregate(ledgerpg.MatchFolds{}),
		ledgerpg.TransactionReader{}, ledgerpg.CategoryReader{}, ledgerIngestion{imported: imported},
		ledgerPlanning{matches: planningapp.NewOccurrenceMatches(planningpg.ScheduledTransactionReader{})})
	accounts := ledgerapp.NewAccounts(households, accountAggregate, ledgerpg.AccountReader{},
		ledgerIngestion{imported: imported}, transactions)
	months := ledgerapp.NewMonths(households, accountAggregate, ledgerIngestion{imported: imported},
		ledgerpg.MonthReader{})
	connections := ingestionapp.NewConnectionAggregate(ingestionpg.ConnectionFolds{})
	ledger := ingestionLedger{accounts: accounts, transactions: transactions, months: months, categories: categories}
	rows := ingestionapp.NewImportedTransactionAggregate(ingestionpg.ImportedTransactionFolds{})
	statementImports := ingestionapp.NewStatementImportAggregate(ingestionpg.StatementImportFolds{})
	*imported = *ingestionapp.NewImportedTransactions(households, accounts, ledger, ledger, rows,
		ingestionpg.ImportedTransactionReader{}, ingestionpg.RuleReader{}, statementImports,
		ingestionpg.StatementImportReader{})
	ruleApplications := ingestionapp.NewRuleApplicationAggregate(ingestionpg.RuleApplicationFolds{})
	planning := planningLedger{categories: categories, accounts: accounts, transactions: transactions}
	scheduled := planningapp.NewScheduledTransactions(households, planning, planning, planning,
		planningapp.NewScheduledTransactionAggregate(planningpg.ScheduledTransactionFolds{}),
		planningpg.ScheduledTransactionReader{})

	return Contexts{
		Users:        NewUsers(pool, now),
		Realms:       NewRealms(pool, now),
		Households:   households,
		Categories:   categories,
		Accounts:     accounts,
		Transactions: transactions,
		Connections:  ingestionapp.NewConnections(households, accounts, ledger, connections, ingestionpg.ConnectionReader{}),
		StatementImports: ingestionapp.NewStatementImports(households, ledger, connections, statementImports, rows,
			ingestionpg.StatementImportReader{}),
		ImportedTransactions: imported,
		Rules: ingestionapp.NewRules(households, accounts, ledger, ledger,
			ingestionapp.NewRuleAggregate(ingestionpg.RuleFolds{}), ingestionpg.RuleReader{}, rows,
			ingestionpg.ImportedTransactionReader{}, ruleApplications),
		RuleApplications: ingestionapp.NewRuleApplications(households, ledger, ledger, rows,
			ingestionpg.ImportedTransactionReader{}, ingestionpg.RuleReader{}, ruleApplications,
			ingestionpg.RuleApplicationReader{}),
		Months: months,
		Notifications: householdsapp.NewNotifications(households,
			householdsapp.NewNotificationAggregate(householdspg.NotificationFolds{}), householdspg.NotificationReader{}),
		Invitations: householdsapp.NewInvitations(households,
			householdsapp.NewInvitationAggregate(householdspg.InvitationFolds{}), householdspg.InvitationReader{}),
		Budgets: planningapp.NewBudgets(households, planning, households,
			planningapp.NewBudgetAggregate(planningpg.BudgetFolds{}), planningpg.BudgetReader{}, planningpg.Actuals{}),
		ScheduledTransactions: scheduled,
		Forecasts:             planningapp.NewForecasts(scheduled, households, planningIngestion{imported: imported}),
		MissingPayments: planningapp.NewMissingPayments(households, scheduled, planningNotifier{
			raiser: householdsapp.NewNotificationRaiser(
				householdsapp.NewNotificationAggregate(householdspg.NotificationFolds{})),
		}),
	}
}

// handlers lists every deferred event handler the worker runs. Each bounded
// context adds its Watermill handlers here.
func handlers() []forwarding.Handler {
	return []forwarding.Handler{
		suspectedDuplicatesNotifier(),
		membershipNotifier(),
		budgetActuals(),
		budgetMerge(),
		occurrenceUnmatch(),
	}
}

// rebuildTargets lists every aggregate whose folds the rebuild run mode
// rebuilds. Each bounded context adds its aggregates here.
func rebuildTargets() []eventstore.RebuildTarget {
	return []eventstore.RebuildTarget{
		// The Realm first: the registry row it writes is what every other
		// row of the Realm refers to; then the Household, which every
		// Household row refers to.
		householdsapp.NewRealmAggregate(householdspg.RealmFolds{}).RebuildTarget(),
		householdsapp.NewAdmissionAggregate(householdspg.AdmissionFolds{}).RebuildTarget(),
		householdsapp.NewHouseholdAggregate(householdspg.HouseholdFolds{}).RebuildTarget(),
		householdsapp.NewInvitationAggregate(householdspg.InvitationFolds{}).RebuildTarget(),
		householdsapp.NewUserAggregate(householdspg.UserFolds{}).RebuildTarget(),
		ledgerapp.NewCategoryAggregate(ledgerpg.CategoryFolds{}).RebuildTarget(),
		ledgerapp.NewAccountAggregate(ledgerpg.AccountFolds{}).RebuildTarget(),
		ingestionapp.NewConnectionAggregate(ingestionpg.ConnectionFolds{}).RebuildTarget(),
		ledgerapp.NewTransactionAggregate(ledgerpg.TransactionFolds{}).RebuildTarget(),
		ledgerapp.NewMatchAggregate(ledgerpg.MatchFolds{}).RebuildTarget(),
		ingestionapp.NewStatementImportAggregate(ingestionpg.StatementImportFolds{}).RebuildTarget(),
		ingestionapp.NewImportedTransactionAggregate(ingestionpg.ImportedTransactionFolds{}).RebuildTarget(),
		ingestionapp.NewRuleAggregate(ingestionpg.RuleFolds{}).RebuildTarget(),
		ingestionapp.NewRuleApplicationAggregate(ingestionpg.RuleApplicationFolds{}).RebuildTarget(),
		householdsapp.NewNotificationAggregate(householdspg.NotificationFolds{}).RebuildTarget(),
		planningapp.NewBudgetAggregate(planningpg.BudgetFolds{}).RebuildTarget(),
		planningapp.NewScheduledTransactionAggregate(planningpg.ScheduledTransactionFolds{}).RebuildTarget(),
	}
}

// ConsumerGroups names the consumer group of every deferred handler, for
// tests that drain pending events.
func ConsumerGroups() []string {
	hs := handlers()
	groups := make([]string, 0, len(hs))

	for _, h := range hs {
		groups = append(groups, h.Name)
	}

	return groups
}
