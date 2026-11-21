package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/finance-services/ledger"
)

// Дополняем заглушку из handler_test.go новым методом интерфейса.
func (s *fakeService) ImportTransactions(context.Context, []ledger.Transaction, int) (ledger.ImportSummary, error) {
	return ledger.ImportSummary{}, s.err
}

type importServiceFake struct {
	fakeService
	importFn func(context.Context, []ledger.Transaction, int) (ledger.ImportSummary, error)
}

func (s *importServiceFake) ImportTransactions(ctx context.Context, items []ledger.Transaction, workers int) (ledger.ImportSummary, error) {
	return s.importFn(ctx, items, workers)
}

func TestBulkHTTP(t *testing.T) {
	t.Setenv("REQUEST_TIMEOUT", "2s")
	for _, query := range []string{"", "?workers=2"} {
		var gotItems []ledger.Transaction
		var gotWorkers int
		s := &importServiceFake{importFn: func(ctx context.Context, items []ledger.Transaction, workers int) (ledger.ImportSummary, error) {
			if _, ok := ctx.Deadline(); !ok {
				return ledger.ImportSummary{}, errors.New("missing request deadline")
			}
			gotItems, gotWorkers = items, workers
			return ledger.ImportSummary{Accepted: 1, Rejected: 1,
				Errors: []ledger.ImportError{{Index: 1, Error: "budget exceeded"}}}, nil
		}}
		h := NewHandler(s, log.New(io.Discard, "", 0))
		w := request(t, h, "POST", "/api/transactions/bulk"+query,
			`[{"amount":450,"category":"еда","description":"ланч","date":"2026-11-20"},{"amount":900,"category":"еда","date":"2026-11-20"}]`, 200)
		var got ImportSummaryResponse
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		want := ImportSummaryResponse{Accepted: 1, Rejected: 1,
			Errors: []ImportErrorResponse{{Index: 1, Error: "budget exceeded"}}}
		workers := ledger.DefaultImportWorkers
		if query != "" {
			workers = 2
		}
		if !reflect.DeepEqual(got, want) || gotWorkers != workers || len(gotItems) != 2 ||
			gotItems[0] != (ledger.Transaction{Amount: 450, Category: "еда", Description: "ланч", Date: "2026-11-20"}) {
			t.Fatalf("response=%+v workers=%d items=%+v", got, gotWorkers, gotItems)
		}
	}

	s := &importServiceFake{importFn: func(context.Context, []ledger.Transaction, int) (ledger.ImportSummary, error) {
		return ledger.ImportSummary{}, nil
	}}
	h := NewHandler(s, nil)
	w := request(t, h, "POST", "/api/transactions/bulk", "[]", 200)
	if strings.TrimSpace(w.Body.String()) != `{"accepted":0,"rejected":0,"errors":[]}` {
		t.Fatal(w.Body)
	}
}

func TestBulkInvalidRequests(t *testing.T) {
	t.Setenv("REQUEST_TIMEOUT", "2s")
	calls := 0
	s := &importServiceFake{importFn: func(context.Context, []ledger.Transaction, int) (ledger.ImportSummary, error) {
		calls++
		return ledger.ImportSummary{}, nil
	}}
	h := NewHandler(s, nil)
	for _, body := range []string{"", "null", "{}", "[", `[{"amount":"bad"}]`,
		`[{"unknown":1}]`, "[] []", "[] broken", strings.Repeat(" ", maxBodyBytes+1)} {
		request(t, h, "POST", "/api/transactions/bulk", body, 400)
	}
	for _, query := range []string{"0", "-1", "33", "bad", "", "1&workers=2"} {
		request(t, h, "POST", "/api/transactions/bulk?workers="+query, "[]", 400)
	}
	w := request(t, h, "GET", "/api/transactions/bulk", "", 405)
	if calls != 0 || w.Header().Get("Allow") != "POST" {
		t.Fatal("invalid request reached service")
	}
}

func TestBulkTimeout(t *testing.T) {
	t.Setenv("REQUEST_TIMEOUT", "50ms")
	stopped := make(chan error, 1)
	s := &importServiceFake{importFn: func(ctx context.Context, _ []ledger.Transaction, _ int) (ledger.ImportSummary, error) {
		<-ctx.Done()
		stopped <- ctx.Err()
		return ledger.ImportSummary{Accepted: 1}, ctx.Err()
	}}
	h := NewHandler(s, log.New(io.Discard, "", 0))
	w := request(t, h, "POST", "/api/transactions/bulk", "[]", 504)
	if strings.TrimSpace(w.Body.String()) != `{"error":"request timeout"}` {
		t.Fatal(w.Body)
	}
	select {
	case err := <-stopped:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("service did not receive cancellation")
	}
}

func TestBulkServiceErrors(t *testing.T) {
	t.Setenv("REQUEST_TIMEOUT", "2s")
	for _, tc := range []struct {
		err    error
		status int
	}{
		{context.Canceled, 504},
		{context.DeadlineExceeded, 504},
		{&ledger.ValidationError{Err: errors.New("invalid workers")}, 400},
		{errors.New("private failure"), 500},
	} {
		s := &importServiceFake{importFn: func(context.Context, []ledger.Transaction, int) (ledger.ImportSummary, error) {
			return ledger.ImportSummary{}, tc.err
		}}
		h := NewHandler(s, log.New(io.Discard, "", 0))
		request(t, h, "POST", "/api/transactions/bulk", "[]", tc.status)
	}
	// Отмена до начала запроса не должна вызывать сервис.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	NewHandler(nil, nil).ServeHTTP(w,
		httptest.NewRequest(http.MethodPost, "/api/transactions/bulk", strings.NewReader("[]")).WithContext(ctx))
	if w.Code != 504 {
		t.Fatal(w.Code, w.Body)
	}
}
