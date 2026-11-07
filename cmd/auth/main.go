package main

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cashcraft/api/pb"
	"cashcraft/internal/auth"
	"cashcraft/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
)

func run(ctx context.Context) error {
	secret, dsn := os.Getenv("JWT_SECRET"), os.Getenv("DATABASE_URL")
	if !security.ValidSecret(secret) || dsn == "" {
		return errors.New("set DATABASE_URL and JWT_SECRET (at least 32 bytes)")
	}
	ttl := time.Hour
	if raw := os.Getenv("JWT_TTL"); raw != "" {
		var err error
		ttl, err = time.ParseDuration(raw)
		if err != nil || ttl < time.Second {
			return errors.New("JWT_TTL must be at least one second")
		}
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		return errors.New("cannot reach auth database")
	}
	addr := os.Getenv("AUTH_LISTEN")
	if addr == "" {
		addr = ":50052"
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	server := grpc.NewServer()
	pb.RegisterAuthServiceServer(server, auth.Server{Service: auth.Service{Accounts: auth.Postgres{DB: db}, Secret: secret, TokenTTL: ttl}})
	go func() { <-ctx.Done(); server.GracefulStop() }()
	log.Printf("Auth gRPC listening at %s", addr)
	return server.Serve(listener)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
