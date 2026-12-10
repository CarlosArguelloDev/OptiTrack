package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"optitrack/internal/models"
)

var (
	// ErrDuplicateRecord indica violación de unicidad (ej. número de empleado, máquina o código duplicado).
	ErrDuplicateRecord = errors.New("ya existe un registro con ese identificador")
	// ErrRecordInUse indica que el registro tiene asignaciones históricas y no puede eliminarse.
	ErrRecordInUse = errors.New("no se puede eliminar porque tiene asignaciones de turno registradas")
)

// Repository encapsula las operaciones CRUD y consultas agregadas contra SQLite.
type Repository struct {
	db *sql.DB
}

// New crea un nuevo Repository.
func New(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// NormalizarExpertise ajusta cualquier valor al escalón permitido (40, 60, 80, 100).
func NormalizarExpertise(exp int) int {
	switch {
	case exp <= 0:
		return 100
	case exp <= 40:
		return 40
	case exp <= 60:
		return 60
	case exp <= 80:
		return 80
	default:
		return 100
	}
}

// UpsertOperador inserta o actualiza un operador por numero_empleado,
// preservando el porcentaje_expertise si el operador ya existía.
func (r *Repository) UpsertOperador(ctx context.Context, exec SQLExecutor, op models.Operador) error {
	exp := NormalizarExpertise(op.PorcentajeExpertise)
	ccLegacy := op.CentroCosto
	if ccLegacy == "" {
		ccLegacy = op.ProdGroup
	}
	const q = `
INSERT INTO operadores (
	numero_empleado, nombre, gender, fecha_ingreso, seniority_group, prod_group, shift,
	position, cc, cost_center, full_cost_center, centro_costo, porcentaje_expertise
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(numero_empleado) DO UPDATE SET
	nombre = excluded.nombre,
	gender = CASE WHEN excluded.gender <> '' THEN excluded.gender ELSE operadores.gender END,
	fecha_ingreso = CASE WHEN excluded.fecha_ingreso <> '' THEN excluded.fecha_ingreso ELSE operadores.fecha_ingreso END,
	seniority_group = CASE WHEN excluded.seniority_group <> '' THEN excluded.seniority_group ELSE operadores.seniority_group END,
	prod_group = CASE WHEN excluded.prod_group <> '' THEN excluded.prod_group ELSE operadores.prod_group END,
	shift = CASE WHEN excluded.shift <> '' THEN excluded.shift ELSE operadores.shift END,
	position = CASE WHEN excluded.position <> '' THEN excluded.position ELSE operadores.position END,
	cc = CASE WHEN excluded.cc <> '' THEN excluded.cc ELSE operadores.cc END,
	cost_center = CASE WHEN excluded.cost_center <> '' THEN excluded.cost_center ELSE operadores.cost_center END,
	full_cost_center = CASE WHEN excluded.full_cost_center <> '' THEN excluded.full_cost_center ELSE operadores.full_cost_center END,
	centro_costo = CASE WHEN excluded.centro_costo <> '' THEN excluded.centro_costo ELSE operadores.centro_costo END;`
	_, err := exec.ExecContext(ctx, q,
		op.NumeroEmpleado, op.Nombre, op.Gender, op.FechaIngreso, op.SeniorityGroup, op.ProdGroup, op.Shift,
		op.Position, op.CC, op.CostCenter, op.FullCostCenter, ccLegacy, exp,
	)
	if err != nil {
		return fmt.Errorf("upsert operador %s: %w", op.NumeroEmpleado, err)
	}
	return nil
}

// UpsertMaquina inserta o actualiza una máquina por nombre.
func (r *Repository) UpsertMaquina(ctx context.Context, exec SQLExecutor, m models.Maquina) error {
	const q = `
INSERT INTO maquinas (nombre, proceso)
VALUES (?, ?)
ON CONFLICT(nombre) DO UPDATE SET
	proceso = excluded.proceso;`
	_, err := exec.ExecContext(ctx, q, m.Nombre, m.Proceso)
	if err != nil {
		return fmt.Errorf("upsert maquina %s: %w", m.Nombre, err)
	}
	return nil
}

// UpsertNumeroParte inserta o actualiza un número de parte por código.
func (r *Repository) UpsertNumeroParte(ctx context.Context, exec SQLExecutor, np models.NumeroParte) error {
	const q = `
INSERT INTO numeros_parte (codigo, material, descripcion, work_ctr, proceso, pz_hora_estandar, min_por_pz, kg_por_pz, cavidades, brands_hora)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(codigo) DO UPDATE SET
	material = excluded.material,
	descripcion = excluded.descripcion,
	work_ctr = excluded.work_ctr,
	proceso = excluded.proceso,
	pz_hora_estandar = excluded.pz_hora_estandar,
	min_por_pz = excluded.min_por_pz,
	kg_por_pz = excluded.kg_por_pz,
	cavidades = excluded.cavidades,
	brands_hora = excluded.brands_hora;`
	_, err := exec.ExecContext(ctx, q,
		np.Codigo, np.Material, np.Descripcion, np.WorkCtr, np.Proceso,
		np.PzHoraEstandar, np.MinPorPz, np.KgPorPz, np.Cavidades, np.BrandsHora,
	)
	if err != nil {
		return fmt.Errorf("upsert numero_parte %s: %w", np.Codigo, err)
	}
	return nil
}

// SQLExecutor permite usar *sql.DB o *sql.Tx indistintamente.
type SQLExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// ListOperadores devuelve todos los operadores ordenados por nombre.
func (r *Repository) ListOperadores(ctx context.Context) ([]models.Operador, error) {
	return r.SearchOperadores(ctx, "")
}

// SearchOperadores filtra operadores por número de empleado, nombre, prod_group o cost_center.
func (r *Repository) SearchOperadores(ctx context.Context, q string) ([]models.Operador, error) {
	const base = `
SELECT id, numero_empleado, nombre, gender, fecha_ingreso, seniority_group, prod_group, shift,
       position, cc, cost_center, full_cost_center, centro_costo, porcentaje_expertise, created_at
FROM operadores`
	var rows *sql.Rows
	var err error
	if s := strings.TrimSpace(q); s != "" {
		like := "%" + s + "%"
		rows, err = r.db.QueryContext(ctx, base+` WHERE numero_empleado LIKE ? OR nombre LIKE ? OR prod_group LIKE ? OR cost_center LIKE ? OR centro_costo LIKE ? ORDER BY nombre ASC;`, like, like, like, like, like)
	} else {
		rows, err = r.db.QueryContext(ctx, base+` ORDER BY nombre ASC;`)
	}
	if err != nil {
		return nil, fmt.Errorf("listando operadores: %w", err)
	}
	defer rows.Close()

	var out []models.Operador
	for rows.Next() {
		var o models.Operador
		if err := rows.Scan(
			&o.ID, &o.NumeroEmpleado, &o.Nombre, &o.Gender, &o.FechaIngreso, &o.SeniorityGroup, &o.ProdGroup, &o.Shift,
			&o.Position, &o.CC, &o.CostCenter, &o.FullCostCenter, &o.CentroCosto, &o.PorcentajeExpertise, &o.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("escaneando operador: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// CreateOperador crea un nuevo operador.
func (r *Repository) CreateOperador(ctx context.Context, op models.Operador) error {
	exp := NormalizarExpertise(op.PorcentajeExpertise)
	ccLegacy := op.CentroCosto
	if ccLegacy == "" {
		ccLegacy = op.ProdGroup
	}
	const q = `
INSERT INTO operadores (
	numero_empleado, nombre, gender, fecha_ingreso, seniority_group, prod_group, shift,
	position, cc, cost_center, full_cost_center, centro_costo, porcentaje_expertise
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`
	_, err := r.db.ExecContext(ctx, q,
		op.NumeroEmpleado, op.Nombre, op.Gender, op.FechaIngreso, op.SeniorityGroup, op.ProdGroup, op.Shift,
		op.Position, op.CC, op.CostCenter, op.FullCostCenter, ccLegacy, exp,
	)
	return translateSQLiteErr(err, "creando operador")
}

// UpdateOperador actualiza un operador existente.
func (r *Repository) UpdateOperador(ctx context.Context, op models.Operador) error {
	exp := NormalizarExpertise(op.PorcentajeExpertise)
	ccLegacy := op.CentroCosto
	if ccLegacy == "" {
		ccLegacy = op.ProdGroup
	}
	const q = `
UPDATE operadores SET
	numero_empleado = ?, nombre = ?, gender = ?, fecha_ingreso = ?, seniority_group = ?, prod_group = ?, shift = ?,
	position = ?, cc = ?, cost_center = ?, full_cost_center = ?, centro_costo = ?, porcentaje_expertise = ?
WHERE id = ?;`
	_, err := r.db.ExecContext(ctx, q,
		op.NumeroEmpleado, op.Nombre, op.Gender, op.FechaIngreso, op.SeniorityGroup, op.ProdGroup, op.Shift,
		op.Position, op.CC, op.CostCenter, op.FullCostCenter, ccLegacy, exp, op.ID,
	)
	return translateSQLiteErr(err, "actualizando operador")
}

// UpdateOperadorExpertise actualiza únicamente el porcentaje de expertise (40, 60, 80, 100).
func (r *Repository) UpdateOperadorExpertise(ctx context.Context, id int64, exp int) error {
	exp = NormalizarExpertise(exp)
	_, err := r.db.ExecContext(ctx, `UPDATE operadores SET porcentaje_expertise = ? WHERE id = ?;`, exp, id)
	return translateSQLiteErr(err, "actualizando expertise")
}

// DeleteOperador respalda el snapshot del operador en asignaciones_turno y lo elimina por ID.
// Gracias a ON DELETE SET NULL, se conserva el historial de pase de lista y máquinas asignadas.
func (r *Repository) DeleteOperador(ctx context.Context, id int64) error {
	_, _ = r.db.ExecContext(ctx, `
UPDATE asignaciones_turno
SET
	operador_numero = COALESCE(NULLIF(operador_numero, ''), (SELECT numero_empleado FROM operadores WHERE id = ?)),
	operador_nombre = COALESCE(NULLIF(operador_nombre, ''), (SELECT nombre FROM operadores WHERE id = ?)),
	operador_expertise = COALESCE((SELECT porcentaje_expertise FROM operadores WHERE id = ?), operador_expertise),
	operador_prod_group = COALESCE(NULLIF(operador_prod_group, ''), (SELECT prod_group FROM operadores WHERE id = ?)),
	operador_shift = COALESCE(NULLIF(operador_shift, ''), (SELECT shift FROM operadores WHERE id = ?)),
	operador_cost_center = COALESCE(NULLIF(operador_cost_center, ''), (SELECT cost_center FROM operadores WHERE id = ?)),
	operador_seniority = COALESCE(NULLIF(operador_seniority, ''), (SELECT seniority_group FROM operadores WHERE id = ?))
WHERE operador_id = ?;`, id, id, id, id, id, id, id, id)
	_, err := r.db.ExecContext(ctx, `DELETE FROM operadores WHERE id = ?;`, id)
	return translateSQLiteErr(err, "eliminando operador")
}

// ListMaquinas devuelve todas las máquinas ordenadas por proceso y nombre.
func (r *Repository) ListMaquinas(ctx context.Context) ([]models.Maquina, error) {
	return r.SearchMaquinas(ctx, "")
}

// SearchMaquinas filtra máquinas por nombre o proceso.
func (r *Repository) SearchMaquinas(ctx context.Context, q string) ([]models.Maquina, error) {
	const base = `SELECT id, nombre, proceso, created_at FROM maquinas`
	var rows *sql.Rows
	var err error
	if s := strings.TrimSpace(q); s != "" {
		like := "%" + s + "%"
		rows, err = r.db.QueryContext(ctx, base+` WHERE nombre LIKE ? OR proceso LIKE ? ORDER BY proceso ASC, nombre ASC;`, like, like)
	} else {
		rows, err = r.db.QueryContext(ctx, base+` ORDER BY proceso ASC, nombre ASC;`)
	}
	if err != nil {
		return nil, fmt.Errorf("listando maquinas: %w", err)
	}
	defer rows.Close()

	var out []models.Maquina
	for rows.Next() {
		var m models.Maquina
		if err := rows.Scan(&m.ID, &m.Nombre, &m.Proceso, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("escaneando maquina: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// CreateMaquina crea una nueva máquina.
func (r *Repository) CreateMaquina(ctx context.Context, m models.Maquina) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO maquinas (nombre, proceso) VALUES (?, ?);`, m.Nombre, m.Proceso)
	return translateSQLiteErr(err, "creando máquina")
}

// UpdateMaquina actualiza una máquina existente.
func (r *Repository) UpdateMaquina(ctx context.Context, m models.Maquina) error {
	_, err := r.db.ExecContext(ctx, `UPDATE maquinas SET nombre = ?, proceso = ? WHERE id = ?;`, m.Nombre, m.Proceso, m.ID)
	return translateSQLiteErr(err, "actualizando máquina")
}

// DeleteMaquina elimina una máquina por ID.
func (r *Repository) DeleteMaquina(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM maquinas WHERE id = ?;`, id)
	return translateSQLiteErr(err, "eliminando máquina")
}

// ListNumerosParte devuelve todos los números de parte ordenados por código.
func (r *Repository) ListNumerosParte(ctx context.Context) ([]models.NumeroParte, error) {
	return r.SearchNumerosParte(ctx, "")
}

// SearchNumerosParte filtra números de parte por código, material, descripción, work_ctr o proceso.
func (r *Repository) SearchNumerosParte(ctx context.Context, q string) ([]models.NumeroParte, error) {
	const base = `
SELECT id, codigo, material, descripcion, work_ctr, proceso, pz_hora_estandar, min_por_pz, kg_por_pz, cavidades, brands_hora, created_at
FROM numeros_parte`
	var rows *sql.Rows
	var err error
	if s := strings.TrimSpace(q); s != "" {
		like := "%" + s + "%"
		rows, err = r.db.QueryContext(ctx, base+` WHERE codigo LIKE ? OR material LIKE ? OR descripcion LIKE ? OR work_ctr LIKE ? OR proceso LIKE ? ORDER BY codigo ASC;`, like, like, like, like, like)
	} else {
		rows, err = r.db.QueryContext(ctx, base+` ORDER BY codigo ASC;`)
	}
	if err != nil {
		return nil, fmt.Errorf("listando numeros_parte: %w", err)
	}
	defer rows.Close()

	var out []models.NumeroParte
	for rows.Next() {
		var np models.NumeroParte
		if err := rows.Scan(
			&np.ID, &np.Codigo, &np.Material, &np.Descripcion, &np.WorkCtr, &np.Proceso,
			&np.PzHoraEstandar, &np.MinPorPz, &np.KgPorPz, &np.Cavidades, &np.BrandsHora, &np.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("escaneando numero_parte: %w", err)
		}
		out = append(out, np)
	}
	return out, rows.Err()
}

// CreateNumeroParte crea un nuevo número de parte.
func (r *Repository) CreateNumeroParte(ctx context.Context, np models.NumeroParte) error {
	const q = `INSERT INTO numeros_parte (codigo, material, descripcion, work_ctr, proceso, pz_hora_estandar, min_por_pz, kg_por_pz, cavidades, brands_hora) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`
	_, err := r.db.ExecContext(ctx, q, np.Codigo, np.Material, np.Descripcion, np.WorkCtr, np.Proceso, np.PzHoraEstandar, np.MinPorPz, np.KgPorPz, np.Cavidades, np.BrandsHora)
	return translateSQLiteErr(err, "creando número de parte")
}

// UpdateNumeroParte actualiza un número de parte existente.
func (r *Repository) UpdateNumeroParte(ctx context.Context, np models.NumeroParte) error {
	const q = `UPDATE numeros_parte SET codigo = ?, material = ?, descripcion = ?, work_ctr = ?, proceso = ?, pz_hora_estandar = ?, min_por_pz = ?, kg_por_pz = ?, cavidades = ?, brands_hora = ? WHERE id = ?;`
	_, err := r.db.ExecContext(ctx, q, np.Codigo, np.Material, np.Descripcion, np.WorkCtr, np.Proceso, np.PzHoraEstandar, np.MinPorPz, np.KgPorPz, np.Cavidades, np.BrandsHora, np.ID)
	return translateSQLiteErr(err, "actualizando número de parte")
}

// DeleteNumeroParte elimina un número de parte por ID.
func (r *Repository) DeleteNumeroParte(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM numeros_parte WHERE id = ?;`, id)
	return translateSQLiteErr(err, "eliminando número de parte")
}

func translateSQLiteErr(err error, action string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "UNIQUE constraint failed"):
		return ErrDuplicateRecord
	case strings.Contains(msg, "FOREIGN KEY constraint failed"):
		return ErrRecordInUse
	default:
		return fmt.Errorf("%s: %w", action, err)
	}
}

// CreateAsignacion registra una asignación / pase de lista de turno.
func (r *Repository) CreateAsignacion(ctx context.Context, a models.AsignacionTurno) (int64, error) {
	asist := a.Asistencia
	if asist != "" && asist != "presente" && asist != "falta" {
		asist = ""
	}
	tipoFalta := strings.TrimSpace(a.TipoFalta)
	if asist != "falta" {
		tipoFalta = ""
	}
	maqNull := nullInt64(a.MaquinaID)
	partNull := nullInt64(a.NumeroParteID)
	snap := r.getOperadorSnapshot(ctx, a.OperadorID)
	const q = `
INSERT INTO asignaciones_turno (
	fecha, turno, supervisor, asistencia, tipo_falta, operador_id,
	operador_numero, operador_nombre, operador_expertise, operador_prod_group,
	operador_shift, operador_cost_center, operador_seniority,
	maquina_id, numero_parte_id
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(fecha, turno, maquina_id, operador_id) DO UPDATE SET
	supervisor = excluded.supervisor,
	asistencia = excluded.asistencia,
	tipo_falta = excluded.tipo_falta,
	numero_parte_id = excluded.numero_parte_id,
	operador_numero = excluded.operador_numero,
	operador_nombre = excluded.operador_nombre,
	operador_expertise = excluded.operador_expertise,
	operador_prod_group = excluded.operador_prod_group,
	operador_shift = excluded.operador_shift,
	operador_cost_center = excluded.operador_cost_center,
	operador_seniority = excluded.operador_seniority
RETURNING id;`
	var id int64
	err := r.db.QueryRowContext(ctx, q,
		a.Fecha, a.Turno, a.Supervisor, asist, tipoFalta, a.OperadorID,
		snap.Numero, snap.Nombre, snap.Expertise, snap.ProdGroup,
		snap.Shift, snap.CostCenter, snap.Seniority,
		maqNull, partNull,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("creando asignacion: %w", err)
	}
	return id, nil
}

type operadorSnapshot struct {
	Numero     string
	Nombre     string
	Expertise  int
	ProdGroup  string
	Shift      string
	CostCenter string
	Seniority  string
}

func (r *Repository) getOperadorSnapshot(ctx context.Context, operadorID int64) operadorSnapshot {
	snap := operadorSnapshot{Expertise: 100}
	if operadorID <= 0 {
		return snap
	}
	_ = r.db.QueryRowContext(ctx, `
SELECT numero_empleado, nombre, porcentaje_expertise, prod_group, shift, cost_center, seniority_group
FROM operadores WHERE id = ?;`, operadorID).Scan(
		&snap.Numero, &snap.Nombre, &snap.Expertise, &snap.ProdGroup, &snap.Shift, &snap.CostCenter, &snap.Seniority,
	)
	return snap
}

// SyncPaseListaOperador reemplaza las asignaciones de un operador en (fecha, turno)
// permitiendo 1 o varias máquinas (sin número de parte) o 0 máquinas cuando es Falta.
func (r *Repository) SyncPaseListaOperador(ctx context.Context, fecha, turno, supervisor, asistencia, tipoFalta string, operadorID int64, maquinaIDs []int64) error {
	asistencia = strings.TrimSpace(asistencia)
	tipoFalta = strings.TrimSpace(tipoFalta)
	switch asistencia {
	case "", "limpiar":
		tx, err := r.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("iniciando transacción limpiar pase de lista: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `DELETE FROM asignaciones_turno WHERE fecha = ? AND turno = ? AND operador_id = ?;`, fecha, turno, operadorID); err != nil {
			return fmt.Errorf("limpiando pase de lista: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("confirmando limpieza pase de lista: %w", err)
		}
		return nil
	case "presente":
		if len(maquinaIDs) == 0 {
			return fmt.Errorf("selecciona al menos una máquina para marcar Presente")
		}
		tipoFalta = ""
	case "falta":
		if tipoFalta == "" {
			return fmt.Errorf("debe seleccionar un tipo de falta")
		}
	default:
		return fmt.Errorf("asistencia inválida: %q", asistencia)
	}

	snap := r.getOperadorSnapshot(ctx, operadorID)

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciando transacción pase de lista: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM asignaciones_turno WHERE fecha = ? AND turno = ? AND operador_id = ?;`, fecha, turno, operadorID); err != nil {
		return fmt.Errorf("limpiando asignaciones previas: %w", err)
	}

	minTrab := 540
	if turno == "3er" {
		minTrab = 360
	}
	if asistencia == "falta" {
		minTrab = 0
	}
	const ins = `
INSERT INTO asignaciones_turno (
	fecha, turno, supervisor, asistencia, tipo_falta, operador_id,
	operador_numero, operador_nombre, operador_expertise, operador_prod_group,
	operador_shift, operador_cost_center, operador_seniority,
	maquina_id, numero_parte_id, minutos_trabajados
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?);`
	if len(maquinaIDs) == 0 {
		if _, err := tx.ExecContext(ctx, ins,
			fecha, turno, supervisor, asistencia, tipoFalta, operadorID,
			snap.Numero, snap.Nombre, snap.Expertise, snap.ProdGroup,
			snap.Shift, snap.CostCenter, snap.Seniority, nil, minTrab,
		); err != nil {
			return fmt.Errorf("registrando falta: %w", err)
		}
	} else {
		seen := make(map[int64]bool, len(maquinaIDs))
		for _, mid := range maquinaIDs {
			if mid <= 0 || seen[mid] {
				continue
			}
			seen[mid] = true
			if _, err := tx.ExecContext(ctx, ins,
				fecha, turno, supervisor, asistencia, tipoFalta, operadorID,
				snap.Numero, snap.Nombre, snap.Expertise, snap.ProdGroup,
				snap.Shift, snap.CostCenter, snap.Seniority, mid, minTrab,
			); err != nil {
				return fmt.Errorf("asignando máquina %d: %w", mid, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("confirmando pase de lista: %w", err)
	}
	return nil
}

func nullInt64(v int64) sql.NullInt64 {
	if v <= 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: v, Valid: true}
}

// UpdateAsignacionAsistencia actualiza el estado de pase de lista (presente o falta + tipo_falta).
func (r *Repository) UpdateAsignacionAsistencia(ctx context.Context, id int64, asistencia, tipoFalta string) error {
	asistencia = strings.TrimSpace(asistencia)
	tipoFalta = strings.TrimSpace(tipoFalta)
	switch asistencia {
	case "presente":
		tipoFalta = ""
	case "falta":
		if tipoFalta == "" {
			return fmt.Errorf("debe seleccionar un tipo de falta")
		}
	default:
		return fmt.Errorf("asistencia inválida: %q", asistencia)
	}
	_, err := r.db.ExecContext(ctx, `UPDATE asignaciones_turno SET asistencia = ?, tipo_falta = ? WHERE id = ?;`, asistencia, tipoFalta, id)
	return translateSQLiteErr(err, "actualizando asistencia")
}

// GetAsignacionesConDetalles obtiene todas las asignaciones de una fecha y turno con sus catálogos.
func (r *Repository) GetAsignacionesConDetalles(ctx context.Context, fecha, turno string) ([]models.AsignacionDetalle, error) {
	const q = `
SELECT
	a.id, a.fecha, a.turno, a.supervisor, a.asistencia, a.tipo_falta, COALESCE(a.operador_id, 0), COALESCE(a.maquina_id, 0), COALESCE(a.numero_parte_id, 0), COALESCE(a.minutos_trabajados, 540), a.created_at,
	COALESCE(NULLIF(o.numero_empleado, ''), a.operador_numero),
	COALESCE(NULLIF(o.nombre, ''), a.operador_nombre),
	COALESCE(o.porcentaje_expertise, a.operador_expertise, 100),
	COALESCE(NULLIF(o.prod_group, ''), a.operador_prod_group),
	COALESCE(NULLIF(o.shift, ''), a.operador_shift),
	COALESCE(NULLIF(o.cost_center, ''), a.operador_cost_center),
	COALESCE(NULLIF(o.seniority_group, ''), a.operador_seniority),
	COALESCE(NULLIF(o.centro_costo, ''), a.operador_prod_group),
	COALESCE(m.nombre, ''), COALESCE(m.proceso, ''),
	COALESCE(np.codigo, ''), COALESCE(np.pz_hora_estandar, 0), COALESCE(np.cavidades, 1), COALESCE(np.brands_hora, 0)
FROM asignaciones_turno a
LEFT JOIN operadores o ON o.id = a.operador_id
LEFT JOIN maquinas m ON m.id = a.maquina_id
LEFT JOIN numeros_parte np ON np.id = a.numero_parte_id
WHERE a.fecha = ? AND a.turno = ?
ORDER BY COALESCE(m.proceso, '') ASC, COALESCE(m.nombre, '') ASC, COALESCE(NULLIF(o.nombre, ''), a.operador_nombre) ASC;`
	rows, err := r.db.QueryContext(ctx, q, fecha, turno)
	if err != nil {
		return nil, fmt.Errorf("consultando asignaciones (%s, %s): %w", fecha, turno, err)
	}
	defer rows.Close()

	var out []models.AsignacionDetalle
	for rows.Next() {
		var d models.AsignacionDetalle
		if err := rows.Scan(
			&d.ID, &d.Fecha, &d.Turno, &d.Supervisor, &d.Asistencia, &d.TipoFalta, &d.OperadorID, &d.MaquinaID, &d.NumeroParteID, &d.MinutosTrabajados, &d.CreatedAt,
			&d.OperadorNumero, &d.OperadorNombre, &d.OperadorExpertise, &d.OperadorProdGroup, &d.OperadorShift, &d.OperadorCostCenter, &d.OperadorSeniority, &d.CentroCosto,
			&d.MaquinaNombre, &d.MaquinaProceso,
			&d.ParteCodigo, &d.PzHoraEstandar, &d.Cavidades, &d.BrandsHora,
		); err != nil {
			return nil, fmt.Errorf("escaneando asignacion detalle: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetProduccionPorAsignaciones carga los registros de producción para un conjunto de asignaciones (evita N+1).
func (r *Repository) GetProduccionPorAsignaciones(ctx context.Context, asignacionIDs []int64) (map[int64]map[string]models.RegistroProduccion, error) {
	res := make(map[int64]map[string]models.RegistroProduccion)
	if len(asignacionIDs) == 0 {
		return res, nil
	}
	placeholders, args := inPlaceholders(asignacionIDs)
	q := fmt.Sprintf(`
SELECT id, asignacion_id, bloque_horario, pz_ok, pz_scrap, updated_at
FROM registros_produccion
WHERE asignacion_id IN (%s);`, placeholders)

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("consultando registros_produccion: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var rp models.RegistroProduccion
		if err := rows.Scan(&rp.ID, &rp.AsignacionID, &rp.BloqueHorario, &rp.PzOK, &rp.PzScrap, &rp.UpdatedAt); err != nil {
			return nil, fmt.Errorf("escaneando registro_produccion: %w", err)
		}
		if res[rp.AsignacionID] == nil {
			res[rp.AsignacionID] = make(map[string]models.RegistroProduccion)
		}
		res[rp.AsignacionID][rp.BloqueHorario] = rp
	}
	return res, rows.Err()
}

// GetParosPorAsignaciones carga los paros para un conjunto de asignaciones (evita N+1).
func (r *Repository) GetParosPorAsignaciones(ctx context.Context, asignacionIDs []int64) (map[int64]map[string][]models.RegistroParo, error) {
	res := make(map[int64]map[string][]models.RegistroParo)
	if len(asignacionIDs) == 0 {
		return res, nil
	}
	placeholders, args := inPlaceholders(asignacionIDs)
	q := fmt.Sprintf(`
SELECT id, asignacion_id, bloque_horario, categoria_paro, es_justificado, minutos, comentarios, created_at
FROM registros_paros
WHERE asignacion_id IN (%s)
ORDER BY id ASC;`, placeholders)

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("consultando registros_paros: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var p models.RegistroParo
		var justInt int
		if err := rows.Scan(&p.ID, &p.AsignacionID, &p.BloqueHorario, &p.CategoriaParo, &justInt, &p.Minutos, &p.Comentarios, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("escaneando registro_paro: %w", err)
		}
		p.EsJustificado = justInt == 1
		if res[p.AsignacionID] == nil {
			res[p.AsignacionID] = make(map[string][]models.RegistroParo)
		}
		res[p.AsignacionID][p.BloqueHorario] = append(res[p.AsignacionID][p.BloqueHorario], p)
	}
	return res, rows.Err()
}

// UpsertRegistroProduccion guarda o actualiza piezas OK y scrap de un bloque horario.
func (r *Repository) UpsertRegistroProduccion(ctx context.Context, reg models.RegistroProduccion) error {
	const q = `
INSERT INTO registros_produccion (asignacion_id, bloque_horario, pz_ok, pz_scrap, updated_at)
VALUES (?, ?, ?, ?, datetime('now'))
ON CONFLICT(asignacion_id, bloque_horario) DO UPDATE SET
	pz_ok = excluded.pz_ok,
	pz_scrap = excluded.pz_scrap,
	updated_at = datetime('now');`
	_, err := r.db.ExecContext(ctx, q, reg.AsignacionID, reg.BloqueHorario, reg.PzOK, reg.PzScrap)
	if err != nil {
		return fmt.Errorf("upsert registro_produccion (asig=%d, bloque=%s): %w", reg.AsignacionID, reg.BloqueHorario, err)
	}
	return nil
}

// InsertRegistroParo inserta un evento de paro en un bloque horario.
func (r *Repository) InsertRegistroParo(ctx context.Context, paro models.RegistroParo) error {
	justInt := 0
	if paro.EsJustificado {
		justInt = 1
	}
	const q = `
INSERT INTO registros_paros (asignacion_id, bloque_horario, categoria_paro, es_justificado, minutos, comentarios)
VALUES (?, ?, ?, ?, ?, ?);`
	_, err := r.db.ExecContext(ctx, q, paro.AsignacionID, paro.BloqueHorario, paro.CategoriaParo, justInt, paro.Minutos, paro.Comentarios)
	if err != nil {
		return fmt.Errorf("insert registro_paro (asig=%d, bloque=%s): %w", paro.AsignacionID, paro.BloqueHorario, err)
	}
	return nil
}

// DeleteRegistroParo elimina un paro por ID.
func (r *Repository) DeleteRegistroParo(ctx context.Context, id int64) error {
	const q = `DELETE FROM registros_paros WHERE id = ?;`
	_, err := r.db.ExecContext(ctx, q, id)
	if err != nil {
		return fmt.Errorf("eliminando registro_paro %d: %w", id, err)
	}
	return nil
}

// UpdateAsignacionMinutos actualiza los minutos trabajados en el turno (0..480) de una asignación.
func (r *Repository) UpdateAsignacionMinutos(ctx context.Context, id int64, minutos int) error {
	const q = `UPDATE asignaciones_turno SET minutos_trabajados = ? WHERE id = ?;`
	res, err := r.db.ExecContext(ctx, q, minutos, id)
	if err != nil {
		return fmt.Errorf("actualizando minutos_trabajados %d: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("asignación %d no encontrada", id)
	}
	return nil
}

// GetAsignacionPorID obtiene una asignación específica con sus detalles.
func (r *Repository) GetAsignacionPorID(ctx context.Context, id int64) (models.AsignacionDetalle, error) {
	const q = `
SELECT
	a.id, a.fecha, a.turno, a.supervisor, a.asistencia, a.tipo_falta, COALESCE(a.operador_id, 0), COALESCE(a.maquina_id, 0), COALESCE(a.numero_parte_id, 0), COALESCE(a.minutos_trabajados, 540), a.created_at,
	COALESCE(NULLIF(o.numero_empleado, ''), a.operador_numero),
	COALESCE(NULLIF(o.nombre, ''), a.operador_nombre),
	COALESCE(o.porcentaje_expertise, a.operador_expertise, 100),
	COALESCE(NULLIF(o.prod_group, ''), a.operador_prod_group),
	COALESCE(NULLIF(o.shift, ''), a.operador_shift),
	COALESCE(NULLIF(o.cost_center, ''), a.operador_cost_center),
	COALESCE(NULLIF(o.seniority_group, ''), a.operador_seniority),
	COALESCE(NULLIF(o.centro_costo, ''), a.operador_prod_group),
	COALESCE(m.nombre, ''), COALESCE(m.proceso, ''),
	COALESCE(np.codigo, ''), COALESCE(np.pz_hora_estandar, 0), COALESCE(np.cavidades, 1), COALESCE(np.brands_hora, 0)
FROM asignaciones_turno a
LEFT JOIN operadores o ON o.id = a.operador_id
LEFT JOIN maquinas m ON m.id = a.maquina_id
LEFT JOIN numeros_parte np ON np.id = a.numero_parte_id
WHERE a.id = ?;`
	var d models.AsignacionDetalle
	err := r.db.QueryRowContext(ctx, q, id).Scan(
		&d.ID, &d.Fecha, &d.Turno, &d.Supervisor, &d.Asistencia, &d.TipoFalta, &d.OperadorID, &d.MaquinaID, &d.NumeroParteID, &d.MinutosTrabajados, &d.CreatedAt,
		&d.OperadorNumero, &d.OperadorNombre, &d.OperadorExpertise, &d.OperadorProdGroup, &d.OperadorShift, &d.OperadorCostCenter, &d.OperadorSeniority, &d.CentroCosto,
		&d.MaquinaNombre, &d.MaquinaProceso,
		&d.ParteCodigo, &d.PzHoraEstandar, &d.Cavidades, &d.BrandsHora,
	)
	if err != nil {
		return d, fmt.Errorf("consultando asignacion %d: %w", id, err)
	}
	return d, nil
}

// DeleteAsignacion elimina una asignación de turno (y en cascada sus registros de producción/paros).
func (r *Repository) DeleteAsignacion(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM asignaciones_turno WHERE id = ?;`, id)
	if err != nil {
		return fmt.Errorf("eliminando asignacion %d: %w", id, err)
	}
	return nil
}

// CopyLatestAsignaciones clona las asignaciones (y su estado de asistencia/falta)
// del último turno previo registrado anterior a targetFecha.
// Devuelve la cantidad de líneas insertadas y la fecha de origen.
func (r *Repository) CopyLatestAsignaciones(ctx context.Context, targetFecha, targetTurno string) (int, string, error) {
	var srcFecha string
	const findSrc = `
SELECT fecha FROM asignaciones_turno
WHERE turno = ? AND fecha < ?
ORDER BY fecha DESC
LIMIT 1;`
	err := r.db.QueryRowContext(ctx, findSrc, targetTurno, targetFecha).Scan(&srcFecha)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", fmt.Errorf("buscando turno previo: %w", err)
	}

	const copySQL = `
INSERT OR IGNORE INTO asignaciones_turno (
	fecha, turno, supervisor, asistencia, tipo_falta, operador_id,
	operador_numero, operador_nombre, operador_expertise, operador_prod_group,
	operador_shift, operador_cost_center, operador_seniority,
	maquina_id, numero_parte_id, minutos_trabajados
)
SELECT
	?, turno, supervisor, asistencia, tipo_falta, operador_id,
	operador_numero, operador_nombre, operador_expertise, operador_prod_group,
	operador_shift, operador_cost_center, operador_seniority,
	maquina_id, numero_parte_id, minutos_trabajados
FROM asignaciones_turno src
WHERE src.fecha = ? AND src.turno = ? AND src.operador_id IS NOT NULL
  AND NOT EXISTS (
    SELECT 1 FROM asignaciones_turno dst
    WHERE dst.fecha = ? AND dst.turno = ? AND dst.operador_id = src.operador_id
  );`
	res, err := r.db.ExecContext(ctx, copySQL, targetFecha, srcFecha, targetTurno, targetFecha, targetTurno)
	if err != nil {
		return 0, srcFecha, fmt.Errorf("copiando asignaciones de %s: %w", srcFecha, err)
	}
	n, _ := res.RowsAffected()
	return int(n), srcFecha, nil
}

// GetAsignacionesPorRango obtiene todas las asignaciones en un rango de fechas [fechaInicio, fechaFin],
// opcionalmente filtradas por turno (si turno != "" && turno != "todos").
func (r *Repository) GetAsignacionesPorRango(ctx context.Context, fechaInicio, fechaFin, turno string) ([]models.AsignacionDetalle, error) {
	q := `
SELECT
	a.id, a.fecha, a.turno, a.supervisor, a.asistencia, a.tipo_falta, COALESCE(a.operador_id, 0), COALESCE(a.maquina_id, 0), COALESCE(a.numero_parte_id, 0), COALESCE(a.minutos_trabajados, 540), a.created_at,
	COALESCE(NULLIF(o.numero_empleado, ''), a.operador_numero),
	COALESCE(NULLIF(o.nombre, ''), a.operador_nombre),
	COALESCE(o.porcentaje_expertise, a.operador_expertise, 100),
	COALESCE(NULLIF(o.prod_group, ''), a.operador_prod_group),
	COALESCE(NULLIF(o.shift, ''), a.operador_shift),
	COALESCE(NULLIF(o.cost_center, ''), a.operador_cost_center),
	COALESCE(NULLIF(o.seniority_group, ''), a.operador_seniority),
	COALESCE(NULLIF(o.centro_costo, ''), a.operador_prod_group),
	COALESCE(m.nombre, ''), COALESCE(m.proceso, ''),
	COALESCE(np.codigo, ''), COALESCE(np.pz_hora_estandar, 0), COALESCE(np.cavidades, 1), COALESCE(np.brands_hora, 0)
FROM asignaciones_turno a
LEFT JOIN operadores o ON o.id = a.operador_id
LEFT JOIN maquinas m ON m.id = a.maquina_id
LEFT JOIN numeros_parte np ON np.id = a.numero_parte_id
WHERE a.fecha >= ? AND a.fecha <= ?`
	args := []any{fechaInicio, fechaFin}
	if turno != "" && turno != "todos" {
		q += ` AND a.turno = ?`
		args = append(args, turno)
	}
	q += ` ORDER BY a.fecha ASC, a.turno ASC, COALESCE(NULLIF(o.nombre, ''), a.operador_nombre) ASC;`

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("consultando asignaciones rango (%s..%s): %w", fechaInicio, fechaFin, err)
	}
	defer rows.Close()

	var out []models.AsignacionDetalle
	for rows.Next() {
		var d models.AsignacionDetalle
		if err := rows.Scan(
			&d.ID, &d.Fecha, &d.Turno, &d.Supervisor, &d.Asistencia, &d.TipoFalta, &d.OperadorID, &d.MaquinaID, &d.NumeroParteID, &d.MinutosTrabajados, &d.CreatedAt,
			&d.OperadorNumero, &d.OperadorNombre, &d.OperadorExpertise, &d.OperadorProdGroup, &d.OperadorShift, &d.OperadorCostCenter, &d.OperadorSeniority, &d.CentroCosto,
			&d.MaquinaNombre, &d.MaquinaProceso,
			&d.ParteCodigo, &d.PzHoraEstandar, &d.Cavidades, &d.BrandsHora,
		); err != nil {
			return nil, fmt.Errorf("escaneando asignacion rango: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetMaquinaPorID obtiene una máquina por su ID.
func (r *Repository) GetMaquinaPorID(ctx context.Context, id int64) (models.Maquina, error) {
	const q = `SELECT id, nombre, proceso, created_at FROM maquinas WHERE id = ?;`
	var m models.Maquina
	err := r.db.QueryRowContext(ctx, q, id).Scan(&m.ID, &m.Nombre, &m.Proceso, &m.CreatedAt)
	if err != nil {
		return m, fmt.Errorf("obteniendo maquina %d: %w", id, err)
	}
	return m, nil
}

// ListParosDetallados devuelve los paros técnicos de una fecha/turno (opcionalmente filtrados por máquina).
func (r *Repository) ListParosDetallados(ctx context.Context, fecha, turno string, maquinaID int64) ([]models.ParoDetalle, error) {
	q := `
SELECT
	rp.id, rp.asignacion_id, a.fecha, a.turno,
	COALESCE(a.maquina_id, 0), COALESCE(m.nombre, ''), COALESCE(m.proceso, ''),
	COALESCE(a.operador_id, 0), COALESCE(NULLIF(o.nombre, ''), a.operador_nombre), COALESCE(NULLIF(o.numero_empleado, ''), a.operador_numero),
	rp.bloque_horario, rp.categoria_paro, rp.es_justificado, rp.minutos, rp.comentarios, rp.created_at
FROM registros_paros rp
JOIN asignaciones_turno a ON a.id = rp.asignacion_id
LEFT JOIN operadores o ON o.id = a.operador_id
LEFT JOIN maquinas m ON m.id = a.maquina_id
WHERE a.fecha = ? AND a.turno = ?`
	args := []any{fecha, turno}
	if maquinaID > 0 {
		q += ` AND a.maquina_id = ?`
		args = append(args, maquinaID)
	}
	q += ` ORDER BY rp.id DESC;`

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("listando paros detallados: %w", err)
	}
	defer rows.Close()

	var out []models.ParoDetalle
	for rows.Next() {
		var p models.ParoDetalle
		var justInt int
		if err := rows.Scan(
			&p.ID, &p.AsignacionID, &p.Fecha, &p.Turno,
			&p.MaquinaID, &p.MaquinaNombre, &p.MaquinaProceso,
			&p.OperadorID, &p.OperadorNombre, &p.OperadorNumEmpleado,
			&p.BloqueHorario, &p.CategoriaParo, &justInt, &p.Minutos, &p.Comentarios, &p.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("escaneando paro detallado: %w", err)
		}
		p.EsJustificado = justInt == 1
		out = append(out, p)
	}
	return out, rows.Err()
}

func inPlaceholders(ids []int64) (string, []any) {
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	return strings.Join(ph, ","), args
}

// InsertConfirmacionSAP inserta una confirmación SAP individual.
func (r *Repository) InsertConfirmacionSAP(ctx context.Context, c models.ConfirmacionSAP) error {
	const q = `
INSERT INTO confirmaciones_sap (
	conf_no, counter, fecha, turno, hora_local, bloque_horario,
	proceso, work_ctr, material, descripcion, operador_numero,
	pz_ok, pz_scrap, brands, minutos_estandar, kg
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`
	_, err := r.db.ExecContext(ctx, q,
		c.ConfNo, c.Counter, c.Fecha, c.Turno, c.HoraLocal, c.BloqueHorario,
		c.Proceso, c.WorkCtr, c.Material, c.Descripcion, c.OperadorNumero,
		c.PzOK, c.PzScrap, c.Brands, c.MinutosEstandar, c.KG,
	)
	if err != nil {
		return fmt.Errorf("insertando confirmacion_sap (%s/%d): %w", c.ConfNo, c.Counter, err)
	}
	return nil
}

// GetConfirmacionesPorFechaTurno devuelve todas las confirmaciones SAP de una fecha y turno.
func (r *Repository) GetConfirmacionesPorFechaTurno(ctx context.Context, fecha, turno string) ([]models.ConfirmacionSAP, error) {
	const q = `
SELECT
	id, conf_no, counter, fecha, turno, hora_local, bloque_horario,
	proceso, work_ctr, material, descripcion, operador_numero,
	pz_ok, pz_scrap, brands, minutos_estandar, kg, created_at
FROM confirmaciones_sap
WHERE fecha = ? AND turno = ?
ORDER BY hora_local ASC, id ASC;`
	rows, err := r.db.QueryContext(ctx, q, fecha, turno)
	if err != nil {
		return nil, fmt.Errorf("consultando confirmaciones_sap (%s, %s): %w", fecha, turno, err)
	}
	defer rows.Close()

	var out []models.ConfirmacionSAP
	for rows.Next() {
		var c models.ConfirmacionSAP
		if err := rows.Scan(
			&c.ID, &c.ConfNo, &c.Counter, &c.Fecha, &c.Turno, &c.HoraLocal, &c.BloqueHorario,
			&c.Proceso, &c.WorkCtr, &c.Material, &c.Descripcion, &c.OperadorNumero,
			&c.PzOK, &c.PzScrap, &c.Brands, &c.MinutosEstandar, &c.KG, &c.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("escaneando confirmacion_sap: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteConfirmacionesBloque elimina las confirmaciones SAP de una fecha, turno y bloque horario.
func (r *Repository) DeleteConfirmacionesBloque(ctx context.Context, fecha, turno, bloque string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM confirmaciones_sap WHERE fecha = ? AND turno = ? AND bloque_horario = ?;`, fecha, turno, bloque)
	return err
}

// DeleteConfirmacionesFechaTurno elimina todas las confirmaciones SAP de una fecha y turno.
func (r *Repository) DeleteConfirmacionesFechaTurno(ctx context.Context, fecha, turno string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM confirmaciones_sap WHERE fecha = ? AND turno = ?;`, fecha, turno)
	return err
}

// DeleteTurnoCompleto limpia paros_maquina, confirmaciones_sap y asignaciones_turno de una fecha y turno.
func (r *Repository) DeleteTurnoCompleto(ctx context.Context, fecha, turno string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM paros_maquina WHERE fecha = ? AND turno = ?;`, fecha, turno); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM confirmaciones_sap WHERE fecha = ? AND turno = ?;`, fecha, turno); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM asignaciones_turno WHERE fecha = ? AND turno = ?;`, fecha, turno)
	return err
}

// DeleteParosSimuladosBloque elimina un paro simulado previo (registros_paros y paros_maquina) para permitir recargar una hora de forma idempotente.
func (r *Repository) DeleteParosSimuladosBloque(ctx context.Context, fecha, turno string, asignacionID int64, bloque, horaInicio string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM registros_paros WHERE asignacion_id = ? AND bloque_horario = ?;`, asignacionID, bloque); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM paros_maquina WHERE fecha = ? AND turno = ? AND asignacion_id = ? AND hora_inicio = ?;`, fecha, turno, asignacionID, horaInicio)
	return err
}

// DeleteParosFechaTurno elimina los paros (paros_maquina y registros_paros) de una fecha y turno.
func (r *Repository) DeleteParosFechaTurno(ctx context.Context, fecha, turno string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM registros_paros WHERE asignacion_id IN (SELECT id FROM asignaciones_turno WHERE fecha = ? AND turno = ?);`, fecha, turno); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM paros_maquina WHERE fecha = ? AND turno = ?;`, fecha, turno)
	return err
}

// SearchConfirmacionesSAP consulta confirmaciones_sap con filtros y paginación (50 por página por defecto).
func (r *Repository) SearchConfirmacionesSAP(ctx context.Context, f models.ConfirmacionSAPFiltro) (models.ConfirmacionesSAPPage, error) {
	pageSize := f.PageSize
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 50
	}
	page := f.Page
	if page < 1 {
		page = 1
	}

	var conds []string
	var args []any
	if s := strings.TrimSpace(f.FechaInicio); s != "" {
		conds = append(conds, "c.fecha >= ?")
		args = append(args, s)
	}
	if s := strings.TrimSpace(f.FechaFin); s != "" {
		conds = append(conds, "c.fecha <= ?")
		args = append(args, s)
	}
	if s := strings.TrimSpace(f.Turno); s != "" {
		conds = append(conds, "c.turno = ?")
		args = append(args, s)
	}
	if s := strings.TrimSpace(f.Proceso); s != "" {
		conds = append(conds, "c.proceso = ?")
		args = append(args, s)
	}
	if s := strings.TrimSpace(f.Bloque); s != "" {
		conds = append(conds, "c.bloque_horario = ?")
		args = append(args, s)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		conds = append(conds, `(c.operador_numero LIKE ? OR COALESCE(o.nombre, '') LIKE ? OR c.conf_no LIKE ? OR c.work_ctr LIKE ? OR c.material LIKE ? OR c.descripcion LIKE ?)`)
		args = append(args, like, like, like, like, like, like)
	}

	whereSQL := ""
	if len(conds) > 0 {
		whereSQL = " WHERE " + strings.Join(conds, " AND ")
	}

	res := models.ConfirmacionesSAPPage{
		Page:     page,
		PageSize: pageSize,
	}

	const joinSQL = `FROM confirmaciones_sap c LEFT JOIN operadores o ON o.numero_empleado = c.operador_numero`
	aggQ := `SELECT COUNT(*), COALESCE(SUM(c.pz_ok), 0), COALESCE(SUM(c.pz_scrap), 0), COALESCE(SUM(c.minutos_estandar), 0), COALESCE(SUM(c.kg), 0) ` + joinSQL + whereSQL + `;`
	if err := r.db.QueryRowContext(ctx, aggQ, args...).Scan(
		&res.Total, &res.TotalPzOK, &res.TotalScrap, &res.TotalMinEst, &res.TotalKG,
	); err != nil {
		return res, fmt.Errorf("contando confirmaciones_sap: %w", err)
	}

	if res.Total == 0 {
		res.TotalPages = 1
		res.Page = 1
		return res, nil
	}

	res.TotalPages = (res.Total + pageSize - 1) / pageSize
	if res.Page > res.TotalPages {
		res.Page = res.TotalPages
	}
	offset := (res.Page - 1) * pageSize
	res.StartRow = offset + 1
	res.EndRow = offset + pageSize
	if res.EndRow > res.Total {
		res.EndRow = res.Total
	}

	listQ := `
SELECT
	c.id, c.conf_no, c.counter, c.fecha, c.turno, c.hora_local, c.bloque_horario,
	c.proceso, c.work_ctr, c.material, c.descripcion, c.operador_numero,
	c.pz_ok, c.pz_scrap, c.brands, c.minutos_estandar, c.kg, c.created_at,
	COALESCE(o.nombre, '')
` + joinSQL + whereSQL + ` ORDER BY c.fecha DESC, c.hora_local DESC, c.id DESC LIMIT ? OFFSET ?;`

	listArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := r.db.QueryContext(ctx, listQ, listArgs...)
	if err != nil {
		return res, fmt.Errorf("listando confirmaciones_sap paginadas: %w", err)
	}
	defer rows.Close()

	res.Rows = make([]models.ConfirmacionSAPRow, 0, pageSize)
	for rows.Next() {
		var row models.ConfirmacionSAPRow
		if err := rows.Scan(
			&row.ID, &row.ConfNo, &row.Counter, &row.Fecha, &row.Turno, &row.HoraLocal, &row.BloqueHorario,
			&row.Proceso, &row.WorkCtr, &row.Material, &row.Descripcion, &row.OperadorNumero,
			&row.PzOK, &row.PzScrap, &row.Brands, &row.MinutosEstandar, &row.KG, &row.CreatedAt,
			&row.OperadorNombre,
		); err != nil {
			return res, fmt.Errorf("escaneando fila confirmacion_sap: %w", err)
		}
		res.Rows = append(res.Rows, row)
	}
	return res, rows.Err()
}
