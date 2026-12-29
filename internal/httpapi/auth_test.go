package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/httpapi"
)

func postLogout(router http.Handler, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	for _, header := range headers {
		req.Header.Add("Authorization", header)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestLogout(t *testing.T) {
	session := auth.Session{UserID: 42, Role: "user", TokenID: "session-id", ExpiresAt: time.Now().Add(time.Hour)}
	called := false
	router := httpapi.NewRouter(httpapi.Dependencies{
		Authenticate: func(_ context.Context, raw string) (auth.Session, error) {
			require.Equal(t, "signed-token", raw)
			return session, nil
		},
		Logout: func(_ context.Context, got auth.Session) error {
			require.Equal(t, session, got)
			called = true
			return nil
		},
	})
	rec := postLogout(router, "bEaReR  signed-token")
	require.True(t, called)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Empty(t, rec.Body.String())
	require.NotEmpty(t, rec.Header().Get("X-Request-ID"))
}

func TestLogoutRequiresBearerHeader(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Authenticate: func(context.Context, string) (auth.Session, error) {
			t.Fatal("malformed authorization reached the verifier")
			return auth.Session{}, nil
		},
	})
	for _, tt := range []struct {
		name    string
		headers []string
	}{
		{"missing", nil},
		{"wrong scheme", []string{"Basic token"}},
		{"empty", []string{"Bearer  "}},
		{"extra value", []string{"Bearer token another"}},
		{"comma separated", []string{"Bearer token,another"}},
		{"duplicate headers", []string{"Bearer token", "Bearer another"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := postLogout(router, tt.headers...)
			require.Equal(t, http.StatusUnauthorized, rec.Code)
			require.Equal(t, "Bearer", rec.Header().Get("WWW-Authenticate"))
			assertAPIError(t, rec, "unauthorized")
		})
	}
	req := httptest.NewRequest(http.MethodPost, "/api/logout?token=secret", strings.NewReader(`{"token":"secret"}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestSessionErrors(t *testing.T) {
	dbErr := errors.New("private database details")
	for _, tt := range []struct {
		name               string
		authErr, logoutErr error
		status             int
		code               string
	}{
		{"rejected token", auth.ErrInvalidToken, nil, 401, "unauthorized"},
		{"concurrent revocation", nil, auth.ErrInvalidToken, 401, "unauthorized"},
		{"revocation check failed", dbErr, nil, 500, "internal_error"},
		{"revocation write failed", nil, dbErr, 500, "internal_error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			router := httpapi.NewRouter(httpapi.Dependencies{
				Authenticate: func(context.Context, string) (auth.Session, error) {
					return auth.Session{}, tt.authErr
				},
				Logout: func(context.Context, auth.Session) error {
					called = true
					return tt.logoutErr
				},
			})
			rec := postLogout(router, "Bearer private-token")
			require.Equal(t, tt.authErr == nil, called)
			require.Equal(t, tt.status, rec.Code)
			assertAPIError(t, rec, tt.code)
			require.NotContains(t, rec.Body.String(), "private-token")
			require.NotContains(t, rec.Body.String(), dbErr.Error())
			if tt.status == http.StatusUnauthorized {
				require.Equal(t, `Bearer error="invalid_token"`, rec.Header().Get("WWW-Authenticate"))
			}
		})
	}
}
