package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var ErrInvalidCredentials = errors.New("invalid credentials")

type Config struct {
	Secret string        `env:"UHMS_JWT_SECRET,required,notEmpty"`
	TTL    time.Duration `env:"UHMS_JWT_TTL,notEmpty" envDefault:"1h"`
}

type Service struct {
	db        *gorm.DB
	key       []byte
	ttl       time.Duration
	dummyHash []byte
}

type Token struct {
	Value     string
	ExpiresAt time.Time
}

type claims struct {
	jwt.RegisteredClaims
	Role    string `json:"role"`
	Version uint64 `json:"ver,omitempty"`
}

func NewService(db *gorm.DB, cfg Config) (*Service, error) {
	if len(strings.TrimSpace(cfg.Secret)) < 32 {
		return nil, errors.New("UHMS_JWT_SECRET must be at least 32 bytes")
	}
	if cfg.TTL < time.Second || cfg.TTL%time.Second != 0 {
		return nil, errors.New("UHMS_JWT_TTL must be a positive whole number of seconds")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("prepare password check: %w", err)
	}
	return &Service{db: db, key: []byte(cfg.Secret), ttl: cfg.TTL, dummyHash: hash}, nil
}

func (s *Service) Login(ctx context.Context, email, password string) (Token, error) {
	var account struct {
		ID             int64
		Role           string
		PasswordHash   string
		SessionVersion uint64
	}
	err := s.db.WithContext(ctx).Table("users").Select("id", "role", "password_hash", "session_version").
		Where("email = ?", email).Take(&account).Error
	missing := errors.Is(err, gorm.ErrRecordNotFound)
	if err != nil && !missing {
		return Token{}, fmt.Errorf("look up account: %w", err)
	}
	hash := []byte(account.PasswordHash)
	if missing {
		hash = s.dummyHash
	}
	err = bcrypt.CompareHashAndPassword(hash, []byte(password))
	if missing || errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return Token{}, ErrInvalidCredentials
	}
	if err != nil {
		return Token{}, fmt.Errorf("verify password: %w", err)
	}
	return s.issue(account.ID, account.Role, account.SessionVersion)
}

func (s *Service) issue(id int64, role string, version uint64) (Token, error) {
	now := time.Now().UTC().Truncate(time.Second)
	expires := now.Add(s.ttl)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatInt(id, 10),
			ID:        rand.Text(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
		Role:    role,
		Version: version,
	})
	value, err := token.SignedString(s.key)
	if err != nil {
		return Token{}, fmt.Errorf("sign token: %w", err)
	}
	return Token{Value: value, ExpiresAt: expires}, nil
}
