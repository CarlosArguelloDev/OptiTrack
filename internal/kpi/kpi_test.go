package kpi

import (
	"math"
	"testing"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestMetaAjustadaPorExpertise(t *testing.T) {
	if got := MetaAjustadaPorExpertise(36, 100); !almostEqual(got, 36, 1e-6) {
		t.Fatalf("100%% expertise = %v, esperado 36", got)
	}
	if got := MetaAjustadaPorExpertise(36, 50); !almostEqual(got, 18, 1e-6) {
		t.Fatalf("50%% expertise = %v, esperado 18", got)
	}
	if got := MetaAjustadaPorExpertise(100, 1); !almostEqual(got, 1, 1e-6) {
		t.Fatalf("1%% expertise = %v, esperado 1", got)
	}
	if got := MetaAjustadaPorExpertise(36, 0); !almostEqual(got, 36, 1e-6) {
		t.Fatalf("0%% fuera de rango = %v, esperado fallback 36", got)
	}
	if got := MetaAjustadaPorExpertise(36, 150); !almostEqual(got, 36, 1e-6) {
		t.Fatalf("150%% fuera de rango = %v, esperado fallback 36", got)
	}
}

func TestCalcularBrands(t *testing.T) {
	// Caso real de Confe y Vulk R3: 101 pzOK / 23 cavidades = 4.391304...
	got := CalcularBrands(101, 23)
	if !almostEqual(got, 4.391304, 1e-5) {
		t.Fatalf("CalcularBrands(101, 23) = %v, esperado ~4.391304", got)
	}
	if CalcularBrands(100, 0) != 0 {
		t.Fatal("esperado 0 cuando cavidades es 0")
	}
	if CalcularBrands(0, 16) != 0 {
		t.Fatal("esperado 0 cuando pzOK es 0")
	}
}

func TestCalcularProductividadNeta(t *testing.T) {
	// Caso sin paro: 18 pz en bloque 0.5h con estándar 36 pz/h => 100% (1.0)
	got := CalcularProductividadNeta(18, 36, 0.5, 0)
	if !almostEqual(got, 1.0, 1e-6) {
		t.Fatalf("productividad = %v, esperado 1.0", got)
	}

	// Caso con paro justificado: 15 min paro en bloque 1.0h => horasNetas = 0.75h => meta = 27 => 27/27 = 1.0
	got = CalcularProductividadNeta(27, 36, 1.0, 15)
	if !almostEqual(got, 1.0, 1e-6) {
		t.Fatalf("productividad con paro = %v, esperado 1.0", got)
	}

	// Caso paro >= bloque: evita división por cero (#REF!)
	got = CalcularProductividadNeta(10, 36, 0.5, 30)
	if got != 0 || math.IsNaN(got) || math.IsInf(got, 0) {
		t.Fatalf("esperado 0 seguro cuando paro >= bloque, obtenido %v", got)
	}

	// Caso estándar 0: evita división por cero
	got = CalcularProductividadNeta(10, 0, 1.0, 0)
	if got != 0 {
		t.Fatalf("esperado 0 cuando estándar es 0, obtenido %v", got)
	}
}

func TestCalcularOEE(t *testing.T) {
	// 1h bloque, 0 paro, 36 pzOK / 0 scrap, estándar 36 => OEE = 1.0
	got := CalcularOEE(36, 0, 36, 1.0, 0, 0)
	if !almostEqual(got, 1.0, 1e-6) {
		t.Fatalf("OEE = %v, esperado 1.0", got)
	}

	// Sin producción => OEE = 0 (sin NaN)
	got = CalcularOEE(0, 0, 36, 1.0, 0, 0)
	if got != 0 || math.IsNaN(got) {
		t.Fatalf("OEE sin piezas = %v, esperado 0", got)
	}
}

func TestDuracionBloqueHorasYBloquesTurno(t *testing.T) {
	d, err := DuracionBloqueHoras("23:30-00:00")
	if err != nil || !almostEqual(d, 0.5, 1e-6) {
		t.Fatalf("DuracionBloqueHoras(23:30-00:00) = %v, err=%v", d, err)
	}

	b1 := BloquesTurno("1er", "60m")
	if len(b1) != 9 || b1[0] != "06:00-07:00" || b1[8] != "14:00-15:00" {
		t.Fatalf("bloques 1er 60m inesperados: %v", b1)
	}

	b3 := BloquesTurno("3er", "30m")
	if len(b3) != 12 || b3[0] != "00:00-00:30" || b3[11] != "05:30-06:00" {
		t.Fatalf("bloques 3er 30m inesperados: %v", b3)
	}
}

func TestSemaforo(t *testing.T) {
	if Semaforo(0.90, false) != "sin_datos" {
		t.Fatal("esperado sin_datos")
	}
	if Semaforo(0.85, true) != "verde" {
		t.Fatal("esperado verde en 0.85")
	}
	if Semaforo(0.75, true) != "amarillo" {
		t.Fatal("esperado amarillo en 0.75")
	}
	if Semaforo(0.50, true) != "rojo" {
		t.Fatal("esperado rojo en 0.50")
	}
}

func TestConfirmacionesKPIs(t *testing.T) {
	if got := MinutosDesdeInicioTurno("1er", "09:30:00"); !almostEqual(got, 210, 1e-6) {
		t.Fatalf("MinutosDesdeInicioTurno 1er 09:30 = %v, esperado 210", got)
	}
	if got := MinutosDesdeInicioTurno("3er", "02:30:00"); !almostEqual(got, 150, 1e-6) {
		t.Fatalf("MinutosDesdeInicioTurno 3er 02:30 = %v, esperado 150", got)
	}

	// 180 min reales, 20 min paro justificado -> neto 160 min; 144 min ganados -> 90%
	ef := CalcularEficienciaConfirmaciones(144, 180, 20, 100)
	if !almostEqual(ef, 0.90, 1e-6) {
		t.Fatalf("CalcularEficienciaConfirmaciones = %v, esperado 0.90", ef)
	}

	// Disponibilidad: (180 - 30) / (180 - 20) = 150/160 = 0.9375; Ef: 0.90; Calidad: 98/100 = 0.98
	oee := CalcularOEEConfirmaciones(98, 2, 144, 180, 30, 20, 100)
	expected := (150.0 / 160.0) * 0.90 * 0.98
	if !almostEqual(oee, expected, 1e-6) {
		t.Fatalf("CalcularOEEConfirmaciones = %v, esperado %v", oee, expected)
	}
}
