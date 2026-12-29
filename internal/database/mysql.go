package database

import (
	"database/sql"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Config struct {
	Addr     string `env:"UHMS_DB_ADDR,notEmpty" envDefault:"127.0.0.1:3307"`
	User     string `env:"MYSQL_USER,required,notEmpty"`
	Password string `env:"MYSQL_PASSWORD,required,notEmpty"`
	Name     string `env:"MYSQL_DATABASE,required,notEmpty"`
}

func (settings Config) DriverConfig() *mysql.Config {
	cfg := mysql.NewConfig()
	cfg.User = settings.User
	cfg.Passwd = settings.Password
	cfg.DBName = settings.Name
	cfg.Net = "tcp"
	cfg.Addr = settings.Addr
	cfg.ParseTime = true
	cfg.Timeout = 3 * time.Second
	cfg.Params = map[string]string{"time_zone": "'+00:00'"}
	return cfg
}

func Open(settings Config) (*gorm.DB, error) {
	connector, err := mysql.NewConnector(settings.DriverConfig())
	if err != nil {
		return nil, err
	}
	pool := sql.OpenDB(connector)
	pool.SetMaxOpenConns(10)
	pool.SetConnMaxLifetime(3 * time.Minute)

	db, err := gorm.Open(gormmysql.New(gormmysql.Config{
		Conn:                      pool,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		DisableAutomaticPing: true,
		TranslateError:       true,
		NowFunc:              func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
		Logger:               logger.Discard,
	})
	if err != nil {
		return nil, errors.Join(err, pool.Close())
	}
	return db, nil
}
