package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"

	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
)

const schemaName = "public"

func newMigrator(
	db *sql.DB,
	schema string,
) (*rivermigrate.Migrator[*sql.Tx], error) {
	driver := riverdatabasesql.New(db)

	migrator, err := rivermigrate.New(
		driver,
		&rivermigrate.Config{
			Schema: schema,
			Logger: slog.Default(),
		},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"initialize river migrator: %w",
			err,
		)
	}

	return migrator, nil
}

// MigrateUp applies all pending River database migrations.
func MigrateUp(
	ctx context.Context,
	db *sql.DB,
) (int, error) {
	return migrateUp(ctx, db, schemaName)
}

func migrateUp(
	ctx context.Context,
	db *sql.DB,
	schema string,
) (int, error) {
	migrator, err := newMigrator(db, schema)
	if err != nil {
		return 0, err
	}

	result, err := migrator.Migrate(
		ctx,
		rivermigrate.DirectionUp,
		nil,
	)
	if err != nil {
		return 0, fmt.Errorf(
			"apply river migrations: %w",
			err,
		)
	}

	for _, version := range result.Versions {
		slog.InfoContext(
			ctx,
			"river migration applied",
			"version", version.Version,
			"name", version.Name,
			"duration_ms", version.Duration.Milliseconds(),
		)
	}

	return len(result.Versions), nil
}

// CheckMigrations verifies that required River migrations
// have been applied without modifying the database.
func CheckMigrations(
	ctx context.Context,
	db *sql.DB,
) error {
	return checkMigrations(ctx, db, schemaName)
}

func checkMigrations(
	ctx context.Context,
	db *sql.DB,
	schema string,
) error {
	migrator, err := newMigrator(db, schema)
	if err != nil {
		return err
	}

	result, err := migrator.Validate(ctx, nil)
	if err != nil {
		return fmt.Errorf(
			"validate river migrations: %w",
			err,
		)
	}

	if !result.OK {
		return fmt.Errorf(
			"river migrations are not current: %s",
			strings.Join(result.Messages, "; "),
		)
	}

	return nil
}
