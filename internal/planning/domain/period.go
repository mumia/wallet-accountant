package domain

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"time"
)

// ErrInvalidMonth is returned for a month that isn't written YYYY-MM.
var ErrInvalidMonth = errors.New("invalid month")

// Month is a calendar month, the period of a monthly Budget and of a month
// view. The zero Month is no month.
type Month struct {
	year  int
	month time.Month
}

// NewMonth returns the month of the year.
func NewMonth(year int, month time.Month) Month { return Month{year: year, month: month} }

// MonthOf returns the month the date falls in.
func MonthOf(t time.Time) Month { return Month{year: t.Year(), month: t.Month()} }

// ParseMonth parses a month written YYYY-MM.
func ParseMonth(s string) (Month, error) {
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return Month{}, fmt.Errorf("%w: %q", ErrInvalidMonth, s)
	}

	return MonthOf(t), nil
}

// IsZero reports whether m is no month.
func (m Month) IsZero() bool { return m == Month{} }

// Year returns the month's year.
func (m Month) Year() Year { return Year(m.year) }

// Start returns the month's first day, at midnight UTC.
func (m Month) Start() time.Time { return time.Date(m.year, m.month, 1, 0, 0, 0, 0, time.UTC) }

// Next returns the month after m.
func (m Month) Next() Month { return MonthOf(m.Start().AddDate(0, 1, 0)) }

// Compare returns -1, 0 or +1 as m is before, the same as or after o.
func (m Month) Compare(o Month) int {
	if m.year != o.year {
		return cmp.Compare(m.year, o.year)
	}

	return cmp.Compare(m.month, o.month)
}

// Before reports whether m is before o.
func (m Month) Before(o Month) bool { return m.Compare(o) < 0 }

// String writes the month YYYY-MM.
func (m Month) String() string { return fmt.Sprintf("%04d-%02d", m.year, int(m.month)) }

// MarshalText writes the month YYYY-MM.
func (m Month) MarshalText() ([]byte, error) { return []byte(m.String()), nil }

// UnmarshalText reads a month written YYYY-MM.
func (m *Month) UnmarshalText(b []byte) error {
	parsed, err := ParseMonth(string(b))
	if err != nil {
		return err
	}

	*m = parsed

	return nil
}

// Year is a calendar year, the period of a yearly Budget and of a year view.
type Year int

// January returns the year's first month.
func (y Year) January() Month { return NewMonth(int(y), time.January) }

// Months yields the year's months, January first.
func (y Year) Months() iter.Seq[Month] {
	return func(yield func(Month) bool) {
		for m := time.January; m <= time.December; m++ {
			if !yield(NewMonth(int(y), m)) {
				return
			}
		}
	}
}

// String writes the year YYYY.
func (y Year) String() string { return fmt.Sprintf("%04d", int(y)) }
