# OptiTrack — Control de Producción OEE, Pase de Lista y Paros Técnicos QR

Plataforma web local para **Optibelt Production México** orientada al monitoreo de indicadores **OEE (Confection y Vulcanized 50/50)**, **Pase de Lista multi-máquina**, administración de catálogos operativos y gestión móvil de **Paros Técnicos mediante códigos QR en 3 etapas**.

---

## Características principales

- **Tablero OEE 50/50 (`/`):** Comparativa en tiempo real entre **Confection** y **Vulcanized**, gráfica de producción por bloque horario (30 min o 1 hr), semáforo de cumplimiento (Óptimo ≥85%, Alerta 70–84%, Crítico <70%), filtros separados inline y columna editable de **minutos trabajados por turno (`0–480`)**.
- **Pase de Lista (`/pase-lista`):** Asignación rápida multi-máquina por operador, 19 motivos oficiales de ausencia, filtros independientes (`Prod_Group`, `Shift`, `Cost Center`), guardado por fila sin pérdida de scroll y fijación responsiva de la columna de **Nómina** en celular.
- **Paros Técnicos QR en 3 Etapas (`/paros`, `/paros/qrs`, `/paros/maquina/{id}`):**
  1. **Reportado (Operador sin login):** Al escanear el QR físico de la máquina con cualquier app externa, entra en paro automáticamente registrando hora de inicio, motivo (14 categorías) y porcentaje de funcionamiento (`0%` por defecto, `25%`, `50%`, `75%`, `100%`).
  2. **En Atención (Mantenimiento / Líder / Jefe / Admin):** Al escanear una máquina ya reportada, cambia a `en_atencion` registrando quién atiende y la hora de atención (si la máquina opera normal, no abre paro).
  3. **Resuelto:** Permite ajustar motivo/`%`, documentar la remediación y cerrar el evento calculando automáticamente los minutos de tiempo muerto.
- **Etiquetas QR imprimibles (`/paros/qrs`):** Generación directa de códigos QR por máquina listos para imprimir y pegar en planta.
- **Extracción híbrida de datos:** Compatible con flujos programados de **Microsoft Power Automate** para extraer información de SAP (`Confirmaciones KG`, `RATE CV`) hacia los importadores CLI (`cmd/seeder`, `cmd/seedestandares`).

---

## Roles y control de acceso (RBAC)

| Rol | Usuario inicial | Contraseña | Acceso permitido |
| :--- | :--- | :--- | :--- |
| **Operador** | *(Sin login)* | *(No requiere)* | Escaneo QR de máquina (`/paros/maquina/{id}`) para reportar paro. |
| **Mantenimiento** | `mantto` | `optibelt` | Solo **Paros Técnicos** (`/paros`, `/paros/qrs`) y atención/cierre de paros activos. |
| **Team Leader** | `lider` | `optibelt` | **Paros Técnicos**, **Pase de Lista**, **Operadores** y **Máquinas**. |
| **Jefe de Producción** | `jefe` | `optibelt` | Todo (Tablero OEE, Pase de Lista, Paros y Catálogos) excepto Usuarios. |
| **Administrador** | `admin` | `optibelt` | Acceso total, incluyendo administración de **Usuarios** (`/usuarios`). |

> Las cuentas iniciales se crean automáticamente al arrancar el servidor si la tabla `usuarios` está vacía. Se recomienda cambiar las contraseñas desde `/usuarios` (rol `admin`).

---

## Stack tecnológico

- **Backend:** Go 1.27 (`net/http`, `html/template`, `golang.org/x/crypto/bcrypt`)
- **Base de datos:** SQLite embebida en Pure Go (`modernc.org/sqlite`) en modo **WAL** con `FOREIGN KEY` y migraciones idempotentes automáticas
- **Frontend:** HTMX 2.0, Tailwind CSS y DataGrid ligero (`web/static/datagrid.js`)
- **Red local segura:** Doble servidor **HTTP (`:8080`)** y **HTTPS (`:8443`)** con generación automática de certificado TLS local ECDSA P-256 para las IPs LAN

---

## Estructura del proyecto

```text
OptiTrack/
├── cmd/
│   ├── server/          # Servidor HTTP/HTTPS + generación automática de certificado TLS
│   ├── seeder/          # Importador de operadores y máquinas desde Confirmaciones KG / RATE CV
│   ├── seedestandares/  # Importador de estándares de producción
│   └── demoseed/        # Generador de datos de demostración
├── db/
│   └── schema.sql       # Esquema base SQLite
├── internal/
│   ├── database/        # Conexión SQLite (WAL) y migraciones incrementales
│   ├── handlers/        # Handlers HTTP, RBAC/Auth, Dashboard, Catálogos y Paros QR
│   ├── kpi/             # Fórmulas de OEE, Productividad Neta, Expertise y catálogos
│   ├── models/          # Modelos de dominio
│   ├── repository/      # Consultas SQLite y sesiones
│   └── seeder/          # Lógica de ingesta XLSX/CSV
└── web/
    ├── static/          # Assets estáticos (datagrid.js, logo)
    └── templates/       # Plantillas HTML y parciales HTMX embebidos con embed.FS
```

---

## Inicio rápido

### 1. Ejecutar el servidor (HTTP + HTTPS local)

```bash
go run ./cmd/server -addr :8080 -tls-addr :8443 -db ./optitrack.db
```

Flags disponibles:
- `-addr`: Dirección HTTP (por defecto `:8080`, vacío `""` para deshabilitar).
- `-tls-addr`: Dirección HTTPS LAN (por defecto `:8443`, vacío `""` para deshabilitar).
- `-tls-cert` / `-tls-key`: Rutas al certificado y llave TLS (por defecto `./certs/optitrack.crt` y `./certs/optitrack.key`, generados automáticamente si no existen).
- `-db`: Ruta al archivo SQLite (por defecto `./optitrack.db`).

### 2. Ejecutar pruebas automatizadas

```bash
go test -v -count=1 ./...
```
