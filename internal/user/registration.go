package user

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var ErrEmailTaken = errors.New("email already registered")

type Registration struct {
	Email     string
	FirstName string
	LastName  string
	Password  string
}

type User struct {
	ID        int64
	Email     string
	FirstName string
	LastName  string
	Role      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type account struct {
	User
	PasswordHash string
}

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

func (s *Service) Register(ctx context.Context, input Registration) (User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("hash password: %w", err)
	}

	record := account{
		User: User{
			Email:     input.Email,
			FirstName: input.FirstName,
			LastName:  input.LastName,
			Role:      "user",
		},
		PasswordHash: string(hash),
	}
	err = s.db.WithContext(ctx).Table("users").Create(&record).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return User{}, ErrEmailTaken
	}
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return record.User, nil
}
