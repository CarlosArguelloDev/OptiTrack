package kpi

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"optitrack/internal/models"
)

// CategoriasParo contiene las categorías oficiales de paro técnico.
var CategoriasParo = []models.CategoriaParoOption{
	{Nombre: "Falta de materiales/cargas", EsJustificado: true},
	{Nombre: "Planeacion (Falta de brands)", EsJustificado: true},
	{Nombre: "Ausentismo", EsJustificado: true},
	{Nombre: "PE Procesos (pruebas)", EsJustificado: true},
	{Nombre: "Calidad", EsJustificado: true},
	{Nombre: "Capacitacion", EsJustificado: true},
	{Nombre: "Cambio de materiales, temperaturas, etc", EsJustificado: true},
	{Nombre: "Revulcanizado", EsJustificado: true},
	{Nombre: "Junta/ Feed back", EsJustificado: true},
	{Nombre: "Mantenimiento preventivo", EsJustificado: false},
	{Nombre: "Mantenimiento correctivo", EsJustificado: false},
	{Nombre: "Ajustes de Maquina", EsJustificado: false},
	{Nombre: "Cambio de tambor", EsJustificado: true},
	{Nombre: "Cambio de perfil", EsJustificado: true},
}

// TiposFalta define los motivos válidos cuando un operador tiene falta en el pase de lista.
var TiposFalta = []string{
	"0100 - Paro técnico",
	"0101 - Permiso Sin Goce",
	"0102 - Comisión de Trabajo",
	"0103 - Cambio de Turno",
	"0110 - Permiso Con Goce",
	"0111 - Omisión de Checada",
	"0112 - Día Económico",
	"0114 - Birthday Leave",
	"0115 - Permiso sindicato",
	"0116 - Incapacidad interna",
	"0121 - Tiempo Por Tiempo",
	"0200 - Vacaciones",
	"0201 - Permiso Paternidad",
	"0300 - Ausentismo Injustificado",
	"0310 - Permiso Horas",
	"0402 - Suspensión",
	"0500 - Enfermedad General",
	"501 - Riesgo de trabajo",
	"502 - Maternidad",
}

// SeniorityGroupsCatalogo lista los niveles de antigüedad de 'Confirmaciones KG'.
var SeniorityGroupsCatalogo = []string{
	"3- MONTHS",
	"4 - 6 MONTHS",
	"6+ MONTHS",
	"1+ YEAR",
}

// SupervisoresCatalogo lista los supervisores base identificados en 'RATE CV'.
var SupervisoresCatalogo = []string{
	"Armando",
	"Jacobo",
	"Manuel",
	"Móises",
	"Omar",
	"Ricardo",
	"Serna",
	"Gemma y Miguel",
	"Isaac y Eduardo",
	"Michelle/Emmanuel",
}

// EsParoJustificado indica si una categoría de paro descuenta tiempo de la meta neta.
func EsParoJustificado(categoria string) bool {
	norm := strings.TrimSpace(strings.ToLower(categoria))
	for _, cat := range CategoriasParo {
		if strings.ToLower(cat.Nombre) == norm {
			return cat.EsJustificado
		}
	}
	// Por defecto, mantenimiento/ajuste no son justificados si vienen con variante de texto.
	if strings.Contains(norm, "mantenimiento") || strings.Contains(norm, "ajustador") {
		return false
	}
	return true
}

// MetaAjustadaPorExpertise escala la meta estándar según el porcentaje de expertise (1..100%).
func MetaAjustadaPorExpertise(pzHoraEstandar float64, porcentajeExpertise int) float64 {
	if pzHoraEstandar <= 0 {
		return 0
	}
	if porcentajeExpertise < 1 || porcentajeExpertise > 100 {
		porcentajeExpertise = 100
	}
	return pzHoraEstandar * (float64(porcentajeExpertise) / 100.0)
}

// CalcularBrands calcula Brands = Piezas OK / Cavidades, evitando división por cero.
func CalcularBrands(pzOK int, cavidades int) float64 {
	if pzOK <= 0 || cavidades <= 0 {
		return 0
	}
	return float64(pzOK) / float64(cavidades)
}

// CalcularProductividadNeta calcula:
// Piezas OK / (Pz_hora_estandar * (horas_del_bloque - horas_paro_justificado)).
// Devuelve 0 de forma segura cuando la meta neta es <= 0 (evita #REF! / #DIV/0! / NaN).
func CalcularProductividadNeta(pzOK int, pzHoraEstandar float64, horasBloque float64, minutosParoJustificado int) float64 {
	if pzOK <= 0 || pzHoraEstandar <= 0 || horasBloque <= 0 {
		return 0
	}
	horasParo := float64(minutosParoJustificado) / 60.0
	if horasParo < 0 {
		horasParo = 0
	}
	horasNetas := horasBloque - horasParo
	if horasNetas <= 0 {
		return 0
	}
	metaNeta := pzHoraEstandar * horasNetas
	if metaNeta <= 0 {
		return 0
	}
	val := float64(pzOK) / metaNeta
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0
	}
	return val
}

// CalcularOEE calcula Disponibilidad * Rendimiento * Calidad de forma segura.
func CalcularOEE(pzOK, pzScrap int, pzHoraEstandar, horasBloque float64, minutosParoTotal, minutosParoJustificado int) float64 {
	if horasBloque <= 0 || pzOK <= 0 {
		return 0
	}
	horasParoTot := float64(minutosParoTotal) / 60.0
	if horasParoTot < 0 {
		horasParoTot = 0
	}
	disponibilidad := (horasBloque - horasParoTot) / horasBloque
	if disponibilidad < 0 {
		disponibilidad = 0
	}
	if disponibilidad > 1 {
		disponibilidad = 1
	}

	rendimiento := CalcularProductividadNeta(pzOK, pzHoraEstandar, horasBloque, minutosParoJustificado)
	if rendimiento <= 0 {
		return 0
	}
	if rendimiento > 1.5 {
		rendimiento = 1.5
	}

	totalPiezas := pzOK + pzScrap
	if totalPiezas <= 0 {
		return 0
	}
	calidad := float64(pzOK) / float64(totalPiezas)

	oee := disponibilidad * rendimiento * calidad
	if math.IsNaN(oee) || math.IsInf(oee, 0) {
		return 0
	}
	return oee
}

// Semaforo clasifica el cumplimiento en verde (>=85%), amarillo (>=70%), rojo (<70%) o sin_datos.
func Semaforo(productividad float64, tieneDatos bool) string {
	if !tieneDatos {
		return "sin_datos"
	}
	switch {
	case productividad >= 0.85:
		return "verde"
	case productividad >= 0.70:
		return "amarillo"
	default:
		return "rojo"
	}
}

// DuracionBloqueHoras parsea un bloque "HH:MM-HH:MM" y devuelve su duración en horas.
// Soporta cruce de medianoche (ej. "23:30-00:00" -> 0.5).
func DuracionBloqueHoras(bloque string) (float64, error) {
	parts := strings.Split(strings.TrimSpace(bloque), "-")
	if len(parts) != 2 {
		return 0, fmt.Errorf("formato de bloque inválido: %q", bloque)
	}
	startMin, err := parseHHMM(parts[0])
	if err != nil {
		return 0, err
	}
	endMin, err := parseHHMM(parts[1])
	if err != nil {
		return 0, err
	}
	diff := endMin - startMin
	if diff <= 0 {
		diff += 24 * 60
	}
	return float64(diff) / 60.0, nil
}

func parseHHMM(s string) (int, error) {
	hm := strings.Split(strings.TrimSpace(s), ":")
	if len(hm) != 2 {
		return 0, fmt.Errorf("hora inválida: %q", s)
	}
	h, err := strconv.Atoi(hm[0])
	if err != nil || h < 0 || h > 23 {
		return 0, fmt.Errorf("hora fuera de rango: %q", s)
	}
	m, err := strconv.Atoi(hm[1])
	if err != nil || m < 0 || m > 59 {
		return 0, fmt.Errorf("minuto fuera de rango: %q", s)
	}
	return h*60 + m, nil
}

// DuracionTurnoMinutos devuelve la duración estándar en minutos del turno:
// 1er (06-15) = 540, 2do (15-00) = 540, 3er (00-06) = 360.
func DuracionTurnoMinutos(turno string) int {
	if turno == "3er" {
		return 6 * 60
	}
	return 9 * 60
}

// BloquesTurno genera los bloques horarios para 1er (06-15, 9h), 2do (15-00, 9h) o 3er (00-06, 6h).
func BloquesTurno(turno string, granularidad string) []string {
	var startHour int
	switch turno {
	case "2do":
		startHour = 15
	case "3er":
		startHour = 0
	default:
		startHour = 6
	}

	stepMin := 60
	if granularidad == "30m" {
		stepMin = 30
	}

	totalMin := DuracionTurnoMinutos(turno)
	bloques := make([]string, 0, totalMin/stepMin)
	startTotal := startHour * 60

	for offset := 0; offset < totalMin; offset += stepMin {
		m1 := (startTotal + offset) % (24 * 60)
		m2 := (startTotal + offset + stepMin) % (24 * 60)
		bloques = append(bloques, fmt.Sprintf("%02d:%02d-%02d:%02d", m1/60, m1%60, m2/60, m2%60))
	}
	return bloques
}

// MinutosDesdeInicioTurno calcula los minutos transcurridos desde el inicio del turno
// (1er=06:00, 2do=15:00, 3er=00:00) hasta horaLocal ("HH:MM" o "HH:MM:SS"), acotados a [1, duracionTurno].
func MinutosDesdeInicioTurno(turno, horaLocal string) float64 {
	parts := strings.Split(strings.TrimSpace(horaLocal), ":")
	if len(parts) < 2 {
		return 0
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0
	}
	var s int
	if len(parts) >= 3 {
		if sec, err := strconv.Atoi(parts[2]); err == nil && sec >= 0 && sec <= 59 {
			s = sec
		}
	}

	var startHour int
	switch turno {
	case "2do":
		startHour = 15
	case "3er":
		startHour = 0
	default:
		startHour = 6
	}
	curMin := float64(h*60+m) + float64(s)/60.0
	startMin := float64(startHour * 60)
	diff := curMin - startMin
	if diff < 0 {
		diff += 24 * 60
	}
	if diff < 1 {
		diff = 1
	}
	maxMin := float64(DuracionTurnoMinutos(turno))
	if diff > maxMin {
		diff = maxMin
	}
	return diff
}

// CalcularEficienciaConfirmaciones calcula Eficiencia = minGanados / ((minTranscurridos - minParoJust) * (expertise/100)).
func CalcularEficienciaConfirmaciones(minGanados, minTranscurridos, minParoJust float64, expertise int) float64 {
	if minGanados <= 0 || minTranscurridos <= 0 {
		return 0
	}
	if minParoJust < 0 {
		minParoJust = 0
	}
	neto := minTranscurridos - minParoJust
	if neto <= 0 {
		return 0
	}
	if expertise < 1 || expertise > 100 {
		expertise = 100
	}
	meta := neto * (float64(expertise) / 100.0)
	if meta <= 0 {
		return 0
	}
	return minGanados / meta
}

// CalcularOEEConfirmaciones calcula OEE = Disponibilidad * Eficiencia * Calidad
// usando el tiempo real hasta la última confirmación, paros totales/justificados y piezas OK/Scrap.
func CalcularOEEConfirmaciones(pzOK, pzScrap int, minGanados, minTranscurridos, minParoTotal, minParoJust float64, expertise int) float64 {
	if pzOK <= 0 || minGanados <= 0 || minTranscurridos <= 0 {
		return 0
	}
	neto := minTranscurridos - minParoJust
	if neto <= 0 {
		return 0
	}
	disp := (minTranscurridos - minParoTotal) / neto
	if disp < 0 {
		disp = 0
	} else if disp > 1 {
		disp = 1
	}
	ef := CalcularEficienciaConfirmaciones(minGanados, minTranscurridos, minParoJust, expertise)
	totalPz := pzOK + pzScrap
	if totalPz <= 0 {
		return 0
	}
	calidad := float64(pzOK) / float64(totalPz)
	return disp * ef * calidad
}
