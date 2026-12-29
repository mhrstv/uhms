package user

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhrstv/uhms/internal/auth"
)

var (
	ErrNotFound        = errors.New("user not found")
	ErrCurrentPassword = errors.New("invalid current password")
)

const profileColumns = "id, email, first_name, last_name, role, created_at, updated_at"

type Update struct {
	Email           *string
	FirstName       *string
	LastName        *string
	Password        *string
	CurrentPassword string
	Role            *string
}

func (s *Service) BootstrapAdmin(ctx context.Context, id int64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var admin User
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("role = ?", auth.RoleAdmin).Take(&admin).Error
		if err == nil {
			return errors.New("an administrator already exists")
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		result := tx.Model(&User{}).Where("id = ?", id).Updates(map[string]any{
			"role":            auth.RoleAdmin,
			"session_version": gorm.Expr("session_version + 1"),
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Service) Get(ctx context.Context, actor auth.Session, id int64) (User, error) {
	if !actor.CanManage(id) {
		return User{}, auth.ErrForbidden
	}
	var result User
	err := s.db.WithContext(ctx).Select(profileColumns).Take(&result, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return User{}, ErrNotFound
	}
	return result, err
}

func (s *Service) Update(ctx context.Context, actor auth.Session, id int64, input Update) (User, error) {
	if !actor.CanManage(id) || (input.Role != nil && !actor.IsAdmin()) {
		return User{}, auth.ErrForbidden
	}
	var result User
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing account
		err := tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&existing, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("load profile: %w", err)
		}
		changeEmail := input.Email != nil && *input.Email != existing.Email
		changeRole := input.Role != nil && *input.Role != existing.Role
		if actor.UserID == id && (changeEmail || input.Password != nil) {
			if bcrypt.CompareHashAndPassword([]byte(existing.PasswordHash), []byte(input.CurrentPassword)) != nil {
				return ErrCurrentPassword
			}
		}
		changes := make(map[string]any)
		if input.FirstName != nil {
			changes["first_name"] = *input.FirstName
		}
		if input.LastName != nil {
			changes["last_name"] = *input.LastName
		}
		if changeEmail {
			changes["email"] = *input.Email
		}
		if changeRole {
			changes["role"] = *input.Role
		}
		if input.Password != nil {
			hash, err := bcrypt.GenerateFromPassword([]byte(*input.Password), bcrypt.DefaultCost)
			if err != nil {
				return fmt.Errorf("hash password: %w", err)
			}
			changes["password_hash"] = string(hash)
		}
		if changeEmail || changeRole || input.Password != nil {
			changes["session_version"] = gorm.Expr("session_version + 1")
		}
		if len(changes) == 0 {
			result = existing.User
			return nil
		}
		if err := tx.Model(&User{}).Where("id = ?", id).Updates(changes).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return ErrEmailTaken
			}
			return fmt.Errorf("update profile: %w", err)
		}
		return tx.Select(profileColumns).Take(&result, id).Error
	})
	if err != nil {
		return User{}, err
	}
	return result, nil
}

func (s *Service) Delete(ctx context.Context, actor auth.Session, id int64) error {
	if !actor.CanManage(id) {
		return auth.ErrForbidden
	}
	result := s.db.WithContext(ctx).Delete(&User{}, id)
	if result.Error != nil {
		return fmt.Errorf("delete user: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
