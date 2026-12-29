package auth

import (
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestInvalidConfig(t *testing.T) {
	secret := rand.Text() + rand.Text()
	for _, tt := range []struct {
		cfg Config
		key string
	}{
		{Config{Secret: strings.Repeat("a", 31), TTL: time.Hour}, "UHMS_JWT_SECRET"},
		{Config{Secret: strings.Repeat(" ", 32), TTL: time.Hour}, "UHMS_JWT_SECRET"},
		{Config{Secret: secret, TTL: 0}, "UHMS_JWT_TTL"},
		{Config{Secret: secret, TTL: -time.Minute}, "UHMS_JWT_TTL"},
		{Config{Secret: secret, TTL: 1500 * time.Millisecond}, "UHMS_JWT_TTL"},
	} {
		service, err := NewService(nil, tt.cfg)
		require.Nil(t, service)
		require.ErrorContains(t, err, tt.key)
		require.NotContains(t, err.Error(), tt.cfg.Secret)
	}
}

func TestIssue(t *testing.T) {
	cfg := Config{Secret: rand.Text() + rand.Text(), TTL: 15 * time.Minute}
	service, err := NewService(nil, cfg)
	require.NoError(t, err)
	key := func(*jwt.Token) (any, error) { return []byte(cfg.Secret), nil }
	var lastID string
	for range 2 {
		token, err := service.issue(42, "admin", 0)
		require.NoError(t, err)
		var payload claims
		parsed, err := jwt.ParseWithClaims(token.Value, &payload, key,
			jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
		require.NoError(t, err)
		require.True(t, parsed.Valid)
		require.Equal(t, "42", payload.Subject)
		require.Equal(t, "admin", payload.Role)
		require.NotEmpty(t, payload.ID)
		require.LessOrEqual(t, len(payload.ID), 64)
		require.NotEqual(t, lastID, payload.ID)
		lastID = payload.ID
		require.NotNil(t, payload.IssuedAt)
		require.Equal(t, cfg.TTL, payload.ExpiresAt.Sub(payload.IssuedAt.Time))
		require.True(t, token.ExpiresAt.Equal(payload.ExpiresAt.Time))
		_, err = jwt.Parse(token.Value, key, jwt.WithTimeFunc(func() time.Time { return token.ExpiresAt }))
		require.ErrorIs(t, err, jwt.ErrTokenExpired)
	}
}
