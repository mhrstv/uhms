package httpapi_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/httpapi"
)

func loadOpenAPI(t *testing.T, router http.Handler) *openapi3.T {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/yaml", rec.Header().Get("Content-Type"))
	doc, err := openapi3.NewLoader().LoadFromData(rec.Body.Bytes())
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))
	return doc
}

func TestOpenAPIRoutes(t *testing.T) {
	router := httpapi.NewRouter(nil)
	doc := loadOpenAPI(t, router)
	err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if path == "/docs/*" {
			return nil
		}
		item := doc.Paths.Value(path)
		require.NotNil(t, item, "missing path %s", path)
		require.NotNil(t, item.GetOperation(method), "missing operation %s %s", method, path)
		return nil
	})
	require.NoError(t, err)

	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			require.True(t, router.Match(chi.NewRouteContext(), method, path), "unimplemented operation %s %s", method, path)
		}
	}
}

func TestOpenAPIErrorExamples(t *testing.T) {
	type input struct {
		Email string `json:"email" validate:"email"`
	}
	router := httpapi.NewRouter(func(context.Context) error { return errors.New("offline") })
	router.Post("/test", httpapi.JSONHandler(func(http.ResponseWriter, *http.Request, input) {
		t.Error("invalid request reached the handler")
	}))
	router.Get("/panic", func(http.ResponseWriter, *http.Request) { panic("test") })
	doc := loadOpenAPI(t, router)
	for _, tt := range []struct {
		method, path, mediaType, body string
		status                        int
		component                     string
	}{
		{"POST", "/test", "application/json", "{", 400, "InvalidJSON"},
		{"POST", "/test", "application/json", strings.Repeat(" ", 1<<20+1), 413, "PayloadTooLarge"},
		{"POST", "/test", "text/plain", "{}", 415, "UnsupportedMediaType"},
		{"POST", "/test", "application/json", `{"email":"invalid"}`, 422, "ValidationFailed"},
		{"GET", "/panic", "", "", 500, "InternalError"},
		{"GET", "/readyz", "", "", 503, ""},
	} {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", tt.mediaType)
			req.Header.Set("X-Request-ID", "request-123")
			router.ServeHTTP(rec, req)
			require.Equal(t, tt.status, rec.Code)
			response := doc.Components.Responses[tt.component]
			if tt.component == "" {
				response = doc.Paths.Value(tt.path).Get.Responses.Status(tt.status)
			}
			require.NotNil(t, response)
			content := response.Value.Content.Get(rec.Header().Get("Content-Type"))
			require.NotNil(t, content)
			var body any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.NoError(t, content.Schema.Value.VisitJSON(body))
			require.Equal(t, content.Example, body)
		})
	}
}

func TestSwaggerUI(t *testing.T) {
	router := httpapi.NewRouter(nil)
	for _, path := range []string{"/docs", "/docs/", "/docs/swagger-ui.css", "/docs/swagger-ui-bundle.js", "/docs/swagger-ui-standalone-preset.js"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			require.Equal(t, http.StatusOK, rec.Code)
			require.NotEmpty(t, rec.Body.Bytes())
			if path == "/docs" || path == "/docs/" {
				mediaType, _, err := mime.ParseMediaType(rec.Header().Get("Content-Type"))
				require.NoError(t, err)
				require.Equal(t, "text/html", mediaType)
				require.Contains(t, rec.Body.String(), "/openapi.yaml")
				require.Contains(t, rec.Body.String(), "/docs/swagger-ui-bundle.js")
			}
		})
	}
}
