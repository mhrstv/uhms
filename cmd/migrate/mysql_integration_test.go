//go:build integration

package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/mhrstv/uhms/internal/testmysql"
	"github.com/mhrstv/uhms/migrations"
)

func TestMigrations(t *testing.T) {
	cfg, db := testmysql.Start(t)
	t.Setenv("UHMS_DB_ADDR", cfg.Addr)
	t.Setenv("MYSQL_DATABASE", cfg.Name)
	t.Setenv("MYSQL_USER", cfg.User)
	t.Setenv("MYSQL_PASSWORD", cfg.Password)

	var zone string
	require.NoError(t, db.Raw("SELECT @@session.time_zone").Scan(&zone).Error)
	require.Equal(t, "+00:00", zone)

	require.False(t, db.Migrator().HasTable("users"))
	runner, err := migrations.New(cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		sourceErr, dbErr := runner.Close()
		require.NoError(t, sourceErr)
		require.NoError(t, dbErr)
	})
	require.NoError(t, runner.Steps(1))
	require.True(t, db.Migrator().HasTable("users"))
	require.False(t, db.Migrator().HasTable("revoked_tokens"))
	require.NoError(t, runner.Steps(1))
	require.True(t, db.Migrator().HasTable("revoked_tokens"))
	require.True(t, db.Migrator().HasIndex("revoked_tokens", "revoked_tokens_expires_at_idx"))
	require.NoError(t, runner.Steps(1))
	require.True(t, db.Migrator().HasColumn("users", "session_version"))
	require.NoError(t, runner.Steps(1))
	require.True(t, db.Migrator().HasTable("monitors"))
	require.True(t, db.Migrator().HasIndex("monitors", "monitors_due_idx"))
	require.True(t, db.Migrator().HasIndex("monitors", "monitors_owner_idx"))
	require.NoError(t, runner.Steps(1))
	require.True(t, db.Migrator().HasIndex("checks", "checks_monitor_time_idx"))
	require.True(t, db.Migrator().HasIndex("incidents", "incidents_monitor_resolved_idx"))
	require.True(t, db.Migrator().HasIndex("events", "events_created_idx"))
	require.NoError(t, runner.Steps(1))
	require.True(t, db.Migrator().HasIndex("alert_channels", "alert_channels_owner_idx"))
	require.NoError(t, run([]string{"down"}))
	require.False(t, db.Migrator().HasTable("alert_channels"))
	require.True(t, db.Migrator().HasTable("incidents"))
	require.NoError(t, run([]string{"down"}))
	for _, table := range []string{"checks", "incidents", "events"} {
		require.False(t, db.Migrator().HasTable(table))
	}
	require.True(t, db.Migrator().HasTable("monitors"))
	require.NoError(t, run([]string{"down"}))
	require.False(t, db.Migrator().HasTable("monitors"))
	require.True(t, db.Migrator().HasColumn("users", "session_version"))
	require.NoError(t, run([]string{"down"}))
	require.False(t, db.Migrator().HasColumn("users", "session_version"))
	require.True(t, db.Migrator().HasTable("revoked_tokens"))
	require.NoError(t, run([]string{"down"}))
	require.False(t, db.Migrator().HasTable("revoked_tokens"))
	require.True(t, db.Migrator().HasTable("users"))
	require.NoError(t, run([]string{"down"}))
	require.False(t, db.Migrator().HasTable("users"))

	require.NoError(t, run([]string{"up"}))
	const insert = "INSERT INTO users (email, password_hash, first_name, last_name) VALUES (?, ?, ?, ?)"
	require.NoError(t, db.Exec(insert, "ada@example.org", "test-hash", "Ada", "Lovelace").Error)

	require.NoError(t, run([]string{"up"}))
	var user struct {
		ID        int64
		Role      string
		CreatedAt time.Time
		UpdatedAt time.Time
	}
	require.NoError(t, db.Table("users").Where("email = ?", "ada@example.org").Take(&user).Error)
	require.Positive(t, user.ID)
	require.Equal(t, "user", user.Role)
	require.False(t, user.CreatedAt.IsZero())
	require.Equal(t, user.CreatedAt, user.UpdatedAt)
	require.Equal(t, time.UTC, user.CreatedAt.Location())
	require.ErrorIs(t, db.Exec(insert, "ADA@example.org", "other-hash", "Ada", "Lovelace").Error, gorm.ErrDuplicatedKey)
}
