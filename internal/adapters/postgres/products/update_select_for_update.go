package productsrepo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

// Lock before inspecting the version and fields; the caller owns the transaction.
func (r *Repository) updateSelectForUpdate(ctx context.Context, tx *sqlx.Tx, id, expectedVersion int64, input product.Input) (productRow, error) {
	const op = "postgres.products.Repository.updateSelectForUpdate"

	start := time.Now()
	var row productRow
	err := tx.GetContext(ctx, &row, `
		SELECT id, name, price, version, updated_at
		FROM products WHERE id = $1 FOR UPDATE
	`, id)
	r.observeQuery("lock_product", start, err)

	if errors.Is(err, sql.ErrNoRows) {
		return productRow{}, fmt.Errorf("%s: %w", op, application.ErrNotFound)
	}
	if err != nil {
		return productRow{}, fmt.Errorf("%s: lock product: %w", op, err)
	}
	// Check the version before comparing fields: even an unchanged request
	// must not succeed against a stale version of the product.
	if row.Version != expectedVersion {
		return productRow{}, fmt.Errorf("%s: %w", op, application.ErrConflict)
	}

	if row.Name != input.Name || row.Price != input.Price {
		start = time.Now()
		err = tx.GetContext(ctx, &row, `
			UPDATE products
			SET name = $3, price = $4, version = version + 1, updated_at = now()
			WHERE id = $1 AND version = $2
			RETURNING id, name, price, version, updated_at
		`, id, expectedVersion, input.Name, input.Price)
		r.observeQuery("update_product", start, err)

		if err != nil {
			return productRow{}, fmt.Errorf("%s: update product: %w", op, err)
		}
	}
	return row, nil
}
