package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

func WithTx(
	ctx context.Context,
	client *ent.Client,
	fn func(*ent.Client) error,
) (err error) {
	tx, err := client.Tx(ctx)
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

	if err = fn(tx.Client()); err != nil {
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
