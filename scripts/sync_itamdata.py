#!/usr/bin/env python3
"""Sincroniza confirmaciones SAP (Confection y Vulcanized) desde itamdata hacia OPTA (SQLite).

Diseñado para ejecutarse cada hora en el minuto :10 vía systemd timer (opta-sap-sync.timer).
Lee el GitHub PAT desde --token-file (chmod 600) o la variable OPTA_GITHUB_TOKEN.
"""

import argparse
import base64
import json
import os
import re
import sqlite3
import subprocess
import sys
from collections import defaultdict
from datetime import datetime, timedelta
from html.parser import HTMLParser
from pathlib import Path

REPO_URL = "https://github.com/itopm48-pixel/itamdata.git"
DEFAULT_TOKEN_FILE = "/home/optiuser/.config/opta/itamdata.token"
DEFAULT_STATE_FILE = "/home/optiuser/.config/opta/last_sync.json"
DEFAULT_REPO_DIR = "/home/optiuser/itamdata"
DEFAULT_DB_PATH = "/home/optiuser/OptiTrack/optitrack.db"
HTML_FILENAME = "Job_3260_COMPLETO.htm"


class TableParser(HTMLParser):
    """Extrae filas y celdas de tablas HTML del reporte SAP."""

    def __init__(self):
        super().__init__()
        self.rows = []
        self.cur_row = None
        self.cur_cell = None
        self.in_cell = False

    def handle_starttag(self, tag, attrs):
        t = tag.lower()
        if t == "tr":
            self.cur_row = []
        elif t in ("td", "th") and self.cur_row is not None:
            self.in_cell = True
            self.cur_cell = []

    def handle_endtag(self, tag):
        t = tag.lower()
        if t in ("td", "th") and self.in_cell:
            self.cur_row.append("".join(self.cur_cell).replace("\xa0", " ").strip())
            self.in_cell = False
            self.cur_cell = None
        elif t == "tr" and self.cur_row is not None:
            if any(self.cur_row):
                self.rows.append(self.cur_row)
            self.cur_row = None

    def handle_data(self, data):
        if self.in_cell:
            self.cur_cell.append(data)


def parse_sap_num(s: str) -> float:
    s = (s or "").strip()
    if not s:
        return 0.0
    if "," in s and "." in s:
        s = s.replace(".", "").replace(",", ".")
    elif "," in s:
        s = s.replace(",", ".")
    return float(s)


def classify_proceso(op_txt: str, work_ctr: str) -> str:
    op = (op_txt or "").lower()
    wc = (work_ctr or "").upper()
    if "confecc" in op or wc.startswith(("UK", "CK", "SCK")):
        return "Confection"
    if "vulcan" in op or wc.startswith(("UV", "VK", "SVK")):
        return "Vulcanized"
    return ""


def turno_from_hour(hh: int) -> str:
    if 6 <= hh < 15:
        return "1er"
    if 15 <= hh < 24:
        return "2do"
    return "3er"


def load_token(token_file: str) -> str:
    env_tok = os.environ.get("OPTA_GITHUB_TOKEN", "").strip()
    if env_tok:
        return env_tok
    p = Path(token_file)
    if not p.is_file():
        raise FileNotFoundError(f"No se encontró archivo de token en {token_file}")
    tok = p.read_text(encoding="utf-8").strip()
    if not tok:
        raise ValueError(f"El archivo de token {token_file} está vacío")
    return tok


def run_git(args, cwd=None, token=None) -> str:
    cmd = ["git"]
    if token:
        basic = base64.b64encode(f"x-access-token:{token}".encode("utf-8")).decode("ascii")
        cmd.extend(["-c", f"http.extraHeader=Authorization: Basic {basic}"])
    cmd.extend(args)
    res = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, check=False)
    if res.returncode != 0:
        err = res.stderr.strip()
        if token:
            err = err.replace(token, "***")
        raise RuntimeError(f"git {' '.join(args[:2])} falló (exit={res.returncode}): {err}")
    return res.stdout.strip()


def sync_git_repo(repo_dir: str, token: str) -> str:
    rp = Path(repo_dir)
    if not (rp / ".git").is_dir():
        rp.parent.mkdir(parents=True, exist_ok=True)
        run_git(["clone", "--depth", "1", REPO_URL, str(rp)], token=token)
    else:
        run_git(["fetch", "--depth", "1", "origin"], cwd=str(rp), token=token)
        run_git(["reset", "--hard", "origin/HEAD"], cwd=str(rp))
    return run_git(["rev-parse", "HEAD"], cwd=str(rp))


def load_present_operators(db_path: str):
    """Carga operadores marcados como presente por (fecha, turno) para tolerancia de cierre."""
    present = defaultdict(set)
    if not Path(db_path).is_file():
        return present
    conn = sqlite3.connect(db_path, timeout=20)
    try:
        rows = conn.execute(
            """
            SELECT a.fecha, a.turno, COALESCE(NULLIF(o.numero_empleado, ''), a.operador_numero)
            FROM asignaciones_turno a
            LEFT JOIN operadores o ON o.id = a.operador_id
            WHERE a.asistencia = 'presente';
            """
        ).fetchall()
        for fecha, turno, num in rows:
            num_s = (num or "").strip()
            if num_s:
                present[(fecha, turno)].add(num_s)
    finally:
        conn.close()
    return present


def apply_grace_period(orig_fecha: str, orig_hh: int, pers: str, present_ops):
    """Aplica 60 min de tolerancia al cierre de turno si el operador no pasó lista en el turno entrante."""
    turno = turno_from_hour(orig_hh)
    bloque = f"{orig_hh:02d}:00-{(orig_hh + 1) % 24:02d}:00"
    if orig_hh == 15:
        if pers not in present_ops[(orig_fecha, "2do")] and pers in present_ops[(orig_fecha, "1er")]:
            return orig_fecha, "1er", "14:00-15:00", True
    elif orig_hh == 0:
        prev_fecha = (datetime.strptime(orig_fecha, "%Y-%m-%d") - timedelta(days=1)).strftime("%Y-%m-%d")
        if pers not in present_ops[(orig_fecha, "3er")] and pers in present_ops[(prev_fecha, "2do")]:
            return prev_fecha, "2do", "23:00-00:00", True
    elif orig_hh == 6:
        if pers not in present_ops[(orig_fecha, "1er")] and pers in present_ops[(orig_fecha, "3er")]:
            return orig_fecha, "3er", "05:00-06:00", True
    return orig_fecha, turno, bloque, False


def parse_html_confirmations(html_path: Path, target_date: str, target_hh: int, all_day: bool, present_ops):
    parser = TableParser()
    parser.feed(html_path.read_text(encoding="utf-8", errors="replace"))

    rows_out = []
    order_seq = defaultdict(int)
    reassigned = 0
    for r in parser.rows:
        if len(r) < 15 or not r[0].isdigit():
            continue
        order = r[0].strip()
        desc = re.sub(r"\s+", " ", r[1].strip())
        proc = classify_proceso(r[2], r[3])
        if not proc:
            continue
        parts = r[4].strip().split(".")
        if len(parts) != 3:
            continue
        dd, mm, yyyy = parts
        orig_fecha = f"{yyyy}-{mm}-{dd}"
        if orig_fecha != target_date:
            continue

        hora_local = r[5].strip()
        if ":" not in hora_local:
            continue
        orig_hh = int(hora_local.split(":")[0])
        if not all_day and orig_hh != target_hh:
            continue

        pers = r[6].strip()
        fecha, turno, bloque, was_reassigned = apply_grace_period(orig_fecha, orig_hh, pers, present_ops)
        if was_reassigned:
            reassigned += 1

        pz_ok = int(round(parse_sap_num(r[7])))
        min_est = parse_sap_num(r[9])
        if min_est <= 0:
            min_est = parse_sap_num(r[11])
        kg = parse_sap_num(r[13])
        if r[14].strip().upper() == "G":
            kg /= 1000.0

        order_seq[(orig_hh, order)] += 1
        yymmdd = yyyy[2:] + mm + dd
        rows_out.append({
            "conf_no": f"J{yymmdd}_{orig_hh:02d}_{order}",
            "counter": order_seq[(orig_hh, order)],
            "fecha": fecha,
            "turno": turno,
            "hora_local": hora_local,
            "bloque_horario": bloque,
            "proceso": proc,
            "work_ctr": r[3].strip(),
            "material": "",
            "descripcion": desc,
            "operador_numero": pers,
            "pz_ok": pz_ok,
            "pz_scrap": 0,
            "brands": 1.0,
            "minutos_estandar": round(min_est, 4),
            "kg": round(kg, 4),
        })
    return rows_out, reassigned


def write_to_db(db_path: str, rows, target_date: str, target_hh: int, all_day: bool):
    yymmdd = target_date[2:4] + target_date[5:7] + target_date[8:10]
    conn = sqlite3.connect(db_path, timeout=20)
    try:
        conn.execute("BEGIN IMMEDIATE;")
        if all_day:
            conn.execute("DELETE FROM confirmaciones_sap WHERE conf_no LIKE ? OR fecha = ?;", (f"J{yymmdd}_%", target_date))
        else:
            conn.execute(
                "DELETE FROM confirmaciones_sap WHERE conf_no LIKE ?;",
                (f"J{yymmdd}_{target_hh:02d}_%",),
            )
        for c in rows:
            conn.execute(
                """
                INSERT INTO confirmaciones_sap (
                    conf_no, counter, fecha, turno, hora_local, bloque_horario,
                    proceso, work_ctr, material, descripcion, operador_numero,
                    pz_ok, pz_scrap, brands, minutos_estandar, kg
                ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);
                """,
                (
                    c["conf_no"], c["counter"], c["fecha"], c["turno"], c["hora_local"], c["bloque_horario"],
                    c["proceso"], c["work_ctr"], c["material"], c["descripcion"], c["operador_numero"],
                    c["pz_ok"], c["pz_scrap"], c["brands"], c["minutos_estandar"], c["kg"],
                ),
            )
        conn.commit()
    except Exception:
        conn.rollback()
        raise
    finally:
        conn.close()


def main() -> int:
    ap = argparse.ArgumentParser(description="Sincroniza confirmaciones SAP desde itamdata hacia OPTA.")
    ap.add_argument("--token-file", default=DEFAULT_TOKEN_FILE)
    ap.add_argument("--state-file", default=DEFAULT_STATE_FILE)
    ap.add_argument("--repo-dir", default=DEFAULT_REPO_DIR)
    ap.add_argument("--db", default=DEFAULT_DB_PATH)
    ap.add_argument("--date", default="", help="Fecha objetivo YYYY-MM-DD (por defecto hora anterior)")
    ap.add_argument("--hour", type=int, default=-1, help="Hora inicio 0..23 (por defecto hora anterior)")
    ap.add_argument("--all-day", action="store_true", help="Importar todas las horas de --date")
    args = ap.parse_args()

    prev = datetime.now() - timedelta(hours=1)
    target_date = args.date.strip() or prev.strftime("%Y-%m-%d")
    hh = args.hour if 0 <= args.hour <= 23 else prev.hour
    target_block = f"{hh:02d}:00-{(hh + 1) % 24:02d}:00"
    target_turno = turno_from_hour(hh)

    prev_sha = ""
    state_p = Path(args.state_file)
    if state_p.is_file():
        try:
            prev_sha = json.loads(state_p.read_text(encoding="utf-8")).get("commit_sha", "")
        except Exception:
            prev_sha = ""

    token = load_token(args.token_file)
    sha = sync_git_repo(args.repo_dir, token)
    changed = sha != prev_sha
    print(f"[SYNC] commit={sha[:10]} changed={changed} target={target_date} {'ALL_DAY' if args.all_day else target_block}")

    html_path = Path(args.repo_dir) / HTML_FILENAME
    if not html_path.is_file():
        print(f"[ERROR] No existe {html_path}", file=sys.stderr)
        return 1

    present_ops = load_present_operators(args.db)
    rows, reassigned = parse_html_confirmations(html_path, target_date, hh, args.all_day, present_ops)
    if not rows:
        print(f"[WARN] Sin confirmaciones Confection/Vulcanized para {target_date} {target_block}; BD sin cambios.")
        return 0

    write_to_db(args.db, rows, target_date, hh, args.all_day)
    conf_n = sum(1 for r in rows if r["proceso"] == "Confection")
    vulk_n = sum(1 for r in rows if r["proceso"] == "Vulcanized")
    print(f"[OK] Insertadas {len(rows)} confirmaciones (Confection={conf_n}, Vulcanized={vulk_n}, reassigned={reassigned}) en {args.db}.")

    state_p.parent.mkdir(parents=True, exist_ok=True)
    state_p.write_text(
        json.dumps(
            {
                "updated_at": datetime.now().isoformat(timespec="seconds"),
                "commit_sha": sha,
                "target_date": target_date,
                "target_block": "ALL" if args.all_day else target_block,
                "inserted": len(rows),
            },
            indent=2,
        ),
        encoding="utf-8",
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
