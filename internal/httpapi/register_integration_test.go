//go:build integration

package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/testmysql"
	"github.com/mhrstv/uhms/internal/user"
	"github.com/mhrstv/uhms/migrations"
)

func TestRegisterMySQL(t *testing.T) {
	cfg, db := testmysql.Start(t)
	runner, err := migrations.New(cfg)
	require.NoError(t, err)
	upErr := runner.Up()
	sourceErr, dbErr := runner.Close()
	require.NoError(t, upErr)
	require.NoError(t, sourceErr)
	require.NoError(t, dbErr)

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
