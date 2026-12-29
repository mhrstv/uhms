//go:build integration

package httpapi_test

import (
	"crypto/rand"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/monitor"
	"github.com/mhrstv/uhms/internal/testmysql"
	"github.com/mhrstv/uhms/internal/user"
	"github.com/mhrstv/uhms/migrations"
)

func migratedDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	cfg, db := testmysql.Start(t)
	runner, err := migrations.New(cfg)
	require.NoError(t, err)
	upErr := runner.Up()
	sourceErr, dbErr := runner.Close()
	require.NoError(t, upErr)
	require.NoError(t, sourceErr)
	require.NoError(t, dbErr)
	return db
}

func TestRegisterMySQL(t *testing.T) {
	db := migratedDatabase(t)
	router := httpapi.NewRouter(httpapi.Dependencies{Users: user.NewService(db)})
	password := " " + strings.Repeat("é", 35) + " "
	input := registration()
	input["password"] = password
	first := jsonString(t, input)
	input["email"] = "ada@example.org"
	second := jsonString(t, input)
	var responses [2]*httptest.ResponseRecorder
	var wg sync.WaitGroup
	for i, payload := range []string{first, second} {
		wg.Go(func() { responses[i] = postRegistration(router, payload) })
	}
	wg.Wait()
	created, duplicate := responses[0], responses[1]
	if created.Code == http.StatusConflict {
		created, duplicate = duplicate, created
	}
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	require.Equal(t, http.StatusConflict, duplicate.Code)
	assertAPIError(t, duplicate, "email_taken")

	var rows []struct {
		ID           int64
		Email        string
		FirstName    string
		LastName     string
		Role         string
		PasswordHash string
		CreatedAt    time.Time
		UpdatedAt    time.Time
	}
	require.NoError(t, db.Table("users").Find(&rows).Error)
	require.Len(t, rows, 1)
	row := rows[0]
	require.Positive(t, row.ID)
	require.Equal(t, "ada@example.org", row.Email)
	require.Equal(t, "Ada", row.FirstName)
	require.Equal(t, "Lovelace", row.LastName)
	require.Equal(t, "user", row.Role)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte(password)))
	require.False(t, row.CreatedAt.IsZero())
	require.Equal(t, row.CreatedAt, row.UpdatedAt)
	require.JSONEq(t, jsonString(t, map[string]any{
		"id": row.ID, "email": row.Email, "first_name": row.FirstName, "last_name": row.LastName,
		"role": row.Role, "created_at": row.CreatedAt, "updated_at": row.UpdatedAt,
	}), created.Body.String())
}

func TestLoginMySQL(t *testing.T) {
	db := migratedDatabase(t)
	cfg := auth.Config{Secret: rand.Text() + rand.Text(), TTL: time.Hour}
	sessions, err := auth.NewService(db, cfg)
	require.NoError(t, err)
	router := httpapi.NewRouter(httpapi.Dependencies{
		Users: user.NewService(db),
		Login: sessions.Login,
	})
	created := postRegistration(router, jsonString(t, registration()))
	require.Equal(t, http.StatusCreated, created.Code)
	var account struct {
		ID int64 `json:"id"`
	}
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &account))
	require.Positive(t, account.ID)

	wrong := postLogin(router, `{"email":"ada@example.org","password":"correct horse"}`)
	unknown := postLogin(router, `{"email":"unknown@example.org","password":" correct horse "}`)
	require.Equal(t, http.StatusUnauthorized, wrong.Code)
	require.Equal(t, wrong.Code, unknown.Code)
	assertAPIError(t, wrong, "invalid_credentials")
	require.JSONEq(t, wrong.Body.String(), unknown.Body.String())

	for _, role := range []string{"user", "admin"} {
		if role == "admin" {
			require.NoError(t, db.Table("users").Where("id = ?", account.ID).Update("role", role).Error)
		}
		rec := postLogin(router, credentials)
		require.Equal(t, http.StatusOK, rec.Code)
		var result struct {
			Token     string    `json:"token"`
			ExpiresAt time.Time `json:"expires_at"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result, json.RejectUnknownMembers(true)))
		token, err := jwt.Parse(result.Token, func(*jwt.Token) (any, error) {
			return []byte(cfg.Secret), nil
		}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
		require.NoError(t, err)
		payload := token.Claims.(jwt.MapClaims)
		require.Equal(t, strconv.FormatInt(account.ID, 10), payload["sub"])
		require.Equal(t, role, payload["role"])
		require.NotEmpty(t, payload["jti"])
		require.Equal(t, float64(result.ExpiresAt.Unix()), payload["exp"])
		require.Len(t, payload, 5)
	}
}

func TestLogoutMySQL(t *testing.T) {
	db := migratedDatabase(t)
	cfg := auth.Config{Secret: rand.Text() + rand.Text(), TTL: time.Hour}
	sessions, err := auth.NewService(db, cfg)
	require.NoError(t, err)
	router := httpapi.NewRouter(httpapi.Dependencies{
		Users:        user.NewService(db),
		Login:        sessions.Login,
		Authenticate: sessions.Authenticate,
		Logout:       sessions.Logout,
	})
	created := postRegistration(router, jsonString(t, registration()))
	require.Equal(t, http.StatusCreated, created.Code)
	login := func() string {
		t.Helper()
		rec := postLogin(router, credentials)
		require.Equal(t, http.StatusOK, rec.Code)
		var result struct {
			Token string `json:"token"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.NotEmpty(t, result.Token)
		return result.Token
	}
	first, second := login(), login()
	ctx := t.Context()
	session, err := sessions.Authenticate(ctx, first)
	require.NoError(t, err)
	require.NoError(t, db.Exec("INSERT INTO revoked_tokens (jti, expires_at) VALUES (?, ?)", "expired", time.Now().UTC().Add(-time.Hour)).Error)

	var status [2]int
	var wg sync.WaitGroup
	for i := range status {
		wg.Go(func() {
			status[i] = postLogout(router, "Bearer "+first).Code
		})
	}
	wg.Wait()
	require.ElementsMatch(t, []int{http.StatusNoContent, http.StatusUnauthorized}, status[:])
	var rows []struct {
		JTI       string
		ExpiresAt time.Time
	}
	require.NoError(t, db.Table("revoked_tokens").Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, session.TokenID, rows[0].JTI)
	require.Equal(t, session.ExpiresAt, rows[0].ExpiresAt)

	other, err := auth.NewService(db, cfg)
	require.NoError(t, err)
	_, err = other.Authenticate(ctx, first)
	require.ErrorIs(t, err, auth.ErrInvalidToken)
	stillActive, err := other.Authenticate(ctx, second)
	require.NoError(t, err)
	require.Equal(t, session.UserID, stillActive.UserID)
	require.NotEqual(t, session.TokenID, stillActive.TokenID)
	rec := postLogout(router, "Bearer "+first)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	assertAPIError(t, rec, "unauthorized")
	require.Equal(t, http.StatusNoContent, postLogout(router, "Bearer "+second).Code)
}

func TestUserProfilesMySQL(t *testing.T) {
	db := migratedDatabase(t)
	ctx := t.Context()
	users := user.NewService(db)
	sessions, err := auth.NewService(db, auth.Config{Secret: rand.Text() + rand.Text(), TTL: time.Hour})
	require.NoError(t, err)
	router := httpapi.NewRouter(httpapi.Dependencies{Users: users, Authenticate: sessions.Authenticate})
	doc := loadOpenAPI(t, router)
	request := func(token, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := apiRequest(router, method, path, token, body)
		require.Equal(t, status, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "password_hash")
		require.NotContains(t, rec.Body.String(), "session_version")
		require.NotContains(t, rec.Body.String(), "secret pass")
		if status == http.StatusNoContent {
			require.Empty(t, rec.Body.String())
		} else if status < 300 {
			path, _, _ = strings.Cut(path, "?")
			if strings.HasPrefix(path, "/api/users/") {
				path = "/api/users/{userId}"
			}
			response := doc.Paths.Value(path).GetOperation(method).Responses.Status(status)
			var data any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
			require.NoError(t, response.Value.Content.Get("application/json").Schema.Value.VisitJSON(data))
		}
		return rec
	}
	login := func(email, password string) string {
		t.Helper()
		token, err := sessions.Login(ctx, email, password)
		require.NoError(t, err)
		return token.Value
	}
	const password = "secret pass"
	owner, err := users.Register(ctx, user.Registration{
		Email: "owner@example.org", FirstName: "Ada", LastName: "Lovelace", Password: password,
	})
	require.NoError(t, err)
	admin, err := users.Register(ctx, user.Registration{
		Email: "admin@example.org", FirstName: "Alan", LastName: "Turing", Password: password,
	})
	require.NoError(t, err)
	require.ErrorIs(t, users.BootstrapAdmin(ctx, 99999), user.ErrNotFound)
	require.NoError(t, users.BootstrapAdmin(ctx, admin.ID))
	require.Error(t, users.BootstrapAdmin(ctx, owner.ID))
	ownerPath := "/api/users/" + strconv.FormatInt(owner.ID, 10)
	ownerToken := login(owner.Email, password)
	adminToken := login(admin.Email, password)
	request(ownerToken, "GET", ownerPath, "", 200)
	rec := request(ownerToken, "PUT", ownerPath, `{"first_name":" Augusta Ada "}`, 200)
	require.Contains(t, rec.Body.String(), `"first_name":"Augusta Ada"`)
	require.Contains(t, rec.Body.String(), `"last_name":"Lovelace"`)
	request(ownerToken, "GET", ownerPath, "", 200)
	request(ownerToken, "PUT", ownerPath, `{"role":"admin"}`, 403)
	request(ownerToken, "PUT", ownerPath, `{"password":"new secret pass"}`, 403)
	request(ownerToken, "PUT", ownerPath, `{"email":"new@example.org","current_password":"wrong"}`, 403)
	rec = request(ownerToken, "PUT", ownerPath, `{"email":"ADMIN@example.org","first_name":"Unwanted","current_password":"secret pass"}`, 409)
	assertAPIError(t, rec, "email_taken")
	rec = request(adminToken, "GET", ownerPath, "", 200)
	require.Contains(t, rec.Body.String(), "Augusta Ada")

	secondToken := login(owner.Email, password)
	request(ownerToken, "PUT", ownerPath, `{"email":" New@Example.org ","password":"new secret pass","current_password":"secret pass"}`, 200)
	request(ownerToken, "GET", ownerPath, "", 401)
	request(secondToken, "GET", ownerPath, "", 401)
	_, err = sessions.Login(ctx, "new@example.org", password)
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)
	ownerToken = login("new@example.org", "new secret pass")
	request(ownerToken, "GET", ownerPath, "", 200)
	request(adminToken, "PUT", ownerPath, `{"role":"admin"}`, 200)
	request(ownerToken, "GET", "/api/users", "", 401)
	promoted := login("new@example.org", "new secret pass")
	request(promoted, "GET", "/api/users", "", 200)
	request(adminToken, "PUT", ownerPath, `{"role":"user"}`, 200)
	request(promoted, "GET", "/api/users", "", 401)
	request(adminToken, "PUT", ownerPath, `{"role":"admin"}`, 200)
	request(promoted, "GET", "/api/users", "", 401)
	request(adminToken, "PUT", ownerPath, `{"role":"user","password":"reset secret pass"}`, 200)
	ownerToken = login("new@example.org", "reset secret pass")
	request(ownerToken, "GET", "/api/users", "", 403)

	create := `{"email":"Another@Example.org","first_name":"Ada","last_name":"Byron","password":"secret pass","role":"admin"}`
	rec = request(adminToken, "POST", "/api/users", create, 201)
	var created struct {
		ID   int64  `json:"id"`
		Role string `json:"role"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.Equal(t, "admin", created.Role)
	request(adminToken, "POST", "/api/users", create, 409)
	rec = request(adminToken, "GET", "/api/users?name=ada&email=EXAMPLE&role=user", "", 200)
	require.Contains(t, rec.Body.String(), `"total":1`)
	require.Contains(t, rec.Body.String(), "new@example.org")
	rec = request(adminToken, "GET", "/api/users?role=admin&page=2&page_size=1", "", 200)
	require.Contains(t, rec.Body.String(), `"total":2`)
	require.Contains(t, rec.Body.String(), "another@example.org")
	require.NotContains(t, rec.Body.String(), "admin@example.org")
	rec = request(adminToken, "GET", "/api/users?name=%25", "", 200)
	require.JSONEq(t, `{"users":[],"total":0,"page":1,"page_size":20}`, rec.Body.String())

	path := "/api/users/" + strconv.FormatInt(created.ID, 10)
	another := login("another@example.org", password)
	request(adminToken, "DELETE", path, "", 204)
	request(another, "GET", "/api/users", "", 401)
	request(adminToken, "GET", path, "", 404)
	request(adminToken, "PUT", path, `{"first_name":"Ada"}`, 404)
	request(adminToken, "DELETE", path, "", 404)
	request(ownerToken, "DELETE", ownerPath, "", 204)
	request(ownerToken, "GET", ownerPath, "", 401)
	request(adminToken, "GET", ownerPath, "", 404)
}

func TestMonitorsMySQL(t *testing.T) {
	db := migratedDatabase(t)
	users := user.NewService(db)
	sessions, err := auth.NewService(db, auth.Config{Secret: rand.Text() + rand.Text(), TTL: time.Hour})
	require.NoError(t, err)
	router := httpapi.NewRouter(httpapi.Dependencies{
		Users: users, Monitors: monitor.NewService(db), Authenticate: sessions.Authenticate,
	})
	doc := loadOpenAPI(t, router)
	account := func(email string, admin bool) (int64, string) {
		t.Helper()
		input := user.Registration{Email: email, FirstName: "Local", LastName: "Test", Password: rand.Text()}
		created, err := users.Register(t.Context(), input)
		require.NoError(t, err)
		if admin {
			require.NoError(t, users.BootstrapAdmin(t.Context(), created.ID))
		}
		token, err := sessions.Login(t.Context(), email, input.Password)
		require.NoError(t, err)
		return created.ID, token.Value
	}
	ownerID, owner := account("owner@example.org", false)
	_, other := account("other@example.org", false)
	_, admin := account("admin@example.org", true)
	const collection = "/api/monitors"
	request := func(token, method, path, body string, status int) map[string]any {
		t.Helper()
		rec := apiRequest(router, method, path, token, body)
		require.Equal(t, status, rec.Code, rec.Body.String())
		if status == http.StatusNoContent {
			require.Empty(t, rec.Body.String())
			return nil
		}
		path, _, _ = strings.Cut(path, "?")
		if path != collection {
			path = collection + "/{monitorId}"
		}
		response := doc.Paths.Value(path).GetOperation(method).Responses.Status(status)
		var data map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		require.NoError(t, response.Value.Content.Get("application/json").Schema.Value.VisitJSON(data))
		require.NotContains(t, rec.Body.String(), "locked_until")
		return data
	}
	pathFor := func(data map[string]any) string {
		return collection + "/" + strconv.FormatInt(int64(data["id"].(float64)), 10)
	}
	site := request(owner, "POST", collection, `{"name":" Site ","type":"HTTP","target":"https://example.org/health","is_public":true}`, 201)
	require.Equal(t, float64(ownerID), site["owner_id"])
	require.Equal(t, "Site", site["name"])
	require.Equal(t, "GET", site["method"])
	require.Equal(t, float64(200), site["expected_status"])
	require.Equal(t, float64(60), site["interval_seconds"])
	require.Equal(t, float64(5000), site["timeout_ms"])
	require.Equal(t, "unknown", site["current_status"])
	require.Equal(t, true, site["enabled"])
	require.NotNil(t, site["next_check_at"])
	path := pathFor(site)
	require.Equal(t, site, request(owner, "GET", path, "", 200))
	require.Equal(t, site, request(admin, "GET", path, "", 200))
	request(other, "GET", path, "", 403)
	request(other, "PUT", path, `{"name":"changed"}`, 403)
	request(other, "DELETE", path, "", 403)
	request(owner, "PUT", path, `{"type":"tcp"}`, 422)
	require.Equal(t, site, request(owner, "GET", path, "", 200))

	tcp := request(other, "POST", collection, `{"name":"DB","type":"tcp","target":"db.example.org:3306","interval_seconds":2,"enabled":false}`, 201)
	require.NotContains(t, tcp, "method")
	require.NotContains(t, tcp, "expected_status")
	require.Equal(t, float64(2000), tcp["timeout_ms"])
	require.Equal(t, false, tcp["is_public"])
	require.Nil(t, tcp["next_check_at"])
	require.Equal(t, tcp, request(other, "GET", pathFor(tcp), "", 200))
	request(other, "PUT", pathFor(tcp), `{"method":"HEAD"}`, 422)
	list := request(owner, "GET", collection, "", 200)
	require.Equal(t, float64(1), list["total"])
	require.Equal(t, []any{site}, list["monitors"])
	list = request(admin, "GET", collection+"?page=2&page_size=1", "", 200)
	require.Equal(t, float64(2), list["total"])
	require.Equal(t, []any{tcp}, list["monitors"])

	paused := request(owner, "PUT", path, `{"enabled":false,"is_public":false}`, 200)
	require.Nil(t, paused["next_check_at"])
	require.Equal(t, false, paused["enabled"])
	require.Equal(t, false, paused["is_public"])
	require.Equal(t, paused, request(owner, "GET", path, "", 200))
	resumed := request(admin, "PUT", path, `{"enabled":true,"method":"head","expected_status":204,"timeout_ms":1500}`, 200)
	require.Equal(t, "HEAD", resumed["method"])
	require.Equal(t, float64(204), resumed["expected_status"])
	require.Equal(t, float64(ownerID), resumed["owner_id"])
	require.NotNil(t, resumed["next_check_at"])
	require.Equal(t, resumed, request(owner, "GET", path, "", 200))
	changed := request(owner, "PUT", path, `{"type":"tcp","target":"[::1]:8080"}`, 200)
	require.NotContains(t, changed, "method")
	require.NotContains(t, changed, "expected_status")
	require.Equal(t, changed, request(owner, "GET", path, "", 200))
	request(admin, "DELETE", path, "", 204)
	request(owner, "GET", path, "", 404)
	request(owner, "PUT", path, `{"enabled":false}`, 404)
	request(owner, "DELETE", path, "", 404)
	request(other, "DELETE", pathFor(tcp), "", 204)
	owned := request(owner, "POST", collection, `{"name":"DB","type":"tcp","target":"db.example.org:3306"}`, 201)
	require.Equal(t, 204, apiRequest(router, "DELETE", "/api/users/"+strconv.FormatInt(ownerID, 10), owner, "").Code)
	request(admin, "GET", pathFor(owned), "", 404)
	require.Empty(t, request(admin, "GET", collection, "", 200)["monitors"])
}
