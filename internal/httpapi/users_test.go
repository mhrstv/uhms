package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/user"
)

func userRequest(router http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestUserPermissions(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Users: user.NewService(nil),
		Authenticate: func(context.Context, string) (auth.Session, error) {
			return auth.Session{UserID: 1, Role: "user"}, nil
		},
	})
	for _, tt := range []struct {
		method, path, body string
	}{
		{"GET", "/api/users", ""},
		{"POST", "/api/users", "{}"},
		{"GET", "/api/users/2", ""},
		{"PUT", "/api/users/2", `{"first_name":"Ada"}`},
		{"DELETE", "/api/users/2", ""},
		{"PUT", "/api/users/1", `{"role":"admin"}`},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := userRequest(router, tt.method, tt.path, "", tt.body)
			require.Equal(t, http.StatusUnauthorized, rec.Code)
			assertAPIError(t, rec, "unauthorized")
			rec = userRequest(router, tt.method, tt.path, "user-token", tt.body)
			require.Equal(t, http.StatusForbidden, rec.Code)
			assertAPIError(t, rec, "forbidden")
		})
	}
}

func TestUserValidation(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Authenticate: func(context.Context, string) (auth.Session, error) {
			return auth.Session{UserID: 1, Role: "admin"}, nil
		},
	})
	for _, tt := range []struct {
		method, path, body, field string
	}{
		{"GET", "/api/users/0", "", "userId"},
		{"PUT", "/api/users/-1", `{"first_name":"Test"}`, "userId"},
		{"DELETE", "/api/users/abc", "", "userId"},
		{"GET", "/api/users?page=0", "", "page"},
		{"GET", "/api/users?page_size=101", "", "page_size"},
		{"GET", "/api/users?role=owner", "", "role"},
		{"GET", "/api/users?name=a&name=b", "", "name"},
		{"GET", "/api/users?other=1", "", "query"},
		{"POST", "/api/users", jsonString(t, registration()), "role"},
		{"PUT", "/api/users/1", "{}", "body"},
		{"PUT", "/api/users/1", `{"current_password":"secret"}`, "body"},
		{"PUT", "/api/users/1", `{"first_name":"  "}`, "first_name"},
		{"PUT", "/api/users/1", `{"last_name":""}`, "last_name"},
		{"PUT", "/api/users/1", `{"password":"short"}`, "password"},
		{"PUT", "/api/users/1", `{"role":"owner"}`, "role"},
		{"PUT", "/api/users/1", `{"email":"invalid"}`, "email"},
	} {
		t.Run(tt.method+" "+tt.path+" "+tt.field, func(t *testing.T) {
			rec := userRequest(router, tt.method, tt.path, "admin-token", tt.body)
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			fields := assertAPIError(t, rec, "validation_failed")
			require.Len(t, fields, 1)
			require.Equal(t, tt.field, fields[0].Field)
		})
	}
	for _, body := range []string{`{"id":2}`, `{"password_hash":"private"}`, `{"session_version":0}`} {
		rec := userRequest(router, "PUT", "/api/users/1", "admin-token", body)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assertAPIError(t, rec, "invalid_json")
	}
}
