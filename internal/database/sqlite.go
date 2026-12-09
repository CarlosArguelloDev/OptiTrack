package database

import (
	"database/sql"
	"fmt"
	"strings"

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

	opCols := []struct {
		name string
		ddl  string
	}{
		{"porcentaje_expertise", "INTEGER NOT NULL DEFAULT 100"},
		{"gender", "TEXT NOT NULL DEFAULT ''"},
		{"fecha_ingreso", "TEXT NOT NULL DEFAULT ''"},
		{"seniority_group", "TEXT NOT NULL DEFAULT ''"},
		{"prod_group", "TEXT NOT NULL DEFAULT ''"},
		{"shift", "TEXT NOT NULL DEFAULT ''"},
		{"position", "TEXT NOT NULL DEFAULT ''"},
		{"cc", "TEXT NOT NULL DEFAULT ''"},
		{"cost_center", "TEXT NOT NULL DEFAULT ''"},
		{"full_cost_center", "TEXT NOT NULL DEFAULT ''"},
	}
	for _, c := range opCols {
		ok, err := columnExists(conn, "operadores", c.name)
		if err != nil {
			return fmt.Errorf("verificando columna %s en operadores: %w", c.name, err)
		}
		if !ok {
			if _, err := conn.Exec(fmt.Sprintf("ALTER TABLE operadores ADD COLUMN %s %s;", c.name, c.ddl)); err != nil {
				return fmt.Errorf("agregando columna %s: %w", c.name, err)
			}
		}
	}

	// Normalizar valores previos de expertise a la escala discreta 40, 60, 80, 100.
	_, _ = conn.Exec(`
		UPDATE operadores SET porcentaje_expertise = CASE
			WHEN porcentaje_expertise <= 50 THEN 40
			WHEN porcentaje_expertise <= 70 THEN 60
			WHEN porcentaje_expertise <= 90 THEN 80
			ELSE 100
		END
		WHERE porcentaje_expertise NOT IN (40, 60, 80, 100);`)

	hasAsist, err := columnExists(conn, "asignaciones_turno", "asistencia")
	if err != nil {
		return fmt.Errorf("verificando columna asistencia: %w", err)
	}
	if !hasAsist {
		if _, err := conn.Exec(`ALTER TABLE asignaciones_turno ADD COLUMN asistencia TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("agregando columna asistencia: %w", err)
		}
	}
	hasTipoFalta, err := columnExists(conn, "asignaciones_turno", "tipo_falta")
	if err != nil {
		return fmt.Errorf("verificando columna tipo_falta: %w", err)
	}
	if !hasTipoFalta {
		if _, err := conn.Exec(`ALTER TABLE asignaciones_turno ADD COLUMN tipo_falta TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("agregando columna tipo_falta: %w", err)
		}
	}
	// Convertir 'permiso' previo a falta con tipo_falta='Permiso' si existiera
	_, _ = conn.Exec(`UPDATE asignaciones_turno SET asistencia = 'falta', tipo_falta = 'Permiso con goce' WHERE asistencia = 'permiso';`)

	hasMinTrab, err := columnExists(conn, "asignaciones_turno", "minutos_trabajados")
	if err != nil {
		return fmt.Errorf("verificando columna minutos_trabajados: %w", err)
	}
	if !hasMinTrab {
		if _, err := conn.Exec(`ALTER TABLE asignaciones_turno ADD COLUMN minutos_trabajados INTEGER NOT NULL DEFAULT 480;`); err != nil {
			return fmt.Errorf("agregando columna minutos_trabajados: %w", err)
		}
	}

	npCols := []struct {
		name string
		ddl  string
	}{
		{"material", "TEXT NOT NULL DEFAULT ''"},
		{"descripcion", "TEXT NOT NULL DEFAULT ''"},
		{"work_ctr", "TEXT NOT NULL DEFAULT ''"},
		{"min_por_pz", "REAL NOT NULL DEFAULT 0"},
		{"kg_por_pz", "REAL NOT NULL DEFAULT 0"},
	}
	for _, c := range npCols {
		ok, err := columnExists(conn, "numeros_parte", c.name)
		if err != nil {
			return fmt.Errorf("verificando columna %s en numeros_parte: %w", c.name, err)
		}
		if !ok {
			if _, err := conn.Exec(fmt.Sprintf("ALTER TABLE numeros_parte ADD COLUMN %s %s;", c.name, c.ddl)); err != nil {
				return fmt.Errorf("agregando columna %s: %w", c.name, err)
			}
		}
	}

	// Hacer nullable maquina_id y numero_parte_id en asignaciones_turno si aún tienen NOT NULL.
	maqNN, err := columnNotNull(conn, "asignaciones_turno", "maquina_id")
	if err != nil {
		return fmt.Errorf("verificando notnull maquina_id: %w", err)
	}
	partNN, err := columnNotNull(conn, "asignaciones_turno", "numero_parte_id")
	if err != nil {
		return fmt.Errorf("verificando notnull numero_parte_id: %w", err)
	}
	if maqNN || partNN {
		if err := migrateAsignacionesNullable(conn); err != nil {
			return fmt.Errorf("migrando asignaciones_turno a nullable: %w", err)
		}
	}

	// Hacer operador_id nullable (ON DELETE SET NULL) y agregar snapshot del operador
	// para conservar el historial de pase de lista y máquinas aunque se elimine el operador.
	opNN, err := columnNotNull(conn, "asignaciones_turno", "operador_id")
	if err != nil {
		return fmt.Errorf("verificando notnull operador_id: %w", err)
	}
	hasOpSnap, err := columnExists(conn, "asignaciones_turno", "operador_numero")
	if err != nil {
		return fmt.Errorf("verificando columna operador_numero en asignaciones_turno: %w", err)
	}
	if opNN || !hasOpSnap {
		if err := migrateAsignacionesPreserveHistory(conn); err != nil {
			return fmt.Errorf("migrando asignaciones_turno con snapshot de operador: %w", err)
		}
	}

	const authAndParosDDL = `
CREATE TABLE IF NOT EXISTS usuarios (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	nombre TEXT NOT NULL,
	rol TEXT NOT NULL CHECK (rol IN ('mantenimiento', 'lider', 'jefe_produccion', 'admin')),
	password_hash TEXT NOT NULL,
	activo INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS sesiones (
	token TEXT PRIMARY KEY,
	usuario_id INTEGER NOT NULL,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL DEFAULT (datetime('now')),
	FOREIGN KEY (usuario_id) REFERENCES usuarios(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS paros_maquina (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fecha TEXT NOT NULL,
	turno TEXT NOT NULL CHECK (turno IN ('1er', '2do', '3er')),
	maquina_id INTEGER NOT NULL,
	asignacion_id INTEGER,
	operador_nombre TEXT NOT NULL DEFAULT '',
	operador_num_empleado TEXT NOT NULL DEFAULT '',
	estado TEXT NOT NULL DEFAULT 'reportado' CHECK (estado IN ('reportado', 'en_atencion', 'resuelto', 'no_resuelto')),
	categoria_paro TEXT NOT NULL DEFAULT '',
	porcentaje_funcionamiento INTEGER NOT NULL DEFAULT 0 CHECK (porcentaje_funcionamiento IN (0, 25, 50, 75, 100)),
	hora_inicio TEXT NOT NULL,
	hora_atencion TEXT NOT NULL DEFAULT '',
	atendido_por TEXT NOT NULL DEFAULT '',
	atendido_por_rol TEXT NOT NULL DEFAULT '',
	remediacion TEXT NOT NULL DEFAULT '',
	hora_fin TEXT NOT NULL DEFAULT '',
	minutos INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT (datetime('now')),
	FOREIGN KEY (maquina_id) REFERENCES maquinas(id) ON DELETE CASCADE,
	FOREIGN KEY (asignacion_id) REFERENCES asignaciones_turno(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_paros_maquina_fecha_turno ON paros_maquina(fecha, turno);
CREATE INDEX IF NOT EXISTS idx_paros_maquina_maq_estado ON paros_maquina(maquina_id, estado);`

	if _, err := conn.Exec(authAndParosDDL); err != nil {
		return fmt.Errorf("aplicando migración usuarios/sesiones/paros_maquina: %w", err)
	}

	if err := ensureUsuariosRolesAndParosPct(conn); err != nil {
		return err
	}

	const confirmacionesDDL = `
CREATE TABLE IF NOT EXISTS confirmaciones_sap (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	conf_no TEXT NOT NULL DEFAULT '',
	counter INTEGER NOT NULL DEFAULT 1,
	fecha TEXT NOT NULL,
	turno TEXT NOT NULL CHECK (turno IN ('1er', '2do', '3er')),
	hora_local TEXT NOT NULL,
	bloque_horario TEXT NOT NULL,
	proceso TEXT NOT NULL CHECK (proceso IN ('Confection', 'Vulcanized')),
	work_ctr TEXT NOT NULL DEFAULT '',
	material TEXT NOT NULL DEFAULT '',
	descripcion TEXT NOT NULL DEFAULT '',
	operador_numero TEXT NOT NULL,
	pz_ok INTEGER NOT NULL DEFAULT 0,
	pz_scrap INTEGER NOT NULL DEFAULT 0,
	brands REAL NOT NULL DEFAULT 1,
	minutos_estandar REAL NOT NULL DEFAULT 0,
	kg REAL NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_confirmaciones_sap_fecha_turno ON confirmaciones_sap(fecha, turno);
CREATE INDEX IF NOT EXISTS idx_confirmaciones_sap_op ON confirmaciones_sap(fecha, turno, operador_numero);`
	if _, err := conn.Exec(confirmacionesDDL); err != nil {
		return fmt.Errorf("aplicando migración confirmaciones_sap: %w", err)
	}
	return nil
}

func ensureUsuariosRolesAndParosPct(conn *sql.DB) error {
	var usersDDL string
	if err := conn.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='usuarios';`).Scan(&usersDDL); err == nil {
		if !strings.Contains(usersDDL, "'admin'") {
			const script = `
PRAGMA foreign_keys = OFF;
BEGIN TRANSACTION;
CREATE TABLE usuarios_new (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	nombre TEXT NOT NULL,
	rol TEXT NOT NULL CHECK (rol IN ('mantenimiento', 'lider', 'jefe_produccion', 'admin')),
	password_hash TEXT NOT NULL,
	activo INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
INSERT INTO usuarios_new (id, username, nombre, rol, password_hash, activo, created_at)
SELECT id, username, nombre, rol, password_hash, activo, created_at FROM usuarios;
DROP TABLE usuarios;
ALTER TABLE usuarios_new RENAME TO usuarios;
COMMIT;
PRAGMA foreign_keys = ON;`
			if _, err := conn.Exec(script); err != nil {
				return fmt.Errorf("migrando CHECK de usuarios: %w", err)
			}
		}
	}

	var parosDDL string
	if err := conn.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='paros_maquina';`).Scan(&parosDDL); err == nil {
		if !strings.Contains(parosDDL, "(0, 25") || !strings.Contains(parosDDL, "'no_resuelto'") {
			const script = `
PRAGMA foreign_keys = OFF;
BEGIN TRANSACTION;
CREATE TABLE paros_maquina_new (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fecha TEXT NOT NULL,
	turno TEXT NOT NULL CHECK (turno IN ('1er', '2do', '3er')),
	maquina_id INTEGER NOT NULL,
	asignacion_id INTEGER,
	operador_nombre TEXT NOT NULL DEFAULT '',
	operador_num_empleado TEXT NOT NULL DEFAULT '',
	estado TEXT NOT NULL DEFAULT 'reportado' CHECK (estado IN ('reportado', 'en_atencion', 'resuelto', 'no_resuelto')),
	categoria_paro TEXT NOT NULL DEFAULT '',
	porcentaje_funcionamiento INTEGER NOT NULL DEFAULT 0 CHECK (porcentaje_funcionamiento IN (0, 25, 50, 75, 100)),
	hora_inicio TEXT NOT NULL,
	hora_atencion TEXT NOT NULL DEFAULT '',
	atendido_por TEXT NOT NULL DEFAULT '',
	atendido_por_rol TEXT NOT NULL DEFAULT '',
	remediacion TEXT NOT NULL DEFAULT '',
	hora_fin TEXT NOT NULL DEFAULT '',
	minutos INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT (datetime('now')),
	FOREIGN KEY (maquina_id) REFERENCES maquinas(id) ON DELETE CASCADE,
	FOREIGN KEY (asignacion_id) REFERENCES asignaciones_turno(id) ON DELETE SET NULL
);
INSERT INTO paros_maquina_new (id, fecha, turno, maquina_id, asignacion_id, operador_nombre, operador_num_empleado, estado, categoria_paro, porcentaje_funcionamiento, hora_inicio, hora_atencion, atendido_por, atendido_por_rol, remediacion, hora_fin, minutos, created_at)
SELECT id, fecha, turno, maquina_id, asignacion_id, operador_nombre, operador_num_empleado, estado, categoria_paro, porcentaje_funcionamiento, hora_inicio, hora_atencion, atendido_por, atendido_por_rol, remediacion, hora_fin, minutos, created_at FROM paros_maquina;
DROP TABLE paros_maquina;
ALTER TABLE paros_maquina_new RENAME TO paros_maquina;
CREATE INDEX IF NOT EXISTS idx_paros_maquina_fecha_turno ON paros_maquina(fecha, turno);
CREATE INDEX IF NOT EXISTS idx_paros_maquina_maq_estado ON paros_maquina(maquina_id, estado);
COMMIT;
PRAGMA foreign_keys = ON;`
			if _, err := conn.Exec(script); err != nil {
				return fmt.Errorf("migrando CHECK de paros_maquina: %w", err)
			}
		}
	}
	return nil
}

func columnNotNull(conn *sql.DB, tableName, columnName string) (bool, error) {
	rows, err := conn.Query(fmt.Sprintf("PRAGMA table_info(%s);", tableName))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == columnName {
			return notnull == 1, nil
		}
	}
	return false, rows.Err()
}

func migrateAsignacionesNullable(conn *sql.DB) error {
	const script = `
PRAGMA foreign_keys = OFF;
BEGIN TRANSACTION;
CREATE TABLE asignaciones_turno_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    fecha TEXT NOT NULL,
    turno TEXT NOT NULL CHECK (turno IN ('1er', '2do', '3er')),
    supervisor TEXT NOT NULL DEFAULT '',
    asistencia TEXT NOT NULL DEFAULT '' CHECK (asistencia IN ('', 'presente', 'falta')),
    tipo_falta TEXT NOT NULL DEFAULT '',
    operador_id INTEGER NOT NULL,
    maquina_id INTEGER,
    numero_parte_id INTEGER,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    FOREIGN KEY (operador_id) REFERENCES operadores(id) ON DELETE RESTRICT,
    FOREIGN KEY (maquina_id) REFERENCES maquinas(id) ON DELETE RESTRICT,
    FOREIGN KEY (numero_parte_id) REFERENCES numeros_parte(id) ON DELETE RESTRICT,
    UNIQUE (fecha, turno, maquina_id, operador_id)
);
INSERT INTO asignaciones_turno_new (id, fecha, turno, supervisor, asistencia, tipo_falta, operador_id, maquina_id, numero_parte_id, created_at)
SELECT id, fecha, turno, supervisor, asistencia, tipo_falta, operador_id, maquina_id, numero_parte_id, created_at FROM asignaciones_turno;
DROP TABLE asignaciones_turno;
ALTER TABLE asignaciones_turno_new RENAME TO asignaciones_turno;
CREATE INDEX IF NOT EXISTS idx_asignaciones_fecha_turno ON asignaciones_turno (fecha, turno);
CREATE INDEX IF NOT EXISTS idx_asignaciones_maquina ON asignaciones_turno (maquina_id);
COMMIT;
PRAGMA foreign_keys = ON;`
	_, err := conn.Exec(script)
	return err
}

func migrateAsignacionesPreserveHistory(conn *sql.DB) error {
	const script = `
PRAGMA foreign_keys = OFF;
BEGIN TRANSACTION;
CREATE TABLE asignaciones_turno_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    fecha TEXT NOT NULL,
    turno TEXT NOT NULL CHECK (turno IN ('1er', '2do', '3er')),
    supervisor TEXT NOT NULL DEFAULT '',
    asistencia TEXT NOT NULL DEFAULT '' CHECK (asistencia IN ('', 'presente', 'falta')),
    tipo_falta TEXT NOT NULL DEFAULT '',
    operador_id INTEGER,
    operador_numero TEXT NOT NULL DEFAULT '',
    operador_nombre TEXT NOT NULL DEFAULT '',
    operador_expertise INTEGER NOT NULL DEFAULT 100,
    operador_prod_group TEXT NOT NULL DEFAULT '',
    operador_shift TEXT NOT NULL DEFAULT '',
    operador_cost_center TEXT NOT NULL DEFAULT '',
    operador_seniority TEXT NOT NULL DEFAULT '',
    maquina_id INTEGER,
    numero_parte_id INTEGER,
    minutos_trabajados INTEGER NOT NULL DEFAULT 540,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    FOREIGN KEY (operador_id) REFERENCES operadores(id) ON DELETE SET NULL,
    FOREIGN KEY (maquina_id) REFERENCES maquinas(id) ON DELETE RESTRICT,
    FOREIGN KEY (numero_parte_id) REFERENCES numeros_parte(id) ON DELETE RESTRICT,
    UNIQUE (fecha, turno, maquina_id, operador_id)
);
INSERT INTO asignaciones_turno_new (
    id, fecha, turno, supervisor, asistencia, tipo_falta, operador_id,
    operador_numero, operador_nombre, operador_expertise, operador_prod_group,
    operador_shift, operador_cost_center, operador_seniority,
    maquina_id, numero_parte_id, minutos_trabajados, created_at
)
SELECT
    a.id, a.fecha, a.turno, a.supervisor, a.asistencia, a.tipo_falta, a.operador_id,
    COALESCE(o.numero_empleado, ''), COALESCE(o.nombre, ''), COALESCE(o.porcentaje_expertise, 100),
    COALESCE(o.prod_group, ''), COALESCE(o.shift, ''), COALESCE(o.cost_center, ''), COALESCE(o.seniority_group, ''),
    a.maquina_id, a.numero_parte_id, COALESCE(a.minutos_trabajados, 540), a.created_at
FROM asignaciones_turno a
LEFT JOIN operadores o ON o.id = a.operador_id;
DROP TABLE asignaciones_turno;
ALTER TABLE asignaciones_turno_new RENAME TO asignaciones_turno;
CREATE INDEX IF NOT EXISTS idx_asignaciones_fecha_turno ON asignaciones_turno (fecha, turno);
CREATE INDEX IF NOT EXISTS idx_asignaciones_maquina ON asignaciones_turno (maquina_id);
COMMIT;
PRAGMA foreign_keys = ON;`
	_, err := conn.Exec(script)
	return err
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
