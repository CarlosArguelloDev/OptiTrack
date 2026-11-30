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
	excelPath := flag.String("excel", "", "Ruta opcional al archivo Excel OEE (RATE CV / Lista Personal)")
	reportPath := flag.String("report", `C:\Users\IT-Touch\Downloads\Copy of Confirmaciones 2026_Report.xlsx`, "Ruta al archivo Copy of Confirmaciones 2026_Report.xlsx")
	cleanOps := flag.Bool("clean-ops", false, "Limpiar operadores y asignaciones previas antes de sembrar Confirmaciones KG")
	dbPath := flag.String("db", "./optitrack.db", "Ruta a la base de datos SQLite")
	flag.Parse()

	conn, err := database.Open(*dbPath)
	if err != nil {
		log.Fatalf("error abriendo base de datos: %v", err)
	}
	defer conn.Close()

	if err := database.Migrate(conn); err != nil {
		log.Fatalf("error ejecutando migraciones: %v", err)
	}

	if *cleanOps {
		if _, err := conn.Exec(`DELETE FROM asignaciones_turno; DELETE FROM operadores;`); err != nil {
			log.Fatalf("error limpiando operadores previos: %v", err)
		}
		log.Printf("Operadores y asignaciones previas limpiados.")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if *excelPath != "" {
		stats, err := seeder.SeedFromExcel(ctx, conn, *excelPath)
		if err != nil {
			log.Fatalf("error sembrando catálogos desde Excel: %v", err)
		}
		log.Printf("RATE CV / Lista Personal: %d operadores, %d máquinas, %d números de parte (%d omitidas)",
			stats.Operadores, stats.Maquinas, stats.NumerosParte, stats.Omitidos)
	}

	if *reportPath != "" {
		ops, skipped, err := seeder.SeedConfirmacionesKG(ctx, conn, *reportPath)
		if err != nil {
			log.Fatalf("error sembrando desde Confirmaciones KG: %v", err)
		}
		log.Printf("Confirmaciones KG: %d operadores actualizados (%d filas omitidas)", ops, skipped)
	}
}
