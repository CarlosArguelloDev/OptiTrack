package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"optitrack/internal/kpi"
	"optitrack/internal/models"
	"optitrack/internal/repository"
)

// DashboardHandler gestiona las vistas y mutaciones HTMX del tablero OEE.
type DashboardHandler struct {
	repo *repository.Repository
	tmpl *template.Template
}

type paseListaRowFormData struct {
	Item       models.PaseListaItem
	Maquinas   []models.Maquina
	TiposFalta []string
	Guardado   bool
	Prefix     string
}

// NewDashboardHandler parsea las plantillas embebidas y construye el handler.
func NewDashboardHandler(repo *repository.Repository, templateFS fs.FS) (*DashboardHandler, error) {
	funcs := template.FuncMap{
		"mul100":    func(v float64) float64 { return v * 100.0 },
		"slice40":   func() []int { return []int{40, 60, 80, 100} },
		"sliceInts": func(nums ...int) []int { return nums },
		"navCtx": func(tab string, u *models.Usuario) map[string]any {
			rol := ""
			if u != nil {
				rol = u.Rol
			}
			return map[string]any{"Tab": tab, "Rol": rol, "User": u}
		},
		"paseRowData": func(item models.PaseListaItem, maqs []models.Maquina, tipos []string) paseListaRowFormData {
			return paseListaRowFormData{Item: item, Maquinas: maqs, TiposFalta: tipos}
		},
		"paseRowDataMobile": func(item models.PaseListaItem, maqs []models.Maquina, tipos []string) paseListaRowFormData {
			return paseListaRowFormData{Item: item, Maquinas: maqs, TiposFalta: tipos, Prefix: "m-"}
		},
		"inSlice": func(items []string, target string) bool {
			for _, it := range items {
				if it == target {
					return true
				}
			}
			return false
		},
		"inInt64Slice": func(items []int64, target int64) bool {
			for _, it := range items {
				if it == target {
					return true
				}
			}
			return false
		},
		"joinInt64": func(items []int64) string {
			if len(items) == 0 {
				return ""
			}
			cp := make([]int64, len(items))
			copy(cp, items)
			sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
			parts := make([]string, len(cp))
			for i, v := range cp {
				parts[i] = strconv.FormatInt(v, 10)
			}
			return strings.Join(parts, ",")
		},
		"fmtHHMM": func(ts string) string {
			ts = strings.TrimSpace(ts)
			if ts == "" {
				return ""
			}
			// Soporta "2026-12-03 10:15:42" o "2026-12-03T10:15:42"
			if idx := strings.IndexAny(ts, " T"); idx >= 0 && idx+6 <= len(ts) {
				return ts[idx+1 : idx+6]
			}
			if len(ts) >= 5 {
				return ts[:5]
			}
			return ts
		},
		"estadoLabel": func(estado string) string {
			switch estado {
			case "reportado":
				return "En Paro"
			case "en_atencion":
				return "Atendiendo"
			case "resuelto":
				return "Resuelto"
			case "no_resuelto":
				return "No Resuelto"
			default:
				return estado
			}
		},
	}
	tmpl, err := template.New("root").Funcs(funcs).ParseFS(
		templateFS,
		"templates/*.html",
		"templates/partials/*.html",
	)
	if err != nil {
		return nil, err
	}
	return &DashboardHandler{repo: repo, tmpl: tmpl}, nil
}

// Templates expone el *template.Template parseado para otros handlers que comparten layout/parciales.
func (h *DashboardHandler) Templates() *template.Template {
	return h.tmpl
}

type filtroDashboard struct {
	Fecha        string
	Turno        string
	Granularidad string
	Query        string
	Proceso      string
	Supervisor   string
	Estado       string
	ProdGroups   []string
	Shifts       []string
	CostCenters  []string
}

// ServeDashboard arma el dashboard 50/50 (Confection y Vulcanized), estado por máquina y pase de lista.
func (h *DashboardHandler) ServeDashboard(w http.ResponseWriter, r *http.Request) {
	f := parseFiltros(r)

	data, err := h.buildDashboardData(r.Context(), f, "")
	if err != nil {
		http.Error(w, "Error cargando datos del dashboard: "+err.Error(), http.StatusInternalServerError)
		return
	}
	data.CurrentUser = CurrentUser(r)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		if err := h.tmpl.ExecuteTemplate(w, "matrix.html", data); err != nil {
			http.Error(w, "Error renderizando tablero: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "dashboard.html", data); err != nil {
		http.Error(w, "Error renderizando dashboard: "+err.Error(), http.StatusInternalServerError)
	}
}

// ServePaseLista renderiza la vista rápida de Pase de Lista para el Team Leader.
func (h *DashboardHandler) ServePaseLista(w http.ResponseWriter, r *http.Request) {
	f := parseFiltros(r)
	data, err := h.buildDashboardData(r.Context(), f, "")
	if err != nil {
		http.Error(w, "Error cargando pase de lista: "+err.Error(), http.StatusInternalServerError)
		return
	}
	data.CurrentUser = CurrentUser(r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "pase-lista-container" {
		if err := h.tmpl.ExecuteTemplate(w, "pase_lista_list.html", data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "pase_lista.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// SetAsistencia actualiza en 1 clic el estado de pase de lista (presente o falta + tipo_falta).
func (h *DashboardHandler) SetAsistencia(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID de asignación inválido", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	asist := strings.TrimSpace(r.FormValue("asistencia"))
	tipoFalta := strings.TrimSpace(r.FormValue("tipo_falta"))
	if err := h.repo.UpdateAsignacionAsistencia(r.Context(), id, asist, tipoFalta); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f := parseFiltrosFromForm(r)
	if f.Fecha == "" {
		f = parseFiltros(r)
	}
	h.renderTarget(w, r, f, "")
}

// QuickPaseLista pasa lista y asigna 1 o varias máquinas (sin número de parte) en 1 clic.
func (h *DashboardHandler) QuickPaseLista(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	f := parseFiltrosFromForm(r)
	opID, err := strconv.ParseInt(r.FormValue("operador_id"), 10, 64)
	asist := strings.TrimSpace(r.FormValue("asistencia"))
	tipoFalta := strings.TrimSpace(r.FormValue("tipo_falta"))
	if err != nil || opID <= 0 {
		http.Error(w, "Operador inválido", http.StatusBadRequest)
		return
	}

	var maqIDs []int64
	for _, s := range r.Form["maquina_id"] {
		if mid, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && mid > 0 {
			maqIDs = append(maqIDs, mid)
		}
	}

	if err := h.repo.SyncPaseListaOperador(
		r.Context(), f.Fecha, f.Turno, strings.TrimSpace(r.FormValue("supervisor")),
		asist, tipoFalta, opID, maqIDs,
	); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if hxTarget := r.Header.Get("HX-Target"); strings.HasPrefix(hxTarget, "pase-form-") {
		prefix := ""
		if strings.HasPrefix(hxTarget, "pase-form-m-") {
			prefix = "m-"
		}
		data, err := h.buildDashboardData(r.Context(), f, "")
		if err != nil {
			http.Error(w, "Error reconstruyendo fila: "+err.Error(), http.StatusInternalServerError)
			return
		}
		for _, it := range data.PaseLista {
			if it.Operador.ID == opID {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				if err := h.tmpl.ExecuteTemplate(w, "pase_lista_row_form.html", paseListaRowFormData{
					Item:       it,
					Maquinas:   data.Maquinas,
					TiposFalta: data.TiposFalta,
					Guardado:   true,
					Prefix:     prefix,
				}); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
				}
				return
			}
		}
	}
	h.renderTarget(w, r, f, "Pase de lista actualizado.")
}

// SetAsignacionMinutos actualiza los minutos trabajados en el turno (0..480) desde la tabla del tablero.
func (h *DashboardHandler) SetAsignacionMinutos(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID de asignación inválido", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	mins, err := strconv.Atoi(strings.TrimSpace(r.FormValue("minutos_trabajados")))
	if err != nil || mins < 0 || mins > 540 {
		http.Error(w, "Los minutos deben estar entre 0 y 540", http.StatusBadRequest)
		return
	}
	if err := h.repo.UpdateAsignacionMinutos(r.Context(), id, mins); err != nil {
		http.Error(w, "Error actualizando minutos: "+err.Error(), http.StatusBadRequest)
		return
	}
	if r.Header.Get("HX-Target") == "matrix-container" {
		f := parseFiltrosFromForm(r)
		if f.Fecha == "" {
			f = parseFiltros(r)
		}
		h.renderMatrix(w, r, f, "")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<span class="text-[10px] font-semibold text-emerald-600">✓</span>`))
}

// SetOperadorExpertise actualiza el nivel de expertise (40, 60, 80, 100) directo desde la vista principal.
func (h *DashboardHandler) SetOperadorExpertise(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID de operador inválido", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	exp, err := strconv.Atoi(strings.TrimSpace(r.FormValue("porcentaje_expertise")))
	if err != nil || (exp != 40 && exp != 60 && exp != 80 && exp != 100) {
		http.Error(w, "El expertise debe ser 40, 60, 80 o 100", http.StatusBadRequest)
		return
	}
	if err := h.repo.UpdateOperadorExpertise(r.Context(), id, exp); err != nil {
		http.Error(w, "Error actualizando expertise: "+err.Error(), http.StatusInternalServerError)
		return
	}
	f := parseFiltrosFromForm(r)
	if f.Fecha == "" {
		f = parseFiltros(r)
	}
	h.renderTarget(w, r, f, fmt.Sprintf("Expertise actualizado a %d%%.", exp))
}

func (h *DashboardHandler) renderTarget(w http.ResponseWriter, r *http.Request, f filtroDashboard, flash string) {
	data, err := h.buildDashboardData(r.Context(), f, flash)
	if err != nil {
		http.Error(w, "Error reconstruyendo vista: "+err.Error(), http.StatusInternalServerError)
		return
	}
	data.CurrentUser = CurrentUser(r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Target") == "pase-lista-container" {
		if err := h.tmpl.ExecuteTemplate(w, "pase_lista_list.html", data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "matrix.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// CreateAsignacion registra una nueva asignación de turno y devuelve la matriz actualizada.
func (h *DashboardHandler) CreateAsignacion(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	f := parseFiltrosFromForm(r)
	opID, err1 := strconv.ParseInt(r.FormValue("operador_id"), 10, 64)
	maqID, err2 := strconv.ParseInt(r.FormValue("maquina_id"), 10, 64)
	npID, err3 := strconv.ParseInt(r.FormValue("numero_parte_id"), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		http.Error(w, "IDs de catálogo inválidos", http.StatusBadRequest)
		return
	}

	asig := models.AsignacionTurno{
		Fecha:         f.Fecha,
		Turno:         f.Turno,
		Supervisor:    strings.TrimSpace(r.FormValue("supervisor")),
		OperadorID:    opID,
		MaquinaID:     maqID,
		NumeroParteID: npID,
	}
	if _, err := h.repo.CreateAsignacion(r.Context(), asig); err != nil {
		http.Error(w, "Error creando asignación: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h.renderMatrix(w, r, f, "Línea asignada al turno.")
}

// CopyAsignaciones clona las asignaciones y el pase de lista del último turno previo registrado.
func (h *DashboardHandler) CopyAsignaciones(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	f := parseFiltrosFromForm(r)
	if f.Fecha == "" {
		f = parseFiltros(r)
	}
	n, srcFecha, err := h.repo.CopyLatestAsignaciones(r.Context(), f.Fecha, f.Turno)
	if err != nil {
		http.Error(w, "Error copiando turno previo: "+err.Error(), http.StatusInternalServerError)
		return
	}
	msg := fmt.Sprintf("No se encontró un turno %s previo con pase de lista para copiar.", f.Turno)
	if srcFecha != "" {
		if n == 0 {
			msg = fmt.Sprintf("Todos los trabajadores del turno %s (%s) ya tenían registro en %s.", f.Turno, srcFecha, f.Fecha)
		} else {
			msg = fmt.Sprintf("Se copiaron %d registros del turno %s (%s).", n, f.Turno, srcFecha)
		}
	}
	h.renderTarget(w, r, f, msg)
}

// DeleteAsignacion elimina una asignación de turno y re-renderiza la matriz.
func (h *DashboardHandler) DeleteAsignacion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID de asignación inválido", http.StatusBadRequest)
		return
	}
	if err := h.repo.DeleteAsignacion(r.Context(), id); err != nil {
		http.Error(w, "Error eliminando asignación: "+err.Error(), http.StatusInternalServerError)
		return
	}
	f := parseFiltros(r)
	h.renderMatrix(w, r, f, "Asignación eliminada del turno.")
}

// UpsertProduccion guarda piezas OK y scrap de un bloque horario y re-renderiza la matriz.
func (h *DashboardHandler) UpsertProduccion(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	asigID, err := strconv.ParseInt(r.FormValue("asignacion_id"), 10, 64)
	pzOK, errOk := strconv.Atoi(r.FormValue("pz_ok"))
	pzScrap, errSc := strconv.Atoi(r.FormValue("pz_scrap"))
	bloque := strings.TrimSpace(r.FormValue("bloque_horario"))
	if err != nil || errOk != nil || errSc != nil || pzOK < 0 || pzScrap < 0 || bloque == "" {
		http.Error(w, "Datos de producción inválidos", http.StatusBadRequest)
		return
	}

	reg := models.RegistroProduccion{
		AsignacionID:  asigID,
		BloqueHorario: bloque,
		PzOK:          pzOK,
		PzScrap:       pzScrap,
	}
	if err := h.repo.UpsertRegistroProduccion(r.Context(), reg); err != nil {
		http.Error(w, "Error guardando producción: "+err.Error(), http.StatusInternalServerError)
		return
	}

	f := parseFiltrosFromForm(r)
	h.renderMatrix(w, r, f, "")
}

// CreateParo registra un paro en un bloque horario y re-renderiza la matriz.
func (h *DashboardHandler) CreateParo(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	asigID, err := strconv.ParseInt(r.FormValue("asignacion_id"), 10, 64)
	minutos, errMin := strconv.Atoi(r.FormValue("minutos"))
	bloque := strings.TrimSpace(r.FormValue("bloque_horario"))
	categoria := strings.TrimSpace(r.FormValue("categoria_paro"))
	if err != nil || errMin != nil || minutos <= 0 || bloque == "" || categoria == "" {
		http.Error(w, "Datos de paro inválidos", http.StatusBadRequest)
		return
	}

	paro := models.RegistroParo{
		AsignacionID:  asigID,
		BloqueHorario: bloque,
		CategoriaParo: categoria,
		EsJustificado: kpi.EsParoJustificado(categoria),
		Minutos:       minutos,
		Comentarios:   strings.TrimSpace(r.FormValue("comentarios")),
	}
	if err := h.repo.InsertRegistroParo(r.Context(), paro); err != nil {
		http.Error(w, "Error guardando paro: "+err.Error(), http.StatusInternalServerError)
		return
	}

	f := parseFiltrosFromForm(r)
	h.renderMatrix(w, r, f, "")
}

// DeleteParo elimina un registro de paro y re-renderiza la matriz.
func (h *DashboardHandler) DeleteParo(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		http.Error(w, "ID de paro inválido", http.StatusBadRequest)
		return
	}
	if err := h.repo.DeleteRegistroParo(r.Context(), id); err != nil {
		http.Error(w, "Error eliminando paro: "+err.Error(), http.StatusInternalServerError)
		return
	}
	f := parseFiltros(r)
	h.renderMatrix(w, r, f, "")
}

// GetCeldaModal devuelve el modal HTMX con los datos actuales de producción y paros del bloque.
func (h *DashboardHandler) GetCeldaModal(w http.ResponseWriter, r *http.Request) {
	asigID, err := strconv.ParseInt(r.URL.Query().Get("asignacion_id"), 10, 64)
	bloque := strings.TrimSpace(r.URL.Query().Get("bloque"))
	if err != nil || bloque == "" {
		http.Error(w, "Parámetros inválidos", http.StatusBadRequest)
		return
	}
	f := parseFiltros(r)

	asig, err := h.repo.GetAsignacionPorID(r.Context(), asigID)
	if err != nil {
		http.Error(w, "Asignación no encontrada: "+err.Error(), http.StatusNotFound)
		return
	}
	asig.PzHoraMetaAjustada = kpi.MetaAjustadaPorExpertise(asig.PzHoraEstandar, asig.OperadorExpertise)

	prodMap, err := h.repo.GetProduccionPorAsignaciones(r.Context(), []int64{asigID})
	if err != nil {
		http.Error(w, "Error leyendo producción: "+err.Error(), http.StatusInternalServerError)
		return
	}
	paroMap, err := h.repo.GetParosPorAsignaciones(r.Context(), []int64{asigID})
	if err != nil {
		http.Error(w, "Error leyendo paros: "+err.Error(), http.StatusInternalServerError)
		return
	}

	celda := calcularCelda(asig, bloque, prodMap[asigID], paroMap[asigID])
	vm := struct {
		Asignacion       models.AsignacionDetalle
		Bloque           string
		Fecha            string
		Turno            string
		Granularidad     string
		FiltroQuery      string
		FiltroProceso    string
		FiltroSupervisor string
		FiltroEstado     string
		Celda            models.CeldaBloque
		CategoriasParo   []models.CategoriaParoOption
	}{
		Asignacion:       asig,
		Bloque:           bloque,
		Fecha:            f.Fecha,
		Turno:            f.Turno,
		Granularidad:     f.Granularidad,
		FiltroQuery:      f.Query,
		FiltroProceso:    f.Proceso,
		FiltroSupervisor: f.Supervisor,
		FiltroEstado:     f.Estado,
		Celda:            celda,
		CategoriasParo:   kpi.CategoriasParo,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "cell_modal.html", vm); err != nil {
		http.Error(w, "Error renderizando modal: "+err.Error(), http.StatusInternalServerError)
	}
}

func (h *DashboardHandler) renderMatrix(w http.ResponseWriter, r *http.Request, f filtroDashboard, flash string) {
	data, err := h.buildDashboardData(r.Context(), f, flash)
	if err != nil {
		http.Error(w, "Error reconstruyendo matriz: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "matrix.html", data); err != nil {
		http.Error(w, "Error renderizando matriz: "+err.Error(), http.StatusInternalServerError)
	}
}

func (h *DashboardHandler) buildDashboardData(ctx context.Context, f filtroDashboard, flash string) (models.DashboardData, error) {
	bloques := kpi.BloquesTurno(f.Turno, f.Granularidad)

	asignaciones, err := h.repo.GetAsignacionesConDetalles(ctx, f.Fecha, f.Turno)
	if err != nil {
		return models.DashboardData{}, err
	}

	ids := make([]int64, len(asignaciones))
	for i, a := range asignaciones {
		ids[i] = a.ID
	}

	prodMap, err := h.repo.GetProduccionPorAsignaciones(ctx, ids)
	if err != nil {
		return models.DashboardData{}, err
	}
	paroMap, err := h.repo.GetParosPorAsignaciones(ctx, ids)
	if err != nil {
		return models.DashboardData{}, err
	}
	confirmaciones, err := h.repo.GetConfirmacionesPorFechaTurno(ctx, f.Fecha, f.Turno)
	if err != nil {
		return models.DashboardData{}, err
	}

	type opProcKey struct {
		opNum   string
		proceso string
	}
	type confBlockAcc struct {
		pzOK    int
		pzScrap int
		brands  float64
		minEst  float64
	}
	type confOpSummary struct {
		porBloque     map[string]*confBlockAcc
		totalMinEst   float64
		maxElapsedMin float64
	}

	maquinasPorOpProc := make(map[opProcKey]int)
	for _, a := range asignaciones {
		if a.MaquinaID > 0 && a.Asistencia == "presente" {
			maquinasPorOpProc[opProcKey{a.OperadorNumero, a.MaquinaProceso}]++
		}
	}

	confPorOpProc := make(map[opProcKey]*confOpSummary)
	for _, c := range confirmaciones {
		k := opProcKey{c.OperadorNumero, c.Proceso}
		sum := confPorOpProc[k]
		if sum == nil {
			sum = &confOpSummary{porBloque: make(map[string]*confBlockAcc)}
			confPorOpProc[k] = sum
		}
		blk := c.BloqueHorario
		if f.Granularidad == "30m" {
			if derived := bloque30mFromHora(c.HoraLocal); derived != "" {
				blk = derived
			}
		}
		ba := sum.porBloque[blk]
		if ba == nil {
			ba = &confBlockAcc{}
			sum.porBloque[blk] = ba
		}
		ba.pzOK += c.PzOK
		ba.pzScrap += c.PzScrap
		ba.brands += c.Brands
		ba.minEst += c.MinutosEstandar
		sum.totalMinEst += c.MinutosEstandar
		if el := kpi.MinutosDesdeInicioTurno(f.Turno, c.HoraLocal); el > sum.maxElapsedMin {
			sum.maxElapsedMin = el
		}
	}

	filas := make([]models.FilaMatriz, 0, len(asignaciones))
	var globales models.KPIsGlobales
	var sumProdGlobal, sumOEEGlobal float64
	var filasConDatos int

	bloquePzOK := make([]int, len(bloques))
	bloqueConfOK := make([]int, len(bloques))
	bloqueVulkOK := make([]int, len(bloques))
	bloqueScrap := make([]int, len(bloques))
	sumConfEf := make([]float64, len(bloques))
	cntConfEf := make([]int, len(bloques))
	sumVulkEf := make([]float64, len(bloques))
	cntVulkEf := make([]int, len(bloques))

	qLower := strings.ToLower(f.Query)

	var confAcc, vulkAcc struct {
		lineas, presentes, pzOK, scrap, conDatos int
		brands, sumEf, sumOEE                    float64
	}
	maquinasEstado := make([]models.MaquinaEstadoRow, 0, len(asignaciones))
	asigPorOperador := make(map[int64]*models.PaseListaItem, len(asignaciones))

	pgFilter := toSet(f.ProdGroups)
	shFilter := toSet(f.Shifts)
	ccFilter := toSet(f.CostCenters)

	for _, asig := range asignaciones {
		item := asigPorOperador[asig.OperadorID]
		if item == nil {
			item = &models.PaseListaItem{
				Asistencia:      asig.Asistencia,
				TipoFalta:       asig.TipoFalta,
				TieneAsignacion: true,
			}
			asigPorOperador[asig.OperadorID] = item
		}
		if asig.MaquinaID > 0 {
			item.MaquinaIDs = append(item.MaquinaIDs, asig.MaquinaID)
			item.MaquinasNombres = append(item.MaquinasNombres, asig.MaquinaNombre)
		}
		if asig.MaquinaID == 0 {
			continue // Faltas sin máquina asignada no aparecen en el tablero de máquinas
		}

		aCopy := asig
		aCopy.PzHoraMetaAjustada = kpi.MetaAjustadaPorExpertise(aCopy.PzHoraEstandar, aCopy.OperadorExpertise)

		if f.Proceso != "" && asig.MaquinaProceso != f.Proceso {
			continue
		}
		if f.Supervisor != "" && !strings.EqualFold(strings.TrimSpace(asig.Supervisor), f.Supervisor) {
			continue
		}
		if len(pgFilter) > 0 && !pgFilter[asig.OperadorProdGroup] {
			continue
		}
		if len(shFilter) > 0 && !shFilter[asig.OperadorShift] {
			continue
		}
		if len(ccFilter) > 0 && !ccFilter[asig.OperadorCostCenter] {
			continue
		}
		if qLower != "" {
			haystack := strings.ToLower(asig.MaquinaNombre + " " + asig.OperadorNombre + " " + asig.OperadorNumero + " " + asig.ParteCodigo + " " + asig.OperadorProdGroup + " " + asig.OperadorCostCenter)
			if !strings.Contains(haystack, qLower) {
				continue
			}
		}

		asig.PzHoraMetaAjustada = aCopy.PzHoraMetaAjustada
		fila := models.FilaMatriz{
			Asignacion: asig,
			Celdas:     make([]models.CeldaBloque, 0, len(bloques)),
		}
		var horasConDatos float64
		var filaTieneDatos bool

		confSum := confPorOpProc[opProcKey{asig.OperadorNumero, asig.MaquinaProceso}]
		nMaqOp := maquinasPorOpProc[opProcKey{asig.OperadorNumero, asig.MaquinaProceso}]
		if nMaqOp < 1 {
			nMaqOp = 1
		}
		usaConfirmaciones := confSum != nil && asig.Asistencia == "presente"

		for _, b := range bloques {
			celda := calcularCelda(asig, b, prodMap[asig.ID], paroMap[asig.ID])
			if usaConfirmaciones {
				if ba := confSum.porBloque[b]; ba != nil {
					div := float64(nMaqOp)
					celda.PzOK = int(math.Round(float64(ba.pzOK) / div))
					celda.PzScrap = int(math.Round(float64(ba.pzScrap) / div))
					celda.Brands = ba.brands / div
					celda.SinDatos = false
					if dur, err := kpi.DuracionBloqueHoras(b); err == nil && dur > 0 {
						minBloque := dur * 60.0
						minGanadosBloque := ba.minEst / div
						tiempoRealBloque := minBloque / div
						if asig.MaquinaProceso == "Vulcanized" {
							// Eficiencia de máquina: cada prensa dispone del bloque completo (ej. 60 min).
							tiempoRealBloque = minBloque
						}
						celda.ProductividadNeta = kpi.CalcularEficienciaConfirmaciones(minGanadosBloque, tiempoRealBloque, float64(celda.MinutosParoJustificado), asig.OperadorExpertise)
						celda.OEE = kpi.CalcularOEEConfirmaciones(celda.PzOK, celda.PzScrap, minGanadosBloque, tiempoRealBloque, float64(celda.MinutosParoTotal), float64(celda.MinutosParoJustificado), asig.OperadorExpertise)
						celda.Semaforo = kpi.Semaforo(celda.ProductividadNeta, true)
					}
				}
			}
			fila.Celdas = append(fila.Celdas, celda)
			fila.TotalPzOK += celda.PzOK
			fila.TotalScrap += celda.PzScrap
			fila.TotalBrands += celda.Brands
			fila.TotalMinParoJust += celda.MinutosParoJustificado
			fila.TotalMinParoTotal += celda.MinutosParoTotal
			if !celda.SinDatos {
				filaTieneDatos = true
				if dur, err := kpi.DuracionBloqueHoras(b); err == nil {
					horasConDatos += dur
				}
			}
		}

		if usaConfirmaciones {
			baseMin := float64(asig.MinutosTrabajados)
			if baseMin <= 0 {
				baseMin = float64(kpi.DuracionTurnoMinutos(f.Turno))
			}
			// Durante el turno en curso, se calcula hasta la última confirmación; al finalizar el turno, sobre los minutos asignados (ej. 480).
			if esTurnoEnCurso(f.Fecha, f.Turno, time.Now()) && confSum.maxElapsedMin > 0 && confSum.maxElapsedMin < baseMin {
				baseMin = confSum.maxElapsedMin
			}
			div := float64(nMaqOp)
			minGanadosMaq := confSum.totalMinEst / div
			tiempoRealMaq := baseMin / div
			if asig.MaquinaProceso == "Vulcanized" {
				// Eficiencia de máquina: cada prensa dispone de los minutos completos del turno (ej. 540 min).
				tiempoRealMaq = baseMin
			}
			fila.ProductividadTurno = kpi.CalcularEficienciaConfirmaciones(minGanadosMaq, tiempoRealMaq, float64(fila.TotalMinParoJust), asig.OperadorExpertise)
			fila.OEETurno = kpi.CalcularOEEConfirmaciones(fila.TotalPzOK, fila.TotalScrap, minGanadosMaq, tiempoRealMaq, float64(fila.TotalMinParoTotal), float64(fila.TotalMinParoJust), asig.OperadorExpertise)
			fila.SemaforoTurno = kpi.Semaforo(fila.ProductividadTurno, true)
		} else if filaTieneDatos && horasConDatos > 0 {
			fila.ProductividadTurno = kpi.CalcularProductividadNeta(fila.TotalPzOK, asig.PzHoraMetaAjustada, horasConDatos, fila.TotalMinParoJust)
			fila.OEETurno = kpi.CalcularOEE(fila.TotalPzOK, fila.TotalScrap, asig.PzHoraMetaAjustada, horasConDatos, fila.TotalMinParoTotal, fila.TotalMinParoJust)
			fila.SemaforoTurno = kpi.Semaforo(fila.ProductividadTurno, true)
		} else {
			fila.SemaforoTurno = "sin_datos"
		}

		if f.Estado != "" && fila.SemaforoTurno != f.Estado {
			continue
		}

		for idx, c := range fila.Celdas {
			bloquePzOK[idx] += c.PzOK
			if asig.MaquinaProceso == "Vulcanized" {
				bloqueVulkOK[idx] += c.PzOK
				if !c.SinDatos {
					sumVulkEf[idx] += c.ProductividadNeta * 100.0
					cntVulkEf[idx]++
				}
			} else {
				bloqueConfOK[idx] += c.PzOK
				if !c.SinDatos {
					sumConfEf[idx] += c.ProductividadNeta * 100.0
					cntConfEf[idx]++
				}
			}
			bloqueScrap[idx] += c.PzScrap
		}
		if fila.SemaforoTurno != "sin_datos" {
			sumProdGlobal += fila.ProductividadTurno
			sumOEEGlobal += fila.OEETurno
			filasConDatos++
		}

		// Acumular 50/50 Confection vs Vulcanized
		acc := &confAcc
		if asig.MaquinaProceso == "Vulcanized" {
			acc = &vulkAcc
		}
		acc.lineas++
		if asig.Asistencia == "presente" {
			acc.presentes++
		}
		acc.pzOK += fila.TotalPzOK
		acc.scrap += fila.TotalScrap
		acc.brands += fila.TotalBrands
		if fila.SemaforoTurno != "sin_datos" {
			acc.sumEf += fila.ProductividadTurno
			acc.sumOEE += fila.OEETurno
			acc.conDatos++
		}

		var scrapPct float64
		if tot := fila.TotalPzOK + fila.TotalScrap; tot > 0 {
			scrapPct = (float64(fila.TotalScrap) / float64(tot)) * 100.0
		}
		efPct := fila.ProductividadTurno * 100.0
		oeePct := fila.OEETurno * 100.0
		maquinasEstado = append(maquinasEstado, models.MaquinaEstadoRow{
			AsignacionID:      asig.ID,
			MaquinaNombre:     asig.MaquinaNombre,
			Proceso:           asig.MaquinaProceso,
			ParteCodigo:       asig.ParteCodigo,
			OperadorID:        asig.OperadorID,
			OperadorNumero:    asig.OperadorNumero,
			OperadorNombre:    asig.OperadorNombre,
			OperadorExpertise: asig.OperadorExpertise,
			ProdGroup:         asig.OperadorProdGroup,
			Shift:             asig.OperadorShift,
			SeniorityGroup:    asig.OperadorSeniority,
			Asistencia:        asig.Asistencia,
			PzHoraMeta:        asig.PzHoraMetaAjustada,
			PzHoraEstandar:    asig.PzHoraEstandar,
			TotalPzOK:         fila.TotalPzOK,
			TotalScrap:        fila.TotalScrap,
			ScrapPct:          scrapPct,
			ScrapBarPct:       clampBar(scrapPct * 10.0), // Escala visual: 10% scrap = barra llena
			TotalBrands:       fila.TotalBrands,
			EficienciaPct:     efPct,
			EficienciaBarPct:  clampBar(efPct),
			OEEPct:            oeePct,
			OEEBarPct:         clampBar(oeePct),
			MinutosTrabajados: asig.MinutosTrabajados,
			MinutosParo:       fila.TotalMinParoTotal,
			Semaforo:          fila.SemaforoTurno,
		})

		globales.TotalPzOK += fila.TotalPzOK
		globales.TotalScrap += fila.TotalScrap
		globales.TotalBrands += fila.TotalBrands
		filas = append(filas, fila)
	}

	buildProcesoResumen := func(nombre string, a struct {
		lineas, presentes, pzOK, scrap, conDatos int
		brands, sumEf, sumOEE                    float64
	}) models.ProcesoResumen {
		var scrapPct, efPct, oeePct float64
		if tot := a.pzOK + a.scrap; tot > 0 {
			scrapPct = (float64(a.scrap) / float64(tot)) * 100.0
		}
		if a.conDatos > 0 {
			efPct = (a.sumEf / float64(a.conDatos)) * 100.0
			oeePct = (a.sumOEE / float64(a.conDatos)) * 100.0
		}
		ratio := efPct / 100.0
		if ratio < 0 {
			ratio = 0
		} else if ratio > 1 {
			ratio = 1
		}
		return models.ProcesoResumen{
			Proceso:         nombre,
			Lineas:          a.lineas,
			Presentes:       a.presentes,
			TotalPzOK:       a.pzOK,
			TotalScrap:      a.scrap,
			ScrapPct:        scrapPct,
			TotalBrands:     a.brands,
			EficienciaPct:   efPct,
			OEEPct:          oeePct,
			GaugeDashOffset: 251.33 * (1.0 - ratio),
		}
	}
	confResumen := buildProcesoResumen("Confection", confAcc)
	vulkResumen := buildProcesoResumen("Vulcanized", vulkAcc)

	globales.TotalAsignaciones = len(filas)
	if totalPz := globales.TotalPzOK + globales.TotalScrap; totalPz > 0 {
		globales.PorcentajeScrap = (float64(globales.TotalScrap) / float64(totalPz)) * 100.0
	}
	if filasConDatos > 0 {
		globales.ProductividadMedia = sumProdGlobal / float64(filasConDatos)
		globales.OEEMedio = sumOEEGlobal / float64(filasConDatos)
	}
	// Semicírculo SVG de r=80 -> longitud ~251.33
	prodClamped := globales.ProductividadMedia
	if prodClamped < 0 {
		prodClamped = 0
	} else if prodClamped > 1 {
		prodClamped = 1
	}
	globales.GaugeDashOffset = 251.33 * (1.0 - prodClamped)

	// Gráfica de barras agrupadas por bloque horario (Confection vs Vulcanized)
	maxBloque := 0
	maxBar := 0
	for i, v := range bloquePzOK {
		if v > maxBloque {
			maxBloque = v
		}
		if bloqueConfOK[i] > maxBar {
			maxBar = bloqueConfOK[i]
		}
		if bloqueVulkOK[i] > maxBar {
			maxBar = bloqueVulkOK[i]
		}
	}
	grafica := make([]models.BloqueGrafica, len(bloques))
	for i, b := range bloques {
		label := b
		if parts := strings.Split(b, "-"); len(parts) == 2 {
			label = parts[0]
		}
		alt := 0
		if maxBloque > 0 && bloquePzOK[i] > 0 {
			alt = (bloquePzOK[i] * 100) / maxBloque
			if alt < 8 {
				alt = 8
			}
		}
		var confEf, vulkEf float64
		if cntConfEf[i] > 0 {
			confEf = sumConfEf[i] / float64(cntConfEf[i])
		}
		if cntVulkEf[i] > 0 {
			vulkEf = sumVulkEf[i] / float64(cntVulkEf[i])
		}
		confAlt, vulkAlt := 0, 0
		if confEf > 0 {
			confAlt = clampBar(confEf)
			if confAlt < 8 {
				confAlt = 8
			}
		}
		if vulkEf > 0 {
			vulkAlt = clampBar(vulkEf)
			if vulkAlt < 8 {
				vulkAlt = 8
			}
		}
		grafica[i] = models.BloqueGrafica{
			Bloque:        b,
			LabelCorto:    label,
			PzOK:          bloquePzOK[i],
			ConfPzOK:      bloqueConfOK[i],
			VulkPzOK:      bloqueVulkOK[i],
			ConfEfPct:     confEf,
			VulkEfPct:     vulkEf,
			PzScrap:       bloqueScrap[i],
			AlturaPct:     alt,
			ConfAlturaPct: confAlt,
			VulkAlturaPct: vulkAlt,
			EsPico:        maxBloque > 0 && bloquePzOK[i] == maxBloque,
		}
	}

	// Top 4 máquinas por rendimiento
	top := make([]models.MaquinaRendimiento, 0, len(filas))
	for _, fila := range filas {
		pct := fila.ProductividadTurno * 100.0
		w := int(pct)
		if w < 0 {
			w = 0
		} else if w > 100 {
			w = 100
		}
		top = append(top, models.MaquinaRendimiento{
			MaquinaNombre:    fila.Asignacion.MaquinaNombre,
			OperadorNombre:   fila.Asignacion.OperadorNombre,
			Proceso:          fila.Asignacion.MaquinaProceso,
			ProductividadPct: pct,
			BarWidthPct:      w,
			Semaforo:         fila.SemaforoTurno,
		})
	}
	sort.Slice(top, func(i, j int) bool {
		return top[i].ProductividadPct > top[j].ProductividadPct
	})
	if len(top) > 4 {
		top = top[:4]
	}

	operadores, err := h.repo.ListOperadores(ctx)
	if err != nil {
		return models.DashboardData{}, err
	}
	maquinas, err := h.repo.ListMaquinas(ctx)
	if err != nil {
		return models.DashboardData{}, err
	}
	partes, err := h.repo.ListNumerosParte(ctx)
	if err != nil {
		return models.DashboardData{}, err
	}

	pgSet, shSet, ccSet := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	paseLista := make([]models.PaseListaItem, 0, len(operadores))
	for _, op := range operadores {
		if op.ProdGroup != "" {
			pgSet[op.ProdGroup] = struct{}{}
		}
		if op.Shift != "" {
			shSet[op.Shift] = struct{}{}
		}
		if op.CostCenter != "" {
			ccSet[op.CostCenter] = struct{}{}
		}

		if len(pgFilter) > 0 && !pgFilter[op.ProdGroup] {
			continue
		}
		if len(shFilter) > 0 && !shFilter[op.Shift] {
			continue
		}
		if len(ccFilter) > 0 && !ccFilter[op.CostCenter] {
			continue
		}
		if qLower != "" {
			hay := strings.ToLower(op.NumeroEmpleado + " " + op.Nombre + " " + op.ProdGroup + " " + op.CostCenter)
			if !strings.Contains(hay, qLower) {
				continue
			}
		}
		item := models.PaseListaItem{Operador: op}
		if prev := asigPorOperador[op.ID]; prev != nil {
			item.Asistencia = prev.Asistencia
			item.TipoFalta = prev.TipoFalta
			item.MaquinaIDs = prev.MaquinaIDs
			item.MaquinasNombres = prev.MaquinasNombres
			item.TieneAsignacion = prev.TieneAsignacion
		}
		paseLista = append(paseLista, item)
	}

	return models.DashboardData{
		Fecha:             f.Fecha,
		Turno:             f.Turno,
		Granularidad:      f.Granularidad,
		FiltroQuery:       f.Query,
		FiltroProceso:     f.Proceso,
		FiltroSupervisor:  f.Supervisor,
		FiltroEstado:      f.Estado,
		FiltroProdGroups:  f.ProdGroups,
		FiltroShifts:      f.Shifts,
		FiltroCostCenters: f.CostCenters,
		TiposFalta:        kpi.TiposFalta,
		Bloques:           bloques,
		Filas:             filas,
		MaquinasEstado:    maquinasEstado,
		Confection:        confResumen,
		Vulcanized:        vulkResumen,
		PaseLista:         paseLista,
		ProdGroups:        sortedKeys(pgSet),
		Shifts:            sortedKeys(shSet),
		CostCenters:       sortedKeys(ccSet),
		TotalSinFiltro:    len(asignaciones),
		GraficaBloques:    grafica,
		TopMaquinas:       top,
		MensajeFlash:      flash,
		KPIsGlobales:      globales,
		Operadores:        operadores,
		Maquinas:          maquinas,
		NumerosParte:      partes,
		CategoriasParo:    kpi.CategoriasParo,
		Supervisores:      kpi.SupervisoresCatalogo,
	}, nil
}

func clampBar(pct float64) int {
	v := int(pct + 0.5)
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func calcularCelda(
	asig models.AsignacionDetalle,
	bloque string,
	prodPorBloque map[string]models.RegistroProduccion,
	parosPorBloque map[string][]models.RegistroParo,
) models.CeldaBloque {
	celda := models.CeldaBloque{Bloque: bloque}

	rp, tieneProd := prodPorBloque[bloque]
	if tieneProd {
		celda.PzOK = rp.PzOK
		celda.PzScrap = rp.PzScrap
		celda.Brands = kpi.CalcularBrands(rp.PzOK, asig.Cavidades)
	}

	paros := parosPorBloque[bloque]
	celda.Paros = paros
	for _, p := range paros {
		celda.MinutosParoTotal += p.Minutos
		if p.EsJustificado {
			celda.MinutosParoJustificado += p.Minutos
		}
	}

	tieneDatos := tieneProd || len(paros) > 0
	celda.SinDatos = !tieneDatos

	durHoras, err := kpi.DuracionBloqueHoras(bloque)
	metaEfectiva := kpi.MetaAjustadaPorExpertise(asig.PzHoraEstandar, asig.OperadorExpertise)
	if err == nil && tieneDatos {
		celda.ProductividadNeta = kpi.CalcularProductividadNeta(celda.PzOK, metaEfectiva, durHoras, celda.MinutosParoJustificado)
		celda.OEE = kpi.CalcularOEE(celda.PzOK, celda.PzScrap, metaEfectiva, durHoras, celda.MinutosParoTotal, celda.MinutosParoJustificado)
	}
	celda.Semaforo = kpi.Semaforo(celda.ProductividadNeta, tieneDatos)
	return celda
}

func parseFiltros(r *http.Request) filtroDashboard {
	q := r.URL.Query()
	return normalizeFiltros(
		q.Get("fecha"), q.Get("turno"), q.Get("granularidad"),
		q.Get("q"), q.Get("proceso"), q.Get("supervisor"), q.Get("estado"),
		q["prod_group"], q["shift"], q["cost_center"],
	)
}

func parseFiltrosFromForm(r *http.Request) filtroDashboard {
	_ = r.ParseForm()
	return normalizeFiltros(
		r.FormValue("fecha"), r.FormValue("turno"), r.FormValue("granularidad"),
		r.FormValue("q"), r.FormValue("proceso"), r.FormValue("supervisor"), r.FormValue("estado"),
		r.Form["prod_group"], r.Form["shift"], r.Form["cost_center"],
	)
}

func normalizeFiltros(fecha, turno, granularidad, query, proceso, supervisor, estado string, prodGroups, shifts, costCenters []string) filtroDashboard {
	fecha = strings.TrimSpace(fecha)
	if fecha == "" {
		fecha = time.Now().Format("2006-01-02")
	}
	if turno != "1er" && turno != "2do" && turno != "3er" {
		turno = "1er"
	}
	if granularidad != "30m" {
		granularidad = "60m"
	}
	proceso = strings.TrimSpace(proceso)
	if proceso != "Confection" && proceso != "Vulcanized" {
		proceso = ""
	}
	estado = strings.TrimSpace(estado)
	if estado != "verde" && estado != "amarillo" && estado != "rojo" && estado != "sin_datos" {
		estado = ""
	}
	return filtroDashboard{
		Fecha:        fecha,
		Turno:        turno,
		Granularidad: granularidad,
		Query:        strings.TrimSpace(query),
		Proceso:      proceso,
		Supervisor:   strings.TrimSpace(supervisor),
		Estado:       estado,
		ProdGroups:   cleanSlice(prodGroups),
		Shifts:       cleanSlice(shifts),
		CostCenters:  cleanSlice(costCenters),
	}
}

func cleanSlice(in []string) []string {
	var out []string
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func toSet(in []string) map[string]bool {
	if len(in) == 0 {
		return nil
	}
	m := make(map[string]bool, len(in))
	for _, s := range in {
		m[s] = true
	}
	return m
}

func bloque30mFromHora(horaLocal string) string {
	parts := strings.Split(strings.TrimSpace(horaLocal), ":")
	if len(parts) < 2 {
		return ""
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return ""
	}
	if m < 30 {
		return fmt.Sprintf("%02d:00-%02d:30", h, h)
	}
	nh := (h + 1) % 24
	return fmt.Sprintf("%02d:30-%02d:00", h, nh)
}

func esTurnoEnCurso(fecha, turno string, now time.Time) bool {
	d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(fecha), time.Local)
	if err != nil {
		return false
	}
	var startHour int
	var durHours time.Duration = 9
	switch turno {
	case "2do":
		startHour = 15
	case "3er":
		startHour = 0
		durHours = 6
	default:
		startHour = 6
	}
	shiftStart := time.Date(d.Year(), d.Month(), d.Day(), startHour, 0, 0, 0, time.Local)
	shiftEnd := shiftStart.Add(durHours * time.Hour)
	return !now.Before(shiftStart) && now.Before(shiftEnd)
}

type tvMaquinaRow struct {
	MaquinaNombre    string  `json:"maquina_nombre"`
	Proceso          string  `json:"proceso"`
	EficienciaPct    float64 `json:"eficiencia_pct"`
	EficienciaBarPct int     `json:"eficiencia_bar_pct"`
	OEEPct           float64 `json:"oee_pct"`
	OEEBarPct        int     `json:"oee_bar_pct"`
	TotalPzOK        int     `json:"total_pz_ok"`
	TotalBrands      float64 `json:"total_brands"`
	Semaforo         string  `json:"semaforo"`
}

type tvProcesoResumen struct {
	Proceso       string  `json:"proceso"`
	Lineas        int     `json:"lineas"`
	Presentes     int     `json:"presentes"`
	TotalPzOK     int     `json:"total_pz_ok"`
	TotalBrands   float64 `json:"total_brands"`
	EficienciaPct float64 `json:"eficiencia_pct"`
	OEEPct        float64 `json:"oee_pct"`
}

type tvEstadoPayload struct {
	Fecha      string           `json:"fecha"`
	Turno      string           `json:"turno"`
	GeneradoEn string           `json:"generado_en"`
	Confection tvProcesoResumen `json:"confection"`
	Vulcanized tvProcesoResumen `json:"vulcanized"`
	Maquinas   []tvMaquinaRow   `json:"maquinas"`
}

func isLoopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ServeTVEstadoJSON expone el estado de máquinas sin datos sensibles (sin operador, minutos, scrap ni estado)
// para el generador local de carrusel OptiCast (loopback) o Admin/Jefe de Producción autenticado.
func (h *DashboardHandler) ServeTVEstadoJSON(w http.ResponseWriter, r *http.Request) {
	u := CurrentUser(r)
	isAuth := u != nil && (u.Rol == "admin" || u.Rol == "jefe_produccion")
	if !isLoopbackRemote(r.RemoteAddr) && !isAuth {
		http.Error(w, "Acceso restringido", http.StatusForbidden)
		return
	}

	now := time.Now()
	fecha := strings.TrimSpace(r.URL.Query().Get("fecha"))
	if fecha == "" {
		fecha = now.Format("2006-01-02")
	}
	turno := strings.TrimSpace(r.URL.Query().Get("turno"))
	if turno != "1er" && turno != "2do" && turno != "3er" {
		turno = turnoActual(now)
	}

	data, err := h.buildDashboardData(r.Context(), filtroDashboard{
		Fecha:        fecha,
		Turno:        turno,
		Granularidad: "60m",
	}, "")
	if err != nil {
		http.Error(w, "Error consultando estado de máquinas: "+err.Error(), http.StatusInternalServerError)
		return
	}

	maqs := make([]tvMaquinaRow, 0, len(data.MaquinasEstado))
	for _, m := range data.MaquinasEstado {
		maqs = append(maqs, tvMaquinaRow{
			MaquinaNombre:    m.MaquinaNombre,
			Proceso:          m.Proceso,
			EficienciaPct:    m.EficienciaPct,
			EficienciaBarPct: m.EficienciaBarPct,
			OEEPct:           m.OEEPct,
			OEEBarPct:        m.OEEBarPct,
			TotalPzOK:        m.TotalPzOK,
			TotalBrands:      m.TotalBrands,
			Semaforo:         m.Semaforo,
		})
	}

	toTVResumen := func(p models.ProcesoResumen) tvProcesoResumen {
		return tvProcesoResumen{
			Proceso:       p.Proceso,
			Lineas:        p.Lineas,
			Presentes:     p.Presentes,
			TotalPzOK:     p.TotalPzOK,
			TotalBrands:   p.TotalBrands,
			EficienciaPct: p.EficienciaPct,
			OEEPct:        p.OEEPct,
		}
	}

	payload := tvEstadoPayload{
		Fecha:      data.Fecha,
		Turno:      data.Turno,
		GeneradoEn: now.Format("15:04"),
		Confection: toTVResumen(data.Confection),
		Vulcanized: toTVResumen(data.Vulcanized),
		Maquinas:   maqs,
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(payload)
}
