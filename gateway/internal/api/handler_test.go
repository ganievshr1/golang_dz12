package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pb "example.com/finance-services/gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type fakeService struct {
	pb.LedgerServiceClient
	err          error
	saved        *pb.Transaction
	budget       *pb.Budget
	transactions []*pb.Transaction
	budgets      []*pb.Budget
	writes       int
}

func (s *fakeService) AddTransaction(
	_ context.Context, tx *pb.CreateTransactionRequest, _ ...grpc.CallOption,
) (*pb.Transaction, error) {
	if s.err != nil {
		return nil, s.err
	}

	s.writes++
	s.saved = &pb.Transaction{
		Id:          42,
		Amount:      tx.Amount,
		Category:    tx.Category,
		Description: tx.Description,
		Date:        tx.Date,
	}
	return s.saved, nil
}

func (s *fakeService) SetBudget(
	_ context.Context, b *pb.CreateBudgetRequest, _ ...grpc.CallOption,
) (*pb.Budget, error) {
	if s.err != nil {
		return nil, s.err
	}

	s.writes++
	s.budget = &pb.Budget{Category: b.Category, Limit: b.Limit}
	return s.budget, nil
}

func (s *fakeService) ListTransactions(
	context.Context, *emptypb.Empty, ...grpc.CallOption,
) (*pb.ListTransactionsResponse, error) {
	return &pb.ListTransactionsResponse{Items: s.transactions}, s.err
}

func (s *fakeService) ListBudgets(
	context.Context, *emptypb.Empty, ...grpc.CallOption,
) (*pb.ListBudgetsResponse, error) {
	return &pb.ListBudgetsResponse{Items: s.budgets}, s.err
}

func (s *fakeService) GetReportSummary(
	_ context.Context, req *pb.ReportSummaryRequest, _ ...grpc.CallOption,
) (*pb.ReportSummaryResponse, error) {
	return &pb.ReportSummaryResponse{
		From:  req.From,
		To:    req.To,
		Total: 450,
		Items: []*pb.ReportItem{{Category: "еда", Amount: 450}},
	}, s.err
}

func request(
	t *testing.T, h http.Handler, method, path, body string, wantStatus int,
) *httptest.ResponseRecorder {
	t.Helper()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))

	if w.Code != wantStatus {
		t.Fatalf("%s %s: status=%d want=%d body=%s",
			method, path, w.Code, wantStatus, w.Body)
	}

	if w.Header().Get("Content-Type") != jsonContentType || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("invalid JSON/header: %s", w.Body)
	}

	if wantStatus >= 400 {
		var result map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil ||
			len(result) != 1 || result["error"] == "" {
			t.Fatalf("invalid error response: %s", w.Body)
		}
	}

	return w
}

func TestHTTPContracts(t *testing.T) {
	s := &fakeService{}
	var logs bytes.Buffer
	h := NewHandler(s, log.New(&logs, "", 0))

	for _, path := range []string{"/api/transactions", "/api/budgets"} {
		w := request(t, h, "GET", path, "", 200)
		if strings.TrimSpace(w.Body.String()) != "[]" {
			t.Fatalf("%s: want [], got %s", path, w.Body)
		}
	}

	w := request(t, h, "POST", "/api/transactions",
		`{"amount":450,"category":"еда","description":"ланч","date":"2026-10-30"}`, 201)

	var saved TransactionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	want := TransactionResponse{
		ID: 42, Amount: 450, Category: "еда", Description: "ланч", Date: "2026-10-30",
	}
	if saved != want {
		t.Fatalf("got %+v, want %+v", saved, want)
	}

	w = request(t, h, "POST", "/api/budgets", `{"category":"еда","limit":1000}`, 201)
	var budget BudgetResponse
	if err := json.Unmarshal(w.Body.Bytes(), &budget); err != nil ||
		budget.Category != "еда" || budget.Limit != 1000 {
		t.Fatal(budget, err)
	}

	s.transactions = []*pb.Transaction{s.saved}
	s.budgets = []*pb.Budget{s.budget}

	w = request(t, h, "GET", "/api/transactions", "", 200)
	var txs []TransactionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &txs); err != nil ||
		len(txs) != 1 || txs[0] != saved {
		t.Fatal("transactions list", err, txs)
	}

	w = request(t, h, "GET", "/api/budgets", "", 200)
	var budgets []BudgetResponse
	if err := json.Unmarshal(w.Body.Bytes(), &budgets); err != nil ||
		len(budgets) != 1 || budgets[0] != budget {
		t.Fatal("budgets list", err, budgets)
	}

	w = request(t, h, "GET",
		"/api/reports/summary?from=2026-10-01&to=2026-10-31", "", 200)
	var report ReportSummary
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil ||
		report.Total != 450 || report.From != "2026-10-01" ||
		report.To != "2026-10-31" || len(report.Items) != 1 {
		t.Fatal(report, err)
	}

	request(t, h, "GET", "/missing", "", 404)
	request(t, h, "DELETE", "/api/budgets", "", 405)
	request(t, h, "POST", "/api/reports/summary", "", 405)

	for _, part := range []string{
		"method=GET", "method=POST", `path="/api/transactions"`, "duration=",
	} {
		if !strings.Contains(logs.String(), part) {
			t.Fatal("missing log", part)
		}
	}
}

func TestInvalidHTTP(t *testing.T) {
	s := &fakeService{err: status.Error(codes.InvalidArgument, "invalid request")}
	h := NewHandler(s, nil)

	for _, path := range []string{"/api/transactions", "/api/budgets"} {
		for _, body := range []string{
			"", "null", "[]", "{", "{}", `{"unknown":1}`, "{} {}", "{} broken",
			strings.Repeat(" ", maxBodyBytes+1),
		} {
			request(t, h, "POST", path, body, 400)
		}
	}

	for _, body := range []string{
		`{"amount":0,"category":"еда","date":"2026-10-30"}`,
		`{"amount":-1,"category":"еда","date":"2026-10-30"}`,
		`{"amount":1.5,"category":"еда","date":"2026-10-30"}`,
		`{"amount":1,"category":" ","date":"2026-10-30"}`,
		`{"amount":1,"category":"еда","date":"2026-02-30"}`,
	} {
		request(t, h, "POST", "/api/transactions", body, 400)
	}

	for _, body := range []string{
		`{"category":"еда","limit":0}`,
		`{"category":"еда","limit":-1}`,
		`{"category":" ","limit":100}`,
	} {
		request(t, h, "POST", "/api/budgets", body, 400)
	}

	if s.writes != 0 {
		t.Fatal("invalid request saved")
	}
}

func TestHTTPErrors(t *testing.T) {
	s := &fakeService{err: errors.New("private SQL error")}
	var logs bytes.Buffer
	h := NewHandler(s, log.New(&logs, "", 0))

	tests := []struct {
		method string
		path   string
		body   string
	}{
		{"GET", "/api/transactions", ""},
		{"GET", "/api/budgets", ""},
		{"GET", "/api/reports/summary?from=2026-10-01&to=2026-10-31", ""},
		{"POST", "/api/transactions", `{"amount":1,"category":"еда","date":"2026-10-30"}`},
		{"POST", "/api/budgets", `{"category":"еда","limit":100}`},
	}

	for _, tc := range tests {
		w := request(t, h, tc.method, tc.path, tc.body, 500)
		if strings.TrimSpace(w.Body.String()) != `{"error":"internal server error"}` {
			t.Fatal("private error exposed", w.Body)
		}
	}

	if !strings.Contains(logs.String(), "private SQL error") {
		t.Fatal("error not logged")
	}

	s.err = status.Error(codes.FailedPrecondition, "budget exceeded")
	w := request(t, h, "POST", "/api/transactions",
		`{"amount":1,"category":"еда","date":"2026-10-30"}`, 409)
	if strings.TrimSpace(w.Body.String()) != `{"error":"budget exceeded"}` {
		t.Fatal(w.Body)
	}

	s.err = status.Error(codes.InvalidArgument, "invalid period")
	request(t, h, "GET", "/api/reports/summary?from=bad&to=bad", "", 400)

	s.err = status.Error(codes.InvalidArgument, "service validation")
	request(t, h, "POST", "/api/budgets", `{"category":"еда","limit":100}`, 400)
}

func TestBadJSONStopsBeforeRPC(t *testing.T) {
	h := NewHandler(nil, nil)

	for _, path := range []string{"/api/budgets", "/api/transactions"} {
		for _, body := range []string{
			"{", `{"unknown":1}`, "{} {}", strings.Repeat(" ", maxBodyBytes+1),
		} {
			request(t, h, "POST", path, body, 400)
		}
	}
}
