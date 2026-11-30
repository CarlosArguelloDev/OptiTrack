package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math"
	"time"

	"optitrack/internal/database"
	"optitrack/internal/kpi"
	"optitrack/internal/models"
	"optitrack/internal/repository"
)

func main() {
	dbPath := flag.String("db", "./optitrack.db", "Ruta a la base de datos SQLite")
	endDateStr := flag.String("end", "2026-11-27", "Fecha final (YYYY-MM-DD)")
	days := flag.Int("days", 5, "Número de días hacia atrás incluyendo la fecha final")
	flag.Parse()

	endDate, err := time.Parse("2006-01-02", *endDateStr)
	if err != nil {
		log.Fatalf("fecha inválida: %v", err)
	}

	conn, err := database.Open(*dbPath)
	if err != nil {
		log.Fatalf("abriendo BD: %v", err)
	}
	defer conn.Close()

	if err := database.Migrate(conn); err != nil {
		log.Fatalf("migrando BD: %v", err)
	}

	ctx := context.Background()
	repo := repository.New(conn)

	ops, err := repo.ListOperadores(ctx)
	if err != nil || len(ops) < 12 {
		log.Fatalf("se requieren operadores sembrados previamente (err=%v, count=%d)", err, len(ops))
	}
	maqs, err := repo.ListMaquinas(ctx)
	if err != nil || len(maqs) < 8 {
		log.Fatalf("se requieren máquinas sembradas previamente (err=%v, count=%d)", err, len(maqs))
	}
	partes, err := repo.ListNumerosParte(ctx)
	if err != nil || len(partes) < 8 {
		log.Fatalf("se requieren números de parte sembrados previamente (err=%v, count=%d)", err, len(partes))
	}

	// Marcar 4 operadores como aprendices con la escala discreta 40, 60, 80, 100
	aprendices := []struct {
		idx int
		exp int
	}{
		{2, 40},
		{5, 60},
		{9, 80},
		{13, 80},
	}
	for _, a := range aprendices {
		if a.idx < len(ops) {
			op := ops[a.idx]
			op.PorcentajeExpertise = a.exp
			if err := repo.UpdateOperador(ctx, op); err != nil {
				log.Fatalf("actualizando expertise de %s: %v", op.Nombre, err)
			}
			ops[a.idx].PorcentajeExpertise = a.exp
		}
	}

	var maqConf, maqVulk []models.Maquina
	for _, m := range maqs {
		if m.Proceso == "Confection" {
			maqConf = append(maqConf, m)
		} else {
			maqVulk = append(maqVulk, m)
		}
	}
	var partConf, partVulk []models.NumeroParte
	for _, p := range partes {
		if p.Proceso == "Confection" {
			partConf = append(partConf, p)
		} else {
			partVulk = append(partVulk, p)
		}
	}

	supervisores := []string{"Gemma y Miguel", "Isaac y Eduardo", "Michelle/Emmanuel"}

	type lineaCfg struct {
		maq   models.Maquina
		part  models.NumeroParte
		op    models.Operador
		sup   string
		ratio float64 // Factor base de rendimiento para variedad de semáforo
	}

	buildLineas := func(turnoIdx int, countConf, countVulk int) []lineaCfg {
		var out []lineaCfg
		ratios := []float64{0.97, 0.91, 0.78, 0.62, 0.94, 0.86, 0.74, 1.03}
		for i := 0; i < countConf && i < len(maqConf); i++ {
			opIdx := (turnoIdx*9 + i) % len(ops)
			out = append(out, lineaCfg{
				maq:   maqConf[i],
				part:  partConf[(i+turnoIdx)%len(partConf)],
				op:    ops[opIdx],
				sup:   supervisores[(i+turnoIdx)%len(supervisores)],
				ratio: ratios[i%len(ratios)],
			})
		}
		for i := 0; i < countVulk && i < len(maqVulk); i++ {
			opIdx := (turnoIdx*9 + countConf + i) % len(ops)
			out = append(out, lineaCfg{
				maq:   maqVulk[i],
				part:  partVulk[(i+turnoIdx)%len(partVulk)],
				op:    ops[opIdx],
				sup:   supervisores[(countConf+i+turnoIdx)%len(supervisores)],
				ratio: ratios[(countConf+i)%len(ratios)],
			})
		}
		return out
	}

	parosMuestra := []struct {
		cat string
		min int
		com string
	}{
		{"Falta de materiales", 15, "Espera de banda confeccionada"},
		{"Cambio de materiales, temperaturas, etc", 12, "Ajuste de temperatura en prensa"},
		{"Arranque y limpieza", 10, "Limpieza inicial de molde"},
		{"Mantenimiento", 20, "Revisión de sensor de presión"},
		{"Ajuste de maquina (Ajustador Mantto)", 18, "Calibración de traslape"},
	}

	totalAsig, totalProd, totalParos := 0, 0, 0

	for d := *days - 1; d >= 0; d-- {
		fecha := endDate.AddDate(0, 0, -d).Format("2006-01-02")
		isToday := d == 0

		turnos := []struct {
			nombre    string
			idx       int
			conf, vlk int
			maxBloque int
		}{
			{"1er", 0, 5, 3, 8},
			{"2do", 1, 4, 2, 8},
		}
		if isToday {
			turnos[0].maxBloque = 6 // Hoy 1er turno: bloques 7 y 8 aún sin captura
			turnos = append(turnos, struct {
				nombre    string
				idx       int
				conf, vlk int
				maxBloque int
			}{"3er", 2, 2, 2, 5})
		}

		for _, t := range turnos {
			bloques := kpi.BloquesTurno(t.nombre, "60m")
			lineas := buildLineas(t.idx, t.conf, t.vlk)

			for li, l := range lineas {
				asist := ""
				tipoFalta := ""
				if !isToday {
					asist = "presente"
					if li == 3 {
						asist = "falta"
						tipoFalta = "Incapacidad"
					}
				} else if li < 3 {
					asist = "presente"
				}
				asigID, err := repo.CreateAsignacion(ctx, models.AsignacionTurno{
					Fecha:         fecha,
					Turno:         t.nombre,
					Supervisor:    l.sup,
					Asistencia:    asist,
					TipoFalta:     tipoFalta,
					OperadorID:    l.op.ID,
					MaquinaID:     l.maq.ID,
					NumeroParteID: l.part.ID,
				})
				if err != nil {
					log.Fatalf("creando asignacion (%s %s %s): %v", fecha, t.nombre, l.maq.Nombre, err)
				}
				totalAsig++

				paroMap, err := repo.GetParosPorAsignaciones(ctx, []int64{asigID})
				if err != nil {
					log.Fatalf("leyendo paros: %v", err)
				}

				metaEfectiva := kpi.MetaAjustadaPorExpertise(l.part.PzHoraEstandar, l.op.PorcentajeExpertise)

				for bi, b := range bloques {
					if bi >= t.maxBloque {
						break
					}
					// Curva realista: bloques centrales (2..4) tienen pico de producción
					curva := 1.0
					switch bi {
					case 0:
						curva = 0.88
					case 2, 3:
						curva = 1.08
					case 7:
						curva = 0.90
					}

					var minJust int
					// Insertar paro realista en bloques específicos (si no existía ya)
					if (li+bi+d)%5 == 2 {
						pm := parosMuestra[(li+bi)%len(parosMuestra)]
						if len(paroMap[asigID][b]) == 0 {
							err := repo.InsertRegistroParo(ctx, models.RegistroParo{
								AsignacionID:  asigID,
								BloqueHorario: b,
								CategoriaParo: pm.cat,
								EsJustificado: kpi.EsParoJustificado(pm.cat),
								Minutos:       pm.min,
								Comentarios:   pm.com,
							})
							if err != nil {
								log.Fatalf("insertando paro: %v", err)
							}
							totalParos++
						}
						if kpi.EsParoJustificado(pm.cat) {
							minJust = pm.min
						}
					}

					horasDisp := 1.0 - float64(minJust)/60.0
					pzOK := int(math.Round(metaEfectiva * horasDisp * l.ratio * curva))
					if pzOK < 0 {
						pzOK = 0
					}
					scrap := 0
					if (li+bi+d)%4 == 1 {
						scrap = 1 + ((li + d) % 3)
					}

					err := repo.UpsertRegistroProduccion(ctx, models.RegistroProduccion{
						AsignacionID:  asigID,
						BloqueHorario: b,
						PzOK:          pzOK,
						PzScrap:       scrap,
					})
					if err != nil {
						log.Fatalf("upsert produccion: %v", err)
					}
					totalProd++
				}
			}
		}
	}

	fmt.Printf("Datos semanales generados (%s a %s): %d asignaciones, %d bloques de producción, %d paros.\n",
		endDate.AddDate(0, 0, -(*days-1)).Format("2006-01-02"), endDate.Format("2006-01-02"),
		totalAsig, totalProd, totalParos)
}
