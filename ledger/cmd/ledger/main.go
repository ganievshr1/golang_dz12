package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/finance-services/ledger"
	"example.com/finance-services/ledger/internal/grpcserver"
	pb "example.com/finance-services/ledger/ledger/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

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

	svc, closeFn, err := ledger.New(ctx)
	if err != nil {
		return err
	}
	defer closeFn()

	port := os.Getenv("LEDGER_PORT")
	if port == "" {
		port = "50051"
	}

	listener, err := net.Listen("tcp", net.JoinHostPort("0.0.0.0", port))
	if err != nil {
		return err
	}

	server := grpc.NewServer()
	pb.RegisterLedgerServiceServer(server, grpcserver.New(svc))
	healthpb.RegisterHealthServer(server, health.NewServer())

	done := make(chan error, 1)
	go func() {
		done <- server.Serve(listener)
	}()

	log.Printf("Ledger: gRPC listening on :%s", port)

	select {
	case err := <-done:
		return err

	case <-ctx.Done():
		timer := time.AfterFunc(5*time.Second, server.Stop)
		server.GracefulStop()
		timer.Stop()
		return <-done
	}
}
