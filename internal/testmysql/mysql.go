//go:build integration

package testmysql

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
	"gorm.io/gorm"

	"github.com/mhrstv/uhms/internal/database"
)

func Start(t *testing.T) (database.Config, *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	cfg := database.Config{Name: "uhms", User: "tester", Password: "test_only"}
	container, err := mysql.Run(ctx, "mysql:8.4",
		mysql.WithDatabase(cfg.Name), mysql.WithUsername(cfg.User), mysql.WithPassword(cfg.Password))
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	cfg.Addr, err = container.PortEndpoint(ctx, "3306/tcp", "")
	require.NoError(t, err)
	db, err := database.Open(cfg)
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	return cfg, db
}
