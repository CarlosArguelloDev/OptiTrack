package handlers

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"optitrack/internal/models"

	"github.com/xuri/excelize/v2"
)

// ExportPaseListaExcel genera un archivo .xlsx con una hoja por cada día del rango solicitado.
func (h *DashboardHandler) ExportPaseListaExcel(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fechaBase := strings.TrimSpace(q.Get("fecha"))
	if fechaBase == "" {
		fechaBase = time.Now().Format("2006-01-02")
	}
	fechaInicioStr := strings.TrimSpace(q.Get("fecha_inicio"))
	if fechaInicioStr == "" {
		fechaInicioStr = fechaBase
	}
	fechaFinStr := strings.TrimSpace(q.Get("fecha_fin"))
	if fechaFinStr == "" {
		fechaFinStr = fechaInicioStr
	}

	inicio, err := time.Parse("2006-01-02", fechaInicioStr)
	if err != nil {
		http.Error(w, "Fecha inicio inválida (use YYYY-MM-DD)", http.StatusBadRequest)
		return
	}
	fin, err := time.Parse("2006-01-02", fechaFinStr)
	if err != nil {
		http.Error(w, "Fecha fin inválida (use YYYY-MM-DD)", http.StatusBadRequest)
		return
	}
	if fin.Before(inicio) {
		http.Error(w, "La fecha fin no puede ser menor que la fecha inicio", http.StatusBadRequest)
		return
	}
	dias := int(fin.Sub(inicio)/(24*time.Hour)) + 1
	if dias > 62 {
		http.Error(w, "El rango máximo de exportación es de 62 días", http.StatusBadRequest)
		return
	}

	turno := strings.TrimSpace(q.Get("turno"))
	if turno != "1er" && turno != "2do" && turno != "3er" && turno != "todos" {
		turno = "1er"
	}

	operadores, err := h.repo.ListOperadores(r.Context())
	if err != nil {
		http.Error(w, "Error consultando operadores: "+err.Error(), http.StatusInternalServerError)
		return
	}
	asignaciones, err := h.repo.GetAsignacionesPorRango(r.Context(), fechaInicioStr, fechaFinStr, turno)
	if err != nil {
		http.Error(w, "Error consultando pase de lista: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Filtrar operadores con la misma lógica que la vista de Pase de Lista.
	pgFilter := toSet(cleanSlice(q["prod_group"]))
	shFilter := toSet(cleanSlice(q["shift"]))
	ccFilter := toSet(cleanSlice(q["cost_center"]))
	qLower := strings.ToLower(strings.TrimSpace(q.Get("q")))

	filtrados := make([]models.Operador, 0, len(operadores))
	for _, op := range operadores {
		if len(pgFilter) > 0 && !pgFilter[op.ProdGroup] {
			continue
		}
		if len(shFilter) > 0 && !shFilter[op.Shift] {
			continue
		}
		if len(ccFilter) > 0 && !ccFilter[op.CostCenter] {
			continue
		}
		if qLower != "" {
			hay := strings.ToLower(op.NumeroEmpleado + " " + op.Nombre + " " + op.ProdGroup + " " + op.CostCenter)
			if !strings.Contains(hay, qLower) {
				continue
			}
		}
		filtrados = append(filtrados, op)
	}

	type opTurnoSummary struct {
		asistencia string
		tipoFalta  string
		maquinas   []string
		seenMaq    map[string]bool
	}
	// Agrupar por fecha -> operador_id -> turno -> resumen
	porDia := make(map[string]map[int64]map[string]*opTurnoSummary)
	for _, a := range asignaciones {
		if porDia[a.Fecha] == nil {
			porDia[a.Fecha] = make(map[int64]map[string]*opTurnoSummary)
		}
		if porDia[a.Fecha][a.OperadorID] == nil {
			porDia[a.Fecha][a.OperadorID] = make(map[string]*opTurnoSummary)
		}
		sum := porDia[a.Fecha][a.OperadorID][a.Turno]
		if sum == nil {
			sum = &opTurnoSummary{
				asistencia: a.Asistencia,
				tipoFalta:  a.TipoFalta,
				seenMaq:    make(map[string]bool),
			}
			porDia[a.Fecha][a.OperadorID][a.Turno] = sum
		}
		if a.MaquinaNombre != "" && !sum.seenMaq[a.MaquinaNombre] {
			sum.seenMaq[a.MaquinaNombre] = true
			sum.maquinas = append(sum.maquinas, a.MaquinaNombre)
		}
	}

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 12, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"005596"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
	})
	summaryStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 10, Color: "005596"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"EBF3FA"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
	})
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 10, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"1E293B"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders("334155"),
	})
	cellStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10, Color: "1E293B"},
		Alignment: &excelize.Alignment{Vertical: "center"},
		Border:    thinBorders("CBD5E1"),
	})
	centerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10, Color: "1E293B"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders("CBD5E1"),
	})
	presenteStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 10, Color: "065F46"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"D1FAE5"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders("CBD5E1"),
	})
	faltaStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 10, Color: "9F1239"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"FFE4E6"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders("CBD5E1"),
	})
	sinListaStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Italic: true, Size: 10, Color: "64748B"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"F8FAFC"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border:    thinBorders("CBD5E1"),
	})

	turnoLabel := turno
	if turno == "todos" {
		turnoLabel = "Todos los turnos"
	}

	headers := []string{"Nómina", "Trabajador", "Prod_Group", "Shift", "Cost Center", "Turno", "Asistencia", "Tipo de Falta", "Máquinas Asignadas"}
	colWidths := map[string]float64{
		"A": 12, "B": 30, "C": 16, "D": 10, "E": 24, "F": 10, "G": 16, "H": 22, "I": 28,
	}

	for d := 0; d < dias; d++ {
		fechaDia := inicio.AddDate(0, 0, d).Format("2006-01-02")
		if _, err := f.NewSheet(fechaDia); err != nil {
			http.Error(w, "Error creando hoja Excel: "+err.Error(), http.StatusInternalServerError)
			return
		}

		_ = f.MergeCell(fechaDia, "A1", "I1")
		_ = f.SetCellValue(fechaDia, "A1", fmt.Sprintf("OptiTrack — Pase de Lista | Fecha: %s | Turno: %s", fechaDia, turnoLabel))
		_ = f.SetCellStyle(fechaDia, "A1", "I1", titleStyle)
		_ = f.SetRowHeight(fechaDia, 1, 24)

		_ = f.MergeCell(fechaDia, "A2", "I2")
		_ = f.SetRowHeight(fechaDia, 2, 20)

		for idx, hTitle := range headers {
			col, _ := excelize.ColumnNumberToName(idx + 1)
			cell := fmt.Sprintf("%s4", col)
			_ = f.SetCellValue(fechaDia, cell, hTitle)
		}
		_ = f.SetCellStyle(fechaDia, "A4", "I4", headerStyle)
		_ = f.SetRowHeight(fechaDia, 4, 22)

		rowNum := 5
		var presentes, faltas, sinLista int
		diaMap := porDia[fechaDia]

		writeRow := func(op models.Operador, turnoVal string, sum *opTurnoSummary) {
			cc := op.FullCostCenter
			if cc == "" {
				cc = op.CostCenter
			}
			asistTxt := "Sin pasar lista"
			asistStyle := sinListaStyle
			tipoFalta := ""
			maqsTxt := ""

			if sum != nil {
				switch sum.asistencia {
				case "presente":
					asistTxt = "Presente"
					asistStyle = presenteStyle
					presentes++
				case "falta":
					asistTxt = "Falta"
					asistStyle = faltaStyle
					tipoFalta = sum.tipoFalta
					faltas++
				default:
					sinLista++
				}
				maqsTxt = strings.Join(sum.maquinas, ", ")
			} else {
				sinLista++
			}

			_ = f.SetCellValue(fechaDia, fmt.Sprintf("A%d", rowNum), op.NumeroEmpleado)
			_ = f.SetCellValue(fechaDia, fmt.Sprintf("B%d", rowNum), op.Nombre)
			_ = f.SetCellValue(fechaDia, fmt.Sprintf("C%d", rowNum), op.ProdGroup)
			_ = f.SetCellValue(fechaDia, fmt.Sprintf("D%d", rowNum), op.Shift)
			_ = f.SetCellValue(fechaDia, fmt.Sprintf("E%d", rowNum), cc)
			_ = f.SetCellValue(fechaDia, fmt.Sprintf("F%d", rowNum), turnoVal)
			_ = f.SetCellValue(fechaDia, fmt.Sprintf("G%d", rowNum), asistTxt)
			_ = f.SetCellValue(fechaDia, fmt.Sprintf("H%d", rowNum), tipoFalta)
			_ = f.SetCellValue(fechaDia, fmt.Sprintf("I%d", rowNum), maqsTxt)

			_ = f.SetCellStyle(fechaDia, fmt.Sprintf("A%d", rowNum), fmt.Sprintf("A%d", rowNum), centerStyle)
			_ = f.SetCellStyle(fechaDia, fmt.Sprintf("B%d", rowNum), fmt.Sprintf("C%d", rowNum), cellStyle)
			_ = f.SetCellStyle(fechaDia, fmt.Sprintf("D%d", rowNum), fmt.Sprintf("D%d", rowNum), centerStyle)
			_ = f.SetCellStyle(fechaDia, fmt.Sprintf("E%d", rowNum), fmt.Sprintf("E%d", rowNum), cellStyle)
			_ = f.SetCellStyle(fechaDia, fmt.Sprintf("F%d", rowNum), fmt.Sprintf("F%d", rowNum), centerStyle)
			_ = f.SetCellStyle(fechaDia, fmt.Sprintf("G%d", rowNum), fmt.Sprintf("G%d", rowNum), asistStyle)
			_ = f.SetCellStyle(fechaDia, fmt.Sprintf("H%d", rowNum), fmt.Sprintf("I%d", rowNum), cellStyle)
			_ = f.SetRowHeight(fechaDia, rowNum, 19)
			rowNum++
		}

		for _, op := range filtrados {
			opTurnos := diaMap[op.ID]
			if turno == "todos" {
				if len(opTurnos) == 0 {
					writeRow(op, "—", nil)
					continue
				}
				turnosOrden := make([]string, 0, len(opTurnos))
				for t := range opTurnos {
					turnosOrden = append(turnosOrden, t)
				}
				sort.Strings(turnosOrden)
				for _, t := range turnosOrden {
					writeRow(op, t, opTurnos[t])
				}
			} else {
				writeRow(op, turno, opTurnos[turno])
			}
		}

		totalRows := presentes + faltas + sinLista
		_ = f.SetCellValue(fechaDia, "A2", fmt.Sprintf("Total: %d   |   Presentes: %d   |   Faltas: %d   |   Sin pasar lista: %d", totalRows, presentes, faltas, sinLista))
		_ = f.SetCellStyle(fechaDia, "A2", "I2", summaryStyle)

		for col, width := range colWidths {
			_ = f.SetColWidth(fechaDia, col, col, width)
		}
		lastRow := rowNum - 1
		if lastRow < 4 {
			lastRow = 4
		}
		_ = f.AutoFilter(fechaDia, fmt.Sprintf("A4:I%d", lastRow), nil)
		_ = f.SetPanes(fechaDia, &excelize.Panes{
			Freeze:      true,
			YSplit:      4,
			TopLeftCell: "A5",
			ActivePane:  "bottomLeft",
		})
	}

	_ = f.DeleteSheet("Sheet1")
	f.SetActiveSheet(0)

	filename := fmt.Sprintf("pase_lista_%s.xlsx", fechaInicioStr)
	if fechaInicioStr != fechaFinStr {
		filename = fmt.Sprintf("pase_lista_%s_a_%s.xlsx", fechaInicioStr, fechaFinStr)
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	if err := f.Write(w); err != nil {
		http.Error(w, "Error generando Excel: "+err.Error(), http.StatusInternalServerError)
	}
}

func thinBorders(color string) []excelize.Border {
	return []excelize.Border{
		{Type: "left", Color: color, Style: 1},
		{Type: "top", Color: color, Style: 1},
		{Type: "bottom", Color: color, Style: 1},
		{Type: "right", Color: color, Style: 1},
	}
}
