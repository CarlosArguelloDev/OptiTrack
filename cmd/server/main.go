package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"time"

	"optitrack/internal/database"
	"optitrack/internal/handlers"
	"optitrack/internal/repository"
	"optitrack/web"
)

func main() {
	addr := flag.String("addr", ":8080", "Dirección HTTP de escucha (vacío para deshabilitar)")
	tlsAddr := flag.String("tls-addr", ":8443", "Dirección HTTPS de escucha para escáner QR móvil (vacío para deshabilitar)")
	tlsCert := flag.String("tls-cert", "./certs/optitrack.crt", "Ruta al certificado TLS")
	tlsKey := flag.String("tls-key", "./certs/optitrack.key", "Ruta a la llave privada TLS")
	dbPath := flag.String("db", "./optitrack.db", "Ruta a la base de datos SQLite")
	flag.Parse()

	conn, err := database.Open(*dbPath)
	if err != nil {
		log.Fatalf("error abriendo SQLite: %v", err)
	}
	defer conn.Close()

	if err := database.Migrate(conn); err != nil {
		log.Fatalf("error aplicando migraciones: %v", err)
	}

	repo := repository.New(conn)
	dash, err := handlers.NewDashboardHandler(repo, web.TemplatesFS)
	if err != nil {
		log.Fatalf("error cargando plantillas: %v", err)
	}
	cats := handlers.NewCatalogosHandler(repo, dash.Templates())
	paros := handlers.NewParosHandler(repo, dash.Templates())
	auth := handlers.NewAuthHandler(repo, dash.Templates())
	if err := auth.EnsureDefaultUsers(context.Background()); err != nil {
		log.Fatalf("error sembrando usuarios iniciales: %v", err)
	}

	onlyAdmin := func(fn http.HandlerFunc) http.Handler {
		return auth.RequireRoles("admin")(fn)
	}
	jefeOrAdmin := func(fn http.HandlerFunc) http.Handler {
		return auth.RequireRoles("jefe_produccion", "admin")(fn)
	}
	liderOrAbove := func(fn http.HandlerFunc) http.Handler {
		return auth.RequireRoles("lider", "jefe_produccion", "admin")(fn)
	}
	manttoOrAbove := func(fn http.HandlerFunc) http.Handler {
		return auth.RequireRoles("mantenimiento", "lider", "jefe_produccion", "admin")(fn)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.FileServer(http.FS(web.StaticFS)))
	mux.HandleFunc("GET /login", auth.ServeLogin)
	mux.HandleFunc("POST /login", auth.PostLogin)
	mux.HandleFunc("GET /logout", auth.Logout)
	mux.HandleFunc("POST /logout", auth.Logout)

	// Flujo público para Operador (sin login): QR de máquina y reportar paro
	mux.HandleFunc("GET /paros/maquina/{id}", paros.ServeParoMaquina)
	mux.HandleFunc("POST /paros/{id}/operador", paros.ActualizarParoOperador)

	// Mantenimiento, Team Leader, Jefe de Producción y Admin
	mux.Handle("GET /paros", manttoOrAbove(paros.ServeParos))
	mux.Handle("GET /paros/qrs", manttoOrAbove(paros.ServeMaquinasQRs))
	mux.Handle("POST /paros/{id}/cerrar", manttoOrAbove(paros.CerrarParo))
	mux.Handle("DELETE /paros/{id}", manttoOrAbove(paros.EliminarParo))

	// Team Leader, Jefe de Producción y Admin (Pase de Lista, Operadores y Máquinas)
	mux.Handle("GET /pase-lista", liderOrAbove(dash.ServePaseLista))
	mux.Handle("GET /pase-lista/exportar", liderOrAbove(dash.ExportPaseListaExcel))
	mux.Handle("POST /pase-lista/marcar", liderOrAbove(dash.QuickPaseLista))
	mux.Handle("POST /asignaciones/copiar", liderOrAbove(dash.CopyAsignaciones))
	mux.Handle("GET /catalogos/operadores", liderOrAbove(cats.ListOperadores))
	mux.Handle("POST /catalogos/operadores", liderOrAbove(cats.CreateOperador))
	mux.Handle("POST /catalogos/operadores/{id}", liderOrAbove(cats.UpdateOperador))
	mux.Handle("POST /catalogos/operadores/{id}/expertise", liderOrAbove(cats.UpdateOperadorExpertise))
	mux.Handle("DELETE /catalogos/operadores/{id}", liderOrAbove(cats.DeleteOperador))
	mux.Handle("GET /catalogos/maquinas", liderOrAbove(cats.ListMaquinas))
	mux.Handle("POST /catalogos/maquinas", liderOrAbove(cats.CreateMaquina))
	mux.Handle("POST /catalogos/maquinas/{id}", liderOrAbove(cats.UpdateMaquina))
	mux.Handle("DELETE /catalogos/maquinas/{id}", liderOrAbove(cats.DeleteMaquina))

	// Jefe de Producción y Admin (Tablero OEE, Partes / Brands y registros)
	mux.Handle("GET /", jefeOrAdmin(dash.ServeDashboard))
	mux.Handle("POST /asignaciones", jefeOrAdmin(dash.CreateAsignacion))
	mux.Handle("POST /asignaciones/{id}/asistencia", jefeOrAdmin(dash.SetAsistencia))
	mux.Handle("POST /asignaciones/{id}/minutos", jefeOrAdmin(dash.SetAsignacionMinutos))
	mux.Handle("DELETE /asignaciones/{id}", jefeOrAdmin(dash.DeleteAsignacion))
	mux.Handle("POST /operadores/{id}/expertise", jefeOrAdmin(dash.SetOperadorExpertise))
	mux.Handle("POST /registros/produccion", jefeOrAdmin(dash.UpsertProduccion))
	mux.Handle("POST /registros/paros", jefeOrAdmin(dash.CreateParo))
	mux.Handle("DELETE /registros/paros/{id}", jefeOrAdmin(dash.DeleteParo))
	mux.Handle("GET /celda/editar", jefeOrAdmin(dash.GetCeldaModal))
	mux.Handle("GET /catalogos/partes", jefeOrAdmin(cats.ListPartes))
	mux.Handle("POST /catalogos/partes", jefeOrAdmin(cats.CreateParte))
	mux.Handle("POST /catalogos/partes/{id}", jefeOrAdmin(cats.UpdateParte))
	mux.Handle("DELETE /catalogos/partes/{id}", jefeOrAdmin(cats.DeleteParte))

	// Solo Admin (Administración de Usuarios)
	mux.Handle("GET /usuarios", onlyAdmin(auth.ServeUsuarios))
	mux.Handle("POST /usuarios", onlyAdmin(auth.CreateUsuario))
	mux.Handle("DELETE /usuarios/{id}", onlyAdmin(auth.DeleteUsuario))

	rootHandler := auth.AttachUser(mux)

	newServer := func(listenAddr string) *http.Server {
		return &http.Server{
			Addr:              listenAddr,
			Handler:           rootHandler,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
	}

	if *tlsAddr != "" {
		if err := ensureSelfSignedCert(*tlsCert, *tlsKey); err != nil {
			log.Fatalf("error preparando certificado TLS: %v", err)
		}
		tlsSrv := newServer(*tlsAddr)
		log.Printf("OptiTrack HTTPS escuchando en https://localhost%s", *tlsAddr)
		for _, ip := range localIPv4Addrs() {
			log.Printf("OptiTrack HTTPS LAN (móvil/QR): https://%s%s", ip.String(), *tlsAddr)
		}
		if *addr == "" {
			if err := tlsSrv.ListenAndServeTLS(*tlsCert, *tlsKey); err != nil && err != http.ErrServerClosed {
				log.Fatalf("error del servidor HTTPS: %v", err)
			}
			return
		}
		go func() {
			if err := tlsSrv.ListenAndServeTLS(*tlsCert, *tlsKey); err != nil && err != http.ErrServerClosed {
				log.Fatalf("error del servidor HTTPS: %v", err)
			}
		}()
	}

	srv := newServer(*addr)
	log.Printf("OptiTrack escuchando en http://localhost%s (BD: %s)", *addr, *dbPath)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("error del servidor HTTP: %v", err)
	}
}
