package seeder

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"optitrack/internal/models"
	"optitrack/internal/repository"
)

// EstandaresStats resume el resultado del extractor en streaming de BD Confirmaciones.
type EstandaresStats struct {
	FilasLeidas      int
	FilasValidas     int
	EstandaresUnicos int
	WorkCenters      int
	Omitidas         int
}

type xmlWorkbook struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
		RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	} `xml:"sheets>sheet"`
}

type xmlRels struct {
	Rels []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

type xmlRow struct {
	R     int       `xml:"r,attr"`
	Cells []xmlCell `xml:"c"`
}

type xmlCell struct {
	Ref string `xml:"r,attr"`
	T   string `xml:"t,attr"`
	V   string `xml:"v"`
	IS  struct {
		T string `xml:"t"`
	} `xml:"is"`
}

// SeedEstandaresFromBDConfirmaciones lee la hoja 'BD Confirmaciones' en streaming puro
// (archive/zip + encoding/xml) sin cargar el XML en memoria, calcula los estándares exactos
// de SAP (Min/Pz, Pz/Hr, KG/Pz) por (Material, Work Ctr) y puebla numeros_parte.
func SeedEstandaresFromBDConfirmaciones(ctx context.Context, conn *sql.DB, reportPath string) (EstandaresStats, error) {
	var stats EstandaresStats

	zr, err := zip.OpenReader(reportPath)
	if err != nil {
		return stats, fmt.Errorf("abriendo zip xlsx (%s): %w", reportPath, err)
	}
	defer zr.Close()

	entryMap := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		entryMap[f.Name] = f
	}

	targetSheet, err := resolveSheetEntry(entryMap, "BD Confirmaciones")
	if err != nil {
		return stats, err
	}

	ss, err := loadSharedStrings(entryMap["xl/sharedStrings.xml"])
	if err != nil {
		return stats, fmt.Errorf("leyendo sharedStrings: %w", err)
	}

	sheetFile := entryMap[targetSheet]
	if sheetFile == nil {
		return stats, fmt.Errorf("no se encontró entrada %s", targetSheet)
	}
	rc, err := sheetFile.Open()
	if err != nil {
		return stats, fmt.Errorf("abriendo %s: %w", targetSheet, err)
	}
	defer rc.Close()

	estandares := make(map[string]models.NumeroParte, 1024)
	wcSet := make(map[string]struct{})

	dec := xml.NewDecoder(rc)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return stats, fmt.Errorf("decodificando XML de BD Confirmaciones: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "row" {
			continue
		}

		var row xmlRow
		if err := dec.DecodeElement(&row, &se); err != nil {
			return stats, fmt.Errorf("decodificando fila %d: %w", row.R, err)
		}
		if row.R == 1 {
			continue // Encabezados
		}
		stats.FilasLeidas++

		var mat, desc, opText, workCtr, yieldStr, rev, ccld, act3Str, act2Str, kgStr string
		for _, c := range row.Cells {
			col := colLetters(c.Ref)
			switch col {
			case "C":
				mat = resolveCellVal(c, ss)
			case "D":
				desc = resolveCellVal(c, ss)
			case "F":
				opText = resolveCellVal(c, ss)
			case "G":
				workCtr = resolveCellVal(c, ss)
			case "S":
				yieldStr = resolveCellVal(c, ss)
			case "Z":
				rev = resolveCellVal(c, ss)
			case "AA":
				ccld = resolveCellVal(c, ss)
			case "AC":
				act3Str = resolveCellVal(c, ss)
			case "AE":
				act2Str = resolveCellVal(c, ss)
			case "AG":
				kgStr = resolveCellVal(c, ss)
			}
		}

		// Filtrar cancelaciones, reversiones o registros sin producción/tiempo ganado
		if rev != "" || (ccld != "" && ccld != "0") {
			stats.Omitidas++
			continue
		}
		mat = strings.TrimSpace(mat)
		workCtr = strings.TrimSpace(workCtr)
		if mat == "" || workCtr == "" {
			stats.Omitidas++
			continue
		}

		yield, errY := parseSAPFloat(yieldStr)
		actMin, errA := parseSAPFloat(act3Str)
		if errA != nil || actMin <= 0 {
			actMin, errA = parseSAPFloat(act2Str)
		}
		if errY != nil || yield <= 0 || errA != nil || actMin <= 0 {
			stats.Omitidas++
			continue
		}

		proceso, okProc := clasificarProcesoSAP(opText, workCtr)
		if !okProc {
			stats.Omitidas++
			continue
		}

		kg, _ := parseSAPFloat(kgStr)
		minPorPz := actMin / yield
		if minPorPz <= 0 || math.IsNaN(minPorPz) || math.IsInf(minPorPz, 0) {
			stats.Omitidas++
			continue
		}
		pzHora := 60.0 / minPorPz
		kgPorPz := 0.0
		if kg > 0 {
			kgPorPz = kg / yield
		}
		cavs := int(math.Round(yield))
		if cavs < 1 {
			cavs = 1
		}
		brandsHora := pzHora / float64(cavs)

		stats.FilasValidas++
		wcSet[workCtr] = struct{}{}

		codigo := mat + " · " + workCtr
		if _, exists := estandares[codigo]; !exists {
			estandares[codigo] = models.NumeroParte{
				Codigo:         codigo,
				Material:       mat,
				Descripcion:    normalizeSpaces(desc),
				WorkCtr:        workCtr,
				Proceso:        proceso,
				PzHoraEstandar: math.Round(pzHora*100) / 100,
				MinPorPz:       math.Round(minPorPz*10000) / 10000,
				KgPorPz:        math.Round(kgPorPz*10000) / 10000,
				Cavidades:      cavs,
				BrandsHora:     math.Round(brandsHora*100) / 100,
			}
		}
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return stats, fmt.Errorf("iniciando transacción estándares: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	repo := repository.New(conn)
	for _, np := range estandares {
		if err := repo.UpsertNumeroParte(ctx, tx, np); err != nil {
			return stats, fmt.Errorf("insertando estándar %s: %w", np.Codigo, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return stats, fmt.Errorf("confirmando transacción estándares: %w", err)
	}

	stats.EstandaresUnicos = len(estandares)
	stats.WorkCenters = len(wcSet)
	return stats, nil
}

func resolveSheetEntry(entries map[string]*zip.File, sheetName string) (string, error) {
	wbFile := entries["xl/workbook.xml"]
	relsFile := entries["xl/_rels/workbook.xml.rels"]
	if wbFile == nil || relsFile == nil {
		return "", fmt.Errorf("estructura xlsx inválida: falta workbook.xml o rels")
	}

	wbRC, err := wbFile.Open()
	if err != nil {
		return "", err
	}
	defer wbRC.Close()
	var wb xmlWorkbook
	if err := xml.NewDecoder(wbRC).Decode(&wb); err != nil {
		return "", err
	}

	relsRC, err := relsFile.Open()
	if err != nil {
		return "", err
	}
	defer relsRC.Close()
	var rels xmlRels
	if err := xml.NewDecoder(relsRC).Decode(&rels); err != nil {
		return "", err
	}

	relMap := make(map[string]string, len(rels.Rels))
	for _, r := range rels.Rels {
		relMap[r.ID] = r.Target
	}

	for _, s := range wb.Sheets {
		if strings.EqualFold(strings.TrimSpace(s.Name), sheetName) {
			target := strings.TrimPrefix(relMap[s.RID], "/")
			if !strings.HasPrefix(target, "xl/") {
				target = "xl/" + target
			}
			return target, nil
		}
	}
	return "", fmt.Errorf("hoja %q no encontrada en el libro", sheetName)
}

func loadSharedStrings(f *zip.File) ([]string, error) {
	if f == nil {
		return nil, nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	type xmlSI struct {
		T string `xml:"t"`
		R []struct {
			T string `xml:"t"`
		} `xml:"r"`
	}

	out := make([]string, 0, 16384)
	dec := xml.NewDecoder(rc)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "si" {
			continue
		}
		var si xmlSI
		if err := dec.DecodeElement(&si, &se); err != nil {
			return nil, err
		}
		if len(si.R) > 0 {
			var b strings.Builder
			for _, r := range si.R {
				b.WriteString(r.T)
			}
			out = append(out, b.String())
		} else {
			out = append(out, si.T)
		}
	}
	return out, nil
}

func resolveCellVal(c xmlCell, ss []string) string {
	switch c.T {
	case "s":
		idx, err := strconv.Atoi(strings.TrimSpace(c.V))
		if err == nil && idx >= 0 && idx < len(ss) {
			return strings.TrimSpace(ss[idx])
		}
		return ""
	case "inlineStr":
		return strings.TrimSpace(c.IS.T)
	default:
		return strings.TrimSpace(c.V)
	}
}

func colLetters(ref string) string {
	for i := 0; i < len(ref); i++ {
		if ref[i] >= '0' && ref[i] <= '9' {
			return ref[:i]
		}
	}
	return ref
}

func parseSAPFloat(s string) (float64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	if s == "" {
		return 0, fmt.Errorf("vacío")
	}
	return strconv.ParseFloat(s, 64)
}

func clasificarProcesoSAP(opText, workCtr string) (string, bool) {
	op := strings.ToLower(strings.TrimSpace(opText))
	wc := strings.ToUpper(strings.TrimSpace(workCtr))
	switch {
	case strings.Contains(op, "vulc"),
		strings.HasPrefix(wc, "AK"),
		strings.HasPrefix(wc, "EA"),
		strings.HasPrefix(wc, "VU"),
		strings.HasPrefix(wc, "AU"):
		return "Vulcanized", true
	case strings.Contains(op, "conf"),
		strings.HasPrefix(wc, "UK"),
		strings.HasPrefix(wc, "CK"),
		strings.HasPrefix(wc, "CB"),
		strings.HasPrefix(wc, "SC"):
		return "Confection", true
	default:
		return "", false
	}
}
