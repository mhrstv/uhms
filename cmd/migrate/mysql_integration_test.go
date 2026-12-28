//go:build integration

package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
	"gorm.io/gorm"

	"github.com/mhrstv/uhms/internal/database"
	"github.com/mhrstv/uhms/migrations"
)

func TestUsersMigration(t *testing.T) {
	ctx := t.Context()
	cfg := database.Config{Name: "uhms", User: "tester", Password: "test_only"}
	container, err := mysql.Run(ctx, "mysql:8.4",
		mysql.WithDatabase(cfg.Name), mysql.WithUsername(cfg.User), mysql.WithPassword(cfg.Password))
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	cfg.Addr, err = container.PortEndpoint(ctx, "3306/tcp", "")
	require.NoError(t, err)
	t.Setenv("UHMS_DB_ADDR", cfg.Addr)
	t.Setenv("MYSQL_DATABASE", cfg.Name)
	t.Setenv("MYSQL_USER", cfg.User)
	t.Setenv("MYSQL_PASSWORD", cfg.Password)

	db, err := database.Open(cfg)
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })

	var zone string
	require.NoError(t, db.Raw("SELECT @@session.time_zone").Scan(&zone).Error)
	require.Equal(t, "+00:00", zone)

	require.False(t, db.Migrator().HasTable("users"))
	runner, err := migrations.New(cfg)
	require.NoError(t, err)
	stepErr := runner.Steps(1)
	sourceErr, dbErr := runner.Close()
	require.NoError(t, stepErr)
	require.NoError(t, sourceErr)
	require.NoError(t, dbErr)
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
