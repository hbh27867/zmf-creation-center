# -*- coding: utf-8 -*-
import hashlib
import json
import os
from pathlib import Path
import re
import tempfile
from urllib.parse import quote

import experiment_v2 as ex

RUN_ROOT = Path(os.environ.get("ZMF_V2_RUN_ROOT", r"C:\tmp_zmf")).resolve()
SELECTIONS = (None, "selected", "backup", "rejected")
FILENAME = re.compile(r"^[A-Za-z0-9_-]+\.png$")


class ReviewError(ValueError):
    pass


def safe_run_dir(value):
    if not isinstance(value, str) or not value.strip():
        raise ReviewError("missing run_dir")
    path = Path(value).expanduser()
    ex.reject_symlink_components(path)
    path = path.resolve()
    try:
        path.relative_to(RUN_ROOT.resolve())
    except ValueError as exc:
        raise ReviewError("run_dir must be inside ZMF_V2_RUN_ROOT") from exc
    if path == RUN_ROOT.resolve():
        raise ReviewError("run_dir must be a run directory")
    return path


def _read_ledger(run_dir):
    try:
        path = ex.safe_path(run_dir / "ledger.json", run_dir, must_exist=True)
        rows = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError, ex.ExperimentError) as exc:
        raise ReviewError("cannot read ledger.json") from exc
    if not isinstance(rows, list) or not rows:
        raise ReviewError("ledger.json must be a non-empty list")
    seen = set()
    seen_files = set()
    for row in rows:
        if not isinstance(row, dict):
            raise ReviewError("ledger row must be an object")
        ident = row.get("id")
        if not isinstance(ident, str) or not ident or ident in seen:
            raise ReviewError("ledger ids must be non-empty and unique")
        seen.add(ident)
        if row.get("status") not in ("submitting", "accepted", "done"):
            raise ReviewError("unsupported ledger status")
        stages = row.get("output_stages")
        if stages not in (["M1"], ["M2"], ["M1", "M2"]):
            raise ReviewError("unsupported output_stages")
        files = row.get("files", [])
        if not isinstance(files, list):
            raise ReviewError("ledger files must be a list")
        if row["status"] == "done" and len(files) != len(stages):
            raise ReviewError("completed ledger row is missing output files")
        if all(isinstance(item, dict) and isinstance(item.get("filename"), str) for item in files):
            if len({item["filename"] for item in files}) != len(files):
                raise ReviewError("ledger filenames must be unique")
        if all(isinstance(item, dict) for item in files):
            if sorted(str(item.get("stage")) for item in files) != sorted(stages):
                raise ReviewError("ledger file stages do not match output_stages")
        for item in files:
            if not isinstance(item, dict) or item.get("stage") not in stages:
                raise ReviewError("invalid ledger file stage")
            filename = item.get("filename")
            if not isinstance(filename, str) or not FILENAME.fullmatch(filename):
                raise ReviewError("invalid ledger filename")
            if filename in seen_files:
                raise ReviewError("ledger filenames must be globally unique")
            seen_files.add(filename)
            digest = item.get("sha256")
            if not isinstance(digest, str) or not re.fullmatch(r"[0-9a-f]{64}", digest):
                raise ReviewError("invalid ledger file hash")
        human = row.get("human_review", {})
        if not isinstance(human, dict) or human.get("selection") not in SELECTIONS:
            raise ReviewError("invalid human_review")
        selected = human.get("selected", False)
        if type(selected) is not bool or selected != (human.get("selection") == "selected"):
            raise ReviewError("human_review.selected must match selection")
    return rows


def _atomic_json(path, rows):
    fd, name = tempfile.mkstemp(dir=path.parent, prefix=".review-", suffix=".json")
    try:
        with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as handle:
            json.dump(rows, handle, ensure_ascii=False, indent=2)
            handle.write("\n")
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(name, path)
    finally:
        Path(name).unlink(missing_ok=True)


def _view(row, run_dir):
    files = row.get("files", [])
    item = files[0] if len(files) == 1 else {}
    filename = item.get("filename") if row["status"] == "done" else None
    human = row.get("human_review", {})
    query = "?run_dir=" + quote(str(run_dir)) + "&filename=" + quote(filename or "")
    return {
        "output_id": row["id"],
        "pair_id": row.get("pair_id") or row["id"],
        "variant": row.get("variant"),
        "status": row["status"],
        "stage": item.get("stage"),
        "filename": filename,
        "sha256": item.get("sha256") if filename else None,
        "image_url": "/api/v2/experiment-image" + query if filename else None,
        "source_asset_id": row.get("source_asset_id"),
        "parameters": row.get("parameters", {}),
        "fixed_parameters": row.get("fixed_parameters", {}),
        "human_selection": {
            "reviewer_type": "human",
            "selection": human.get("selection"),
            "selected": human.get("selected", False),
        },
    }


def _verified_output_data(run_dir, item):
    try:
        path = ex.safe_path(run_dir / item["filename"], run_dir, must_exist=True)
        data = ex.read_regular_file(path)
    except (KeyError, TypeError, ex.ExperimentError) as exc:
        raise ReviewError(str(exc)) from exc
    if hashlib.sha256(data).hexdigest() != item.get("sha256"):
        raise ReviewError("output image hash does not match ledger")
    return path, data


def _verified_output_path(run_dir, item):
    return _verified_output_data(run_dir, item)[0]


def load_run(run_dir):
    run_dir = safe_run_dir(run_dir)
    with ex.ledger_lock(run_dir):
        rows = _read_ledger(run_dir)
    return {"run_dir": str(run_dir), "outputs": [_view(row, run_dir) for row in rows]}


def save_selection(run_dir, output_id, selection):
    run_dir = safe_run_dir(run_dir)
    if selection not in SELECTIONS:
        raise ReviewError("selection must be selected, backup, rejected or null")
    with ex.ledger_lock(run_dir):
        rows = _read_ledger(run_dir)
        target = next((row for row in rows if row["id"] == output_id), None)
        if target is None:
            raise ReviewError("output_id not found")
        if target["status"] != "done" or len(target.get("files", [])) != 1:
            raise ReviewError("only completed outputs can be reviewed")
        item = target["files"][0]
        _verified_output_path(run_dir, item)
        human = dict(target.get("human_review", {}))
        human.update(reviewer_type="human", selection=selection, selected=selection == "selected")
        target["human_review"] = human
        _atomic_json(run_dir / "ledger.json", rows)
        return _view(target, run_dir)


def image_path(run_dir, filename):
    run_dir = safe_run_dir(run_dir)
    if not isinstance(filename, str) or not FILENAME.fullmatch(filename):
        raise ReviewError("invalid filename")
    with ex.ledger_lock(run_dir):
        rows = _read_ledger(run_dir)
        item = next((item for row in rows if row["status"] == "done" for item in row.get("files", [])
                     if item["filename"] == filename), None)
        if item is None:
            raise ReviewError("filename is not a completed ledger output")
        return _verified_output_path(run_dir, item)


def read_image(run_dir, filename):
    run_dir = safe_run_dir(run_dir)
    if not isinstance(filename, str) or not FILENAME.fullmatch(filename):
        raise ReviewError("invalid filename")
    with ex.ledger_lock(run_dir):
        rows = _read_ledger(run_dir)
        item = next((item for row in rows if row["status"] == "done" for item in row.get("files", [])
                     if item["filename"] == filename), None)
        if item is None:
            raise ReviewError("filename is not a completed ledger output")
        return _verified_output_data(run_dir, item)[1]
