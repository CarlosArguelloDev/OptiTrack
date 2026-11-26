package database

import (
	"database/sql"
	"fmt"

	"optitrack/db"

	_ "modernc.org/sqlite"
)

// Open abre una conexión SQLite en pure Go configurando WAL, busy_timeout y foreign_keys.
func Open(dbPath string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("abriendo sqlite (%s): %w", dbPath, err)
	}
	// SQLite soporta un escritor concurrente a la vez; limitar el pool evita SQLITE_BUSY.
	conn.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("ejecutando %s: %w", p, err)
		}
	}
	return conn, nil
}

// Migrate ejecuta el DDL embebido para garantizar que todas las tablas e índices existan.
func Migrate(conn *sql.DB) error {
	if _, err := conn.Exec(db.SchemaSQL); err != nil {
		return fmt.Errorf("aplicando migración schema.sql: %w", err)
	}
	return nil
}
