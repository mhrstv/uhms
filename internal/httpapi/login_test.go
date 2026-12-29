package httpapi_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/httpapi"
)

const credentials = `{"email":" Ada@Example.org ","password":" correct horse "}`

func postLogin(router http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "request-123")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestLogin(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Login: func(_ context.Context, email, password string) (auth.Token, error) {
			require.Equal(t, "ada@example.org", email)
			require.Equal(t, " correct horse ", password)
			return auth.Token{Value: "signed-token", ExpiresAt: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}, nil
		},
	})
	rec := postLogin(router, credentials)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"token":"signed-token","expires_at":"2026-01-01T12:00:00Z"}`, rec.Body.String())
	response := loadOpenAPI(t, router).Paths.Value("/api/login").Post.Responses.Status(200)
	var body any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.NoError(t, response.Value.Content.Get("application/json").Schema.Value.VisitJSON(body))
}

func TestLoginValidation(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"role", `{"email":"a@example.org","password":"password","role":"admin"}`, 400, "invalid_json"},
		{"missing email", `{"password":"password"}`, 422, "validation_failed"},
		{"invalid email", `{"email":"invalid","password":"password"}`, 422, "validation_failed"},
		{"missing password", `{"email":"a@example.org"}`, 422, "validation_failed"},
		{"over 72 bytes", strings.Replace(credentials, " correct horse ", strings.Repeat("é", 37), 1), 422, "validation_failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router := httpapi.NewRouter(httpapi.Dependencies{
				Login: func(context.Context, string, string) (auth.Token, error) {
					t.Fatal("invalid request reached the login service")
					return auth.Token{}, nil
				},
			})
			rec := postLogin(router, tt.body)
			require.Equal(t, tt.status, rec.Code)
			assertAPIError(t, rec, tt.code)
		})
	}
}

func TestLoginFailure(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Login: func(context.Context, string, string) (auth.Token, error) {
			return auth.Token{}, errors.New("private database details")
		},
	})
	rec := postLogin(router, credentials)
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	assertAPIError(t, rec, "internal_error")
	require.NotContains(t, rec.Body.String(), "private database details")
	require.NotContains(t, rec.Body.String(), "correct horse")
}

func TestLoginRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		router := httpapi.NewRouter(httpapi.Dependencies{
			Login: func(context.Context, string, string) (auth.Token, error) {
				calls++
				return auth.Token{}, auth.ErrInvalidCredentials
			},
		})
		attempt := func(addr string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(credentials))
			req.RemoteAddr = addr
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Forwarded-For", "192.0.2.123")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			return rec
		}
		for range 5 {
			require.Equal(t, http.StatusUnauthorized, attempt("192.0.2.1:1234").Code)
		}
		rec := attempt("[::ffff:192.0.2.1]:5678")
		require.Equal(t, http.StatusTooManyRequests, rec.Code)
		require.Equal(t, "12", rec.Header().Get("Retry-After"))
		assertAPIError(t, rec, "rate_limited")
		require.Equal(t, 5, calls)
		require.Equal(t, http.StatusUnauthorized, attempt("192.0.2.2:1234").Code)
		time.Sleep(11 * time.Second)
		require.Equal(t, "1", attempt("192.0.2.1:1234").Header().Get("Retry-After"))
		time.Sleep(time.Second)
		require.Equal(t, http.StatusUnauthorized, attempt("192.0.2.1:1234").Code)
		require.Equal(t, http.StatusTooManyRequests, attempt("192.0.2.1:1234").Code)
		time.Sleep(time.Minute)
		require.Equal(t, http.StatusUnauthorized, attempt("192.0.2.1:1234").Code)
	})
}
