package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/incident"
)

const acknowledgeBody = `{"acknowledged":true}`

func TestIncidentAuthentication(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{})
	doc := loadOpenAPI(t, router)
	for _, path := range []string{"/api/incidents", "/api/incidents/{incidentId}"} {
		for method, op := range doc.Paths.Value(path).Operations() {
			require.NotNil(t, op.Security)
			require.Contains(t, (*op.Security)[0], "bearerAuth")
			rec := apiRequest(router, method, strings.Replace(path, "{incidentId}", "1", 1), "", "")
			require.Equal(t, http.StatusUnauthorized, rec.Code)
			assertAPIError(t, rec, "unauthorized")
		}
	}
	body := doc.Paths.Value("/api/incidents/{incidentId}").Put.RequestBody.Value.Content.Get("application/json")
	require.NoError(t, body.Schema.Value.VisitJSON(body.Example))
	require.JSONEq(t, acknowledgeBody, jsonString(t, body.Example))
}

func TestIncidentValidation(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Authenticate: func(context.Context, string) (auth.Session, error) {
			return auth.Session{UserID: 1, Role: auth.RoleUser}, nil
		},
	})
	for _, tc := range []struct{ method, suffix, body, field string }{
		{"GET", "?page=0", "", "page"},
		{"GET", "?page_size=101", "", "page_size"},
		{"GET", "?status=pending", "", "status"},
		{"GET", "?status=open&status=resolved", "", "status"},
		{"GET", "?monitor_id=-1", "", "monitor_id"},
		{"GET", "?monitor_id=9223372036854775808", "", "monitor_id"},
		{"GET", "?acknowledged=1", "", "acknowledged"},
		{"GET", "?date=2026-02-29", "", "date"},
		{"GET", "?date=2026-01-01&to=2026-01-02", "", "date"},
		{"GET", "?from=2026-01-02&to=2026-01-01", "", "to"},
		{"GET", "?from=2026-01-01T10:00:00", "", "from"},
		{"GET", "?to=unknown", "", "to"},
		{"GET", "?owner_id=2", "", "query"},
		{"GET", "/0", "", "incidentId"},
		{"PUT", "/xyz", acknowledgeBody, "incidentId"},
		{"PUT", "/1", `{}`, "acknowledged"},
		{"PUT", "/1", `{"acknowledged":false}`, "acknowledged"},
		{"PUT", "/1", `{"acknowledged":null}`, "acknowledged"},
	} {
		t.Run(tc.method+tc.suffix+tc.body, func(t *testing.T) {
			rec := apiRequest(router, tc.method, "/api/incidents"+tc.suffix, "token", tc.body)
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			fields := assertAPIError(t, rec, "validation_failed")
			require.Len(t, fields, 1)
			require.Equal(t, tc.field, fields[0].Field)
		})
	}
	for _, body := range []string{
		`{"acknowledged":true,"acknowledged_by":2}`,
		`{"acknowledged":true,"resolved_at":"2026-01-01T00:00:00Z"}`,
		`{"acknowledged":"true"}`,
		`{"acknowledged":true,"acknowledged":true}`,
	} {
		rec := apiRequest(router, "PUT", "/api/incidents/1", "token", body)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assertAPIError(t, rec, "invalid_json")
	}
}

type incidentStub struct {
	err error
}

func (s incidentStub) List(context.Context, auth.Session, incident.Filter) ([]incident.Incident, int64, error) {
	return nil, 0, s.err
}

func (s incidentStub) Get(context.Context, auth.Session, int64) (incident.Incident, error) {
	return incident.Incident{}, s.err
}

func (s incidentStub) Acknowledge(context.Context, auth.Session, int64) (incident.Incident, error) {
	return incident.Incident{}, s.err
}

func TestIncidentErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{auth.ErrForbidden, 403, "forbidden"},
		{incident.ErrNotFound, 404, "incident_not_found"},
		{errors.New("private database details"), 500, "internal_error"},
	} {
		router := httpapi.NewRouter(httpapi.Dependencies{
			Incidents: incidentStub{err: tc.err},
			Authenticate: func(context.Context, string) (auth.Session, error) {
				return auth.Session{UserID: 1, Role: auth.RoleUser}, nil
			},
		})
		for _, req := range []struct{ method, path, body string }{
			{"GET", "/api/incidents", ""},
			{"GET", "/api/incidents/1", ""},
			{"PUT", "/api/incidents/1", acknowledgeBody},
		} {
			if req.path == "/api/incidents" && tc.status == http.StatusNotFound {
				continue
			}
			rec := apiRequest(router, req.method, req.path, "token", req.body)
			require.Equal(t, tc.status, rec.Code)
			assertAPIError(t, rec, tc.code)
			require.NotContains(t, rec.Body.String(), "private database details")
		}
	}
}
