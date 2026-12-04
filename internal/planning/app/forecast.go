package app

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// PendingRows are an Account's pending Imported transactions: how many,
// and their money in and money out, both positive.
type PendingRows struct {
	Count    int
	MoneyIn  sharedkernel.Decimal
	MoneyOut sharedkernel.Decimal
}

// Ingestion is the Ingestion port Planning reads pending rows through.
type Ingestion interface {
	// PendingRows returns, per Account of the Household the transaction is
	// set to, its pending Imported transactions; an Account with none is
	// absent.
	PendingRows(ctx context.Context, tx *eventstore.Tx) (map[uuid.UUID]PendingRows, error)
}

// AccountForecast is one Account's Forecast. An Account awaiting its first
// Statement import has no Balance and no Series.
type AccountForecast struct {
	AccountID uuid.UUID
	Currency  sharedkernel.Currency
	Balance   *sharedkernel.Decimal
	Series    *domain.Series
	Pending   PendingRows
}

// Forecast is the Household's Forecast from today (From) to the same day
// 12 months later (Until): each Account's, and the Total over the
// Base-currency Accounts. NotConverted names the Accounts in other
// currencies, left out of the Total.
type Forecast struct {
	From         time.Time
	Until        time.Time
	Currency     sharedkernel.Currency
	Total        domain.Series
	Accounts     []AccountForecast
	NotConverted []uuid.UUID
}

// Forecasts works out the Household's Forecast when read
// (scheduled-transactions spec "Forecast").
type Forecasts struct {
	scheduled  *ScheduledTransactions
	households Households
	ingestion  Ingestion
}

// NewForecasts returns the Forecast reads. They read Scheduled
// transactions, Accounts and suggestions as the Scheduled transactions
// service does, the Base currency through Households and the pending rows
// through Ingestion.
func NewForecasts(scheduled *ScheduledTransactions, households Households, ingestion Ingestion) *Forecasts {
	return &Forecasts{scheduled: scheduled, households: households, ingestion: ingestion}
}

// Get works out the Household's Forecast: each Account's daily balance from
// its booked balance today, moved by every unsettled Occurrence with no
// suggested Match, and the total over the Base-currency Accounts.
func (f *Forecasts) Get(ctx context.Context, household uuid.UUID) (Forecast, error) {
	var out Forecast

	err := f.scheduled.scope.InHousehold(ctx, household, func(ctx context.Context, tx *eventstore.Tx, _ uuid.UUID) error {
		var err error

		out, err = f.forecast(ctx, tx)

		return err
	})
	if err != nil {
		return Forecast{}, fmt.Errorf("get forecast: %w", err)
	}

	return out, nil
}

func (f *Forecasts) forecast(ctx context.Context, tx *eventstore.Tx) (Forecast, error) {
	today := domain.DateOf(tx.Now())

	base, err := f.households.BaseCurrency(ctx, tx)
	if err != nil {
		return Forecast{}, err //nolint:wrapcheck // the port's error
	}

	accounts, err := f.scheduled.accounts.Accounts(ctx, tx)
	if err != nil {
		return Forecast{}, err //nolint:wrapcheck // the port's error
	}

	pending, err := f.ingestion.PendingRows(ctx, tx)
	if err != nil {
		return Forecast{}, err //nolint:wrapcheck // the port's error
	}

	projected, err := f.projected(ctx, tx, today)
	if err != nil {
		return Forecast{}, err
	}

	balances := map[uuid.UUID]sharedkernel.Decimal{}
	for _, a := range accounts {
		if a.Balance != nil {
			balances[a.ID] = *a.Balance
		}
	}

	series := domain.Forecast(today, balances, projected)

	out := Forecast{From: today, Until: domain.ForecastUntil(today), Currency: base, NotConverted: []uuid.UUID{}}

	var inBase []domain.Series

	for _, a := range accounts {
		af := AccountForecast{AccountID: a.ID, Currency: a.Currency, Balance: a.Balance, Pending: pending[a.ID]}

		if s, ok := series[a.ID]; ok {
			af.Series = &s
		}

		switch {
		case a.Currency != base:
			out.NotConverted = append(out.NotConverted, a.ID)
		case af.Series != nil:
			inBase = append(inBase, *af.Series)
		}

		out.Accounts = append(out.Accounts, af)
	}

	out.Total = domain.Total(today, inBase)

	return out, nil
}

// projected lists the Occurrences the Forecast counts: every unsettled one
// of the Household's Scheduled transactions, from each start up to the
// Forecast's last day, with no suggested Match, since a suggested one's
// money is already in the booked balance.
func (f *Forecasts) projected(ctx context.Context, tx *eventstore.Tx, today time.Time) ([]domain.Projected, error) {
	list, err := f.scheduled.reader.ScheduledTransactions(ctx, tx, nil)
	if err != nil {
		return nil, err //nolint:wrapcheck // the adapter's error
	}

	suggested, err := f.scheduled.suggestionsFor(ctx, tx, list, today)
	if err != nil {
		return nil, err
	}

	until := domain.ForecastUntil(today)

	var out []domain.Projected

	for _, st := range list {
		for _, o := range st.Schedule.OccurrencesBetween(st.Schedule.Start(), until) {
			if _, settled := st.Settlement(o.Date); settled {
				continue
			}

			if _, ok := suggested[domain.OccurrenceKey{ScheduledTransactionID: st.ID, Date: o.Date}]; ok {
				continue
			}

			out = append(out, domain.Projected{
				AccountID: st.AccountID, CounterpartAccountID: o.Term.CounterpartAccountID, Date: o.Date,
				Amount: o.Term.Amount,
			})
		}
	}

	return out, nil
}
