package api

import (
	"fmt"
	"net/http"
	"strconv"

	pb "example.com/finance-services/gateway/ledger/v1"
)

type ImportErrorResponse struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type ImportSummaryResponse struct {
	Accepted int64                 `json:"accepted"`
	Rejected int64                 `json:"rejected"`
	Errors   []ImportErrorResponse `json:"errors"`
}

func importSummaryResponse(result *pb.ImportTransactionsResponse) ImportSummaryResponse {
	out := ImportSummaryResponse{
		Accepted: result.Accepted,
		Rejected: result.Rejected,
		Errors:   make([]ImportErrorResponse, 0, len(result.Errors)),
	}

	for _, item := range result.Errors {
		out.Errors = append(out.Errors, ImportErrorResponse{
			Index: int(item.Index),
			Error: item.Error,
		})
	}

	return out
}

func (h *handler) importTransactions(w http.ResponseWriter, r *http.Request) {
	const maxWorkers = 32
	workers := 4

	if values, ok := r.URL.Query()["workers"]; ok {
		if len(values) != 1 {
			writeError(w, http.StatusBadRequest, "workers должен быть указан один раз")
			return
		}

		value, err := strconv.Atoi(values[0])
		if err != nil || value < 1 || value > maxWorkers {
			writeError(w, http.StatusBadRequest, fmt.Sprintf(
				"workers должен быть от 1 до %d", maxWorkers,
			))
			return
		}

		workers = value
	}

	var requests []CreateTransactionRequest
	if err := readJSON(w, r, &requests); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if requests == nil {
		writeError(w, http.StatusBadRequest, "ожидается JSON-массив, а не null")
		return
	}

	items := make([]*pb.CreateTransactionRequest, len(requests))
	for i, request := range requests {
		items[i] = request.proto()
	}

	result, err := h.client.ImportTransactions(
		r.Context(),
		&pb.ImportTransactionsRequest{
			Items:   items,
			Workers: int32(workers),
		},
	)
	if err != nil {
		h.serviceError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, importSummaryResponse(result))
}
