package domain_test

import (
	"errors"
	"testing"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
	"github.com/mumia/wallet-accountant/internal/sharedkernel/decider/decidertest"
)

var (
	mainAccount = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000a1")
	savings     = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000a2")
	salary      = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000c1")
	rent        = sharedkernel.MustParseID("019a8b2c-0000-7000-8000-0000000000c2")
)

func euros(value string) domain.Money { return domain.Money{Amount: *amount(value), Currency: "EUR"} }

func account() domain.AccountFacts {
	return domain.AccountFacts{ID: mainAccount, Currency: eur(), CanTransfer: true}
}

func savingsAccount() domain.AccountFacts {
	return domain.AccountFacts{ID: savings, Currency: eur(), CanTransfer: true}
}

// salaryTerm is 3000.00 in for Salary every month on the 25th from the date.
func salaryTerm(from string) domain.TermRequest {
	return domain.TermRequest{
		From: date(from), Amount: euros("3000.00"), Category: &domain.CategoryFacts{ID: salary, Income: true},
		Party: "  ACME  ", Recurrence: recurrence(domain.MonthlyRecurrence, 0, 0),
	}
}

func createSalary() domain.CreateScheduledTransaction {
	return domain.CreateScheduledTransaction{Name: " Salary ", Account: account(), Term: salaryTerm("2027-01-25")}
}

func recordedSalaryTerm(from string, value string) domain.Term {
	return domain.Term{
		From: date(from), Amount: *amount(value), CategoryID: new(salary), Party: "ACME",
		Recurrence: recurrence(domain.MonthlyRecurrence, 1, 25),
	}
}

func salaryCreated() domain.ScheduledTransactionCreated {
	return domain.ScheduledTransactionCreated{
		Name: "Salary", AccountID: mainAccount, Currency: "EUR", Term: recordedSalaryTerm("2027-01-25", "3000.00"),
		MatchingWindowDays: domain.DefaultMatchingWindowDays,
	}
}

func TestCreatingAScheduledTransaction(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.ScheduledTransaction).When(createSalary()).Then(salaryCreated())

	withCount := createSalary()
	withCount.Occurrences = new(12)
	withCount.MatchingWindowDays = new(0)

	ended := salaryCreated()
	ended.End = new(date("2027-12-25"))
	ended.MatchingWindowDays = 0

	decidertest.Given(t, domain.ScheduledTransaction).When(withCount).Then(ended)

	withEnd := createSalary()
	withEnd.End = new(date("2027-12-31"))

	endedOn := salaryCreated()
	endedOn.End = new(date("2027-12-31"))

	decidertest.Given(t, domain.ScheduledTransaction).When(withEnd).Then(endedOn)

	tolerant := createSalary()
	tolerant.Term.Tolerance = new(euros("25.00"))

	withTolerance := salaryCreated()
	withTolerance.Term.Tolerance = *amount("25.00")

	decidertest.Given(t, domain.ScheduledTransaction).When(tolerant).Then(withTolerance)
}

func TestScheduledTransactionValidation(t *testing.T) {
	t.Parallel()

	refused := map[string]struct {
		change func(*domain.CreateScheduledTransaction)
		want   domain.ScheduledRefusal
	}{
		"a blank name":            {func(c *domain.CreateScheduledTransaction) { c.Name = "  " }, domain.ScheduledBlankName},
		"a zero amount":           {func(c *domain.CreateScheduledTransaction) { c.Term.Amount = euros("0.00") }, domain.ScheduledZeroAmount},
		"another currency":        {func(c *domain.CreateScheduledTransaction) { c.Term.Amount.Currency = "USD" }, domain.ScheduledInvalidAmount},
		"too many decimal places": {func(c *domain.CreateScheduledTransaction) { c.Term.Amount = euros("3000.001") }, domain.ScheduledInvalidAmount},
		"a negative tolerance":    {func(c *domain.CreateScheduledTransaction) { c.Term.Tolerance = new(euros("-1.00")) }, domain.ScheduledInvalidTolerance},
		"a tolerance in USD": {func(c *domain.CreateScheduledTransaction) {
			c.Term.Tolerance = &domain.Money{Amount: *amount("1"), Currency: "USD"}
		}, domain.ScheduledInvalidTolerance},
		"a too precise tolerance":  {func(c *domain.CreateScheduledTransaction) { c.Term.Tolerance = new(euros("0.001")) }, domain.ScheduledInvalidTolerance},
		"no Category or Transfer":  {func(c *domain.CreateScheduledTransaction) { c.Term.Category = nil }, domain.ScheduledNoCategoryOrTransfer},
		"a Category and Transfer":  {func(c *domain.CreateScheduledTransaction) { c.Term.Counterpart = new(savingsAccount()) }, domain.ScheduledCategoryAndTransfer},
		"money out for Income":     {func(c *domain.CreateScheduledTransaction) { c.Term.Amount = euros("-3000.00") }, domain.ScheduledDirectionMismatch},
		"money in for Expense":     {func(c *domain.CreateScheduledTransaction) { c.Term.Category = &domain.CategoryFacts{ID: rent} }, domain.ScheduledDirectionMismatch},
		"an interval out of range": {func(c *domain.CreateScheduledTransaction) { c.Term.Recurrence.Interval = 100 }, domain.ScheduledInvalidRecurrence},
		"a day out of range":       {func(c *domain.CreateScheduledTransaction) { c.Term.Recurrence.DayOfMonth = 32 }, domain.ScheduledInvalidRecurrence},
		"an unknown kind":          {func(c *domain.CreateScheduledTransaction) { c.Term.Recurrence.Kind = "DAILY" }, domain.ScheduledInvalidRecurrence},
		"an end before the start":  {func(c *domain.CreateScheduledTransaction) { c.End = new(date("2027-01-24")) }, domain.ScheduledEndBeforeStart},
		"an end and a count": {func(c *domain.CreateScheduledTransaction) {
			c.End, c.Occurrences = new(date("2027-12-31")), new(3)
		}, domain.ScheduledEndAndCount},
	}

	for name, tt := range refused {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := createSalary()
			tt.change(&c)

			_, err := domain.ScheduledTransaction.Decide(domain.ScheduledTransactionState{}, c)
			if invalid, ok := errors.AsType[*domain.InvalidScheduledTransactionError](err); !ok || invalid.Reason != tt.want {
				t.Errorf("error = %v, want %s", err, tt.want)
			}
		})
	}

	for name, change := range map[string]func(*domain.CreateScheduledTransaction){
		"a window of 32": func(c *domain.CreateScheduledTransaction) { c.MatchingWindowDays = new(32) },
		"0 Occurrences":  func(c *domain.CreateScheduledTransaction) { c.Occurrences = new(0) },
		"1000":           func(c *domain.CreateScheduledTransaction) { c.Occurrences = new(1000) },
	} {
		c := createSalary()
		change(&c)

		if _, err := domain.ScheduledTransaction.Decide(domain.ScheduledTransactionState{}, c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestChangingAScheduledTransaction(t *testing.T) {
	t.Parallel()

	raise := domain.ChangeScheduledTransaction{Account: account(), Term: salaryTerm("2027-06-25")}
	raise.Term.Amount = euros("3200.00")

	decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated())).When(raise).
		Then(domain.ScheduledTransactionChanged{Term: recordedSalaryTerm("2027-06-25", "3200.00")})

	// Changing nothing records nothing.
	same := domain.ChangeScheduledTransaction{Account: account(), Term: salaryTerm("2027-06-25")}
	decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated())).When(same).Then()

	// A change is validated as a term.
	zero := domain.ChangeScheduledTransaction{Account: account(), Term: salaryTerm("2027-06-25")}
	zero.Term.Amount = euros("0")
	decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated())).When(zero).ThenError(domain.ErrInvalidScheduledTransaction)

	// Not before the start date.
	early := domain.ChangeScheduledTransaction{Account: account(), Term: salaryTerm("2027-01-24")}
	early.Term.Amount = euros("3200.00")

	_, err := domain.ScheduledTransaction.Decide(decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated())).State(), early)
	if invalid, ok := errors.AsType[*domain.InvalidScheduledTransactionError](err); !ok ||
		invalid.Reason != domain.ScheduledInvalidRecurrence {
		t.Errorf("a change before the start = %v, want INVALID_RECURRENCE", err)
	}
}

func TestTheSettledPastIsKept(t *testing.T) {
	t.Parallel()

	s := decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated())).State()
	s.Settlements = []domain.Settlement{{Date: date("2027-03-25"), Kind: domain.SettlementSkipped}}
	s.EverSettled = true

	reason := func(err error) domain.ScheduledRefusal {
		invalid, ok := errors.AsType[*domain.InvalidScheduledTransactionError](err)
		if !ok {
			return ""
		}

		return invalid.Reason
	}

	onSettled := domain.ChangeScheduledTransaction{Account: account(), Term: salaryTerm("2027-03-25")}
	onSettled.Term.Amount = euros("3200.00")

	if _, err := domain.ScheduledTransaction.Decide(s, onSettled); reason(err) != domain.ScheduledSettledOccurrence {
		t.Errorf("a change on the settled Occurrence = %v, want SETTLED_OCCURRENCE", err)
	}

	after := onSettled
	after.Term.From = date("2027-03-26")

	if events, err := domain.ScheduledTransaction.Decide(s, after); err != nil || len(events) != 1 {
		t.Errorf("a change after it = %v, %v, want recorded", events, err)
	}

	for _, end := range []string{"2027-03-25", "2027-02-01"} {
		update := domain.UpdateScheduledTransaction{SetEnd: true, End: new(date(end))}
		if _, err := domain.ScheduledTransaction.Decide(s, update); reason(err) != domain.ScheduledSettledOccurrence {
			t.Errorf("an end on %s = %v, want SETTLED_OCCURRENCE", end, err)
		}
	}

	if _, err := domain.ScheduledTransaction.Decide(s, domain.DeleteScheduledTransaction{}); !errors.Is(err,
		domain.ErrScheduledTransactionSettled) {
		t.Errorf("delete = %v, want refused once settled", err)
	}

	// Undone, it still counts.
	s.Settlements = nil
	if _, err := domain.ScheduledTransaction.Decide(s, domain.DeleteScheduledTransaction{}); !errors.Is(err,
		domain.ErrScheduledTransactionSettled) {
		t.Errorf("delete after an undone Skip = %v, want refused", err)
	}
}

func TestUpdatingAScheduledTransaction(t *testing.T) {
	t.Parallel()

	given := func() *decidertest.Scenario[domain.ScheduledTransactionState, domain.ScheduledTransactionCommand,
		domain.ScheduledTransactionEvent] {
		return decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated()))
	}

	given().When(domain.UpdateScheduledTransaction{Name: new(" Pay "), MatchingWindowDays: new(3)}).
		Then(domain.ScheduledTransactionUpdated{Name: "Pay", MatchingWindowDays: 3})

	given().When(domain.UpdateScheduledTransaction{SetEnd: true, End: new(date("2027-06-30"))}).
		Then(domain.ScheduledTransactionUpdated{Name: "Salary", MatchingWindowDays: 5, End: new(date("2027-06-30"))})

	ended := salaryCreated()
	ended.End = new(date("2027-06-30"))

	decidertest.Given(t, domain.ScheduledTransaction, ev(ended)).When(domain.UpdateScheduledTransaction{SetEnd: true}).
		Then(domain.ScheduledTransactionUpdated{Name: "Salary", MatchingWindowDays: 5})

	// The same values again record nothing.
	given().When(domain.UpdateScheduledTransaction{Name: new("Salary"), MatchingWindowDays: new(5), SetEnd: true}).Then()

	given().When(domain.UpdateScheduledTransaction{Name: new(" ")}).ThenError(domain.ErrInvalidScheduledTransaction)
	given().When(domain.UpdateScheduledTransaction{SetEnd: true, End: new(date("2027-01-01"))}).
		ThenError(domain.ErrInvalidScheduledTransaction)
	given().When(domain.UpdateScheduledTransaction{MatchingWindowDays: new(-1)}).ThenError(domain.ErrInvalidMatchingWindow)
}

func TestDeletingAScheduledTransaction(t *testing.T) {
	t.Parallel()

	decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated())).When(domain.DeleteScheduledTransaction{}).
		Then(domain.ScheduledTransactionDeleted{})

	deleted := decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated()), ev(domain.ScheduledTransactionDeleted{}))
	deleted.When(domain.DeleteScheduledTransaction{}).ThenError(domain.ErrScheduledTransactionNotFound)
	deleted.When(domain.UpdateScheduledTransaction{Name: new("x")}).ThenError(domain.ErrScheduledTransactionNotFound)

	decidertest.Given(t, domain.ScheduledTransaction).When(domain.DeleteScheduledTransaction{}).
		ThenError(domain.ErrScheduledTransactionNotFound)
}

func TestScheduledTransactionFold(t *testing.T) {
	t.Parallel()

	changed := domain.ScheduledTransactionChanged{Term: recordedSalaryTerm("2027-06-25", "3200.00")}
	s := decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated()), ev(changed)).State()

	if !s.Live() || s.Name != "Salary" || len(s.Schedule.Terms) != 2 || !s.Schedule.Start().Equal(date("2027-01-25")) {
		t.Fatalf("state = %+v", s)
	}

	today := date("2027-06-28")

	for d, want := range map[string]domain.OccurrenceState{
		"2027-05-25": domain.StateOverdue, "2027-06-25": domain.StateDue, "2027-07-25": domain.StateUpcoming,
	} {
		if got := s.StateOf(date(d), today); got != want {
			t.Errorf("%s = %s, want %s", d, got, want)
		}
	}
}

// toSavings is 500.00 out to the savings Account every month on the 1st
// from the date.
func toSavings(from string) domain.TermRequest {
	return domain.TermRequest{
		From: date(from), Amount: euros("-500.00"), Counterpart: new(savingsAccount()),
		Recurrence: recurrence(domain.MonthlyRecurrence, 0, 0),
	}
}

func recordedToSavings(from string) domain.Term {
	return domain.Term{
		From: date(from), Amount: *amount("-500.00"), CounterpartAccountID: new(savings),
		Recurrence: recurrence(domain.MonthlyRecurrence, 1, date(from).Day()),
	}
}

func TestCreatingAScheduledTransfer(t *testing.T) {
	t.Parallel()

	create := domain.CreateScheduledTransaction{Name: "Savings", Account: account(), Term: toSavings("2027-02-01")}

	decidertest.Given(t, domain.ScheduledTransaction).When(create).Then(domain.ScheduledTransactionCreated{
		Name: "Savings", AccountID: mainAccount, Currency: "EUR", Term: recordedToSavings("2027-02-01"),
		MatchingWindowDays: domain.DefaultMatchingWindowDays,
	})

	// The sign is the Account's side, with no direction check: money in
	// from the savings Account is fine too.
	in := create
	in.Term.Amount = euros("500.00")

	if _, err := domain.ScheduledTransaction.Decide(domain.ScheduledTransactionState{}, in); err != nil {
		t.Errorf("money in from the Counterpart Account = %v, want recorded", err)
	}
}

func TestScheduledTransferValidation(t *testing.T) {
	t.Parallel()

	usd, err := sharedkernel.ParseCurrency("USD")
	if err != nil {
		t.Fatal(err)
	}

	refused := map[string]struct {
		change func(*domain.CreateScheduledTransaction)
		want   domain.ScheduledRefusal
	}{
		"the same Account": {func(c *domain.CreateScheduledTransaction) {
			c.Term.Counterpart = new(account())
		}, domain.ScheduledSameAccount},
		"another currency": {func(c *domain.CreateScheduledTransaction) {
			c.Term.Counterpart.Currency = usd
		}, domain.ScheduledCurrencyMismatch},
		"a loan Counterpart Account": {func(c *domain.CreateScheduledTransaction) {
			c.Term.Counterpart.CanTransfer = false
		}, domain.ScheduledAccountKindNotSupported},
		"on a loan Account": {func(c *domain.CreateScheduledTransaction) {
			c.Account.CanTransfer = false
		}, domain.ScheduledAccountKindNotSupported},
		"a Category too": {func(c *domain.CreateScheduledTransaction) {
			c.Term.Category = &domain.CategoryFacts{ID: rent}
		}, domain.ScheduledCategoryAndTransfer},
	}

	for name, tt := range refused {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := domain.CreateScheduledTransaction{Name: "Savings", Account: account(), Term: toSavings("2027-02-01")}
			c.Term.Counterpart = new(*c.Term.Counterpart)
			tt.change(&c)

			_, err := domain.ScheduledTransaction.Decide(domain.ScheduledTransactionState{}, c)
			if invalid, ok := errors.AsType[*domain.InvalidScheduledTransactionError](err); !ok || invalid.Reason != tt.want {
				t.Errorf("error = %v, want %s", err, tt.want)
			}
		})
	}

	// A Category Scheduled transaction on a loan Account is fine.
	onLoan := createSalary()
	onLoan.Account.CanTransfer = false

	if _, err := domain.ScheduledTransaction.Decide(domain.ScheduledTransactionState{}, onLoan); err != nil {
		t.Errorf("a Category on a loan Account = %v, want recorded", err)
	}
}

func TestChangingFromACategoryToATransfer(t *testing.T) {
	t.Parallel()

	change := domain.ChangeScheduledTransaction{Account: account(), Term: toSavings("2027-06-25")}

	decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated())).When(change).
		Then(domain.ScheduledTransactionChanged{Term: recordedToSavings("2027-06-25")})

	s := decidertest.Given(t, domain.ScheduledTransaction, ev(salaryCreated()),
		ev(domain.ScheduledTransactionChanged{Term: recordedToSavings("2027-06-25")})).State()

	if first, second := s.Schedule.Terms[0], s.Schedule.Terms[1]; first.CategoryID == nil || second.CategoryID != nil ||
		second.CounterpartAccountID == nil || *second.CounterpartAccountID != savings {
		t.Errorf("terms = %+v, want the Category kept before the Transfer", s.Schedule.Terms)
	}

	// And back to a Category.
	back := domain.ChangeScheduledTransaction{Account: account(), Term: salaryTerm("2027-09-25")}
	back.Term.Amount = euros("3100.00")

	if events, err := domain.ScheduledTransaction.Decide(s, back); err != nil || len(events) != 1 {
		t.Errorf("back to a Category = %v, %v, want recorded", events, err)
	}
}

// ev is the event as a Scheduled transaction event, for Given.
func ev(e domain.ScheduledTransactionEvent) domain.ScheduledTransactionEvent { return e }
