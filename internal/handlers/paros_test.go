package handlers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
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
	if err != nil || closed.Estado != "resuelto" || closed.PorcentajeFuncionamiento != 75 || closed.Minutos < 0 || closed.HoraFin == "" {
		t.Fatalf("expected resolved paro with 75%% and minutos>=0, got %+v err=%v", closed, err)
	}

	// 6. Verificar que /paros/qrs apunta a http://192.168.16.132:8081
	reqQRs := httptest.NewRequest(http.MethodGet, "/paros/qrs", nil)
	reqQRs = reqQRs.WithContext(WithUser(reqQRs.Context(), &manttoUser))
	recQRs := httptest.NewRecorder()
	paros.ServeMaquinasQRs(recQRs, reqQRs)
	if recQRs.Code != http.StatusOK || !strings.Contains(recQRs.Body.String(), "http://192.168.16.132:8081") {
		t.Fatalf("expected /paros/qrs to contain http://192.168.16.132:8081, got code=%d", recQRs.Code)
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

func TestParosAutoSaveCerrarLabelYTablaReactiva(t *testing.T) {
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
	auth := NewAuthHandler(repo, dash.Templates())
	if err := auth.EnsureDefaultUsers(t.Context()); err != nil {
		t.Fatal(err)
	}
	manttoUser, err := repo.GetUsuarioByUsername(t.Context(), "mantto")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Operador escanea UKG01 -> reportado sin botón "Guardar reporte de paro"
	reqScan := httptest.NewRequest(http.MethodGet, "/paros/maquina/1", nil)
	reqScan.SetPathValue("id", "1")
	recScan := httptest.NewRecorder()
	paros.ServeParoMaquina(recScan, reqScan)
	bodyScan := recScan.Body.String()
	if recScan.Code != http.StatusOK || strings.Contains(bodyScan, "Guardar reporte de paro") || !strings.Contains(bodyScan, "Guardan automáticamente") && !strings.Contains(bodyScan, "guardan automáticamente") {
		t.Fatalf("expected auto-save form without submit button, got code=%d", recScan.Code)
	}

	// 2. Auto-guardado HTMX cambiando solo % sin categoría
	autoForm := url.Values{"porcentaje_funcionamiento": {"50"}}
	reqAuto := httptest.NewRequest(http.MethodPost, "/paros/1/operador", strings.NewReader(autoForm.Encode()))
	reqAuto.SetPathValue("id", "1")
	reqAuto.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqAuto.Header.Set("HX-Request", "true")
	recAuto := httptest.NewRecorder()
	paros.ActualizarParoOperador(recAuto, reqAuto)
	if recAuto.Code != http.StatusOK || !strings.Contains(recAuto.Body.String(), "Guardado automáticamente") {
		t.Fatalf("auto-save HTMX failed: code=%d body=%s", recAuto.Code, recAuto.Body.String())
	}

	// 3. Mantenimiento escanea UKG01 -> en_atencion con botón "Cerrar Paro" (sin "Ya quedó")
	reqAtt := httptest.NewRequest(http.MethodGet, "/paros/maquina/1", nil)
	reqAtt.SetPathValue("id", "1")
	reqAtt = reqAtt.WithContext(WithUser(reqAtt.Context(), &manttoUser))
	recAtt := httptest.NewRecorder()
	paros.ServeParoMaquina(recAtt, reqAtt)
	bodyAtt := recAtt.Body.String()
	if recAtt.Code != http.StatusOK || !strings.Contains(bodyAtt, "Cerrar Paro") || strings.Contains(bodyAtt, "Ya quedó") {
		t.Fatalf("expected 'Cerrar Paro' without 'Ya quedó', got code=%d", recAtt.Code)
	}

	// 4. Crear un paro en 'reportado' en máquina 2 y verificar tabla reactiva + HH:MM + title
	reqScan2 := httptest.NewRequest(http.MethodGet, "/paros/maquina/2", nil)
	reqScan2.SetPathValue("id", "2")
	paros.ServeParoMaquina(httptest.NewRecorder(), reqScan2)

	reqList := httptest.NewRequest(http.MethodGet, "/paros", nil)
	reqList = reqList.WithContext(WithUser(reqList.Context(), &manttoUser))
	reqList.Header.Set("HX-Request", "true")
	recList := httptest.NewRecorder()
	paros.ServeParos(recList, reqList)
	bodyList := recList.Body.String()
	if recList.Code != http.StatusOK ||
		!strings.Contains(bodyList, "En Paro") ||
		!strings.Contains(bodyList, "Atendiendo") ||
		!strings.Contains(bodyList, `underline decoration-dotted cursor-help" title="`) {
		t.Fatalf("reactive paros_list failed: code=%d body=%s", recList.Code, bodyList)
	}
}

func TestCerrarParoPorcentajeFuncionamiento(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	defer conn.Close()
	if err := database.Migrate(conn); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	repo := repository.New(conn)
	if err := repo.CreateMaquina(t.Context(), models.Maquina{Nombre: "CK UBS1", Proceso: "Confection"}); err != nil {
		t.Fatal(err)
	}
	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatal(err)
	}
	paros := NewParosHandler(repo, dash.Templates())

	inicio10m := time.Now().Add(-10 * time.Minute).Format("2006-01-02 15:04:05")
	cases := []struct {
		pct      string
		expected int
	}{
		{"50", 5},
		{"0", 10},
		{"100", 0},
	}
	for i, tc := range cases {
		id, err := repo.CreateParoMaquina(t.Context(), models.ParoMaquina{
			Fecha:      "2026-12-04",
			Turno:      "1er",
			MaquinaID:  1,
			Estado:     "en_atencion",
			HoraInicio: inicio10m,
		})
		if err != nil {
			t.Fatal(err)
		}
		form := url.Values{
			"categoria_paro":            {"Ajustes de Maquina"},
			"porcentaje_funcionamiento": {tc.pct},
			"remediacion":               {"Prueba porcentaje"},
		}
		req := httptest.NewRequest(http.MethodPost, "/paros/cerrar", strings.NewReader(form.Encode()))
		req.SetPathValue("id", strconv.FormatInt(id, 10))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		paros.CerrarParo(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("case %d (%s%%) status=%d body=%s", i, tc.pct, rec.Code, rec.Body.String())
		}
		got, err := repo.GetParoMaquinaPorID(t.Context(), id)
		if err != nil || got.Minutos != tc.expected {
			t.Fatalf("case %d (%s%%): minutos=%d, esperado=%d (err=%v)", i, tc.pct, got.Minutos, tc.expected, err)
		}
	}
}

func TestAbrirParoManualYRolloverTurno(t *testing.T) {
	conn, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	defer conn.Close()
	if err := database.Migrate(conn); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	repo := repository.New(conn)
	if err := repo.CreateOperador(t.Context(), models.Operador{NumeroEmpleado: "32600011", Nombre: "OP ROLLOVER"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMaquina(t.Context(), models.Maquina{Nombre: "CK UBS1", Proceso: "Confection"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SyncPaseListaOperador(t.Context(), "2026-12-03", "1er", "", "presente", "", 1, []int64{1}); err != nil {
		t.Fatal(err)
	}

	dash, err := NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		t.Fatal(err)
	}
	paros := NewParosHandler(repo, dash.Templates())

	// 1. AbrirParoManual abre paro en 'reportado' y redirige con ?nuevo=1
	form := url.Values{"maquina_id": {"1"}, "fecha": {"2026-12-03"}, "turno": {"1er"}}
	reqOpen := httptest.NewRequest(http.MethodPost, "/paros/abrir", strings.NewReader(form.Encode()))
	reqOpen.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recOpen := httptest.NewRecorder()
	paros.AbrirParoManual(recOpen, reqOpen)
	if recOpen.Code != http.StatusSeeOther || !strings.Contains(recOpen.Header().Get("Location"), "/paros/maquina/1") {
		t.Fatalf("AbrirParoManual falló: code=%d loc=%s", recOpen.Code, recOpen.Header().Get("Location"))
	}

	// Ajustar hora_inicio a 14:40:00 con 50% funcionamiento (20 min hasta cierre de 1er turno 15:00 => 10 min efectivos)
	if _, err := conn.Exec(`UPDATE paros_maquina SET hora_inicio = '2026-12-03 14:40:00', porcentaje_funcionamiento = 50 WHERE id = 1;`); err != nil {
		t.Fatal(err)
	}

	// 2. Rollover a las 15:05:00 -> marca ID 1 como 'no_resuelto' con 10 min y abre ID 2 en 2do turno sin operador
	nowAfter := time.Date(2026, 12, 3, 15, 5, 0, 0, time.Local)
	if err := paros.RolloverParosVencidos(t.Context(), nowAfter); err != nil {
		t.Fatalf("RolloverParosVencidos: %v", err)
	}

	p1, err := repo.GetParoMaquinaPorID(t.Context(), 1)
	if err != nil || p1.Estado != "no_resuelto" || p1.Minutos != 10 || p1.HoraFin != "2026-12-03 15:00:00" {
		t.Fatalf("paro 1 esperado no_resuelto con 10m al 15:00, got %+v err=%v", p1, err)
	}

	p2, err := repo.GetParoActivoPorMaquina(t.Context(), 1)
	if err != nil || p2 == nil || p2.Turno != "2do" || p2.Fecha != "2026-12-03" || p2.OperadorNombre != "" || p2.HoraInicio != "2026-12-03 15:00:00" {
		t.Fatalf("paro 2 rollover esperado en 2do turno sin operador, got %+v err=%v", p2, err)
	}
}
