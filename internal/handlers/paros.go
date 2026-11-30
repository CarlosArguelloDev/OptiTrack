package handlers

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"optitrack/internal/kpi"
	"optitrack/internal/models"
	"optitrack/internal/repository"
)

// ParosHandler atiende el módulo de Paros Técnicos, Escáner QR y etiquetas QR por máquina.
type ParosHandler struct {
	repo *repository.Repository
	tmpl *template.Template
}

// NewParosHandler construye el handler de paros técnicos reutilizando las plantillas compartidas.
func NewParosHandler(repo *repository.Repository, tmpl *template.Template) *ParosHandler {
	return &ParosHandler{repo: repo, tmpl: tmpl}
}

type parosViewData struct {
	Fecha                 string
	Turno                 string
	FiltroQuery           string
	FiltroMaquinaID       int64
	Paros                 []models.ParoDetalle
	Maquinas              []models.Maquina
	TotalParos            int
	TotalMinutos          int
	MinutosJustificados   int
	MinutosNoJustificados int
	MaquinasAfectadas     int
	MensajeFlash          string
}

type paroMaquinaViewData struct {
	Fecha          string
	Turno          string
	Maquina        models.Maquina
	Asignaciones   []models.AsignacionDetalle
	Operadores     []models.Operador
	Bloques        []string
	BloqueActual   string
	CategoriasParo []models.CategoriaParoOption
	Paros          []models.ParoDetalle
	TotalMinutos   int
	MensajeFlash   string
}

type escanerViewData struct {
	Maquinas []models.Maquina
	Fecha    string
	Turno    string
}

func turnoActual(now time.Time) string {
	h := now.Hour()
	switch {
	case h >= 6 && h < 14:
		return "1er"
	case h >= 14 && h < 22:
		return "2do"
	default:
		return "3er"
	}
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

func (h *ParosHandler) buildParosViewData(ctx context.Context, fecha, turno, q string, maquinaID int64, flash string) (parosViewData, error) {
	paros, err := h.repo.ListParosDetallados(ctx, fecha, turno, maquinaID)
	if err != nil {
		return parosViewData{}, err
	}
	maquinas, err := h.repo.ListMaquinas(ctx)
	if err != nil {
		return parosViewData{}, err
	}

	ql := strings.ToLower(strings.TrimSpace(q))
	filtered := make([]models.ParoDetalle, 0, len(paros))
	maqSet := make(map[int64]struct{})
	var totMin, justMin, noJustMin int
	for _, p := range paros {
		if ql != "" {
			haystack := strings.ToLower(p.MaquinaNombre + " " + p.OperadorNombre + " " + p.OperadorNumEmpleado + " " + p.CategoriaParo + " " + p.Comentarios)
			if !strings.Contains(haystack, ql) {
				continue
			}
		}
		filtered = append(filtered, p)
		totMin += p.Minutos
		if p.EsJustificado {
			justMin += p.Minutos
		} else {
			noJustMin += p.Minutos
		}
		if p.MaquinaID > 0 {
			maqSet[p.MaquinaID] = struct{}{}
		}
	}

	return parosViewData{
		Fecha:                 fecha,
		Turno:                 turno,
		FiltroQuery:           q,
		FiltroMaquinaID:       maquinaID,
		Paros:                 filtered,
		Maquinas:              maquinas,
		TotalParos:            len(filtered),
		TotalMinutos:          totMin,
		MinutosJustificados:   justMin,
		MinutosNoJustificados: noJustMin,
		MaquinasAfectadas:     len(maqSet),
		MensajeFlash:          flash,
	}, nil
}

func (h *ParosHandler) buildParoMaquinaData(ctx context.Context, fecha, turno string, maquinaID int64, flash string) (paroMaquinaViewData, error) {
	maq, err := h.repo.GetMaquinaPorID(ctx, maquinaID)
	if err != nil {
		return paroMaquinaViewData{}, err
	}
	asigs, err := h.repo.GetAsignacionesConDetalles(ctx, fecha, turno)
	if err != nil {
		return paroMaquinaViewData{}, err
	}
	var asignadas []models.AsignacionDetalle
	for _, a := range asigs {
		if a.MaquinaID == maquinaID {
			asignadas = append(asignadas, a)
		}
	}
	operadores, err := h.repo.ListOperadores(ctx)
	if err != nil {
		return paroMaquinaViewData{}, err
	}
	paros, err := h.repo.ListParosDetallados(ctx, fecha, turno, maquinaID)
	if err != nil {
		return paroMaquinaViewData{}, err
	}
	totMin := 0
	for _, p := range paros {
		totMin += p.Minutos
	}
	return paroMaquinaViewData{
		Fecha:          fecha,
		Turno:          turno,
		Maquina:        maq,
		Asignaciones:   asignadas,
		Operadores:     operadores,
		Bloques:        kpi.BloquesTurno(turno, "60m"),
		BloqueActual:   bloqueActual(time.Now(), turno),
		CategoriasParo: kpi.CategoriasParo,
		Paros:          paros,
		TotalMinutos:   totMin,
		MensajeFlash:   flash,
	}, nil
}

// ServeParos renderiza el listado y resumen de paros técnicos del turno.
func (h *ParosHandler) ServeParos(w http.ResponseWriter, r *http.Request) {
	fecha, turno := h.parseFechaTurno(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	maqID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("maquina_id")), 10, 64)

	data, err := h.buildParosViewData(r.Context(), fecha, turno, q, maqID, "")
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

// ServeParoMaquina muestra la pantalla móvil de registro de paro para una máquina escaneada por QR.
func (h *ParosHandler) ServeParoMaquina(w http.ResponseWriter, r *http.Request) {
	maqID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || maqID <= 0 {
		http.Error(w, "ID de máquina inválido", http.StatusBadRequest)
		return
	}
	fecha, turno := h.parseFechaTurno(r)
	data, err := h.buildParoMaquinaData(r.Context(), fecha, turno, maqID, "")
	if err != nil {
		http.Error(w, "Máquina no encontrada: "+err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "paro_maquina.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// RegistrarParo registra un paro técnico desde el flujo QR/móvil y actualiza la lista correspondiente.
func (h *ParosHandler) RegistrarParo(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Formulario inválido", http.StatusBadRequest)
		return
	}
	fecha, turno := h.parseFechaTurno(r)
	maqID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("maquina_id")), 10, 64)
	asigID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("asignacion_id")), 10, 64)
	opID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("operador_id")), 10, 64)
	bloque := strings.TrimSpace(r.FormValue("bloque_horario"))
	categoria := strings.TrimSpace(r.FormValue("categoria_paro"))
	minutos, errMin := strconv.Atoi(strings.TrimSpace(r.FormValue("minutos")))
	comentarios := strings.TrimSpace(r.FormValue("comentarios"))

	if errMin != nil || minutos <= 0 || categoria == "" || bloque == "" {
		http.Error(w, "Datos de paro inválidos (verifica bloque, categoría y minutos > 0)", http.StatusBadRequest)
		return
	}

	if asigID <= 0 {
		if opID <= 0 || maqID <= 0 {
			http.Error(w, "Selecciona el operador responsable de la máquina", http.StatusBadRequest)
			return
		}
		var err error
		asigID, err = h.repo.CreateAsignacion(r.Context(), models.AsignacionTurno{
			Fecha:      fecha,
			Turno:      turno,
			Asistencia: "presente",
			OperadorID: opID,
			MaquinaID:  maqID,
		})
		if err != nil {
			http.Error(w, "Error creando asignación para el paro: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	paro := models.RegistroParo{
		AsignacionID:  asigID,
		BloqueHorario: bloque,
		CategoriaParo: categoria,
		EsJustificado: kpi.EsParoJustificado(categoria),
		Minutos:       minutos,
		Comentarios:   comentarios,
	}
	if err := h.repo.InsertRegistroParo(r.Context(), paro); err != nil {
		http.Error(w, "Error guardando paro técnico: "+err.Error(), http.StatusInternalServerError)
		return
	}

	target := r.Header.Get("HX-Target")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if target == "maquina-paros-list" && maqID > 0 {
		data, err := h.buildParoMaquinaData(r.Context(), fecha, turno, maqID, "Paro técnico registrado.")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := h.tmpl.ExecuteTemplate(w, "paro_maquina_list.html", data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	if target == "paros-list-container" {
		data, err := h.buildParosViewData(r.Context(), fecha, turno, "", maqID, "Paro técnico registrado.")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := h.tmpl.ExecuteTemplate(w, "paros_list.html", data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/paros/maquina/%d?fecha=%s&turno=%s", maqID, fecha, turno), http.StatusSeeOther)
}

// EliminarParo elimina un paro técnico y re-renderiza la lista HTMX correspondiente.
func (h *ParosHandler) EliminarParo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "ID de paro inválido", http.StatusBadRequest)
		return
	}
	if err := h.repo.DeleteRegistroParo(r.Context(), id); err != nil {
		http.Error(w, "Error eliminando paro: "+err.Error(), http.StatusInternalServerError)
		return
	}

	fecha, turno := h.parseFechaTurno(r)
	maqID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("maquina_id")), 10, 64)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	target := r.Header.Get("HX-Target")

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if target == "maquina-paros-list" && maqID > 0 {
		data, err := h.buildParoMaquinaData(r.Context(), fecha, turno, maqID, "Paro eliminado.")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := h.tmpl.ExecuteTemplate(w, "paro_maquina_list.html", data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	data, err := h.buildParosViewData(r.Context(), fecha, turno, q, maqID, "Paro eliminado.")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := h.tmpl.ExecuteTemplate(w, "paros_list.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ServeEscaner renderiza el hub móvil de escáner QR con cámara y fallback manual.
func (h *ParosHandler) ServeEscaner(w http.ResponseWriter, r *http.Request) {
	fecha, turno := h.parseFechaTurno(r)
	maquinas, err := h.repo.ListMaquinas(r.Context())
	if err != nil {
		http.Error(w, "Error cargando máquinas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "escaner.html", escanerViewData{
		Maquinas: maquinas,
		Fecha:    fecha,
		Turno:    turno,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ServeMaquinasQRs renderiza la hoja imprimible de códigos QR para pegar en cada máquina.
func (h *ParosHandler) ServeMaquinasQRs(w http.ResponseWriter, r *http.Request) {
	maquinas, err := h.repo.ListMaquinas(r.Context())
	if err != nil {
		http.Error(w, "Error cargando máquinas: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "paros_qrs.html", struct {
		Maquinas []models.Maquina
	}{Maquinas: maquinas}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
