package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cashcraft/api/pb"
	"cashcraft/internal/gateway"
	"cashcraft/internal/security"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func run() error {
	secret := os.Getenv("JWT_SECRET")
	if !security.ValidSecret(secret) {
		return errors.New("JWT_SECRET must contain at least 32 bytes")
	}
	options := grpc.WithTransportCredentials(insecure.NewCredentials())
	ledger, err := grpc.NewClient(env("LEDGER_ADDR", "localhost:50051"), options)
	if err != nil {
		return err
	}
	defer ledger.Close()
	auth, err := grpc.NewClient(env("AUTH_ADDR", "localhost:50052"), options)
	if err != nil {
		return err
	}
	defer auth.Close()
	handler := gateway.New(pb.NewAuthServiceClient(auth), pb.NewLedgerServiceClient(ledger), secret)
	server := &http.Server{
		Addr: env("HTTP_LISTEN", ":8080"), Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	slog.Info("gateway listening", "address", server.Addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func main() {
	if err := run(); err != nil {
		slog.Error("gateway stopped", "error", err)
		os.Exit(1)
	}
}
