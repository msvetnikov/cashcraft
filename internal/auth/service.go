package auth

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"cashcraft/internal/security"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalid     = errors.New("email or password format is invalid")
	ErrRegistered  = errors.New("email is already registered")
	ErrCredentials = errors.New("incorrect email or password")
)

type Accounts interface {
	Create(context.Context, string, []byte) (string, error)
	Lookup(context.Context, string) (string, []byte, error)
}

type Service struct {
	Accounts Accounts
	Secret   string
	TokenTTL time.Duration
}

func normalize(email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 || len(password) < 8 || len(password) > 72 {
		return "", ErrInvalid
	}
	return email, nil
}

func (s Service) Register(ctx context.Context, email, password string) (string, error) {
	email, err := normalize(email, password)
	if err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	id, err := s.Accounts.Create(ctx, email, hash)
	if err != nil {
		return "", err
	}
	return security.Issue(id, s.Secret, s.TokenTTL)
}

func (s Service) Login(ctx context.Context, email, password string) (string, error) {
	email, err := normalize(email, password)
	if err != nil {
		return "", err
	}
	id, hash, err := s.Accounts.Lookup(ctx, email)
	if err != nil {
		return "", err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil {
		return "", ErrCredentials
	}
	return security.Issue(id, s.Secret, s.TokenTTL)
}
