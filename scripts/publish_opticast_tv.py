#!/usr/bin/env python3
"""Genera slides PNG (1920x1080) del Estado de Máquinas desde OPTA y los publica en OptiCast.

Columnas incluidas en la TV (sin operador, minutos, scrap ni estado):
  Máquina | Proceso | Eficiencia | OEE | Producción (pz + br)

Lee la clave X-API-Key desde --api-key-file (/home/optiuser/.config/opta/opticast.key)
o desde la variable de entorno OPTICAST_API_KEY.
"""

import argparse
import io
import math
import os
import sys
import urllib.parse
import urllib.request
import json
from pathlib import Path

import requests
from PIL import Image, ImageDraw, ImageFont

DEFAULT_OPTA_URL = "http://127.0.0.1:8081/api/tv/estado-maquinas"
DEFAULT_OPTICAST_URL = "http://127.0.0.1:5001/api/external/carousel"
DEFAULT_KEY_FILE = "/home/optiuser/.config/opta/opticast.key"
DEFAULT_LOGO_PATH = "/home/optiuser/OptiTrack/web/static/optibelt-logo.png"

W, H = 1920, 1080

# Paleta OPTA / Optibelt
BG_CANVAS = (248, 250, 252)
WHITE = (255, 255, 255)
SLATE_50 = (248, 250, 252)
SLATE_100 = (241, 245, 249)
SLATE_200 = (226, 232, 240)
SLATE_300 = (203, 213, 225)
SLATE_500 = (100, 116, 139)
SLATE_700 = (51, 65, 85)
SLATE_900 = (15, 23, 42)
OPTIBELT_BLUE = (0, 85, 150)
OPTIBELT_BLUE_TINT = (235, 243, 250)
INDIGO = (79, 70, 229)
INDIGO_TINT = (238, 242, 255)
ORANGE = (234, 88, 12)
ORANGE_TINT = (255, 247, 237)
EMERALD = (16, 185, 129)
AMBER = (245, 158, 11)
ROSE = (244, 63, 94)


def find_font(size: int, bold: bool = False):
    candidates = (
        [
            "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
            "/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf",
            "/usr/share/fonts/truetype/freefont/FreeSansBold.ttf",
            "/usr/share/fonts/truetype/noto/NotoSans-Bold.ttf",
            r"C:\Windows\Fonts\segoeuib.ttf",
            r"C:\Windows\Fonts\arialbd.ttf",
        ]
        if bold
        else [
            "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
            "/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
            "/usr/share/fonts/truetype/freefont/FreeSans.ttf",
            "/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf",
            r"C:\Windows\Fonts\segoeui.ttf",
            r"C:\Windows\Fonts\arial.ttf",
        ]
    )
    for p in candidates:
        if os.path.isfile(p):
            return ImageFont.truetype(p, size)
    return ImageFont.load_default()


def load_api_key(key_file: str) -> str:
    env_key = os.environ.get("OPTICAST_API_KEY", "").strip()
    if env_key:
        return env_key
    p = Path(key_file)
    if not p.is_file():
        raise FileNotFoundError(f"No se encontró archivo de API key en {key_file}")
    val = p.read_text(encoding="utf-8").strip()
    if not val:
        raise ValueError(f"El archivo {key_file} está vacío")
    return val


def fetch_tv_data(opta_url: str, fecha: str, turno: str) -> dict:
    params = {}
    if fecha:
        params["fecha"] = fecha
    if turno:
        params["turno"] = turno
    url = opta_url
    if params:
        sep = "&" if "?" in url else "?"
        url = f"{url}{sep}{urllib.parse.urlencode(params)}"
    req = urllib.request.Request(url, headers={"Accept": "application/json"})
    with urllib.request.urlopen(req, timeout=15) as resp:
        return json.loads(resp.read().decode("utf-8"))


def draw_centered_text(draw, box, text, fnt, fill):
    x1, y1, x2, y2 = box
    bb = draw.textbbox((0, 0), text, font=fnt)
    tw, th = bb[2] - bb[0], bb[3] - bb[1]
    tx = x1 + (x2 - x1 - tw) / 2
    ty = y1 + (y2 - y1 - th) / 2 - bb[1] / 2
    draw.text((tx, ty), text, font=fnt, fill=fill)


def draw_progress_bar(draw, x, y, w, h, bar_pct, pct_val, fill_color):
    draw.rounded_rectangle([x, y, x + w, y + h], radius=12, fill=SLATE_100)
    clamped = max(0, min(100, int(bar_pct)))
    if clamped > 0:
        fill_w = max(20, int(w * clamped / 100.0))
        fill_w = min(w, fill_w)
        draw.rounded_rectangle([x, y, x + fill_w, y + h], radius=12, fill=fill_color)
    txt = f"{pct_val:.1f}%"
    txt_color = WHITE if clamped >= 52 else SLATE_900
    draw_centered_text(draw, (x, y, x + w, y + h), txt, find_font(26, bold=True), txt_color)


def semaforo_color(semaforo: str):
    if semaforo == "verde":
        return EMERALD
    if semaforo == "amarillo":
        return AMBER
    if semaforo == "rojo":
        return ROSE
    return SLATE_300


def render_slide(payload: dict, rows: list, page_num: int, total_pages: int, logo_path: str) -> bytes:
    img = Image.new("RGB", (W, H), BG_CANVAS)
    d = ImageDraw.Draw(img)

    # 1. Header
    d.rectangle([0, 0, W, 118], fill=WHITE)
    d.rectangle([0, 114, W, 120], fill=OPTIBELT_BLUE)

    x_title = 48
    if logo_path and os.path.isfile(logo_path):
        try:
            logo = Image.open(logo_path).convert("RGBA")
            target_h = 64
            target_w = int(logo.width * (target_h / logo.height))
            logo = logo.resize((target_w, target_h), Image.Resampling.LANCZOS)
            img.paste(logo, (48, 26), logo)
            x_title = 48 + target_w + 28
            d.line([(x_title - 14, 28), (x_title - 14, 88)], fill=SLATE_200, width=3)
        except Exception:
            pass

    d.text((x_title, 22), "OPTA · Estado de Máquinas", font=find_font(38, bold=True), fill=SLATE_900)
    turno_lbl = payload.get("turno", "")
    fecha_lbl = payload.get("fecha", "")
    gen_lbl = payload.get("generado_en", "")
    d.text(
        (x_title, 72),
        f"Fecha: {fecha_lbl}   ·   Turno: {turno_lbl}   ·   Actualizado: {gen_lbl}",
        font=find_font(22, bold=False),
        fill=SLATE_500,
    )

    # Page pill
    pill_txt = f"Página {page_num} / {total_pages}"
    d.rounded_rectangle([W - 280, 30, W - 48, 88], radius=29, fill=OPTIBELT_BLUE_TINT, outline=OPTIBELT_BLUE, width=2)
    draw_centered_text(d, (W - 280, 30, W - 48, 88), pill_txt, find_font(26, bold=True), OPTIBELT_BLUE)

    # 2. Resumen 50/50 Confection & Vulcanized
    conf = payload.get("confection", {})
    vulk = payload.get("vulcanized", {})
    cards = [
        (48, 138, 944, 232, "Confection", INDIGO, INDIGO_TINT, conf),
        (976, 138, W - 48, 232, "Vulcanized", ORANGE, ORANGE_TINT, vulk),
    ]
    for x1, y1, x2, y2, name, accent, tint, data in cards:
        d.rounded_rectangle([x1, y1, x2, y2], radius=16, fill=WHITE, outline=SLATE_200, width=2)
        d.rounded_rectangle([x1, y1, x1 + 12, y2], radius=6, fill=accent)
        d.text((x1 + 30, y1 + 16), name, font=find_font(26, bold=True), fill=SLATE_900)
        d.text(
            (x1 + 30, y1 + 52),
            f"{int(data.get('lineas', 0))} líneas  ·  {int(data.get('total_pz_ok', 0))} pz OK",
            font=find_font(20),
            fill=SLATE_500,
        )
        ef_txt = f"Eficiencia {float(data.get('eficiencia_pct', 0.0)):.1f}%"
        oee_txt = f"OEE {float(data.get('oee_pct', 0.0)):.1f}%"
        d.rounded_rectangle([x2 - 470, y1 + 22, x2 - 240, y2 - 22], radius=24, fill=tint)
        draw_centered_text(d, (x2 - 470, y1 + 22, x2 - 240, y2 - 22), ef_txt, find_font(22, bold=True), accent)
        d.rounded_rectangle([x2 - 224, y1 + 22, x2 - 24, y2 - 22], radius=24, fill=SLATE_100)
        draw_centered_text(d, (x2 - 224, y1 + 22, x2 - 24, y2 - 22), oee_txt, find_font(22, bold=True), SLATE_700)

    # 3. Tabla de máquinas (5 columnas: Máquina | Proceso | Eficiencia | OEE | Producción)
    tx1, ty1, tx2, ty2 = 48, 252, W - 48, H - 36
    d.rounded_rectangle([tx1, ty1, tx2, ty2], radius=18, fill=WHITE, outline=SLATE_200, width=2)

    # Column boundaries
    col_maq = (tx1 + 28, tx1 + 360)
    col_proc = (tx1 + 370, tx1 + 610)
    col_ef = (tx1 + 630, tx1 + 1090)
    col_oee = (tx1 + 1120, tx1 + 1560)
    col_prod = (tx1 + 1580, tx2 - 32)

    hdr_h = 64
    d.rounded_rectangle([tx1, ty1, tx2, ty1 + hdr_h], radius=18, fill=SLATE_50)
    d.rectangle([tx1, ty1 + hdr_h - 18, tx2, ty1 + hdr_h], fill=SLATE_50)
    d.line([(tx1, ty1 + hdr_h), (tx2, ty1 + hdr_h)], fill=SLATE_200, width=2)

    f_hdr = find_font(22, bold=True)
    d.text((col_maq[0], ty1 + 18), "Máquina", font=f_hdr, fill=SLATE_500)
    d.text((col_proc[0], ty1 + 18), "Proceso", font=f_hdr, fill=SLATE_500)
    d.text((col_ef[0], ty1 + 18), "Eficiencia", font=f_hdr, fill=SLATE_500)
    d.text((col_oee[0], ty1 + 18), "OEE", font=f_hdr, fill=SLATE_500)
    bb = d.textbbox((0, 0), "Producción", font=f_hdr)
    d.text((col_prod[1] - (bb[2] - bb[0]), ty1 + 18), "Producción", font=f_hdr, fill=SLATE_500)

    max_rows = max(len(rows), 1)
    avail_h = (ty2 - (ty1 + hdr_h)) - 12
    row_h = min(104, avail_h // max_rows)

    f_maq = find_font(30, bold=True)
    f_pill = find_font(22, bold=True)
    f_pz = find_font(28, bold=True)
    f_br = find_font(20, bold=False)

    for idx, r in enumerate(rows):
        ry1 = ty1 + hdr_h + idx * row_h
        ry2 = ry1 + row_h
        if idx % 2 == 1:
            d.rectangle([tx1 + 2, ry1, tx2 - 2, ry2], fill=SLATE_50)
        if idx > 0:
            d.line([(tx1 + 16, ry1), (tx2 - 16, ry1)], fill=SLATE_200, width=1)

        # Máquina
        maq_name = str(r.get("maquina_nombre", ""))
        bb_m = d.textbbox((0, 0), maq_name, font=f_maq)
        d.text((col_maq[0], ry1 + (row_h - (bb_m[3] - bb_m[1])) / 2 - 4), maq_name, font=f_maq, fill=SLATE_900)

        # Proceso pill
        proc = str(r.get("proceso", ""))
        p_bg = ORANGE_TINT if proc == "Vulcanized" else INDIGO_TINT
        p_fg = ORANGE if proc == "Vulcanized" else INDIGO
        py1 = ry1 + (row_h - 46) // 2
        d.rounded_rectangle([col_proc[0], py1, col_proc[0] + 190, py1 + 46], radius=23, fill=p_bg)
        draw_centered_text(d, (col_proc[0], py1, col_proc[0] + 190, py1 + 46), proc, f_pill, p_fg)

        # Eficiencia bar
        bar_y = ry1 + (row_h - 50) // 2
        draw_progress_bar(
            d,
            col_ef[0],
            bar_y,
            col_ef[1] - col_ef[0],
            50,
            int(r.get("eficiencia_bar_pct", 0)),
            float(r.get("eficiencia_pct", 0.0)),
            semaforo_color(str(r.get("semaforo", ""))),
        )

        # OEE bar
        draw_progress_bar(
            d,
            col_oee[0],
            bar_y,
            col_oee[1] - col_oee[0],
            50,
            int(r.get("oee_bar_pct", 0)),
            float(r.get("oee_pct", 0.0)),
            SLATE_700,
        )

        # Producción (pz OK + brands)
        pz_txt = f"{int(r.get('total_pz_ok', 0))} pz"
        br_txt = f"{float(r.get('total_brands', 0.0)):.2f} br"
        bb_p = d.textbbox((0, 0), pz_txt, font=f_pz)
        bb_b = d.textbbox((0, 0), br_txt, font=f_br)
        d.text((col_prod[1] - (bb_p[2] - bb_p[0]), ry1 + row_h * 0.20), pz_txt, font=f_pz, fill=SLATE_900)
        d.text((col_prod[1] - (bb_b[2] - bb_b[0]), ry1 + row_h * 0.58), br_txt, font=f_br, fill=SLATE_500)

    buf = io.BytesIO()
    img.save(buf, format="PNG", optimize=True)
    return buf.getvalue()


def main() -> int:
    ap = argparse.ArgumentParser(description="Genera y publica slides TV del Estado de Máquinas en OptiCast.")
    ap.add_argument("--opta-url", default=DEFAULT_OPTA_URL)
    ap.add_argument("--opticast-url", default=DEFAULT_OPTICAST_URL)
    ap.add_argument("--api-key-file", default=DEFAULT_KEY_FILE)
    ap.add_argument("--logo-path", default=DEFAULT_LOGO_PATH)
    ap.add_argument("--screens", default="comedor")
    ap.add_argument("--seconds", default="15")
    ap.add_argument("--ttl", default="3900")
    ap.add_argument("--group", default="opta_produccion")
    ap.add_argument("--rows-per-slide", type=int, default=7)
    ap.add_argument("--fecha", default="")
    ap.add_argument("--turno", default="")
    ap.add_argument("--dry-run", default="", help="Directorio local para guardar PNGs sin subir a OptiCast")
    args = ap.parse_args()

    payload = fetch_tv_data(args.opta_url, args.fecha, args.turno)
    maquinas = payload.get("maquinas") or []

    if not maquinas:
        print(f"[INFO] Sin máquinas asignadas para {payload.get('fecha')} ({payload.get('turno')}).")
        if args.dry_run:
            return 0
        api_key = load_api_key(args.api_key_file)
        del_url = f"{args.opticast_url}?group={urllib.parse.quote(args.group)}"
        r = requests.delete(del_url, headers={"X-API-Key": api_key}, timeout=15)
        print(f"[DELETE] OptiCast status={r.status_code} body={r.text}")
        return 0 if r.status_code < 400 else 1

    per_slide = max(1, args.rows_per_slide)
    total_pages = math.ceil(len(maquinas) / per_slide)
    slides = []
    for i in range(total_pages):
        chunk = maquinas[i * per_slide : (i + 1) * per_slide]
        png_bytes = render_slide(payload, chunk, i + 1, total_pages, args.logo_path)
        fname = f"opta_estado_p{i + 1}.png"
        slides.append((fname, png_bytes))

    if args.dry_run:
        out_dir = Path(args.dry_run)
        out_dir.mkdir(parents=True, exist_ok=True)
        for fname, png_bytes in slides:
            (out_dir / fname).write_bytes(png_bytes)
            print(f"[DRY-RUN] Guardado {out_dir / fname} ({len(png_bytes)} bytes)")
        return 0

    api_key = load_api_key(args.api_key_file)
    files_param = [("files", (fname, png_bytes, "image/png")) for fname, png_bytes in slides]
    data_param = {
        "screens": args.screens,
        "seconds": str(args.seconds),
        "ttl": str(args.ttl),
        "group": args.group,
        "replace": "true",
    }
    resp = requests.post(
        args.opticast_url,
        headers={"X-API-Key": api_key},
        files=files_param,
        data=data_param,
        timeout=30,
    )
    print(f"[OPTICAST] status={resp.status_code} slides={len(slides)} maquinas={len(maquinas)} body={resp.text}")
    return 0 if resp.status_code < 400 else 1


if __name__ == "__main__":
    sys.exit(main())
