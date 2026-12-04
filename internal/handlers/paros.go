package handlers

import (
	"context"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"optitrack/internal/kpi"
	"optitrack/internal/models"
	"optitrack/internal/repository"
)

// ParosHandler atiende el módulo de Paros Técnicos (flujo Andon de 3 etapas), Escáner QR y etiquetas QR.
type ParosHandler struct {
	repo *repository.Repository
	tmpl *template.Template
}

// NewParosHandler construye el handler de paros técnicos reutilizando las plantillas compartidas.
func NewParosHandler(repo *repository.Repository, tmpl *template.Template) *ParosHandler {
	return &ParosHandler{repo: repo, tmpl: tmpl}
}

type parosViewData struct {
	Fecha             string
	Turno             string
	FiltroQuery       string
	FiltroMaquinaID   int64
	Paros             []models.ParoMaquina
	Maquinas          []models.Maquina
	TotalActivos      int
	TotalParos        int
	TotalMinutos      int
	MaquinasAfectadas int
	MensajeFlash      string
	CurrentUser       *models.Usuario
}

type paroMaquinaViewData struct {
	Fecha          string
	Turno          string
	Maquina        models.Maquina
	ParoActivo     *models.ParoMaquina
	Asignaciones   []models.AsignacionDetalle
	CategoriasParo []models.CategoriaParoOption
	Historial      []models.ParoMaquina
	MensajeFlash   string
	ErrorMsg       string
	CurrentUser    *models.Usuario
}

func turnoActual(now time.Time) string {
	h := now.Hour()
	switch {
	case h >= 6 && h < 15:
		return "1er"
	case h >= 15:
		return "2do"
	default:
		return "3er"
	}
}

func turnoWindow(fecha, turno string) (start, end time.Time, nextFecha, nextTurno string, ok bool) {
	d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(fecha), time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, "", "", false
	}
	switch turno {
	case "1er":
		start = time.Date(d.Year(), d.Month(), d.Day(), 6, 0, 0, 0, time.Local)
		end = start.Add(9 * time.Hour)
		nextFecha = fecha
		nextTurno = "2do"
	case "2do":
		start = time.Date(d.Year(), d.Month(), d.Day(), 15, 0, 0, 0, time.Local)
		end = start.Add(9 * time.Hour)
		nextFecha = end.Format("2006-01-02")
		nextTurno = "3er"
	case "3er":
		start = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local)
		end = start.Add(6 * time.Hour)
		nextFecha = fecha
		nextTurno = "1er"
	default:
		return time.Time{}, time.Time{}, "", "", false
	}
	return start, end, nextFecha, nextTurno, true
}

// RolloverParosVencidos cierra como 'no_resuelto' los paros abiertos cuyo turno ya terminó,
// descuenta solo los minutos hasta el fin de turno (ajustados por %) y abre un paro nuevo
// sin operador para el siguiente turno.
func (h *ParosHandler) RolloverParosVencidos(ctx context.Context, now time.Time) error {
	abiertos, err := h.repo.ListParosAbiertos(ctx)
	if err != nil {
		return err
	}
	for _, p := range abiertos {
		shiftStart, shiftEnd, nextFecha, nextTurno, ok := turnoWindow(p.Fecha, p.Turno)
		if !ok || now.Before(shiftEnd) {
			continue
		}
		startTime, err := time.ParseInLocation("2006-01-02 15:04:05", p.HoraInicio, time.Local)
		if err != nil {
			startTime = shiftStart
		}
		if startTime.Before(shiftStart) {
			startTime = shiftStart
		}
		rawMin := int(math.Round(shiftEnd.Sub(startTime).Minutes()))
		if rawMin < 0 {
			rawMin = 0
		}
		maxTurnMin := kpi.DuracionTurnoMinutos(p.Turno)
		if rawMin > maxTurnMin {
			rawMin = maxTurnMin
		}
		effMin := int(math.Round(float64(rawMin) * float64(100-p.PorcentajeFuncionamiento) / 100.0))
		if effMin < 0 {
			effMin = 0
		}
		endStr := shiftEnd.Format("2006-01-02 15:04:05")
		if err := h.repo.MarcarParoNoResuelto(ctx, p.ID, endStr, effMin); err != nil {
			return err
		}
		if p.AsignacionID > 0 && effMin > 0 {
			cat := strings.TrimSpace(p.CategoriaParo)
			if cat == "" {
				cat = "Ajustes de Maquina"
			}
			_ = h.repo.InsertRegistroParo(ctx, models.RegistroParo{
				AsignacionID:  p.AsignacionID,
				BloqueHorario: bloqueActual(shiftEnd.Add(-1*time.Minute), p.Turno),
				CategoriaParo: cat,
				EsJustificado: kpi.EsParoJustificado(cat),
				Minutos:       effMin,
				Comentarios:   "Paro no resuelto al cierre de turno",
			})
		}

		// Abrir continuación en el siguiente turno (sin operador asignado), evitando duplicados.
		if active, _ := h.repo.GetParoActivoPorMaquina(ctx, p.MaquinaID); active == nil {
			_, _ = h.repo.CreateParoMaquina(ctx, models.ParoMaquina{
				Fecha:                    nextFecha,
				Turno:                    nextTurno,
				MaquinaID:                p.MaquinaID,
				AsignacionID:             0,
				OperadorNombre:           "",
				OperadorNumEmpleado:      "",
				Estado:                   "reportado",
				CategoriaParo:            p.CategoriaParo,
				PorcentajeFuncionamiento: p.PorcentajeFuncionamiento,
				HoraInicio:               endStr,
			})
		}
	}
	return nil
}

func bloqueActual(now time.Time, turno string) string {
	bloques := kpi.BloquesTurno(turno, "60m")
	if len(bloques) == 0 {
		return ""
	}
	prefix := fmt.Sprintf("%02d:00-", now.Hour())
	for _, b := range bloques {
		if strings.HasPrefix(b, prefix) {
			return b
		}
	}
	return bloques[0]
}

func isValidPct(pct int) bool {
	return pct == 0 || pct == 25 || pct == 50 || pct == 75 || pct == 100
}

func (h *ParosHandler) parseFechaTurno(r *http.Request) (string, string) {
	now := time.Now()
	fecha := strings.TrimSpace(r.FormValue("fecha"))
	if fecha == "" {
		fecha = strings.TrimSpace(r.URL.Query().Get("fecha"))
	}
	if fecha == "" {
		fecha = now.Format("2006-01-02")
	}
	turno := strings.TrimSpace(r.FormValue("turno"))
	if turno == "" {
		turno = strings.TrimSpace(r.URL.Query().Get("turno"))
	}
	if turno != "1er" && turno != "2do" && turno != "3er" {
		turno = turnoActual(now)
	}
	return fecha, turno
}

func (h *ParosHandler) buildParosViewData(ctx context.Context, user *models.Usuario, fecha, turno, q string, maquinaID int64, flash string) (parosViewData, error) {
	paros, err := h.repo.ListParosMaquina(ctx, fecha, turno, maquinaID)
	if err != nil {
		return parosViewData{}, err
	}
	maquinas, err := h.repo.ListMaquinas(ctx)
	if err != nil {
		return parosViewData{}, err
	}

	ql := strings.ToLower(strings.TrimSpace(q))
	filtered := make([]models.ParoMaquina, 0, len(paros))
	maqSet := make(map[int64]struct{})
	var totMin, totActivos int
	for _, p := range paros {
		if ql != "" {
			haystack := strings.ToLower(p.MaquinaNombre + " " + p.OperadorNombre + " " + p.OperadorNumEmpleado + " " + p.CategoriaParo + " " + p.AtendidoPor + " " + p.Remediacion + " " + p.Estado)
			if !strings.Contains(haystack, ql) {
				continue
			}
		}
		filtered = append(filtered, p)
		totMin += p.Minutos
		if p.Estado != "resuelto" {
			totActivos++
		}
		if p.MaquinaID > 0 {
			maqSet[p.MaquinaID] = struct{}{}
		}
	}

	return parosViewData{
		Fecha:             fecha,
		Turno:             turno,
		FiltroQuery:       q,
		FiltroMaquinaID:   maquinaID,
		Paros:             filtered,
		Maquinas:          maquinas,
		TotalActivos:      totActivos,
		TotalParos:        len(filtered),
		TotalMinutos:      totMin,
		MaquinasAfectadas: len(maqSet),
		MensajeFlash:      flash,
		CurrentUser:       user,
	}, nil
}

func (h *ParosHandler) buildParoMaquinaViewData(ctx context.Context, user *models.Usuario, fecha, turno string, maq models.Maquina, paro *models.ParoMaquina, flash, errMsg string) (paroMaquinaViewData, error) {
	asigs, err := h.repo.GetAsignacionesConDetalles(ctx, fecha, turno)
	if err != nil {
		return paroMaquinaViewData{}, err
	}
	var asignadas []models.AsignacionDetalle
	for _, a := range asigs {
		if a.MaquinaID == maq.ID {
			asignadas = append(asignadas, a)
		}
	}
	historial, err := h.repo.ListParosMaquina(ctx, fecha, turno, maq.ID)
	if err != nil {
		return paroMaquinaViewData{}, err
	}
	return paroMaquinaViewData{
		Fecha:          fecha,
		Turno:          turno,
		Maquina:        maq,
		ParoActivo:     paro,
		Asignaciones:   asignadas,
		CategoriasParo: kpi.CategoriasParo,
		Historial:      historial,
		MensajeFlash:   flash,
		ErrorMsg:       errMsg,
		CurrentUser:    user,
	}, nil
}

// ServeParos renderiza el tablero de paros técnicos (solo Mantenimiento o Líder).
func (h *ParosHandler) ServeParos(w http.ResponseWriter, r *http.Request) {
	_ = h.RolloverParosVencidos(r.Context(), time.Now())
	fecha, turno := h.parseFechaTurno(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	maqID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("maquina_id")), 10, 64)
	user := CurrentUser(r)

	data, err := h.buildParosViewData(r.Context(), user, fecha, turno, q, maqID, "")
	if err != nil {
		http.Error(w, "Error cargando paros técnicos: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "paros-list-container" {
		if err := h.tmpl.ExecuteTemplate(w, "paros_list.html", data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "paros.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ServeParoMaquina ejecuta el flujo Andon de 3 etapas al escanear el QR de una máquina:
// - Operador (sin login): abre paro automático ('reportado') con hora actual si no existe uno activo.
// - Mantenimiento / Líder: NO abre paro si está operando; si está 'reportado', pasa automáticamente a 'en_atencion'.
func (h *ParosHandler) ServeParoMaquina(w http.ResponseWriter, r *http.Request) {
	_ = h.RolloverParosVencidos(r.Context(), time.Now())
	maqID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || maqID <= 0 {
		http.Error(w, "ID de máquina inválido", http.StatusBadRequest)
		return
	}
	maq, err := h.repo.GetMaquinaPorID(r.Context(), maqID)
	if err != nil {
		http.Error(w, "Máquina no encontrada: "+err.Error(), http.StatusNotFound)
		return
	}

	fecha, turno := h.parseFechaTurno(r)
	user := CurrentUser(r)
	now := time.Now()
	nowStr := now.Format("2006-01-02 15:04:05")

	paro, err := h.repo.GetParoActivoPorMaquina(r.Context(), maqID)
	if err != nil {
		http.Error(w, "Error consultando estado de máquina: "+err.Error(), http.StatusInternalServerError)
		return
	}

	flash := ""
	if user == nil {
		// Operador: si la máquina no está en paro activo, entra en paro automáticamente.
		if paro == nil {
			var asigID int64
			var opNombre, opNum string
			if asigs, err := h.repo.GetAsignacionesConDetalles(r.Context(), fecha, turno); err == nil {
				for _, a := range asigs {
					if a.MaquinaID == maqID {
						asigID = a.ID
						opNombre = a.OperadorNombre
						opNum = a.OperadorNumero
						break
					}
				}
			}
			newParo := models.ParoMaquina{
				Fecha:                    fecha,
				Turno:                    turno,
				MaquinaID:                maqID,
				AsignacionID:             asigID,
				OperadorNombre:           opNombre,
				OperadorNumEmpleado:      opNum,
				Estado:                   "reportado",
				PorcentajeFuncionamiento: 0,
				HoraInicio:               nowStr,
			}
			newID, err := h.repo.CreateParoMaquina(r.Context(), newParo)
			if err != nil {
				http.Error(w, "Error registrando paro automático: "+err.Error(), http.StatusInternalServerError)
				return
			}
			loaded, err := h.repo.GetParoMaquinaPorID(r.Context(), newID)
			if err == nil {
				paro = &loaded
			}
			flash = "Paro iniciado automáticamente a las " + now.Format("15:04:05") + "."
		}
	} else {
		// Mantenimiento o Líder: si está en 'reportado' (y no viene de apertura manual ?nuevo=1), iniciar atención.
		if paro != nil && paro.Estado == "reportado" && r.URL.Query().Get("nuevo") != "1" {
			if err := h.repo.IniciarAtencionParo(r.Context(), paro.ID, nowStr, user.Nombre, user.Rol); err != nil {
				http.Error(w, "Error iniciando atención: "+err.Error(), http.StatusInternalServerError)
				return
			}
			loaded, err := h.repo.GetParoMaquinaPorID(r.Context(), paro.ID)
			if err == nil {
				paro = &loaded
			}
			flash = "Atención iniciada por " + user.Nombre + " a las " + now.Format("15:04:05") + "."
		}
	}

	data, err := h.buildParoMaquinaViewData(r.Context(), user, fecha, turno, maq, paro, flash, "")
	if err != nil {
		http.Error(w, "Error cargando vista de máquina: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "paro_maquina.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// AbrirParoManual permite a Mantenimiento, Líder, Jefe o Admin abrir un paro técnico desde el botón Registrar Paro.
func (h *ParosHandler) AbrirParoManual(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	maqID, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("maquina_id")), 10, 64)
	if err != nil || maqID <= 0 {
		http.Error(w, "Selecciona una máquina válida", http.StatusBadRequest)
		return
	}
	if _, err := h.repo.GetMaquinaPorID(r.Context(), maqID); err != nil {
		http.Error(w, "Máquina no encontrada", http.StatusNotFound)
		return
	}

	_ = h.RolloverParosVencidos(r.Context(), time.Now())
	fecha, turno := h.parseFechaTurno(r)
	paro, err := h.repo.GetParoActivoPorMaquina(r.Context(), maqID)
	if err != nil {
		http.Error(w, "Error consultando paro activo: "+err.Error(), http.StatusInternalServerError)
		return
	}

	if paro == nil {
		var asigID int64
		var opNombre, opNum string
		if asigs, err := h.repo.GetAsignacionesConDetalles(r.Context(), fecha, turno); err == nil {
			for _, a := range asigs {
				if a.MaquinaID == maqID {
					asigID = a.ID
					opNombre = a.OperadorNombre
					opNum = a.OperadorNumero
					break
				}
			}
		}
		nowStr := time.Now().Format("2006-01-02 15:04:05")
		if _, err := h.repo.CreateParoMaquina(r.Context(), models.ParoMaquina{
			Fecha:                    fecha,
			Turno:                    turno,
			MaquinaID:                maqID,
			AsignacionID:             asigID,
			OperadorNombre:           opNombre,
			OperadorNumEmpleado:      opNum,
			Estado:                   "reportado",
			PorcentajeFuncionamiento: 0,
			HoraInicio:               nowStr,
		}); err != nil {
			http.Error(w, "Error abriendo paro técnico: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	http.Redirect(w, r, fmt.Sprintf("/paros/maquina/%d?fecha=%s&turno=%s&nuevo=1", maqID, fecha, turno), http.StatusSeeOther)
}

// ActualizarParoOperador guarda el tipo de paro y % de funcionamiento (25/50/75/100) en un paro activo.
func (h *ParosHandler) ActualizarParoOperador(w http.ResponseWriter, r *http.Request) {
	paroID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || paroID <= 0 {
		http.Error(w, "ID de paro inválido", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}

	paro, err := h.repo.GetParoMaquinaPorID(r.Context(), paroID)
	if err != nil {
		http.Error(w, "Paro no encontrado", http.StatusNotFound)
		return
	}
	maq, err := h.repo.GetMaquinaPorID(r.Context(), paro.MaquinaID)
	if err != nil {
		http.Error(w, "Máquina no encontrada", http.StatusNotFound)
		return
	}

	categoria := strings.TrimSpace(r.FormValue("categoria_paro"))
	pct, errPct := strconv.Atoi(strings.TrimSpace(r.FormValue("porcentaje_funcionamiento")))
	user := CurrentUser(r)

	if errPct != nil || !isValidPct(pct) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		if r.Header.Get("HX-Request") == "true" {
			_, _ = w.Write([]byte(`<span class="text-xs font-semibold text-[#E31E24]">Selecciona un % válido (0, 25, 50, 75 o 100).</span>`))
			return
		}
		data, _ := h.buildParoMaquinaViewData(r.Context(), user, paro.Fecha, paro.Turno, maq, &paro, "", "Selecciona un % válido (0, 25, 50, 75 o 100).")
		_ = h.tmpl.ExecuteTemplate(w, "paro_maquina.html", data)
		return
	}

	if err := h.repo.UpdateParoOperador(r.Context(), paroID, categoria, pct); err != nil {
		http.Error(w, "Error actualizando paro: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<span class="inline-flex items-center gap-1 text-xs font-semibold text-emerald-700">✓ Guardado automáticamente</span>`))
		return
	}
	updated, err := h.repo.GetParoMaquinaPorID(r.Context(), paroID)
	if err == nil {
		paro = updated
	}
	data, err := h.buildParoMaquinaViewData(r.Context(), user, paro.Fecha, paro.Turno, maq, &paro, "Tipo de paro y % de funcionamiento guardados.", "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.tmpl.ExecuteTemplate(w, "paro_maquina.html", data)
}

// CerrarParo finaliza el paro técnico (solo Mantenimiento o Líder), guardando remediación, hora fin y minutos totales.
func (h *ParosHandler) CerrarParo(w http.ResponseWriter, r *http.Request) {
	paroID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || paroID <= 0 {
		http.Error(w, "ID de paro inválido", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}

	paro, err := h.repo.GetParoMaquinaPorID(r.Context(), paroID)
	if err != nil {
		http.Error(w, "Paro no encontrado", http.StatusNotFound)
		return
	}
	maq, err := h.repo.GetMaquinaPorID(r.Context(), paro.MaquinaID)
	if err != nil {
		http.Error(w, "Máquina no encontrada", http.StatusNotFound)
		return
	}

	user := CurrentUser(r)
	categoria := strings.TrimSpace(r.FormValue("categoria_paro"))
	if categoria == "" {
		categoria = paro.CategoriaParo
	}
	pctStr := strings.TrimSpace(r.FormValue("porcentaje_funcionamiento"))
	pct, errPct := strconv.Atoi(pctStr)
	if pctStr == "" {
		pct = paro.PorcentajeFuncionamiento
		errPct = nil
	}
	remediacion := strings.TrimSpace(r.FormValue("remediacion"))

	if categoria == "" || errPct != nil || !isValidPct(pct) || remediacion == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		data, _ := h.buildParoMaquinaViewData(r.Context(), user, paro.Fecha, paro.Turno, maq, &paro, "", "Completa el tipo de paro, % de funcionamiento y la remediación antes de cerrar.")
		_ = h.tmpl.ExecuteTemplate(w, "paro_maquina.html", data)
		return
	}

	now := time.Now()
	nowStr := now.Format("2006-01-02 15:04:05")
	rawMin := 1
	if start, err := time.ParseInLocation("2006-01-02 15:04:05", paro.HoraInicio, time.Local); err == nil {
		if m := int(math.Round(now.Sub(start).Minutes())); m > 1 {
			rawMin = m
		}
	}
	// Aplicar % de funcionamiento: si trabajó al 50% durante 10 min, solo se descuentan 5 min.
	minutos := int(math.Round(float64(rawMin) * float64(100-pct) / 100.0))
	if minutos < 0 {
		minutos = 0
	}

	if err := h.repo.CerrarParoMaquina(r.Context(), paroID, categoria, pct, remediacion, nowStr, minutos); err != nil {
		http.Error(w, "Error cerrando paro: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Sincronizar con registros_paros para que el OEE del tablero refleje el tiempo muerto resuelto.
	if paro.AsignacionID > 0 && minutos > 0 {
		_ = h.repo.InsertRegistroParo(r.Context(), models.RegistroParo{
			AsignacionID:  paro.AsignacionID,
			BloqueHorario: bloqueActual(now, paro.Turno),
			CategoriaParo: categoria,
			EsJustificado: kpi.EsParoJustificado(categoria),
			Minutos:       minutos,
			Comentarios:   remediacion,
		})
	}

	data, err := h.buildParoMaquinaViewData(r.Context(), user, paro.Fecha, paro.Turno, maq, nil, fmt.Sprintf("Paro resuelto y cerrado (%d min).", minutos), "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.tmpl.ExecuteTemplate(w, "paro_maquina.html", data)
}

// EliminarParo elimina un registro de paro técnico y re-renderiza la tabla (solo Mantenimiento o Líder).
func (h *ParosHandler) EliminarParo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID de paro inválido", http.StatusBadRequest)
		return
	}
	if err := h.repo.DeleteParoMaquina(r.Context(), id); err != nil {
		http.Error(w, "Error eliminando paro: "+err.Error(), http.StatusInternalServerError)
		return
	}

	fecha, turno := h.parseFechaTurno(r)
	maqID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("maquina_id")), 10, 64)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	user := CurrentUser(r)

	data, err := h.buildParosViewData(r.Context(), user, fecha, turno, q, maqID, "Paro eliminado.")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "paros_list.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ServeMaquinasQRs renderiza la hoja imprimible de códigos QR (1/4 de página por máquina o todas).
func (h *ParosHandler) ServeMaquinasQRs(w http.ResponseWriter, r *http.Request) {
	var maquinas []models.Maquina
	singleMachine := false
	if maqIDStr := strings.TrimSpace(r.URL.Query().Get("maquina_id")); maqIDStr != "" {
		maqID, err := strconv.ParseInt(maqIDStr, 10, 64)
		if err != nil || maqID <= 0 {
			http.Error(w, "ID de máquina inválido", http.StatusBadRequest)
			return
		}
		maq, err := h.repo.GetMaquinaPorID(r.Context(), maqID)
		if err != nil {
			http.Error(w, "Máquina no encontrada", http.StatusNotFound)
			return
		}
		maquinas = []models.Maquina{maq}
		singleMachine = true
	} else {
		var err error
		maquinas, err = h.repo.ListMaquinas(r.Context())
		if err != nil {
			http.Error(w, "Error cargando máquinas: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	autoPrint := r.URL.Query().Get("print") == "1"
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "paros_qrs.html", struct {
		Maquinas      []models.Maquina
		CurrentUser   *models.Usuario
		SingleMachine bool
		AutoPrint     bool
	}{
		Maquinas:      maquinas,
		CurrentUser:   CurrentUser(r),
		SingleMachine: singleMachine,
		AutoPrint:     autoPrint,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
