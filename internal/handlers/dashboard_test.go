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
	if !strings.Contains(rec.Body.String(), "OptiTrack OEE") {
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
