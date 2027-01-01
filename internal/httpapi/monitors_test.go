package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/monitor"
)

func TestMonitorAuthentication(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{})
	for _, tt := range []struct{ method, path string }{
		{"GET", "/api/monitors"},
		{"POST", "/api/monitors"},
		{"GET", "/api/monitors/1"},
		{"GET", "/api/monitors/1/checks"},
		{"GET", "/api/monitors/1/stats"},
		{"PUT", "/api/monitors/1"},
		{"DELETE", "/api/monitors/1"},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := apiRequest(router, tt.method, tt.path, "", "")
			require.Equal(t, http.StatusUnauthorized, rec.Code)
			assertAPIError(t, rec, "unauthorized")
		})
	}
}

func TestMonitorValidation(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Authenticate: func(context.Context, string) (auth.Session, error) {
			return auth.Session{UserID: 1, Role: "user"}, nil
		},
	})
	const collection = "/api/monitors"
	const item = collection + "/1"
	for _, tt := range []struct{ method, path, body, field string }{
		{"POST", collection, `{"type":"tcp","target":"example.org:443"}`, "name"},
		{"POST", collection, `{"name":"web","target":"https://example.org"}`, "type"},
		{"POST", collection, `{"name":"web","type":"http"}`, "target"},
		{"GET", collection + "?page_size=101", "", "page_size"},
		{"GET", collection + "?page=0", "", "page"},
		{"GET", collection + "?page=1&page=2", "", "page"},
		{"GET", collection + "?owner_id=2", "", "query"},
		{"GET", collection + "/-1", "", "monitorId"},
		{"GET", collection + "/0/checks", "", "monitorId"},
		{"GET", collection + "/abc/stats", "", "monitorId"},
		{"GET", item + "/checks?page_size=101", "", "page_size"},
		{"GET", item + "/checks?page=-1", "", "page"},
		{"GET", item + "/checks?page=1&page=2", "", "page"},
		{"GET", item + "/checks?monitor_id=2", "", "query"},
		{"GET", item + "/stats?range=", "", "range"},
		{"GET", item + "/stats?range=1d", "", "range"},
		{"GET", item + "/stats?range=24h&range=7d", "", "range"},
		{"GET", item + "/stats?page=1", "", "query"},
		{"GET", item + "/stats?range=30d&owner_id=2", "", "query"},
		{"GET", item + "/stats?range=%zz", "", "query"},
		{"DELETE", collection + "/abc", "", "monitorId"},
		{"PUT", item, "{}", "body"},
		{"PUT", item, `{"name":" "}`, "name"},
		{"PUT", item, jsonString(t, map[string]string{"name": strings.Repeat("x", 151)}), "name"},
		{"PUT", item, jsonString(t, map[string]string{"target": strings.Repeat("x", 513)}), "target"},
		{"PUT", item, `{"type":"udp"}`, "type"},
		{"PUT", item, `{"method":"UNKNOWN"}`, "method"},
		{"PUT", item, `{"expected_status":600}`, "expected_status"},
		{"PUT", item, `{"interval_seconds":0}`, "interval_seconds"},
		{"PUT", item, `{"interval_seconds":86401}`, "interval_seconds"},
		{"PUT", item, `{"timeout_ms":-10}`, "timeout_ms"},
	} {
		t.Run(tt.method+" "+tt.field, func(t *testing.T) {
			rec := apiRequest(router, tt.method, tt.path, "user-token", tt.body)
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			fields := assertAPIError(t, rec, "validation_failed")
			require.Len(t, fields, 1)
			require.Equal(t, tt.field, fields[0].Field)
		})
	}
	for _, key := range []string{"id", "owner_id", "current_status", "consecutive_failures", "next_check_at", "locked_until"} {
		body := jsonString(t, map[string]any{key: 1})
		rec := apiRequest(router, "PUT", item, "user-token", body)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assertAPIError(t, rec, "invalid_json")
	}
}

type monitorStub struct {
	httpapi.MonitorService
	err error
}

func (s monitorStub) Get(context.Context, auth.Session, int64) (monitor.Monitor, error) {
	return monitor.Monitor{}, s.err
}

func (s monitorStub) ListChecks(context.Context, auth.Session, int64, int, int) ([]monitor.Check, int64, error) {
	return nil, 0, s.err
}

func (s monitorStub) Stats(context.Context, auth.Session, int64, time.Duration) (monitor.Stats, error) {
	return monitor.Stats{}, s.err
}

func TestMonitorErrors(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		code   string
	}{
		{auth.ErrForbidden, 403, "forbidden"},
		{monitor.ErrNotFound, 404, "monitor_not_found"},
		{errors.New("private database details"), 500, "internal_error"},
	} {
		t.Run(tt.code, func(t *testing.T) {
			router := httpapi.NewRouter(httpapi.Dependencies{
				Monitors: monitorStub{err: tt.err},
				Authenticate: func(context.Context, string) (auth.Session, error) {
					return auth.Session{UserID: 1, Role: "user"}, nil
				},
			})
			for _, suffix := range []string{"", "/checks", "/stats"} {
				rec := apiRequest(router, "GET", "/api/monitors/1"+suffix, "user-token", "")
				require.Equal(t, tt.status, rec.Code)
				assertAPIError(t, rec, tt.code)
				require.NotContains(t, rec.Body.String(), "private database details")
			}
		})
	}
}

func TestMonitorExamples(t *testing.T) {
	doc := loadOpenAPI(t, httpapi.NewRouter(httpapi.Dependencies{}))
	const item = "/api/monitors/{monitorId}"
	for _, path := range []string{"/api/monitors", item, item + "/checks", item + "/stats"} {
		for _, operation := range doc.Paths.Value(path).Operations() {
			require.NotNil(t, operation.Security)
			require.Contains(t, (*operation.Security)[0], "bearerAuth")
			if operation.RequestBody == nil {
				continue
			}
			content := operation.RequestBody.Value.Content.Get("application/json")
			require.NotEmpty(t, content.Examples)
			for name, example := range content.Examples {
				require.NoError(t, content.Schema.Value.VisitJSON(example.Value.Value), name)
			}
		}
	}
}
