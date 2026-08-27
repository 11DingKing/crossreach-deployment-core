package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/migrations"
)

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
  name TEXT PRIMARY KEY,
  checksum TEXT NOT NULL,
  applied_at INTEGER NOT NULL
)`); err != nil {
		return classifyDB("create migration ledger", err)
	}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		return fmt.Errorf("read embedded migrations: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	known := make(map[string]bool, len(names))
	for _, name := range names {
		known[name] = true
	}
	rows, err := s.db.QueryContext(ctx, `SELECT name, checksum FROM schema_migrations ORDER BY name`)
	if err != nil {
		return classifyDB("read migration ledger", err)
	}
	applied := map[string]string{}
	for rows.Next() {
		var name, checksum string
		if err := rows.Scan(&name, &checksum); err != nil {
			rows.Close()
			return classifyDB("scan migration ledger", err)
		}
		if !known[name] {
			rows.Close()
			return fmt.Errorf("database contains unknown migration %q", name)
		}
		applied[name] = checksum
	}
	if err := rows.Close(); err != nil {
		return classifyDB("close migration ledger", err)
	}
	for _, name := range names {
		content, err := migrations.Files.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		digest := sha256.Sum256(content)
		checksum := hex.EncodeToString(digest[:])
		if previous, ok := applied[name]; ok {
			if previous != checksum {
				return fmt.Errorf("migration %s checksum changed", name)
			}
			continue
		}
		if err := s.applyMigration(ctx, name, checksum, string(content)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, name, checksum, content string) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, content); err != nil {
			return classifyDB("apply migration "+name, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(name, checksum, applied_at) VALUES(?,?,?)`,
			name, checksum, unix(time.Now()),
		); err != nil {
			return classifyDB("record migration "+name, err)
		}
		return nil
	})
}
