// Package store is the data-access layer: every SQL statement of the backend lives here.
//
// All statements are parameterised (prevents SQL injection); no query is built from user input
// by string concatenation. Every query is bounded by the pool's statement timeout.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Errors callers can test for with errors.Is.
var (
	ErrNotFound = errors.New("record not found")
	ErrConflict = errors.New("record conflicts with an existing one")
)

// pgUniqueViolation is the SQLSTATE PostgreSQL reports for a unique-constraint violation.
const pgUniqueViolation = "23505"

// dbtx is satisfied by both the pool and a transaction, so queries run in either.
type dbtx interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store gives access to the database. Create it with New.
type Store struct {
	pool *pgxpool.Pool
}

// New returns a Store backed by pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Queries returns the queries bound to the pool (each statement runs on its own).
func (s *Store) Queries() *Queries {
	return &Queries{db: s.pool}
}

// InTx runs fn inside one transaction. It commits when fn returns nil and rolls back otherwise,
// so a multi-step change is either applied completely or not at all.
func (s *Store) InTx(ctx context.Context, fn func(q *Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	// Rollback after a successful commit is a no-op; on any error path it releases the locks.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if err := fn(&Queries{db: tx}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// Queries holds the SQL statements. Obtain it from Store.Queries or inside Store.InTx.
type Queries struct {
	db dbtx
}

// translateError maps driver errors to the package's sentinel errors.
func translateError(err error, operation string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		return ErrConflict
	}
	return fmt.Errorf("%s: %w", operation, err)
}
