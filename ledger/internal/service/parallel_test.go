package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

func (e *expensesFake) Categories(
	ctx context.Context, from, to string,
) ([]string, error) {
	rows, err := e.Summary(ctx, from, to)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(rows))
	for i, v := range rows {
		names[i] = v.Category
	}
	return names, nil
}

func (e *expensesFake) SumInPeriod(
	ctx context.Context, name, from, to string,
) (int64, error) {
	for _, v := range e.sums {
		if v.Category == name {
			return v.Amount, ctx.Err()
		}
	}
	return 0, ctx.Err()
}

type blockedReader struct {
	started chan string
	stopped chan string
	release chan struct{}
	fail    error
}

func (*blockedReader) Categories(context.Context, string, string) ([]string, error) {
	return []string{"a", "b", "c"}, nil
}

func (r *blockedReader) SumInPeriod(
	ctx context.Context, name, from, to string,
) (int64, error) {
	r.started <- name
	defer func() { r.stopped <- name }()

	if name == "b" {
		select {
		case <-r.release:
			return 0, r.fail
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}

	<-ctx.Done()
	return 0, ctx.Err()
}

func TestReportWorkerLifetime(t *testing.T) {
	for _, mode := range []string{"client cancel", "SQL error"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			r := &blockedReader{
				started: make(chan string, 3),
				stopped: make(chan string, 3),
				release: make(chan struct{}),
				fail:    errors.New("SQL failed"),
			}

			done := make(chan error, 1)
			go func() {
				_, err := calculate(ctx, r, "2026-01-01", "2026-01-31")
				done <- err
			}()

			// Если расчёт последовательный, три работника сюда не дойдут.
			for i := 0; i < 3; i++ {
				select {
				case <-r.started:
				case <-time.After(2 * time.Second):
					t.Fatal("workers did not overlap")
				}
			}

			var want error = context.Canceled
			if mode == "SQL error" {
				want = r.fail
				close(r.release)
			} else {
				cancel()
			}

			select {
			case err := <-done:
				if !errors.Is(err, want) {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("report did not stop")
			}

			if len(r.stopped) != 3 {
				t.Fatal("returned with workers still running")
			}
		})
	}
}
