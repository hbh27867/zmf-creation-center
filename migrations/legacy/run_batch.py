# -*- coding: utf-8 -*-
import argparse
import copy
import hashlib
import json
import os
import shutil
import struct
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent
CATALOG = Path(os.environ.get("ZMF_CATALOG", str(ROOT / "catalog.json")))
AUDIT = Path(os.environ.get("ZMF_AUDIT", str(ROOT / "input_audit.json")))
GRAPH = ROOT / "api_graph_mj45_v2_1mp.json"
LEDGER = ROOT / "ledger.json"
STATE = ROOT / "run_state.json"
STOP_FILE = ROOT / "STOP"
FINAL = ROOT / "run_summary.json"
OUT = Path("C:/Users/hello Teng/3D Objects/ComfyUI-aki-v3-IntelArc_20261031/ComfyUI-aki-v3-IntelArc/ComfyUI/output")
COMFY = "http://127.0.0.1:8188"
EXPECTED_GRAPH_SHA256 = "78992238130316f39bbbe70170e58e8f3072dfe13b13e1eb9bfbafb982cc83fd"
CLIENT_ID = "zmf-mj45-v2-daily-20261127"
MAX_GROUPS = 440
MAX_TASK_SECONDS = 1800
EXPECTED_DIMENSIONS = {"M1": (1360, 768), "M2": (2040, 1152)}


def now_iso():
    return datetime.now().astimezone().isoformat(timespec="seconds")


def load_json(path, default):
    path = Path(path)
    return json.loads(path.read_text(encoding="utf-8")) if path.exists() else default


def atomic_json(path, data):
    path = Path(path)
    tmp = path.with_name(path.name + ".%d.%d.tmp" % (os.getpid(), time.time_ns()))
    payload = json.dumps(data, ensure_ascii=False, indent=2) + "\n"
    tmp.write_text(payload, encoding="utf-8")
    last_error = None
    for _ in range(40):
        try:
            tmp.replace(path)
            return
        except PermissionError as exc:
            last_error = exc
            time.sleep(0.25)
    tmp.unlink(missing_ok=True)
    raise last_error


def sha256_text(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def sha256_file(path):
    digest = hashlib.sha256()
    with Path(path).open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def api(path, data=None, timeout=30):
    body = None if data is None else json.dumps(data, ensure_ascii=False).encode("utf-8")
    request = urllib.request.Request(COMFY + path, data=body, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            raw = response.read().decode("utf-8")
            return response.status, json.loads(raw) if raw else {}
    except urllib.error.HTTPError as exc:
        raw = exc.read().decode("utf-8", "replace")
        try:
            payload = json.loads(raw)
        except ValueError:
            payload = {"raw": raw}
        return exc.code, payload


def valid_png(path, expected=None):
    try:
        path = Path(path)
        if not path.is_file() or path.stat().st_size < 1024:
            return False
        with path.open("rb") as handle:
            header = handle.read(24)
        if len(header) < 24 or header[:8] != b"\x89PNG\r\n\x1a\n" or header[12:16] != b"IHDR":
            return False
        dimensions = struct.unpack(">II", header[16:24])
        return expected is None or dimensions == expected
    except OSError:
        return False


def output_files(tag):
    result = {}
    for mode in ("M1", "M2"):
        pattern = "ZMF_DAILY_20261127_%s_%s*.png" % (tag, mode)
        result[mode] = sorted(OUT.glob(pattern))
    return result


def valid_pair(files):
    for mode in ("M1", "M2"):
        paths = files.get(mode, [])
        if len(paths) != 1 or not valid_png(paths[0], EXPECTED_DIMENSIONS[mode]):
            return False
    return True


def history_result(prompt_id):
    status, history = api("/history/" + urllib.parse.quote(str(prompt_id)), timeout=30)
    if status != 200 or str(prompt_id) not in history:
        return None
    entry = history[str(prompt_id)]
    names = [image.get("filename") for node in entry.get("outputs", {}).values()
             for image in node.get("images", []) if image.get("type") == "output"]
    return {
        "status_str": entry.get("status", {}).get("status_str"),
        "completed": bool(entry.get("status", {}).get("completed")),
        "messages": entry.get("status", {}).get("messages"),
        "files": names,
    }


def reconcile(tag):
    status, history = api("/history?max_items=100", timeout=30)
    prompt_id = None
    if status == 200:
        for candidate, entry in history.items():
            names = [image.get("filename") for node in entry.get("outputs", {}).values()
                     for image in node.get("images", []) if image.get("type") == "output"]
            if any(name and name.startswith("ZMF_DAILY_20261127_%s_M" % tag) for name in names):
                prompt_id = candidate
                break
    return prompt_id, output_files(tag)


def archive_partial(row):
    tag = row.get("tag") or ("T%03d" % row["index"])
    files = output_files(tag)
    archived = []
    for paths in files.values():
        for path in paths:
            if not path.is_file():
                continue
            target_dir = ROOT / "partials" / tag / datetime.now().strftime("%Y%m%d_%H%M%S")
            target_dir.mkdir(parents=True, exist_ok=True)
            target = target_dir / path.name
            if target.exists():
                target = target.with_name(path.stem + "_%d.png" % time.time_ns())
            shutil.move(str(path), str(target))
            archived.append(str(target))
    if archived:
        row.setdefault("archived_partials", []).extend(archived)
    return archived


def validate_inputs():
    items = load_json(CATALOG, [])
    audit = load_json(AUDIT, {})
    if not isinstance(items, list) or not 1 <= len(items) <= MAX_GROUPS:
        raise RuntimeError("daily catalog must contain 1 to 440 groups")
    expected_groups = len(items)
    if audit.get("status") != "PASS" or audit.get("excluded_matches") != []:
        raise RuntimeError("input audit failed")
    if hashlib.sha256(GRAPH.read_bytes()).hexdigest() != EXPECTED_GRAPH_SHA256:
        raise RuntimeError("daily graph hash changed")
    graph = json.loads(GRAPH.read_text(encoding="utf-8"))
    if graph["19"]["inputs"] != {"aspect_ratio": "16:9 (Widescreen)", "megapixels": 1.0, "multiple": 16}:
        raise RuntimeError("node 19 changed")
    if graph["415"]["inputs"] != {"value": False} or graph["417"]["inputs"] != {"value": 0.8}:
        raise RuntimeError("dual-sampling switches changed")
    for node in ("76", "16", "276", "437", "407"):
        if node not in graph:
            raise RuntimeError("required graph node missing: " + node)
    if len({item["key"] for item in items}) != expected_groups or len({item["seed"] for item in items}) != expected_groups:
        raise RuntimeError("catalog key or seed not unique")
    if len({item["sha256"] for item in items}) != expected_groups:
        raise RuntimeError("catalog prompt hash not unique")
    for item in items:
        if sha256_text(item["prompt"]) != item["sha256"]:
            raise RuntimeError("prompt hash mismatch: " + item["key"])
        if item["tag"] != "T%03d" % item["index"]:
            raise RuntimeError("tag mismatch: " + item["key"])
    return items, graph


def ensure_state(items):
    state = load_json(STATE, {})
    if not state:
        epoch = time.time()
        state = {
            "status": "running",
            "started_at": now_iso(),
            "started_epoch": epoch,
            "deadline_epoch": epoch + 12 * 3600,
            "deadline_at": datetime.fromtimestamp(epoch + 12 * 3600).astimezone().isoformat(timespec="seconds"),
            "client_id": CLIENT_ID,
            "catalog_count": len(items),
            "cap": MAX_GROUPS,
        }
        atomic_json(STATE, state)
    state["catalog_count"] = len(items)
    state["cap"] = MAX_GROUPS
    if state.get("status") != "running":
        state["status"] = "running"
        state["resumed_at"] = now_iso()
    return state


def update_state(state, ledger, **extra):
    counts = {}
    for row in ledger:
        status = row.get("status", "unknown")
        counts[status] = counts.get(status, 0) + 1
    state.update({
        "heartbeat_at": now_iso(),
        "completed": counts.get("complete", 0),
        "ledger_rows": len(ledger),
        "unsubmitted": max(0, len(load_json(CATALOG, [])) - len(ledger)),
        "counts": counts,
        **extra,
    })
    atomic_json(STATE, state)


def queue_idle():
    status, queue = api("/queue", timeout=20)
    return status == 200 and not queue.get("queue_running") and not queue.get("queue_pending"), queue


def finish_row(row, prompt_id, files, history=None, reconciled=False):
    row["prompt_id"] = prompt_id
    row["files"] = [str(path) for path in files["M1"] + files["M2"]]
    if history:
        row["history_files"] = history.get("files")
    row["completed_at"] = now_iso()
    if valid_pair(files):
        row["status"] = "complete"
        row["dimensions"] = {
            "M1": list(EXPECTED_DIMENSIONS["M1"]),
            "M2": list(EXPECTED_DIMENSIONS["M2"]),
        }
        row["output_sha256"] = {}
        row["output_bytes"] = {}
        for mode in ("M1", "M2"):
            path = files[mode][0]
            row["output_sha256"][mode] = sha256_file(path)
            row["output_bytes"][mode] = path.stat().st_size
        row["reconciled"] = bool(reconciled)
    else:
        row["status"] = "incomplete"
        row["error"] = "missing, duplicate, corrupt, or wrong-dimension output"


def make_summary(items, ledger, state, stop_reason):
    counts = {}
    for row in ledger:
        status = row.get("status", "unknown")
        counts[status] = counts.get(status, 0) + 1
    complete = [row for row in ledger if row.get("status") == "complete"]
    interrupted = [row for row in ledger if row.get("status") in ("submitting", "running", "uncertain", "incomplete")]
    unsubmitted = [item for item in items if item["key"] not in {row.get("key") for row in ledger}]
    hashes = []
    for row in complete:
        hashes.extend(row.get("output_sha256", {}).values())
    return {
        "status": "complete" if len(complete) == len(items) else "stopped",
        "stop_reason": stop_reason,
        "finished_at": now_iso(),
        "started_at": state.get("started_at"),
        "deadline_at": state.get("deadline_at"),
        "client_id": CLIENT_ID,
        "graph_sha256": EXPECTED_GRAPH_SHA256,
        "catalog_groups": len(items),
        "completed_groups": len(complete),
        "m1_pngs": len([row for row in complete if "M1" in row.get("output_sha256", {})]),
        "m2_pngs": len([row for row in complete if "M2" in row.get("output_sha256", {})]),
        "dimensions": EXPECTED_DIMENSIONS,
        "unique_prompt_hashes": len({row.get("sha256") for row in ledger}),
        "unique_output_hashes": len(set(hashes)),
        "duplicate_output_hashes": len(hashes) - len(set(hashes)),
        "counts": counts,
        "failed_groups": [row.get("key") for row in ledger if row.get("status") == "failed"],
        "interrupted_groups": [row.get("key") for row in interrupted],
        "unsubmitted_groups": [item["key"] for item in unsubmitted],
        "completed_tags": [row.get("tag") for row in complete],
        "wallpaper_candidates_pending_visual_review": [row.get("tag") for row in complete],
    }


def run(limit=None):
    items, template = validate_inputs()
    state = ensure_state(items)
    ledger = load_json(LEDGER, [])
    by_key = {row.get("key"): row for row in ledger}
    pending_items = [item for item in items if not (
        by_key.get(item.get("key"), {}).get("status") == "complete"
    )]
    if limit is not None:
        pending_items = pending_items[:limit]
    stop_reason = "unknown"
    print("daily_start", now_iso(), "catalog", len(items), "pending", len(pending_items), "ledger", len(ledger), "deadline", state.get("deadline_at"), flush=True)
    try:
        for item in pending_items:
            existing = by_key.get(item["key"])
            if existing and existing.get("status") == "complete":
                print("skip_complete", item["index"], item["key"], flush=True)
                continue
            if STOP_FILE.exists():
                stop_reason = "stop_file"
                break
            if time.time() >= state["deadline_epoch"]:
                stop_reason = "deadline"
                break
            if len([row for row in ledger if row.get("status") == "complete"]) >= MAX_GROUPS:
                stop_reason = "cap"
                break
            idle, queue = queue_idle()
            if not idle:
                stop_reason = "queue_not_idle"
                print("queue_not_idle", queue, flush=True)
                break
            retry_history = {}
            if existing:
                row = existing
                row["status"] = "reconciling"
                row["last_resume_at"] = now_iso()
                atomic_json(LEDGER, ledger)
                prompt_id = row.get("prompt_id")
                history = history_result(prompt_id) if prompt_id else None
                files = output_files(row["tag"])
                if history and history.get("completed"):
                    finish_row(row, prompt_id, files, history, reconciled=True)
                    atomic_json(LEDGER, ledger)
                    if row["status"] == "complete":
                        print("reconciled_complete", item["index"], item["key"], flush=True)
                        continue
                if not prompt_id:
                    prompt_id, files = reconcile(row["tag"])
                    row["prompt_id"] = prompt_id
                if prompt_id:
                    if not history or history.get("status_str") != "error":
                        row["status"] = "uncertain"
                        row["error"] = "existing submission is not complete; refusing blind retry"
                        atomic_json(LEDGER, ledger)
                        print("stop_unresolved_receipt", item["index"], item["key"], prompt_id, flush=True)
                        stop_reason = "unresolved_receipt"
                        break
                archived = archive_partial(row)
                retry_history = {
                    "retry_of_prompt_id": row.get("prompt_id"),
                    "archived_partials": row.get("archived_partials", []),
                    "reconcile_attempted_at": now_iso(),
                }
                ledger.remove(row)
                by_key.pop(item["key"], None)
                if archived:
                    print("archived_partials", item["index"], len(archived), flush=True)
            graph = copy.deepcopy(template)
            graph["76"]["inputs"]["value"] = item["prompt"]
            graph["16"]["inputs"]["seed"] = item["seed"]
            graph["276"]["inputs"]["noise_seed"] = item["seed"]
            graph["437"]["inputs"]["filename_prefix"] = "ZMF_DAILY_20261127_%s_M1" % item["tag"]
            graph["407"]["inputs"]["filename_prefix"] = "ZMF_DAILY_20261127_%s_M2" % item["tag"]
            row = {
                "index": item["index"], "key": item["key"], "title": item.get("title", ""),
                "series": item.get("series", ""), "prompt": item["prompt"], "sha256": item["sha256"],
                "seed": item["seed"], "tag": item["tag"], "submitted_at": now_iso(),
                "prompt_id": None, "status": "submitting", "files": [],
                **retry_history,
            }
            ledger.append(row)
            by_key[item["key"]] = row
            atomic_json(LEDGER, ledger)
            update_state(state, ledger)
            try:
                status, response = api("/prompt", {"prompt": graph, "client_id": CLIENT_ID}, timeout=60)
            except Exception as exc:
                row["status"] = "uncertain"
                row["error"] = repr(exc)
                prompt_id, files = reconcile(item["tag"])
                row["prompt_id"] = prompt_id
                if prompt_id and valid_pair(files):
                    finish_row(row, prompt_id, files, reconciled=True)
                atomic_json(LEDGER, ledger)
                print("submission_uncertain", item["index"], item["key"], repr(exc), row["status"], flush=True)
                stop_reason = "submission_uncertain"
                break
            row["http_status"] = status
            row["response"] = response
            if status != 200 or not response.get("prompt_id"):
                row["status"] = "failed"
                row["failed_at"] = now_iso()
                atomic_json(LEDGER, ledger)
                print("submission_failed", item["index"], item["key"], status, response, flush=True)
                stop_reason = "submission_failed"
                break
            prompt_id = response["prompt_id"]
            row["prompt_id"] = prompt_id
            row["status"] = "running"
            row["node_errors"] = response.get("node_errors")
            atomic_json(LEDGER, ledger)
            update_state(state, ledger, current_tag=item["tag"], current_prompt_id=prompt_id)
            print("submitted", item["index"], item["key"], prompt_id, "seed", item["seed"], flush=True)
            started = time.time()
            poll_failures = 0
            last_state = None
            while time.time() - started < MAX_TASK_SECONDS:
                try:
                    history = history_result(prompt_id)
                    poll_failures = 0
                except Exception as exc:
                    history = None
                    poll_failures += 1
                    if poll_failures >= 6:
                        row["status"] = "uncertain"
                        row["error"] = "ComfyUI unreachable during polling: %r" % exc
                        atomic_json(LEDGER, ledger)
                        print("service_unreachable", item["index"], item["key"], repr(exc), flush=True)
                        break
                if history:
                    task_state = history["status_str"]
                    if task_state != last_state:
                        print("task_state", item["index"], task_state, flush=True)
                        last_state = task_state
                    if history["completed"] or task_state == "success":
                        deadline = time.time() + 60
                        while time.time() < deadline:
                            files = output_files(item["tag"])
                            if valid_pair(files):
                                break
                            time.sleep(2)
                        finish_row(row, prompt_id, files, history)
                        atomic_json(LEDGER, ledger)
                        print("task_complete", item["index"], row["status"], len(files["M1"]) + len(files["M2"]), flush=True)
                        break
                    if task_state == "error":
                        row["status"] = "failed"
                        row["messages"] = history.get("messages")
                        row["failed_at"] = now_iso()
                        atomic_json(LEDGER, ledger)
                        print("task_error", item["index"], item["key"], history.get("messages"), flush=True)
                        break
                time.sleep(5)
            else:
                row["status"] = "uncertain"
                row["error"] = "task timeout after %ss" % MAX_TASK_SECONDS
                prompt_id2, files = reconcile(item["tag"])
                row["prompt_id"] = prompt_id2 or prompt_id
                if valid_pair(files):
                    finish_row(row, row["prompt_id"], files, reconciled=True)
                atomic_json(LEDGER, ledger)
                print("task_timeout", item["index"], item["key"], row["status"], flush=True)
            completed = len([entry for entry in ledger if entry.get("status") == "complete"])
            update_state(state, ledger, current_tag=None, current_prompt_id=None, completed=completed)
            if completed % 10 == 0 and completed:
                print("milestone", completed, "complete", flush=True)
            if row["status"] != "complete":
                stop_reason = "group_" + row["status"]
                break
        else:
            if len(ledger) >= MAX_GROUPS and all(row.get("status") == "complete" for row in ledger):
                stop_reason = "cap"
            elif time.time() >= state["deadline_epoch"]:
                stop_reason = "deadline"
            else:
                stop_reason = "catalog_finished"
    finally:
        summary = make_summary(items, ledger, state, stop_reason)
        state["status"] = summary["status"]
        state["stop_reason"] = stop_reason
        update_state(state, ledger, status=summary["status"], stop_reason=stop_reason, current_tag=None, current_prompt_id=None)
        atomic_json(FINAL, summary)
        print("daily_end", now_iso(), json.dumps(summary, ensure_ascii=False), flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--limit", type=int)
    args = parser.parse_args()
    run(args.limit)


if __name__ == "__main__":
    main()
