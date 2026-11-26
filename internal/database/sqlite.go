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

// Migrate ejecuta el DDL embebido para garantizar que todas las tablas e índices existan,
// y aplica migraciones incrementales sobre bases de datos existentes.
func Migrate(conn *sql.DB) error {
	if _, err := conn.Exec(db.SchemaSQL); err != nil {
		return fmt.Errorf("aplicando migración schema.sql: %w", err)
	}
	hasExpertise, err := columnExists(conn, "operadores", "porcentaje_expertise")
	if err != nil {
		return fmt.Errorf("verificando columna porcentaje_expertise: %w", err)
	}
	if !hasExpertise {
		const alter = `ALTER TABLE operadores ADD COLUMN porcentaje_expertise INTEGER NOT NULL DEFAULT 100 CHECK (porcentaje_expertise >= 1 AND porcentaje_expertise <= 100);`
		if _, err := conn.Exec(alter); err != nil {
			return fmt.Errorf("agregando columna porcentaje_expertise: %w", err)
		}
	}
	return nil
}

func columnExists(conn *sql.DB, tableName, columnName string) (bool, error) {
	rows, err := conn.Query(fmt.Sprintf("PRAGMA table_info(%s);", tableName))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == columnName {
			return true, nil
		}
	}
	return false, rows.Err()
}
