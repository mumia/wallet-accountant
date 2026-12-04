package http

import (
	"context"
	"errors"
	"fmt"

	"github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// ForecastHandler implements the Forecast operation of the Planning HTTP
// adapter.
type ForecastHandler struct {
	forecasts *app.Forecasts
}

// NewForecastHandler returns the Forecast operation of the Planning HTTP
// adapter.
func NewForecastHandler(forecasts *app.Forecasts) *ForecastHandler {
	return &ForecastHandler{forecasts: forecasts}
}

// GetForecast implements getForecast.
func (h *ForecastHandler) GetForecast(ctx context.Context, params oas.GetForecastParams) (oas.GetForecastRes, error) {
	f, err := h.forecasts.Get(ctx, params.HouseholdID)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.GetForecastNotFound(httpapi.NotFoundProblem())), nil
	case err != nil:
		return nil, fmt.Errorf("get forecast: %w", err)
	}

	out := &oas.Forecast{
		From: f.From, Until: f.Until, Currency: oas.CurrencyCode(f.Currency.Code()),
		Total: oas.ForecastTotal{
			Series: pointsOut(f.Total.Points, f.Currency), Lowest: pointOut(f.Total.Lowest, f.Currency),
		},
		Accounts:     make([]oas.AccountForecast, 0, len(f.Accounts)),
		NotConverted: f.NotConverted,
	}

	for _, a := range f.Accounts {
		af := oas.AccountForecast{
			AccountID: a.AccountID, Currency: oas.CurrencyCode(a.Currency.Code()), Series: []oas.ForecastPoint{},
			Pending: oas.ForecastPending{
				Count:   int32(a.Pending.Count), //nolint:gosec // a count of rows
				MoneyIn: moneyIn(a.Pending.MoneyIn, a.Currency), MoneyOut: moneyIn(a.Pending.MoneyOut, a.Currency),
			},
		}

		if a.Balance != nil {
			af.Balance = oas.NewOptMoney(moneyIn(*a.Balance, a.Currency))
		}

		if a.Series != nil {
			af.Series = pointsOut(a.Series.Points, a.Currency)
			af.Lowest = oas.NewOptForecastPoint(pointOut(a.Series.Lowest, a.Currency))
		}

		out.Accounts = append(out.Accounts, af)
	}

	return out, nil
}

func pointsOut(points []domain.Point, c sharedkernel.Currency) []oas.ForecastPoint {
	out := make([]oas.ForecastPoint, 0, len(points))
	for _, p := range points {
		out = append(out, pointOut(p, c))
	}

	return out
}

func pointOut(p domain.Point, c sharedkernel.Currency) oas.ForecastPoint {
	return oas.ForecastPoint{Date: p.Date, Balance: moneyIn(p.Balance, c)}
}
