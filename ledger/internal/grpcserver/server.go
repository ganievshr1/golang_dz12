package grpcserver

import (
	"context"
	"errors"
	"log"

	"example.com/finance-services/ledger"
	pb "example.com/finance-services/ledger/ledger/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Server struct {
	pb.UnimplementedLedgerServiceServer
	service ledger.Service
}

func New(service ledger.Service) *Server {
	return &Server{service: service}
}

func rpcError(ctx context.Context, err error) error {
	if cause := ctx.Err(); cause != nil {
		return status.FromContextError(cause).Err()
	}

	var invalid *ledger.ValidationError

	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return status.FromContextError(err).Err()

	case errors.As(err, &invalid), errors.Is(err, ledger.ErrInvalidPeriod):
		return status.Error(codes.InvalidArgument, err.Error())

	case errors.Is(err, ledger.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, "budget exceeded")

	default:
		log.Printf("Ledger: %v", err)
		return status.Error(codes.Internal, "internal server error")
	}
}

func transaction(req *pb.CreateTransactionRequest) ledger.Transaction {
	return ledger.Transaction{
		Amount:      int(req.GetAmount()),
		Category:    req.GetCategory(),
		Description: req.GetDescription(),
		Date:        req.GetDate(),
	}
}

func response(tx ledger.Transaction) *pb.Transaction {
	return &pb.Transaction{
		Id:          int64(tx.ID),
		Amount:      int64(tx.Amount),
		Category:    tx.Category,
		Description: tx.Description,
		Date:        tx.Date,
	}
}

func (s *Server) AddTransaction(
	ctx context.Context,
	req *pb.CreateTransactionRequest,
) (*pb.Transaction, error) {
	tx, err := s.service.AddTransaction(ctx, transaction(req))
	if err != nil {
		return nil, rpcError(ctx, err)
	}

	return response(tx), nil
}

func (s *Server) ListTransactions(
	ctx context.Context,
	_ *emptypb.Empty,
) (*pb.ListTransactionsResponse, error) {
	items, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(ctx, err)
	}

	out := &pb.ListTransactionsResponse{}
	for _, tx := range items {
		out.Items = append(out.Items, response(tx))
	}

	return out, nil
}

func (s *Server) SetBudget(
	ctx context.Context,
	req *pb.CreateBudgetRequest,
) (*pb.Budget, error) {
	b := ledger.Budget{
		Category: req.GetCategory(),
		Limit:    int(req.GetLimit()),
	}

	if err := s.service.SetBudget(ctx, b); err != nil {
		return nil, rpcError(ctx, err)
	}

	return &pb.Budget{
		Category: b.Category,
		Limit:    int64(b.Limit),
	}, nil
}

func (s *Server) ListBudgets(
	ctx context.Context,
	_ *emptypb.Empty,
) (*pb.ListBudgetsResponse, error) {
	items, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(ctx, err)
	}

	out := &pb.ListBudgetsResponse{}
	for _, b := range items {
		out.Items = append(out.Items, &pb.Budget{
			Category: b.Category,
			Limit:    int64(b.Limit),
		})
	}

	return out, nil
}

func (s *Server) GetReportSummary(
	ctx context.Context,
	req *pb.ReportSummaryRequest,
) (*pb.ReportSummaryResponse, error) {
	report, err := s.service.GetReportSummary(ctx, req.GetFrom(), req.GetTo())
	if err != nil {
		return nil, rpcError(ctx, err)
	}

	out := &pb.ReportSummaryResponse{
		From:  report.From,
		To:    report.To,
		Total: report.Total,
	}

	for _, item := range report.Items {
		out.Items = append(out.Items, &pb.ReportItem{
			Category: item.Category,
			Amount:   item.Amount,
		})
	}

	return out, nil
}

func (s *Server) ImportTransactions(
	ctx context.Context,
	req *pb.ImportTransactionsRequest,
) (*pb.ImportTransactionsResponse, error) {
	items := make([]ledger.Transaction, len(req.GetItems()))

	for i, item := range req.GetItems() {
		items[i] = transaction(item)
	}

	result, err := s.service.ImportTransactions(ctx, items, int(req.GetWorkers()))
	if err != nil {
		return nil, rpcError(ctx, err)
	}

	out := &pb.ImportTransactionsResponse{
		Accepted: result.Accepted,
		Rejected: result.Rejected,
	}

	for _, item := range result.Errors {
		out.Errors = append(out.Errors, &pb.ImportError{
			Index: int32(item.Index),
			Error: item.Error,
		})
	}

	return out, nil
}
