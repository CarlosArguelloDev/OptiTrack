package handlers

import (
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"optitrack/internal/models"
	"optitrack/internal/repository"
)

// CatalogosHandler gestiona las vistas CRUD de Operadores, Máquinas y Números de Parte.
type CatalogosHandler struct {
	repo *repository.Repository
	tmpl *template.Template
}

// NewCatalogosHandler reutiliza el conjunto de plantillas ya parseado.
func NewCatalogosHandler(repo *repository.Repository, tmpl *template.Template) *CatalogosHandler {
	return &CatalogosHandler{repo: repo, tmpl: tmpl}
}

type operadoresVM struct {
	ActiveTab  string
	Query      string
	ErrorMsg   string
	SuccessMsg string
	Operadores []models.Operador
}

type maquinasVM struct {
	ActiveTab  string
	Query      string
	ErrorMsg   string
	SuccessMsg string
	Maquinas   []models.Maquina
}

type partesVM struct {
	ActiveTab    string
	Query        string
	ErrorMsg     string
	SuccessMsg   string
	NumerosParte []models.NumeroParte
}

// --- OPERADORES ---

func (h *CatalogosHandler) ListOperadores(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	h.renderOperadores(w, r, q, "", "")
}

func (h *CatalogosHandler) CreateOperador(w http.ResponseWriter, r *http.Request) {
	op, q, errMsg := parseOperadorForm(r)
	if errMsg != "" {
		h.renderOperadores(w, r, q, errMsg, "")
		return
	}
	if err := h.repo.CreateOperador(r.Context(), op); err != nil {
		h.renderOperadores(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderOperadores(w, r, q, "", "Operador creado correctamente.")
}

func (h *CatalogosHandler) UpdateOperador(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderOperadores(w, r, "", "ID de operador inválido.", "")
		return
	}
	op, q, errMsg := parseOperadorForm(r)
	if errMsg != "" {
		h.renderOperadores(w, r, q, errMsg, "")
		return
	}
	op.ID = id
	if err := h.repo.UpdateOperador(r.Context(), op); err != nil {
		h.renderOperadores(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderOperadores(w, r, q, "", "Operador actualizado.")
}

func (h *CatalogosHandler) DeleteOperador(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderOperadores(w, r, q, "ID de operador inválido.", "")
		return
	}
	if err := h.repo.DeleteOperador(r.Context(), id); err != nil {
		h.renderOperadores(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderOperadores(w, r, q, "", "Operador eliminado.")
}

func (h *CatalogosHandler) renderOperadores(w http.ResponseWriter, r *http.Request, q, errMsg, okMsg string) {
	ops, err := h.repo.SearchOperadores(r.Context(), q)
	if err != nil {
		http.Error(w, "Error consultando operadores: "+err.Error(), http.StatusInternalServerError)
		return
	}
	vm := operadoresVM{
		ActiveTab:  "operadores",
		Query:      q,
		ErrorMsg:   errMsg,
		SuccessMsg: okMsg,
		Operadores: ops,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "tabla-operadores" {
		if err := h.tmpl.ExecuteTemplate(w, "tabla_operadores.html", vm); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "catalogos_operadores.html", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func parseOperadorForm(r *http.Request) (models.Operador, string, string) {
	if err := r.ParseForm(); err != nil {
		return models.Operador{}, "", "Formulario inválido."
	}
	q := strings.TrimSpace(r.FormValue("q"))
	num := strings.TrimSpace(r.FormValue("numero_empleado"))
	nombre := strings.TrimSpace(r.FormValue("nombre"))
	cc := strings.TrimSpace(r.FormValue("centro_costo"))
	exp, err := strconv.Atoi(strings.TrimSpace(r.FormValue("porcentaje_expertise")))
	if num == "" || nombre == "" {
		return models.Operador{}, q, "Número de empleado y nombre son obligatorios."
	}
	if err != nil || exp < 1 || exp > 100 {
		return models.Operador{}, q, "El porcentaje de expertise debe estar entre 1 y 100."
	}
	return models.Operador{
		NumeroEmpleado:      num,
		Nombre:              nombre,
		CentroCosto:         cc,
		PorcentajeExpertise: exp,
	}, q, ""
}

// --- MÁQUINAS ---

func (h *CatalogosHandler) ListMaquinas(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	h.renderMaquinas(w, r, q, "", "")
}

func (h *CatalogosHandler) CreateMaquina(w http.ResponseWriter, r *http.Request) {
	m, q, errMsg := parseMaquinaForm(r)
	if errMsg != "" {
		h.renderMaquinas(w, r, q, errMsg, "")
		return
	}
	if err := h.repo.CreateMaquina(r.Context(), m); err != nil {
		h.renderMaquinas(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderMaquinas(w, r, q, "", "Máquina creada correctamente.")
}

func (h *CatalogosHandler) UpdateMaquina(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderMaquinas(w, r, "", "ID de máquina inválido.", "")
		return
	}
	m, q, errMsg := parseMaquinaForm(r)
	if errMsg != "" {
		h.renderMaquinas(w, r, q, errMsg, "")
		return
	}
	m.ID = id
	if err := h.repo.UpdateMaquina(r.Context(), m); err != nil {
		h.renderMaquinas(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderMaquinas(w, r, q, "", "Máquina actualizada.")
}

func (h *CatalogosHandler) DeleteMaquina(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderMaquinas(w, r, q, "ID de máquina inválido.", "")
		return
	}
	if err := h.repo.DeleteMaquina(r.Context(), id); err != nil {
		h.renderMaquinas(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderMaquinas(w, r, q, "", "Máquina eliminada.")
}

func (h *CatalogosHandler) renderMaquinas(w http.ResponseWriter, r *http.Request, q, errMsg, okMsg string) {
	maqs, err := h.repo.SearchMaquinas(r.Context(), q)
	if err != nil {
		http.Error(w, "Error consultando máquinas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	vm := maquinasVM{
		ActiveTab:  "maquinas",
		Query:      q,
		ErrorMsg:   errMsg,
		SuccessMsg: okMsg,
		Maquinas:   maqs,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "tabla-maquinas" {
		if err := h.tmpl.ExecuteTemplate(w, "tabla_maquinas.html", vm); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "catalogos_maquinas.html", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func parseMaquinaForm(r *http.Request) (models.Maquina, string, string) {
	if err := r.ParseForm(); err != nil {
		return models.Maquina{}, "", "Formulario inválido."
	}
	q := strings.TrimSpace(r.FormValue("q"))
	nombre := strings.TrimSpace(r.FormValue("nombre"))
	proceso := strings.TrimSpace(r.FormValue("proceso"))
	if nombre == "" {
		return models.Maquina{}, q, "El nombre de la máquina es obligatorio."
	}
	if proceso != "Confection" && proceso != "Vulcanized" {
		return models.Maquina{}, q, "El proceso debe ser Confection o Vulcanized."
	}
	return models.Maquina{Nombre: nombre, Proceso: proceso}, q, ""
}

// --- NÚMEROS DE PARTE / BRANDS ---

func (h *CatalogosHandler) ListPartes(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	h.renderPartes(w, r, q, "", "")
}

func (h *CatalogosHandler) CreateParte(w http.ResponseWriter, r *http.Request) {
	np, q, errMsg := parseParteForm(r)
	if errMsg != "" {
		h.renderPartes(w, r, q, errMsg, "")
		return
	}
	if err := h.repo.CreateNumeroParte(r.Context(), np); err != nil {
		h.renderPartes(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderPartes(w, r, q, "", "Número de parte creado correctamente.")
}

func (h *CatalogosHandler) UpdateParte(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderPartes(w, r, "", "ID de número de parte inválido.", "")
		return
	}
	np, q, errMsg := parseParteForm(r)
	if errMsg != "" {
		h.renderPartes(w, r, q, errMsg, "")
		return
	}
	np.ID = id
	if err := h.repo.UpdateNumeroParte(r.Context(), np); err != nil {
		h.renderPartes(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderPartes(w, r, q, "", "Número de parte actualizado.")
}

func (h *CatalogosHandler) DeleteParte(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderPartes(w, r, q, "ID de número de parte inválido.", "")
		return
	}
	if err := h.repo.DeleteNumeroParte(r.Context(), id); err != nil {
		h.renderPartes(w, r, q, formatRepoError(err), "")
		return
	}
	h.renderPartes(w, r, q, "", "Número de parte eliminado.")
}

func (h *CatalogosHandler) renderPartes(w http.ResponseWriter, r *http.Request, q, errMsg, okMsg string) {
	partes, err := h.repo.SearchNumerosParte(r.Context(), q)
	if err != nil {
		http.Error(w, "Error consultando números de parte: "+err.Error(), http.StatusInternalServerError)
		return
	}
	vm := partesVM{
		ActiveTab:    "partes",
		Query:        q,
		ErrorMsg:     errMsg,
		SuccessMsg:   okMsg,
		NumerosParte: partes,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "tabla-partes" {
		if err := h.tmpl.ExecuteTemplate(w, "tabla_partes.html", vm); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "catalogos_partes.html", vm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func parseParteForm(r *http.Request) (models.NumeroParte, string, string) {
	if err := r.ParseForm(); err != nil {
		return models.NumeroParte{}, "", "Formulario inválido."
	}
	q := strings.TrimSpace(r.FormValue("q"))
	codigo := strings.TrimSpace(r.FormValue("codigo"))
	proceso := strings.TrimSpace(r.FormValue("proceso"))
	pzHr, errPz := strconv.ParseFloat(strings.TrimSpace(r.FormValue("pz_hora_estandar")), 64)
	cavs, errCav := strconv.Atoi(strings.TrimSpace(r.FormValue("cavidades")))
	brandsHr, errBr := strconv.ParseFloat(strings.TrimSpace(r.FormValue("brands_hora")), 64)
	if codigo == "" {
		return models.NumeroParte{}, q, "El código del número de parte es obligatorio."
	}
	if proceso != "Confection" && proceso != "Vulcanized" {
		return models.NumeroParte{}, q, "El proceso debe ser Confection o Vulcanized."
	}
	if errPz != nil || pzHr <= 0 {
		return models.NumeroParte{}, q, "Las piezas/hora estándar deben ser mayores a 0."
	}
	if errCav != nil || cavs <= 0 {
		return models.NumeroParte{}, q, "Las cavidades (piezas por brand) deben ser mayores a 0."
	}
	if errBr != nil || brandsHr < 0 {
		brandsHr = 0
	}
	return models.NumeroParte{
		Codigo:         codigo,
		Proceso:        proceso,
		PzHoraEstandar: pzHr,
		Cavidades:      cavs,
		BrandsHora:     brandsHr,
	}, q, ""
}

func formatRepoError(err error) string {
	switch {
	case errors.Is(err, repository.ErrDuplicateRecord):
		return "Ya existe un registro con ese identificador único."
	case errors.Is(err, repository.ErrRecordInUse):
		return "No se puede eliminar porque tiene asignaciones de turno registradas."
	default:
		return err.Error()
	}
}
