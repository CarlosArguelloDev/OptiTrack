# Contexto Técnico y Fórmulas de OPTA (*Optibelt Productivity & Tracking Application*)

> **Uso de este documento:** Referencia completa de arquitectura, reglas de negocio, fórmulas matemáticas, flujo de datos y paleta visual de **OPTA**, lista para alimentar guiones, animaciones (Manim, Motion Graphics, Remotion, Lottie, After Effects) o presentaciones técnicas sin exponer datos confidenciales de planta.

---

## 1. Identidad Visual y Paleta de Colores (Design System)

- **Nombre oficial:** **OPTA** — *Optibelt Productivity & Tracking Application*
- **Stack Frontend:** HTML5 + Tailwind CSS + HTMX (actualización parcial sin recargas completas) + SVG gauges y gráficas.
- **Paleta oficial:**
  - **Azul Optibelt (Primario / Marca):** `#005596` (tint `#EBF3FA`)
  - **Rojo Optibelt (Alertas / Paro / Scrap):** `#E31E24` (tint `#FEF2F2`)
  - **Carbón Oscuro (Títulos / Texto):** `#0F172A`
  - **Gris Pizarra (Subtítulos / Ejes):** `#475569` / `#64748B`
  - **Fondo Canvas / Tarjetas:** `#F8FAFC` / `#FFFFFF` con borde `#E2E8F0`
  - **Procesos 50/50:**
    - **Confection:** Índigo `#4F46E5`
    - **Vulcanized:** Naranja `#F97316`
  - **Semáforo KPI:**
    - **Óptimo (Verde `>= 85%`):** `#059669` (Emerald)
    - **Alerta (Amarillo `70% – 84.9%`):** `#D97706` (Amber)
    - **Crítico (Rojo `< 70%`):** `#E31E24` (Rose/Red)
    - **Sin datos:** `#94A3B8` (Slate)

---

## 2. Arquitectura General y Flujo de Datos Automatizado

```text
[SAP Plant] ──(Job_3260_COMPLETO.htm)──▶ [Power Automate] ──(Push horario)──▶ [GitHub Privado (itamdata)]
                                                                                         │
                                                                 systemd timer (*:10:00) │
                                                                                         ▼
[Celulares / PCs Planta] ◀──(HTTP LAN :8081)── [Servidor Go + SQLite WAL] ◀── [sync_itamdata.py]
   (Operador QR, Mantto, Líder, Jefe, Admin)        (Raspberry Pi ARM64)       (+60 min tolerancia)
```

### Componentes clave
1. **Extracción SAP → GitHub:** Power Automate sube periódicamente el reporte `Job_3260_COMPLETO.htm` al repositorio privado `itamdata`.
2. **Sincronización Horaria (`scripts/sync_itamdata.py` + `opta-sap-sync.timer`):**
   - Corre automáticamente **cada hora al minuto `:10`** (`OnCalendar=*:10:00`) en la Raspberry Pi.
   - Autentica con GitHub PAT guardado fuera del código (`chmod 600` en `/home/optiuser/.config/opta/itamdata.token`).
   - Filtra únicamente las confirmaciones de **Confection** (`confecc` o Work Ctr `UK*`, `CK*`, `SCK*`) y **Vulcanized** (`vulcan` o Work Ctr `UV*`, `VK*`, `SVK*`) de la hora anterior.
   - Usa la columna **`Activity to Conf.` #1 en `MIN`** (con respaldo en la #2 si viene en `0`), **Yield** (`pz_ok`) y **KG** (convirtiendo `G -> KG` dividiendo entre `1000`).
   - **Tolerancia de 60 minutos al cierre de turno:**
     - `15:00–15:59`: si el operador **no** pasó lista en `2do` turno pero **sí** en `1er` turno, la confirmación se acredita al último bloque del `1er` turno (`14:00-15:00`).
     - `00:00–00:59`: si **no** está en `3er` turno pero **sí** en `2do` del día anterior, se acredita a `23:00-00:00` del `2do` turno.
     - `06:00–06:59`: si **no** está en `1er` turno pero **sí** en `3er`, se acredita a `05:00-06:00` del `3er` turno.
3. **Servidor Web (`Go` + `SQLite WAL` + `HTMX`):**
   - Binario nativo ARM64 corriendo como servicio `systemd` en red local (`:8081`).
   - Sin licenciamiento por usuario y con migraciones automáticas de esquema.

---

## 3. Turnos Oficiales y Bloques Horarios

| Turno | Horario | Duración | Minutos estándar | Bloques de 1 hora |
| :--- | :--- | :---: | :---: | :--- |
| **1er Turno** | `06:00 – 15:00` | 9 horas | `540 min` | `06:00-07:00` … `14:00-15:00` (9 bloques) |
| **2do Turno** | `15:00 – 00:00` | 9 horas | `540 min` | `15:00-16:00` … `23:00-00:00` (9 bloques) |
| **3er Turno** | `00:00 – 06:00` | 6 horas | `360 min` | `00:00-01:00` … `05:00-06:00` (6 bloques) |

---

## 4. Fórmulas Matemáticas Exactas (`internal/kpi/kpi.go` y `dashboard.go`)

### 4.1 Cruce Pase de Lista ↔ Confirmaciones SAP
- El sistema cruza `confirmaciones_sap` con `asignaciones_turno` por **`(fecha, turno, operador_numero, proceso)`** solo para operadores marcados como **`presente`**.
- **Multi-máquina (`N` máquinas asignadas al mismo operador en el mismo proceso):**
  - Las piezas OK, scrap, brands y minutos estándar ganados del operador se dividen entre **`N`**:
    $$\text{MinGanados}_{\text{máq}} = \frac{\sum \text{minutos\_estandar}}{N}, \qquad \text{PzOK}_{\text{máq}} = \frac{\sum \text{pz\_ok}}{N}, \qquad \text{Brands}_{\text{máq}} = \frac{\sum \text{brands}}{N}$$

### 4.2 Tiempo Base (`TiempoReal`)
- **Si el turno está en curso:**
  $$\text{TiempoReal} = \min(\text{minutos transcurridos desde inicio de turno hasta la última confirmación},\ \text{minutos\_trabajados})$$
- **Si el turno ya terminó:**
  $$\text{TiempoReal} = \text{minutos\_trabajados}\quad (\text{540 min en 1er/2do, 360 min en 3er, o valor editado manualmente})$$

### 4.3 Diferencia clave: **Confection vs Vulcanized**
| Regla | Confection | Vulcanized |
| :--- | :--- | :--- |
| **Concepto** | Eficiencia del operador repartida entre sus máquinas | **Eficiencia de máquina** (cada prensa tiene su propia capacidad completa) |
| **Tiempo base por máquina (Turno)** | $\text{TiempoReal}_{\text{máq}} = \dfrac{\text{TiempoBase}}{N}$ | $\text{TiempoReal}_{\text{máq}} = \text{TiempoBase}$ *(sin dividir entre `N`)* |
| **Tiempo base por bloque (1h)** | $\text{TiempoBloque}_{\text{máq}} = \dfrac{60}{N}$ | $\text{TiempoBloque}_{\text{máq}} = 60\text{ min}$ |

### 4.4 Descuento de Paros Técnicos (`% de funcionamiento`)
Al cerrar o hacer rollover de un paro técnico, la máquina puede haber operado parcialmente (`0%`, `25%`, `50%`, `75%`, `100%`):
$$\text{MinutosParoEfectivos} = \text{round}\!\left(\text{DuraciónReal}_{\text{min}} \times \frac{100 - \%\text{Funcionamiento}}{100}\right)$$

- **Ejemplo:** Paro real de `20 min` con `50%` de funcionamiento $\Rightarrow 20 \times (100 - 50)/100 = \mathbf{10\text{ min}}$ efectivos descontados.
- **Categorías:** De las 14 categorías oficiales, **11 son justificadas** (descuentan de la meta neta: p. ej. *Cambio de materiales*, *Falta de materiales*, *Cambio de tambor*, *Calidad*) y **3 son no justificadas** (*Mantenimiento preventivo*, *Mantenimiento correctivo*, *Ajustes de Maquina*).

### 4.5 Eficiencia, Disponibilidad, Calidad y OEE
Sea:
- $G = \text{MinGanados}_{\text{máq}}$
- $T = \text{TiempoReal}_{\text{máq}}$
- $P_{\text{just}} = \text{Minutos de paro justificado}$
- $P_{\text{tot}} = \text{Minutos de paro total (justificado + no justificado)}$
- $E = \text{PorcentajeExpertise} / 100 \quad (E \in \{0.40,\ 0.60,\ 0.80,\ 1.00\})$

1. **Tiempo Neto Disponible:**
   $$T_{\text{neto}} = \max(0,\ T - P_{\text{just}})$$
2. **Eficiencia (Productividad Neta):**
   $$\text{Eficiencia} = \frac{G}{T_{\text{neto}} \times E}$$
3. **Disponibilidad:**
   $$\text{Disponibilidad} = \text{clamp}_{[0,1]}\!\left(\frac{T - P_{\text{tot}}}{T_{\text{neto}}}\right)$$
4. **Calidad:**
   $$\text{Calidad} = \frac{\text{PzOK}}{\text{PzOK} + \text{PzScrap}}$$
5. **OEE:**
   $$\text{OEE} = \text{Disponibilidad} \times \text{Eficiencia} \times \text{Calidad}$$

### 4.6 Gráfica de Eficiencia Promedio por Bloque Horario
- Para cada bloque de 1 hora (ej. `08:00-09:00`), la barra de **Confection** y la de **Vulcanized** muestran el **promedio simple de la eficiencia de ese único bloque** entre las máquinas con datos en esa hora (no acumulado de horas previas).

### 4.7 Ejemplos Numéricos Ficticios (Listos para Animar)
- **Ejemplo A — Confection (1 máquina, aprendiz al 80%, con paro justificado):**
  - Turno completo (`540 min`), `1` máquina (`CK DEMO-01`), Expertise `80%`, paro justificado de `20 min` al `50%` ($\Rightarrow P_{\text{just}} = 10\text{ min}$), `400 min` ganados, `95 pz OK`, `5 scrap`:
  - $T_{\text{neto}} = 540 - 10 = 530\text{ min}$
  - $\text{Meta} = 530 \times 0.80 = 424\text{ min}$
  - $\text{Eficiencia} = 400 / 424 = \mathbf{94.3\%}$ *(Verde $\ge 85\%$)*
  - $\text{Disponibilidad} = (540 - 10) / 530 = \mathbf{100.0\%}$
  - $\text{Calidad} = 95 / (95 + 5) = \mathbf{95.0\%}$
  - $\text{OEE} = 1.00 \times 0.9434 \times 0.95 = \mathbf{89.6\%}$
- **Ejemplo B — Vulcanized (2 prensas, eficiencia de máquina):**
  - Turno completo (`540 min`), `2` prensas (`VK DEMO-01`, `VK DEMO-02`), Expertise `100%`, `0` paros, `918 min` ganados totales entre ambas prensas:
  - Por prensa: $G = 918 / 2 = 459\text{ min}$ contra $T = 540\text{ min}$ completos por prensa.
  - $\text{Eficiencia por prensa} = 459 / 540 = \mathbf{85.0\%}$ *(Verde)*.

---

## 5. Flujo Andon de Paros Técnicos en 3 Etapas (QR + Cronómetro + Rollover)

1. **Etapa 1 — `reportado` (Operador, sin contraseña):**
   - Escanea el QR físico de la máquina (`/paros/maquina/{id}`).
   - Abre paro automático con hora exacta y `0%` de funcionamiento por defecto; puede elegir la categoría y ajustar el `%` (`0/25/50/75/100`).
2. **Etapa 2 — `en_atencion` (Mantenimiento / Líder, con login):**
   - Al escanear o abrir desde `/paros`, registra `hora_atencion` y responsable (`atendido_por`).
   - En `/paros` corre un **cronómetro en vivo** segundo a segundo (`MM:SS` / `HH:MM:SS`).
   - También permite **apertura manual** (`+ Registrar Paro`) para Mantenimiento, Líderes y Jefatura.
3. **Etapa 3 — `resuelto` (Cierre):**
   - Documenta remediación, registra `hora_fin` y calcula minutos efectivos descontando `%` de funcionamiento.
4. **Rollover automático de fin de turno (`no_resuelto`):**
   - Si un paro sigue abierto al terminar el turno, al cargar la vista se cierra en el turno saliente como **`no_resuelto`** (topado a la hora fin de turno para que no corra al infinito) y **se abre uno nuevo en el turno siguiente sin operador asignado**, listo para quien reciba la máquina.

---

## 6. Seguridad, Roles (RBAC) y Protección de Historial

### Matriz de 5 Roles
| Rol | Acceso sin login | Paros / QRs | Pase de Lista / Operadores / Máquinas | Tablero OEE / Partes / Confirmaciones (50/pág) | Usuarios |
| :--- | :---: | :---: | :---: | :---: | :---: |
| **Operador** | Solo QR máquina | Abrir/editar paro activo | — | — | — |
| **Mantenimiento** | — | Sí (sin abrir en máq. operando) | — | — | — |
| **Team Leader** | — | Sí | Sí | — | — |
| **Jefe de Producción** | — | Sí | Sí | Sí | — |
| **Administrador** | — | Sí | Sí | Sí | Sí |

### Preservación de Historial (`asignaciones_turno`)
- `operador_id` es nullable con `ON DELETE SET NULL` y columnas snapshot (`operador_numero`, `operador_nombre`, `operador_expertise`, `operador_prod_group`, `operador_shift`, `operador_cost_center`, `operador_seniority`).
- Si un trabajador causa baja o se reemplaza el catálogo de operadores (que además incluye `fecha_ingreso`), **el pase de lista y las máquinas asignadas de turnos históricos permanecen intactos**.

---

## 7. Ideas de Escenas para Animaciones ("Chidas")

1. **Escena 1 — El Problema → La Arquitectura Híbrida:**
   - Hojas dispersas de Excel / SAP volando hacia un embudo (`Power Automate` + `sync_itamdata.py` con reloj marcando `:10`) que alimentan en tiempo real a un servidor **OPTA** azul `#005596` dentro de una Raspberry Pi.
2. **Escena 2 — La Tolerancia de 60 Minutos al Cierre de Turno:**
   - Línea de tiempo `14:00 ─ 15:00 ─ 15:18`. Una confirmación llega a las `15:18`; verifica el Pase de Lista (`¿Presente en 2do? ❌` → `¿Presente en 1er? ✅`) y hace un arco animado acreditando el bloque a `14:00–15:00` del `1er` turno.
3. **Escena 3 — Confection vs Vulcanized (Multi-máquina):**
   - Pantalla dividida: izquierda **Confection** (`#4F46E5`, 1 operador repartiendo su reloj entre `N` máquinas); derecha **Vulcanized** (`#F97316`, cada prensa con su propio reloj de `540 min` completos).
4. **Escena 4 — Anatomía de la Fórmula OEE + `% de Funcionamiento`:**
   - Barra de `60 min` que se encoge con un paro de `20 min` al `50%` (mostrando cómo solo se descuentan `10 min` efectivos), multiplicada por el factor `Expertise` (`80%`) para comparar contra los `Minutos Ganados` y encender el semáforo (`≥85%` Verde / `70–84%` Amarillo / `<70%` Rojo).
5. **Escena 5 — Andon QR en 3 Etapas + Rollover de Turno:**
   - Celular escanea QR → tarjeta roja **Reportado (`0%`)** + cronómetro corriendo → técnico llega (**En Atención** ámbar) → **Resuelto** verde; y una variante donde el reloj cruza las `15:00`, el paro pasa a **No Resuelto** y nace uno nuevo sin operador para el `2do` turno.
6. **Escena 6 — De Celular en Piso a Tablero 50/50:**
   - Vista móvil de Pase de Lista (desplegable nativo a la izquierda) enviando pulsos HTMX hacia el Tablero OEE 50/50 y el Explorador de Confirmaciones SAP (50 filas por página).
