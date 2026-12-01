package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	pb "example.com/finance-services/gateway/ledger/v1"
	"google.golang.org/grpc"
)

type waitingService struct {
	fakeService
	stopped chan error
}

func (s *waitingService) GetReportSummary(
	ctx context.Context, _ *pb.ReportSummaryRequest, _ ...grpc.CallOption,
) (*pb.ReportSummaryResponse, error) {
	<-ctx.Done()
	s.stopped <- ctx.Err()
	return nil, ctx.Err()
}

func TestTimeoutReport(t *testing.T) {
	t.Setenv("REQUEST_TIMEOUT", "50ms")

	s := &waitingService{stopped: make(chan error, 1)}
	h := NewHandler(s, nil)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(
		"GET",
		"/api/reports/summary?from=2026-01-01&to=2026-01-31",
		nil,
	)
	h.ServeHTTP(w, r)

	var body map[string]string
	if w.Code != 504 ||
		w.Header().Get("Content-Type") != jsonContentType ||
		json.Unmarshal(w.Body.Bytes(), &body) != nil ||
		len(body) != 1 || body["error"] != "request timeout" {
		t.Fatal(w.Code, w.Body)
	}

	select {
	case err := <-s.stopped:
		if err != context.DeadlineExceeded {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("service did not exit")
	}
}

func TestTimeoutDiscardsPartialResponse(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Partial", "yes")
		w.WriteHeader(201)
		_, _ = w.Write([]byte("partial success"))
		cancel()
		<-r.Context().Done()
	})

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/ping", nil).WithContext(ctx)
	Timeout(time.Second)(next).ServeHTTP(w, r)

	if w.Code != 504 ||
		w.Header().Get("X-Partial") != "" ||
		w.Body.String() != "{\"error\":\"request timeout\"}\n" {
		t.Fatal(w.Code, w.Header(), w.Body)
	}
}
