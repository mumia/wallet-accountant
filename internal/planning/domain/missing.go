package domain

import "time"

// MissingPayments returns the Occurrences that may raise a "missing
// payment" Notification today, in order (scheduled-transactions spec
// "Missing-payment Notifications"): the OVERDUE ones, dated on or after the
// day the term that produced them was recorded. So a Scheduled transaction
// created or changed from a past date never raises one for that history.
// Whether one has a suggested Match is for the caller to check.
func (s ScheduledTransactionState) MissingPayments(today time.Time) []Occurrence {
	today = DateOf(today)

	var out []Occurrence

	for _, o := range s.Schedule.OccurrencesBetween(s.Schedule.Start(), today) {
		if s.StateOf(o.Date, today) != StateOverdue {
			continue
		}

		if o.Date.Before(DateOf(o.Term.RecordedOn)) {
			continue
		}

		out = append(out, o)
	}

	return out
}
