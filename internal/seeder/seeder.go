package seeder

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"optitrack/internal/models"
	"optitrack/internal/repository"
)

// SeedStats resume los registros procesados desde el Excel.
type SeedStats struct {
	Operadores   int
	Maquinas     int
	NumerosParte int
	Omitidos     int
}

// SeedConfirmacionesKG lee únicamente la hoja 'Confirmaciones KG' de Copy of Confirmaciones 2026_Report.xlsx
// (evitando tocar hojas pesadas como 'BD Confirmaciones') y actualiza los datos completos de operadores.
func SeedConfirmacionesKG(ctx context.Context, conn *sql.DB, reportPath string) (int, int, error) {
	f, err := excelize.OpenFile(reportPath)
	if err != nil {
		return 0, 0, fmt.Errorf("abriendo reporte (%s): %w", reportPath, err)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			log.Printf("advertencia al cerrar reporte: %v", closeErr)
		}
	}()

	rowsIter, err := f.Rows("Confirmaciones KG")
	if err != nil {
		return 0, 0, fmt.Errorf("abriendo hoja 'Confirmaciones KG': %w", err)
	}
	defer func() { _ = rowsIter.Close() }()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("iniciando transacción: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	repo := repository.New(conn)
	count, skipped, rowIdx := 0, 0, 0

	for rowsIter.Next() {
		rowIdx++
		row, err := rowsIter.Columns()
		if err != nil {
			return count, skipped, fmt.Errorf("leyendo fila %d de 'Confirmaciones KG': %w", rowIdx, err)
		}
		if rowIdx == 1 {
			continue // Encabezados
		}
		numEmp := cellAt(row, 0) // Col A: ID
		nombre := cellAt(row, 1) // Col B: Name
		if numEmp == "" || nombre == "" || !isDigits(numEmp) {
			skipped++
			continue
		}
		sen := normalizeSpaces(cellAt(row, 3))
		op := models.Operador{
			NumeroEmpleado:      numEmp,
			Nombre:              normalizeSpaces(nombre),
			Gender:              cellAt(row, 2),
			SeniorityGroup:      sen,
			ProdGroup:           cellAt(row, 4),
			Shift:               cellAt(row, 5),
			Position:            cellAt(row, 6),
			CC:                  cellAt(row, 7),
			CostCenter:          cellAt(row, 8),
			FullCostCenter:      cellAt(row, 9),
			CentroCosto:         cellAt(row, 4),
			PorcentajeExpertise: expertisePorSeniority(sen),
		}
		if err := repo.UpsertOperador(ctx, tx, op); err != nil {
			return count, skipped, fmt.Errorf("fila %d de 'Confirmaciones KG': %w", rowIdx, err)
		}
		count++
	}

	if err := tx.Commit(); err != nil {
		return count, skipped, fmt.Errorf("confirmando transacción Confirmaciones KG: %w", err)
	}
	return count, skipped, nil
}

func expertisePorSeniority(sen string) int {
	u := strings.ToUpper(sen)
	switch {
	case strings.Contains(u, "3-"):
		return 40
	case strings.Contains(u, "4 - 6"), strings.Contains(u, "4-6"):
		return 60
	case strings.Contains(u, "6+"):
		return 80
	default:
		return 100
	}
}

func normalizeSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// SeedFromExcel lee las hojas 'Lista Personal' y 'RATE CV' e inserta los catálogos en SQLite.
func SeedFromExcel(ctx context.Context, conn *sql.DB, excelPath string) (SeedStats, error) {
	var stats SeedStats

	f, err := excelize.OpenFile(excelPath)
	if err != nil {
		return stats, fmt.Errorf("abriendo archivo excel (%s): %w", excelPath, err)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			log.Printf("advertencia al cerrar excel: %v", closeErr)
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return stats, fmt.Errorf("iniciando transacción: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	repo := repository.New(conn)

	ops, skippedOps, err := seedOperadores(ctx, f, repo, tx)
	if err != nil {
		return stats, err
	}
	stats.Operadores = ops
	stats.Omitidos += skippedOps

	parts, maqs, skippedRate, err := seedRateCV(ctx, f, repo, tx)
	if err != nil {
		return stats, err
	}
	stats.NumerosParte = parts
	stats.Maquinas = maqs
	stats.Omitidos += skippedRate

	if err := tx.Commit(); err != nil {
		return stats, fmt.Errorf("confirmando transacción de siembra: %w", err)
	}
	return stats, nil
}

func seedOperadores(ctx context.Context, f *excelize.File, repo *repository.Repository, tx *sql.Tx) (int, int, error) {
	rows, err := f.GetRows("Lista Personal")
	if err != nil {
		return 0, 0, fmt.Errorf("leyendo hoja 'Lista Personal': %w", err)
	}

	count, skipped := 0, 0
	for i, row := range rows {
		if i == 0 {
			continue // Encabezado: NUM | PERSONAL NUMBER | NAME | PROCESS
		}
		numEmp := cellAt(row, 1) // Col B
		nombre := cellAt(row, 2) // Col C
		cc := cellAt(row, 3)     // Col D
		if numEmp == "" || nombre == "" {
			skipped++
			continue
		}
		op := models.Operador{
			NumeroEmpleado: numEmp,
			Nombre:         nombre,
			CentroCosto:    cc,
		}
		if err := repo.UpsertOperador(ctx, tx, op); err != nil {
			return count, skipped, fmt.Errorf("fila %d de 'Lista Personal': %w", i+1, err)
		}
		count++
	}
	return count, skipped, nil
}

func seedRateCV(ctx context.Context, f *excelize.File, repo *repository.Repository, tx *sql.Tx) (int, int, int, error) {
	rows, err := f.GetRows("RATE CV")
	if err != nil {
		return 0, 0, 0, fmt.Errorf("leyendo hoja 'RATE CV': %w", err)
	}

	partsCount, maqsCount, skipped := 0, 0, 0
	seenMaqs := make(map[string]struct{})

	for i, row := range rows {
		if i == 0 {
			continue // Encabezado
		}

		// Catálogo de Números de Parte (Cols B..G)
		codigo := cellAt(row, 1) // Col B
		if codigo != "" {
			pzHora, errPz := parseFloatClean(cellAt(row, 2)) // Col C: PZ / HR
			cavs, errCav := parseIntClean(cellAt(row, 3))    // Col D: CAVIDADES
			brandsHr, _ := parseFloatClean(cellAt(row, 6))   // Col G: BRANS X HORA

			if errPz != nil || pzHora <= 0 || errCav != nil || cavs <= 0 {
				log.Printf("RATE CV fila %d: parte %q omitida por estándar/cavidades inválidas (pz=%q, cav=%q)", i+1, codigo, cellAt(row, 2), cellAt(row, 3))
				skipped++
			} else {
				if brandsHr < 0 {
					brandsHr = 0
				}
				np := models.NumeroParte{
					Codigo:         codigo,
					Proceso:        inferirProceso(codigo),
					PzHoraEstandar: pzHora,
					Cavidades:      cavs,
					BrandsHora:     brandsHr,
				}
				if err := repo.UpsertNumeroParte(ctx, tx, np); err != nil {
					return partsCount, maqsCount, skipped, fmt.Errorf("fila %d de 'RATE CV' (parte): %w", i+1, err)
				}
				partsCount++
			}
		}

		// Catálogo de Máquinas (Col J, índice 9)
		maqNombre := cellAt(row, 9)
		if maqNombre != "" {
			if _, exists := seenMaqs[maqNombre]; !exists {
				seenMaqs[maqNombre] = struct{}{}
				maq := models.Maquina{
					Nombre:  maqNombre,
					Proceso: inferirProceso(maqNombre),
				}
				if err := repo.UpsertMaquina(ctx, tx, maq); err != nil {
					return partsCount, maqsCount, skipped, fmt.Errorf("fila %d de 'RATE CV' (máquina): %w", i+1, err)
				}
				maqsCount++
			}
		}
	}

	return partsCount, maqsCount, skipped, nil
}

// inferirProceso mapea los prefijos de parte/máquina validados en 'Confe y Vulk' y 'RATE CV'.
func inferirProceso(codigoONombre string) string {
	upper := strings.ToUpper(strings.TrimSpace(codigoONombre))
	switch {
	case strings.HasPrefix(upper, "AK"), strings.HasPrefix(upper, "EA"):
		return "Vulcanized"
	case strings.HasPrefix(upper, "CB"), strings.HasPrefix(upper, "CK"), strings.HasPrefix(upper, "SCK"):
		return "Confection"
	default:
		return "Confection"
	}
}

func cellAt(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func parseFloatClean(s string) (float64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return 0, fmt.Errorf("valor vacío")
	}
	return strconv.ParseFloat(s, 64)
}

func parseIntClean(s string) (int, error) {
	f, err := parseFloatClean(s)
	if err != nil {
		return 0, err
	}
	return int(f + 0.5), nil
}
