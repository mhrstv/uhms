package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/channel"
	"github.com/mhrstv/uhms/internal/httpapi"
)

func TestChannelAuthenticationAndSchemas(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{})
	doc := loadOpenAPI(t, router)
	for _, path := range []string{"/api/channels", "/api/channels/{channelId}"} {
		for method, op := range doc.Paths.Value(path).Operations() {
			require.NotNil(t, op.Security)
			require.Contains(t, (*op.Security)[0], "bearerAuth")
			rec := apiRequest(router, method, strings.Replace(path, "{channelId}", "1", 1), "", "")
			require.Equal(t, http.StatusUnauthorized, rec.Code)
			assertAPIError(t, rec, "unauthorized")
			if op.RequestBody == nil {
				continue
			}
			content := op.RequestBody.Value.Content.Get("application/json")
			require.Error(t, content.Schema.Value.VisitJSON(map[string]any{}))
			if method == "POST" {
				require.NoError(t, content.Schema.Value.VisitJSON(content.Example))
				require.Error(t, content.Schema.Value.VisitJSON(map[string]any{"enabled": true}))
			} else {
				require.NotEmpty(t, content.Examples)
				for name, example := range content.Examples {
					require.NoError(t, content.Schema.Value.VisitJSON(example.Value.Value), name)
				}
			}
		}
	}
}

func TestChannelValidation(t *testing.T) {
	router := httpapi.NewRouter(httpapi.Dependencies{
		Channels: channel.NewService(nil),
		Authenticate: func(context.Context, string) (auth.Session, error) {
			return auth.Session{UserID: 1, Role: auth.RoleUser}, nil
		},
	})
	for _, tc := range []struct{ method, suffix, body, field string }{
		{"GET", "?page=0", "", "page"},
		{"GET", "?page_size=101", "", "page_size"},
		{"GET", "?page=1&page=2", "", "page"},
		{"GET", "?owner_id=3", "", "query"},
		{"GET", "/0", "", "channelId"},
		{"DELETE", "/abc", "", "channelId"},
		{"PUT", "/-1", `{"enabled":true}`, "channelId"},
		{"POST", "", `{}`, "url"},
		{"POST", "", `{"type":"email","url":"https://example.org"}`, "type"},
		{"POST", "", `{"url":"  "}`, "url"},
		{"POST", "", `{"url":"ftp://example.org"}`, "url"},
		{"POST", "", `{"url":"https://name:secret@example.org/hook"}`, "url"},
		{"PUT", "/1", `{}`, "body"},
		{"PUT", "/1", `{"type":"webhook"}`, "body"},
		{"PUT", "/1", `{"enabled":null}`, "body"},
		{"PUT", "/1", `{"type":"sms","enabled":true}`, "type"},
		{"PUT", "/1", jsonString(t, map[string]string{"url": strings.Repeat("a", 513)}), "url"},
	} {
		t.Run(tc.method+tc.suffix+tc.field, func(t *testing.T) {
			rec := apiRequest(router, tc.method, "/api/channels"+tc.suffix, "token", tc.body)
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			fields := assertAPIError(t, rec, "validation_failed")
			require.Len(t, fields, 1)
			require.Equal(t, tc.field, fields[0].Field)
			require.NotContains(t, rec.Body.String(), "secret")
		})
	}
	for _, body := range []string{
		`{"owner_id":2,"url":"https://example.org"}`,
		`{"id":2,"enabled":false}`,
		`{"created_at":"2026-01-01T00:00:00Z"}`,
		`{"enabled":false,"enabled":true}`,
		`{"enabled":"false"}`,
	} {
		rec := apiRequest(router, "PUT", "/api/channels/1", "token", body)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		assertAPIError(t, rec, "invalid_json")
	}
}

type channelStub struct {
	httpapi.ChannelService
	err error
}

func (s channelStub) Get(context.Context, auth.Session, int64) (channel.AlertChannel, error) {
	return channel.AlertChannel{}, s.err
}

func TestChannelErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{auth.ErrForbidden, 403, "forbidden"},
		{channel.ErrNotFound, 404, "channel_not_found"},
		{errors.New("private webhook details"), 500, "internal_error"},
	} {
		router := httpapi.NewRouter(httpapi.Dependencies{
			Channels: channelStub{err: tc.err},
			Authenticate: func(context.Context, string) (auth.Session, error) {
				return auth.Session{UserID: 1, Role: auth.RoleUser}, nil
			},
		})
		rec := apiRequest(router, "GET", "/api/channels/1", "token", "")
		require.Equal(t, tc.status, rec.Code)
		assertAPIError(t, rec, tc.code)
		require.NotContains(t, rec.Body.String(), "private webhook details")
	}
}
