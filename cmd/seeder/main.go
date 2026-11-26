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
	excelPath := flag.String("excel", `C:\Users\IT-Touch\Downloads\OEE PRODUCCION OCTUBRE 2026 REV01\OEE PRODUCCION OCTUBRE 2026 REV01.xlsx`, "Ruta al archivo Excel OEE")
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

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	stats, err := seeder.SeedFromExcel(ctx, conn, *excelPath)
	if err != nil {
		log.Fatalf("error sembrando catálogos desde Excel: %v", err)
	}

	log.Printf("Siembra completada: %d operadores, %d máquinas, %d números de parte (%d filas omitidas)",
		stats.Operadores, stats.Maquinas, stats.NumerosParte, stats.Omitidos)
}
