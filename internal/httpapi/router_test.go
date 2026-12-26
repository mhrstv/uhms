package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mhrstv/uhms/internal/httpapi"
)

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
			handler := httpapi.NewRouter(func(ctx context.Context) error {
				pings++
				if _, ok := ctx.Deadline(); !ok {
					t.Error("database probe has no deadline")
				}
				return tt.dbErr
			})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != tt.wantStatus || pings != tt.wantPings {
				t.Fatalf("got status %d and %d pings, want %d and %d", rec.Code, pings, tt.wantStatus, tt.wantPings)
			}
			if tt.dbErr != nil && strings.Contains(rec.Body.String(), tt.dbErr.Error()) {
				t.Error("database error exposed to client")
			}
			if tt.path == "/metrics" && !strings.Contains(rec.Body.String(), "go_goroutines") {
				t.Error("missing Go runtime metrics")
			}
		})
	}
}
