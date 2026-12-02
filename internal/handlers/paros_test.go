package handlers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"optitrack/internal/database"
	"optitrack/internal/models"
	"optitrack/internal/repository"
	"optitrack/web"
)

func TestParosAndon3StagesAndRBAC(t *testing.T) {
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
		NumeroEmpleado:      "32609901",
		Nombre:              "Carlos Pérez",
		PorcentajeExpertise: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMaquina(t.Context(), models.Maquina{Nombre: "UKG01", Proceso: "Confection"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMaquina(t.Context(), models.Maquina{Nombre: "PRENSA-02", Proceso: "Vulcanized"}); err != nil {
		t.Fatal(err)
	}

	hoy := time.Now().Format("2006-01-02")
	turno := turnoActual(time.Now())
	if _, err := repo.CreateAsignacion(t.Context(), models.AsignacionTurno{
		Fecha: hoy, Turno: turno, Asistencia: "presente", OperadorID: 1, MaquinaID: 1,
	}); err != nil {
		t.Fatal(err)
	}

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatalf("NewDashboardHandler: %v", err)
	}
	paros := NewParosHandler(repo, dash.Templates())
	auth := NewAuthHandler(repo, dash.Templates())
	if err := auth.EnsureDefaultUsers(t.Context()); err != nil {
		t.Fatalf("EnsureDefaultUsers: %v", err)
	}

	manttoUser, err := repo.GetUsuarioByUsername(t.Context(), "mantto")
	if err != nil {
		t.Fatalf("GetUsuarioByUsername mantto: %v", err)
	}
	liderUser, err := repo.GetUsuarioByUsername(t.Context(), "lider")
	if err != nil {
		t.Fatalf("GetUsuarioByUsername lider: %v", err)
	}

	// 1. RBAC: Operador (sin login) es redirigido a /login si intenta entrar a /paros o /
	protectedParos := auth.RequireRoles("mantenimiento", "lider")(http.HandlerFunc(paros.ServeParos))
	reqAnonParos := httptest.NewRequest(http.MethodGet, "/paros", nil)
	recAnonParos := httptest.NewRecorder()
	protectedParos.ServeHTTP(recAnonParos, reqAnonParos)
	if recAnonParos.Code != http.StatusSeeOther || !strings.Contains(recAnonParos.Header().Get("Location"), "/login") {
		t.Fatalf("expected anonymous /paros to redirect to /login, got %d %s", recAnonParos.Code, recAnonParos.Header().Get("Location"))
	}

	// RBAC: Mantenimiento es redirigido a /paros si intenta entrar a / (solo Líder)
	protectedDash := auth.RequireRoles("lider")(http.HandlerFunc(dash.ServeDashboard))
	reqManttoDash := httptest.NewRequest(http.MethodGet, "/", nil)
	reqManttoDash = reqManttoDash.WithContext(WithUser(reqManttoDash.Context(), &manttoUser))
	recManttoDash := httptest.NewRecorder()
	protectedDash.ServeHTTP(recManttoDash, reqManttoDash)
	if recManttoDash.Code != http.StatusSeeOther || recManttoDash.Header().Get("Location") != "/paros" {
		t.Fatalf("expected mantto on / to redirect to /paros, got %d %s", recManttoDash.Code, recManttoDash.Header().Get("Location"))
	}

	// 2. Mantenimiento escanea máquina operando (PRENSA-02, id=2): NO debe crear paro
	reqManttoScanOK := httptest.NewRequest(http.MethodGet, "/paros/maquina/2", nil)
	reqManttoScanOK.SetPathValue("id", "2")
	reqManttoScanOK = reqManttoScanOK.WithContext(WithUser(reqManttoScanOK.Context(), &manttoUser))
	recManttoScanOK := httptest.NewRecorder()
	paros.ServeParoMaquina(recManttoScanOK, reqManttoScanOK)
	if recManttoScanOK.Code != http.StatusOK || !strings.Contains(recManttoScanOK.Body.String(), "operando normalmente") {
		t.Fatalf("expected mantto scanning running machine not to stop it, body=%s", recManttoScanOK.Body.String())
	}
	if active, _ := repo.GetParoActivoPorMaquina(t.Context(), 2); active != nil {
		t.Fatalf("expected no active paro on machine 2")
	}

	// 3. ETAPA 1: Operador (sin login) escanea UKG01 (id=1) -> entra en paro automático ('reportado')
	reqOpScan := httptest.NewRequest(http.MethodGet, "/paros/maquina/1", nil)
	reqOpScan.SetPathValue("id", "1")
	recOpScan := httptest.NewRecorder()
	paros.ServeParoMaquina(recOpScan, reqOpScan)
	if recOpScan.Code != http.StatusOK || !strings.Contains(recOpScan.Body.String(), "En Paro") {
		t.Fatalf("expected operador scan to open paro automatically, code=%d", recOpScan.Code)
	}
	paro, err := repo.GetParoActivoPorMaquina(t.Context(), 1)
	if err != nil || paro == nil || paro.Estado != "reportado" || paro.HoraInicio == "" {
		t.Fatalf("expected active paro in 'reportado', got %+v err=%v", paro, err)
	}

	// Operador selecciona tipo de paro y % de funcionamiento (50%)
	opForm := url.Values{
		"categoria_paro":            {"Mantenimiento correctivo"},
		"porcentaje_funcionamiento": {"50"},
	}
	reqOpUpd := httptest.NewRequest(http.MethodPost, "/paros/1/operador", strings.NewReader(opForm.Encode()))
	reqOpUpd.SetPathValue("id", "1")
	reqOpUpd.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recOpUpd := httptest.NewRecorder()
	paros.ActualizarParoOperador(recOpUpd, reqOpUpd)
	if recOpUpd.Code != http.StatusOK {
		t.Fatalf("ActualizarParoOperador failed: %d", recOpUpd.Code)
	}

	// 4. ETAPA 2: Mantenimiento escanea UKG01 -> cambia automáticamente a 'en_atencion' y registra quién atiende
	reqManttoScanStop := httptest.NewRequest(http.MethodGet, "/paros/maquina/1", nil)
	reqManttoScanStop.SetPathValue("id", "1")
	reqManttoScanStop = reqManttoScanStop.WithContext(WithUser(reqManttoScanStop.Context(), &manttoUser))
	recManttoScanStop := httptest.NewRecorder()
	paros.ServeParoMaquina(recManttoScanStop, reqManttoScanStop)
	if recManttoScanStop.Code != http.StatusOK || !strings.Contains(recManttoScanStop.Body.String(), "En Atención") {
		t.Fatalf("expected mantto scan to transition paro to en_atencion, code=%d", recManttoScanStop.Code)
	}
	paro, _ = repo.GetParoActivoPorMaquina(t.Context(), 1)
	if paro == nil || paro.Estado != "en_atencion" || paro.AtendidoPor != manttoUser.Nombre || paro.HoraAtencion == "" {
		t.Fatalf("expected paro in 'en_atencion' by mantto, got %+v", paro)
	}

	// 5. ETAPA 3: Mantenimiento modifica motivo/% y cierra paro con remediación ('resuelto')
	closeForm := url.Values{
		"categoria_paro":            {"Ajustes de Maquina"},
		"porcentaje_funcionamiento": {"75"},
		"remediacion":               {"Se ajustó sensor de tensión y se probó ciclo"},
	}
	reqClose := httptest.NewRequest(http.MethodPost, "/paros/1/cerrar", strings.NewReader(closeForm.Encode()))
	reqClose.SetPathValue("id", "1")
	reqClose = reqClose.WithContext(WithUser(reqClose.Context(), &manttoUser))
	reqClose.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recClose := httptest.NewRecorder()
	paros.CerrarParo(recClose, reqClose)
	if recClose.Code != http.StatusOK || !strings.Contains(recClose.Body.String(), "Paro resuelto y cerrado") {
		t.Fatalf("CerrarParo failed: code=%d body=%s", recClose.Code, recClose.Body.String())
	}
	if active, _ := repo.GetParoActivoPorMaquina(t.Context(), 1); active != nil {
		t.Fatalf("expected no active paro after closing, got %+v", active)
	}
	closed, err := repo.GetParoMaquinaPorID(t.Context(), 1)
	if err != nil || closed.Estado != "resuelto" || closed.PorcentajeFuncionamiento != 75 || closed.Minutos < 1 || closed.HoraFin == "" {
		t.Fatalf("expected resolved paro with 75%% and minutos>=1, got %+v err=%v", closed, err)
	}

	// 6. Líder puede ver /paros, /usuarios y /escaner
	reqList := httptest.NewRequest(http.MethodGet, "/paros", nil)
	reqList = reqList.WithContext(WithUser(reqList.Context(), &liderUser))
	recList := httptest.NewRecorder()
	paros.ServeParos(recList, reqList)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), "Ajustes de Maquina") {
		t.Fatalf("ServeParos for lider failed: code=%d", recList.Code)
	}
}
