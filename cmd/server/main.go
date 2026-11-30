package main

import (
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
	addr := flag.String("addr", ":8080", "Dirección HTTP de escucha")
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

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.FileServer(http.FS(web.StaticFS)))
	mux.HandleFunc("GET /", dash.ServeDashboard)
	mux.HandleFunc("GET /pase-lista", dash.ServePaseLista)
	mux.HandleFunc("POST /pase-lista/marcar", dash.QuickPaseLista)
	mux.HandleFunc("GET /paros", paros.ServeParos)
	mux.HandleFunc("GET /paros/qrs", paros.ServeMaquinasQRs)
	mux.HandleFunc("GET /paros/maquina/{id}", paros.ServeParoMaquina)
	mux.HandleFunc("POST /paros/registrar", paros.RegistrarParo)
	mux.HandleFunc("DELETE /paros/{id}", paros.EliminarParo)
	mux.HandleFunc("GET /escaner", paros.ServeEscaner)
	mux.HandleFunc("POST /asignaciones", dash.CreateAsignacion)
	mux.HandleFunc("POST /asignaciones/copiar", dash.CopyAsignaciones)
	mux.HandleFunc("POST /asignaciones/{id}/asistencia", dash.SetAsistencia)
	mux.HandleFunc("DELETE /asignaciones/{id}", dash.DeleteAsignacion)
	mux.HandleFunc("POST /operadores/{id}/expertise", dash.SetOperadorExpertise)
	mux.HandleFunc("POST /registros/produccion", dash.UpsertProduccion)
	mux.HandleFunc("POST /registros/paros", dash.CreateParo)
	mux.HandleFunc("DELETE /registros/paros/{id}", dash.DeleteParo)
	mux.HandleFunc("GET /celda/editar", dash.GetCeldaModal)

	mux.HandleFunc("GET /catalogos/operadores", cats.ListOperadores)
	mux.HandleFunc("POST /catalogos/operadores", cats.CreateOperador)
	mux.HandleFunc("POST /catalogos/operadores/{id}", cats.UpdateOperador)
	mux.HandleFunc("POST /catalogos/operadores/{id}/expertise", cats.UpdateOperadorExpertise)
	mux.HandleFunc("DELETE /catalogos/operadores/{id}", cats.DeleteOperador)

	mux.HandleFunc("GET /catalogos/maquinas", cats.ListMaquinas)
	mux.HandleFunc("POST /catalogos/maquinas", cats.CreateMaquina)
	mux.HandleFunc("POST /catalogos/maquinas/{id}", cats.UpdateMaquina)
	mux.HandleFunc("DELETE /catalogos/maquinas/{id}", cats.DeleteMaquina)

	mux.HandleFunc("GET /catalogos/partes", cats.ListPartes)
	mux.HandleFunc("POST /catalogos/partes", cats.CreateParte)
	mux.HandleFunc("POST /catalogos/partes/{id}", cats.UpdateParte)
	mux.HandleFunc("DELETE /catalogos/partes/{id}", cats.DeleteParte)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("OptiTrack escuchando en http://localhost%s (BD: %s)", *addr, *dbPath)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("error del servidor HTTP: %v", err)
	}
}
