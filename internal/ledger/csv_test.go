package ledger

import (
	"context"
	"encoding/csv"
	"errors"
	"strings"
	"testing"
)

type csvRepo struct {
	Repository
	user string
	rows []Transaction
}

func (r *csvRepo) SaveTransaction(_ context.Context, user string, t Transaction) (Transaction, error) {
	if user != r.user {
		return Transaction{}, errors.New("unexpected tenant")
	}
	if t.AmountCents > 5000 {
		return Transaction{}, ErrBudget
	}
	r.rows = append(r.rows, t)
	return t, nil
}

func (r *csvRepo) Transactions(_ context.Context, user string) ([]Transaction, error) {
	if user != r.user {
		return nil, errors.New("unexpected tenant")
	}
	return r.rows, nil
}

func TestCSVRoundTripAndRowErrors(t *testing.T) {
	r := &csvRepo{user: "alice"}
	s := New(r, nil, 0, 0)
	data := "\uFEFFdate,category,amount_cents,description\n2026-11-01,Food,42,\"milk,\neggs\"\n2026-11-02,Food,xx,juice\n2026-11-03,Food,9000,dinner\n"
	result, err := s.ImportCSV(context.Background(), "alice", []byte(data))
	if err != nil || result.Imported != 1 || len(result.Errors) != 2 || result.Errors[0].Row != 4 || result.Errors[1].Row != 5 {
		t.Fatalf("import=%+v err=%v", result, err)
	}
	export, err := s.ExportCSV(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(string(export))).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][3] != "milk,\neggs" {
		t.Fatalf("bad export: %q, %v", export, err)
	}
}

func TestMalformedCSVDoesNotApplyPrefix(t *testing.T) {
	r := &csvRepo{user: "alice"}
	s := New(r, nil, 0, 0)
	data := "date,category,amount_cents,description\n2026-11-01,Food,2,ok\n2026-11-01,Food,3,\"broken\n"
	_, err := s.ImportCSV(context.Background(), "alice", []byte(data))
	if !errors.Is(err, ErrInvalid) || len(r.rows) != 0 {
		t.Fatalf("bad write on malformed CSV: %+v, %v", r.rows, err)
	}
}
