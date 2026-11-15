package ledger

import (
	"context"
	"errors"
	"testing"
	"time"
)

type reportRepo struct {
	Repository
	revision                 int64
	reportReads, budgetReads int
}

func (r *reportRepo) Revision(context.Context, string) (int64, error) { return r.revision, nil }
func (r *reportRepo) Summary(ctx context.Context, user, from, to string) (Summary, error) {
	r.reportReads++
	return Summary{TotalCents: int64(r.reportReads)}, nil
}
func (r *reportRepo) Budgets(ctx context.Context, user string) ([]Budget, error) {
	r.budgetReads++
	return []Budget{{Category: "food", LimitCents: 10}}, nil
}

type testCache struct {
	values map[string][]byte
	ttls   map[string]time.Duration
	broken bool
}

func (c *testCache) Get(ctx context.Context, k string) ([]byte, bool, error) {
	if c.broken {
		return nil, false, errors.New("redis offline")
	}
	v, ok := c.values[k]
	return v, ok, nil
}
func (c *testCache) Set(ctx context.Context, k string, v []byte, d time.Duration) error {
	c.values[k] = v
	c.ttls[k] = d
	return nil
}

func TestScopedReportAndBudgetCache(t *testing.T) {
	repo := &reportRepo{}
	cache := &testCache{values: map[string][]byte{}, ttls: map[string]time.Duration{}}
	svc := New(repo, cache, 30*time.Second, 20*time.Second)
	ctx := context.Background()
	report := func(user, from string, want int64) {
		t.Helper()
		s, err := svc.Summary(ctx, user, from, "2026-11-30")
		if err != nil || s.TotalCents != want {
			t.Fatalf("report=%+v error=%v want=%d", s, err, want)
		}
	}
	report("a", "2026-11-01", 1)
	report("a", "2026-11-01", 1)
	report("b", "2026-11-01", 2)
	report("a", "2026-11-02", 3)
	for i := 0; i < 2; i++ {
		b, err := svc.Budgets(ctx, "a")
		if err != nil || len(b) != 1 || repo.budgetReads != 1 {
			t.Fatalf("budgets=%v err=%v reads=%d", b, err, repo.budgetReads)
		}
	}
	if cache.ttls["budgets:all:YQ:0"] != 20*time.Second || cache.ttls["report:summary:YQ:0:2026-11-01:2026-11-30"] != 30*time.Second {
		t.Fatalf("unexpected TTLs: %v", cache.ttls)
	}
	repo.revision++
	report("a", "2026-11-01", 4)
	if _, err := svc.Budgets(ctx, "a"); err != nil || repo.budgetReads != 2 {
		t.Fatal("budget mutation did not invalidate cache", err)
	}
	cache.broken = true
	report("a", "2026-11-01", 5)
}
