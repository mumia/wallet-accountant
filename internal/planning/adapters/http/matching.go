package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/mumia/wallet-accountant/internal/planning/app"
	"github.com/mumia/wallet-accountant/internal/planning/domain"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi/oas"
)

// InvalidOccurrenceMatchType is the problem type for an Occurrence command
// that is refused; its reason says why.
const InvalidOccurrenceMatchType = "/problems/invalid-occurrence-match"

// matchDetails explains each reason an Occurrence command is refused.
var matchDetails = map[domain.MatchRefusal]string{
	domain.MatchNotACandidate: "The Transaction isn't a candidate for the Occurrence: it must be booked on its " +
		"Account (or, for a Scheduled Transfer, be a leg between its two Accounts), not reversed nor a reversal, " +
		"dated within the matching window, of the expected sign and within the tolerance, " +
		"and in the same Category or with the same Party.",
	domain.MatchTransactionAlreadyMatched: "The Transaction is Matched to another Occurrence: Unmatch it there first.",
	domain.MatchOccurrenceSettled:         "The Occurrence is already Matched to another Transaction, or Skipped.",
	domain.MatchNoSuchOccurrence:          "The Scheduled transaction has no Occurrence on that date.",
}

// matchRefused is the problem for a refused Occurrence command, and whether
// it is a conflict (409) rather than 422; nil for any other error.
func matchRefused(err error) (*oas.OccurrenceMatchProblem, bool) {
	refused, ok := errors.AsType[*domain.InvalidOccurrenceMatchError](err)
	if !ok {
		return nil, false
	}

	conflict := refused.Reason == domain.MatchOccurrenceSettled || refused.Reason == domain.MatchTransactionAlreadyMatched

	status := http.StatusUnprocessableEntity
	if conflict {
		status = http.StatusConflict
	}

	p := httpapi.Problem(status, InvalidOccurrenceMatchType, "Invalid Occurrence match", matchDetails[refused.Reason])

	return &oas.OccurrenceMatchProblem{
		Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Reason: oas.NewOptString(string(refused.Reason)),
	}, conflict
}

// MatchOccurrence implements matchOccurrence.
func (h *ScheduledHandler) MatchOccurrence(ctx context.Context, req *oas.OccurrenceMatchRequest,
	params oas.MatchOccurrenceParams,
) (oas.MatchOccurrenceRes, error) {
	o, err := h.scheduled.Match(ctx, params.HouseholdID, params.ScheduledTransactionID, params.Date, req.TransactionID)
	if notFound(err) {
		return new(oas.MatchOccurrenceNotFound(httpapi.NotFoundProblem())), nil
	}

	if p, conflict := matchRefused(err); p != nil {
		if conflict {
			return new(oas.MatchOccurrenceConflict(*p)), nil
		}

		return new(oas.MatchOccurrenceUnprocessableEntity(*p)), nil
	}

	if err != nil {
		return nil, fmt.Errorf("match occurrence: %w", err)
	}

	return new(occurrenceOut(o)), nil
}

// UnmatchOccurrence implements unmatchOccurrence.
func (h *ScheduledHandler) UnmatchOccurrence(ctx context.Context, params oas.UnmatchOccurrenceParams,
) (oas.UnmatchOccurrenceRes, error) {
	err := h.scheduled.Unmatch(ctx, params.HouseholdID, params.ScheduledTransactionID, params.Date)
	if notFound(err) {
		return new(oas.UnmatchOccurrenceNotFound(httpapi.NotFoundProblem())), nil
	}

	if p, _ := matchRefused(err); p != nil {
		return p, nil
	}

	if err != nil {
		return nil, fmt.Errorf("unmatch occurrence: %w", err)
	}

	return &oas.UnmatchOccurrenceNoContent{}, nil
}

// SkipOccurrence implements skipOccurrence.
func (h *ScheduledHandler) SkipOccurrence(ctx context.Context, params oas.SkipOccurrenceParams,
) (oas.SkipOccurrenceRes, error) {
	o, err := h.scheduled.Skip(ctx, params.HouseholdID, params.ScheduledTransactionID, params.Date)
	if notFound(err) {
		return new(oas.SkipOccurrenceNotFound(httpapi.NotFoundProblem())), nil
	}

	if p, conflict := matchRefused(err); p != nil {
		if conflict {
			return new(oas.SkipOccurrenceConflict(*p)), nil
		}

		return new(oas.SkipOccurrenceUnprocessableEntity(*p)), nil
	}

	if err != nil {
		return nil, fmt.Errorf("skip occurrence: %w", err)
	}

	return new(occurrenceOut(o)), nil
}

// UnskipOccurrence implements unskipOccurrence.
func (h *ScheduledHandler) UnskipOccurrence(ctx context.Context, params oas.UnskipOccurrenceParams,
) (oas.UnskipOccurrenceRes, error) {
	err := h.scheduled.Unskip(ctx, params.HouseholdID, params.ScheduledTransactionID, params.Date)
	if notFound(err) {
		return new(oas.UnskipOccurrenceNotFound(httpapi.NotFoundProblem())), nil
	}

	if p, _ := matchRefused(err); p != nil {
		return p, nil
	}

	if err != nil {
		return nil, fmt.Errorf("unskip occurrence: %w", err)
	}

	return &oas.UnskipOccurrenceNoContent{}, nil
}

// ConfirmOccurrenceMatches implements confirmOccurrenceMatches.
func (h *ScheduledHandler) ConfirmOccurrenceMatches(ctx context.Context, req *oas.OccurrenceMatchConfirmation,
	params oas.ConfirmOccurrenceMatchesParams,
) (oas.ConfirmOccurrenceMatchesRes, error) {
	items := make([]app.MatchRequest, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, app.MatchRequest{
			ScheduledTransactionID: it.ScheduledTransactionID, Date: it.Date, TransactionID: it.TransactionID,
		})
	}

	confirmed, err := h.scheduled.ConfirmMatches(ctx, params.HouseholdID, items)

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ConfirmOccurrenceMatchesNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrTooManyConfirmations):
		return new(oas.ConfirmOccurrenceMatchesBadRequest(httpapi.Problem(http.StatusBadRequest, "", "",
			"At most 100 Matches can be confirmed at once."))), nil
	case err != nil:
		return nil, fmt.Errorf("confirm occurrence matches: %w", err)
	}

	out := &oas.OccurrenceMatchResultList{Items: make([]oas.OccurrenceMatchResult, 0, len(confirmed))}
	for _, c := range confirmed {
		out.Items = append(out.Items, oas.OccurrenceMatchResult{
			ScheduledTransactionID: c.ScheduledTransactionID, Date: c.Date, TransactionID: c.TransactionID,
			Outcome: oas.OccurrenceMatchOutcome(c.Outcome),
		})
	}

	return out, nil
}

// ListOccurrences implements listOccurrences.
func (h *ScheduledHandler) ListOccurrences(ctx context.Context, params oas.ListOccurrencesParams,
) (oas.ListOccurrencesRes, error) {
	list, err := h.scheduled.ListOccurrences(ctx, params.HouseholdID, optionalDate(params.Until))

	switch {
	case errors.Is(err, app.ErrHouseholdNotFound):
		return new(oas.ListOccurrencesNotFound(httpapi.NotFoundProblem())), nil
	case errors.Is(err, app.ErrInvalidUntil):
		return new(oas.ListOccurrencesBadRequest(httpapi.Problem(http.StatusBadRequest, "", "",
			"until can't be before today, nor more than 12 months ahead."))), nil
	case err != nil:
		return nil, fmt.Errorf("list occurrences: %w", err)
	}

	out := &oas.OccurrenceList{Items: make([]oas.Occurrence, 0, len(list))}
	for _, o := range list {
		out.Items = append(out.Items, occurrenceOut(o))
	}

	return out, nil
}
