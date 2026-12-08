package sqlite

import (
	"context"
	"database/sql"
	"strings"

	"github.com/savorum/savorum/internal/access"
)

type rowScanner interface {
	Scan(...any) error
}

type rowQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type dbQueryer interface {
	rowQueryer
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *core) inAuthorizedTx(ctx context.Context, required access.Role, operation string, fn func(*sql.Tx) error) error {
	if err := s.authorizeScope(ctx, required); err != nil {
		return err
	}

	return s.inTx(ctx, operation, func(tx *sql.Tx) error {
		if err := s.authorizeScopeWith(ctx, tx, required); err != nil {
			return err
		}

		return fn(tx)
	})
}

func (s *core) inTx(ctx context.Context, operation string, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return operationError("begin "+operation, err)
	}
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}

	return operationError("commit "+operation, tx.Commit())
}

func inTxResult[T any](ctx context.Context, store *core, operation string, write func(*sql.Tx) (T, error)) (T, error) {
	var value T

	err := store.inTx(ctx, operation, func(tx *sql.Tx) error {
		result, err := write(tx)
		value = result

		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}

	return value, nil
}

func sqlPlaceholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func scanColumn[T any](row rowScanner) (T, error) {
	var value T

	err := row.Scan(&value)

	return value, operationError("scan column", err)
}

func appendBindings[T ~string](args []any, values []T) []any {
	for _, value := range values {
		args = append(args, string(value))
	}

	return args
}

func scanRows[T any](rows *sql.Rows, description string, scan func(rowScanner) (T, error)) ([]T, error) {
	items, err := collectRows(rows, []T(nil), "iterate "+description, scan)
	if err != nil {
		return nil, err
	}

	return items, nil
}

func collectRows[T any](rows *sql.Rows, items []T, iterationOp string, scan func(rowScanner) (T, error)) ([]T, error) {
	err := visitRows(rows, iterationOp, func(row rowScanner) error {
		item, err := scan(row)
		if err != nil {
			items = nil
			return err
		}

		items = append(items, item)

		return nil
	})

	return items, err
}

func visitQuery(ctx context.Context, db dbQueryer, description string, visit func(rowScanner) error, query string, args ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return operationError("query "+description, err)
	}

	return visitRows(rows, "iterate "+description, func(row rowScanner) error {
		return operationError("read "+description, visit(row))
	})
}

func visitRows(rows *sql.Rows, iterationOp string, visit func(rowScanner) error) error {
	defer rows.Close()

	for rows.Next() {
		if err := visit(rows); err != nil {
			return err
		}
	}

	if err := rows.Err(); err != nil {
		return operationError(iterationOp, err)
	}

	return operationError(iterationOp, rows.Close())
}

func queryList[T any](ctx context.Context, db dbQueryer, description, query string, scan func(rowScanner) (T, error), args ...any) ([]T, error) {
	items, err := queryPartialList(ctx, db, description, query, scan, args...)
	if err != nil {
		return nil, err
	}

	return items, nil
}

// queryPartialList retains scanned items on iteration or close failure.
func queryPartialList[T any](ctx context.Context, db dbQueryer, description, query string, scan func(rowScanner) (T, error), args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, operationError("query "+description, err)
	}

	return collectRows(rows, []T{}, "iterate "+description, func(row rowScanner) (T, error) {
		item, err := scan(row)
		return item, operationError("read "+description, err)
	})
}
