package api

import pb "example.com/finance-services/gateway/ledger/v1"

type CreateTransactionRequest struct {
	Amount      int64  `json:"amount"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"`
}

type TransactionResponse struct {
	ID          int64  `json:"id"`
	Amount      int64  `json:"amount"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"`
}

type CreateBudgetRequest struct {
	Category string `json:"category"`
	Limit    int64  `json:"limit"`
}

type BudgetResponse = CreateBudgetRequest

type ReportItem struct {
	Category string `json:"category"`
	Amount   int64  `json:"amount"`
}

type ReportSummary struct {
	From  string       `json:"from"`
	To    string       `json:"to"`
	Total int64        `json:"total"`
	Items []ReportItem `json:"items"`
}

func (r CreateTransactionRequest) proto() *pb.CreateTransactionRequest {
	return &pb.CreateTransactionRequest{
		Amount:      r.Amount,
		Category:    r.Category,
		Description: r.Description,
		Date:        r.Date,
	}
}

func transactionResponse(tx *pb.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:          tx.Id,
		Amount:      tx.Amount,
		Category:    tx.Category,
		Description: tx.Description,
		Date:        tx.Date,
	}
}

func budgetResponse(b *pb.Budget) BudgetResponse {
	return BudgetResponse{
		Category: b.Category,
		Limit:    b.Limit,
	}
}
