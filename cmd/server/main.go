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

	onlyLider := func(fn http.HandlerFunc) http.Handler {
		return auth.RequireRoles("lider")(fn)
	}
	manttoOrLider := func(fn http.HandlerFunc) http.Handler {
		return auth.RequireRoles("mantenimiento", "lider")(fn)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.FileServer(http.FS(web.StaticFS)))
	mux.HandleFunc("GET /login", auth.ServeLogin)
	mux.HandleFunc("POST /login", auth.PostLogin)
	mux.HandleFunc("GET /logout", auth.Logout)
	mux.HandleFunc("POST /logout", auth.Logout)

	// Flujo público para Operador (sin login): escáner QR y reportar paro en máquina
	mux.HandleFunc("GET /escaner", paros.ServeEscaner)
	mux.HandleFunc("GET /paros/maquina/{id}", paros.ServeParoMaquina)
	mux.HandleFunc("POST /paros/{id}/operador", paros.ActualizarParoOperador)

	// Mantenimiento y Líder
	mux.Handle("GET /paros", manttoOrLider(paros.ServeParos))
	mux.Handle("GET /paros/qrs", manttoOrLider(paros.ServeMaquinasQRs))
	mux.Handle("POST /paros/{id}/cerrar", manttoOrLider(paros.CerrarParo))
	mux.Handle("DELETE /paros/{id}", manttoOrLider(paros.EliminarParo))

	// Solo Líder
	mux.Handle("GET /", onlyLider(dash.ServeDashboard))
	mux.Handle("GET /pase-lista", onlyLider(dash.ServePaseLista))
	mux.Handle("POST /pase-lista/marcar", onlyLider(dash.QuickPaseLista))
	mux.Handle("POST /asignaciones", onlyLider(dash.CreateAsignacion))
	mux.Handle("POST /asignaciones/copiar", onlyLider(dash.CopyAsignaciones))
	mux.Handle("POST /asignaciones/{id}/asistencia", onlyLider(dash.SetAsistencia))
	mux.Handle("POST /asignaciones/{id}/minutos", onlyLider(dash.SetAsignacionMinutos))
	mux.Handle("DELETE /asignaciones/{id}", onlyLider(dash.DeleteAsignacion))
	mux.Handle("POST /operadores/{id}/expertise", onlyLider(dash.SetOperadorExpertise))
	mux.Handle("POST /registros/produccion", onlyLider(dash.UpsertProduccion))
	mux.Handle("POST /registros/paros", onlyLider(dash.CreateParo))
	mux.Handle("DELETE /registros/paros/{id}", onlyLider(dash.DeleteParo))
	mux.Handle("GET /celda/editar", onlyLider(dash.GetCeldaModal))

	mux.Handle("GET /catalogos/operadores", onlyLider(cats.ListOperadores))
	mux.Handle("POST /catalogos/operadores", onlyLider(cats.CreateOperador))
	mux.Handle("POST /catalogos/operadores/{id}", onlyLider(cats.UpdateOperador))
	mux.Handle("POST /catalogos/operadores/{id}/expertise", onlyLider(cats.UpdateOperadorExpertise))
	mux.Handle("DELETE /catalogos/operadores/{id}", onlyLider(cats.DeleteOperador))

	mux.Handle("GET /catalogos/maquinas", onlyLider(cats.ListMaquinas))
	mux.Handle("POST /catalogos/maquinas", onlyLider(cats.CreateMaquina))
	mux.Handle("POST /catalogos/maquinas/{id}", onlyLider(cats.UpdateMaquina))
	mux.Handle("DELETE /catalogos/maquinas/{id}", onlyLider(cats.DeleteMaquina))

	mux.Handle("GET /catalogos/partes", onlyLider(cats.ListPartes))
	mux.Handle("POST /catalogos/partes", onlyLider(cats.CreateParte))
	mux.Handle("POST /catalogos/partes/{id}", onlyLider(cats.UpdateParte))
	mux.Handle("DELETE /catalogos/partes/{id}", onlyLider(cats.DeleteParte))

	mux.Handle("GET /usuarios", onlyLider(auth.ServeUsuarios))
	mux.Handle("POST /usuarios", onlyLider(auth.CreateUsuario))
	mux.Handle("DELETE /usuarios/{id}", onlyLider(auth.DeleteUsuario))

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
