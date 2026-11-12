package postgres

import (
	"context"
	"errors"

	"cashcraft/internal/ledger"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) Revision(ctx context.Context, user string) (int64, error) {
	var rev int64
	err := r.pool.QueryRow(ctx, "SELECT COALESCE((SELECT revision FROM ledger_revisions WHERE user_id=$1),0)", user).Scan(&rev)
	return rev, err
}

// Updating this row first serializes all writers for a user, including the
// first budget or expense in a category. READ COMMITTED gives the subsequent
// budget check a fresh snapshot after a concurrent writer releases the lock.
func (r *Repository) write(ctx context.Context, user string, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ledger_revisions(user_id, revision) VALUES ($1,1)
			ON CONFLICT(user_id) DO UPDATE SET revision=ledger_revisions.revision+1`, user)
		if err != nil {
			return err
		}
		return fn(tx)
	})
}

func checkBudget(ctx context.Context, tx pgx.Tx, user, category string) error {
	var over bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM budgets b WHERE b.user_id=$1 AND b.category=$2 AND b.limit_cents <
		(SELECT COALESCE(SUM(amount_cents),0) FROM transactions WHERE user_id=$1 AND category=$2))`,
		user, category).Scan(&over)
	if err != nil {
		return err
	}
	if over {
		return ledger.ErrBudget
	}
	return nil
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.ErrMissing
	}
	return err
}

func (r *Repository) SaveTransaction(ctx context.Context, user string, t ledger.Transaction) (ledger.Transaction, error) {
	err := r.write(ctx, user, func(tx pgx.Tx) error {
		var err error
		if t.ID == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO transactions(user_id,amount_cents,category,description,spent_on)
				VALUES ($1,$2,$3,$4,$5::text::date) RETURNING id`,
				user, t.AmountCents, t.Category, t.Description, t.Date).Scan(&t.ID)
		} else {
			err = tx.QueryRow(ctx, `UPDATE transactions SET amount_cents=$2,category=$3,description=$4,spent_on=$5::text::date
				WHERE user_id=$1 AND id=$6 RETURNING id`,
				user, t.AmountCents, t.Category, t.Description, t.Date, t.ID).Scan(&t.ID)
		}
		if err != nil {
			return missing(err)
		}
		return checkBudget(ctx, tx, user, t.Category)
	})
	return t, err
}

const transactionFields = "id,amount_cents,category,description,to_char(spent_on,'YYYY-MM-DD')"

func scanTransaction(row pgx.Row) (ledger.Transaction, error) {
	var t ledger.Transaction
	err := row.Scan(&t.ID, &t.AmountCents, &t.Category, &t.Description, &t.Date)
	return t, missing(err)
}

func (r *Repository) Transaction(ctx context.Context, user string, id int64) (ledger.Transaction, error) {
	return scanTransaction(r.pool.QueryRow(ctx, "SELECT "+transactionFields+" FROM transactions WHERE user_id=$1 AND id=$2", user, id))
}

func (r *Repository) Transactions(ctx context.Context, user string) ([]ledger.Transaction, error) {
	rows, err := r.pool.Query(ctx, "SELECT "+transactionFields+" FROM transactions WHERE user_id=$1 ORDER BY spent_on,id", user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ledger.Transaction, error) { return scanTransaction(row) })
}

func (r *Repository) DeleteTransaction(ctx context.Context, user string, id int64) error {
	return r.write(ctx, user, func(tx pgx.Tx) error {
		var removed int64
		return missing(tx.QueryRow(ctx, "DELETE FROM transactions WHERE user_id=$1 AND id=$2 RETURNING id", user, id).Scan(&removed))
	})
}

func (r *Repository) SaveBudget(ctx context.Context, user string, b ledger.Budget) (ledger.Budget, error) {
	err := r.write(ctx, user, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO budgets(user_id,category,limit_cents) VALUES ($1,$2,$3)
			ON CONFLICT(user_id,category) DO UPDATE SET limit_cents=EXCLUDED.limit_cents`, user, b.Category, b.LimitCents)
		if err != nil {
			return err
		}
		return checkBudget(ctx, tx, user, b.Category)
	})
	return b, err
}

func (r *Repository) Budget(ctx context.Context, user, category string) (ledger.Budget, error) {
	var b ledger.Budget
	err := r.pool.QueryRow(ctx, "SELECT category,limit_cents FROM budgets WHERE user_id=$1 AND category=$2", user, category).Scan(&b.Category, &b.LimitCents)
	return b, missing(err)
}

func (r *Repository) Budgets(ctx context.Context, user string) ([]ledger.Budget, error) {
	rows, err := r.pool.Query(ctx, "SELECT category,limit_cents FROM budgets WHERE user_id=$1 ORDER BY category", user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ledger.Budget])
}

func (r *Repository) DeleteBudget(ctx context.Context, user, category string) error {
	return r.write(ctx, user, func(tx pgx.Tx) error {
		var removed string
		return missing(tx.QueryRow(ctx, "DELETE FROM budgets WHERE user_id=$1 AND category=$2 RETURNING category", user, category).Scan(&removed))
	})
}

func (r *Repository) Summary(ctx context.Context, user, from, to string) (ledger.Summary, error) {
	rows, err := r.pool.Query(ctx, `WITH spend AS (
			SELECT category,SUM(amount_cents) spent FROM transactions
			WHERE user_id=$1 AND spent_on BETWEEN $2::text::date AND $3::text::date GROUP BY category
		), limits AS (
			SELECT category,limit_cents FROM budgets WHERE user_id=$1
		)
		SELECT category,COALESCE(spent,0)::bigint,COALESCE(limit_cents,0),
			COALESCE(ROUND(100*spent/limit_cents,2),0)::double precision,
			COALESCE(SUM(spent) OVER (),0)::bigint
		FROM spend FULL OUTER JOIN limits USING(category) ORDER BY category`, user, from, to)
	if err != nil {
		return ledger.Summary{}, err
	}
	defer rows.Close()
	result := ledger.Summary{Categories: []ledger.CategorySummary{}}
	for rows.Next() {
		var c ledger.CategorySummary
		if err := rows.Scan(&c.Category, &c.SpentCents, &c.LimitCents, &c.BudgetPercent, &result.TotalCents); err != nil {
			return ledger.Summary{}, err
		}
		result.Categories = append(result.Categories, c)
	}
	return result, rows.Err()
}
