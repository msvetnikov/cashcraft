package auth

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Postgres struct{ DB *pgxpool.Pool }

func (p Postgres) Create(ctx context.Context, email string, hash []byte) (string, error) {
	var id string
	err := p.DB.QueryRow(ctx, "INSERT INTO auth_users(email,password_hash) VALUES($1,$2) RETURNING id::text", email, hash).Scan(&id)
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" {
		return "", ErrRegistered
	}
	return id, err
}

func (p Postgres) Lookup(ctx context.Context, email string) (string, []byte, error) {
	var id string
	var hash []byte
	err := p.DB.QueryRow(ctx, "SELECT id::text,password_hash FROM auth_users WHERE email=$1", email).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrCredentials
	}
	return id, hash, err
}
