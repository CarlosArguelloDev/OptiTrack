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

func TestParosAndQRScannerFlow(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	defer conn.Close()
	if err := database.Migrate(conn); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	repo := repository.New(conn)
	if err := repo.CreateOperador(t.Context(), models.Operador{
		NumeroEmpleado:       "32609901",
		Nombre:               "Carlos Pérez",
		PorcentajeExpertise:  100,
		ProdGroup:            "OPM_PROD_CK_A",
		Shift:                "1",
		CostCenter:           "32601100",
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateOperador(t.Context(), models.Operador{
		NumeroEmpleado:      "32609902",
		Nombre:              "Ana López",
		PorcentajeExpertise: 80,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMaquina(t.Context(), models.Maquina{Nombre: "UKG01", Proceso: "Confection"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMaquina(t.Context(), models.Maquina{Nombre: "PRENSA-02", Proceso: "Vulcanized"}); err != nil {
		t.Fatal(err)
	}

	asigID, err := repo.CreateAsignacion(t.Context(), models.AsignacionTurno{
		Fecha:      "2026-11-30",
		Turno:      "1er",
		Asistencia: "presente",
		OperadorID: 1,
		MaquinaID:  1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if asigID <= 0 {
		t.Fatalf("expected positive asignacion ID")
	}

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatalf("NewDashboardHandler: %v", err)
	}
	paros := NewParosHandler(repo, dash.Templates())

	// 1. GET /paros
	reqParos := httptest.NewRequest(http.MethodGet, "/paros?fecha=2026-11-30&turno=1er", nil)
	recParos := httptest.NewRecorder()
	paros.ServeParos(recParos, reqParos)
	if recParos.Code != http.StatusOK || !strings.Contains(recParos.Body.String(), "Paros Técnicos") {
		t.Fatalf("ServeParos failed: code=%d", recParos.Code)
	}

	// 2. GET /escaner
	reqEsc := httptest.NewRequest(http.MethodGet, "/escaner", nil)
	recEsc := httptest.NewRecorder()
	paros.ServeEscaner(recEsc, reqEsc)
	if recEsc.Code != http.StatusOK || !strings.Contains(recEsc.Body.String(), "UKG01") {
		t.Fatalf("ServeEscaner failed: code=%d", recEsc.Code)
	}

	// 3. GET /paros/qrs
	reqQRs := httptest.NewRequest(http.MethodGet, "/paros/qrs", nil)
	recQRs := httptest.NewRecorder()
	paros.ServeMaquinasQRs(recQRs, reqQRs)
	if recQRs.Code != http.StatusOK || !strings.Contains(recQRs.Body.String(), "MAQ-1") {
		t.Fatalf("ServeMaquinasQRs failed: code=%d", recQRs.Code)
	}

	// 4. GET /paros/maquina/1 (debe mostrar máquina UKG01 y operador asignado Carlos Pérez)
	reqMaq := httptest.NewRequest(http.MethodGet, "/paros/maquina/1?fecha=2026-11-30&turno=1er", nil)
	reqMaq.SetPathValue("id", "1")
	recMaq := httptest.NewRecorder()
	paros.ServeParoMaquina(recMaq, reqMaq)
	if recMaq.Code != http.StatusOK || !strings.Contains(recMaq.Body.String(), "UKG01") || !strings.Contains(recMaq.Body.String(), "Carlos Pérez") || !strings.Contains(recMaq.Body.String(), "Registrar Paro Técnico") || strings.Contains(recMaq.Body.String(), "can't evaluate field") {
		t.Fatalf("ServeParoMaquina failed: code=%d body=%s", recMaq.Code, recMaq.Body.String())
	}

	// 5. POST /paros/registrar con asignación existente
	form1 := url.Values{
		"fecha":          {"2026-11-30"},
		"turno":          {"1er"},
		"maquina_id":     {"1"},
		"asignacion_id":  {"1"},
		"bloque_horario": {"08:00-09:00"},
		"categoria_paro": {"Mantenimiento correctivo"},
		"minutos":        {"25"},
		"comentarios":    {"Falla sensor"},
	}
	reqReg1 := httptest.NewRequest(http.MethodPost, "/paros/registrar", strings.NewReader(form1.Encode()))
	reqReg1.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqReg1.Header.Set("HX-Target", "maquina-paros-list")
	recReg1 := httptest.NewRecorder()
	paros.RegistrarParo(recReg1, reqReg1)
	if recReg1.Code != http.StatusOK || !strings.Contains(recReg1.Body.String(), "Mantenimiento correctivo") || !strings.Contains(recReg1.Body.String(), "25m") {
		t.Fatalf("RegistrarParo with existing asignacion failed: code=%d body=%s", recReg1.Code, recReg1.Body.String())
	}

	// 6. POST /paros/registrar sin asignación previa (auto-crea asignación con operador_id=2 en máquina 2)
	form2 := url.Values{
		"fecha":          {"2026-11-30"},
		"turno":          {"1er"},
		"maquina_id":     {"2"},
		"asignacion_id":  {"0"},
		"operador_id":    {"2"},
		"bloque_horario": {"09:00-10:00"},
		"categoria_paro": {"Falta de materiales/cargas"},
		"minutos":        {"15"},
	}
	reqReg2 := httptest.NewRequest(http.MethodPost, "/paros/registrar", strings.NewReader(form2.Encode()))
	reqReg2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqReg2.Header.Set("HX-Target", "maquina-paros-list")
	recReg2 := httptest.NewRecorder()
	paros.RegistrarParo(recReg2, reqReg2)
	if recReg2.Code != http.StatusOK || !strings.Contains(recReg2.Body.String(), "Ana López") {
		t.Fatalf("RegistrarParo with auto-asignacion failed: code=%d body=%s", recReg2.Code, recReg2.Body.String())
	}

	// 7. DELETE /paros/1
	reqDel := httptest.NewRequest(http.MethodDelete, "/paros/1?fecha=2026-11-30&turno=1er&maquina_id=1", nil)
	reqDel.SetPathValue("id", "1")
	reqDel.Header.Set("HX-Target", "maquina-paros-list")
	recDel := httptest.NewRecorder()
	paros.EliminarParo(recDel, reqDel)
	if recDel.Code != http.StatusOK || strings.Contains(recDel.Body.String(), "Falla sensor") {
		t.Fatalf("EliminarParo failed: code=%d body=%s", recDel.Code, recDel.Body.String())
	}
}
