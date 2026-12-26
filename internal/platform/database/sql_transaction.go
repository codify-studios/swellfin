// WithSQLTx executes fn within a SQL transaction.
// The callback must not commit or roll back the transaction itself.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (s *Store) WithSQLTx(
	ctx context.Context,
	fn func(*sql.Tx) error,
) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf(
			"begin transaction: %w",
			err,
		)
	}

	committed := false

	defer func() {
		if committed {
			return
		}

		rollbackErr := tx.Rollback()

		if rollbackErr != nil &&
			!errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(
				err,
				fmt.Errorf(
					"rollback transaction: %w",
					rollbackErr,
				),
			)
		}
	}()

	if err = fn(tx); err != nil {
		return err
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf(
			"commit transaction: %w",
			err,
		)
	}

	committed = true

	return nil
}
