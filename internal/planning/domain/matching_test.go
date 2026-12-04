package domain_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

var (
	groceries = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000c3")
	txA       = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000e1")
	txB       = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000e2")
	txC       = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000e3")
	stOne     = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000f1")
	stTwo     = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000f2")
)

// expectedSalary is 3000.00 ± 50.00 for Salary from ACME on the date, on
// the main Account, with a window of 5 days.
func expectedSalary(on string) domain.Expected {
	t := recordedSalaryTerm(on, "3000.00")
	t.Tolerance = *amount("50.00")

	return domain.Expected{AccountID: mainAccount, Date: date(on), Term: t, Window: 5}
}

// expectedTransfer is 500.00 moving from savings into the main Account on
// the date, exactly.
func expectedTransfer(on string) domain.Expected {
	return domain.Expected{AccountID: mainAccount, Date: date(on), Window: 5, Term: domain.Term{
		From: date(on), Amount: *amount("500.00"), CounterpartAccountID: new(savings),
		Recurrence: recurrence(domain.MonthlyRecurrence, 1, 1),
	}}
}

// paid is the salary as booked: 3000.00 in Salary from ACME on the date.
func paid(id sharedkernel.ID, on, value string) domain.Candidate {
	return domain.Candidate{
		TransactionID: id, AccountID: mainAccount, Amount: *amount(value), Date: date(on), CategoryID: salary,
		Party: "ACME",
	}
}

func TestACandidate(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		expected domain.Expected
		edit     func(*domain.Candidate)
		want     bool
	}{
		"exactly as expected":  {expectedSalary("2027-02-25"), func(*domain.Candidate) {}, true},
		"within the tolerance": {expectedSalary("2027-02-25"), func(c *domain.Candidate) { c.Amount = *amount("2950.00") }, true},
		"over the tolerance":   {expectedSalary("2027-02-25"), func(c *domain.Candidate) { c.Amount = *amount("3050.01") }, false},
		"the wrong sign":       {expectedSalary("2027-02-25"), func(c *domain.Candidate) { c.Amount = *amount("-3000.00") }, false},
		"N days early":         {expectedSalary("2027-02-25"), func(c *domain.Candidate) { c.Date = date("2027-02-20") }, true},
		"N+1 days late":        {expectedSalary("2027-02-25"), func(c *domain.Candidate) { c.Date = date("2027-03-03") }, false},
		"another Account":      {expectedSalary("2027-02-25"), func(c *domain.Candidate) { c.AccountID = savings }, false},
		"another Category, same Party, ignoring case and spaces": {
			expectedSalary("2027-02-25"),
			func(c *domain.Candidate) { c.CategoryID, c.Party = groceries, "  acme " },
			true,
		},
		"same Category, another Party": {expectedSalary("2027-02-25"), func(c *domain.Candidate) { c.Party = "Other" }, true},
		"neither the Category nor the Party": {
			expectedSalary("2027-02-25"),
			func(c *domain.Candidate) { c.CategoryID, c.Party = groceries, "Other" },
			false,
		},
		"a Party when the Scheduled transaction has none": {
			func() domain.Expected { e := expectedSalary("2027-02-25"); e.Term.Party = ""; return e }(),
			func(c *domain.Candidate) { c.CategoryID, c.Party = groceries, "" },
			false,
		},
		"a Transfer leg on the Account naming the Counterpart Account": {
			expectedTransfer("2027-02-01"),
			func(c *domain.Candidate) {
				c.Amount, c.Date, c.CounterpartAccountID = *amount("500.00"), date("2027-02-01"), savings
			},
			true,
		},
		"the opposite leg on the Counterpart Account": {
			expectedTransfer("2027-02-01"),
			func(c *domain.Candidate) {
				c.AccountID, c.Amount, c.Date, c.CounterpartAccountID = savings, *amount("-500.00"), date("2027-02-01"),
					mainAccount
			},
			true,
		},
		"a leg on the Counterpart Account with the same sign": {
			expectedTransfer("2027-02-01"),
			func(c *domain.Candidate) {
				c.AccountID, c.Amount, c.Date, c.CounterpartAccountID = savings, *amount("500.00"), date("2027-02-01"),
					mainAccount
			},
			false,
		},
		"a Transfer leg naming another Account": {
			expectedTransfer("2027-02-01"),
			func(c *domain.Candidate) {
				c.Amount, c.Date, c.CounterpartAccountID = *amount("500.00"), date("2027-02-01"), rent
			},
			false,
		},
		"a Category Transaction for a Scheduled Transfer": {
			expectedTransfer("2027-02-01"),
			func(c *domain.Candidate) { c.Amount, c.Date = *amount("500.00"), date("2027-02-01") },
			false,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := paid(txA, "2027-02-25", "3000.00")
			tt.edit(&c)

			if got := tt.expected.Accepts(c); got != tt.want {
				t.Errorf("Accepts = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSuggestions(t *testing.T) {
	t.Parallel()

	open := func(st sharedkernel.ID, e domain.Expected) domain.OpenOccurrence {
		return domain.OpenOccurrence{Key: domain.OccurrenceKey{ScheduledTransactionID: st, Date: e.Date}, Expected: e}
	}
	key := func(st sharedkernel.ID, on string) domain.OccurrenceKey {
		return domain.OccurrenceKey{ScheduledTransactionID: st, Date: date(on)}
	}

	tests := map[string]struct {
		open       []domain.OpenOccurrence
		candidates []domain.Candidate
		want       map[domain.OccurrenceKey]sharedkernel.ID
	}{
		"the closest date first": {
			open:       []domain.OpenOccurrence{open(stOne, expectedSalary("2027-02-25"))},
			candidates: []domain.Candidate{paid(txA, "2027-02-22", "3000.00"), paid(txB, "2027-02-26", "3000.00")},
			want:       map[domain.OccurrenceKey]sharedkernel.ID{key(stOne, "2027-02-25"): txB},
		},
		"then the closest amount": {
			open:       []domain.OpenOccurrence{open(stOne, expectedSalary("2027-02-25"))},
			candidates: []domain.Candidate{paid(txA, "2027-02-25", "2960.00"), paid(txB, "2027-02-25", "3010.00")},
			want:       map[domain.OccurrenceKey]sharedkernel.ID{key(stOne, "2027-02-25"): txB},
		},
		"then the Transaction ID": {
			open:       []domain.OpenOccurrence{open(stOne, expectedSalary("2027-02-25"))},
			candidates: []domain.Candidate{paid(txB, "2027-02-25", "3000.00"), paid(txA, "2027-02-25", "3000.00")},
			want:       map[domain.OccurrenceKey]sharedkernel.ID{key(stOne, "2027-02-25"): txA},
		},
		"two Occurrences competing for one Transaction: the closer one wins, the other takes the next": {
			open: []domain.OpenOccurrence{
				open(stOne, expectedSalary("2027-02-25")), open(stTwo, expectedSalary("2027-02-28")),
			},
			candidates: []domain.Candidate{paid(txA, "2027-02-27", "3000.00"), paid(txB, "2027-02-21", "3000.00")},
			want: map[domain.OccurrenceKey]sharedkernel.ID{
				key(stOne, "2027-02-25"): txB, key(stTwo, "2027-02-28"): txA,
			},
		},
		"one Transaction for two Occurrences: the other gets none": {
			open: []domain.OpenOccurrence{
				open(stOne, expectedSalary("2027-02-25")), open(stTwo, expectedSalary("2027-02-28")),
			},
			candidates: []domain.Candidate{paid(txA, "2027-02-26", "3000.00")},
			want:       map[domain.OccurrenceKey]sharedkernel.ID{key(stOne, "2027-02-25"): txA},
		},
		"no candidate": {
			open:       []domain.OpenOccurrence{open(stOne, expectedSalary("2027-02-25"))},
			candidates: []domain.Candidate{paid(txA, "2027-03-10", "3000.00")},
			want:       map[domain.OccurrenceKey]sharedkernel.ID{},
		},
		"a Transfer leg on either Account": {
			open: []domain.OpenOccurrence{open(stOne, expectedTransfer("2027-02-01"))},
			candidates: []domain.Candidate{{
				TransactionID: txC, AccountID: savings, Amount: *amount("-500.00"), Date: date("2027-02-02"),
				CounterpartAccountID: mainAccount,
			}},
			want: map[domain.OccurrenceKey]sharedkernel.ID{key(stOne, "2027-02-01"): txC},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := map[domain.OccurrenceKey]sharedkernel.ID{}
			for k, c := range domain.Suggest(tt.open, tt.candidates) {
				got[k] = c.TransactionID
			}

			if !maps.Equal(got, tt.want) {
				t.Errorf("suggestions = %v, want %v", got, tt.want)
			}
		})
	}
}

// given is the Scheduled transaction after the past events.
func given(t *testing.T, past ...domain.ScheduledTransactionEvent,
) *decidertest.Scenario[domain.ScheduledTransactionState, domain.ScheduledTransactionCommand,
	domain.ScheduledTransactionEvent] {
	t.Helper()

	return decidertest.Given(t, domain.ScheduledTransaction, past...)
}

// matchRefusal returns the reason err refuses an Occurrence command.
func matchRefusal(t *testing.T, err error) domain.MatchRefusal {
	t.Helper()

	invalid, ok := errors.AsType[*domain.InvalidOccurrenceMatchError](err)
	if !ok {
		t.Fatalf("err = %v, want an invalid occurrence match", err)
	}

	return invalid.Reason
}

// salaryMatch Matches the salary dated on to the Transaction booked as
// paid.
func salaryMatch(on string, id sharedkernel.ID) domain.MatchOccurrence {
	return domain.MatchOccurrence{Date: date(on), TransactionID: id, Rows: []domain.Candidate{paid(id, on, "3000.00")}}
}

func TestMatchingAnOccurrence(t *testing.T) {
	t.Parallel()

	given(t, salaryCreated()).
		When(salaryMatch("2027-02-25", txA)).
		Then(domain.OccurrenceMatched{Date: date("2027-02-25"), TransactionID: txA})

	// Matching it again to the same Transaction records nothing.
	given(t, salaryCreated(),
		domain.OccurrenceMatched{Date: date("2027-02-25"), TransactionID: txA}).
		When(salaryMatch("2027-02-25", txA)).Then()

	matched := given(t, salaryCreated(),
		domain.OccurrenceMatched{Date: date("2027-02-25"), TransactionID: txA}).State()

	if st := matched.StateOf(date("2027-02-25"), date("2027-03-10")); st != domain.StateMatched || !matched.EverSettled {
		t.Errorf("state = %s, ever settled = %v", st, matched.EverSettled)
	}
}

func TestAMatchIsRefused(t *testing.T) {
	t.Parallel()

	matchedA := domain.OccurrenceMatched{Date: date("2027-02-25"), TransactionID: txA}
	skipped := domain.OccurrenceSkipped{Date: date("2027-02-25")}

	tests := map[string]struct {
		past []domain.ScheduledTransactionEvent
		cmd  domain.MatchOccurrence
		want domain.MatchRefusal
	}{
		"a date the schedule doesn't produce": {
			cmd: salaryMatch("2027-02-24", txA), want: domain.MatchNoSuchOccurrence,
		},
		"an Occurrence Matched to another Transaction": {
			past: []domain.ScheduledTransactionEvent{matchedA}, cmd: salaryMatch("2027-02-25", txB),
			want: domain.MatchOccurrenceSettled,
		},
		"a Skipped Occurrence": {
			past: []domain.ScheduledTransactionEvent{skipped}, cmd: salaryMatch("2027-02-25", txB),
			want: domain.MatchOccurrenceSettled,
		},
		"a Transaction Matched elsewhere": {
			cmd: func() domain.MatchOccurrence {
				c := salaryMatch("2027-02-25", txA)
				c.MatchedElsewhere = true

				return c
			}(),
			want: domain.MatchTransactionAlreadyMatched,
		},
		"a Transaction that isn't booked on the Account, or is reversed": {
			cmd:  domain.MatchOccurrence{Date: date("2027-02-25"), TransactionID: txA},
			want: domain.MatchNotACandidate,
		},
		"a Transaction that isn't a candidate": {
			cmd: domain.MatchOccurrence{
				Date: date("2027-02-25"), TransactionID: txA, Rows: []domain.Candidate{paid(txA, "2027-02-25", "10.00")},
			},
			want: domain.MatchNotACandidate,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			past := append([]domain.ScheduledTransactionEvent{salaryCreated()}, tt.past...)
			_, err := domain.ScheduledTransaction.Decide(
				given(t, past...).State(), tt.cmd)

			if got := matchRefusal(t, err); got != tt.want {
				t.Errorf("reason = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestUnmatchingAnOccurrence(t *testing.T) {
	t.Parallel()

	matched := []domain.ScheduledTransactionEvent{
		salaryCreated(), domain.OccurrenceMatched{Date: date("2027-02-25"), TransactionID: txA},
	}

	given(t, matched...).
		When(domain.UnmatchOccurrence{Date: date("2027-02-25"), Reason: domain.UnmatchedByUser}).
		Then(domain.OccurrenceUnmatched{Date: date("2027-02-25"), Reason: domain.UnmatchedByUser})

	// Reversing the Matched Transaction Unmatches it; reversing another
	// one doesn't.
	given(t, matched...).
		When(domain.UnmatchOccurrence{Date: date("2027-02-25"), Reason: domain.UnmatchedByReversal, TransactionID: txA}).
		Then(domain.OccurrenceUnmatched{Date: date("2027-02-25"), Reason: domain.UnmatchedByReversal})
	given(t, matched...).
		When(domain.UnmatchOccurrence{Date: date("2027-02-25"), Reason: domain.UnmatchedByReversal, TransactionID: txB}).
		Then()

	// An unsettled or Skipped Occurrence has nothing to Unmatch.
	given(t, salaryCreated()).
		When(domain.UnmatchOccurrence{Date: date("2027-02-25"), Reason: domain.UnmatchedByUser}).Then()
	given(t, salaryCreated(), domain.OccurrenceSkipped{Date: date("2027-02-25")}).
		When(domain.UnmatchOccurrence{Date: date("2027-02-25"), Reason: domain.UnmatchedByUser}).Then()

	_, err := domain.ScheduledTransaction.Decide(
		given(t, salaryCreated()).State(),
		domain.UnmatchOccurrence{Date: date("2027-02-24"), Reason: domain.UnmatchedByUser})
	if got := matchRefusal(t, err); got != domain.MatchNoSuchOccurrence {
		t.Errorf("reason = %s", got)
	}

	// Unmatched, it is back to its date-derived state, but was ever
	// settled.
	s := given(t, append(matched,
		domain.OccurrenceUnmatched{Date: date("2027-02-25"), Reason: domain.UnmatchedByUser})...).State()
	if st := s.StateOf(date("2027-02-25"), date("2027-03-10")); st != domain.StateOverdue || !s.EverSettled ||
		len(s.Settlements) != 0 {
		t.Errorf("state = %s, %+v", st, s)
	}
}

func TestSkippingAndUnskippingAnOccurrence(t *testing.T) {
	t.Parallel()

	skipped := domain.OccurrenceSkipped{Date: date("2027-02-25")}

	given(t, salaryCreated()).
		When(domain.SkipOccurrence{Date: date("2027-02-25")}).Then(skipped)
	given(t, salaryCreated(), skipped).
		When(domain.SkipOccurrence{Date: date("2027-02-25")}).Then()
	given(t, salaryCreated(), skipped).
		When(domain.UnskipOccurrence{Date: date("2027-02-25")}).
		Then(domain.OccurrenceUnskipped{Date: date("2027-02-25")})
	given(t, salaryCreated()).
		When(domain.UnskipOccurrence{Date: date("2027-02-25")}).Then()

	refusals := map[string]struct {
		past []domain.ScheduledTransactionEvent
		cmd  domain.ScheduledTransactionCommand
		want domain.MatchRefusal
	}{
		"skipping a Matched Occurrence": {
			past: []domain.ScheduledTransactionEvent{domain.OccurrenceMatched{Date: date("2027-02-25"), TransactionID: txA}},
			cmd:  domain.SkipOccurrence{Date: date("2027-02-25")}, want: domain.MatchOccurrenceSettled,
		},
		"skipping a date the schedule doesn't produce": {
			cmd: domain.SkipOccurrence{Date: date("2027-02-24")}, want: domain.MatchNoSuchOccurrence,
		},
		"unskipping a date the schedule doesn't produce": {
			cmd: domain.UnskipOccurrence{Date: date("2027-02-24")}, want: domain.MatchNoSuchOccurrence,
		},
	}

	for name, tt := range refusals {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			past := append([]domain.ScheduledTransactionEvent{salaryCreated()}, tt.past...)
			_, err := domain.ScheduledTransaction.Decide(
				given(t, past...).State(), tt.cmd)

			if got := matchRefusal(t, err); got != tt.want {
				t.Errorf("reason = %s, want %s", got, tt.want)
			}
		})
	}
}

// Settled Occurrences, through their events, keep changes and ends after
// them, and keep a Scheduled transaction from being deleted, even once the
// settlement is undone (scheduled-transactions spec "Skip and delete").
func TestSettledOccurrencesHoldThePast(t *testing.T) {
	t.Parallel()

	skipped := domain.OccurrenceSkipped{Date: date("2027-03-25")}
	unskipped := domain.OccurrenceUnskipped{Date: date("2027-03-25")}

	given(t, salaryCreated(), skipped, unskipped).
		When(domain.DeleteScheduledTransaction{}).ThenError(domain.ErrScheduledTransactionSettled)
	given(t, salaryCreated()).
		When(domain.DeleteScheduledTransaction{}).Then(domain.ScheduledTransactionDeleted{})

	settled := given(t, salaryCreated(),
		domain.OccurrenceMatched{Date: date("2027-02-25"), TransactionID: txA}, skipped).State()

	for name, cmd := range map[string]domain.ScheduledTransactionCommand{
		"a change on the latest settled date": domain.ChangeScheduledTransaction{
			Account: account(), Term: func() domain.TermRequest { r := salaryTerm("2027-03-25"); r.Amount = euros("3100.00"); return r }(),
		},
		"an end on the latest settled date": domain.UpdateScheduledTransaction{SetEnd: true, End: new(date("2027-03-25"))},
	} {
		_, err := domain.ScheduledTransaction.Decide(settled, cmd)
		if invalid, ok := errors.AsType[*domain.InvalidScheduledTransactionError](err); !ok ||
			invalid.Reason != domain.ScheduledSettledOccurrence {
			t.Errorf("%s: err = %v, want SETTLED_OCCURRENCE", name, err)
		}
	}

	if got := []domain.Settlement{
		{Date: date("2027-02-25"), Kind: domain.SettlementMatched, TransactionID: new(txA)},
		{Date: date("2027-03-25"), Kind: domain.SettlementSkipped},
	}; len(settled.Settlements) != 2 || settled.Settlements[0].Kind != got[0].Kind ||
		*settled.Settlements[0].TransactionID != txA || settled.Settlements[1].Kind != got[1].Kind {
		t.Errorf("settlements = %+v", settled.Settlements)
	}
}
