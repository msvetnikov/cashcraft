package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"cashcraft/api/pb"
	"cashcraft/internal/ledger"
	"cashcraft/internal/ledger/grpcserver"
	"cashcraft/internal/ledger/postgres"
	"cashcraft/internal/ledger/rediscache"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func ttl(key, fallback string) (time.Duration, error) {
	value, err := time.ParseDuration(env(key, fallback))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", key)
	}
	return value, nil
}

func run(ctx context.Context) error {
	reportTTL, err := ttl("REDIS_REPORT_TTL", "30s")
	if err != nil {
		return err
	}
	budgetTTL, err := ttl("REDIS_BUDGET_TTL", "20s")
	if err != nil {
		return err
	}
	db, err := strconv.Atoi(env("REDIS_DB", "0"))
	if err != nil || db < 0 {
		return fmt.Errorf("REDIS_DB must be a nonnegative integer")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("invalid database configuration")
	}
	defer pool.Close()
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(startup); err != nil {
		return fmt.Errorf("PostgreSQL ping failed: %w", err)
	}
	addr := env("REDIS_ADDR", "localhost:6379")
	client := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("REDIS_PASSWORD"), DB: db,
		DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second, MaxRetries: -1, ContextTimeoutEnabled: true})
	defer client.Close()
	if err := client.Ping(startup).Err(); err != nil {
		slog.Warn("redis unavailable, using PostgreSQL", "error", err)
	} else {
		slog.Info("redis connected", "addr", addr, "db", db)
	}
	svc := ledger.New(postgres.New(pool), rediscache.New(client), reportTTL, budgetTTL)
	listener, err := net.Listen("tcp", env("LEDGER_LISTEN", ":50051"))
	if err != nil {
		return err
	}
	defer listener.Close()
	server := grpc.NewServer(grpc.UnaryInterceptor(grpcserver.Interceptor))
	pb.RegisterLedgerServiceServer(server, grpcserver.New(svc))
	go func() {
		<-ctx.Done()
		timer := time.AfterFunc(5*time.Second, server.Stop)
		server.GracefulStop()
		timer.Stop()
	}()
	slog.Info("ledger listening", "address", listener.Addr().String())
	return server.Serve(listener)
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		slog.Error("ledger stopped", "error", err)
		os.Exit(1)
	}
}
