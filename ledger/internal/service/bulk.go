package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"sync/atomic"

	"example.com/finance-services/ledger/internal/domain"
)

const DefaultImportWorkers = 4
const MaxImportWorkers = 32

type importJob struct {
	index int
	tx    domain.Transaction
}

type importResult struct {
	index int
	err   error
}

func (s *ledgerService) ImportTransactions(
	ctx context.Context,
	items []domain.Transaction,
	workers int,
) (domain.ImportSummary, error) {
	summary := domain.ImportSummary{Errors: make([]domain.ImportError, 0)}
	if workers < 1 || workers > MaxImportWorkers {
		return summary, &domain.ValidationError{Err: fmt.Errorf(
			"workers должен быть от 1 до %d", MaxImportWorkers,
		)}
	}
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	if len(items) == 0 {
		return summary, nil
	}
	if workers > len(items) {
		workers = len(items)
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	jobs := make(chan importJob)
	results := make(chan importResult, workers)
	collected := make(chan struct{})
	var accepted, rejected int64

	// Только коллектор изменяет срез ошибок.
	go func() {
		defer close(collected)
		for result := range results {
			if result.err == nil {
				atomic.AddInt64(&accepted, 1)
				continue
			}
			atomic.AddInt64(&rejected, 1)
			summary.Errors = append(summary.Errors, domain.ImportError{
				Index: result.index,
				Error: importErrorMessage(result.index, result.err),
			})
		}
	}()

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				default:
				}

				select {
				case <-ctx.Done():
					return
				case job, ok := <-jobs:
					if !ok || ctx.Err() != nil {
						return
					}

					// Валидация, бюджет и запись выполняются тем же методом,
					// что используется при одиночном добавлении.
					_, err := s.AddTransaction(ctx, job.tx)
					if errors.Is(err, context.Canceled) ||
						errors.Is(err, context.DeadlineExceeded) {
						cancel(err)
					}

					// Даже при отмене сохраняем уже полученный результат.
					// Коллектор работает до закрытия results.
					results <- importResult{index: job.index, err: err}
				}
			}
		}()
	}

	// Единственный отправитель jobs закрывает канал и при отмене.
send:
	for i, tx := range items {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			break send
		case jobs <- importJob{index: i, tx: tx}:
		}
	}
	close(jobs)
	wg.Wait()
	close(results)
	<-collected

	summary.Accepted = atomic.LoadInt64(&accepted)
	summary.Rejected = atomic.LoadInt64(&rejected)
	sort.Slice(summary.Errors, func(i, j int) bool {
		return summary.Errors[i].Index < summary.Errors[j].Index
	})
	return summary, context.Cause(ctx)
}

func importErrorMessage(index int, err error) string {
	var invalid *domain.ValidationError
	switch {
	case errors.As(err, &invalid):
		return invalid.Error()
	case errors.Is(err, domain.ErrBudgetExceeded):
		return "budget exceeded"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err.Error()
	default:
		log.Printf("bulk import index=%d: %v", index, err)
		return "internal server error"
	}
}
