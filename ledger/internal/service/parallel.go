package service

import (
	"context"
	"log"
	"sync"
	"time"

	"example.com/finance-services/ledger/internal/domain"
)

type periodReader interface {
	Categories(context.Context, string, string) ([]string, error)
	SumInPeriod(context.Context, string, string, string) (int64, error)
}

func calculate(
	ctx context.Context,
	r periodReader,
	from, to string,
) ([]domain.ReportItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	work, cancel := context.WithCancelCause(ctx)
	heartbeatDone := make(chan struct{})

	go func() {
		ticker := time.NewTicker(400 * time.Millisecond)
		defer close(heartbeatDone)
		defer ticker.Stop()

		for {
			select {
			case <-work.Done():
				return
			case <-ticker.C:
				log.Print("report: calculating")
			}
		}
	}()

	defer func() {
		cancel(nil)
		<-heartbeatDone

		if err := ctx.Err(); err != nil {
			log.Printf("report: heartbeat stopped; ctx.Done: %v", err)
		} else {
			log.Print("report: heartbeat stopped")
		}
	}()

	names, err := r.Categories(work, from, to)
	if cause := context.Cause(work); cause != nil {
		return nil, cause
	}
	if err != nil {
		return nil, err
	}

	items := make([]domain.ReportItem, len(names))
	var workers sync.WaitGroup

	for i, name := range names {
		if work.Err() != nil {
			break
		}

		workers.Add(1)
		go func(i int, name string) {
			defer workers.Done()

			if work.Err() != nil {
				return
			}

			sum, err := r.SumInPeriod(work, name, from, to)
			if err != nil {
				cancel(err)
				return
			}

			items[i] = domain.ReportItem{
				Category: name,
				Amount:   sum,
			}
		}(i, name)
	}

	workers.Wait()

	if err := context.Cause(work); err != nil {
		return nil, err
	}

	return items, nil
}
