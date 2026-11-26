package handlers

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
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

// NewDashboardHandler parsea las plantillas embebidas y construye el handler.
func NewDashboardHandler(repo *repository.Repository, templateFS fs.FS) (*DashboardHandler, error) {
	funcs := template.FuncMap{
		"mul100": func(v float64) float64 { return v * 100.0 },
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

// ServeDashboard arma la matriz principal (Operador/Máquina x Bloques Horarios) y renderiza HTML o parcial HTMX.
func (h *DashboardHandler) ServeDashboard(w http.ResponseWriter, r *http.Request) {
	fecha, turno, granularidad := parseFiltros(r)

	data, err := h.buildDashboardData(r.Context(), fecha, turno, granularidad)
	if err != nil {
		http.Error(w, "Error cargando datos del dashboard: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Request") == "true" {
		if err := h.tmpl.ExecuteTemplate(w, "matrix.html", data); err != nil {
			http.Error(w, "Error renderizando matriz: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "dashboard.html", data); err != nil {
		http.Error(w, "Error renderizando dashboard: "+err.Error(), http.StatusInternalServerError)
	}
}

// CreateAsignacion registra una nueva asignación de turno y devuelve la matriz actualizada.
func (h *DashboardHandler) CreateAsignacion(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	fecha, turno, granularidad := parseFiltrosFromForm(r)
	opID, err1 := strconv.ParseInt(r.FormValue("operador_id"), 10, 64)
	maqID, err2 := strconv.ParseInt(r.FormValue("maquina_id"), 10, 64)
	npID, err3 := strconv.ParseInt(r.FormValue("numero_parte_id"), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		http.Error(w, "IDs de catálogo inválidos", http.StatusBadRequest)
		return
	}

	asig := models.AsignacionTurno{
		Fecha:         fecha,
		Turno:         turno,
		Supervisor:    strings.TrimSpace(r.FormValue("supervisor")),
		OperadorID:    opID,
		MaquinaID:     maqID,
		NumeroParteID: npID,
	}
	if _, err := h.repo.CreateAsignacion(r.Context(), asig); err != nil {
		http.Error(w, "Error creando asignación: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h.renderMatrix(w, r, fecha, turno, granularidad)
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

	fecha, turno, granularidad := parseFiltrosFromForm(r)
	h.renderMatrix(w, r, fecha, turno, granularidad)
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

	fecha, turno, granularidad := parseFiltrosFromForm(r)
	h.renderMatrix(w, r, fecha, turno, granularidad)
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
	fecha, turno, granularidad := parseFiltros(r)
	h.renderMatrix(w, r, fecha, turno, granularidad)
}

// GetCeldaModal devuelve el modal HTMX con los datos actuales de producción y paros del bloque.
func (h *DashboardHandler) GetCeldaModal(w http.ResponseWriter, r *http.Request) {
	asigID, err := strconv.ParseInt(r.URL.Query().Get("asignacion_id"), 10, 64)
	bloque := strings.TrimSpace(r.URL.Query().Get("bloque"))
	if err != nil || bloque == "" {
		http.Error(w, "Parámetros inválidos", http.StatusBadRequest)
		return
	}
	fecha, turno, granularidad := parseFiltros(r)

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
		Asignacion     models.AsignacionDetalle
		Bloque         string
		Fecha          string
		Turno          string
		Granularidad   string
		Celda          models.CeldaBloque
		CategoriasParo []models.CategoriaParoOption
	}{
		Asignacion:     asig,
		Bloque:         bloque,
		Fecha:          fecha,
		Turno:          turno,
		Granularidad:   granularidad,
		Celda:          celda,
		CategoriasParo: kpi.CategoriasParo,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "cell_modal.html", vm); err != nil {
		http.Error(w, "Error renderizando modal: "+err.Error(), http.StatusInternalServerError)
	}
}

func (h *DashboardHandler) renderMatrix(w http.ResponseWriter, r *http.Request, fecha, turno, granularidad string) {
	data, err := h.buildDashboardData(r.Context(), fecha, turno, granularidad)
	if err != nil {
		http.Error(w, "Error reconstruyendo matriz: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "matrix.html", data); err != nil {
		http.Error(w, "Error renderizando matriz: "+err.Error(), http.StatusInternalServerError)
	}
}

func (h *DashboardHandler) buildDashboardData(ctx context.Context, fecha, turno, granularidad string) (models.DashboardData, error) {
	bloques := kpi.BloquesTurno(turno, granularidad)

	asignaciones, err := h.repo.GetAsignacionesConDetalles(ctx, fecha, turno)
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

	filas := make([]models.FilaMatriz, 0, len(asignaciones))
	var globales models.KPIsGlobales
	globales.TotalAsignaciones = len(asignaciones)

	var sumProdGlobal, sumOEEGlobal float64
	var filasConDatos int

	for _, asig := range asignaciones {
		asig.PzHoraMetaAjustada = kpi.MetaAjustadaPorExpertise(asig.PzHoraEstandar, asig.OperadorExpertise)
		fila := models.FilaMatriz{
			Asignacion: asig,
			Celdas:     make([]models.CeldaBloque, 0, len(bloques)),
		}
		var horasConDatos float64
		var filaTieneDatos bool

		for _, b := range bloques {
			celda := calcularCelda(asig, b, prodMap[asig.ID], paroMap[asig.ID])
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

		if filaTieneDatos && horasConDatos > 0 {
			fila.ProductividadTurno = kpi.CalcularProductividadNeta(fila.TotalPzOK, asig.PzHoraMetaAjustada, horasConDatos, fila.TotalMinParoJust)
			fila.OEETurno = kpi.CalcularOEE(fila.TotalPzOK, fila.TotalScrap, asig.PzHoraMetaAjustada, horasConDatos, fila.TotalMinParoTotal, fila.TotalMinParoJust)
			fila.SemaforoTurno = kpi.Semaforo(fila.ProductividadTurno, true)
			sumProdGlobal += fila.ProductividadTurno
			sumOEEGlobal += fila.OEETurno
			filasConDatos++
		} else {
			fila.SemaforoTurno = "sin_datos"
		}

		globales.TotalPzOK += fila.TotalPzOK
		globales.TotalScrap += fila.TotalScrap
		globales.TotalBrands += fila.TotalBrands

		filas = append(filas, fila)
	}

	if totalPz := globales.TotalPzOK + globales.TotalScrap; totalPz > 0 {
		globales.PorcentajeScrap = (float64(globales.TotalScrap) / float64(totalPz)) * 100.0
	}
	if filasConDatos > 0 {
		globales.ProductividadMedia = sumProdGlobal / float64(filasConDatos)
		globales.OEEMedio = sumOEEGlobal / float64(filasConDatos)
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

	return models.DashboardData{
		Fecha:          fecha,
		Turno:          turno,
		Granularidad:   granularidad,
		Bloques:        bloques,
		Filas:          filas,
		KPIsGlobales:   globales,
		Operadores:     operadores,
		Maquinas:       maquinas,
		NumerosParte:   partes,
		CategoriasParo: kpi.CategoriasParo,
		Supervisores:   kpi.SupervisoresCatalogo,
	}, nil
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

func parseFiltros(r *http.Request) (fecha, turno, granularidad string) {
	return normalizeFiltros(r.URL.Query().Get("fecha"), r.URL.Query().Get("turno"), r.URL.Query().Get("granularidad"))
}

func parseFiltrosFromForm(r *http.Request) (fecha, turno, granularidad string) {
	return normalizeFiltros(r.FormValue("fecha"), r.FormValue("turno"), r.FormValue("granularidad"))
}

func normalizeFiltros(fecha, turno, granularidad string) (string, string, string) {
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
	return fecha, turno, granularidad
}
