package httpapi_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/httpapi"
)

func apiRequest(router http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

type validationField struct {
	Field     string `json:"field"`
	Rule      string `json:"rule"`
	Parameter string `json:"parameter"`
}

func assertAPIError(t *testing.T, rec *httptest.ResponseRecorder, code string) []validationField {
	t.Helper()
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	id := rec.Header().Get("X-Request-ID")
	require.NotEmpty(t, id)
	var body struct {
		Error struct {
			Code      string            `json:"code"`
			Message   string            `json:"message"`
			RequestID string            `json:"request_id"`
			Fields    []validationField `json:"fields"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, code, body.Error.Code)
	require.NotEmpty(t, body.Error.Message)
	require.Equal(t, id, body.Error.RequestID)
	return body.Error.Fields
}

func TestRouterErrors(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{PingDB: func(context.Context) error { panic("private details") }})
	for _, tt := range []struct {
		method, path string
		status       int
		code         string
	}{
		{"GET", "/api/missing", 404, "not_found"},
		{"POST", "/healthz", 405, "method_not_allowed"},
		{"GET", "/readyz", 500, "internal_error"},
	} {
		t.Run(tt.code, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			require.Equal(t, tt.status, rec.Code)
			assertAPIError(t, rec, tt.code)
			require.NotContains(t, rec.Body.String(), "private details")
			if tt.status == http.StatusMethodNotAllowed {
				require.Equal(t, "GET", rec.Header().Get("Allow"))
			}
		})
	}
}

func TestPanicAfterResponseStarted(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{})
	router.Get("/test", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		panic("late failure")
	})
	rec := httptest.NewRecorder()
	require.PanicsWithValue(t, http.ErrAbortHandler, func() {
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test", nil))
	})
	require.Empty(t, rec.Body.String())
}

func TestHealthEndpoints(t *testing.T) {
	for _, tt := range []struct {
		path       string
		dbErr      error
		wantStatus int
		wantPings  int
	}{
		{"/healthz", errors.New("offline"), http.StatusOK, 0},
		{"/readyz", nil, http.StatusOK, 1},
		{"/readyz", errors.New("private database details"), http.StatusServiceUnavailable, 1},
		{"/metrics", errors.New("offline"), http.StatusOK, 0},
	} {
		t.Run(tt.path+" "+http.StatusText(tt.wantStatus), func(t *testing.T) {
			pings := 0
			handler := httpapi.NewRouter(httpapi.Dependencies{PingDB: func(ctx context.Context) error {
				pings++
				if _, ok := ctx.Deadline(); !ok {
					t.Error("database probe has no deadline")
				}
				return tt.dbErr
			}})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != tt.wantStatus || pings != tt.wantPings {
				t.Fatalf("got status %d and %d pings, want %d and %d", rec.Code, pings, tt.wantStatus, tt.wantPings)
			}
			if tt.dbErr != nil && strings.Contains(rec.Body.String(), tt.dbErr.Error()) {
				t.Error("database error exposed to client")
			}
			if tt.wantStatus == http.StatusServiceUnavailable {
				assertAPIError(t, rec, "database_unavailable")
			}
			if tt.path == "/metrics" && !strings.Contains(rec.Body.String(), "go_goroutines") {
				t.Error("missing Go runtime metrics")
			}
		})
	}
}
