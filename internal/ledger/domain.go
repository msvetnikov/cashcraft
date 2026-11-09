package ledger

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalid = errors.New("invalid input")
	ErrMissing = errors.New("resource not found")
	ErrBudget  = errors.New("budget limit exceeded")
)

type Transaction struct {
	ID          int64  `json:"id"`
	AmountCents int64  `json:"amount_cents"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"`
}

type Budget struct {
	Category   string `json:"category"`
	LimitCents int64  `json:"limit_cents"`
}

type CategorySummary struct {
	Category      string  `json:"category"`
	SpentCents    int64   `json:"spent_cents"`
	LimitCents    int64   `json:"limit_cents"`
	BudgetPercent float64 `json:"budget_percent"`
}

type Summary struct {
	TotalCents int64             `json:"total_cents"`
	Categories []CategorySummary `json:"categories"`
}

func category(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 100 || strings.ContainsFunc(value, unicode.IsControl) {
		return "", fmt.Errorf("%w: category must contain 1 to 100 printable characters", ErrInvalid)
	}
	return value, nil
}

func positiveAmount(cents int64) error {
	if cents <= 0 || cents > 99_999_999_999_999 {
		return fmt.Errorf("%w: amount must be between 1 and 99999999999999 cents", ErrInvalid)
	}
	return nil
}

func validDate(value string) bool {
	date, err := time.Parse(time.DateOnly, value)
	return err == nil && date.Year() >= 1 && date.Format(time.DateOnly) == value
}

func validatePeriod(from, to string) error {
	if !validDate(from) || !validDate(to) || from > to {
		return fmt.Errorf("%w: expected an inclusive date interval in YYYY-MM-DD format", ErrInvalid)
	}
	return nil
}

func normalizeTransaction(t Transaction) (Transaction, error) {
	var err error
	if t.Category, err = category(t.Category); err != nil {
		return t, err
	}
	if err := positiveAmount(t.AmountCents); err != nil {
		return t, err
	}
	t.Description = strings.TrimSpace(t.Description)
	if !utf8.ValidString(t.Description) || utf8.RuneCountInString(t.Description) > 1000 || strings.ContainsRune(t.Description, 0) {
		return t, fmt.Errorf("%w: invalid description", ErrInvalid)
	}
	if !validDate(t.Date) {
		return t, fmt.Errorf("%w: expected date in YYYY-MM-DD format", ErrInvalid)
	}
	return t, nil
}
