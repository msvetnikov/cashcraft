package postgres_test

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"cashcraft/internal/ledger"
	"cashcraft/internal/ledger/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Set TEST_DATABASE_URL to run against a database with the Goose migrations applied.
func TestBudgetWriteConcurrency(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	user := "integration-" + rand.Text()
	defer func() {
		for _, query := range []string{"DELETE FROM transactions WHERE user_id=$1", "DELETE FROM budgets WHERE user_id=$1", "DELETE FROM ledger_revisions WHERE user_id=$1"} {
			if _, err := pool.Exec(context.Background(), query, user); err != nil {
				t.Error(err)
			}
		}
	}()
	store := postgres.New(pool)
	b := ledger.Budget{Category: "Питание", LimitCents: 150}
	if _, err := store.SaveBudget(ctx, user, b); err != nil {
		t.Fatal(err)
	}
	input := ledger.Transaction{Category: b.Category, AmountCents: 100, Date: "2026-11-15"}
	start := make(chan struct{})
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			_, err := store.SaveTransaction(ctx, user, input)
			errs <- err
		}()
	}
	close(start)
	var success, conflict int
	for i := 0; i < 2; i++ {
		switch err := <-errs; {
		case err == nil:
			success++
		case errors.Is(err, ledger.ErrBudget):
			conflict++
		default:
			t.Fatalf("unexpected write error: %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("%d successes and %d conflicts", success, conflict)
	}
	items, err := store.Transactions(ctx, user)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	tx := items[0]
	tx.AmountCents = 150
	if _, err := store.SaveTransaction(ctx, user, tx); err != nil {
		t.Fatalf("exact limit: %v", err)
	}
	if _, err := store.SaveBudget(ctx, user, ledger.Budget{Category: b.Category, LimitCents: 149}); !errors.Is(err, ledger.ErrBudget) {
		t.Fatalf("lowered budget: %v", err)
	}
	fetched, err := store.Budgets(ctx, user)
	if err != nil || len(fetched) != 1 || fetched[0] != b {
		t.Fatalf("budgets=%v err=%v", fetched, err)
	}
	if _, err := store.Transaction(ctx, user+"-other", tx.ID); !errors.Is(err, ledger.ErrMissing) {
		t.Fatalf("cross-user read: %v", err)
	}
	summary, err := store.Summary(ctx, user, input.Date, input.Date)
	if err != nil || len(summary.Categories) != 1 || summary.TotalCents != 150 || summary.Categories[0].BudgetPercent != 100 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	if err := store.DeleteTransaction(ctx, user, tx.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteBudget(ctx, user, b.Category); err != nil {
		t.Fatal(err)
	}
}
