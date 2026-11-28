package domain

import (
	"strings"

	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

// BankNames are the names a bank puts on a statement row, as the file gave
// them, trimmed: who paid, who was paid, and the shop a card payment was
// made at. Each is empty when the mapping has no such column or the cell
// is blank.
type BankNames struct {
	Payer    string
	Payee    string
	Merchant string
}

// IsZero reports whether every name is empty.
func (n BankNames) IsZero() bool { return n == BankNames{} }

// Party is the person or business on the other side of a row with this
// amount, whichever way the money moved: the first name that isn't empty
// of the merchant; the name for the money's direction, the payee for money
// out (a zero amount included) and the payer for money in; the other of
// the two; or empty. A name that is only whitespace is empty. It is the
// only place the rule exists.
func (n BankNames) Party(amount sharedkernel.Decimal) string {
	forDirection, other := n.Payee, n.Payer
	if amount.IsPositive() {
		forDirection, other = n.Payer, n.Payee
	}

	for _, name := range []string{n.Merchant, forDirection, other} {
		if name = strings.TrimSpace(name); name != "" {
			return name
		}
	}

	return ""
}
