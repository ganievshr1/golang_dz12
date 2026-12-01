package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/finance-services/gateway/internal/api"
	pb "example.com/finance-services/gateway/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func newHandler(client pb.LedgerServiceClient) http.Handler {
	return api.NewHandler(client, log.Default())
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	addr := os.Getenv("LEDGER_ADDR")
	if addr == "" {
		addr = "localhost:50051"
	}

	conn, err := grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(math.MaxInt32)),
	)
	if err != nil {
		return err
	}
	defer conn.Close()

	health := healthpb.NewHealthClient(conn)

	check := func(ctx context.Context, opts ...grpc.CallOption) error {
		reply, err := health.Check(ctx, &healthpb.HealthCheckRequest{}, opts...)
		if err != nil {
			return err
		}

		if reply.Status != healthpb.HealthCheckResponse_SERVING {
			return fmt.Errorf("Ledger health: %s", reply.Status)
		}

		return nil
	}

	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	err = check(startup, grpc.WaitForReady(true))
	cancel()

	if err != nil {
		return fmt.Errorf("Ledger %s: %w", addr, err)
	}
	log.Printf("Gateway: connected to Ledger at %s", addr)

	port := os.Getenv("GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()
	mux.Handle("/", newHandler(pb.NewLedgerServiceClient(conn)))

	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		probe, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()

		if err := check(probe); err != nil {
			http.Error(w, "ledger unavailable", http.StatusServiceUnavailable)
			return
		}

		fmt.Fprintln(w, "ready")
	})

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	result := make(chan error, 1)
	go func() {
		result <- server.ListenAndServe()
	}()

	log.Printf("Gateway: HTTP listening on :%s", port)

	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err

	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}

		return nil
	}
}
