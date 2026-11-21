package api

import (
	"fmt"
	"net/http"
	"strconv"

	"example.com/finance-services/ledger"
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

func importSummaryResponse(result ledger.ImportSummary) ImportSummaryResponse {
	response := ImportSummaryResponse{
		Accepted: result.Accepted,
		Rejected: result.Rejected,
		Errors:   make([]ImportErrorResponse, 0, len(result.Errors)),
	}
	for _, item := range result.Errors {
		response.Errors = append(response.Errors, ImportErrorResponse{
			Index: item.Index,
			Error: item.Error,
		})
	}
	return response
}

func (h *handler) importTransactions(w http.ResponseWriter, r *http.Request) {
	workers := ledger.DefaultImportWorkers
	if values, ok := r.URL.Query()["workers"]; ok {
		var err error
		if len(values) != 1 {
			writeError(w, http.StatusBadRequest, "workers должен быть указан один раз")
			return
		}
		workers, err = strconv.Atoi(values[0])
		if err != nil || workers < 1 || workers > ledger.MaxImportWorkers {
			writeError(w, http.StatusBadRequest, fmt.Sprintf(
				"workers должен быть от 1 до %d", ledger.MaxImportWorkers,
			))
			return
		}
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

	items := make([]ledger.Transaction, len(requests))
	for i, request := range requests {
		items[i] = request.ToDomain()
	}

	result, err := h.service.ImportTransactions(r.Context(), items, workers)
	if err != nil {
		h.logger.Printf("bulk import interrupted: accepted=%d rejected=%d: %v",
			result.Accepted, result.Rejected, err)
		h.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, importSummaryResponse(result))
}
