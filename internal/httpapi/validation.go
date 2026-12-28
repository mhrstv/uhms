package httpapi

import (
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

const maxJSONBytes = 1 << 20

var validate = newValidator()

func newValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		return name
	})
	return v
}

func JSONHandler[T any](next func(http.ResponseWriter, *http.Request, T)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		charset := params["charset"]
		if err != nil || mediaType != "application/json" || (charset != "" && !strings.EqualFold(charset, "utf-8")) {
			writeError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "Send UTF-8 JSON with Content-Type application/json.")
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBytes))
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			writeError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "The request body exceeds 1 MiB.")
			return
		}
		var input *T
		if err != nil || json.Unmarshal(body, &input, json.RejectUnknownMembers(true)) != nil || input == nil {
			writeError(w, r, http.StatusBadRequest, "invalid_json", "Send one valid JSON object with only the expected fields and types.")
			return
		}

		if err := validate.StructCtx(r.Context(), input); err != nil {
			violations, ok := errors.AsType[validator.ValidationErrors](err)
			if !ok {
				panic(err)
			}
			fields := make([]fieldError, 0, len(violations))
			for _, violation := range violations {
				path := strings.TrimPrefix(violation.Namespace(), reflect.TypeFor[T]().Name()+".")
				fields = append(fields, fieldError{Field: path, Rule: violation.Tag(), Parameter: violation.Param()})
			}
			writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "One or more fields are invalid.", fields...)
			return
		}
		next(w, r, *input)
	}
}
