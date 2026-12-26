package database

import (
	"database/sql"
	"time"

	"github.com/go-sql-driver/mysql"
)

type Config struct {
	Addr     string `env:"UHMS_DB_ADDR,notEmpty" envDefault:"127.0.0.1:3307"`
	User     string `env:"MYSQL_USER,required,notEmpty"`
	Password string `env:"MYSQL_PASSWORD,required,notEmpty"`
	Name     string `env:"MYSQL_DATABASE,required,notEmpty"`
}

// Open builds the pool without requiring MySQL to be up. Readiness checks
// connectivity so a temporary database outage does not break liveness.
func Open(settings Config) (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User = settings.User
	cfg.Passwd = settings.Password
	cfg.DBName = settings.Name
	cfg.Net = "tcp"
	cfg.Addr = settings.Addr
	cfg.ParseTime = true
	cfg.Timeout = 3 * time.Second

	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(10)
	db.SetConnMaxLifetime(3 * time.Minute)
	return db, nil
}
