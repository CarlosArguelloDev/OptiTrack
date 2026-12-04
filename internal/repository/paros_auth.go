package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"optitrack/internal/models"
)

// CountUsuarios devuelve el número total de usuarios registrados.
func (r *Repository) CountUsuarios(ctx context.Context) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usuarios;`).Scan(&n); err != nil {
		return 0, fmt.Errorf("contando usuarios: %w", err)
	}
	return n, nil
}

// CreateUsuario registra una nueva cuenta de Mantenimiento o Líder.
func (r *Repository) CreateUsuario(ctx context.Context, u models.Usuario) error {
	act := 0
	if u.Activo {
		act = 1
	}
	const q = `
INSERT INTO usuarios (username, nombre, rol, password_hash, activo)
VALUES (?, ?, ?, ?, ?);`
	if _, err := r.db.ExecContext(ctx, q, u.Username, u.Nombre, u.Rol, u.PasswordHash, act); err != nil {
		return fmt.Errorf("creando usuario %q: %w", u.Username, err)
	}
	return nil
}

// GetUsuarioByUsername obtiene un usuario por su nombre de usuario.
func (r *Repository) GetUsuarioByUsername(ctx context.Context, username string) (models.Usuario, error) {
	const q = `
SELECT id, username, nombre, rol, password_hash, activo, created_at
FROM usuarios
WHERE username = ? AND activo = 1;`
	var u models.Usuario
	var actInt int
	err := r.db.QueryRowContext(ctx, q, username).Scan(
		&u.ID, &u.Username, &u.Nombre, &u.Rol, &u.PasswordHash, &actInt, &u.CreatedAt,
	)
	if err != nil {
		return u, err
	}
	u.Activo = actInt == 1
	return u, nil
}

// ListUsuarios devuelve todas las cuentas registradas ordenadas por rol y nombre.
func (r *Repository) ListUsuarios(ctx context.Context) ([]models.Usuario, error) {
	const q = `
SELECT id, username, nombre, rol, activo, created_at
FROM usuarios
ORDER BY rol ASC, nombre ASC;`
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("listando usuarios: %w", err)
	}
	defer rows.Close()

	var out []models.Usuario
	for rows.Next() {
		var u models.Usuario
		var actInt int
		if err := rows.Scan(&u.ID, &u.Username, &u.Nombre, &u.Rol, &actInt, &u.CreatedAt); err != nil {
			return nil, fmt.Errorf("escaneando usuario: %w", err)
		}
		u.Activo = actInt == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteUsuario elimina una cuenta de usuario por ID.
func (r *Repository) DeleteUsuario(ctx context.Context, id int64) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM usuarios WHERE id = ?;`, id); err != nil {
		return fmt.Errorf("eliminando usuario %d: %w", id, err)
	}
	return nil
}

// CreateSesion guarda un token de sesión con fecha de expiración.
func (r *Repository) CreateSesion(ctx context.Context, token string, usuarioID int64, expiresAt time.Time) error {
	const q = `INSERT INTO sesiones (token, usuario_id, expires_at) VALUES (?, ?, ?);`
	if _, err := r.db.ExecContext(ctx, q, token, usuarioID, expiresAt.UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("creando sesión: %w", err)
	}
	return nil
}

// GetUsuarioBySessionToken busca una sesión vigente y devuelve el usuario asociado, o nil si no existe/expiró.
func (r *Repository) GetUsuarioBySessionToken(ctx context.Context, token string) (*models.Usuario, error) {
	if token == "" {
		return nil, nil
	}
	const q = `
SELECT u.id, u.username, u.nombre, u.rol, u.activo, u.created_at, s.expires_at
FROM sesiones s
JOIN usuarios u ON u.id = s.usuario_id
WHERE s.token = ? AND u.activo = 1;`
	var u models.Usuario
	var actInt int
	var expStr string
	err := r.db.QueryRowContext(ctx, q, token).Scan(
		&u.ID, &u.Username, &u.Nombre, &u.Rol, &actInt, &u.CreatedAt, &expStr,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("consultando sesión: %w", err)
	}
	exp, err := time.Parse(time.RFC3339, expStr)
	if err != nil || time.Now().UTC().After(exp) {
		_ = r.DeleteSesion(ctx, token)
		return nil, nil
	}
	u.Activo = actInt == 1
	return &u, nil
}

// DeleteSesion elimina un token de sesión.
func (r *Repository) DeleteSesion(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sesiones WHERE token = ?;`, token); err != nil {
		return fmt.Errorf("eliminando sesión: %w", err)
	}
	return nil
}

const selectParoMaquinaCols = `
SELECT
	pm.id, pm.fecha, pm.turno, pm.maquina_id, COALESCE(m.nombre, ''), COALESCE(m.proceso, ''),
	COALESCE(pm.asignacion_id, 0), pm.operador_nombre, pm.operador_num_empleado,
	pm.estado, pm.categoria_paro, pm.porcentaje_funcionamiento,
	pm.hora_inicio, pm.hora_atencion, pm.atendido_por, pm.atendido_por_rol,
	pm.remediacion, pm.hora_fin, pm.minutos, pm.created_at
FROM paros_maquina pm
LEFT JOIN maquinas m ON m.id = pm.maquina_id`

func scanParoMaquina(scan func(dest ...any) error) (models.ParoMaquina, error) {
	var p models.ParoMaquina
	err := scan(
		&p.ID, &p.Fecha, &p.Turno, &p.MaquinaID, &p.MaquinaNombre, &p.MaquinaProceso,
		&p.AsignacionID, &p.OperadorNombre, &p.OperadorNumEmpleado,
		&p.Estado, &p.CategoriaParo, &p.PorcentajeFuncionamiento,
		&p.HoraInicio, &p.HoraAtencion, &p.AtendidoPor, &p.AtendidoPorRol,
		&p.Remediacion, &p.HoraFin, &p.Minutos, &p.CreatedAt,
	)
	return p, err
}

// GetParoActivoPorMaquina devuelve el paro activo ('reportado' o 'en_atencion') de una máquina, o nil si está operando.
func (r *Repository) GetParoActivoPorMaquina(ctx context.Context, maquinaID int64) (*models.ParoMaquina, error) {
	q := selectParoMaquinaCols + `
WHERE pm.maquina_id = ? AND pm.estado IN ('reportado', 'en_atencion')
ORDER BY pm.id DESC
LIMIT 1;`
	p, err := scanParoMaquina(r.db.QueryRowContext(ctx, q, maquinaID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("consultando paro activo maquina %d: %w", maquinaID, err)
	}
	return &p, nil
}

// GetParoMaquinaPorID devuelve un paro de máquina por su ID.
func (r *Repository) GetParoMaquinaPorID(ctx context.Context, id int64) (models.ParoMaquina, error) {
	q := selectParoMaquinaCols + ` WHERE pm.id = ?;`
	p, err := scanParoMaquina(r.db.QueryRowContext(ctx, q, id).Scan)
	if err != nil {
		return p, fmt.Errorf("consultando paro_maquina %d: %w", id, err)
	}
	return p, nil
}

// CreateParoMaquina registra un nuevo paro en etapa 1 ('reportado') y devuelve su ID.
func (r *Repository) CreateParoMaquina(ctx context.Context, p models.ParoMaquina) (int64, error) {
	var asigVal any
	if p.AsignacionID > 0 {
		asigVal = p.AsignacionID
	}
	if p.Estado == "" {
		p.Estado = "reportado"
	}
	const q = `
INSERT INTO paros_maquina (
	fecha, turno, maquina_id, asignacion_id, operador_nombre, operador_num_empleado,
	estado, categoria_paro, porcentaje_funcionamiento, hora_inicio
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`
	res, err := r.db.ExecContext(ctx, q,
		p.Fecha, p.Turno, p.MaquinaID, asigVal, p.OperadorNombre, p.OperadorNumEmpleado,
		p.Estado, p.CategoriaParo, p.PorcentajeFuncionamiento, p.HoraInicio,
	)
	if err != nil {
		return 0, fmt.Errorf("creando paro_maquina: %w", err)
	}
	return res.LastInsertId()
}

// UpdateParoOperador actualiza el tipo de paro y el % de funcionamiento en un paro activo.
func (r *Repository) UpdateParoOperador(ctx context.Context, id int64, categoria string, pct int) error {
	const q = `
UPDATE paros_maquina
SET categoria_paro = ?, porcentaje_funcionamiento = ?
WHERE id = ? AND estado IN ('reportado', 'en_atencion');`
	if _, err := r.db.ExecContext(ctx, q, categoria, pct, id); err != nil {
		return fmt.Errorf("actualizando paro_maquina %d: %w", id, err)
	}
	return nil
}

// IniciarAtencionParo pasa un paro de 'reportado' a 'en_atencion' registrando hora y responsable.
func (r *Repository) IniciarAtencionParo(ctx context.Context, id int64, horaAtencion, atendidoPor, atendidoPorRol string) error {
	const q = `
UPDATE paros_maquina
SET estado = 'en_atencion', hora_atencion = ?, atendido_por = ?, atendido_por_rol = ?
WHERE id = ? AND estado = 'reportado';`
	if _, err := r.db.ExecContext(ctx, q, horaAtencion, atendidoPor, atendidoPorRol, id); err != nil {
		return fmt.Errorf("iniciando atención de paro %d: %w", id, err)
	}
	return nil
}

// CerrarParoMaquina cierra un paro como 'resuelto' guardando remediación, categoría, % funcionamiento, hora fin y minutos.
func (r *Repository) CerrarParoMaquina(ctx context.Context, id int64, categoria string, pct int, remediacion, horaFin string, minutos int) error {
	const q = `
UPDATE paros_maquina
SET estado = 'resuelto',
	categoria_paro = ?,
	porcentaje_funcionamiento = ?,
	remediacion = ?,
	hora_fin = ?,
	minutos = ?
WHERE id = ?;`
	if _, err := r.db.ExecContext(ctx, q, categoria, pct, remediacion, horaFin, minutos, id); err != nil {
		return fmt.Errorf("cerrando paro_maquina %d: %w", id, err)
	}
	return nil
}

// ListParosMaquina lista los paros de una fecha y turno (activos primero, luego más recientes).
func (r *Repository) ListParosMaquina(ctx context.Context, fecha, turno string, maquinaID int64) ([]models.ParoMaquina, error) {
	q := selectParoMaquinaCols + ` WHERE pm.fecha = ? AND pm.turno = ?`
	args := []any{fecha, turno}
	if maquinaID > 0 {
		q += ` AND pm.maquina_id = ?`
		args = append(args, maquinaID)
	}
	q += `
ORDER BY
	CASE pm.estado WHEN 'reportado' THEN 0 WHEN 'en_atencion' THEN 1 ELSE 2 END ASC,
	pm.id DESC;`

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("listando paros_maquina: %w", err)
	}
	defer rows.Close()

	var out []models.ParoMaquina
	for rows.Next() {
		p, err := scanParoMaquina(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("escaneando paro_maquina: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteParoMaquina elimina un registro de paros_maquina por ID.
func (r *Repository) DeleteParoMaquina(ctx context.Context, id int64) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM paros_maquina WHERE id = ?;`, id); err != nil {
		return fmt.Errorf("eliminando paro_maquina %d: %w", id, err)
	}
	return nil
}

// ListParosAbiertos devuelve todos los paros en estado 'reportado' o 'en_atencion'.
func (r *Repository) ListParosAbiertos(ctx context.Context) ([]models.ParoMaquina, error) {
	q := selectParoMaquinaCols + ` WHERE pm.estado IN ('reportado', 'en_atencion') ORDER BY pm.id ASC;`
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("listando paros abiertos: %w", err)
	}
	defer rows.Close()

	var out []models.ParoMaquina
	for rows.Next() {
		p, err := scanParoMaquina(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("escaneando paro abierto: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MarcarParoNoResuelto cierra un paro al fin de turno como 'no_resuelto' con los minutos efectivos del turno.
func (r *Repository) MarcarParoNoResuelto(ctx context.Context, id int64, horaFin string, minutos int) error {
	const q = `
UPDATE paros_maquina SET
	estado = 'no_resuelto',
	hora_fin = ?,
	minutos = ?
WHERE id = ?;`
	if _, err := r.db.ExecContext(ctx, q, horaFin, minutos, id); err != nil {
		return fmt.Errorf("marcando paro no_resuelto %d: %w", id, err)
	}
	return nil
}
