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
	"github.com/mhrstv/uhms/internal/channel"
	"github.com/mhrstv/uhms/internal/httpapi"
	"github.com/mhrstv/uhms/internal/incident"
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

type testAccounts struct {
	ownerID, otherID, adminID int64
	owner, other, admin       string
}

func authenticatedAPI(t *testing.T, db *gorm.DB) (http.Handler, testAccounts) {
	t.Helper()
	users := user.NewService(db)
	sessions, err := auth.NewService(db, auth.Config{Secret: rand.Text() + rand.Text(), TTL: time.Hour})
	require.NoError(t, err)
	router := httpapi.NewRouter(httpapi.Dependencies{
		Users: users, Monitors: monitor.NewService(db), Incidents: incident.NewService(db),
		Channels: channel.NewService(db), Authenticate: sessions.Authenticate,
	})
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
	otherID, other := account("other@example.org", false)
	adminID, admin := account("admin@example.org", true)
	return router, testAccounts{
		ownerID: ownerID, otherID: otherID, adminID: adminID,
		owner: owner, other: other, admin: admin,
	}
}

func TestChannelsMySQL(t *testing.T) {
	db := migratedDatabase(t)
	router, accounts := authenticatedAPI(t, db)
	doc := loadOpenAPI(t, router)
	const collection = "/api/channels"
	request := func(token, method, suffix, body string, status int) map[string]any {
		t.Helper()
		rec := apiRequest(router, method, collection+suffix, token, body)
		require.Equal(t, status, rec.Code, rec.Body.String())
		if status == http.StatusNoContent {
			require.Empty(t, rec.Body.String())
			return nil
		}
		path := collection
		if strings.HasPrefix(suffix, "/") {
			path += "/{channelId}"
		}
		response := doc.Paths.Value(path).GetOperation(method).Responses.Status(status)
		var data map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		require.NoError(t, response.Value.Content.Get("application/json").Schema.Value.VisitJSON(data))
		if status < 300 {
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		} else {
			require.NotContains(t, rec.Body.String(), "SensitiveToken")
		}
		return data
	}
	pathFor := func(data map[string]any) string {
		return "/" + strconv.FormatInt(int64(data["id"].(float64)), 10)
	}
	owner, other, admin := accounts.owner, accounts.other, accounts.admin
	empty := request(owner, "GET", "", "", 200)
	require.Equal(t, map[string]any{
		"channels": []any{}, "total": float64(0), "page": float64(1), "page_size": float64(20),
	}, empty)
	request(owner, "POST", "", `{"owner_id":2,"url":"https://example.org/hook"}`, 400)
	request(owner, "POST", "", `{"url":"https://example.org/hook#fragment"}`, 422)
	first := request(owner, "POST", "", `{"url":" https://example.org/Alerts?key=SensitiveToken "}`, 201)
	require.Equal(t, float64(accounts.ownerID), first["owner_id"])
	require.Equal(t, "webhook", first["type"])
	require.Equal(t, true, first["enabled"])
	require.Equal(t, "https://example.org/Alerts?key=SensitiveToken", first["url"])
	path := pathFor(first)
	require.Equal(t, first, request(owner, "GET", path, "", 200))
	second := request(owner, "POST", "", `{"type":" WEBHOOK ","url":"http://receiver:8080/local","enabled":false}`, 201)
	require.Equal(t, false, second["enabled"])
	require.Equal(t, "webhook", second["type"])
	require.Equal(t, second, request(owner, "GET", pathFor(second), "", 200))
	page := request(owner, "GET", "?page=2&page_size=1", "", 200)
	require.Equal(t, float64(2), page["total"])
	require.Equal(t, float64(2), page["page"])
	require.Equal(t, float64(1), page["page_size"])
	require.Equal(t, []any{second}, page["channels"])
	require.Equal(t, []any{first, second}, request(owner, "GET", "", "", 200)["channels"])
	for _, token := range []string{other, admin} {
		require.Equal(t, empty, request(token, "GET", "", "", 200))
		request(token, "GET", path, "", 403)
		request(token, "PUT", path, `{"enabled":false}`, 403)
		request(token, "DELETE", path, "", 403)
	}
	adminChannel := request(admin, "POST", "", `{"url":"https://example.org/admin"}`, 201)
	require.Equal(t, float64(accounts.adminID), adminChannel["owner_id"])
	require.Equal(t, []any{adminChannel}, request(admin, "GET", "", "", 200)["channels"])
	request(owner, "GET", pathFor(adminChannel), "", 403)
	request(owner, "PUT", path, `{"url":"https://user:SensitiveToken@example.org","enabled":false}`, 422)
	require.Equal(t, first, request(owner, "GET", path, "", 200))
	disabled := request(owner, "PUT", path, `{"enabled":false}`, 200)
	require.Equal(t, false, disabled["enabled"])
	require.Equal(t, first["url"], disabled["url"])
	require.Equal(t, disabled, request(owner, "GET", path, "", 200))
	edited := request(owner, "PUT", path, `{"url":"https://example.org/updated"}`, 200)
	require.Equal(t, false, edited["enabled"])
	require.Equal(t, "https://example.org/updated", edited["url"])
	require.Equal(t, first["created_at"], edited["created_at"])
	require.Equal(t, edited, request(owner, "GET", path, "", 200))

	var wg sync.WaitGroup
	var responses [2]*httptest.ResponseRecorder
	start := make(chan struct{})
	for i, body := range []string{`{"enabled":true}`, `{"url":"https://example.org/final"}`} {
		wg.Go(func() {
			<-start
			responses[i] = apiRequest(router, "PUT", collection+path, owner, body)
		})
	}
	close(start)
	wg.Wait()
	for _, rec := range responses {
		require.Equal(t, 200, rec.Code, rec.Body.String())
	}
	final := request(owner, "GET", path, "", 200)
	require.Equal(t, true, final["enabled"])
	require.Equal(t, "https://example.org/final", final["url"])
	request(owner, "DELETE", path, "", 204)
	request(owner, "GET", path, "", 404)
	request(owner, "PUT", path, `{"enabled":true}`, 404)
	request(owner, "DELETE", path, "", 404)
	require.Equal(t, []any{second}, request(owner, "GET", "", "", 200)["channels"])
	require.Equal(t, 204, apiRequest(router, "DELETE", "/api/users/"+strconv.FormatInt(accounts.ownerID, 10), owner, "").Code)
	request(admin, "GET", pathFor(second), "", 404)
	require.Equal(t, adminChannel, request(admin, "GET", pathFor(adminChannel), "", 200))
}

func TestIncidentsMySQL(t *testing.T) {
	db := migratedDatabase(t)
	router, accounts := authenticatedAPI(t, db)
	doc := loadOpenAPI(t, router)
	create := func(ownerID int64, public bool) int64 {
		t.Helper()
		actor := auth.Session{UserID: ownerID, Role: auth.RoleUser}
		entry, err := monitor.NewService(db).Create(t.Context(), actor, monitor.Changes{
			Name: new("Site"), Type: new("http"), Target: new("https://example.org"), IsPublic: &public,
		})
		require.NoError(t, err)
		return entry.ID
	}
	site := create(accounts.ownerID, true)
	otherSite := create(accounts.ownerID, false)
	private := create(accounts.otherID, false)
	const collection = "/api/incidents"
	request := func(token, method, suffix string, status int) map[string]any {
		t.Helper()
		body := ""
		if method == "PUT" {
			body = acknowledgeBody
		}
		rec := apiRequest(router, method, collection+suffix, token, body)
		require.Equal(t, status, rec.Code, rec.Body.String())
		path := collection
		if strings.HasPrefix(suffix, "/") {
			path += "/{incidentId}"
		}
		response := doc.Paths.Value(path).GetOperation(method).Responses.Status(status)
		var data map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		require.NoError(t, response.Value.Content.Get("application/json").Schema.Value.VisitJSON(data))
		return data
	}
	require.Equal(t, map[string]any{
		"incidents": []any{}, "total": float64(0), "page": float64(1), "page_size": float64(20),
	}, request(accounts.owner, "GET", "", 200))

	start := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	tomorrow := start.Add(24 * time.Hour)
	rows := []incident.Incident{
		{MonitorID: site, StartedAt: start.Add(-time.Hour), ResolvedAt: &start, Cause: "connection failed"},
		{MonitorID: otherSite, StartedAt: start, ResolvedAt: new(start.Add(time.Minute)), Cause: "check timed out"},
		{MonitorID: site, StartedAt: tomorrow.Add(-time.Microsecond), Cause: "expected HTTP 200, received 503"},
		{MonitorID: otherSite, StartedAt: tomorrow, Cause: "connection failed"},
		{MonitorID: private, StartedAt: tomorrow, Cause: "private cause"},
	}
	require.NoError(t, db.Create(&rows).Error)
	list := func(token, query string, total int, indices ...int) {
		t.Helper()
		data := request(token, "GET", query, 200)
		require.Equal(t, float64(total), data["total"], query)
		items := data["incidents"].([]any)
		require.Len(t, items, len(indices), query)
		for i, index := range indices {
			require.Equal(t, float64(rows[index].ID), items[i].(map[string]any)["id"], query)
		}
	}
	list(accounts.owner, "", 4, 3, 2, 1, 0)
	list(accounts.other, "", 1, 4)
	list(accounts.admin, "?page_size=2", 5, 4, 3)
	list(accounts.admin, "?page_size=2&page=2", 5, 2, 1)
	list(accounts.owner, "?page=4&page_size=2", 4)
	list(accounts.owner, "?status=open", 2, 3, 2)
	list(accounts.owner, "?status=resolved", 2, 1, 0)
	list(accounts.owner, "?monitor_id="+strconv.FormatInt(private, 10), 0)
	list(accounts.admin, "?monitor_id="+strconv.FormatInt(site, 10), 2, 2, 0)
	list(accounts.owner, "?date=2026-01-02", 2, 2, 1)
	list(accounts.owner, "?from=2026-01-02&to=2026-01-02", 2, 2, 1)
	list(accounts.owner, "?from=2026-01-02T02:00:00%2B02:00&to=2026-01-02T00:00:00Z", 1, 1)
	list(accounts.owner, "?from=2026-01-02T00:00:00.0000001Z", 2, 3, 2)
	list(accounts.admin, "?to=2026-01-01", 1, 0)
	list(accounts.owner, "?monitor_id="+strconv.FormatInt(site, 10)+"&status=open&acknowledged=false&date=2026-01-02", 1, 2)

	path := func(index int) string { return "/" + strconv.FormatInt(rows[index].ID, 10) }
	for _, method := range []string{"GET", "PUT"} {
		request(accounts.other, method, path(2), 403)
		request(accounts.owner, method, path(4), 403)
		request(accounts.admin, method, "/9999", 404)
	}
	got := request(accounts.owner, "GET", path(2), 200)
	require.Equal(t, map[string]any{
		"id": float64(rows[2].ID), "monitor_id": float64(site), "status": "open", "cause": rows[2].Cause,
		"started_at": rows[2].StartedAt.Format(time.RFC3339Nano), "resolved_at": nil,
		"acknowledged": false, "acknowledged_by": nil,
	}, got)
	got["acknowledged"] = true
	got["acknowledged_by"] = float64(accounts.ownerID)
	require.Equal(t, got, request(accounts.owner, "PUT", path(2), 200))
	require.Equal(t, got, request(accounts.owner, "PUT", path(2), 200))
	require.Equal(t, got, request(accounts.admin, "PUT", path(2), 200))
	require.Equal(t, got, request(accounts.admin, "GET", path(2), 200))
	resolved := request(accounts.admin, "PUT", path(1), 200)
	require.Equal(t, "resolved", resolved["status"])
	require.Equal(t, rows[1].ResolvedAt.Format(time.RFC3339Nano), resolved["resolved_at"])
	require.Equal(t, float64(accounts.adminID), resolved["acknowledged_by"])
	list(accounts.owner, "?acknowledged=true", 2, 2, 1)
	list(accounts.owner, "?status=open&acknowledged=false", 1, 3)

	var wg sync.WaitGroup
	var responses [2]*httptest.ResponseRecorder
	begin := make(chan struct{})
	for i, token := range []string{accounts.owner, accounts.admin} {
		wg.Go(func() {
			<-begin
			responses[i] = apiRequest(router, "PUT", collection+path(3), token, acknowledgeBody)
		})
	}
	close(begin)
	wg.Wait()
	saved := request(accounts.owner, "GET", path(3), 200)
	require.Contains(t, []float64{float64(accounts.ownerID), float64(accounts.adminID)}, saved["acknowledged_by"])
	for _, rec := range responses {
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.JSONEq(t, jsonString(t, saved), rec.Body.String())
	}
}

func TestMonitorsMySQL(t *testing.T) {
	router, accounts := authenticatedAPI(t, migratedDatabase(t))
	ownerID, owner, other, admin := accounts.ownerID, accounts.owner, accounts.other, accounts.admin
	doc := loadOpenAPI(t, router)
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

func TestMonitorChecksMySQL(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC)
	db := migratedDatabase(t).Session(&gorm.Session{NowFunc: func() time.Time { return now }})
	router, accounts := authenticatedAPI(t, db)
	doc := loadOpenAPI(t, router)
	service := monitor.NewService(db)
	owner := auth.Session{UserID: accounts.ownerID, Role: auth.RoleUser}
	site, err := service.Create(t.Context(), owner, monitor.Changes{
		Name: new("Site"), Type: new("http"), Target: new("https://example.org"), IsPublic: new(true),
	})
	require.NoError(t, err)
	tcp, err := service.Create(t.Context(), owner, monitor.Changes{
		Name: new("TCP"), Type: new("tcp"), Target: new("example.org:443"), Enabled: new(false),
	})
	require.NoError(t, err)
	get := func(token string, id int64, endpoint string, status int) map[string]any {
		t.Helper()
		path := "/api/monitors/" + strconv.FormatInt(id, 10) + "/" + endpoint
		rec := apiRequest(router, "GET", path, token, "")
		require.Equal(t, status, rec.Code, rec.Body.String())
		name, _, _ := strings.Cut(endpoint, "?")
		response := doc.Paths.Value("/api/monitors/{monitorId}/" + name).Get.Responses.Status(status)
		var data map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
		require.NoError(t, response.Value.Content.Get("application/json").Schema.Value.VisitJSON(data))
		return data
	}

	for _, endpoint := range []string{"checks", "stats"} {
		get("", site.ID, endpoint, 401)
		get(accounts.other, site.ID, endpoint, 403)
		get(accounts.admin, tcp.ID+1, endpoint, 404)
	}
	require.Equal(t, map[string]any{
		"checks": []any{}, "page": float64(1), "page_size": float64(20), "total": float64(0),
	}, get(accounts.owner, site.ID, "checks", 200))
	require.Equal(t, map[string]any{
		"monitor_id": float64(site.ID), "range": "24h", "total_checks": float64(0),
		"successful_checks": float64(0), "failed_checks": float64(0),
		"uptime_percentage": nil, "average_response_time_ms": nil,
	}, get(accounts.owner, site.ID, "stats", 200))

	const day = 24 * time.Hour
	checks := []monitor.Check{
		{MonitorID: site.ID, Status: "up", StatusCode: new(200), ResponseTimeMS: 100, CheckedAt: now.Add(-day)},
		{MonitorID: site.ID, Status: "down", StatusCode: new(503), ResponseTimeMS: 201, Error: new("expected HTTP 200, received 503"), CheckedAt: now},
		{MonitorID: site.ID, Status: "up", StatusCode: new(200), ResponseTimeMS: 30, CheckedAt: now},
		{MonitorID: site.ID, Status: "down", Error: new("check timed out"), ResponseTimeMS: 169, CheckedAt: now.Add(-7 * day)},
		{MonitorID: site.ID, Status: "up", StatusCode: new(200), ResponseTimeMS: 50, CheckedAt: now.Add(-30 * day)},
		{MonitorID: site.ID, Status: "down", Error: new("connection failed"), ResponseTimeMS: 10, CheckedAt: now.Add(-30*day - time.Microsecond)},
		{MonitorID: tcp.ID, Status: "down", Error: new("connection failed"), ResponseTimeMS: 0, CheckedAt: now},
	}
	require.NoError(t, db.Create(&checks).Error)
	first := get(accounts.owner, site.ID, "checks?page_size=1", 200)
	require.Equal(t, float64(6), first["total"])
	require.Equal(t, float64(1), first["page_size"])
	require.Equal(t, []any{map[string]any{
		"id": float64(checks[2].ID), "monitor_id": float64(site.ID), "status": "up", "status_code": float64(200),
		"response_time_ms": float64(30), "error": nil, "checked_at": now.Format(time.RFC3339Nano),
	}}, first["checks"])
	second := get(accounts.admin, site.ID, "checks?page=2&page_size=1", 200)
	require.Equal(t, float64(2), second["page"])
	require.Equal(t, float64(6), second["total"])
	require.Equal(t, []any{map[string]any{
		"id": float64(checks[1].ID), "monitor_id": float64(site.ID), "status": "down", "status_code": float64(503),
		"response_time_ms": float64(201), "error": *checks[1].Error, "checked_at": now.Format(time.RFC3339Nano),
	}}, second["checks"])
	last := get(accounts.owner, site.ID, "checks?page=4&page_size=2", 200)
	require.Equal(t, []any{}, last["checks"])
	require.Equal(t, float64(6), last["total"])
	tcpHistory := get(accounts.owner, tcp.ID, "checks", 200)
	require.Equal(t, []any{map[string]any{
		"id": float64(checks[6].ID), "monitor_id": float64(tcp.ID), "status": "down", "status_code": nil,
		"response_time_ms": float64(0), "error": "connection failed", "checked_at": now.Format(time.RFC3339Nano),
	}}, tcpHistory["checks"])
	tcpStats := get(accounts.owner, tcp.ID, "stats", 200)
	require.Equal(t, float64(0), tcpStats["uptime_percentage"])
	require.Equal(t, float64(0), tcpStats["average_response_time_ms"])

	future := monitor.Check{MonitorID: site.ID, Status: "up", ResponseTimeMS: 500, CheckedAt: now.Add(time.Microsecond)}
	require.NoError(t, db.Create(&future).Error)
	for _, tc := range []struct {
		window                            string
		total, successes, uptime, average float64
	}{
		{"24h", 3, 2, 66.67, 110.33},
		{"7d", 4, 2, 50, 125},
		{"30d", 5, 3, 60, 110},
	} {
		stats := get(accounts.admin, site.ID, "stats?range="+tc.window, 200)
		require.Equal(t, map[string]any{
			"monitor_id": float64(site.ID), "range": tc.window, "total_checks": tc.total,
			"successful_checks": tc.successes, "failed_checks": tc.total - tc.successes,
			"uptime_percentage": tc.uptime, "average_response_time_ms": tc.average,
		}, stats)
		if tc.window == "24h" {
			require.Equal(t, stats, get(accounts.owner, site.ID, "stats", 200))
		}
	}
}
