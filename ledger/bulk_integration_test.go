//go:build integration

package ledger_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/finance-services/ledger"
)

func TestBulkPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("задайте TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("bulk_test_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.ExecContext(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	t.Setenv("DATABASE_URL", u.String())
	t.Setenv("REDIS_DB", testRedisDB())
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) != 2 {
		t.Fatal("не найдены две миграции", files, err)
	}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		up := strings.Split(string(body), "-- +goose Down")[0]
		if _, err := db.ExecContext(ctx, up); err != nil {
			t.Fatal(err)
		}
	}
	svc, closeFn, err := ledger.New(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	if err := svc.SetBudget(ctx, ledger.Budget{Category: "bulk", Limit: 100}); err != nil {
		t.Fatal(err)
	}
	items := make([]ledger.Transaction, 100)
	for i := range items {
		items[i] = ledger.Transaction{Amount: 10, Category: "bulk", Date: "2099-11-20"}
	}
	result, err := svc.ImportTransactions(ctx, items, 8)
	if err != nil || result.Accepted != 10 || result.Rejected != 90 || len(result.Errors) != 90 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	for _, failure := range result.Errors {
		if failure.Error != "budget exceeded" {
			t.Fatal(failure)
		}
	}
	assertRows := func() {
		t.Helper()
		var count, spent int64
		err := db.QueryRowContext(ctx,
			"SELECT COUNT(*), (COALESCE(SUM(amount),0)*100)::bigint FROM expenses",
		).Scan(&count, &spent)
		if err != nil || count != 10 || spent != 100 {
			t.Fatalf("count=%d spent=%d err=%v", count, spent, err)
		}
	}
	assertRows()

	// Блокировка делает таймаут воспроизводимым даже на быстрой БД.
	lock, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.ExecContext(ctx, "LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	partial, err := svc.ImportTransactions(short, items, 4)
	if !errors.Is(err, context.DeadlineExceeded) || partial.Accepted != 0 ||
		partial.Rejected < 1 || partial.Rejected > 4 {
		t.Fatalf("partial=%+v err=%v", partial, err)
	}
	if err := lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertRows()
}
