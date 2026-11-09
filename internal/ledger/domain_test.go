package ledger

import (
	"errors"
	"strings"
	"testing"
)

func TestTransactionValidation(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Transaction)
		valid  bool
	}{
		{"minimum", func(t *Transaction) {}, true},
		{"zero amount", func(t *Transaction) { t.AmountCents = 0 }, false},
		{"negative amount", func(t *Transaction) { t.AmountCents = -1 }, false},
		{"amount too large", func(t *Transaction) { t.AmountCents = 100_000_000_000_000 }, false},
		{"blank category", func(t *Transaction) { t.Category = "   " }, false},
		{"category control", func(t *Transaction) { t.Category = "ab\ncd" }, false},
		{"unicode category", func(t *Transaction) { t.Category = strings.Repeat("я", 100) }, true},
		{"long description", func(t *Transaction) { t.Description = strings.Repeat("щ", 1001) }, false},
		{"nul", func(t *Transaction) { t.Description = "a\x00b" }, false},
		{"invalid date", func(t *Transaction) { t.Date = "2026-02-29" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := Transaction{AmountCents: 1, Category: " Еда ", Date: "2024-02-29", Description: " чек "}
			tc.change(&input)
			got, err := normalizeTransaction(input)
			if tc.valid && (err != nil || got.Category != strings.TrimSpace(input.Category) || got.Description != "чек") {
				t.Fatalf("transaction=%+v err=%v", got, err)
			}
			if !tc.valid && !errors.Is(err, ErrInvalid) {
				t.Errorf("expected validation error, got %v", err)
			}
		})
	}
}

func TestReportInterval(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		valid    bool
	}{
		{"2026-11-01", "2026-11-01", true}, {"2026-11-01", "2026-11-30", true},
		{"2026-11-30", "2026-11-01", false}, {"0000-01-01", "2026-11-30", false}, {"2026-11-1", "2026-11-30", false},
	} {
		t.Run(tc.from+"/"+tc.to, func(t *testing.T) {
			if got := validatePeriod(tc.from, tc.to); (got == nil) != tc.valid {
				t.Errorf("error=%v, want valid=%v", got, tc.valid)
			}
		})
	}
}
