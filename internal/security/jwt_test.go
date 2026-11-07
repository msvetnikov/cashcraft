package security

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestVerify(t *testing.T) {
	secret := strings.Repeat("s", 32)
	valid, err := Issue("42", secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	user, err := Verify(valid, secret)
	if err != nil || user != "42" {
		t.Fatalf("valid token: user=%q err=%v", user, err)
	}

	now := time.Now()
	for _, tc := range []struct {
		name     string
		expires  *jwt.NumericDate
		aud, key string
		method   jwt.SigningMethod
	}{
		{"expired", jwt.NewNumericDate(now.Add(-time.Minute)), audience, secret, jwt.SigningMethodHS256},
		{"no expiration", nil, audience, secret, jwt.SigningMethodHS256},
		{"wrong audience", jwt.NewNumericDate(now.Add(time.Hour)), "other", secret, jwt.SigningMethodHS256},
		{"wrong key", jwt.NewNumericDate(now.Add(time.Hour)), audience, strings.Repeat("q", 32), jwt.SigningMethodHS256},
		{"wrong algorithm", jwt.NewNumericDate(now.Add(time.Hour)), audience, secret, jwt.SigningMethodHS384},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := jwt.NewWithClaims(tc.method, jwt.RegisteredClaims{Subject: "42", Issuer: issuer, Audience: jwt.ClaimStrings{tc.aud}, ExpiresAt: tc.expires}).SignedString([]byte(tc.key))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = Verify(raw, secret); err == nil {
				t.Fatal("accepted invalid token")
			}
		})
	}
}
