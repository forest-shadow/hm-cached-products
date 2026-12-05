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

// Match the expected version atomically when writing, without a preceding row lock.
// The caller owns the transaction and commits only after this method succeeds.
func (r *Repository) updateVersioned(ctx context.Context, tx *sqlx.Tx, id, expectedVersion int64, input product.Input) (productRow, error) {
	const op = "postgres.products.Repository.updateVersioned"

	start := time.Now()
	var row productRow
	// CASE preserves business metadata for unchanged inputs. PostgreSQL still
	// writes the matching row, unlike the read-only path in select_for_update.
	err := tx.GetContext(ctx, &row, `
		UPDATE products
		SET name = $3,
		    price = $4,
		    version = CASE WHEN (name, price) IS DISTINCT FROM ($3, $4)
		                   THEN version + 1 ELSE version END,
		    updated_at = CASE WHEN (name, price) IS DISTINCT FROM ($3, $4)
		                      THEN now() ELSE updated_at END
		WHERE id = $1 AND version = $2
		RETURNING id, name, price, version, updated_at
	`, id, expectedVersion, input.Name, input.Price)
	r.observeQuery("update_product", start, err)

	if err == nil {
		return row, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return productRow{}, fmt.Errorf("%s: update product: %w", op, err)
	}

	// An unmatched UPDATE can mean either a missing ID or a version conflict.
	// Resolve the API error in a fresh READ COMMITTED statement snapshot. Concurrent
	// deletion may therefore turn a failed version check into ErrNotFound.
	start = time.Now()
	var exists bool
	err = tx.GetContext(ctx, &exists, `SELECT EXISTS (SELECT 1 FROM products WHERE id = $1)`, id)
	r.observeQuery("check_product_exists", start, err)
	if err != nil {
		return productRow{}, fmt.Errorf("%s: check product existence: %w", op, err)
	}
	if !exists {
		return productRow{}, fmt.Errorf("%s: %w", op, application.ErrNotFound)
	}
	return productRow{}, fmt.Errorf("%s: %w", op, application.ErrConflict)
}
