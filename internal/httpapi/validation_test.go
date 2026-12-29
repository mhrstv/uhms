package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mhrstv/uhms/internal/httpapi"
)

func TestJSONHandler(t *testing.T) {
	type input struct {
		Name    string `json:"display_name" validate:"required,min=2"`
		Contact struct {
			Email string `json:"email" validate:"required,email"`
		} `json:"contact"`
	}
	const valid = `{"display_name":"Ada","contact":{"email":"ada@example.org"}}`
	const jsonType = "application/json"
	atLimit := valid + strings.Repeat(" ", (1<<20)-len(valid))

	for _, tt := range []struct {
		name, mediaType, body string
		status                int
		code                  string
	}{
		{"valid", jsonType, valid, 204, ""},
		{"exact limit", "application/json; charset=UTF-8", atLimit, 204, ""},
		{"over limit", jsonType, atLimit + " ", 413, "payload_too_large"},
		{"missing content type", "", valid, 415, "unsupported_media_type"},
		{"wrong content type", "text/plain", valid, 415, "unsupported_media_type"},
		{"wrong charset", "application/json; charset=utf-16", valid, 415, "unsupported_media_type"},
		{"empty", jsonType, "", 400, "invalid_json"},
		{"truncated", jsonType, `{"display_name":`, 400, "invalid_json"},
		{"null", jsonType, "null", 400, "invalid_json"},
		{"array", jsonType, "[]", 400, "invalid_json"},
		{"multiple objects", jsonType, valid + valid, 400, "invalid_json"},
		{"unknown field", jsonType, `{"secret":"private value"}`, 400, "invalid_json"},
		{"duplicate field", jsonType, `{"display_name":"A","display_name":"B"}`, 400, "invalid_json"},
		{"wrong type", jsonType, `{"display_name":false}`, 400, "invalid_json"},
		{"missing fields", jsonType, "{}", 422, "validation_failed"},
		{"invalid fields", jsonType, `{"display_name":"A","contact":{"email":"private value"}}`, 422, "validation_failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router := httpapi.NewRouter(httpapi.Dependencies{})
			router.Post("/test", httpapi.JSONHandler(func(w http.ResponseWriter, _ *http.Request, in input) {
				require.Equal(t, "Ada", in.Name)
				require.Equal(t, "ada@example.org", in.Contact.Email)
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", tt.mediaType)
			req.Header.Set("X-Request-ID", "test-id")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, tt.status, rec.Code)
			require.Equal(t, "test-id", rec.Header().Get("X-Request-ID"))
			if tt.code != "" {
				assertAPIError(t, rec, tt.code)
				require.NotContains(t, rec.Body.String(), "private value")
			}
			if tt.name == "invalid fields" {
				require.JSONEq(t, `{"error":{
					"code":"validation_failed",
					"message":"One or more fields are invalid.",
					"request_id":"test-id",
					"fields":[
						{"field":"display_name","rule":"min","parameter":"2"},
						{"field":"contact.email","rule":"email"}
					]
				}}`, rec.Body.String())
			}
		})
	}
}
