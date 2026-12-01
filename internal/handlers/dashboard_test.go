package handlers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"optitrack/internal/database"
	"optitrack/internal/models"
	"optitrack/internal/repository"
	"optitrack/web"
)

func TestDashboardRenderAndFlow(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	defer conn.Close()

	if err := database.Migrate(conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	repo := repository.New(conn)
	ctx := t.Context()
	if err := repo.UpsertOperador(ctx, conn, models.Operador{NumeroEmpleado: "32600280", Nombre: "JUAN PEREZ", CentroCosto: "OPM_PROD_CK_A"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertMaquina(ctx, conn, models.Maquina{Nombre: "CK UBS1", Proceso: "Confection"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertNumeroParte(ctx, conn, models.NumeroParte{Codigo: "CK 22/77", Proceso: "Confection", PzHoraEstandar: 36, Cavidades: 16, BrandsHora: 1.33}); err != nil {
		t.Fatal(err)
	}

	h, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatalf("NewDashboardHandler: %v", err)
	}

	// 1. Render inicial
	req := httptest.NewRequest(http.MethodGet, "/?fecha=2026-10-15&turno=1er&granularidad=60m", nil)
	rec := httptest.NewRecorder()
	h.ServeDashboard(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Dashboard de Máquinas OEE") {
		t.Fatal("respuesta HTML no contiene título esperado")
	}

	// 2. Crear asignación
	form := url.Values{
		"fecha":           {"2026-10-15"},
		"turno":           {"1er"},
		"granularidad":    {"60m"},
		"operador_id":     {"1"},
		"maquina_id":      {"1"},
		"numero_parte_id": {"1"},
		"supervisor":      {"Jacobo"},
	}
	reqAsig := httptest.NewRequest(http.MethodPost, "/asignaciones", strings.NewReader(form.Encode()))
	reqAsig.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recAsig := httptest.NewRecorder()
	h.CreateAsignacion(recAsig, reqAsig)
	if recAsig.Code != http.StatusOK || !strings.Contains(recAsig.Body.String(), "CK UBS1") {
		t.Fatalf("POST /asignaciones falló: code=%d body=%s", recAsig.Code, recAsig.Body.String())
	}

	// 3. Guardar producción en bloque 06:00-07:00
	prodForm := url.Values{
		"asignacion_id":  {"1"},
		"bloque_horario": {"06:00-07:00"},
		"pz_ok":          {"36"},
		"pz_scrap":       {"0"},
		"fecha":          {"2026-10-15"},
		"turno":          {"1er"},
		"granularidad":   {"60m"},
	}
	reqProd := httptest.NewRequest(http.MethodPost, "/registros/produccion", strings.NewReader(prodForm.Encode()))
	reqProd.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recProd := httptest.NewRecorder()
	h.UpsertProduccion(recProd, reqProd)
	if recProd.Code != http.StatusOK || !strings.Contains(recProd.Body.String(), "100%") {
		t.Fatalf("POST /registros/produccion falló: code=%d", recProd.Code)
	}
}

func TestCatalogosCRUDAndAprendizExpertise(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	defer conn.Close()
	if err := database.Migrate(conn); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	repo := repository.New(conn)
	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatalf("NewDashboardHandler: %v", err)
	}
	cats := NewCatalogosHandler(repo, dash.Templates())

	// 1. Crear operador aprendiz al 60% (escala 40/60/80/100)
	opForm := url.Values{
		"numero_empleado":      {"99001"},
		"nombre":               {"APRENDIZ TEST"},
		"prod_group":           {"OPM_PROD_CK_A"},
		"shift":                {"A"},
		"cost_center":          {"Confection"},
		"seniority_group":      {"4 - 6 MONTHS"},
		"porcentaje_expertise": {"60"},
	}
	req := httptest.NewRequest(http.MethodPost, "/catalogos/operadores", strings.NewReader(opForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Target", "tabla-operadores")
	rec := httptest.NewRecorder()
	cats.CreateOperador(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "APRENDIZ TEST") || !strings.Contains(rec.Body.String(), "60%") {
		t.Fatalf("CreateOperador falló: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Crear máquina y número de parte (30 pz/h -> 60% = 18 pz/h)
	maqForm := url.Values{"nombre": {"CK TEST"}, "proceso": {"Confection"}}
	reqMaq := httptest.NewRequest(http.MethodPost, "/catalogos/maquinas", strings.NewReader(maqForm.Encode()))
	reqMaq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recMaq := httptest.NewRecorder()
	cats.CreateMaquina(recMaq, reqMaq)
	if recMaq.Code != http.StatusOK || !strings.Contains(recMaq.Body.String(), "CK TEST") {
		t.Fatalf("CreateMaquina falló: code=%d", recMaq.Code)
	}

	parteForm := url.Values{
		"codigo":           {"CK TEST-01"},
		"proceso":          {"Confection"},
		"pz_hora_estandar": {"30"},
		"cavidades":        {"16"},
		"brands_hora":      {"1.33"},
	}
	reqParte := httptest.NewRequest(http.MethodPost, "/catalogos/partes", strings.NewReader(parteForm.Encode()))
	reqParte.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recParte := httptest.NewRecorder()
	cats.CreateParte(recParte, reqParte)
	if recParte.Code != http.StatusOK || !strings.Contains(recParte.Body.String(), "CK TEST-01") {
		t.Fatalf("CreateParte falló: code=%d", recParte.Code)
	}

	// 3. Pasar lista rápido con múltiples máquinas (sin numero_parte_id) y marcar presente
	paseForm := url.Values{
		"fecha":       {"2026-10-16"},
		"turno":       {"1er"},
		"operador_id": {"1"},
		"maquina_id":  {"1"},
		"asistencia":  {"presente"},
	}
	reqPase := httptest.NewRequest(http.MethodPost, "/pase-lista/marcar", strings.NewReader(paseForm.Encode()))
	reqPase.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPase.Header.Set("HX-Target", "pase-lista-container")
	recPase := httptest.NewRecorder()
	dash.QuickPaseLista(recPase, reqPase)
	if recPase.Code != http.StatusOK || !strings.Contains(recPase.Body.String(), "CK TEST") {
		t.Fatalf("QuickPaseLista falló: code=%d body=%s", recPase.Code, recPase.Body.String())
	}

	// Verificar respuesta por fila única (HX-Target: pase-form-1) para no perder scroll/paginación
	reqPaseRow := httptest.NewRequest(http.MethodPost, "/pase-lista/marcar", strings.NewReader(paseForm.Encode()))
	reqPaseRow.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPaseRow.Header.Set("HX-Target", "pase-form-1")
	recPaseRow := httptest.NewRecorder()
	dash.QuickPaseLista(recPaseRow, reqPaseRow)
	if recPaseRow.Code != http.StatusOK || !strings.Contains(recPaseRow.Body.String(), `id="pase-form-1"`) || !strings.Contains(recPaseRow.Body.String(), "Guardado") || strings.Contains(recPaseRow.Body.String(), "<table") {
		t.Fatalf("QuickPaseLista por fila falló: code=%d body=%s", recPaseRow.Code, recPaseRow.Body.String())
	}

	// Marcar presente sin máquina => 400
	badPase := url.Values{"fecha": {"2026-10-16"}, "turno": {"1er"}, "operador_id": {"1"}, "asistencia": {"presente"}}
	reqBadPase := httptest.NewRequest(http.MethodPost, "/pase-lista/marcar", strings.NewReader(badPase.Encode()))
	reqBadPase.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recBadPase := httptest.NewRecorder()
	dash.QuickPaseLista(recBadPase, reqBadPase)
	if recBadPase.Code != http.StatusBadRequest {
		t.Fatalf("presente sin máquina debería devolver 400, obtenido %d", recBadPase.Code)
	}

	// Asociar numero_parte_id=1 para probar cálculo de producción en TestCatalogosCRUDAndAprendizExpertise
	asigID, err := repo.CreateAsignacion(t.Context(), models.AsignacionTurno{
		Fecha: "2026-10-16", Turno: "1er", Supervisor: "Jacobo", Asistencia: "presente",
		OperadorID: 1, MaquinaID: 1, NumeroParteID: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	prodForm := url.Values{
		"asignacion_id":  {strconv.FormatInt(asigID, 10)},
		"bloque_horario": {"06:00-07:00"},
		"pz_ok":          {"18"},
		"pz_scrap":       {"0"},
		"fecha":          {"2026-10-16"},
		"turno":          {"1er"},
		"granularidad":   {"60m"},
	}
	reqProd := httptest.NewRequest(http.MethodPost, "/registros/produccion", strings.NewReader(prodForm.Encode()))
	reqProd.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recProd := httptest.NewRecorder()
	dash.UpsertProduccion(recProd, reqProd)
	if recProd.Code != http.StatusOK || !strings.Contains(recProd.Body.String(), "100.0%") {
		t.Fatalf("aprendiz al 60%% con 18/30 pz debería dar 100.0%%, body=%s", recProd.Body.String())
	}

	// 3a. Actualizar minutos trabajados en el turno (0..480)
	minForm := url.Values{"minutos_trabajados": {"240"}}
	reqMin := httptest.NewRequest(http.MethodPost, "/asignaciones/"+strconv.FormatInt(asigID, 10)+"/minutos", strings.NewReader(minForm.Encode()))
	reqMin.SetPathValue("id", strconv.FormatInt(asigID, 10))
	reqMin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recMin := httptest.NewRecorder()
	dash.SetAsignacionMinutos(recMin, reqMin)
	if recMin.Code != http.StatusOK {
		t.Fatalf("SetAsignacionMinutos(240) falló: code=%d body=%s", recMin.Code, recMin.Body.String())
	}
	badMinForm := url.Values{"minutos_trabajados": {"500"}}
	reqBadMin := httptest.NewRequest(http.MethodPost, "/asignaciones/"+strconv.FormatInt(asigID, 10)+"/minutos", strings.NewReader(badMinForm.Encode()))
	reqBadMin.SetPathValue("id", strconv.FormatInt(asigID, 10))
	reqBadMin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recBadMin := httptest.NewRecorder()
	dash.SetAsignacionMinutos(recBadMin, reqBadMin)
	if recBadMin.Code != http.StatusBadRequest {
		t.Fatalf("SetAsignacionMinutos(500) debería devolver 400, obtenido %d", recBadMin.Code)
	}

	// 3b. Cambiar expertise directo a 80% y validar que falta requiere tipo_falta
	expForm := url.Values{"porcentaje_expertise": {"80"}, "fecha": {"2026-10-16"}, "turno": {"1er"}}
	reqExp := httptest.NewRequest(http.MethodPost, "/operadores/1/expertise", strings.NewReader(expForm.Encode()))
	reqExp.SetPathValue("id", "1")
	reqExp.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recExp := httptest.NewRecorder()
	dash.SetOperadorExpertise(recExp, reqExp)
	if recExp.Code != http.StatusOK || !strings.Contains(recExp.Body.String(), "75.0%") {
		t.Fatalf("SetOperadorExpertise a 80%% (18/24 = 75.0%%) falló: code=%d", recExp.Code)
	}

	// Falta sin tipo_falta => 400
	badAsist := url.Values{"asistencia": {"falta"}, "fecha": {"2026-10-16"}, "turno": {"1er"}}
	reqBad := httptest.NewRequest(http.MethodPost, "/asignaciones/1/asistencia", strings.NewReader(badAsist.Encode()))
	reqBad.SetPathValue("id", "1")
	reqBad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recBad := httptest.NewRecorder()
	dash.SetAsistencia(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("falta sin tipo_falta debería devolver 400, obtenido %d", recBad.Code)
	}

	// Falta con tipo_falta => 200
	asistForm := url.Values{"asistencia": {"falta"}, "tipo_falta": {"Incapacidad"}, "fecha": {"2026-10-16"}, "turno": {"1er"}}
	reqAsist := httptest.NewRequest(http.MethodPost, "/asignaciones/1/asistencia", strings.NewReader(asistForm.Encode()))
	reqAsist.SetPathValue("id", "1")
	reqAsist.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqAsist.Header.Set("HX-Target", "pase-lista-container")
	recAsist := httptest.NewRecorder()
	dash.SetAsistencia(recAsist, reqAsist)
	if recAsist.Code != http.StatusOK || !strings.Contains(recAsist.Body.String(), "Incapacidad") {
		t.Fatalf("SetAsistencia con tipo_falta falló: code=%d", recAsist.Code)
	}

	// 3c. Cambio inline de expertise desde la tabla de operadores (40/60/80/100)
	catExpForm := url.Values{"porcentaje_expertise": {"40"}}
	reqCatExp := httptest.NewRequest(http.MethodPost, "/catalogos/operadores/1/expertise", strings.NewReader(catExpForm.Encode()))
	reqCatExp.SetPathValue("id", "1")
	reqCatExp.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqCatExp.Header.Set("HX-Request", "true")
	reqCatExp.Header.Set("HX-Target", "tabla-operadores")
	recCatExp := httptest.NewRecorder()
	cats.UpdateOperadorExpertise(recCatExp, reqCatExp)
	if recCatExp.Code != http.StatusOK || !strings.Contains(recCatExp.Body.String(), "Expertise actualizado a 40%") {
		t.Fatalf("UpdateOperadorExpertise en tabla falló: code=%d body=%s", recCatExp.Code, recCatExp.Body.String())
	}

	// 3d. Verificar separación de vistas: /pase-lista no muestra Seniority ni Expertise
	reqPaseView := httptest.NewRequest(http.MethodGet, "/pase-lista?fecha=2026-10-16&turno=1er&prod_group=OPM_PROD_CK_A&prod_group=OTRO", nil)
	recPaseView := httptest.NewRecorder()
	dash.ServePaseLista(recPaseView, reqPaseView)
	if recPaseView.Code != http.StatusOK || strings.Contains(recPaseView.Body.String(), "Seniority") || !strings.Contains(recPaseView.Body.String(), "APRENDIZ TEST") {
		t.Fatalf("ServePaseLista falló separación o filtro múltiple: code=%d", recPaseView.Code)
	}

	// 4. Intentar eliminar operador con asignación => mensaje amigable de FK
	reqDel := httptest.NewRequest(http.MethodDelete, "/catalogos/operadores/1", nil)
	reqDel.SetPathValue("id", "1")
	reqDel.Header.Set("HX-Request", "true")
	reqDel.Header.Set("HX-Target", "tabla-operadores")
	recDel := httptest.NewRecorder()
	cats.DeleteOperador(recDel, reqDel)
	if recDel.Code != http.StatusOK || !strings.Contains(recDel.Body.String(), "asignaciones de turno registradas") {
		t.Fatalf("DeleteOperador con FK debería devolver mensaje amigable, code=%d body=%s", recDel.Code, recDel.Body.String())
	}

	// 5. Filtros del dashboard (proceso, estado, q)
	reqFilt := httptest.NewRequest(http.MethodGet, "/?fecha=2026-10-16&turno=1er&proceso=Confection&estado=verde&q=CK+TEST", nil)
	recFilt := httptest.NewRecorder()
	dash.ServeDashboard(recFilt, reqFilt)
	if recFilt.Code != http.StatusOK || !strings.Contains(recFilt.Body.String(), "CK TEST") {
		t.Fatalf("GET / con filtros debería mostrar CK TEST, code=%d", recFilt.Code)
	}

	reqVulk := httptest.NewRequest(http.MethodGet, "/?fecha=2026-10-16&turno=1er&proceso=Vulcanized", nil)
	recVulk := httptest.NewRecorder()
	dash.ServeDashboard(recVulk, reqVulk)
	if recVulk.Code != http.StatusOK || !strings.Contains(recVulk.Body.String(), "Ninguna máquina coincide con los filtros") {
		t.Fatalf("GET / con proceso Vulcanized debería filtrar CK TEST, code=%d", recVulk.Code)
	}

	// 6. Copiar turno anterior a nueva fecha
	copyForm := url.Values{"fecha": {"2026-10-17"}, "turno": {"1er"}, "granularidad": {"60m"}}
	reqCopy := httptest.NewRequest(http.MethodPost, "/asignaciones/copiar", strings.NewReader(copyForm.Encode()))
	reqCopy.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recCopy := httptest.NewRecorder()
	dash.CopyAsignaciones(recCopy, reqCopy)
	if recCopy.Code != http.StatusOK || !strings.Contains(recCopy.Body.String(), "Se copiaron 1 líneas") {
		t.Fatalf("CopyAsignaciones falló: code=%d body=%s", recCopy.Code, recCopy.Body.String())
	}

	// 7. Eliminar asignación copiada (ID=2)
	reqDelAsig := httptest.NewRequest(http.MethodDelete, "/asignaciones/2?fecha=2026-10-17&turno=1er", nil)
	reqDelAsig.SetPathValue("id", "2")
	recDelAsig := httptest.NewRecorder()
	dash.DeleteAsignacion(recDelAsig, reqDelAsig)
	if recDelAsig.Code != http.StatusOK || !strings.Contains(recDelAsig.Body.String(), "Asignación eliminada") {
		t.Fatalf("DeleteAsignacion falló: code=%d", recDelAsig.Code)
	}

	// 8. Renderizado de las vistas de catálogos y Pase de Lista
	for _, tc := range []struct {
		url string
		fn  http.HandlerFunc
	}{
		{"/pase-lista", dash.ServePaseLista},
		{"/catalogos/operadores", cats.ListOperadores},
		{"/catalogos/maquinas", cats.ListMaquinas},
		{"/catalogos/partes", cats.ListPartes},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.url, nil)
		w := httptest.NewRecorder()
		tc.fn(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s devolvió %d", tc.url, w.Code)
		}
	}
}
