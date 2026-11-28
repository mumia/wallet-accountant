package domain_test

import (
	"testing"

	"github.com/mumia/wallet-accountant/internal/ingestion/domain"
	"github.com/mumia/wallet-accountant/internal/sharedkernel"
)

func TestParty(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		names  domain.BankNames
		amount string
		want   string
	}{
		"merchant, money out":        {domain.BankNames{Payer: "ME", Payee: "SUMUP *CAFE LUA", Merchant: "Cafe Lua"}, "-3.20", "Cafe Lua"},
		"merchant, money in":         {domain.BankNames{Payer: "SHOP", Payee: "ME", Merchant: "Shop"}, "10", "Shop"},
		"merchant alone":             {domain.BankNames{Merchant: "Shop"}, "10", "Shop"},
		"money out, payer and payee": {domain.BankNames{Payer: "ME", Payee: "LANDLORD"}, "-800", "LANDLORD"},
		"money in, payer and payee":  {domain.BankNames{Payer: "ACME LDA", Payee: "ME"}, "2500", "ACME LDA"},
		"money out, only payer":      {domain.BankNames{Payer: "ME"}, "-5", "ME"},
		"money in, only payee":       {domain.BankNames{Payee: "ME"}, "5", "ME"},
		"zero, payer and payee":      {domain.BankNames{Payer: "ME", Payee: "BANK"}, "0", "BANK"},
		"zero, only payer":           {domain.BankNames{Payer: "ME"}, "0", "ME"},
		"no names":                   {domain.BankNames{}, "-5", ""},
		"only whitespace":            {domain.BankNames{Payer: " ", Payee: "\t", Merchant: "  "}, "-5", ""},
		"whitespace merchant":        {domain.BankNames{Payee: "BANK", Merchant: " "}, "-5", "BANK"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			amount, err := sharedkernel.ParseDecimal(tc.amount)
			if err != nil {
				t.Fatal(err)
			}

			if got := tc.names.Party(amount); got != tc.want {
				t.Errorf("Party = %q, want %q", got, tc.want)
			}
		})
	}
}
