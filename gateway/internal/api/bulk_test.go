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

	pb "example.com/finance-services/gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type importServiceFake struct {
	fakeService
	importFn func(context.Context, *pb.ImportTransactionsRequest) (*pb.ImportTransactionsResponse, error)
}

func (s *importServiceFake) ImportTransactions(
	ctx context.Context, req *pb.ImportTransactionsRequest, _ ...grpc.CallOption,
) (*pb.ImportTransactionsResponse, error) {
	return s.importFn(ctx, req)
}

func TestBulkHTTP(t *testing.T) {
	t.Setenv("REQUEST_TIMEOUT", "2s")

	for _, query := range []string{"", "?workers=2"} {
		var gotItems []*pb.CreateTransactionRequest
		var gotWorkers int32

		s := &importServiceFake{
			importFn: func(ctx context.Context, req *pb.ImportTransactionsRequest) (*pb.ImportTransactionsResponse, error) {
				if _, ok := ctx.Deadline(); !ok {
					return nil, errors.New("missing request deadline")
				}

				gotItems, gotWorkers = req.Items, req.Workers

				return &pb.ImportTransactionsResponse{
					Accepted: 1,
					Rejected: 1,
					Errors:   []*pb.ImportError{{Index: 1, Error: "budget exceeded"}},
				}, nil
			},
		}

		h := NewHandler(s, log.New(io.Discard, "", 0))
		w := request(t, h, "POST", "/api/transactions/bulk"+query,
			`[{"amount":450,"category":"еда","description":"ланч","date":"2026-11-20"},{"amount":900,"category":"еда","date":"2026-11-20"}]`,
			200)

		var got ImportSummaryResponse
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}

		want := ImportSummaryResponse{
			Accepted: 1,
			Rejected: 1,
			Errors:   []ImportErrorResponse{{Index: 1, Error: "budget exceeded"}},
		}

		workers := int32(4)
		if query != "" {
			workers = 2
		}

		first := &pb.CreateTransactionRequest{
			Amount: 450, Category: "еда", Description: "ланч", Date: "2026-11-20",
		}

		if !reflect.DeepEqual(got, want) || gotWorkers != workers ||
			len(gotItems) != 2 || !proto.Equal(gotItems[0], first) {
			t.Fatalf("response=%+v workers=%d items=%+v", got, gotWorkers, gotItems)
		}
	}

	s := &importServiceFake{
		importFn: func(context.Context, *pb.ImportTransactionsRequest) (*pb.ImportTransactionsResponse, error) {
			return &pb.ImportTransactionsResponse{}, nil
		},
	}

	w := request(t, NewHandler(s, nil), "POST", "/api/transactions/bulk", "[]", 200)
	if strings.TrimSpace(w.Body.String()) != `{"accepted":0,"rejected":0,"errors":[]}` {
		t.Fatal(w.Body)
	}
}

func TestBulkInvalidRequests(t *testing.T) {
	t.Setenv("REQUEST_TIMEOUT", "2s")
	calls := 0

	s := &importServiceFake{
		importFn: func(context.Context, *pb.ImportTransactionsRequest) (*pb.ImportTransactionsResponse, error) {
			calls++
			return &pb.ImportTransactionsResponse{}, nil
		},
	}
	h := NewHandler(s, nil)

	for _, body := range []string{
		"", "null", "{}", "[", `[{"amount":"bad"}]`, `[{"unknown":1}]`,
		"[] []", "[] broken", strings.Repeat(" ", maxBodyBytes+1),
	} {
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

	s := &importServiceFake{
		importFn: func(ctx context.Context, _ *pb.ImportTransactionsRequest) (*pb.ImportTransactionsResponse, error) {
			<-ctx.Done()
			stopped <- ctx.Err()
			return nil, ctx.Err()
		},
	}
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
		err  error
		want int
	}{
		{status.Error(codes.Canceled, "canceled"), 500},
		{status.Error(codes.DeadlineExceeded, "deadline"), 504},
		{status.Error(codes.InvalidArgument, "invalid workers"), 400},
		{status.Error(codes.Aborted, "budget exceeded"), 409},
		{errors.New("private failure"), 500},
	} {
		s := &importServiceFake{
			importFn: func(context.Context, *pb.ImportTransactionsRequest) (*pb.ImportTransactionsResponse, error) {
				return nil, tc.err
			},
		}
		h := NewHandler(s, log.New(io.Discard, "", 0))
		request(t, h, "POST", "/api/transactions/bulk", "[]", tc.want)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/transactions/bulk", strings.NewReader("[]"))
	NewHandler(nil, nil).ServeHTTP(w, r.WithContext(ctx))

	if w.Code != 504 {
		t.Fatal(w.Code, w.Body)
	}
}
