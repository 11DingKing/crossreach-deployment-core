package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
)

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, apperr.New(apperr.CodeInvalid, "database path is required")
	}
	dsn := path
	if !strings.HasPrefix(path, "file:") {
		dsn = "file:" + path
	}
	if strings.Contains(dsn, "?") {
		dsn += "&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	} else {
		dsn += "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeUnavailable, "open database", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	store := &Store{db: db}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, apperr.Wrap(apperr.CodeUnavailable, "connect database", err)
	}
	if err := store.Migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return apperr.Wrap(apperr.CodeUnavailable, "database is unavailable", err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		return apperr.Wrap(apperr.CodeUnavailable, "database migrations are unavailable", err)
	}
	if count == 0 {
		return apperr.New(apperr.CodeUnavailable, "database is not migrated")
	}
	return nil
}

func (s *Store) DB() *sql.DB { return s.db }

func inTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	if err := ctx.Err(); err != nil {
		return contextError(err)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return classifyDB("begin transaction", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return classifyDB("commit transaction", err)
	}
	committed = true
	return nil
}

func contextError(err error) error {
	if errors.Is(err, context.Canceled) {
		return apperr.Wrap(apperr.CodeCanceled, "request canceled", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return apperr.Wrap(apperr.CodeDeadline, "request deadline exceeded", err)
	}
	return err
}

func classifyDB(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return contextError(err)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.Wrap(apperr.CodeNotFound, "record not found", err)
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "unique constraint") || strings.Contains(lower, "constraint failed") {
		return apperr.Wrap(apperr.CodeConflict, "conflicting persistent record", err)
	}
	if strings.Contains(lower, "database is locked") || strings.Contains(lower, "busy") {
		return apperr.Wrap(apperr.CodeUnavailable, "database is busy", err)
	}
	return apperr.Wrap(apperr.CodeInternal, fmt.Sprintf("%s failed", operation), err)
}

func unix(t time.Time) int64         { return t.UTC().UnixMilli() }
func fromUnix(value int64) time.Time { return time.UnixMilli(value).UTC() }

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
