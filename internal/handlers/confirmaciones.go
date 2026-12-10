package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"optitrack/internal/models"
)

type confirmacionesViewData struct {
	Filtro      models.ConfirmacionSAPFiltro
	PageData    models.ConfirmacionesSAPPage
	Bloques     []string
	HasPrev     bool
	HasNext     bool
	PrevPage    int
	NextPage    int
	CurrentUser *models.Usuario
}

// ServeConfirmaciones muestra la tabla paginada (50/página) y filtrable de confirmaciones_sap
// exclusivamente para Administrador y Jefe de Producción.
func (h *DashboardHandler) ServeConfirmaciones(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	hoy := time.Now().Format("2006-01-02")

	fechaIni := strings.TrimSpace(q.Get("fecha_inicio"))
	fechaFin := strings.TrimSpace(q.Get("fecha_fin"))
	// Si no viene ningún parámetro (carga inicial), mostrar el día de hoy por defecto.
	if len(q) == 0 {
		fechaIni = hoy
		fechaFin = hoy
	}

	page, _ := strconv.Atoi(strings.TrimSpace(q.Get("page")))
	if page < 1 {
		page = 1
	}

	filtro := models.ConfirmacionSAPFiltro{
		FechaInicio: fechaIni,
		FechaFin:    fechaFin,
		Turno:       strings.TrimSpace(q.Get("turno")),
		Proceso:     strings.TrimSpace(q.Get("proceso")),
		Bloque:      strings.TrimSpace(q.Get("bloque")),
		Query:       strings.TrimSpace(q.Get("q")),
		Page:        page,
		PageSize:    50,
	}

	pageData, err := h.repo.SearchConfirmacionesSAP(r.Context(), filtro)
	if err != nil {
		http.Error(w, "Error consultando confirmaciones SAP: "+err.Error(), http.StatusInternalServerError)
		return
	}

	bloques := make([]string, 0, 24)
	for hh := 0; hh < 24; hh++ {
		bloques = append(bloques, formatBloque24(hh))
	}

	vm := confirmacionesViewData{
		Filtro:      filtro,
		PageData:    pageData,
		Bloques:     bloques,
		HasPrev:     pageData.Page > 1,
		HasNext:     pageData.Page < pageData.TotalPages,
		PrevPage:    pageData.Page - 1,
		NextPage:    pageData.Page + 1,
		CurrentUser: CurrentUser(r),
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "tabla-confirmaciones" {
		if err := h.tmpl.ExecuteTemplate(w, "tabla_confirmaciones.html", vm); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "confirmaciones.html", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func formatBloque24(hh int) string {
	next := (hh + 1) % 24
	return twoDigits(hh) + ":00-" + twoDigits(next) + ":00"
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}
