package models

// Operador representa un trabajador registrado en la tabla operadores.
type Operador struct {
	ID                  int64  `json:"id"`
	NumeroEmpleado      string `json:"numero_empleado"`
	Nombre              string `json:"nombre"`
	CentroCosto         string `json:"centro_costo"`
	PorcentajeExpertise int    `json:"porcentaje_expertise"`
	CreatedAt           string `json:"created_at"`
}

// Maquina representa un equipo de producción (Confection o Vulcanized).
type Maquina struct {
	ID        int64  `json:"id"`
	Nombre    string `json:"nombre"`
	Proceso   string `json:"proceso"`
	CreatedAt string `json:"created_at"`
}

// NumeroParte representa un código de parte y sus estándares de RATE CV.
type NumeroParte struct {
	ID             int64   `json:"id"`
	Codigo         string  `json:"codigo"`
	Proceso        string  `json:"proceso"`
	PzHoraEstandar float64 `json:"pz_hora_estandar"`
	Cavidades      int     `json:"cavidades"`
	BrandsHora     float64 `json:"brands_hora"`
	CreatedAt      string  `json:"created_at"`
}

// AsignacionTurno vincula operador, máquina y número de parte en una fecha y turno.
type AsignacionTurno struct {
	ID            int64  `json:"id"`
	Fecha         string `json:"fecha"`
	Turno         string `json:"turno"`
	Supervisor    string `json:"supervisor"`
	OperadorID    int64  `json:"operador_id"`
	MaquinaID     int64  `json:"maquina_id"`
	NumeroParteID int64  `json:"numero_parte_id"`
	CreatedAt     string `json:"created_at"`
}

// AsignacionDetalle incluye los datos de catálogos unidos a la asignación.
type AsignacionDetalle struct {
	AsignacionTurno
	OperadorNumero     string  `json:"operador_numero"`
	OperadorNombre     string  `json:"operador_nombre"`
	OperadorExpertise  int     `json:"operador_expertise"`
	CentroCosto        string  `json:"centro_costo"`
	MaquinaNombre      string  `json:"maquina_nombre"`
	MaquinaProceso     string  `json:"maquina_proceso"`
	ParteCodigo        string  `json:"parte_codigo"`
	PzHoraEstandar     float64 `json:"pz_hora_estandar"`
	PzHoraMetaAjustada float64 `json:"pz_hora_meta_ajustada"`
	Cavidades          int     `json:"cavidades"`
	BrandsHora         float64 `json:"brands_hora"`
}

// RegistroProduccion almacena piezas buenas y scrap por bloque horario.
type RegistroProduccion struct {
	ID            int64  `json:"id"`
	AsignacionID  int64  `json:"asignacion_id"`
	BloqueHorario string `json:"bloque_horario"`
	PzOK          int    `json:"pz_ok"`
	PzScrap       int    `json:"pz_scrap"`
	UpdatedAt     string `json:"updated_at"`
}

// RegistroParo almacena un evento de tiempo muerto dentro de un bloque horario.
type RegistroParo struct {
	ID            int64  `json:"id"`
	AsignacionID  int64  `json:"asignacion_id"`
	BloqueHorario string `json:"bloque_horario"`
	CategoriaParo string `json:"categoria_paro"`
	EsJustificado bool   `json:"es_justificado"`
	Minutos       int    `json:"minutos"`
	Comentarios   string `json:"comentarios"`
	CreatedAt     string `json:"created_at"`
}

// CeldaBloque representa una celda calculada dentro de la matriz del dashboard.
type CeldaBloque struct {
	Bloque                 string         `json:"bloque"`
	PzOK                   int            `json:"pz_ok"`
	PzScrap                int            `json:"pz_scrap"`
	Brands                 float64        `json:"brands"`
	MinutosParoJustificado int            `json:"minutos_paro_justificado"`
	MinutosParoTotal       int            `json:"minutos_paro_total"`
	ProductividadNeta      float64        `json:"productividad_neta"`
	OEE                    float64        `json:"oee"`
	Semaforo               string         `json:"semaforo"` // verde, amarillo, rojo, sin_datos
	SinDatos               bool           `json:"sin_datos"`
	Paros                  []RegistroParo `json:"paros"`
}

// FilaMatriz representa una fila de la matriz (operador + máquina + parte) y sus bloques.
type FilaMatriz struct {
	Asignacion         AsignacionDetalle      `json:"asignacion"`
	Celdas             []CeldaBloque          `json:"celdas"`
	TotalPzOK          int                    `json:"total_pz_ok"`
	TotalScrap         int                    `json:"total_scrap"`
	TotalBrands        float64                `json:"total_brands"`
	TotalMinParoJust   int                    `json:"total_min_paro_just"`
	TotalMinParoTotal  int                    `json:"total_min_paro_total"`
	ProductividadTurno float64                `json:"productividad_turno"`
	OEETurno           float64                `json:"oee_turno"`
	SemaforoTurno      string                 `json:"semaforo_turno"`
}

// KPIsGlobales resume los indicadores agregados del turno visible.
type KPIsGlobales struct {
	TotalPzOK          int     `json:"total_pz_ok"`
	TotalScrap         int     `json:"total_scrap"`
	PorcentajeScrap    float64 `json:"porcentaje_scrap"`
	TotalBrands        float64 `json:"total_brands"`
	ProductividadMedia float64 `json:"productividad_media"`
	OEEMedio           float64 `json:"oee_medio"`
	TotalAsignaciones  int     `json:"total_asignaciones"`
	GaugeDashOffset    float64 `json:"gauge_dash_offset"`
}

// BloqueGrafica representa una barra de producción por bloque horario para la gráfica en vivo.
type BloqueGrafica struct {
	Bloque     string `json:"bloque"`
	LabelCorto string `json:"label_corto"`
	PzOK       int    `json:"pz_ok"`
	PzScrap    int    `json:"pz_scrap"`
	AlturaPct  int    `json:"altura_pct"`
	EsPico     bool   `json:"es_pico"`
}

// MaquinaRendimiento resume el desempeño de las máquinas principales para barras horizontales.
type MaquinaRendimiento struct {
	MaquinaNombre    string  `json:"maquina_nombre"`
	OperadorNombre   string  `json:"operador_nombre"`
	Proceso          string  `json:"proceso"`
	ProductividadPct float64 `json:"productividad_pct"`
	BarWidthPct      int     `json:"bar_width_pct"`
	Semaforo         string  `json:"semaforo"`
}

// CategoriaParoOption describe una categoría de paro soportada.
type CategoriaParoOption struct {
	Nombre        string
	EsJustificado bool
}

// DashboardData contiene todo el estado necesario para renderizar el dashboard.
type DashboardData struct {
	Fecha            string                `json:"fecha"`
	Turno            string                `json:"turno"`
	Granularidad     string                `json:"granularidad"` // "60m" o "30m"
	FiltroQuery      string                `json:"filtro_query"`
	FiltroProceso    string                `json:"filtro_proceso"`
	FiltroSupervisor string                `json:"filtro_supervisor"`
	FiltroEstado     string                `json:"filtro_estado"`
	Bloques          []string              `json:"bloques"`
	Filas            []FilaMatriz          `json:"filas"`
	TotalSinFiltro   int                   `json:"total_sin_filtro"`
	GraficaBloques   []BloqueGrafica       `json:"grafica_bloques"`
	TopMaquinas      []MaquinaRendimiento  `json:"top_maquinas"`
	MensajeFlash     string                `json:"mensaje_flash"`
	KPIsGlobales     KPIsGlobales          `json:"kpis_globales"`
	Operadores       []Operador            `json:"operadores"`
	Maquinas         []Maquina             `json:"maquinas"`
	NumerosParte     []NumeroParte         `json:"numeros_parte"`
	CategoriasParo   []CategoriaParoOption `json:"categorias_paro"`
	Supervisores     []string              `json:"supervisores"`
}
