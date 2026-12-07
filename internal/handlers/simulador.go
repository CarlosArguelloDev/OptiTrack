package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"optitrack/internal/kpi"
	"optitrack/internal/models"
)

type simOperadorDef struct {
	Numero     string
	Nombre     string
	Asistencia string
	TipoFalta  string
	Maquinas   []string
	EfRatio    float64
	ScrapEvery int
}

var simConfection20261203 = []simOperadorDef{
	{Numero: "32600263", Nombre: "ANTONIA OSORNIO ALCANTAR", Asistencia: "presente", Maquinas: []string{"CK UBS10", "CK UBS5"}, EfRatio: 0.94, ScrapEvery: 0},
	{Numero: "32600230", Nombre: "ARELY PICHARDO GOMEZ", Asistencia: "presente", Maquinas: []string{"CK UBS8"}, EfRatio: 0.96, ScrapEvery: 0},
	{Numero: "32600277", Nombre: "EVELYN CYTLALI MEJIA CRUZ", Asistencia: "presente", Maquinas: []string{"SCK 004"}, EfRatio: 0.89, ScrapEvery: 3},
	{Numero: "32600307", Nombre: "GISELA ALCANTARA GALVAN", Asistencia: "presente", Maquinas: []string{"CK UBS6"}, EfRatio: 0.78, ScrapEvery: 2},
	{Numero: "32600077", Nombre: "GLADYS SANCHEZ MARTINEZ", Asistencia: "presente", Maquinas: []string{"SCK 002"}, EfRatio: 0.92, ScrapEvery: 0},
	{Numero: "32600302", Nombre: "MARIA DE LOS ANGELES HERNANDEZ DIAZ", Asistencia: "presente", Maquinas: []string{"CK UBS4"}, EfRatio: 0.82, ScrapEvery: 4},
	{Numero: "32600272", Nombre: "MARIA ISABEL GARCIA PIÑA", Asistencia: "presente", Maquinas: []string{"CK UBS7"}, EfRatio: 0.67, ScrapEvery: 2},
	{Numero: "32600303", Nombre: "MARICELA RODRIGUEZ VILLA", Asistencia: "presente", Maquinas: []string{"CK UBS2"}, EfRatio: 0.91, ScrapEvery: 0},
	{Numero: "32600135", Nombre: "PEDRO RAMSES JIMENEZ PATIÑO", Asistencia: "presente", Maquinas: []string{"CB KSU1"}, EfRatio: 0.86, ScrapEvery: 4},
	{Numero: "32600170", Nombre: "SILVIA GONZALEZ RAMIREZ", Asistencia: "presente", Maquinas: []string{"CK UBS1"}, EfRatio: 0.95, ScrapEvery: 0},
	{Numero: "32600306", Nombre: "VIOLETA GERALDINE RAMOS MARTINEZ", Asistencia: "presente", Maquinas: []string{"CK UBS3"}, EfRatio: 0.80, ScrapEvery: 3},
	{Numero: "32600126", Nombre: "ZELENEC ISSIS URBAN GUTIERREZ", Asistencia: "presente", Maquinas: []string{"SCK 003"}, EfRatio: 0.98, ScrapEvery: 0},
	{Numero: "32600187", Nombre: "MARGARITA SANCHEZ FLORES", Asistencia: "falta", TipoFalta: "0500 - Enfermedad General"},
	{Numero: "32600256", Nombre: "MARIA ERENDIRA BRAVO FIGUEROA", Asistencia: "falta", TipoFalta: "0300 - Ausentismo Injustificado"},
}

type simHoraSlot struct {
	HoraNum   int
	Bloque    string
	Cargada   bool
	Registros int
}

type simuladorViewData struct {
	Fecha             string
	Turno             string
	TotalPaseLista    int
	TotalConfirmacion int
	Horas             []simHoraSlot
	MensajeFlash      string
	ErrorMsg          string
	CurrentUser       *models.Usuario
}

func simBloquesTurno1() []string {
	return []string{
		"06:00-07:00",
		"07:00-08:00",
		"08:00-09:00",
		"09:00-10:00",
		"10:00-11:00",
		"11:00-12:00",
		"12:00-13:00",
		"13:00-14:00",
		"14:00-15:00",
	}
}

func (h *DashboardHandler) ensureSimPaseLista(ctx context.Context, fecha string) error {
	ops, err := h.repo.ListOperadores(ctx)
	if err != nil {
		return err
	}
	opByNum := make(map[string]models.Operador, len(ops))
	for _, o := range ops {
		opByNum[o.NumeroEmpleado] = o
	}
	maqs, err := h.repo.ListMaquinas(ctx)
	if err != nil {
		return err
	}
	maqByName := make(map[string]models.Maquina, len(maqs))
	for _, m := range maqs {
		maqByName[m.Nombre] = m
	}

	for _, def := range simConfection20261203 {
		op, ok := opByNum[def.Numero]
		if !ok {
			continue
		}
		var maqIDs []int64
		for _, mn := range def.Maquinas {
			if m, okM := maqByName[mn]; okM {
				maqIDs = append(maqIDs, m.ID)
			}
		}
		if def.Asistencia == "presente" && len(maqIDs) == 0 {
			continue
		}
		if err := h.repo.SyncPaseListaOperador(ctx, fecha, "1er", "Gemma y Miguel", def.Asistencia, def.TipoFalta, op.ID, maqIDs); err != nil {
			return err
		}
	}
	return nil
}

func (h *DashboardHandler) renderSimulador(w http.ResponseWriter, r *http.Request, fecha, flash, errMsg string) {
	asigs, err := h.repo.GetAsignacionesConDetalles(r.Context(), fecha, "1er")
	if err != nil {
		http.Error(w, "Error leyendo pase de lista: "+err.Error(), http.StatusInternalServerError)
		return
	}
	confs, err := h.repo.GetConfirmacionesPorFechaTurno(r.Context(), fecha, "1er")
	if err != nil {
		http.Error(w, "Error leyendo confirmaciones: "+err.Error(), http.StatusInternalServerError)
		return
	}

	porBloque := make(map[string]int)
	for _, c := range confs {
		porBloque[c.BloqueHorario]++
	}
	bloques := simBloquesTurno1()
	slots := make([]simHoraSlot, len(bloques))
	for i, b := range bloques {
		cnt := porBloque[b]
		slots[i] = simHoraSlot{
			HoraNum:   i + 1,
			Bloque:    b,
			Cargada:   cnt > 0,
			Registros: cnt,
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "simulador.html", simuladorViewData{
		Fecha:             fecha,
		Turno:             "1er",
		TotalPaseLista:    len(asigs),
		TotalConfirmacion: len(confs),
		Horas:             slots,
		MensajeFlash:      flash,
		ErrorMsg:          errMsg,
		CurrentUser:       CurrentUser(r),
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func parseSimFecha(r *http.Request) string {
	f := strings.TrimSpace(r.FormValue("fecha"))
	if f == "" {
		f = strings.TrimSpace(r.URL.Query().Get("fecha"))
	}
	if f == "" {
		f = time.Now().Format("2006-01-02")
	}
	return f
}

// ServeSimulador muestra la página oculta para simular hora por hora el 1er turno de Confection.
func (h *DashboardHandler) ServeSimulador(w http.ResponseWriter, r *http.Request) {
	h.renderSimulador(w, r, parseSimFecha(r), "", "")
}

// SimuladorIniciar reinicia el 1er turno de la fecha dada con el pase de lista base (14 operadores Confection).
func (h *DashboardHandler) SimuladorIniciar(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	fecha := parseSimFecha(r)
	if err := h.repo.DeleteTurnoCompleto(r.Context(), fecha, "1er"); err != nil {
		h.renderSimulador(w, r, fecha, "", "Error reiniciando turno: "+err.Error())
		return
	}
	if err := h.ensureSimPaseLista(r.Context(), fecha); err != nil {
		h.renderSimulador(w, r, fecha, "", "Error sembrando pase de lista: "+err.Error())
		return
	}
	h.renderSimulador(w, r, fecha, fmt.Sprintf("Pase de lista reiniciado para %s (1er Turno, 14 operadores Confection).", fecha), "")
}

// SimuladorAgregarHora agrega 2 confirmaciones SAP por operador presente en el bloque horario (1..9).
func (h *DashboardHandler) SimuladorAgregarHora(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	fecha := parseSimFecha(r)
	horaNum, err := strconv.Atoi(strings.TrimSpace(r.FormValue("hora")))
	bloques := simBloquesTurno1()
	if err != nil || horaNum < 1 || horaNum > len(bloques) {
		h.renderSimulador(w, r, fecha, "", "Hora inválida (debe ser 1 a 9).")
		return
	}
	bloque := bloques[horaNum-1]

	asigs, err := h.repo.GetAsignacionesConDetalles(r.Context(), fecha, "1er")
	if err != nil {
		h.renderSimulador(w, r, fecha, "", err.Error())
		return
	}
	if len(asigs) == 0 {
		if err := h.ensureSimPaseLista(r.Context(), fecha); err != nil {
			h.renderSimulador(w, r, fecha, "", "Error creando pase de lista base: "+err.Error())
			return
		}
		asigs, err = h.repo.GetAsignacionesConDetalles(r.Context(), fecha, "1er")
		if err != nil {
			h.renderSimulador(w, r, fecha, "", err.Error())
			return
		}
	}

	if err := h.repo.DeleteConfirmacionesBloque(r.Context(), fecha, "1er", bloque); err != nil {
		h.renderSimulador(w, r, fecha, "", "Error limpiando bloque: "+err.Error())
		return
	}

	horaWave := []float64{0.83, 0.95, 1.06, 1.09, 0.87, 1.01, 1.07, 0.90, 1.04}
	wave := horaWave[horaNum-1]

	hh := 5 + horaNum // Hora 1 -> 06, Hora 9 -> 14
	inserted := 0
	for oi, def := range simConfection20261203 {
		if def.Asistencia != "presente" {
			continue
		}
		varFactor := 1.0 + float64(((horaNum+oi)%3)-1)*0.03
		totalMinHora := 60.0 * def.EfRatio * wave * varFactor
		for sub := 1; sub <= 2; sub++ {
			minPart := 25
			if sub == 2 {
				minPart = 55
			}
			pzOK := 16 + ((oi + horaNum + sub) % 6)
			if len(def.Maquinas) > 1 {
				pzOK = pzOK * len(def.Maquinas)
			}
			scrap := 0
			if def.ScrapEvery > 0 && (horaNum+sub)%def.ScrapEvery == 0 {
				scrap = 1
			}
			minEst := math.Round((totalMinHora/2.0)*100) / 100
			if err := h.repo.InsertConfirmacionSAP(r.Context(), models.ConfirmacionSAP{
				ConfNo:          fmt.Sprintf("SIM%d%02d", horaNum, oi+1),
				Counter:         sub,
				Fecha:           fecha,
				Turno:           "1er",
				HoraLocal:       fmt.Sprintf("%02d:%02d:00", hh, minPart),
				BloqueHorario:   bloque,
				Proceso:         "Confection",
				WorkCtr:         "UKG05",
				Material:        "1211705",
				Descripcion:     "13 1641 O600 OM00",
				OperadorNumero:  def.Numero,
				PzOK:            pzOK,
				PzScrap:         scrap,
				Brands:          float64(maxInt(1, len(def.Maquinas))),
				MinutosEstandar: minEst,
				KG:              math.Round(float64(pzOK)*0.48*1000) / 1000,
			}); err != nil {
				h.renderSimulador(w, r, fecha, "", "Error insertando confirmación: "+err.Error())
				return
			}
			inserted++
		}
	}

	paroMsg := ""
	if pDef, ok := simParosPrimerasHoras[horaNum]; ok {
		for _, a := range asigs {
			if a.MaquinaNombre != pDef.MaquinaNombre {
				continue
			}
			horaInicio := fecha + " " + pDef.HoraInicio
			horaAtencion := fecha + " " + pDef.HoraAtencion
			horaFin := fecha + " " + pDef.HoraFin
			if err := h.repo.DeleteParosSimuladosBloque(r.Context(), fecha, "1er", a.ID, bloque, horaInicio); err != nil {
				h.renderSimulador(w, r, fecha, "", "Error limpiando paro simulado: "+err.Error())
				return
			}
			paroID, err := h.repo.CreateParoMaquina(r.Context(), models.ParoMaquina{
				Fecha:                    fecha,
				Turno:                    "1er",
				MaquinaID:                a.MaquinaID,
				AsignacionID:             a.ID,
				OperadorNombre:           a.OperadorNombre,
				OperadorNumEmpleado:      a.OperadorNumero,
				Estado:                   "reportado",
				CategoriaParo:            pDef.Categoria,
				PorcentajeFuncionamiento: pDef.PctFuncionamiento,
				HoraInicio:               horaInicio,
			})
			if err != nil {
				h.renderSimulador(w, r, fecha, "", "Error creando paro simulado: "+err.Error())
				return
			}
			if err := h.repo.IniciarAtencionParo(r.Context(), paroID, horaAtencion, pDef.AtendidoPor, pDef.AtendidoPorRol); err != nil {
				h.renderSimulador(w, r, fecha, "", "Error atendiendo paro simulado: "+err.Error())
				return
			}
			if err := h.repo.CerrarParoMaquina(r.Context(), paroID, pDef.Categoria, pDef.PctFuncionamiento, pDef.Remediacion, horaFin, pDef.MinutosEfectivos); err != nil {
				h.renderSimulador(w, r, fecha, "", "Error cerrando paro simulado: "+err.Error())
				return
			}
			if err := h.repo.InsertRegistroParo(r.Context(), models.RegistroParo{
				AsignacionID:  a.ID,
				BloqueHorario: bloque,
				CategoriaParo: pDef.Categoria,
				EsJustificado: kpi.EsParoJustificado(pDef.Categoria),
				Minutos:       pDef.MinutosEfectivos,
				Comentarios:   pDef.Remediacion,
			}); err != nil {
				h.renderSimulador(w, r, fecha, "", "Error registrando paro horario: "+err.Error())
				return
			}
			paroMsg = fmt.Sprintf(" + paro técnico en %s (%d min efectivos).", pDef.MaquinaNombre, pDef.MinutosEfectivos)
			break
		}
	}

	h.renderSimulador(w, r, fecha, fmt.Sprintf("Hora %d (%s) cargada: %d confirmaciones registradas%s", horaNum, bloque, inserted, paroMsg), "")
}

type simParoDef struct {
	MaquinaNombre     string
	Categoria         string
	PctFuncionamiento int
	HoraInicio        string
	HoraAtencion      string
	HoraFin           string
	MinutosEfectivos  int
	AtendidoPor       string
	AtendidoPorRol    string
	Remediacion       string
}

var simParosPrimerasHoras = map[int]simParoDef{
	1: {
		MaquinaNombre:     "CK UBS6",
		Categoria:         "Cambio de materiales, temperaturas, etc",
		PctFuncionamiento: 50,
		HoraInicio:        "06:15:00",
		HoraAtencion:      "06:18:00",
		HoraFin:           "06:35:00",
		MinutosEfectivos:  10,
		AtendidoPor:       "Técnico Mantenimiento",
		AtendidoPorRol:    "mantenimiento",
		Remediacion:       "Cambio de bobina y ajuste de tensión.",
	},
	2: {
		MaquinaNombre:     "CK UBS7",
		Categoria:         "Mantenimiento correctivo",
		PctFuncionamiento: 0,
		HoraInicio:        "07:12:00",
		HoraAtencion:      "07:15:00",
		HoraFin:           "07:30:00",
		MinutosEfectivos:  18,
		AtendidoPor:       "Técnico Mantenimiento",
		AtendidoPorRol:    "mantenimiento",
		Remediacion:       "Reemplazo de sensor inductivo.",
	},
	3: {
		MaquinaNombre:     "SCK 004",
		Categoria:         "Ajustes de Maquina",
		PctFuncionamiento: 75,
		HoraInicio:        "08:20:00",
		HoraAtencion:      "08:23:00",
		HoraFin:           "08:40:00",
		MinutosEfectivos:  5,
		AtendidoPor:       "Líder de Producción",
		AtendidoPorRol:    "lider",
		Remediacion:       "Calibración de guía de banda.",
	},
}

// SimuladorLimpiar elimina las confirmaciones y paros del 1er turno manteniendo el pase de lista.
func (h *DashboardHandler) SimuladorLimpiar(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	fecha := parseSimFecha(r)
	if err := h.repo.DeleteConfirmacionesFechaTurno(r.Context(), fecha, "1er"); err != nil {
		h.renderSimulador(w, r, fecha, "", "Error limpiando confirmaciones: "+err.Error())
		return
	}
	if err := h.repo.DeleteParosFechaTurno(r.Context(), fecha, "1er"); err != nil {
		h.renderSimulador(w, r, fecha, "", "Error limpiando paros: "+err.Error())
		return
	}
	h.renderSimulador(w, r, fecha, fmt.Sprintf("Confirmaciones y paros de %s (1er Turno) eliminados; el pase de lista se conserva.", fecha), "")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
