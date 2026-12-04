package domain

import (
	"time"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// ForecastMonths is how far ahead a Forecast runs: from today to the same
// day 12 months later.
const ForecastMonths = 12

// Projected is an Occurrence a Forecast counts: unsettled and with no
// suggested Match. Amount is its expected amount on AccountID, never
// widened by the tolerance; a Scheduled Transfer also moves its opposite on
// CounterpartAccountID.
type Projected struct {
	AccountID            sharedkernel.ID
	CounterpartAccountID *sharedkernel.ID
	Date                 time.Time
	Amount               sharedkernel.Decimal
}

// Point is a balance at the end of a day.
type Point struct {
	Date    time.Time
	Balance sharedkernel.Decimal
}

// Series is one balance per day, from today to the Forecast's last day,
// and its Lowest point: the first day with the lowest balance.
type Series struct {
	Points []Point
	Lowest Point
}

// ForecastUntil is the last day of a Forecast made on today.
func ForecastUntil(today time.Time) time.Time {
	return DateOf(today).AddDate(0, ForecastMonths, 0)
}

// Forecast works out each Account's daily balance from today to the same
// day 12 months later (scheduled-transactions spec "Forecast"). Each
// starts from its booked balance in balances; an Account with none, such
// as one awaiting its first Statement import, has no Series. Each
// Occurrence adds its amount on its date, or today when it is dated before
// (DUE and OVERDUE); a Scheduled Transfer subtracts it on its Counterpart
// Account. Occurrences dated after the last day don't count.
func Forecast(today time.Time, balances map[sharedkernel.ID]sharedkernel.Decimal, occurrences []Projected,
) map[sharedkernel.ID]Series {
	today = DateOf(today)
	until := ForecastUntil(today)
	days := daysBetween(until, today) + 1

	moves := make(map[sharedkernel.ID][]sharedkernel.Decimal, len(balances))
	for account := range balances {
		moves[account] = make([]sharedkernel.Decimal, days)
	}

	move := func(account sharedkernel.ID, day int, amount sharedkernel.Decimal) {
		if m, ok := moves[account]; ok {
			m[day] = m[day].Add(amount)
		}
	}

	for _, o := range occurrences {
		date := DateOf(o.Date)
		if date.After(until) {
			continue
		}

		day := 0
		if date.After(today) {
			day = daysBetween(date, today)
		}

		move(o.AccountID, day, o.Amount)

		if o.CounterpartAccountID != nil {
			move(*o.CounterpartAccountID, day, o.Amount.Neg())
		}
	}

	out := make(map[sharedkernel.ID]Series, len(balances))
	for account, balance := range balances {
		out[account] = seriesOf(today, balance, moves[account])
	}

	return out
}

// seriesOf runs the balance through each day's moves.
func seriesOf(today time.Time, balance sharedkernel.Decimal, moves []sharedkernel.Decimal) Series {
	points := make([]Point, len(moves))
	for day, m := range moves {
		balance = balance.Add(m)
		points[day] = Point{Date: today.AddDate(0, 0, day), Balance: balance}
	}

	return withLowest(points)
}

// Total adds the Series up day by day; with none, it is zero every day
// from today to the Forecast's last day.
func Total(today time.Time, series []Series) Series {
	today = DateOf(today)
	days := daysBetween(ForecastUntil(today), today) + 1

	points := make([]Point, days)
	for day := range points {
		points[day].Date = today.AddDate(0, 0, day)

		for _, s := range series {
			points[day].Balance = points[day].Balance.Add(s.Points[day].Balance)
		}
	}

	return withLowest(points)
}

// withLowest marks the first day with the lowest balance.
func withLowest(points []Point) Series {
	s := Series{Points: points}

	for i, p := range points {
		if i == 0 || p.Balance.LessThan(s.Lowest.Balance) {
			s.Lowest = p
		}
	}

	return s
}
