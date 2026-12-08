package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"

	sqliteDriver "modernc.org/sqlite"
)

const maxDefaultReaders = 8

// DefaultReaders is the read-only pool size when no explicit size is set.
func DefaultReaders() int { return min(max(2, runtime.GOMAXPROCS(0)), maxDefaultReaders) }

// WithReaders sets how many read-only connections serve reads alongside the
// single writer. Zero selects DefaultReaders.
func WithReaders(count int) OpenOption {
	return func(options *openOptions) { options.readers = count }
}

// readerDSN opens the database read-only. Reader connections bypass the
// capacity fence; the process SQLite heap limit still bounds their memory.
func readerDSN(base string) string {
	values := url.Values{}
	values.Set("mode", "ro")

	for _, pragma := range []string{"busy_timeout(2000)", "query_only(1)"} {
		values.Add("_pragma", pragma)
	}

	if index := strings.IndexByte(base, '?'); index >= 0 {
		base = base[:index]
	}

	return base + "?" + values.Encode()
}

// openReaders opens the read-only pool on base, the driver that holds
// Savorum's SQL functions.
func openReaders(ctx context.Context, base driver.Driver, dsn string, count int) (*sql.DB, error) {
	if count < 0 {
		return nil, fmt.Errorf("SQLite reader count must be nonnegative: %d", count)
	}

	if count == 0 {
		count = DefaultReaders()
	}

	readers := sql.OpenDB(&readerConnector{dsn: readerDSN(dsn), base: base})
	readers.SetMaxOpenConns(count)
	readers.SetMaxIdleConns(count)

	if err := readers.PingContext(ctx); err != nil {
		_ = readers.Close()
		return nil, fmt.Errorf("open SQLite readers: %w", err)
	}

	return readers, nil
}

func translateMemoryError(err error) error {
	if err == nil {
		return nil
	}

	var coded interface{ Code() int }
	if errors.As(err, &coded) && coded.Code()&255 == 7 {
		return fmt.Errorf("%w: %w", ErrMemoryCapacity, err)
	}

	return err
}

type readerConnector struct {
	dsn  string
	base driver.Driver
}

func (c *readerConnector) Driver() driver.Driver { return c.base }

func (c *readerConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.base.Open(c.dsn)
	if err != nil {
		return nil, translateMemoryError(err)
	}

	return &readerConn{Conn: conn}, nil
}

type readerConn struct{ driver.Conn }

func (c *readerConn) NewBackup(destination string) (*sqliteDriver.Backup, error) {
	backuper, ok := c.Conn.(onlineBackuper)
	if !ok {
		return nil, errors.New("SQLite driver does not support online backup")
	}

	backup, err := backuper.NewBackup(destination)
	if err != nil {
		return nil, translateMemoryError(err)
	}

	return backup, nil
}

func (c *readerConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if beginner, ok := c.Conn.(driver.ConnBeginTx); ok {
		tx, err := beginner.BeginTx(ctx, opts)
		return tx, translateMemoryError(err)
	}

	tx, err := c.Conn.Begin() //nolint:staticcheck // Fallback for drivers without ConnBeginTx.

	return tx, translateMemoryError(err)
}

func (c *readerConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	execer, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}

	result, err := execer.ExecContext(ctx, q, args)

	return result, translateMemoryError(err)
}

func (c *readerConn) Prepare(q string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), q)
}

func (c *readerConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	var (
		stmt driver.Stmt
		err  error
	)

	if prep, ok := c.Conn.(driver.ConnPrepareContext); ok {
		stmt, err = prep.PrepareContext(ctx, q)
	} else {
		stmt, err = c.Conn.Prepare(q)
	}

	if err != nil {
		return nil, translateMemoryError(err)
	}

	return &readerStmt{Stmt: stmt}, nil
}

func (c *readerConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	queryer, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}

	rows, err := queryer.QueryContext(ctx, q, args)
	if err != nil {
		return nil, translateMemoryError(err)
	}

	return &readerRows{Rows: rows}, nil
}

type readerStmt struct{ driver.Stmt }

func (s *readerStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	queryer, ok := s.Stmt.(driver.StmtQueryContext)
	if !ok {
		return nil, driver.ErrSkip
	}

	rows, err := queryer.QueryContext(ctx, args)
	if err != nil {
		return nil, translateMemoryError(err)
	}

	return &readerRows{Rows: rows}, nil
}

type readerRows struct{ driver.Rows }

func (r *readerRows) Next(dest []driver.Value) error {
	return translateMemoryError(r.Rows.Next(dest))
}
