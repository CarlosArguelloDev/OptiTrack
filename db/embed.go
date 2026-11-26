package db

import _ "embed"

// SchemaSQL contiene el DDL completo de SQLite embebido en el binario.
//
//go:embed schema.sql
var SchemaSQL string
