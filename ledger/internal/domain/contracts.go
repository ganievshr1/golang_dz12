package domain

import (
	"context"
	"time"
)

type BudgetRepository interface {
	Upsert(context.Context, Budget) error
	GetByCategory(context.Context, string) (Budget, error)
	List(context.Context) ([]Budget, error)
}

type ExpenseRepository interface {
	Add(context.Context, Transaction) (Transaction, error)
	List(context.Context) ([]Transaction, error)

	// Сумма за всё время для проверки бюджета.
	SumByCategory(ctx context.Context, category string) (int64, error)

	// Категории и суммы за период для отчёта.
	Categories(ctx context.Context, from, to string) ([]string, error)
	SumInPeriod(ctx context.Context, category, from, to string) (int64, error)
}

type UnitOfWork interface {
	Within(
		context.Context,
		[]string,
		func(BudgetRepository, ExpenseRepository) error,
	) error
}

type ReportCache interface {
	Get(context.Context, string, string) (ReportSummary, bool, error)
	Set(context.Context, ReportSummary, time.Duration) error
}
