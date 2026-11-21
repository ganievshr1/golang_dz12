package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"example.com/finance-services/ledger/internal/domain"
)

type importWorkFunc func(context.Context, []string,
	func(domain.BudgetRepository, domain.ExpenseRepository) error) error

func (f importWorkFunc) Within(ctx context.Context, names []string,
	fn func(domain.BudgetRepository, domain.ExpenseRepository) error) error {
	return f(ctx, names, fn)
}

// Для теста имитируем атомарную проверку бюджета и запись в БД.
func importFixture() (Service, *expensesFake) {
	b := &budgetsFake{data: map[string]domain.Budget{
		"food": {Category: "food", Limit: 5},
	}}
	e := &expensesFake{}
	var mu sync.Mutex
	w := importWorkFunc(func(ctx context.Context, _ []string,
		fn func(domain.BudgetRepository, domain.ExpenseRepository) error) error {
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		return fn(b, e)
	})
	return New(b, e, w, nil), e
}

func importItems(n int) []domain.Transaction {
	items := make([]domain.Transaction, n)
	for i := range items {
		items[i] = domain.Transaction{
			Amount: 1, Category: "food", Date: "2026-11-20",
		}
	}
	return items
}

func TestImportMixedResults(t *testing.T) {
	s, e := importFixture()
	items := importItems(24)
	items[20].Amount = 0
	items[21].Category = " "
	items[22].Date = "2026-02-30"
	items[23].Category = "no-budget"

	result, err := s.ImportTransactions(context.Background(), items, 8)
	if err != nil || result.Accepted != 6 || result.Rejected != 18 ||
		len(result.Errors) != 18 || len(e.data) != 6 {
		t.Fatalf("result=%+v saved=%d err=%v", result, len(e.data), err)
	}
	previous, budgetErrors, spent := -1, 0, 0
	for _, failure := range result.Errors {
		if failure.Index <= previous || failure.Index >= len(items) || failure.Error == "" {
			t.Fatalf("invalid error order: %+v", result.Errors)
		}
		previous = failure.Index
		if failure.Error == "budget exceeded" {
			budgetErrors++
		}
	}
	for _, tx := range e.data {
		if tx.Category == "food" {
			spent += tx.Amount
		}
	}
	if budgetErrors != 15 || spent != 5 {
		t.Fatalf("budgetErrors=%d spent=%d", budgetErrors, spent)
	}
}

func TestImportWorkerLimitAndCancellation(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			want := context.Canceled
			if mode == "deadline" {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
				want = context.DeadlineExceeded
			}
			defer cancel()
			started := make(chan struct{}, 30)
			var active int64
			w := importWorkFunc(func(ctx context.Context, _ []string,
				_ func(domain.BudgetRepository, domain.ExpenseRepository) error) error {
				atomic.AddInt64(&active, 1)
				defer atomic.AddInt64(&active, -1)
				started <- struct{}{}
				<-ctx.Done()
				return ctx.Err()
			})
			s := New(nil, nil, w, nil)
			type outcome struct {
				summary domain.ImportSummary
				err     error
			}
			done := make(chan outcome, 1)
			go func() {
				result, err := s.ImportTransactions(ctx, importItems(30), 3)
				done <- outcome{result, err}
			}()
			for i := 0; i < 3; i++ {
				select {
				case <-started:
				case <-time.After(2 * time.Second):
					t.Fatal("three workers did not start concurrently")
				}
			}
			if mode == "cancel" {
				cancel()
			}
			select {
			case got := <-done:
				if !errors.Is(got.err, want) || got.summary.Accepted != 0 ||
					got.summary.Rejected != 3 || len(got.summary.Errors) != 3 {
					t.Fatalf("result=%+v err=%v", got.summary, got.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("import did not stop")
			}
			if atomic.LoadInt64(&active) != 0 || len(started) != 0 {
				t.Fatal("workers still running or worker limit exceeded")
			}
		})
	}
}

func TestImportPartialResult(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	calls := 0
	w := importWorkFunc(func(ctx context.Context, _ []string,
		_ func(domain.BudgetRepository, domain.ExpenseRepository) error) error {
		calls++ // Один воркер в этом сценарии.
		if calls == 1 {
			return nil
		}
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	s := New(nil, nil, w, nil)
	done := make(chan struct{})
	var result domain.ImportSummary
	var err error
	go func() {
		defer close(done)
		result, err = s.ImportTransactions(ctx, importItems(5), 1)
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("second operation did not start")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("import did not stop")
	}
	if !errors.Is(err, context.Canceled) || result.Accepted != 1 ||
		result.Rejected != 1 || len(result.Errors) != 1 || result.Errors[0].Index != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestImportEdgeCases(t *testing.T) {
	s, _ := importFixture()
	ctx := context.Background()
	for _, workers := range []int{0, -1, MaxImportWorkers + 1} {
		_, err := s.ImportTransactions(ctx, importItems(1), workers)
		var invalid *domain.ValidationError
		if !errors.As(err, &invalid) {
			t.Fatalf("workers=%d err=%v", workers, err)
		}
	}
	empty, err := s.ImportTransactions(ctx, nil, 4)
	if err != nil || empty.Accepted != 0 || empty.Rejected != 0 || empty.Errors == nil {
		t.Fatal(empty, err)
	}
	one, err := s.ImportTransactions(ctx, importItems(1), MaxImportWorkers)
	if err != nil || one.Accepted != 1 || one.Rejected != 0 || one.Errors == nil {
		t.Fatal(one, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	before, err := s.ImportTransactions(canceled, importItems(10), 4)
	if !errors.Is(err, context.Canceled) || before.Accepted != 0 || before.Rejected != 0 {
		t.Fatal(before, err)
	}

	for _, cause := range []error{errors.New("private SQL details"), context.DeadlineExceeded} {
		w := importWorkFunc(func(context.Context, []string,
			func(domain.BudgetRepository, domain.ExpenseRepository) error) error {
			return cause
		})
		broken := New(nil, nil, w, nil)
		got, err := broken.ImportTransactions(ctx, importItems(1), 1)
		if got.Rejected != 1 || len(got.Errors) != 1 {
			t.Fatal(got, err)
		}
		if errors.Is(cause, context.DeadlineExceeded) {
			if !errors.Is(err, cause) {
				t.Fatal(err)
			}
		} else if err != nil || got.Errors[0].Error != "internal server error" {
			t.Fatal("private error exposed", got, err)
		}
	}
}
