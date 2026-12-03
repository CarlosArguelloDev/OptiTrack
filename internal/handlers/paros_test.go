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
	jefeUser, err := repo.GetUsuarioByUsername(t.Context(), "jefe")
	if err != nil {
		t.Fatalf("GetUsuarioByUsername jefe: %v", err)
	}
	adminUser, err := repo.GetUsuarioByUsername(t.Context(), "admin")
	if err != nil {
		t.Fatalf("GetUsuarioByUsername admin: %v", err)
	}

	// 1. RBAC: Operador (sin login) es redirigido a /login en rutas protegidas
	protectedParos := auth.RequireRoles("mantenimiento", "lider", "jefe_produccion", "admin")(http.HandlerFunc(paros.ServeParos))
	reqAnonParos := httptest.NewRequest(http.MethodGet, "/paros", nil)
	recAnonParos := httptest.NewRecorder()
	protectedParos.ServeHTTP(recAnonParos, reqAnonParos)
	if recAnonParos.Code != http.StatusSeeOther || !strings.Contains(recAnonParos.Header().Get("Location"), "/login") {
		t.Fatalf("expected anonymous /paros to redirect to /login, got %d %s", recAnonParos.Code, recAnonParos.Header().Get("Location"))
	}

	// RBAC: Mantenimiento bloqueado de /pase-lista y /
	protectedPase := auth.RequireRoles("lider", "jefe_produccion", "admin")(http.HandlerFunc(dash.ServePaseLista))
	reqManttoPase := httptest.NewRequest(http.MethodGet, "/pase-lista", nil)
	reqManttoPase = reqManttoPase.WithContext(WithUser(reqManttoPase.Context(), &manttoUser))
	recManttoPase := httptest.NewRecorder()
	protectedPase.ServeHTTP(recManttoPase, reqManttoPase)
	if recManttoPase.Code != http.StatusSeeOther || recManttoPase.Header().Get("Location") != "/paros" {
		t.Fatalf("expected mantto on /pase-lista to redirect to /paros, got %d %s", recManttoPase.Code, recManttoPase.Header().Get("Location"))
	}

	// RBAC: Team Leader permitido en /pase-lista, bloqueado de / y /usuarios
	reqLiderPase := httptest.NewRequest(http.MethodGet, "/pase-lista", nil)
	reqLiderPase = reqLiderPase.WithContext(WithUser(reqLiderPase.Context(), &liderUser))
	recLiderPase := httptest.NewRecorder()
	protectedPase.ServeHTTP(recLiderPase, reqLiderPase)
	if recLiderPase.Code != http.StatusOK {
		t.Fatalf("expected lider on /pase-lista to succeed, got %d", recLiderPase.Code)
	}

	protectedDash := auth.RequireRoles("jefe_produccion", "admin")(http.HandlerFunc(dash.ServeDashboard))
	reqLiderDash := httptest.NewRequest(http.MethodGet, "/", nil)
	reqLiderDash = reqLiderDash.WithContext(WithUser(reqLiderDash.Context(), &liderUser))
	recLiderDash := httptest.NewRecorder()
	protectedDash.ServeHTTP(recLiderDash, reqLiderDash)
	if recLiderDash.Code != http.StatusSeeOther || recLiderDash.Header().Get("Location") != "/pase-lista" {
		t.Fatalf("expected lider on / to redirect to /pase-lista, got %d %s", recLiderDash.Code, recLiderDash.Header().Get("Location"))
	}

	// RBAC: Jefe de Producción permitido en /, bloqueado de /usuarios
	reqJefeDash := httptest.NewRequest(http.MethodGet, "/", nil)
	reqJefeDash = reqJefeDash.WithContext(WithUser(reqJefeDash.Context(), &jefeUser))
	recJefeDash := httptest.NewRecorder()
	protectedDash.ServeHTTP(recJefeDash, reqJefeDash)
	if recJefeDash.Code != http.StatusOK {
		t.Fatalf("expected jefe_produccion on / to succeed, got %d", recJefeDash.Code)
	}

	protectedUsers := auth.RequireRoles("admin")(http.HandlerFunc(auth.ServeUsuarios))
	reqJefeUsers := httptest.NewRequest(http.MethodGet, "/usuarios", nil)
	reqJefeUsers = reqJefeUsers.WithContext(WithUser(reqJefeUsers.Context(), &jefeUser))
	recJefeUsers := httptest.NewRecorder()
	protectedUsers.ServeHTTP(recJefeUsers, reqJefeUsers)
	if recJefeUsers.Code != http.StatusForbidden {
		t.Fatalf("expected jefe_produccion on /usuarios to get 403, got %d", recJefeUsers.Code)
	}

	// RBAC: Admin permitido en /usuarios
	reqAdminUsers := httptest.NewRequest(http.MethodGet, "/usuarios", nil)
	reqAdminUsers = reqAdminUsers.WithContext(WithUser(reqAdminUsers.Context(), &adminUser))
	recAdminUsers := httptest.NewRecorder()
	protectedUsers.ServeHTTP(recAdminUsers, reqAdminUsers)
	if recAdminUsers.Code != http.StatusOK {
		t.Fatalf("expected admin on /usuarios to succeed, got %d", recAdminUsers.Code)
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

	// 3. ETAPA 1: Operador (sin login) escanea UKG01 (id=1) -> entra en paro automático ('reportado') con 0% por defecto
	reqOpScan := httptest.NewRequest(http.MethodGet, "/paros/maquina/1", nil)
	reqOpScan.SetPathValue("id", "1")
	recOpScan := httptest.NewRecorder()
	paros.ServeParoMaquina(recOpScan, reqOpScan)
	if recOpScan.Code != http.StatusOK || !strings.Contains(recOpScan.Body.String(), "En Paro") {
		t.Fatalf("expected operador scan to open paro automatically, code=%d", recOpScan.Code)
	}
	paro, err := repo.GetParoActivoPorMaquina(t.Context(), 1)
	if err != nil || paro == nil || paro.Estado != "reportado" || paro.HoraInicio == "" || paro.PorcentajeFuncionamiento != 0 {
		t.Fatalf("expected active paro in 'reportado' with 0%% default, got %+v err=%v", paro, err)
	}

	// Operador selecciona tipo de paro y 0% de funcionamiento
	opForm := url.Values{
		"categoria_paro":            {"Mantenimiento correctivo"},
		"porcentaje_funcionamiento": {"0"},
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

	// 6. Verificar que /paros/qrs apunta a https://192.168.16.132:8443
	reqQRs := httptest.NewRequest(http.MethodGet, "/paros/qrs", nil)
	reqQRs = reqQRs.WithContext(WithUser(reqQRs.Context(), &manttoUser))
	recQRs := httptest.NewRecorder()
	paros.ServeMaquinasQRs(recQRs, reqQRs)
	if recQRs.Code != http.StatusOK || !strings.Contains(recQRs.Body.String(), "https://192.168.16.132:8443") {
		t.Fatalf("expected /paros/qrs to contain https://192.168.16.132:8443, got code=%d", recQRs.Code)
	}
}

func TestMaquinasQRPrintSingleAndAll(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	defer conn.Close()
	if err := database.Migrate(conn); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	repo := repository.New(conn)
	if err := repo.CreateMaquina(t.Context(), models.Maquina{Nombre: "UKG01", Proceso: "Confection"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMaquina(t.Context(), models.Maquina{Nombre: "PRENSA-02", Proceso: "Vulcanized"}); err != nil {
		t.Fatal(err)
	}

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatalf("NewDashboardHandler: %v", err)
	}
	paros := NewParosHandler(repo, dash.Templates())

	// 1. /paros ya no debe mostrar el botón Imprimir QRs
	reqParos := httptest.NewRequest(http.MethodGet, "/paros", nil)
	recParos := httptest.NewRecorder()
	paros.ServeParos(recParos, reqParos)
	if recParos.Code != http.StatusOK || strings.Contains(recParos.Body.String(), "Imprimir QRs") {
		t.Fatalf("expected /paros not to contain Imprimir QRs, got code=%d", recParos.Code)
	}

	// 2. /paros/qrs?maquina_id=1&print=1 renderiza solo máquina 1 con window.print()
	reqOne := httptest.NewRequest(http.MethodGet, "/paros/qrs?maquina_id=1&print=1", nil)
	recOne := httptest.NewRecorder()
	paros.ServeMaquinasQRs(recOne, reqOne)
	bodyOne := recOne.Body.String()
	if recOne.Code != http.StatusOK || !strings.Contains(bodyOne, "UKG01") || strings.Contains(bodyOne, "PRENSA-02") || !strings.Contains(bodyOne, "window.print()") {
		t.Fatalf("single machine QR print failed: code=%d body=%s", recOne.Code, bodyOne)
	}

	// 3. /paros/qrs?print=1 renderiza todas las máquinas
	reqAll := httptest.NewRequest(http.MethodGet, "/paros/qrs?print=1", nil)
	recAll := httptest.NewRecorder()
	paros.ServeMaquinasQRs(recAll, reqAll)
	bodyAll := recAll.Body.String()
	if recAll.Code != http.StatusOK || !strings.Contains(bodyAll, "UKG01") || !strings.Contains(bodyAll, "PRENSA-02") {
		t.Fatalf("all machines QR print failed: code=%d", recAll.Code)
	}
}
