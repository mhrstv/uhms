package httpapi_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/user"
)

type registrationStub struct {
	httpapi.UserService
	register func(context.Context, user.Registration) (user.User, error)
}

func (s registrationStub) Register(ctx context.Context, input user.Registration) (user.User, error) {
	return s.register(ctx, input)
}

func registration() map[string]any {
	return map[string]any{
		"email": " Ada@Example.org ", "first_name": " Ada ", "last_name": " Lovelace ", "password": " correct horse ",
	}
}

func jsonString(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return string(data)
}

func postRegistration(router http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "request-123")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRegister(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	router := httpapi.NewRouter(httpapi.Dependencies{
		Users: registrationStub{register: func(_ context.Context, in user.Registration) (user.User, error) {
			require.Equal(t, user.Registration{
				Email: "ada@example.org", FirstName: "Ada", LastName: "Lovelace", Password: " correct horse ",
			}, in)
			return user.User{
				ID: 42, Email: in.Email, FirstName: in.FirstName, LastName: in.LastName,
				Role: "user", CreatedAt: now, UpdatedAt: now,
			}, nil
		}},
	})
	rec := postRegistration(router, jsonString(t, registration()))
	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.Equal(t, "request-123", rec.Header().Get("X-Request-ID"))
	require.JSONEq(t, `{
		"id":42,"email":"ada@example.org","first_name":"Ada","last_name":"Lovelace","role":"user",
		"created_at":"2026-01-01T12:00:00Z","updated_at":"2026-01-01T12:00:00Z"
	}`, rec.Body.String())
	response := loadOpenAPI(t, router).Paths.Value("/api/register").Post.Responses.Status(201)
	var body any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.NoError(t, response.Value.Content.Get("application/json").Schema.Value.VisitJSON(body))
}

func TestRegisterValidation(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Users: registrationStub{register: func(context.Context, user.Registration) (user.User, error) {
			t.Fatal("invalid request reached the registration service")
			return user.User{}, nil
		}},
	})
	for field, value := range map[string]any{"role": "admin", "id": 1, "password_hash": "hash"} {
		input := registration()
		input[field] = value
		rec := postRegistration(router, jsonString(t, input))
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assertAPIError(t, rec, "invalid_json")
	}

	for _, tt := range []struct {
		field, value, rule, parameter string
	}{
		{"email", "", "required", ""},
		{"email", "invalid", "email", ""},
		{"email", strings.Repeat("a", 245) + "@example.org", "max", "255"},
		{"first_name", "  ", "required", ""},
		{"first_name", strings.Repeat("a", 101), "max", "100"},
		{"last_name", "\t", "required", ""},
		{"last_name", strings.Repeat("b", 101), "max", "100"},
		{"password", "", "required", ""},
		{"password", "        ", "notblank", ""},
		{"password", "1234567", "min", "8"},
		{"password", strings.Repeat("é", 36) + "x", "maxbytes", "72"},
	} {
		t.Run(tt.field+" "+tt.rule, func(t *testing.T) {
			input := registration()
			input[tt.field] = tt.value
			rec := postRegistration(router, jsonString(t, input))
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
			fields := assertAPIError(t, rec, "validation_failed")
			require.Equal(t, []validationField{{Field: tt.field, Rule: tt.rule, Parameter: tt.parameter}}, fields)
		})
	}
}

func TestRegisterErrors(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		code   string
	}{
		{user.ErrEmailTaken, http.StatusConflict, "email_taken"},
		{errors.New("private database details"), http.StatusInternalServerError, "internal_error"},
	} {
		t.Run(tt.code, func(t *testing.T) {
			router := httpapi.NewRouter(httpapi.Dependencies{
				Users: registrationStub{register: func(context.Context, user.Registration) (user.User, error) {
					return user.User{}, tt.err
				}},
			})
			rec := postRegistration(router, jsonString(t, registration()))
			require.Equal(t, tt.status, rec.Code)
			assertAPIError(t, rec, tt.code)
			require.NotContains(t, rec.Body.String(), "private database details")
			require.NotContains(t, rec.Body.String(), "correct horse")
		})
	}
}
