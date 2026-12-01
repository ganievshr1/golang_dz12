package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"

	pb "example.com/finance-services/gateway/ledger/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

const jsonContentType = "application/json; charset=utf-8"
const maxBodyBytes = 1 << 20

type handler struct {
	client pb.LedgerServiceClient
	logger *log.Logger
}

func NewHandler(client pb.LedgerServiceClient, logger *log.Logger) http.Handler {
	if logger == nil {
		logger = log.Default()
	}

	h := &handler{client: client, logger: logger}
	return Logging(logger)(Timeout(configuredTimeout(logger))(h))
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/transactions/bulk":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		h.importTransactions(w, r)

	case "/api/transactions":
		switch r.Method {
		case http.MethodPost:
			h.createTransaction(w, r)
		case http.MethodGet:
			h.listTransactions(w, r)
		default:
			methodNotAllowed(w, "GET, POST")
		}

	case "/api/budgets":
		switch r.Method {
		case http.MethodPost:
			h.createBudget(w, r)
		case http.MethodGet:
			h.listBudgets(w, r)
		default:
			methodNotAllowed(w, "GET, POST")
		}

	case "/api/reports/summary":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}

		query := r.URL.Query()
		result, err := h.client.GetReportSummary(
			r.Context(),
			&pb.ReportSummaryRequest{
				From: query.Get("from"),
				To:   query.Get("to"),
			},
		)
		if err != nil {
			h.serviceError(w, err)
			return
		}

		out := ReportSummary{
			From:  result.From,
			To:    result.To,
			Total: result.Total,
			Items: make([]ReportItem, 0, len(result.Items)),
		}

		for _, item := range result.Items {
			out.Items = append(out.Items, ReportItem{
				Category: item.Category,
				Amount:   item.Amount,
			})
		}

		writeJSON(w, http.StatusOK, out)

	case "/ping":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "pong")

	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (h *handler) createTransaction(w http.ResponseWriter, r *http.Request) {
	var request CreateTransactionRequest

	if err := readJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := h.client.AddTransaction(r.Context(), request.proto())
	if err != nil {
		h.serviceError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, transactionResponse(saved))
}

func (h *handler) listTransactions(w http.ResponseWriter, r *http.Request) {
	result, err := h.client.ListTransactions(r.Context(), &emptypb.Empty{})
	if err != nil {
		h.serviceError(w, err)
		return
	}

	out := make([]TransactionResponse, 0, len(result.Items))
	for _, tx := range result.Items {
		out = append(out, transactionResponse(tx))
	}

	writeJSON(w, http.StatusOK, out)
}

func (h *handler) createBudget(w http.ResponseWriter, r *http.Request) {
	var request CreateBudgetRequest

	if err := readJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := h.client.SetBudget(r.Context(), &pb.CreateBudgetRequest{
		Category: request.Category,
		Limit:    request.Limit,
	})
	if err != nil {
		h.serviceError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, budgetResponse(saved))
}

func (h *handler) listBudgets(w http.ResponseWriter, r *http.Request) {
	result, err := h.client.ListBudgets(r.Context(), &emptypb.Empty{})
	if err != nil {
		h.serviceError(w, err)
		return
	}

	out := make([]BudgetResponse, 0, len(result.Items))
	for _, b := range result.Items {
		out = append(out, budgetResponse(b))
	}

	writeJSON(w, http.StatusOK, out)
}

func readJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	defer r.Body.Close()

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("некорректный JSON: %w", err)
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("тело должно содержать ровно одно JSON-значение")
	}

	return nil
}

func (h *handler) serviceError(w http.ResponseWriter, err error) {
	st := status.Convert(err)

	switch st.Code() {
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, st.Message())

	case codes.FailedPrecondition, codes.Aborted:
		writeError(w, http.StatusConflict, "budget exceeded")

	case codes.DeadlineExceeded:
		writeError(w, http.StatusGatewayTimeout, timeoutMessage)

	default:
		h.logger.Printf("internal error: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

func writeError(w http.ResponseWriter, statusCode int, message string) {
	writeJSON(w, statusCode, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, statusCode int, value any) {
	w.Header().Set("Content-Type", jsonContentType)
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(value)
}
