//go:build integration

package checker

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/mhrstv/uhms/internal/auth"
	"github.com/mhrstv/uhms/internal/incident"
	"github.com/mhrstv/uhms/internal/monitor"
	"github.com/mhrstv/uhms/internal/testmysql"
	"github.com/mhrstv/uhms/migrations"
)

func TestCheckerMySQL(t *testing.T) {
	cfg, db := testmysql.Start(t)
	s, err := New(db, Config{Workers: 2, PollInterval: time.Second, FailureThreshold: 2})
	require.NoError(t, err)
	require.Error(t, s.ready(t.Context()))
	runner, err := migrations.New(cfg)
	require.NoError(t, err)
	upErr := runner.Up()
	sourceErr, dbErr := runner.Close()
	require.NoError(t, upErr)
	require.NoError(t, sourceErr)
	require.NoError(t, dbErr)
	require.NoError(t, s.ready(t.Context()))
	require.NoError(t, db.Exec(`INSERT INTO users (email, password_hash, first_name, last_name)
		VALUES ('test@example.org', 'test-hash', 'Local', 'Test')`).Error)

	for _, tc := range []struct {
		name string
		run  func(*testing.T, *gorm.DB)
	}{
		{"claims", testClaims},
		{"skip locked", testSkipLocked},
		{"transitions", testTransitions},
		{"rollback", testRollback},
		{"workers", testWorkers},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { require.NoError(t, db.Exec("DELETE FROM monitors").Error) })
			tc.run(t, db)
		})
	}
}

func testSkipLocked(t *testing.T, db *gorm.DB) {
	first := newMonitor(t, db, "https://example.org/first")
	second := newMonitor(t, db, "https://example.org/second")
	tx := db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	require.NoError(t, tx.Exec("SELECT id FROM monitors WHERE id = ? FOR UPDATE", first.ID).Error)

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	s := store{db: db, threshold: 2}
	entry, err := s.claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, entry)
	require.Equal(t, second.ID, entry.ID)
}

func newMonitor(t *testing.T, db *gorm.DB, target string) monitor.Monitor {
	t.Helper()
	actor := auth.Session{UserID: 1, Role: auth.RoleUser}
	m, err := monitor.NewService(db).Create(t.Context(), actor, monitor.Changes{
		Name: new("Site"), Type: new("http"), Target: &target, IntervalSeconds: new(60),
	})
	require.NoError(t, err)
	return m
}

func claimOne(t *testing.T, s store) job {
	t.Helper()
	entry, err := s.claim(t.Context())
	require.NoError(t, err)
	require.NotNil(t, entry)
	return *entry
}

func testClaims(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	s := store{db: db, threshold: 2}
	api := monitor.NewService(db)
	actor := auth.Session{UserID: 1, Role: auth.RoleUser}
	m := newMonitor(t, db, "https://example.org")
	future := newMonitor(t, db, "https://example.org/future")
	require.NoError(t, db.Exec("UPDATE monitors SET next_check_at = UTC_TIMESTAMP(6) + INTERVAL 1 HOUR WHERE id = ?", future.ID).Error)
	paused := newMonitor(t, db, "https://example.org/paused")
	_, err := api.Update(ctx, actor, paused.ID, monitor.Changes{Enabled: new(false)})
	require.NoError(t, err)

	var wg sync.WaitGroup
	var claims [8]*job
	var errs [8]error
	start := make(chan struct{})
	for i := range claims {
		wg.Go(func() {
			<-start
			claims[i], errs[i] = s.claim(ctx)
		})
	}
	close(start)
	wg.Wait()
	var first *job
	for i, entry := range claims {
		require.NoError(t, errs[i])
		if entry != nil {
			require.Nil(t, first)
			first = entry
		}
	}
	require.NotNil(t, first)
	require.Equal(t, m.ID, first.ID)
	require.NoError(t, db.Exec("UPDATE monitors SET locked_until = UTC_TIMESTAMP(6) - INTERVAL 1 SECOND WHERE id = ?", m.ID).Error)
	second := claimOne(t, s)
	require.Equal(t, m.ID, second.ID)
	require.NoError(t, s.release(ctx, *first))
	saved, err := s.complete(ctx, *first, Result{Status: "up"})
	require.NoError(t, err)
	require.False(t, saved)
	current, err := api.Get(ctx, actor, m.ID)
	require.NoError(t, err)
	require.Equal(t, second.LockedUntil, current.LockedUntil)
	for _, edit := range []monitor.Changes{
		{Target: new("https://example.org/edited")},
		{Enabled: new(false)},
	} {
		_, err := api.Update(ctx, actor, m.ID, edit)
		require.NoError(t, err)
		saved, err := s.complete(ctx, second, Result{Status: "up"})
		require.NoError(t, err)
		require.False(t, saved)
		if edit.Target != nil {
			second = claimOne(t, s)
			require.Equal(t, *edit.Target, second.Target)
		}
	}
	entry, err := s.claim(ctx)
	require.NoError(t, err)
	require.Nil(t, entry)
	var count int64
	require.NoError(t, db.Model(&monitor.Check{}).Count(&count).Error)
	require.Zero(t, count)
}

func testTransitions(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	s := store{db: db, threshold: 2}
	m := newMonitor(t, db, "https://example.org")
	failure := Result{Status: "down", StatusCode: new(503), Error: new("unavailable"), Duration: 50 * time.Millisecond}
	success := Result{Status: "up", StatusCode: new(200), Duration: 25 * time.Millisecond}
	for i, tc := range []struct {
		result   Result
		status   string
		failures int
		open     int64
	}{
		{success, "up", 0, 0},
		{failure, "up", 1, 0},
		{failure, "down", 2, 1},
		{failure, "down", 3, 1},
		{success, "up", 0, 0},
	} {
		require.NoError(t, db.Exec("UPDATE monitors SET next_check_at = UTC_TIMESTAMP(6) WHERE id = ?", m.ID).Error)
		entry := claimOne(t, s)
		if i == 0 {
			actor := auth.Session{UserID: 1, Role: auth.RoleUser}
			_, err := monitor.NewService(db).Update(ctx, actor, m.ID, monitor.Changes{IsPublic: new(true)})
			require.NoError(t, err)
		}
		saved, err := s.complete(ctx, entry, tc.result)
		require.NoError(t, err)
		require.True(t, saved)
		var current monitor.Monitor
		require.NoError(t, db.Take(&current, m.ID).Error)
		require.Equal(t, tc.status, current.CurrentStatus)
		require.Equal(t, tc.failures, current.ConsecutiveFailures)
		require.Nil(t, current.LockedUntil)
		require.Equal(t, new(entry.ClaimedAt.Add(time.Minute)), current.NextCheckAt)
		var open int64
		require.NoError(t, db.Model(&incident.Incident{}).Where("resolved_at IS NULL").Count(&open).Error)
		require.Equal(t, tc.open, open)
		if i == 2 {
			var outage incident.Incident
			require.NoError(t, db.Where("monitor_id = ?", m.ID).Take(&outage).Error)
			actor := auth.Session{UserID: m.OwnerID, Role: auth.RoleUser}
			_, err := incident.NewService(db).Acknowledge(ctx, actor, outage.ID)
			require.NoError(t, err)
		}
	}
	var rows []monitor.Check
	require.NoError(t, db.Order("id").Find(&rows).Error)
	require.Len(t, rows, 5)
	require.Equal(t, failure.StatusCode, rows[2].StatusCode)
	require.Equal(t, int64(50), rows[2].ResponseTimeMS)
	require.Equal(t, failure.Error, rows[2].Error)
	var incidents []incident.Incident
	require.NoError(t, db.Find(&incidents).Error)
	require.Len(t, incidents, 1)
	require.Equal(t, rows[2].CheckedAt, incidents[0].StartedAt)
	require.Equal(t, &rows[4].CheckedAt, incidents[0].ResolvedAt)
	require.Equal(t, &m.OwnerID, incidents[0].AcknowledgedBy)
	require.Equal(t, *failure.Error, incidents[0].Cause)
	var events []event
	require.NoError(t, db.Order("id").Find(&events).Error)
	var kinds []string
	for _, e := range events {
		require.Equal(t, m.ID, e.MonitorID)
		require.Equal(t, m.OwnerID, e.OwnerID)
		require.True(t, e.IsPublic)
		kinds = append(kinds, e.Type)
		var data eventPayload
		require.NoError(t, json.Unmarshal([]byte(e.Payload), &data))
		require.Positive(t, data.CheckID)
		if e.Type == "incident_opened" || e.Type == "incident_resolved" {
			require.Equal(t, incidents[0].ID, data.IncidentID)
		}
	}
	require.Equal(t, []string{
		"check_completed", "monitor_up", "check_completed",
		"check_completed", "monitor_down", "incident_opened",
		"check_completed", "check_completed", "monitor_up", "incident_resolved",
	}, kinds)
}

func testRollback(t *testing.T, db *gorm.DB) {
	s := store{db: db, threshold: 1}
	m := newMonitor(t, db, "https://example.org")
	entry := claimOne(t, s)
	require.NoError(t, db.Exec("RENAME TABLE events TO unavailable_events").Error)
	defer func() { require.NoError(t, db.Exec("RENAME TABLE unavailable_events TO events").Error) }()
	saved, err := s.complete(t.Context(), entry, Result{Status: "down", Error: new("unavailable")})
	require.ErrorContains(t, err, "events")
	require.False(t, saved)
	var current monitor.Monitor
	require.NoError(t, db.Take(&current, m.ID).Error)
	require.Equal(t, "unknown", current.CurrentStatus)
	require.Equal(t, entry.LockedUntil, current.LockedUntil)
	for _, table := range []string{"checks", "incidents"} {
		var count int64
		require.NoError(t, db.Table(table).Count(&count).Error)
		require.Zero(t, count)
	}
}

func testWorkers(t *testing.T, db *gorm.DB) {
	started := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			started <- struct{}{}
			<-r.Context().Done()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	fast := newMonitor(t, db, server.URL)
	slow := newMonitor(t, db, server.URL+"/slow")
	s, err := New(db, Config{Workers: 2, PollInterval: 20 * time.Millisecond, FailureThreshold: 1,
		PrivateTargets: []string{server.Listener.Addr().String()}})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() { s.Run(ctx) })
	defer func() {
		cancel()
		wg.Wait()
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("slow probe did not start")
	}
	require.Eventually(t, func() bool {
		var entry monitor.Monitor
		return db.Take(&entry, fast.ID).Error == nil && entry.CurrentStatus == "up"
	}, 3*time.Second, 20*time.Millisecond)
	cancel()
	wg.Wait()
	var current monitor.Monitor
	require.NoError(t, db.Take(&current, slow.ID).Error)
	require.Nil(t, current.LockedUntil)
	require.Equal(t, "unknown", current.CurrentStatus)
	var rows []monitor.Check
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, fast.ID, rows[0].MonitorID)
	handler := s.Handler()
	for _, path := range []string{"/healthz", "/readyz", "/metrics"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, rec.Code)
		if path == "/metrics" {
			require.Contains(t, rec.Body.String(), `checks_total{status="up"} 1`)
			require.Contains(t, rec.Body.String(), "check_duration_seconds_count 1")
		}
	}
}
