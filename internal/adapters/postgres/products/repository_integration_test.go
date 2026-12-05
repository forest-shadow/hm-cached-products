//go:build integration

package productsrepo

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	pgcontainer "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/forest-shadow/hm-cached-products/internal/adapters/postgres"
	"github.com/forest-shadow/hm-cached-products/internal/application"
	"github.com/forest-shadow/hm-cached-products/internal/config"
	"github.com/forest-shadow/hm-cached-products/internal/product"
)

func TestRepositoryIntegration(t *testing.T) {
	db := newIntegrationDB(t)

	// Exercise the same contract against both algorithms in one disposable database.
	for _, strategy := range []config.ProductUpdateStrategy{
		config.ProductUpdateSelectForUpdate, config.ProductUpdateVersioned,
	} {
		t.Run(string(strategy), func(t *testing.T) {
			repository := New(db, 5*time.Second, strategy, nil)
			// Subtests share a disposable database and run sequentially. A transaction
			// around each test would not isolate Repository.Update/Delete's own transactions.
			for _, tc := range []struct {
				name string
				run  func(*testing.T, *sqlx.DB, *Repository)
			}{
				{"create get and delete", testRepositoryCRUD},
				{"missing products", testRepositoryMissing},
				{"update metadata and conflicts", testRepositoryUpdate},
				{"failed update rolls back", testRepositoryUpdateRollback},
				{"concurrent updates", testRepositoryConcurrentUpdates},
				{"statistics boundaries and UTC days", testRepositoryStats},
				{"table lock respects deadline", testRepositoryLockTimeout},
				{"pool exhaustion respects deadline", testRepositoryPoolTimeout},
				{"canceled caller context", testRepositoryCanceledContext},
				{"caller deadline precedes repository deadline", testRepositoryCallerDeadline},
			} {
				t.Run(tc.name, func(t *testing.T) {
					// Remove migration seeds as well as data from the preceding test.
					mustExec(t, db, `TRUNCATE products, product_views RESTART IDENTITY`)
					tc.run(t, db, repository)
				})
			}
		})
	}
}

func newIntegrationDB(t *testing.T) *sqlx.DB {
	t.Helper()
	startupCtx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	// Keep this image aligned with the postgres service in compose.yaml.
	container, err := pgcontainer.Run(startupCtx,
		"postgres:19.0-bookworm@sha256:f8b826440669ad283328d2ac8326682539eddd91867904ad5abf4ec19269d241",
		pgcontainer.WithDatabase("products_test"),
		pgcontainer.WithUsername("postgres"),
		pgcontainer.WithPassword("postgres"),
		pgcontainer.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start PostgreSQL container: %v", err)
	}
	testcontainers.CleanupContainer(t, container)

	dsn, err := container.ConnectionString(startupCtx, "sslmode=disable", "connect_timeout=5", "timezone=Pacific/Honolulu")
	if err != nil {
		t.Fatalf("get PostgreSQL DSN: %v", err)
	}
	cfg := config.PostgresConfig{
		DSN:  dsn,
		Pool: config.PoolConfig{MaxOpenConns: 4, MaxIdleConns: 4},
	}
	db, err := postgres.Open(startupCtx, cfg)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	// Check that Open applied the configured limit using the existing test database.
	if got := db.Stats().MaxOpenConnections; got != cfg.Pool.MaxOpenConns {
		t.Fatalf("pool MaxOpenConnections = %d, want %d", got, cfg.Pool.MaxOpenConns)
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db.DB, os.DirFS("../../../../migrations"))
	if err != nil {
		t.Fatalf("create migration provider: %v", err)
	}
	if _, err := provider.Up(startupCtx); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return db
}

func testRepositoryCRUD(t *testing.T, db *sqlx.DB, repository *Repository) {
	for _, price := range []int64{0, 9_223_372_036_854_775_807} {
		created := createFixture(t, repository, product.Input{Name: "Tea", Price: price})
		if created.ID <= 0 {
			t.Fatalf("Create().ID = %d, want > 0", created.ID)
		}
		if created.Version != 1 {
			t.Fatalf("Create().Version = %d, want 1", created.Version)
		}
		if created.UpdatedAt.IsZero() {
			t.Fatal("Create().UpdatedAt is zero, want a timestamp")
		}
		if created.Name != "Tea" {
			t.Fatalf("Create().Name = %q, want %q", created.Name, "Tea")
		}
		if created.Price != price {
			t.Fatalf("Create().Price = %d, want %d", created.Price, price)
		}
		assertProductEqual(t, mustGetProduct(t, repository, created.ID), created)
		// Add two views to verify that deleting the product also deletes its views via ON DELETE CASCADE.
		mustExec(t, db, `INSERT INTO product_views (product_id) VALUES ($1), ($1)`, created.ID)

		if err := repository.Delete(t.Context(), created.ID); err != nil {
			t.Fatalf("Delete() error: %v", err)
		}
		if _, err := repository.Get(t.Context(), created.ID); !errors.Is(err, application.ErrNotFound) {
			t.Fatalf("Get(deleted) error = %v, want ErrNotFound", err)
		}
		// Deleting an already deleted product must return ErrNotFound.
		if err := repository.Delete(t.Context(), created.ID); !errors.Is(err, application.ErrNotFound) {
			t.Fatalf("Delete(deleted) error = %v, want ErrNotFound", err)
		}
		var views int
		if err := db.GetContext(t.Context(), &views, `SELECT count(*) FROM product_views WHERE product_id = $1`, created.ID); err != nil {
			t.Fatal(err)
		}
		if views != 0 {
			t.Fatalf("views after deletion = %d, want 0", views)
		}
	}
}

func testRepositoryMissing(t *testing.T, _ *sqlx.DB, repository *Repository) {
	ctx := t.Context()
	if _, err := repository.Get(ctx, 999); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("Get(missing) error = %v, want ErrNotFound", err)
	}
	if _, err := repository.Update(ctx, 999, 1, product.Input{Name: "Missing", Price: 1}); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("Update(missing) error = %v, want ErrNotFound", err)
	}
	if err := repository.Delete(ctx, 999); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("Delete(missing) error = %v, want ErrNotFound", err)
	}
	if _, err := repository.Stats(ctx, 999, "all", nil); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("Stats(missing) error = %v, want ErrNotFound", err)
	}
}

func testRepositoryUpdate(t *testing.T, db *sqlx.DB, repository *Repository) {
	for _, tc := range []struct {
		name    string
		input   product.Input
		changed bool
	}{
		{"same fields", product.Input{Name: "Tea", Price: 100}, false},
		{"name changes", product.Input{Name: "Coffee", Price: 100}, true},
		{"price changes", product.Input{Name: "Tea", Price: 200}, true},
		{"both fields change", product.Input{Name: "Coffee", Price: 200}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			created := createFixture(t, repository, product.Input{Name: "Tea", Price: 100})
			// Fix the old timestamp so checking UpdatedAt does not require sleeps.
			mustExec(t, db, `UPDATE products SET updated_at = '2000-01-01T00:00:00Z' WHERE id = $1`, created.ID)
			mustExec(t, db, `INSERT INTO product_views (product_id, viewed_at) VALUES ($1, '2000-01-02T00:00:00Z')`, created.ID)
			before := mustGetProduct(t, repository, created.ID)
			updated, err := repository.Update(t.Context(), before.ID, before.Version, tc.input)
			if err != nil {
				t.Fatalf("Update() error = %v, want nil", err)
			}
			if updated.ID != before.ID {
				t.Fatalf("Update().ID = %d, want %d", updated.ID, before.ID)
			}
			if updated.Name != tc.input.Name {
				t.Fatalf("Update().Name = %q, want %q", updated.Name, tc.input.Name)
			}
			if updated.Price != tc.input.Price {
				t.Fatalf("Update().Price = %d, want %d", updated.Price, tc.input.Price)
			}
			wantViewsSinceUpdate := int64(1)
			if tc.changed {
				if updated.Version != before.Version+1 {
					t.Fatalf("Update().Version = %d, want %d", updated.Version, before.Version+1)
				}
				if !updated.UpdatedAt.After(before.UpdatedAt) {
					t.Fatalf("Update().UpdatedAt = %v, want after %v", updated.UpdatedAt, before.UpdatedAt)
				}
				wantViewsSinceUpdate = 0
			} else {
				if updated.Version != before.Version {
					t.Fatalf("Update().Version = %d, want %d (unchanged)", updated.Version, before.Version)
				}
				if !updated.UpdatedAt.Equal(before.UpdatedAt) {
					t.Fatalf("Update().UpdatedAt = %v, want %v (unchanged)", updated.UpdatedAt, before.UpdatedAt)
				}
			}
			assertProductEqual(t, mustGetProduct(t, repository, before.ID), updated)
			stats, err := repository.Stats(t.Context(), before.ID, "all", nil)
			if err != nil {
				t.Fatalf("Stats() error = %v, want nil", err)
			}
			if stats.ViewCount != 1 {
				t.Fatalf("Stats().ViewCount = %d, want 1", stats.ViewCount)
			}
			if stats.ViewsSinceUpdate != wantViewsSinceUpdate {
				t.Fatalf("Stats().ViewsSinceUpdate = %d, want %d", stats.ViewsSinceUpdate, wantViewsSinceUpdate)
			}

			// A stale version must fail even when the submitted fields match storage.
			if tc.changed {
				for _, input := range []product.Input{tc.input, {Name: "Stale", Price: 300}} {
					if _, err := repository.Update(t.Context(), before.ID, before.Version, input); !errors.Is(err, application.ErrConflict) {
						t.Fatalf("Update(stale) error = %v, want ErrConflict", err)
					}
					assertProductEqual(t, mustGetProduct(t, repository, before.ID), updated)
				}
			}
		})
	}
}

func testRepositoryUpdateRollback(t *testing.T, _ *sqlx.DB, repository *Repository) {
	before := createFixture(t, repository, product.Input{Name: "Tea", Price: 100})
	_, err := repository.Update(t.Context(), before.ID, before.Version, product.Input{Name: "Rejected", Price: -1})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("Update(negative price) error = %v, want CHECK constraint violation", err)
	}
	assertProductEqual(t, mustGetProduct(t, repository, before.ID), before)
	// A subsequent write must succeed with the original version after rollback.
	updated, err := repository.Update(t.Context(), before.ID, before.Version, product.Input{Name: "Accepted", Price: 200})
	if err != nil {
		t.Fatalf("Update(after rollback) error: %v", err)
	}
	if updated.Version != before.Version+1 || updated.Name != "Accepted" || updated.Price != 200 {
		t.Fatalf("Update(after rollback) = %+v, want one committed change", updated)
	}
	assertProductEqual(t, mustGetProduct(t, repository, before.ID), updated)
}

func testRepositoryConcurrentUpdates(t *testing.T, _ *sqlx.DB, repository *Repository) {
	before := createFixture(t, repository, product.Input{Name: "Initial", Price: 100})
	start := make(chan struct{})
	type result struct {
		product product.Product
		err     error
	}
	results := make(chan result, 2)
	ctx := t.Context()
	for _, input := range []product.Input{{Name: "First", Price: 200}, {Name: "Second", Price: 300}} {
		go func() {
			<-start
			updated, err := repository.Update(ctx, before.ID, before.Version, input)
			results <- result{updated, err}
		}()
	}
	close(start)
	var successes, conflicts int
	var winner product.Product
	for range 2 {
		got := <-results
		switch {
		case got.err == nil:
			successes++
			winner = got.product
		case errors.Is(got.err, application.ErrConflict):
			conflicts++
		default:
			t.Errorf("concurrent Update() error: %v", got.err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent results: %d successes, %d conflicts; want one of each", successes, conflicts)
	}
	if winner.Version != before.Version+1 {
		t.Fatalf("winner version = %d, want %d", winner.Version, before.Version+1)
	}
	if !((winner.Name == "First" && winner.Price == 200) || (winner.Name == "Second" && winner.Price == 300)) {
		t.Fatalf("winner fields do not match either write: %+v", winner)
	}
	assertProductEqual(t, mustGetProduct(t, repository, before.ID), winner)
}

func testRepositoryStats(t *testing.T, db *sqlx.DB, repository *Repository) {
	created := createFixture(t, repository, product.Input{Name: "Stats", Price: 100})
	// An existing product without views has zero counts and nil first/last view times.
	assertRepositoryStats(t, repository, created.ID, nil, product.Stats{ProductID: created.ID})

	// Use UTC midnight to test both the inclusive cutoff and calendar-day boundaries.
	// The DB session uses Pacific/Honolulu, so day counts must explicitly use UTC.
	cutoff := time.Date(2020, 3, 2, 0, 0, 0, 0, time.UTC)
	updatedAt := cutoff.Add(30 * time.Minute)
	views := []time.Time{
		cutoff.Add(-time.Microsecond),    // Previous UTC day; excluded when cutoff is applied.
		cutoff,                           // Exactly at cutoff; must be included.
		updatedAt.Add(-time.Microsecond), // Before the update; not counted in ViewsSinceUpdate.
		updatedAt,                        // Exactly at the update; counts in ViewsSinceUpdate.
		updatedAt.Add(time.Minute),       // After the update, on the same UTC day.
		cutoff.Add(24 * time.Hour),       // Next UTC day; the last view.
	}
	// Fix the update time independently of the current clock.
	mustExec(t, db, `UPDATE products SET updated_at = $2 WHERE id = $1`, created.ID, updatedAt)
	for _, viewedAt := range views {
		mustExec(t, db, `INSERT INTO product_views (product_id, viewed_at) VALUES ($1, $2)`, created.ID, viewedAt)
	}
	// Another product's views must not contribute to these aggregates.
	other := createFixture(t, repository, product.Input{Name: "Other", Price: 1})
	mustExec(t, db, `INSERT INTO product_views (product_id, viewed_at) VALUES ($1, $2)`, other.ID, cutoff)

	// With no cutoff, all six views span three UTC days; three are at/after the update.
	want := product.Stats{
		ProductID: created.ID, ViewCount: 6, UniqueViewDays: 3, ViewsSinceUpdate: 3,
		FirstViewedAt: &views[0], LastViewedAt: &views[5],
	}
	assertRepositoryStats(t, repository, created.ID, nil, want)

	// Exclude only the previous-day view; the view exactly at cutoff remains.
	// The last view and the count since update stay unchanged.
	want.ViewCount, want.UniqueViewDays, want.FirstViewedAt = 5, 2, &views[1]
	assertRepositoryStats(t, repository, created.ID, &cutoff, want)

	// A cutoff after the update leaves only the next-day view, which is both first and last.
	// ViewsSinceUpdate must also exclude views outside the selected window.
	laterCutoff := cutoff.Add(45 * time.Minute)
	want.ViewCount, want.UniqueViewDays, want.ViewsSinceUpdate = 1, 1, 1
	want.FirstViewedAt = &views[5]
	assertRepositoryStats(t, repository, created.ID, &laterCutoff, want)

	// A cutoff after the last view yields zero counts and nil times for the existing product.
	emptyCutoff := views[5].Add(time.Microsecond)
	assertRepositoryStats(t, repository, created.ID, &emptyCutoff, product.Stats{ProductID: created.ID})
}

func testRepositoryLockTimeout(t *testing.T, db *sqlx.DB, repository *Repository) {
	created := createFixture(t, repository, product.Input{Name: "Lock", Price: 1})
	mustExec(t, db, `INSERT INTO product_views (product_id) VALUES ($1)`, created.ID)
	// Keep a separate transaction open to hold the table lock during the deadline checks.
	tx, err := db.BeginTxx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// ACCESS EXCLUSIVE blocks even SELECT queries from other connections until the transaction ends.
	if _, err := tx.ExecContext(t.Context(), `LOCK TABLE products IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	// Get and Stats must return DeadlineExceeded while the lock is still held.
	// The helper uses a 200 ms operation timeout and a 2 s test deadline to prevent hanging.
	assertReadDeadlines(t, db, created.ID)
	// Writes must also time out, including Update and Delete inside their transactions.
	assertWriteDeadlines(t, db, created, repository.updateStrategy)

	// Release the lock, then check that data is unchanged and new reads and writes succeed.
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertWritesRecover(t, db, repository, created)
}

// testRepositoryPoolTimeout verifies that operation timeouts include waiting for a
// connection from an exhausted pool, and that operations recover once connections are released.
func testRepositoryPoolTimeout(t *testing.T, db *sqlx.DB, repository *Repository) {
	// Prepare the product before occupying all connections needed to access it.
	created := createFixture(t, repository, product.Input{Name: "Pool", Price: 1})
	mustExec(t, db, `INSERT INTO product_views (product_id) VALUES ($1)`, created.ID)
	// Limit the pool to two open connections so it can be fully occupied below.
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)
	// Restore the shared pool settings after the subtest, including on failure.
	t.Cleanup(func() {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(4)
	})
	// Reserve both connections without returning them; queries must now wait for one.
	var held []*sql.Conn
	for range 2 {
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		// Release every acquired connection even if a later check fails.
		t.Cleanup(func() { _ = conn.Close() })
		held = append(held, conn)
	}
	// Confirm that the pool is exhausted before checking the read deadlines.
	poolBefore := db.Stats()
	if poolBefore.InUse != 2 || poolBefore.Idle != 0 {
		t.Fatalf("pool = %+v, want two occupied connections", poolBefore)
	}
	// Get and Stats must time out while acquiring a connection, before any SQL runs.
	assertReadDeadlines(t, db, created.ID)
	// Writes must also respect the deadline when they cannot acquire a connection.
	assertWriteDeadlines(t, db, created, repository.updateStrategy)
	// All five operations must register a pool wait; cumulative wait time must also increase.
	poolAfter := db.Stats()
	waitCountIncrease := poolAfter.WaitCount - poolBefore.WaitCount
	waitDurationIncrease := poolAfter.WaitDuration - poolBefore.WaitDuration
	if waitCountIncrease < 5 || waitDurationIncrease <= 0 {
		t.Fatalf("pool wait metrics: count increased by %d, duration increased by %s; want at least five waits and positive duration", waitCountIncrease, waitDurationIncrease)
	}
	// Return the reserved connections to the pool before checking recovery.
	for _, conn := range held {
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// Failed writes must leave data intact, and new reads and writes must succeed.
	assertWritesRecover(t, db, repository, created)
}

// testRepositoryCanceledContext verifies that all methods preserve caller cancellation.
func testRepositoryCanceledContext(t *testing.T, db *sqlx.DB, repository *Repository) {
	before := createFixture(t, repository, product.Input{Name: "Canceled", Price: 100})
	mustExec(t, db, `INSERT INTO product_views (product_id) VALUES ($1)`, before.ID)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, operation := range repositoryOperations(repository, before, t.Name()+"/interrupted") {
		assertRepositoryOperationError(t, ctx, operation, context.Canceled)
	}
	assertWritesRecover(t, db, repository, before)
}

// testRepositoryCallerDeadline verifies that an earlier caller deadline wins over
// the repository's five-second timeout, including for operations inside transactions.
func testRepositoryCallerDeadline(t *testing.T, db *sqlx.DB, repository *Repository) {
	before := createFixture(t, repository, product.Input{Name: "Caller deadline", Price: 100})
	mustExec(t, db, `INSERT INTO product_views (product_id) VALUES ($1)`, before.ID)
	tx, err := db.BeginTxx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Keep every SQL operation waiting until its caller's deadline expires.
	if _, err := tx.ExecContext(t.Context(), `LOCK TABLE products IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	for _, operation := range repositoryOperations(repository, before, t.Name()+"/interrupted") {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		// The independent two-second test limit is shorter than the repository timeout.
		assertRepositoryOperationError(t, ctx, operation, context.DeadlineExceeded)
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("%s() caller context error = %v, want deadline exceeded", operation.name, ctx.Err())
		}
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertWritesRecover(t, db, repository, before)
}

type repositoryOperation struct {
	name string
	run  func(context.Context) error
}

func repositoryWriteOperations(repository *Repository, before product.Product, createName string) []repositoryOperation {
	return []repositoryOperation{
		{"Create", func(ctx context.Context) error {
			_, err := repository.Create(ctx, product.Input{Name: createName, Price: 200})
			return err
		}},
		{"Update", func(ctx context.Context) error {
			_, err := repository.Update(ctx, before.ID, before.Version, product.Input{Name: "Updated", Price: 200})
			return err
		}},
		{"Delete", func(ctx context.Context) error {
			return repository.Delete(ctx, before.ID)
		}},
	}
}

func repositoryOperations(repository *Repository, before product.Product, createName string) []repositoryOperation {
	reads := []repositoryOperation{
		{"Get", func(ctx context.Context) error {
			_, err := repository.Get(ctx, before.ID)
			return err
		}},
		{"Stats", func(ctx context.Context) error {
			_, err := repository.Stats(ctx, before.ID, "all", nil)
			return err
		}},
	}
	return append(reads, repositoryWriteOperations(repository, before, createName)...)
}

// assertRepositoryOperationError bounds the test even if the operation loses its context.
// The independent timer must keep running when the supplied context is already canceled.
func assertRepositoryOperationError(t *testing.T, ctx context.Context, operation repositoryOperation, wantErr error) time.Duration {
	t.Helper()
	const maxWait = 2 * time.Second
	started := time.Now()
	result := make(chan error, 1)
	go func() { result <- operation.run(ctx) }()
	timer := time.NewTimer(maxWait)
	defer timer.Stop()
	select {
	case err := <-result:
		elapsed := time.Since(started)
		if elapsed >= maxWait {
			t.Fatalf("%s() took %s, want less than the %s test deadline", operation.name, elapsed, maxWait)
		}
		if !errors.Is(err, wantErr) {
			t.Fatalf("%s() error = %v, want %v", operation.name, err, wantErr)
		}
		return elapsed
	case <-timer.C:
		t.Fatalf("%s() did not return before the %s test deadline", operation.name, maxWait)
		return 0
	}
}

// assertWriteDeadlines runs while the caller holds a table lock or all pool connections.
func assertWriteDeadlines(t *testing.T, db *sqlx.DB, before product.Product, strategy config.ProductUpdateStrategy) {
	t.Helper()
	const operationTimeout = 200 * time.Millisecond
	repository := New(db, operationTimeout, strategy, nil)
	for _, operation := range repositoryWriteOperations(repository, before, t.Name()+"/interrupted") {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		elapsed := assertRepositoryOperationError(t, ctx, operation, context.DeadlineExceeded)
		// An error caused by the outer test context would hide a missing repository timeout.
		if ctx.Err() != nil {
			t.Fatalf("%s() caller context error = %v, want nil before the test deadline", operation.name, ctx.Err())
		}
		if elapsed < operationTimeout {
			t.Fatalf("%s() took %s, want at least the %s operation timeout", operation.name, elapsed, operationTimeout)
		}
	}
}

// assertWritesRecover checks that interrupted writes changed neither the product
// nor its views, inserted no product, and left subsequent writes able to commit.
func assertWritesRecover(t *testing.T, db *sqlx.DB, repository *Repository, before product.Product) {
	t.Helper()
	assertProductEqual(t, mustGetProduct(t, repository, before.ID), before)
	var inserted int
	if err := db.GetContext(t.Context(), &inserted, `SELECT count(*) FROM products WHERE name = $1`, t.Name()+"/interrupted"); err != nil {
		t.Fatalf("count interrupted inserts: %v", err)
	}
	if inserted != 0 {
		t.Fatalf("products inserted by interrupted Create() = %d, want 0", inserted)
	}
	var views int
	if err := db.GetContext(t.Context(), &views, `SELECT count(*) FROM product_views WHERE product_id = $1`, before.ID); err != nil {
		t.Fatalf("count views after interrupted Delete(): %v", err)
	}
	if views != 1 {
		t.Fatalf("views after interrupted Delete() = %d, want 1", views)
	}

	// The original version must still allow a write, with no leaked transaction locks.
	updated, err := repository.Update(t.Context(), before.ID, before.Version, product.Input{Name: "Recovered", Price: 300})
	if err != nil {
		t.Fatalf("Update(after interruption) error = %v, want nil", err)
	}
	if updated.Version != before.Version+1 {
		t.Fatalf("Update(after interruption).Version = %d, want %d", updated.Version, before.Version+1)
	}
	if updated.Name != "Recovered" {
		t.Fatalf("Update(after interruption).Name = %q, want %q", updated.Name, "Recovered")
	}
	if updated.Price != 300 {
		t.Fatalf("Update(after interruption).Price = %d, want 300", updated.Price)
	}
	assertProductEqual(t, mustGetProduct(t, repository, before.ID), updated)
	if err := repository.Delete(t.Context(), before.ID); err != nil {
		t.Fatalf("Delete(after interruption) error = %v, want nil", err)
	}
	if _, err := repository.Get(t.Context(), before.ID); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("Get(after recovery delete) error = %v, want ErrNotFound", err)
	}
	created := createFixture(t, repository, product.Input{Name: "Created after interruption", Price: 1})
	assertProductEqual(t, mustGetProduct(t, repository, created.ID), created)
}

// assertReadDeadlines checks Get and Stats while the caller keeps reads blocked
// by a table lock or an exhausted pool. Each read must hit its operation timeout.
func assertReadDeadlines(t *testing.T, db *sqlx.DB, id int64) {
	t.Helper()
	const (
		// The repository must apply this timeout to each read, including any waiting.
		operationTimeout = 200 * time.Millisecond
		// Allow scheduling delays while keeping a broken deadline test bounded.
		maxWait = 2 * time.Second
	)
	repository := New(db, operationTimeout, config.ProductUpdateSelectForUpdate, nil)
	for _, tc := range []struct {
		name string
		read func(context.Context) error
	}{
		{"Get", func(ctx context.Context) error {
			_, err := repository.Get(ctx, id)
			return err
		}},
		{"Stats", func(ctx context.Context) error {
			_, err := repository.Stats(ctx, id, "all", nil)
			return err
		}},
	} {
		// Give each read a fresh outer deadline, longer than the repository timeout.
		// It bounds the test if the repository stops creating its own deadline.
		ctx, cancel := context.WithTimeout(t.Context(), maxWait)
		defer cancel()
		started := time.Now()
		// Buffer the result so a late return cannot block after the test fails.
		result := make(chan error, 1)
		// Run the read separately so the test can stop waiting even if it ignores ctx.
		go func() { result <- tc.read(ctx) }()
		select {
		case err := <-result:
			elapsed := time.Since(started)
			// DeadlineExceeded from the outer test context must not count as success.
			if ctx.Err() != nil || elapsed >= maxWait {
				t.Fatalf("%s() took %s: repository deadline must fire before the %s test deadline", tc.name, elapsed, maxWait)
			}
			// The timeout must remain recognizable through any error wrapping.
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s() error = %v, want context deadline exceeded", tc.name, err)
			}
			// A blocked read must not report a deadline before its timeout has elapsed.
			if elapsed < operationTimeout {
				t.Errorf("%s() took %s, want at least the %s operation timeout", tc.name, elapsed, operationTimeout)
			}
		case <-ctx.Done():
			// The read missed its deadline; fail without waiting for it to return.
			t.Fatalf("%s() did not return before the %s test deadline: %v", tc.name, maxWait, ctx.Err())
		}
	}
}

func createFixture(t *testing.T, repository *Repository, input product.Input) product.Product {
	t.Helper()
	p, err := repository.Create(t.Context(), input)
	if err != nil {
		t.Fatalf("create fixture: %v", err)
	}
	return p
}

func mustGetProduct(t *testing.T, repository *Repository, id int64) product.Product {
	t.Helper()
	p, err := repository.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("get product: %v", err)
	}
	return p
}

func mustExec(t *testing.T, db *sqlx.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("execute SQL: %v", err)
	}
}

func assertProductEqual(t *testing.T, got, want product.Product) {
	t.Helper()
	if got.ID != want.ID || got.Name != want.Name || got.Price != want.Price || got.Version != want.Version || !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Fatalf("product = %+v, want %+v", got, want)
	}
}

func assertRepositoryStats(t *testing.T, repository *Repository, id int64, cutoff *time.Time, want product.Stats) {
	t.Helper()
	got, err := repository.Stats(t.Context(), id, "all", cutoff)
	if err != nil {
		t.Fatalf("Stats(cutoff=%v) error = %v, want nil", cutoff, err)
	}
	equalTime := func(a, b *time.Time) bool {
		return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
	}
	if got.ProductID != want.ProductID {
		t.Fatalf("Stats(cutoff=%v).ProductID = %d, want %d", cutoff, got.ProductID, want.ProductID)
	}
	if got.ViewCount != want.ViewCount {
		t.Fatalf("Stats(cutoff=%v).ViewCount = %d, want %d", cutoff, got.ViewCount, want.ViewCount)
	}
	if got.UniqueViewDays != want.UniqueViewDays {
		t.Fatalf("Stats(cutoff=%v).UniqueViewDays = %d, want %d", cutoff, got.UniqueViewDays, want.UniqueViewDays)
	}
	if got.ViewsSinceUpdate != want.ViewsSinceUpdate {
		t.Fatalf("Stats(cutoff=%v).ViewsSinceUpdate = %d, want %d", cutoff, got.ViewsSinceUpdate, want.ViewsSinceUpdate)
	}
	if !equalTime(got.FirstViewedAt, want.FirstViewedAt) {
		t.Fatalf("Stats(cutoff=%v).FirstViewedAt = %v, want %v", cutoff, got.FirstViewedAt, want.FirstViewedAt)
	}
	if !equalTime(got.LastViewedAt, want.LastViewedAt) {
		t.Fatalf("Stats(cutoff=%v).LastViewedAt = %v, want %v", cutoff, got.LastViewedAt, want.LastViewedAt)
	}
}
