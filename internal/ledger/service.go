package ledger

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// Repository implementations enforce budget checks in the same transaction as a write.
type Repository interface {
	SaveTransaction(context.Context, string, Transaction) (Transaction, error)
	Transaction(context.Context, string, int64) (Transaction, error)
	Transactions(context.Context, string) ([]Transaction, error)
	DeleteTransaction(context.Context, string, int64) error
	SaveBudget(context.Context, string, Budget) (Budget, error)
	Budget(context.Context, string, string) (Budget, error)
	Budgets(context.Context, string) ([]Budget, error)
	DeleteBudget(context.Context, string, string) error
	Summary(context.Context, string, string, string) (Summary, error)
	Revision(context.Context, string) (int64, error)
}

type Cache interface {
	Get(context.Context, string) ([]byte, bool, error)
	Set(context.Context, string, []byte, time.Duration) error
}

type Service struct {
	repo                 Repository
	cache                Cache
	reportTTL, budgetTTL time.Duration
}

func New(repo Repository, cache Cache, reportTTL, budgetTTL time.Duration) *Service {
	return &Service{repo: repo, cache: cache, reportTTL: reportTTL, budgetTTL: budgetTTL}
}

func (s *Service) SaveTransaction(ctx context.Context, user string, txn Transaction) (Transaction, error) {
	txn, err := normalizeTransaction(txn)
	if err != nil {
		return Transaction{}, err
	}
	return s.repo.SaveTransaction(ctx, user, txn)
}

func (s *Service) Transaction(ctx context.Context, user string, id int64) (Transaction, error) {
	return s.repo.Transaction(ctx, user, id)
}

func (s *Service) Transactions(ctx context.Context, user string) ([]Transaction, error) {
	return s.repo.Transactions(ctx, user)
}

func (s *Service) DeleteTransaction(ctx context.Context, user string, id int64) error {
	return s.repo.DeleteTransaction(ctx, user, id)
}

func (s *Service) SaveBudget(ctx context.Context, user string, b Budget) (Budget, error) {
	name, err := category(b.Category)
	if err != nil {
		return Budget{}, err
	}
	if err := positiveAmount(b.LimitCents); err != nil {
		return Budget{}, err
	}
	b.Category = name
	return s.repo.SaveBudget(ctx, user, b)
}

func (s *Service) Budget(ctx context.Context, user, name string) (Budget, error) {
	name, err := category(name)
	if err != nil {
		return Budget{}, err
	}
	return s.repo.Budget(ctx, user, name)
}

func (s *Service) DeleteBudget(ctx context.Context, user, name string) error {
	name, err := category(name)
	if err != nil {
		return err
	}
	return s.repo.DeleteBudget(ctx, user, name)
}

func (s *Service) Budgets(ctx context.Context, user string) ([]Budget, error) {
	return cached(ctx, s, user, "budgets:all", "", s.budgetTTL, func() ([]Budget, error) {
		return s.repo.Budgets(ctx, user)
	})
}

func (s *Service) Summary(ctx context.Context, user, from, to string) (Summary, error) {
	if err := validatePeriod(from, to); err != nil {
		return Summary{}, err
	}
	return cached(ctx, s, user, "report:summary", ":"+from+":"+to, s.reportTTL, func() (Summary, error) {
		return s.repo.Summary(ctx, user, from, to)
	})
}

// A mutation advances the user's revision inside its SQL transaction. A reader
// that started before that commit can only populate an obsolete, expiring key.
func cached[T any](ctx context.Context, s *Service, user, kind, suffix string, ttl time.Duration, load func() (T, error)) (T, error) {
	if s.cache == nil {
		return load()
	}
	rev, err := s.repo.Revision(ctx, user)
	if err != nil {
		var zero T
		return zero, err
	}
	key := fmt.Sprintf("%s:%s:%d%s", kind, base64.RawURLEncoding.EncodeToString([]byte(user)), rev, suffix)
	data, found, err := s.cache.Get(ctx, key)
	var value T
	if err != nil {
		slog.Warn("redis read", "kind", kind, "error", err)
	} else if found && json.Unmarshal(data, &value) == nil {
		slog.Info("cache hit", "kind", kind)
		return value, nil
	}
	slog.Info("cache miss", "kind", kind)
	value, err = load()
	if err != nil {
		return value, err
	}
	data, err = json.Marshal(value)
	if err == nil {
		err = s.cache.Set(ctx, key, data, ttl)
	}
	if err != nil {
		slog.Warn("cache write", "kind", kind, "error", err)
	}
	return value, nil
}
