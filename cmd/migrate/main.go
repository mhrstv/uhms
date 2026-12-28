package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/caarlos0/env/v11"
	"github.com/golang-migrate/migrate/v4"

	"github.com/mhrstv/uhms/internal/database"
	"github.com/mhrstv/uhms/migrations"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(os.Args[1:]); err != nil {
		slog.Error("migration failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 || (args[0] != "up" && args[0] != "down") {
		return errors.New("usage: migrate up (apply all pending migrations) or migrate down (revert one migration)")
	}
	cfg, err := env.ParseAs[database.Config]()
	if err != nil {
		return err
	}
	runner, err := migrations.New(cfg)
	if err != nil {
		return fmt.Errorf("initialize migrations: %w", err)
	}

	if args[0] == "up" {
		err = runner.Up()
	} else {
		err = runner.Steps(-1)
	}
	if errors.Is(err, migrate.ErrNoChange) {
		slog.Info("no schema changes")
		err = nil
	} else if err == nil {
		slog.Info("migration complete", "direction", args[0])
	}
	sourceErr, dbErr := runner.Close()
	return errors.Join(err, sourceErr, dbErr)
}
