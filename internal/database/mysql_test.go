package database_test

import (
	"testing"

	"github.com/caarlos0/env/v11"

	"github.com/mhrstv/uhms/internal/database"
)

func TestDatabaseConfig(t *testing.T) {
	values := map[string]string{
		"MYSQL_DATABASE": "uhms",
		"MYSQL_USER":     "tester",
		"MYSQL_PASSWORD": "test",
	}
	opts := env.Options{Environment: values}
	cfg, err := env.ParseAsWithOptions[database.Config](opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "127.0.0.1:3307" {
		t.Fatalf("unexpected default database address %q", cfg.Addr)
	}
	orm, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db, err := orm.DB()
	if err != nil {
		t.Fatal(err)
	}
	if db.Stats().OpenConnections != 0 {
		t.Error("pool connected before the first probe")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	for key, value := range values {
		delete(values, key)
		if _, err := env.ParseAsWithOptions[database.Config](opts); err == nil {
			t.Errorf("missing %s was accepted", key)
		}
		values[key] = value
	}
}
