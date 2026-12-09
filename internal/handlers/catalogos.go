package handlers

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"optitrack/internal/kpi"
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
	ActiveTab        string
	Query            string
	Nivel            string
	ProdGroup        string
	Shift            string
	CostCenter       string
	Seniority        string
	ProdGroups       []string
	Shifts           []string
	CostCenters      []string
	SeniorityGroups  []string
	SeniorityOptions []string
	ErrorMsg         string
	SuccessMsg       string
	Operadores       []models.Operador
	CurrentUser      *models.Usuario
}

type maquinasVM struct {
	ActiveTab   string
	Query       string
	Proceso     string
	ErrorMsg    string
	SuccessMsg  string
	Maquinas    []models.Maquina
	CurrentUser *models.Usuario
}

type partesVM struct {
	ActiveTab    string
	Query        string
	Proceso      string
	ErrorMsg     string
	SuccessMsg   string
	NumerosParte []models.NumeroParte
	CurrentUser  *models.Usuario
}

// --- OPERADORES ---

func (h *CatalogosHandler) ListOperadores(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	nivel := strings.TrimSpace(r.URL.Query().Get("nivel"))
	pg := strings.TrimSpace(r.URL.Query().Get("prod_group"))
	sh := strings.TrimSpace(r.URL.Query().Get("shift"))
	cc := strings.TrimSpace(r.URL.Query().Get("cost_center"))
	sen := strings.TrimSpace(r.URL.Query().Get("seniority"))
	h.renderOperadores(w, r, q, nivel, pg, sh, cc, sen, "", "")
}

func (h *CatalogosHandler) CreateOperador(w http.ResponseWriter, r *http.Request) {
	op, q, nivel, errMsg := parseOperadorForm(r)
	if errMsg != "" {
		h.renderOperadores(w, r, q, nivel, "", "", "", "", errMsg, "")
		return
	}
	if err := h.repo.CreateOperador(r.Context(), op); err != nil {
		h.renderOperadores(w, r, q, nivel, "", "", "", "", formatRepoError(err), "")
		return
	}
	h.renderOperadores(w, r, q, nivel, "", "", "", "", "", "Operador creado correctamente.")
}

func (h *CatalogosHandler) UpdateOperador(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderOperadores(w, r, "", "", "", "", "", "", "ID de operador inválido.", "")
		return
	}
	op, q, nivel, errMsg := parseOperadorForm(r)
	if errMsg != "" {
		h.renderOperadores(w, r, q, nivel, "", "", "", "", errMsg, "")
		return
	}
	op.ID = id
	if err := h.repo.UpdateOperador(r.Context(), op); err != nil {
		h.renderOperadores(w, r, q, nivel, "", "", "", "", formatRepoError(err), "")
		return
	}
	h.renderOperadores(w, r, q, nivel, "", "", "", "", "", "Operador actualizado.")
}

func (h *CatalogosHandler) DeleteOperador(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	nivel := strings.TrimSpace(r.URL.Query().Get("nivel"))
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderOperadores(w, r, q, nivel, "", "", "", "", "ID de operador inválido.", "")
		return
	}
	if err := h.repo.DeleteOperador(r.Context(), id); err != nil {
		h.renderOperadores(w, r, q, nivel, "", "", "", "", formatRepoError(err), "")
		return
	}
	h.renderOperadores(w, r, q, nivel, "", "", "", "", "", "Operador eliminado.")
}

// UpdateOperadorExpertise actualiza el nivel (40/60/80/100%) directo desde la tabla de operadores.
func (h *CatalogosHandler) UpdateOperadorExpertise(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID de operador inválido", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	q := strings.TrimSpace(r.FormValue("q"))
	nivel := strings.TrimSpace(r.FormValue("nivel"))
	pg := strings.TrimSpace(r.FormValue("prod_group"))
	sh := strings.TrimSpace(r.FormValue("shift"))
	cc := strings.TrimSpace(r.FormValue("cost_center"))
	sen := strings.TrimSpace(r.FormValue("seniority"))

	exp, err := strconv.Atoi(strings.TrimSpace(r.FormValue("porcentaje_expertise")))
	if err != nil || (exp != 40 && exp != 60 && exp != 80 && exp != 100) {
		h.renderOperadores(w, r, q, nivel, pg, sh, cc, sen, "El expertise debe ser 40, 60, 80 o 100.", "")
		return
	}
	if err := h.repo.UpdateOperadorExpertise(r.Context(), id, exp); err != nil {
		h.renderOperadores(w, r, q, nivel, pg, sh, cc, sen, formatRepoError(err), "")
		return
	}
	h.renderOperadores(w, r, q, nivel, pg, sh, cc, sen, "", fmt.Sprintf("Expertise actualizado a %d%%.", exp))
}

func (h *CatalogosHandler) renderOperadores(w http.ResponseWriter, r *http.Request, q, nivel, pg, sh, cc, sen, errMsg, okMsg string) {
	allOps, err := h.repo.ListOperadores(r.Context())
	if err != nil {
		http.Error(w, "Error consultando operadores: "+err.Error(), http.StatusInternalServerError)
		return
	}
	pgSet, shSet, ccSet, senSet := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	for _, o := range allOps {
		if o.ProdGroup != "" {
			pgSet[o.ProdGroup] = struct{}{}
		}
		if o.Shift != "" {
			shSet[o.Shift] = struct{}{}
		}
		if o.CostCenter != "" {
			ccSet[o.CostCenter] = struct{}{}
		}
		if o.SeniorityGroup != "" {
			senSet[o.SeniorityGroup] = struct{}{}
		}
	}

	ops, err := h.repo.SearchOperadores(r.Context(), q)
	if err != nil {
		http.Error(w, "Error consultando operadores: "+err.Error(), http.StatusInternalServerError)
		return
	}

	filtered := make([]models.Operador, 0, len(ops))
	for _, o := range ops {
		if nivel == "aprendiz" && o.PorcentajeExpertise >= 100 {
			continue
		}
		if nivel == "estandar" && o.PorcentajeExpertise != 100 {
			continue
		}
		if pg != "" && o.ProdGroup != pg {
			continue
		}
		if sh != "" && o.Shift != sh {
			continue
		}
		if cc != "" && o.CostCenter != cc {
			continue
		}
		if sen != "" && o.SeniorityGroup != sen {
			continue
		}
		filtered = append(filtered, o)
	}

	vm := operadoresVM{
		ActiveTab:        "operadores",
		Query:            q,
		Nivel:            nivel,
		ProdGroup:        pg,
		Shift:            sh,
		CostCenter:       cc,
		Seniority:        sen,
		ProdGroups:       sortedSetKeys(pgSet),
		Shifts:           sortedSetKeys(shSet),
		CostCenters:      sortedSetKeys(ccSet),
		SeniorityGroups:  sortedSetKeys(senSet),
		SeniorityOptions: kpi.SeniorityGroupsCatalogo,
		ErrorMsg:         errMsg,
		SuccessMsg:       okMsg,
		Operadores:       filtered,
		CurrentUser:      CurrentUser(r),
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

func sortedSetKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func parseOperadorForm(r *http.Request) (models.Operador, string, string, string) {
	if err := r.ParseForm(); err != nil {
		return models.Operador{}, "", "", "Formulario inválido."
	}
	q := strings.TrimSpace(r.FormValue("q"))
	nivel := strings.TrimSpace(r.FormValue("nivel"))
	num := strings.TrimSpace(r.FormValue("numero_empleado"))
	nombre := strings.TrimSpace(r.FormValue("nombre"))
	pg := strings.TrimSpace(r.FormValue("prod_group"))
	sh := strings.TrimSpace(r.FormValue("shift"))
	cc := strings.TrimSpace(r.FormValue("cc"))
	costCenter := strings.TrimSpace(r.FormValue("cost_center"))
	sen := strings.TrimSpace(r.FormValue("seniority_group"))
	gender := strings.TrimSpace(r.FormValue("gender"))
	fechaIngreso := strings.TrimSpace(r.FormValue("fecha_ingreso"))
	pos := strings.TrimSpace(r.FormValue("position"))
	fullCC := strings.TrimSpace(r.FormValue("full_cost_center"))
	if fullCC == "" && cc != "" && costCenter != "" {
		fullCC = cc + "-" + costCenter
	}
	exp, err := strconv.Atoi(strings.TrimSpace(r.FormValue("porcentaje_expertise")))
	if num == "" || nombre == "" {
		return models.Operador{}, q, nivel, "Número de empleado y nombre son obligatorios."
	}
	if err != nil || (exp != 40 && exp != 60 && exp != 80 && exp != 100) {
		return models.Operador{}, q, nivel, "El porcentaje de expertise debe ser 40, 60, 80 o 100."
	}
	return models.Operador{
		NumeroEmpleado:      num,
		Nombre:              nombre,
		Gender:              gender,
		FechaIngreso:        fechaIngreso,
		SeniorityGroup:      sen,
		ProdGroup:           pg,
		Shift:               sh,
		Position:            pos,
		CC:                  cc,
		CostCenter:          costCenter,
		FullCostCenter:      fullCC,
		CentroCosto:         pg,
		PorcentajeExpertise: exp,
	}, q, nivel, ""
}

// --- MÁQUINAS ---

func (h *CatalogosHandler) ListMaquinas(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	proc := strings.TrimSpace(r.URL.Query().Get("proceso"))
	h.renderMaquinas(w, r, q, proc, "", "")
}

func (h *CatalogosHandler) CreateMaquina(w http.ResponseWriter, r *http.Request) {
	m, q, proc, errMsg := parseMaquinaForm(r)
	if errMsg != "" {
		h.renderMaquinas(w, r, q, proc, errMsg, "")
		return
	}
	if err := h.repo.CreateMaquina(r.Context(), m); err != nil {
		h.renderMaquinas(w, r, q, proc, formatRepoError(err), "")
		return
	}
	h.renderMaquinas(w, r, q, proc, "", "Máquina creada correctamente.")
}

func (h *CatalogosHandler) UpdateMaquina(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderMaquinas(w, r, "", "", "ID de máquina inválido.", "")
		return
	}
	m, q, proc, errMsg := parseMaquinaForm(r)
	if errMsg != "" {
		h.renderMaquinas(w, r, q, proc, errMsg, "")
		return
	}
	m.ID = id
	if err := h.repo.UpdateMaquina(r.Context(), m); err != nil {
		h.renderMaquinas(w, r, q, proc, formatRepoError(err), "")
		return
	}
	h.renderMaquinas(w, r, q, proc, "", "Máquina actualizada.")
}

func (h *CatalogosHandler) DeleteMaquina(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	proc := strings.TrimSpace(r.URL.Query().Get("proceso"))
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderMaquinas(w, r, q, proc, "ID de máquina inválido.", "")
		return
	}
	if err := h.repo.DeleteMaquina(r.Context(), id); err != nil {
		h.renderMaquinas(w, r, q, proc, formatRepoError(err), "")
		return
	}
	h.renderMaquinas(w, r, q, proc, "", "Máquina eliminada.")
}

func (h *CatalogosHandler) renderMaquinas(w http.ResponseWriter, r *http.Request, q, proc, errMsg, okMsg string) {
	maqs, err := h.repo.SearchMaquinas(r.Context(), q)
	if err != nil {
		http.Error(w, "Error consultando máquinas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if proc == "Confection" || proc == "Vulcanized" {
		filtered := make([]models.Maquina, 0, len(maqs))
		for _, m := range maqs {
			if m.Proceso == proc {
				filtered = append(filtered, m)
			}
		}
		maqs = filtered
	} else {
		proc = ""
	}
	vm := maquinasVM{
		ActiveTab:  "maquinas",
		Query:      q,
		Proceso:    proc,
		ErrorMsg:    errMsg,
		SuccessMsg:  okMsg,
		Maquinas:    maqs,
		CurrentUser: CurrentUser(r),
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

func parseMaquinaForm(r *http.Request) (models.Maquina, string, string, string) {
	if err := r.ParseForm(); err != nil {
		return models.Maquina{}, "", "", "Formulario inválido."
	}
	q := strings.TrimSpace(r.FormValue("q"))
	procFiltro := strings.TrimSpace(r.FormValue("filtro_proceso"))
	nombre := strings.TrimSpace(r.FormValue("nombre"))
	proceso := strings.TrimSpace(r.FormValue("proceso"))
	if nombre == "" {
		return models.Maquina{}, q, procFiltro, "El nombre de la máquina es obligatorio."
	}
	if proceso != "Confection" && proceso != "Vulcanized" {
		return models.Maquina{}, q, procFiltro, "El proceso debe ser Confection o Vulcanized."
	}
	return models.Maquina{Nombre: nombre, Proceso: proceso}, q, procFiltro, ""
}

// --- NÚMEROS DE PARTE / BRANDS ---

func (h *CatalogosHandler) ListPartes(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	proc := strings.TrimSpace(r.URL.Query().Get("proceso"))
	h.renderPartes(w, r, q, proc, "", "")
}

func (h *CatalogosHandler) CreateParte(w http.ResponseWriter, r *http.Request) {
	np, q, proc, errMsg := parseParteForm(r)
	if errMsg != "" {
		h.renderPartes(w, r, q, proc, errMsg, "")
		return
	}
	if err := h.repo.CreateNumeroParte(r.Context(), np); err != nil {
		h.renderPartes(w, r, q, proc, formatRepoError(err), "")
		return
	}
	h.renderPartes(w, r, q, proc, "", "Número de parte creado correctamente.")
}

func (h *CatalogosHandler) UpdateParte(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderPartes(w, r, "", "", "ID de número de parte inválido.", "")
		return
	}
	np, q, proc, errMsg := parseParteForm(r)
	if errMsg != "" {
		h.renderPartes(w, r, q, proc, errMsg, "")
		return
	}
	np.ID = id
	if err := h.repo.UpdateNumeroParte(r.Context(), np); err != nil {
		h.renderPartes(w, r, q, proc, formatRepoError(err), "")
		return
	}
	h.renderPartes(w, r, q, proc, "", "Número de parte actualizado.")
}

func (h *CatalogosHandler) DeleteParte(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	proc := strings.TrimSpace(r.URL.Query().Get("proceso"))
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderPartes(w, r, q, proc, "ID de número de parte inválido.", "")
		return
	}
	if err := h.repo.DeleteNumeroParte(r.Context(), id); err != nil {
		h.renderPartes(w, r, q, proc, formatRepoError(err), "")
		return
	}
	h.renderPartes(w, r, q, proc, "", "Número de parte eliminado.")
}

func (h *CatalogosHandler) renderPartes(w http.ResponseWriter, r *http.Request, q, proc, errMsg, okMsg string) {
	partes, err := h.repo.SearchNumerosParte(r.Context(), q)
	if err != nil {
		http.Error(w, "Error consultando números de parte: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if proc == "Confection" || proc == "Vulcanized" {
		filtered := make([]models.NumeroParte, 0, len(partes))
		for _, p := range partes {
			if p.Proceso == proc {
				filtered = append(filtered, p)
			}
		}
		partes = filtered
	} else {
		proc = ""
	}
	vm := partesVM{
		ActiveTab:    "partes",
		Query:        q,
		Proceso:      proc,
		ErrorMsg:     errMsg,
		SuccessMsg:   okMsg,
		NumerosParte: partes,
		CurrentUser:  CurrentUser(r),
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

func parseParteForm(r *http.Request) (models.NumeroParte, string, string, string) {
	if err := r.ParseForm(); err != nil {
		return models.NumeroParte{}, "", "", "Formulario inválido."
	}
	q := strings.TrimSpace(r.FormValue("q"))
	procFiltro := strings.TrimSpace(r.FormValue("filtro_proceso"))
	codigo := strings.TrimSpace(r.FormValue("codigo"))
	material := strings.TrimSpace(r.FormValue("material"))
	desc := strings.TrimSpace(r.FormValue("descripcion"))
	workCtr := strings.TrimSpace(r.FormValue("work_ctr"))
	proceso := strings.TrimSpace(r.FormValue("proceso"))
	pzHr, errPz := strconv.ParseFloat(strings.TrimSpace(r.FormValue("pz_hora_estandar")), 64)
	minPz, _ := strconv.ParseFloat(strings.TrimSpace(r.FormValue("min_por_pz")), 64)
	kgPz, _ := strconv.ParseFloat(strings.TrimSpace(r.FormValue("kg_por_pz")), 64)
	cavs, errCav := strconv.Atoi(strings.TrimSpace(r.FormValue("cavidades")))
	brandsHr, errBr := strconv.ParseFloat(strings.TrimSpace(r.FormValue("brands_hora")), 64)
	if codigo == "" {
		return models.NumeroParte{}, q, procFiltro, "El código del número de parte es obligatorio."
	}
	if proceso != "Confection" && proceso != "Vulcanized" {
		return models.NumeroParte{}, q, procFiltro, "El proceso debe ser Confection o Vulcanized."
	}
	if errPz != nil || pzHr <= 0 {
		return models.NumeroParte{}, q, procFiltro, "Las piezas/hora estándar deben ser mayores a 0."
	}
	if errCav != nil || cavs <= 0 {
		return models.NumeroParte{}, q, procFiltro, "Las cavidades (piezas por brand) deben ser mayores a 0."
	}
	if errBr != nil || brandsHr < 0 {
		brandsHr = 0
	}
	if minPz <= 0 && pzHr > 0 {
		minPz = 60.0 / pzHr
	}
	return models.NumeroParte{
		Codigo:         codigo,
		Material:       material,
		Descripcion:    desc,
		WorkCtr:        workCtr,
		Proceso:        proceso,
		PzHoraEstandar: pzHr,
		MinPorPz:       minPz,
		KgPorPz:        kgPz,
		Cavidades:      cavs,
		BrandsHora:     brandsHr,
	}, q, procFiltro, ""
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
