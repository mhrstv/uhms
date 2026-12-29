package auth

import (
	"crypto/rand"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestVerifySession(t *testing.T) {
	service := Service{key: []byte(rand.Text() + rand.Text()), ttl: time.Hour}
	for _, role := range []string{"user", "admin"} {
		token, err := service.issue(42, role)
		require.NoError(t, err)
		session, err := service.verify(token.Value)
		require.NoError(t, err)
		require.Equal(t, int64(42), session.UserID)
		require.Equal(t, role, session.Role)
		require.NotEmpty(t, session.TokenID)
		require.Equal(t, token.ExpiresAt, session.ExpiresAt)
	}
}

func TestRejectInvalidTokensBeforeDatabaseAccess(t *testing.T) {
	service := Service{key: []byte(rand.Text() + rand.Text())}
	now := time.Now()
	valid := jwt.MapClaims{
		"sub": "42", "role": "user", "jti": rand.Text(),
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	reject := func(t *testing.T, raw string) {
		t.Helper()
		session, err := service.Authenticate(t.Context(), raw)
		require.ErrorIs(t, err, ErrInvalidToken)
		require.Empty(t, session)
	}
	reject(t, "malformed")
	for _, tt := range []struct {
		name, claim string
		value       any
	}{
		{"missing subject", "sub", nil},
		{"non-numeric subject", "sub", "invalid"},
		{"zero subject", "sub", "0"},
		{"negative subject", "sub", "-1"},
		{"missing role", "role", nil},
		{"unknown role", "role", "owner"},
		{"missing token ID", "jti", nil},
		{"blank token ID", "jti", " "},
		{"oversized token ID", "jti", strings.Repeat("x", 65)},
		{"missing expiration", "exp", nil},
		{"expired", "exp", now.Add(-time.Minute).Unix()},
		{"issued in future", "iat", now.Add(time.Minute).Unix()},
		{"not yet valid", "nbf", now.Add(time.Minute).Unix()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			claims := maps.Clone(valid)
			if tt.value == nil {
				delete(claims, tt.claim)
			} else {
				claims[tt.claim] = tt.value
			}
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(service.key)
			require.NoError(t, err)
			reject(t, raw)
		})
	}
	t.Run("different signing key", func(t *testing.T) {
		raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, valid).SignedString([]byte(rand.Text() + rand.Text()))
		require.NoError(t, err)
		reject(t, raw)
	})
	t.Run("unexpected signing method", func(t *testing.T) {
		raw, err := jwt.NewWithClaims(jwt.SigningMethodHS384, valid).SignedString(service.key)
		require.NoError(t, err)
		reject(t, raw)
	})
}
