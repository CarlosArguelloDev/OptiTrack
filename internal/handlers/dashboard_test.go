package handlers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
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
	if !strings.Contains(rec.Body.String(), "Control de Piso OEE") {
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

	// 1. Crear operador aprendiz al 50%
	opForm := url.Values{
		"numero_empleado":      {"99001"},
		"nombre":               {"APRENDIZ TEST"},
		"centro_costo":         {"OPM_PROD_CK_A"},
		"porcentaje_expertise": {"50"},
	}
	req := httptest.NewRequest(http.MethodPost, "/catalogos/operadores", strings.NewReader(opForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Target", "tabla-operadores")
	rec := httptest.NewRecorder()
	cats.CreateOperador(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "APRENDIZ TEST") || !strings.Contains(rec.Body.String(), "50%") {
		t.Fatalf("CreateOperador falló: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Crear máquina y número de parte (36 pz/h)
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
		"pz_hora_estandar": {"36"},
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

	// 3. Asignar aprendiz (50% de 36 pz/h = 18 pz/h meta) y registrar 18 piezas => 100% productividad
	asigForm := url.Values{
		"fecha":           {"2026-10-16"},
		"turno":           {"1er"},
		"granularidad":    {"60m"},
		"operador_id":     {"1"},
		"maquina_id":      {"1"},
		"numero_parte_id": {"1"},
		"supervisor":      {"Jacobo"},
	}
	reqAsig := httptest.NewRequest(http.MethodPost, "/asignaciones", strings.NewReader(asigForm.Encode()))
	reqAsig.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	dash.CreateAsignacion(httptest.NewRecorder(), reqAsig)

	prodForm := url.Values{
		"asignacion_id":  {"1"},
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
	if recProd.Code != http.StatusOK || !strings.Contains(recProd.Body.String(), "100%") {
		t.Fatalf("aprendiz al 50%% con 18/36 pz debería dar 100%%, body=%s", recProd.Body.String())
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
	if recVulk.Code != http.StatusOK || !strings.Contains(recVulk.Body.String(), "Ninguna línea coincide con los filtros") {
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

	// 8. Renderizado de las 3 vistas de catálogos
	for _, tc := range []struct {
		url string
		fn  http.HandlerFunc
	}{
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
