package migrations

import (
	"database/sql"
	"embed"
	"errors"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/mhrstv/uhms/internal/database"
)

//go:embed *.up.sql *.down.sql
var files embed.FS

func New(settings database.Config) (*migrate.Migrate, error) {
	source, err := iofs.New(files, ".")
	if err != nil {
		return nil, err
	}
	cfg := settings.DriverConfig()
	cfg.MultiStatements = true
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	pool := sql.OpenDB(connector)
	driver, err := migratemysql.WithInstance(pool, &migratemysql.Config{DatabaseName: settings.Name})
	if err != nil {
		return nil, errors.Join(err, pool.Close())
	}
	runner, err := migrate.NewWithInstance("iofs", source, "mysql", driver)
	if err != nil {
		return nil, errors.Join(err, driver.Close())
	}
	return runner, nil
}
