package handlers

import (
	"bytes"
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

	"github.com/xuri/excelize/v2"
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
		"fecha_ingreso":        {"2024-03-04"},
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
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "APRENDIZ TEST") || !strings.Contains(rec.Body.String(), "60%") || !strings.Contains(rec.Body.String(), "2024-03-04") {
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
	badMinForm := url.Values{"minutos_trabajados": {"600"}}
	reqBadMin := httptest.NewRequest(http.MethodPost, "/asignaciones/"+strconv.FormatInt(asigID, 10)+"/minutos", strings.NewReader(badMinForm.Encode()))
	reqBadMin.SetPathValue("id", strconv.FormatInt(asigID, 10))
	reqBadMin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recBadMin := httptest.NewRecorder()
	dash.SetAsignacionMinutos(recBadMin, reqBadMin)
	if recBadMin.Code != http.StatusBadRequest {
		t.Fatalf("SetAsignacionMinutos(600) debería devolver 400, obtenido %d", recBadMin.Code)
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
	if recCopy.Code != http.StatusOK || !strings.Contains(recCopy.Body.String(), "Se copiaron 1 registros") {
		t.Fatalf("CopyAsignaciones falló: code=%d body=%s", recCopy.Code, recCopy.Body.String())
	}

	// 7. Eliminar asignación copiada (ID=2)
	reqDelAsig := httptest.NewRequest(http.MethodDelete, "/asignaciones/2?fecha=2026-10-17&turno=1er", nil)
	reqDelAsig.SetPathValue("id", "2")
	recDelAsig := httptest.NewRecorder()
	dash.DeleteAsignacion(recDelAsig, reqDelAsig)

	// 8. Eliminar operador con asignación => elimina el operador pero conserva el historial de pase de lista y máquinas
	reqDel := httptest.NewRequest(http.MethodDelete, "/catalogos/operadores/1", nil)
	reqDel.SetPathValue("id", "1")
	reqDel.Header.Set("HX-Request", "true")
	reqDel.Header.Set("HX-Target", "tabla-operadores")
	recDel := httptest.NewRecorder()
	cats.DeleteOperador(recDel, reqDel)
	if recDel.Code != http.StatusOK || !strings.Contains(recDel.Body.String(), "Operador eliminado.") {
		t.Fatalf("DeleteOperador debería eliminar el operador conservando historial, code=%d body=%s", recDel.Code, recDel.Body.String())
	}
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

func TestPaseListaCopiarLimpiarYExportarExcel(t *testing.T) {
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
	if err := repo.UpsertOperador(ctx, conn, models.Operador{
		NumeroEmpleado: "1001", Nombre: "OPERADOR PRESENTE", ProdGroup: "CK_A", Shift: "A", CostCenter: "Confection",
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertOperador(ctx, conn, models.Operador{
		NumeroEmpleado: "1002", Nombre: "OPERADOR FALTA", ProdGroup: "CK_A", Shift: "A", CostCenter: "Confection",
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertMaquina(ctx, conn, models.Maquina{Nombre: "CK M1", Proceso: "Confection"}); err != nil {
		t.Fatal(err)
	}

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatalf("NewDashboardHandler: %v", err)
	}

	// 1. Marcar Pase de Lista en 2026-10-12: op 1 Presente en CK M1, op 2 Falta (Incapacidad)
	f1 := url.Values{
		"fecha": {"2026-10-12"}, "turno": {"1er"}, "operador_id": {"1"},
		"maquina_id": {"1"}, "asistencia": {"presente"},
	}
	r1 := httptest.NewRequest(http.MethodPost, "/pase-lista/marcar", strings.NewReader(f1.Encode()))
	r1.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r1.Header.Set("HX-Target", "pase-form-1")
	w1 := httptest.NewRecorder()
	dash.QuickPaseLista(w1, r1)
	if w1.Code != http.StatusOK || !strings.Contains(w1.Body.String(), `data-asistencia="presente"`) {
		t.Fatalf("QuickPaseLista presente falló: code=%d body=%s", w1.Code, w1.Body.String())
	}

	f2 := url.Values{
		"fecha": {"2026-10-12"}, "turno": {"1er"}, "operador_id": {"2"},
		"asistencia": {"falta"}, "tipo_falta": {"Incapacidad"},
	}
	r2 := httptest.NewRequest(http.MethodPost, "/pase-lista/marcar", strings.NewReader(f2.Encode()))
	r2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r2.Header.Set("HX-Target", "pase-form-2")
	w2 := httptest.NewRecorder()
	dash.QuickPaseLista(w2, r2)
	if w2.Code != http.StatusOK || !strings.Contains(w2.Body.String(), `data-asistencia="falta"`) || !strings.Contains(w2.Body.String(), "Quitar Falta") {
		t.Fatalf("QuickPaseLista falta falló: code=%d body=%s", w2.Code, w2.Body.String())
	}

	// 2. Copiar turno previo a 2026-10-14 (saltando 2026-10-13 que no tuvo trabajo)
	copyForm := url.Values{"fecha": {"2026-10-14"}, "turno": {"1er"}}
	reqCopy := httptest.NewRequest(http.MethodPost, "/asignaciones/copiar", strings.NewReader(copyForm.Encode()))
	reqCopy.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqCopy.Header.Set("HX-Target", "pase-lista-container")
	recCopy := httptest.NewRecorder()
	dash.CopyAsignaciones(recCopy, reqCopy)
	bodyCopy := recCopy.Body.String()
	if recCopy.Code != http.StatusOK ||
		!strings.Contains(bodyCopy, "Se copiaron 2 registros del turno 1er (2026-10-12)") ||
		!strings.Contains(bodyCopy, `data-asistencia="presente"`) ||
		!strings.Contains(bodyCopy, `data-asistencia="falta"`) ||
		!strings.Contains(bodyCopy, "Falta: Incapacidad") ||
		!strings.Contains(bodyCopy, `onchange="addMaqFromSelect(this)"`) ||
		!strings.Contains(bodyCopy, `id="pase-form-m-1"`) ||
		!strings.Contains(bodyCopy, `class="dg-th md:hidden`) ||
		!strings.Contains(bodyCopy, `class="dg-th hidden md:table-cell`) ||
		strings.Contains(bodyCopy, "dg-select-all") ||
		strings.Contains(bodyCopy, "dg-row-cb") {
		t.Fatalf("CopyAsignaciones en pase-lista falló: code=%d body=%s", recCopy.Code, bodyCopy)
	}

	// Re-ejecutar copia sobre 2026-10-14 no debe duplicar registros (especialmente falta con maquina_id NULL)
	reqCopy2 := httptest.NewRequest(http.MethodPost, "/asignaciones/copiar", strings.NewReader(copyForm.Encode()))
	reqCopy2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqCopy2.Header.Set("HX-Target", "pase-lista-container")
	recCopy2 := httptest.NewRecorder()
	dash.CopyAsignaciones(recCopy2, reqCopy2)
	if recCopy2.Code != http.StatusOK || !strings.Contains(recCopy2.Body.String(), "ya tenían registro en 2026-10-14") {
		t.Fatalf("CopyAsignaciones idempotente falló: code=%d body=%s", recCopy2.Code, recCopy2.Body.String())
	}

	// 3. Exportar Excel por rango 2026-10-12..2026-10-14 (3 hojas)
	reqExp := httptest.NewRequest(http.MethodGet, "/pase-lista/exportar?fecha_inicio=2026-10-12&fecha_fin=2026-10-14&turno=1er", nil)
	recExp := httptest.NewRecorder()
	dash.ExportPaseListaExcel(recExp, reqExp)
	if recExp.Code != http.StatusOK {
		t.Fatalf("ExportPaseListaExcel status=%d body=%s", recExp.Code, recExp.Body.String())
	}
	if ct := recExp.Header().Get("Content-Type"); !strings.Contains(ct, "spreadsheetml.sheet") {
		t.Fatalf("Content-Type inesperado: %s", ct)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(recExp.Body.Bytes()))
	if err != nil {
		t.Fatalf("excelize.OpenReader: %v", err)
	}
	defer func() { _ = wb.Close() }()
	sheets := wb.GetSheetList()
	if len(sheets) != 3 || sheets[0] != "2026-10-12" || sheets[1] != "2026-10-13" || sheets[2] != "2026-10-14" {
		t.Fatalf("Hojas inesperadas: %v", sheets)
	}
	rows14, err := wb.GetRows("2026-10-14")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows14) < 6 {
		t.Fatalf("Se esperaban >= 6 filas en 2026-10-14, got %d", len(rows14))
	}
	if rows14[3][0] != "Nómina" || rows14[3][6] != "Asistencia" {
		t.Fatalf("Encabezados inesperados en fila 4: %v", rows14[3])
	}
	// Operadores ordenados por nombre: OPERADOR FALTA primero, OPERADOR PRESENTE segundo
	if rows14[4][1] != "OPERADOR FALTA" || rows14[4][6] != "Falta" || rows14[4][7] != "Incapacidad" {
		t.Fatalf("Fila OPERADOR FALTA inesperada: %v", rows14[4])
	}
	if rows14[5][1] != "OPERADOR PRESENTE" || rows14[5][6] != "Presente" || rows14[5][8] != "CK M1" {
		t.Fatalf("Fila OPERADOR PRESENTE inesperada: %v", rows14[5])
	}

	// 4. Quitar asistencia y quitar falta en 2026-10-14
	for _, opID := range []string{"1", "2"} {
		clrForm := url.Values{"fecha": {"2026-10-14"}, "turno": {"1er"}, "operador_id": {opID}, "asistencia": {"limpiar"}}
		rc := httptest.NewRequest(http.MethodPost, "/pase-lista/marcar", strings.NewReader(clrForm.Encode()))
		rc.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rc.Header.Set("HX-Target", "pase-form-"+opID)
		wc := httptest.NewRecorder()
		dash.QuickPaseLista(wc, rc)
		if wc.Code != http.StatusOK || !strings.Contains(wc.Body.String(), "Sin pasar lista") || !strings.Contains(wc.Body.String(), `data-asistencia=""`) {
			t.Fatalf("Limpiar pase de lista op=%s falló: code=%d body=%s", opID, wc.Code, wc.Body.String())
		}
	}
}

func TestDashboardConfirmacionesMultiMaquinaOEE(t *testing.T) {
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

	// 1 operador Confection (1 máquina) + 1 operador Vulcanized (3 máquinas)
	if err := repo.UpsertOperador(ctx, conn, models.Operador{NumeroEmpleado: "3001", Nombre: "OP CONF", PorcentajeExpertise: 100}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertOperador(ctx, conn, models.Operador{NumeroEmpleado: "3002", Nombre: "OP VULK", PorcentajeExpertise: 100}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []models.Maquina{
		{Nombre: "CK UBS1", Proceso: "Confection"},
		{Nombre: "AK 1", Proceso: "Vulcanized"},
		{Nombre: "AK 2", Proceso: "Vulcanized"},
		{Nombre: "AK 3", Proceso: "Vulcanized"},
	} {
		if err := repo.UpsertMaquina(ctx, conn, m); err != nil {
			t.Fatal(err)
		}
	}

	// Pase de lista 2026-12-01 1er turno (turno finalizado -> usa minutos_trabajados)
	if err := repo.SyncPaseListaOperador(ctx, "2026-12-01", "1er", "", "presente", "", 1, []int64{1}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SyncPaseListaOperador(ctx, "2026-12-01", "1er", "", "presente", "", 2, []int64{2, 3, 4}); err != nil {
		t.Fatal(err)
	}
	// Ajustar minutos trabajados manualmente: 180m para Confection, 240m para Vulcanized
	_ = repo.UpdateAsignacionMinutos(ctx, 1, 180)
	for _, id := range []int64{2, 3, 4} {
		_ = repo.UpdateAsignacionMinutos(ctx, id, 240)
	}

	// Confirmaciones: Confection (180 min trabajados, 162 min ganados => 90% ef)
	if err := repo.InsertConfirmacionSAP(ctx, models.ConfirmacionSAP{
		ConfNo: "100", Counter: 1, Fecha: "2026-12-01", Turno: "1er",
		HoraLocal: "09:00:00", BloqueHorario: "08:00-09:00", Proceso: "Confection",
		OperadorNumero: "3001", PzOK: 90, PzScrap: 0, Brands: 3, MinutosEstandar: 162,
	}); err != nil {
		t.Fatal(err)
	}
	// Vulcanized (3 prensas × 240 min = 720 min capacidad máquina, 648 min ganados => 216 min / 240 min => 90% ef por prensa)
	if err := repo.InsertConfirmacionSAP(ctx, models.ConfirmacionSAP{
		ConfNo: "200", Counter: 1, Fecha: "2026-12-01", Turno: "1er",
		HoraLocal: "10:00:00", BloqueHorario: "09:00-10:00", Proceso: "Vulcanized",
		OperadorNumero: "3002", PzOK: 60, PzScrap: 0, Brands: 3, MinutosEstandar: 648,
	}); err != nil {
		t.Fatal(err)
	}

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatal(err)
	}
	data, err := dash.buildDashboardData(ctx, filtroDashboard{Fecha: "2026-12-01", Turno: "1er", Granularidad: "60m"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(data.MaquinasEstado) != 4 {
		t.Fatalf("esperadas 4 máquinas en tablero, got %d", len(data.MaquinasEstado))
	}
	for _, m := range data.MaquinasEstado {
		if m.EficienciaPct < 89.9 || m.EficienciaPct > 90.1 {
			t.Fatalf("máquina %s eficiencia=%v, esperado ~90%%", m.MaquinaNombre, m.EficienciaPct)
		}
		if m.OEEPct < 89.9 || m.OEEPct > 90.1 {
			t.Fatalf("máquina %s OEE=%v, esperado ~90%%", m.MaquinaNombre, m.OEEPct)
		}
	}
	if data.Confection.TotalPzOK != 90 || data.Vulcanized.TotalPzOK != 60 {
		t.Fatalf("totales inesperados: Conf=%d Vulk=%d", data.Confection.TotalPzOK, data.Vulcanized.TotalPzOK)
	}
}

func TestSimuladorHoraPorHoraYNombreOPTA(t *testing.T) {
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
	for _, def := range simConfection20261203 {
		if err := repo.UpsertOperador(ctx, conn, models.Operador{NumeroEmpleado: def.Numero, Nombre: def.Nombre}); err != nil {
			t.Fatal(err)
		}
		for _, mName := range def.Maquinas {
			_ = repo.UpsertMaquina(ctx, conn, models.Maquina{Nombre: mName, Proceso: "Confection"})
		}
	}

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Verificar marca OPTA y sin OptiTrack en /simulador
	reqSim := httptest.NewRequest(http.MethodGet, "/simulador?fecha=2026-12-07", nil)
	recSim := httptest.NewRecorder()
	dash.ServeSimulador(recSim, reqSim)
	bodySim := recSim.Body.String()
	if recSim.Code != http.StatusOK || !strings.Contains(bodySim, "OPTA") || strings.Contains(bodySim, "OptiTrack") {
		t.Fatalf("ServeSimulador marca OPTA falló: code=%d", recSim.Code)
	}

	// 2. Iniciar pase de lista (14 operadores Confection)
	fInit := url.Values{"fecha": {"2026-12-07"}}
	reqInit := httptest.NewRequest(http.MethodPost, "/simulador/iniciar", strings.NewReader(fInit.Encode()))
	reqInit.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recInit := httptest.NewRecorder()
	dash.SimuladorIniciar(recInit, reqInit)
	if recInit.Code != http.StatusOK || !strings.Contains(recInit.Body.String(), "Pase de lista: 15") {
		t.Fatalf("SimuladorIniciar falló: code=%d body=%s", recInit.Code, recInit.Body.String())
	}

	// 3. Agregar Hora 1, Hora 2 y Hora 3 -> 24, 48 y 72 confirmaciones + 3 paros técnicos simulados
	for _, h := range []string{"1", "2", "3"} {
		fh := url.Values{"fecha": {"2026-12-07"}, "hora": {h}}
		reqH := httptest.NewRequest(http.MethodPost, "/simulador/hora", strings.NewReader(fh.Encode()))
		reqH.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recH := httptest.NewRecorder()
		dash.SimuladorAgregarHora(recH, reqH)
		if recH.Code != http.StatusOK || !strings.Contains(recH.Body.String(), "Hora "+h) {
			t.Fatalf("SimuladorAgregarHora(%s) falló: code=%d", h, recH.Code)
		}
	}
	confs, err := repo.GetConfirmacionesPorFechaTurno(ctx, "2026-12-07", "1er")
	if err != nil || len(confs) != 72 {
		t.Fatalf("esperadas 72 confirmaciones (3 horas x 24), got %d err=%v", len(confs), err)
	}
	paros, err := repo.ListParosMaquina(ctx, "2026-12-07", "1er", 0)
	if err != nil || len(paros) != 3 {
		t.Fatalf("esperados 3 paros simulados en primeras 3 horas, got %d err=%v", len(paros), err)
	}
	gotMins := map[int]bool{}
	for _, p := range paros {
		gotMins[p.Minutos] = true
		if p.Estado != "resuelto" {
			t.Fatalf("esperado paro simulado resuelto, got %q", p.Estado)
		}
	}
	for _, m := range []int{10, 18, 5} {
		if !gotMins[m] {
			t.Fatalf("falta paro simulado con %d min efectivos en %+v", m, paros)
		}
	}
}

func TestEliminarOperadorConservaPaseListaYMaquinas(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()
	if err := database.Migrate(conn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	repo := repository.New(conn)
	ctx := t.Context()

	if err := repo.CreateOperador(ctx, models.Operador{
		NumeroEmpleado:      "32609999",
		Nombre:              "OPERADOR TEMPORAL",
		ProdGroup:           "OPM_PROD_CK_A",
		Shift:               "A",
		CostCenter:          "Confection",
		SeniorityGroup:      "1+ YEAR",
		PorcentajeExpertise: 100,
	}); err != nil {
		t.Fatalf("CreateOperador: %v", err)
	}
	if err := repo.CreateMaquina(ctx, models.Maquina{Nombre: "CK UBS99", Proceso: "Confection"}); err != nil {
		t.Fatalf("CreateMaquina: %v", err)
	}
	ops, _ := repo.ListOperadores(ctx)
	maqs, _ := repo.ListMaquinas(ctx)
	if err := repo.SyncPaseListaOperador(ctx, "2026-12-09", "1er", "SUP", "presente", "", ops[0].ID, []int64{maqs[0].ID}); err != nil {
		t.Fatalf("SyncPaseListaOperador: %v", err)
	}

	if err := repo.DeleteOperador(ctx, ops[0].ID); err != nil {
		t.Fatalf("DeleteOperador: %v", err)
	}

	asigs, err := repo.GetAsignacionesConDetalles(ctx, "2026-12-09", "1er")
	if err != nil {
		t.Fatalf("GetAsignacionesConDetalles: %v", err)
	}
	if len(asigs) != 1 {
		t.Fatalf("esperada 1 asignación conservada tras eliminar operador, got %d", len(asigs))
	}
	if asigs[0].OperadorNumero != "32609999" || asigs[0].OperadorNombre != "OPERADOR TEMPORAL" || asigs[0].MaquinaNombre != "CK UBS99" {
		t.Fatalf("snapshot perdido tras eliminar operador: %+v", asigs[0])
	}
}

func TestConfirmacionesExplorerPaginationAndRBAC(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()
	if err := database.Migrate(conn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	repo := repository.New(conn)
	ctx := t.Context()

	if err := repo.CreateOperador(ctx, models.Operador{
		NumeroEmpleado: "32600901", Nombre: "MARIA FILTRO", PorcentajeExpertise: 100,
	}); err != nil {
		t.Fatal(err)
	}

	for i := 1; i <= 55; i++ {
		proc := "Confection"
		wc := "UKG05"
		turno := "1er"
		hora := "08:15:00"
		bloque := "08:00-09:00"
		if i > 50 {
			proc = "Vulcanized"
			wc = "UVG05"
			turno = "2do"
			hora = "16:20:00"
			bloque = "16:00-17:00"
		}
		if err := repo.InsertConfirmacionSAP(ctx, models.ConfirmacionSAP{
			ConfNo:          "C_" + strconv.Itoa(i),
			Counter:         1,
			Fecha:           "2026-12-10",
			Turno:           turno,
			HoraLocal:       hora,
			BloqueHorario:   bloque,
			Proceso:         proc,
			WorkCtr:         wc,
			Descripcion:     "BANDA TEST",
			OperadorNumero:  "32600901",
			PzOK:            10,
			Brands:          1,
			MinutosEstandar: 20,
			KG:              5,
		}); err != nil {
			t.Fatalf("InsertConfirmacionSAP(%d): %v", i, err)
		}
	}

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatalf("NewDashboardHandler: %v", err)
	}
	authH := NewAuthHandler(repo, dash.Templates())
	guarded := authH.RequireRoles("jefe_produccion", "admin")(http.HandlerFunc(dash.ServeConfirmaciones))

	// 1. Página 1 (50 de 55) y Página 2 (5 de 55) con rol admin
	adminUser := &models.Usuario{ID: 1, Username: "admin", Nombre: "Admin", Rol: "admin", Activo: true}
	for _, tc := range []struct {
		url      string
		expected string
	}{
		{"/confirmaciones?fecha_inicio=2026-12-10&fecha_fin=2026-12-10&page=1", "1–50"},
		{"/confirmaciones?fecha_inicio=2026-12-10&fecha_fin=2026-12-10&page=2", "51–55"},
		{"/confirmaciones?fecha_inicio=2026-12-10&fecha_fin=2026-12-10&proceso=Vulcanized&q=UVG05", "C_55"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.url, nil)
		req = req.WithContext(WithUser(req.Context(), adminUser))
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.expected) {
			t.Fatalf("GET %s esperaba %q, code=%d", tc.url, tc.expected, rec.Code)
		}
	}

	// 2. RBAC: sin login -> redirect 303; lider -> 403
	reqAnon := httptest.NewRequest(http.MethodGet, "/confirmaciones", nil)
	recAnon := httptest.NewRecorder()
	guarded.ServeHTTP(recAnon, reqAnon)
	if recAnon.Code != http.StatusSeeOther {
		t.Fatalf("anónimo en /confirmaciones esperaba 303, got %d", recAnon.Code)
	}

	reqLider := httptest.NewRequest(http.MethodGet, "/confirmaciones", nil)
	reqLider = reqLider.WithContext(WithUser(reqLider.Context(), &models.Usuario{ID: 2, Username: "lider", Nombre: "Líder", Rol: "lider", Activo: true}))
	recLider := httptest.NewRecorder()
	guarded.ServeHTTP(recLider, reqLider)
	if recLider.Code != http.StatusForbidden && recLider.Code != http.StatusSeeOther {
		t.Fatalf("lider en /confirmaciones esperaba 403 o 303, got %d", recLider.Code)
	}
}

func TestServeTVEstadoJSONLoopbackAndAuth(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()
	if err := database.Migrate(conn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	repo := repository.New(conn)
	ctx := t.Context()

	_ = repo.CreateOperador(ctx, models.Operador{NumeroEmpleado: "32609911", Nombre: "PRIVADO TEST", PorcentajeExpertise: 100})
	_ = repo.CreateMaquina(ctx, models.Maquina{Nombre: "CK TV-01", Proceso: "Confection"})
	_ = repo.SyncPaseListaOperador(ctx, "2026-12-11", "1er", "", "presente", "", 1, []int64{1})

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatalf("NewDashboardHandler: %v", err)
	}

	// 1. Petición externa sin login -> 403
	reqExt := httptest.NewRequest(http.MethodGet, "/api/tv/estado-maquinas?fecha=2026-12-11&turno=1er", nil)
	reqExt.RemoteAddr = "192.168.16.99:55123"
	recExt := httptest.NewRecorder()
	dash.ServeTVEstadoJSON(recExt, reqExt)
	if recExt.Code != http.StatusForbidden {
		t.Fatalf("esperado 403 para IP no loopback sin sesión, got %d", recExt.Code)
	}

	// 2. Petición loopback -> 200 JSON sin operador_nombre, minutos ni scrap
	reqLoop := httptest.NewRequest(http.MethodGet, "/api/tv/estado-maquinas?fecha=2026-12-11&turno=1er", nil)
	reqLoop.RemoteAddr = "127.0.0.1:55123"
	recLoop := httptest.NewRecorder()
	dash.ServeTVEstadoJSON(recLoop, reqLoop)
	body := recLoop.Body.String()
	if recLoop.Code != http.StatusOK || !strings.Contains(body, "CK TV-01") {
		t.Fatalf("esperado 200 con CK TV-01 en loopback, got %d body=%s", recLoop.Code, body)
	}
	if strings.Contains(body, "PRIVADO TEST") || strings.Contains(body, "minutos_trabajados") || strings.Contains(body, "total_scrap") {
		t.Fatalf("la respuesta TV no debe exponer operador, minutos ni scrap: %s", body)
	}
}
