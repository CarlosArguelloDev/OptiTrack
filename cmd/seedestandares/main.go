package main

import (
	"context"
	"flag"
	"log"
	"time"

	"optitrack/internal/database"
	"optitrack/internal/seeder"
)

func main() {
	reportPath := flag.String("report", `C:\Users\IT-Touch\Downloads\Copy of Confirmaciones 2026_Report.xlsx`, "Ruta a Copy of Confirmaciones 2026_Report.xlsx")
	dbPath := flag.String("db", "./optitrack.db", "Ruta a la base de datos SQLite")
	clean := flag.Bool("clean", false, "Borrar estándares antiguos (numeros_parte y asignaciones previas) antes de insertar los nuevos")
	flag.Parse()

	conn, err := database.Open(*dbPath)
	if err != nil {
		log.Fatalf("error abriendo base de datos: %v", err)
	}
	defer conn.Close()

	if err := database.Migrate(conn); err != nil {
		log.Fatalf("error ejecutando migraciones: %v", err)
	}

	if *clean {
		if _, err := conn.Exec(`DELETE FROM asignaciones_turno; DELETE FROM numeros_parte;`); err != nil {
			log.Fatalf("error borrando estándares antiguos: %v", err)
		}
		log.Printf("Estándares antiguos (numeros_parte y asignaciones previas) eliminados.")
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	stats, err := seeder.SeedEstandaresFromBDConfirmaciones(ctx, conn, *reportPath)
	if err != nil {
		log.Fatalf("error extrayendo estándares desde BD Confirmaciones: %v", err)
	}

	log.Printf("Estándares SAP extraídos en %s: %d filas leídas, %d válidas, %d estándares únicos, %d Work Centers (%d omitidas)",
		time.Since(start).Round(time.Millisecond), stats.FilasLeidas, stats.FilasValidas, stats.EstandaresUnicos, stats.WorkCenters, stats.Omitidas)
}
