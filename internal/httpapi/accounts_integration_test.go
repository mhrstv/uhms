//go:build integration

package httpapi_test

import (
	"crypto/rand"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/testmysql"
	"github.com/mhrstv/uhms/internal/user"
	"github.com/mhrstv/uhms/migrations"
)

func migratedDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	cfg, db := testmysql.Start(t)
	runner, err := migrations.New(cfg)
	require.NoError(t, err)
	upErr := runner.Up()
	sourceErr, dbErr := runner.Close()
	require.NoError(t, upErr)
	require.NoError(t, sourceErr)
	require.NoError(t, dbErr)
	return db
}

func TestRegisterMySQL(t *testing.T) {
	db := migratedDatabase(t)
	router := httpapi.NewRouter(httpapi.Dependencies{RegisterUser: user.NewService(db).Register})
	password := " " + strings.Repeat("é", 35) + " "
	input := registration()
	input["password"] = password
	first := jsonString(t, input)
	input["email"] = "ada@example.org"
	second := jsonString(t, input)
	var responses [2]*httptest.ResponseRecorder
	var wg sync.WaitGroup
	for i, payload := range []string{first, second} {
		wg.Go(func() { responses[i] = postRegistration(router, payload) })
	}
	wg.Wait()
	created, duplicate := responses[0], responses[1]
	if created.Code == http.StatusConflict {
		created, duplicate = duplicate, created
	}
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	require.Equal(t, http.StatusConflict, duplicate.Code)
	assertAPIError(t, duplicate, "email_taken")

	var rows []struct {
		ID           int64
		Email        string
		FirstName    string
		LastName     string
		Role         string
		PasswordHash string
		CreatedAt    time.Time
		UpdatedAt    time.Time
	}
	require.NoError(t, db.Table("users").Find(&rows).Error)
	require.Len(t, rows, 1)
	row := rows[0]
	require.Positive(t, row.ID)
	require.Equal(t, "ada@example.org", row.Email)
	require.Equal(t, "Ada", row.FirstName)
	require.Equal(t, "Lovelace", row.LastName)
	require.Equal(t, "user", row.Role)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte(password)))
	require.False(t, row.CreatedAt.IsZero())
	require.Equal(t, row.CreatedAt, row.UpdatedAt)
	require.JSONEq(t, jsonString(t, map[string]any{
		"id": row.ID, "email": row.Email, "first_name": row.FirstName, "last_name": row.LastName,
		"role": row.Role, "created_at": row.CreatedAt, "updated_at": row.UpdatedAt,
	}), created.Body.String())
}

func TestLoginMySQL(t *testing.T) {
	db := migratedDatabase(t)
	cfg := auth.Config{Secret: rand.Text() + rand.Text(), TTL: time.Hour}
	sessions, err := auth.NewService(db, cfg)
	require.NoError(t, err)
	router := httpapi.NewRouter(httpapi.Dependencies{
		RegisterUser: user.NewService(db).Register,
		Login:        sessions.Login,
	})
	created := postRegistration(router, jsonString(t, registration()))
	require.Equal(t, http.StatusCreated, created.Code)
	var account struct {
		ID int64 `json:"id"`
	}
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &account))
	require.Positive(t, account.ID)

	wrong := postLogin(router, `{"email":"ada@example.org","password":"correct horse"}`)
	unknown := postLogin(router, `{"email":"unknown@example.org","password":" correct horse "}`)
	require.Equal(t, http.StatusUnauthorized, wrong.Code)
	require.Equal(t, wrong.Code, unknown.Code)
	assertAPIError(t, wrong, "invalid_credentials")
	require.JSONEq(t, wrong.Body.String(), unknown.Body.String())

	for _, role := range []string{"user", "admin"} {
		if role == "admin" {
			require.NoError(t, db.Table("users").Where("id = ?", account.ID).Update("role", role).Error)
		}
		rec := postLogin(router, credentials)
		require.Equal(t, http.StatusOK, rec.Code)
		var result struct {
			Token     string    `json:"token"`
			ExpiresAt time.Time `json:"expires_at"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result, json.RejectUnknownMembers(true)))
		token, err := jwt.Parse(result.Token, func(*jwt.Token) (any, error) {
			return []byte(cfg.Secret), nil
		}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
		require.NoError(t, err)
		payload := token.Claims.(jwt.MapClaims)
		require.Equal(t, strconv.FormatInt(account.ID, 10), payload["sub"])
		require.Equal(t, role, payload["role"])
		require.NotEmpty(t, payload["jti"])
		require.Equal(t, float64(result.ExpiresAt.Unix()), payload["exp"])
		require.Len(t, payload, 5)
	}
}
