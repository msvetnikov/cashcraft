package security

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "cashcraft-auth"
const audience = "cashcraft-gateway"

func ValidSecret(secret string) bool { return len(secret) >= 32 }

func Issue(userID, secret string, ttl time.Duration) (string, error) {
	if !ValidSecret(secret) || userID == "" || ttl <= 0 {
		return "", errors.New("invalid JWT configuration")
	}
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Subject: userID, Issuer: issuer, Audience: jwt.ClaimStrings{audience},
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func Verify(raw, secret string) (string, error) {
	if !ValidSecret(secret) {
		return "", errors.New("invalid JWT key")
	}
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithIssuer(issuer), jwt.WithAudience(audience))
	if err != nil || claims.Subject == "" {
		return "", errors.New("invalid or expired token")
	}
	return claims.Subject, nil
}
