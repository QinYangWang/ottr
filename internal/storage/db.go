// Package storage opens the SQLite database and applies migrations.
package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync/atomic"

	"modernc.org/sqlite"

	"ottr/migrations"
)

func sqliteConnector(path string) (driver.Connector, error) {
	return sqlite.NewConnector(path + "?_pragma=journal_mode(wal)&_pragma=foreign_keys(on)")
}

func Open(path string) (*sql.DB, error) {
	target, err := sqliteConnector(path)
	if err != nil {
		return nil, err
	}
	return open(target)
}

// Database keeps a single pool that follows the live database when it moves.
type Database struct {
	*sql.DB
	connector *dbConnector
}

type dbConnector struct {
	target atomic.Pointer[dbTarget]
}

type dbTarget struct {
	path string
	driver.Connector
}

func (c *dbConnector) Connect(ctx context.Context) (driver.Conn, error) {
	return c.target.Load().Connect(ctx)
}

func (c *dbConnector) Driver() driver.Driver {
	return c.target.Load().Driver()
}

// OpenDatabase opens a database that can later be moved without replacing its pool.
func OpenDatabase(path string) (*Database, error) {
	target, err := sqliteConnector(path)
	if err != nil {
		return nil, err
	}
	c := &dbConnector{}
	c.target.Store(&dbTarget{path, target})
	db, err := open(c)
	if err != nil {
		return nil, err
	}
	return &Database{DB: db, connector: c}, nil
}

func open(c driver.Connector) (*sql.DB, error) {
	db := sql.OpenDB(c)
	// modernc sqlite allows many writers on one connection to interleave
	// poorly; one connection keeps it serialized.
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY)`); err != nil {
		return err
	}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		version := strings.TrimSuffix(name, ".sql")
		var exists int
		if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return err
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, version); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
