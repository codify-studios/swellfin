package main

import (
	"context"
	"log"
	"os"

	atlas "ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql/schema"
	_ "github.com/lib/pq"

	"github.com/codify-studios/swellfin/internal/platform/database/ent/migrate"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: migrate <name>")
	}

	devURL := os.Getenv("SWELLFIN_MIGRATION_DEV_URL")
	if devURL == "" {
		log.Fatal("SWELLFIN_MIGRATION_DEV_URL is required")
	}

	dir, err := atlas.NewLocalDir("db/migrations")
	if err != nil {
		log.Fatal(err)
	}

	err = migrate.NamedDiff(
		context.Background(),
		devURL,
		os.Args[1],
		schema.WithDir(dir),
		schema.WithMigrationMode(schema.ModeReplay),
		schema.WithDialect(dialect.Postgres),
		schema.WithFormatter(atlas.DefaultFormatter),
	)
	if err != nil {
		log.Fatal(err)
	}
}
