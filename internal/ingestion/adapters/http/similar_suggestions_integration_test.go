//go:build integration

package http_test

import (
	"testing"

	"github.com/mumia/wallet-accountant/internal/apitest"
)

// similarStatement has, all in January 2026: card payments at shops whose
// names are close to "MERCADONA" (similarity to "mercadona sl": MERCADONA
// 0.77, MERCADONA SA 0.73, MERCADONA SAU 0.69, MERCADONA ONLINE 0.5,
// MERCADONA EXPRESS 0.48), one
// whose name is close but under the threshold (MERCADO CENTRAL is 0.37
// similar to MERCADONA), a refund from MERCADONA SA (money in), and two bank
// fees with no names whose descriptions, digits aside, are similar but not
// the same.
const similarStatement = "Date;Description;Payer;Payee;Merchant;Amount\n" +
	"02/01/2026;COMPRA MERCADONA 1;Me;;MERCADONA;-40,00\n" +
	"03/01/2026;COMPRA MERCADONA 2;Me;;MERCADONA;-20,00\n" +
	"04/01/2026;COMPRA MERCADONA SA;Me;;MERCADONA SA;-30,00\n" +
	"05/01/2026;COMPRA MERCADONA SAU;Me;;MERCADONA SAU;-25,00\n" +
	"06/01/2026;COMPRA MERCADONA ONLINE;Me;;MERCADONA ONLINE;-15,00\n" +
	"06/01/2026;COMPRA MERCADONA EXPRESS;Me;;MERCADONA EXPRESS;-12,00\n" +
	"07/01/2026;COMPRA MERCADONA SL;Me;;MERCADONA SL;-10,00\n" +
	"08/01/2026;COMPRA MERCADO CENTRAL;Me;;MERCADO CENTRAL;-8,00\n" +
	"09/01/2026;DEVOLUCION MERCADONA SA;MERCADONA SA;Me;;5,00\n" +
	"12/01/2026;MAINTENANCE FEE 0112;;;;-2,00\n" +
	"22/01/2026;MAINTENANCE FEES 2201;;;;-2,00\n"

const (
	mercadona1     = "COMPRA MERCADONA 1"
	mercadona2     = "COMPRA MERCADONA 2"
	mercadonaSA    = "COMPRA MERCADONA SA"
	mercadonaSAU   = "COMPRA MERCADONA SAU"
	mercadonaOnl   = "COMPRA MERCADONA ONLINE"
	mercadonaExp   = "COMPRA MERCADONA EXPRESS"
	mercadonaSL    = "COMPRA MERCADONA SL"
	mercadoCentral = "COMPRA MERCADO CENTRAL"
	refundSA       = "DEVOLUCION MERCADONA SA"
	maintenance1   = "MAINTENANCE FEE 0112"
	maintenance2   = "MAINTENANCE FEES 2201"
)

// A Party close to one Accepted before suggests its Category as SIMILAR,
// only in the same direction and only at or above the threshold; Accepting
// with it records LEARNED (rules-and-suggestions story 4).
func TestASimilarPartySuggestsItsCategory(t *testing.T) {
	t.Parallel()
	f := newNamedStatementFixture(t, apitest.Start(t), "alice", similarStatement)
	groceries := f.createCategory(t, "Groceries", "EXPENSE")

	f.accepted(t, mercadona1, map[string]any{"category_id": groceries})

	rows := f.rowsByDescription(t)
	assertSuggests(t, rows[mercadonaSA], suggestion{CategoryID: groceries, Source: "SIMILAR"})
	assertSuggests(t, rows[mercadoCentral])
	assertSuggests(t, rows[refundSA])
	assertSuggests(t, rows[maintenance1])

	f.accepted(t, mercadonaSA, map[string]any{"category_id": groceries})
	assertSource(t, f.rowsByDescription(t)[mercadonaSA], "LEARNED")
}

// Each Category counts by its most similar row, the most similar come
// first, and at most 3 are suggested.
func TestSimilarSuggestionsAreTheThreeMostSimilarCategories(t *testing.T) {
	t.Parallel()
	f := newNamedStatementFixture(t, apitest.Start(t), "alice", similarStatement)
	a := f.createCategory(t, "A", "EXPENSE")
	b := f.createCategory(t, "B", "EXPENSE")
	c := f.createCategory(t, "C", "EXPENSE")
	d := f.createCategory(t, "D", "EXPENSE")

	f.accepted(t, mercadonaOnl, map[string]any{"category_id": a})
	f.accepted(t, mercadonaSAU, map[string]any{"category_id": b})

	assertSuggests(t, f.rowsByDescription(t)[mercadonaSL],
		suggestion{CategoryID: b, Source: "SIMILAR"},
		suggestion{CategoryID: a, Source: "SIMILAR"})

	// A now counts by MERCADONA SA (0.73), not MERCADONA ONLINE (0.5).
	f.accepted(t, mercadonaSA, map[string]any{"category_id": a})

	assertSuggests(t, f.rowsByDescription(t)[mercadonaSL],
		suggestion{CategoryID: a, Source: "SIMILAR"},
		suggestion{CategoryID: b, Source: "SIMILAR"})

	// Four Categories: D, the least similar, is left out.
	f.accepted(t, mercadona1, map[string]any{"category_id": c})
	f.accepted(t, mercadonaExp, map[string]any{"category_id": d})

	assertSuggests(t, f.rowsByDescription(t)[mercadonaSL],
		suggestion{CategoryID: c, Source: "SIMILAR"},
		suggestion{CategoryID: a, Source: "SIMILAR"},
		suggestion{CategoryID: b, Source: "SIMILAR"})
}

// A row with no Party suggests from rows whose description, digits
// ignored, is similar (rules-and-suggestions story 5).
func TestARowWithNoPartySuggestsFromASimilarDescription(t *testing.T) {
	t.Parallel()
	f := newNamedStatementFixture(t, apitest.Start(t), "alice", similarStatement)
	fees := f.createCategory(t, "Bank fees", "EXPENSE")

	f.accepted(t, maintenance1, map[string]any{"category_id": fees})

	assertSuggests(t, f.rowsByDescription(t)[maintenance2], suggestion{CategoryID: fees, Source: "SIMILAR"})
}

// A learned suggestion hides similar ones.
func TestALearnedSuggestionHidesSimilarOnes(t *testing.T) {
	t.Parallel()
	f := newNamedStatementFixture(t, apitest.Start(t), "alice", similarStatement)
	groceries := f.createCategory(t, "Groceries", "EXPENSE")
	household := f.createCategory(t, "Household", "EXPENSE")

	f.accepted(t, mercadonaSA, map[string]any{"category_id": household})
	f.accepted(t, mercadona1, map[string]any{"category_id": groceries})

	assertSuggests(t, f.rowsByDescription(t)[mercadona2], suggestion{CategoryID: groceries, Source: "LEARNED"})
}
