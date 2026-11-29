# -*- coding: utf-8 -*-
import argparse
from collections import Counter
from datetime import datetime
import hashlib
import json
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import experiment_v2 as ex

PLAN_DIR = ROOT / "evidence/v2_candidate/experiment_plans"
PLAN_ORDER = ("X1", "X7", "X4", "X2", "X3", "X6", "Y_PROBE")


def summarize_plan(run_root, name):
    run_dir = Path(run_root) / name
    plan = ex.read_json(PLAN_DIR / (name + ".json"))
    ledger_path = ex.safe_path(run_dir / "ledger.json", run_dir)
    rows = ex.read_json(ledger_path) if ledger_path.exists() else []
    if not isinstance(rows, list):
        raise ValueError(name + " ledger must be a list")
    statuses = Counter()
    selections = Counter()
    pairs = {}
    total_bytes = 0
    verified_done_outputs = 0
    invalid_done_rows = 0
    all_rows_verified = bool(rows)
    filename_counts = Counter()
    for row in rows:
        if isinstance(row, dict) and isinstance(row.get("files"), list):
            for item in row["files"]:
                if isinstance(item, dict) and isinstance(item.get("filename"), str):
                    filename_counts[item["filename"]] += 1
    for row in rows:
        if not isinstance(row, dict) or not isinstance(row.get("id"), str):
            raise ValueError(name + " ledger row is invalid")
        status = row.get("status")
        stages = row.get("output_stages")
        if status not in ("submitting", "accepted", "done") or stages not in (["M1"], ["M2"], ["M1", "M2"]):
            raise ValueError(name + " ledger status or output_stages is invalid")
        statuses[status] += 1
        human = row.get("human_review", {})
        selection = human.get("selection") if isinstance(human, dict) else None
        if selection not in (None, "selected", "backup", "rejected"):
            raise ValueError(name + " ledger human selection is invalid")
        pair_id = row.get("pair_id") or row["id"]
        declared_files = row.get("files", [])
        if not isinstance(declared_files, list):
            raise ValueError(name + " ledger files must be a list")
        files = []
        for item in declared_files:
            if not isinstance(item, dict) or item.get("stage") not in stages:
                raise ValueError(name + " ledger file stage is invalid")
            filename = item.get("filename")
            if not isinstance(filename, str) or not ex.OUTPUT_FILENAME.fullmatch(filename):
                raise ValueError(name + " ledger filename is invalid")
            path = ex.safe_path(run_dir / filename, run_dir)
            try:
                data = ex.read_regular_file(path)
            except ex.ExperimentError:
                data = None
            exists = data is not None
            actual = hashlib.sha256(data).hexdigest() if exists else None
            hash_ok = exists and actual == item.get("sha256")
            size = len(data) if exists else 0
            files.append({
                "stage": item.get("stage"),
                "filename": filename,
                "sha256": item.get("sha256"),
                "bytes": size,
                "exists": exists,
                "hash_ok": hash_ok,
            })
        row_verified = status == "done" and len(files) == len(stages) and (
            sorted(item["stage"] for item in files) == sorted(stages)) and (
            len({item["filename"] for item in files}) == len(files)) and all(
                item["hash_ok"] and filename_counts[item["filename"]] == 1 for item in files)
        if status == "done" and not row_verified:
            invalid_done_rows += 1
        if row_verified:
            verified_done_outputs += len(stages)
            total_bytes += sum(item["bytes"] for item in files)
            selections[selection or "none"] += 1
        all_rows_verified = all_rows_verified and row_verified
        pairs.setdefault(pair_id, []).append({
            "id": row["id"],
            "variant": row.get("variant"),
            "status": status,
            "selection": selection,
            "verified_done": row_verified,
            "files": files,
        })
    return {
        "id": name,
        "planned_outputs": plan["output_count"],
        "ledger_rows": len(rows),
        "done_outputs": verified_done_outputs,
        "raw_done_rows": statuses["done"],
        "invalid_done_rows": invalid_done_rows,
        "status_counts": dict(statuses),
        "selection_counts": dict(selections),
        "completed_bytes": total_bytes,
        "all_completed_files_verified": all_rows_verified,
        "pairs": [{"pair_id": pair_id, "arms": arms} for pair_id, arms in pairs.items()],
    }


def summarize(run_root):
    run_root = Path(run_root)
    plans = [summarize_plan(run_root, name) for name in PLAN_ORDER]
    state_path = run_root / "night_state.json"
    return {
        "schema_version": "1.0",
        "generated_at": datetime.now().astimezone().isoformat(timespec="seconds"),
        "run_root": str(run_root.resolve()),
        "night_state": ex.read_json(state_path) if state_path.exists() else None,
        "totals": {
            "planned_outputs": sum(plan["planned_outputs"] for plan in plans),
            "ledger_rows": sum(plan["ledger_rows"] for plan in plans),
            "done_outputs": sum(plan["done_outputs"] for plan in plans),
            "selected": sum(plan["selection_counts"].get("selected", 0) for plan in plans),
            "backup": sum(plan["selection_counts"].get("backup", 0) for plan in plans),
            "rejected": sum(plan["selection_counts"].get("rejected", 0) for plan in plans),
            "unreviewed": sum(plan["selection_counts"].get("none", 0) for plan in plans),
            "completed_bytes": sum(plan["completed_bytes"] for plan in plans),
        },
        "plans": plans,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("run_root", type=Path)
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    report = summarize(args.run_root)
    if args.output:
        ex.atomic_json(args.output, report)
    print(json.dumps(report, ensure_ascii=False))


if __name__ == "__main__":
    main()
