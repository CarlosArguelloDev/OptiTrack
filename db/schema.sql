PRAGMA foreign_keys = ON;

-- Catálogo de operadores (proveniente de hoja 'Confirmaciones KG' / 'Lista Personal')
CREATE TABLE IF NOT EXISTS operadores (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    numero_empleado TEXT NOT NULL UNIQUE,
    nombre TEXT NOT NULL,
    gender TEXT NOT NULL DEFAULT '',
    fecha_ingreso TEXT NOT NULL DEFAULT '',
    seniority_group TEXT NOT NULL DEFAULT '',
    prod_group TEXT NOT NULL DEFAULT '',
    shift TEXT NOT NULL DEFAULT '',
    position TEXT NOT NULL DEFAULT '',
    cc TEXT NOT NULL DEFAULT '',
    cost_center TEXT NOT NULL DEFAULT '',
    full_cost_center TEXT NOT NULL DEFAULT '',
    centro_costo TEXT NOT NULL DEFAULT '',
    porcentaje_expertise INTEGER NOT NULL DEFAULT 100 CHECK (porcentaje_expertise IN (40, 60, 80, 100)),
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Catálogo de máquinas (proveniente de hoja 'RATE CV' col J)
CREATE TABLE IF NOT EXISTS maquinas (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    nombre TEXT NOT NULL UNIQUE,
    proceso TEXT NOT NULL CHECK (proceso IN ('Confection', 'Vulcanized')),
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Catálogo de números de parte y estándares (SAP BD Confirmaciones / RATE CV)
CREATE TABLE IF NOT EXISTS numeros_parte (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    codigo TEXT NOT NULL UNIQUE,
    material TEXT NOT NULL DEFAULT '',
    descripcion TEXT NOT NULL DEFAULT '',
    work_ctr TEXT NOT NULL DEFAULT '',
    proceso TEXT NOT NULL CHECK (proceso IN ('Confection', 'Vulcanized')),
    pz_hora_estandar REAL NOT NULL CHECK (pz_hora_estandar > 0),
    min_por_pz REAL NOT NULL DEFAULT 0 CHECK (min_por_pz >= 0),
    kg_por_pz REAL NOT NULL DEFAULT 0 CHECK (kg_por_pz >= 0),
    cavidades INTEGER NOT NULL CHECK (cavidades > 0),
    brands_hora REAL NOT NULL DEFAULT 0 CHECK (brands_hora >= 0),
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Asignación diaria / Pase de lista por turno, máquina y operador
CREATE TABLE IF NOT EXISTS asignaciones_turno (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    fecha TEXT NOT NULL, -- Formato ISO YYYY-MM-DD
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

-- Registro granular por bloque horario (30m o 60m) de piezas producidas y scrap
CREATE TABLE IF NOT EXISTS registros_produccion (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    asignacion_id INTEGER NOT NULL,
    bloque_horario TEXT NOT NULL, -- Ej. "06:00-06:30" o "06:00-07:00"
    pz_ok INTEGER NOT NULL DEFAULT 0 CHECK (pz_ok >= 0),
    pz_scrap INTEGER NOT NULL DEFAULT 0 CHECK (pz_scrap >= 0),
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    FOREIGN KEY (asignacion_id) REFERENCES asignaciones_turno(id) ON DELETE CASCADE,
    UNIQUE (asignacion_id, bloque_horario)
);

-- Registro granular de paros / tiempos muertos por bloque horario
CREATE TABLE IF NOT EXISTS registros_paros (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    asignacion_id INTEGER NOT NULL,
    bloque_horario TEXT NOT NULL,
    categoria_paro TEXT NOT NULL,
    es_justificado INTEGER NOT NULL DEFAULT 1 CHECK (es_justificado IN (0, 1)),
    minutos INTEGER NOT NULL CHECK (minutos > 0),
    comentarios TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    FOREIGN KEY (asignacion_id) REFERENCES asignaciones_turno(id) ON DELETE CASCADE
);

-- Índices para consultas del dashboard y búsquedas de catálogos
CREATE INDEX IF NOT EXISTS idx_asignaciones_fecha_turno
    ON asignaciones_turno (fecha, turno);

CREATE INDEX IF NOT EXISTS idx_asignaciones_maquina
    ON asignaciones_turno (maquina_id);

CREATE INDEX IF NOT EXISTS idx_produccion_asignacion_bloque
    ON registros_produccion (asignacion_id, bloque_horario);

CREATE INDEX IF NOT EXISTS idx_paros_asignacion_bloque
    ON registros_paros (asignacion_id, bloque_horario);

CREATE INDEX IF NOT EXISTS idx_operadores_numero
    ON operadores (numero_empleado);

CREATE INDEX IF NOT EXISTS idx_numeros_parte_codigo
    ON numeros_parte (codigo);
