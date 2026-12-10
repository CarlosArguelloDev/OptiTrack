package models

// Operador representa un trabajador registrado en la tabla operadores.
type Operador struct {
	ID                  int64  `json:"id"`
	NumeroEmpleado      string `json:"numero_empleado"`
	Nombre              string `json:"nombre"`
	Gender              string `json:"gender"`
	FechaIngreso        string `json:"fecha_ingreso"`
	SeniorityGroup      string `json:"seniority_group"`
	ProdGroup           string `json:"prod_group"`
	Shift               string `json:"shift"`
	Position            string `json:"position"`
	CC                  string `json:"cc"`
	CostCenter          string `json:"cost_center"`
	FullCostCenter      string `json:"full_cost_center"`
	CentroCosto         string `json:"centro_costo"`
	PorcentajeExpertise int    `json:"porcentaje_expertise"` // 40, 60, 80, 100
	CreatedAt           string `json:"created_at"`
}

// Maquina representa un equipo de producción (Confection o Vulcanized).
type Maquina struct {
	ID        int64  `json:"id"`
	Nombre    string `json:"nombre"`
	Proceso   string `json:"proceso"`
	CreatedAt string `json:"created_at"`
}

// NumeroParte representa un código de parte y sus estándares (SAP / RATE CV).
type NumeroParte struct {
	ID             int64   `json:"id"`
	Codigo         string  `json:"codigo"`
	Material       string  `json:"material"`
	Descripcion    string  `json:"descripcion"`
	WorkCtr        string  `json:"work_ctr"`
	Proceso        string  `json:"proceso"`
	PzHoraEstandar float64 `json:"pz_hora_estandar"`
	MinPorPz       float64 `json:"min_por_pz"`
	KgPorPz        float64 `json:"kg_por_pz"`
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
	Asistencia    string `json:"asistencia"` // "", presente, falta
	TipoFalta     string `json:"tipo_falta"`
	OperadorID        int64  `json:"operador_id"`
	MaquinaID         int64  `json:"maquina_id"`
	NumeroParteID     int64  `json:"numero_parte_id"`
	MinutosTrabajados int    `json:"minutos_trabajados"`
	CreatedAt         string `json:"created_at"`
}

// AsignacionDetalle incluye los datos de catálogos unidos a la asignación.
type AsignacionDetalle struct {
	AsignacionTurno
	OperadorNumero     string  `json:"operador_numero"`
	OperadorNombre     string  `json:"operador_nombre"`
	OperadorExpertise  int     `json:"operador_expertise"`
	OperadorProdGroup  string  `json:"operador_prod_group"`
	OperadorShift      string  `json:"operador_shift"`
	OperadorCostCenter string  `json:"operador_cost_center"`
	OperadorSeniority  string  `json:"operador_seniority"`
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
	Bloque        string `json:"bloque"`
	LabelCorto    string `json:"label_corto"`
	PzOK          int     `json:"pz_ok"`
	ConfPzOK      int     `json:"conf_pz_ok"`
	VulkPzOK      int     `json:"vulk_pz_ok"`
	ConfEfPct     float64 `json:"conf_ef_pct"`
	VulkEfPct     float64 `json:"vulk_ef_pct"`
	PzScrap       int     `json:"pz_scrap"`
	AlturaPct     int    `json:"altura_pct"`
	ConfAlturaPct int    `json:"conf_altura_pct"`
	VulkAlturaPct int    `json:"vulk_altura_pct"`
	EsPico        bool   `json:"es_pico"`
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

// ProcesoResumen agrega los KPIs de un proceso (Confection o Vulcanized) para la vista 50/50.
type ProcesoResumen struct {
	Proceso         string  `json:"proceso"`
	Lineas          int     `json:"lineas"`
	Presentes       int     `json:"presentes"`
	TotalPzOK       int     `json:"total_pz_ok"`
	TotalScrap      int     `json:"total_scrap"`
	ScrapPct        float64 `json:"scrap_pct"`
	TotalBrands     float64 `json:"total_brands"`
	EficienciaPct   float64 `json:"eficiencia_pct"`
	OEEPct          float64 `json:"oee_pct"`
	GaugeDashOffset float64 `json:"gauge_dash_offset"`
}

// MaquinaEstadoRow representa una fila de la tabla de estado por máquina con barras horizontales.
type MaquinaEstadoRow struct {
	AsignacionID      int64   `json:"asignacion_id"`
	MaquinaNombre     string  `json:"maquina_nombre"`
	Proceso           string  `json:"proceso"`
	ParteCodigo       string  `json:"parte_codigo"`
	OperadorID        int64   `json:"operador_id"`
	OperadorNumero    string  `json:"operador_numero"`
	OperadorNombre    string  `json:"operador_nombre"`
	OperadorExpertise int     `json:"operador_expertise"`
	ProdGroup         string  `json:"prod_group"`
	Shift             string  `json:"shift"`
	SeniorityGroup    string  `json:"seniority_group"`
	Asistencia        string  `json:"asistencia"`
	PzHoraMeta        float64 `json:"pz_hora_meta"`
	PzHoraEstandar    float64 `json:"pz_hora_estandar"`
	TotalPzOK         int     `json:"total_pz_ok"`
	TotalScrap        int     `json:"total_scrap"`
	ScrapPct          float64 `json:"scrap_pct"`
	ScrapBarPct       int     `json:"scrap_bar_pct"`
	TotalBrands       float64 `json:"total_brands"`
	EficienciaPct     float64 `json:"eficiencia_pct"`
	EficienciaBarPct  int     `json:"eficiencia_bar_pct"`
	OEEPct            float64 `json:"oee_pct"`
	OEEBarPct         int     `json:"oee_bar_pct"`
	MinutosTrabajados int     `json:"minutos_trabajados"`
	MinutosParo       int     `json:"minutos_paro"`
	Semaforo          string  `json:"semaforo"`
}

// PaseListaItem agrupa un operador y sus máquinas asignadas en el turno para pasar lista rápido.
type PaseListaItem struct {
	Operador        Operador `json:"operador"`
	Asistencia      string   `json:"asistencia"` // "", presente, falta
	TipoFalta       string   `json:"tipo_falta"`
	MaquinaIDs      []int64  `json:"maquina_ids"`
	MaquinasNombres []string `json:"maquinas_nombres"`
	TieneAsignacion bool     `json:"tiene_asignacion"`
}

// DashboardData contiene todo el estado necesario para renderizar el dashboard.
type DashboardData struct {
	Fecha             string                `json:"fecha"`
	Turno             string                `json:"turno"`
	Granularidad      string                `json:"granularidad"` // "60m" o "30m"
	FiltroQuery       string                `json:"filtro_query"`
	FiltroProceso     string                `json:"filtro_proceso"`
	FiltroSupervisor  string                `json:"filtro_supervisor"`
	FiltroEstado      string                `json:"filtro_estado"`
	FiltroProdGroups  []string              `json:"filtro_prod_groups"`
	FiltroShifts      []string              `json:"filtro_shifts"`
	FiltroCostCenters []string              `json:"filtro_cost_centers"`
	TiposFalta        []string              `json:"tipos_falta"`
	Bloques           []string              `json:"bloques"`
	Filas             []FilaMatriz          `json:"filas"`
	MaquinasEstado    []MaquinaEstadoRow    `json:"maquinas_estado"`
	Confection        ProcesoResumen        `json:"confection"`
	Vulcanized        ProcesoResumen        `json:"vulcanized"`
	PaseLista         []PaseListaItem       `json:"pase_lista"`
	ProdGroups        []string              `json:"prod_groups"`
	Shifts            []string              `json:"shifts"`
	CostCenters       []string              `json:"cost_centers"`
	TotalSinFiltro    int                   `json:"total_sin_filtro"`
	GraficaBloques    []BloqueGrafica       `json:"grafica_bloques"`
	TopMaquinas       []MaquinaRendimiento  `json:"top_maquinas"`
	MensajeFlash      string                `json:"mensaje_flash"`
	KPIsGlobales      KPIsGlobales          `json:"kpis_globales"`
	Operadores        []Operador            `json:"operadores"`
	Maquinas          []Maquina             `json:"maquinas"`
	NumerosParte      []NumeroParte         `json:"numeros_parte"`
	CategoriasParo    []CategoriaParoOption `json:"categorias_paro"`
	Supervisores      []string              `json:"supervisores"`
	CurrentUser       *Usuario              `json:"-"`
}

// ConfirmacionSAP representa una confirmación individual de producción (1 brand/lote)
// con su tiempo estándar en minutos y su hora local de registro.
type ConfirmacionSAP struct {
	ID              int64   `json:"id"`
	ConfNo          string  `json:"conf_no"`
	Counter         int     `json:"counter"`
	Fecha           string  `json:"fecha"`
	Turno           string  `json:"turno"`
	HoraLocal       string  `json:"hora_local"`
	BloqueHorario   string  `json:"bloque_horario"`
	Proceso         string  `json:"proceso"`
	WorkCtr         string  `json:"work_ctr"`
	Material        string  `json:"material"`
	Descripcion     string  `json:"descripcion"`
	OperadorNumero  string  `json:"operador_numero"`
	PzOK            int     `json:"pz_ok"`
	PzScrap         int     `json:"pz_scrap"`
	Brands          float64 `json:"brands"`
	MinutosEstandar float64 `json:"minutos_estandar"`
	KG              float64 `json:"kg"`
	CreatedAt       string  `json:"created_at"`
}

// ParoDetalle representa un registro de paro técnico enriquecido con máquina y operador asignado.
type ParoDetalle struct {
	ID                  int64  `json:"id"`
	AsignacionID        int64  `json:"asignacion_id"`
	Fecha               string `json:"fecha"`
	Turno               string `json:"turno"`
	MaquinaID           int64  `json:"maquina_id"`
	MaquinaNombre       string `json:"maquina_nombre"`
	MaquinaProceso      string `json:"maquina_proceso"`
	OperadorID          int64  `json:"operador_id"`
	OperadorNombre      string `json:"operador_nombre"`
	OperadorNumEmpleado string `json:"operador_num_empleado"`
	BloqueHorario       string `json:"bloque_horario"`
	CategoriaParo       string `json:"categoria_paro"`
	EsJustificado       bool   `json:"es_justificado"`
	Minutos             int    `json:"minutos"`
	Comentarios         string `json:"comentarios"`
	CreatedAt           string `json:"created_at"`
}

// Usuario representa una cuenta autenticada (Mantenimiento o Líder).
type Usuario struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	Nombre       string `json:"nombre"`
	Rol          string `json:"rol"` // "mantenimiento" o "lider"
	PasswordHash string `json:"-"`
	Activo       bool   `json:"activo"`
	CreatedAt    string `json:"created_at"`
}

// ParoMaquina representa el ciclo de vida de 3 etapas de un paro técnico QR (reportado -> en_atencion -> resuelto).
type ParoMaquina struct {
	ID                       int64  `json:"id"`
	Fecha                    string `json:"fecha"`
	Turno                    string `json:"turno"`
	MaquinaID                int64  `json:"maquina_id"`
	MaquinaNombre            string `json:"maquina_nombre"`
	MaquinaProceso           string `json:"maquina_proceso"`
	AsignacionID             int64  `json:"asignacion_id"`
	OperadorNombre           string `json:"operador_nombre"`
	OperadorNumEmpleado      string `json:"operador_num_empleado"`
	Estado                   string `json:"estado"` // "reportado", "en_atencion", "resuelto"
	CategoriaParo            string `json:"categoria_paro"`
	PorcentajeFuncionamiento int    `json:"porcentaje_funcionamiento"` // 25, 50, 75, 100
	HoraInicio               string `json:"hora_inicio"`
	HoraAtencion             string `json:"hora_atencion"`
	AtendidoPor              string `json:"atendido_por"`
	AtendidoPorRol           string `json:"atendido_por_rol"`
	Remediacion              string `json:"remediacion"`
	HoraFin                  string `json:"hora_fin"`
	Minutos                  int    `json:"minutos"`
	CreatedAt                string `json:"created_at"`
}

// ConfirmacionSAPFiltro define los filtros y paginación para consultar confirmaciones_sap.
type ConfirmacionSAPFiltro struct {
	FechaInicio string
	FechaFin    string
	Turno       string
	Proceso     string
	Bloque      string
	Query       string
	Page        int
	PageSize    int
}

// ConfirmacionSAPRow incluye la confirmación SAP y el nombre del operador si existe.
type ConfirmacionSAPRow struct {
	ConfirmacionSAP
	OperadorNombre string `json:"operador_nombre"`
}

// ConfirmacionesSAPPage contiene una página de confirmaciones SAP y sus totales agregados.
type ConfirmacionesSAPPage struct {
	Rows        []ConfirmacionSAPRow
	Total       int
	TotalPzOK   int
	TotalScrap  int
	TotalMinEst float64
	TotalKG     float64
	Page        int
	PageSize    int
	TotalPages  int
	StartRow    int
	EndRow      int
}
