package database

import (
	"context"
	"database/sql"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

type sharedTxDriver struct {
	dialect.Driver
}

func (d *sharedTxDriver) Tx(
	ctx context.Context,
) (dialect.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return dialect.NopTx(d), nil
}

func (d *sharedTxDriver) Close() error {
	return nil
}

// WithSharedTx executes Ent and native SQL operations within
// the same database transaction.
//
// The callback must propagate operation errors and must not
// commit, roll back or start nested transactions.
//
// Neither the client nor the transaction may be used outside
// the callback.
func (s *Store) WithSharedTx(
	ctx context.Context,
	fn func(*ent.Client, *sql.Tx) error,
) error {
	return s.WithSQLTx(
		ctx,
		func(tx *sql.Tx) error {
			driver := &sharedTxDriver{
				Driver: entsql.NewDriver(
					dialect.Postgres,
					entsql.Conn{
						ExecQuerier: tx,
					},
				),
			}

			client := ent.NewClient(
				ent.Driver(driver),
			)

			return fn(client, tx)
		},
	)
}
