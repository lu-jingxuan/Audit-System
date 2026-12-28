package storage

import (
	"context"
	"database/sql"

	"modernc.org/sqlite"
)

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
		if _, err := conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON", nil); err != nil {
			return err
		}
		_, err := conn.ExecContext(context.Background(), "PRAGMA busy_timeout = 5000", nil)
		return err
	})
}

// OpenSQLite opens the project's SQLite connection pool. One connection also
// keeps a development in-memory database consistent across calls.
func OpenSQLite(dataSource string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dataSource)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}
