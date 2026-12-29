package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

var ErrInvalidToken = errors.New("invalid bearer token")
var ErrForbidden = errors.New("access denied")

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

type Session struct {
	UserID    int64
	Role      string
	TokenID   string
	ExpiresAt time.Time
	Version   uint64
}

func (s Session) IsAdmin() bool {
	return s.UserID > 0 && s.Role == RoleAdmin
}

func (s Session) CanManage(ownerID int64) bool {
	return ownerID > 0 && (s.IsAdmin() || (s.Role == RoleUser && s.UserID == ownerID))
}

func (s *Service) verify(raw string) (Session, error) {
	var payload claims
	_, err := jwt.ParseWithClaims(raw, &payload, func(*jwt.Token) (any, error) {
		return s.key, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithStrictDecoding())
	if err != nil {
		return Session{}, ErrInvalidToken
	}
	id, err := strconv.ParseInt(payload.Subject, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != payload.Subject {
		return Session{}, ErrInvalidToken
	}
	if payload.Role != RoleUser && payload.Role != RoleAdmin {
		return Session{}, ErrInvalidToken
	}
	if len(payload.ID) == 0 || len(payload.ID) > 64 {
		return Session{}, ErrInvalidToken
	}
	for _, c := range payload.ID {
		if c < '!' || c > '~' {
			return Session{}, ErrInvalidToken
		}
	}
	return Session{
		UserID:    id,
		Role:      payload.Role,
		TokenID:   payload.ID,
		ExpiresAt: payload.ExpiresAt.UTC(),
		Version:   payload.Version,
	}, nil
}

func (s *Service) Authenticate(ctx context.Context, raw string) (Session, error) {
	session, err := s.verify(raw)
	if err != nil {
		return Session{}, err
	}
	var active bool
	err = s.db.WithContext(ctx).Raw(`
		SELECT EXISTS (
			SELECT 1 FROM users
			WHERE id = ? AND role = ? AND session_version = ?
			AND NOT EXISTS (SELECT 1 FROM revoked_tokens WHERE jti = ?)
		)`, session.UserID, session.Role, session.Version, session.TokenID).Scan(&active).Error
	if err != nil {
		return Session{}, fmt.Errorf("check session: %w", err)
	}
	if !active {
		return Session{}, ErrInvalidToken
	}
	return session, nil
}

func (s *Service) Logout(ctx context.Context, session Session) error {
	db := s.db.WithContext(ctx)
	err := db.Exec("INSERT INTO revoked_tokens (jti, expires_at) VALUES (?, ?)", session.TokenID, session.ExpiresAt).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrInvalidToken
	}
	if err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	if err := db.Exec("DELETE FROM revoked_tokens WHERE expires_at <= ? ORDER BY expires_at LIMIT 100", time.Now().UTC()).Error; err != nil {
		slog.WarnContext(ctx, "cleaning up expired token revocations", "error", err)
	}
	return nil
}
