# -*- coding: utf-8 -*-
import json
import os
from pathlib import Path
from urllib.parse import quote

import task_output

RUN_ROOT = Path(os.environ.get("ZMF_V2_RUN_ROOT", r"C:\tmp_zmf")).resolve()
SELECTIONS = (None, "selected", "backup", "rejected")


class ReviewError(ValueError):
    pass


def safe_run_dir(value):
    if not isinstance(value, str) or not value.strip():
        raise ReviewError("missing run_dir")
    path = Path(value).expanduser().resolve()
    root = RUN_ROOT.resolve()
    try:
        path.relative_to(root)
    except ValueError as exc:
        raise ReviewError("run_dir must be inside ZMF_V2_RUN_ROOT") from exc
    if path == root:
        raise ReviewError("run_dir must be a run directory")
    return path


def _read_list(path, key):
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        raise ReviewError(f"cannot read {path.name}") from exc
    if isinstance(value, list):
        return value, value
    if isinstance(value, dict) and isinstance(value.get(key), list):
        return value[key], value
    raise ReviewError(f"{path.name} must be a list or an object containing {key}")


def _atomic_json(path, value):
    temporary = path.with_suffix(path.suffix + ".reviewtmp")
    temporary.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    temporary.replace(path)


def load_run(run_dir):
    run_dir = safe_run_dir(run_dir)
    tasks, _ = _read_list(run_dir / "tasks.json", "tasks")
    outputs, _ = _read_list(run_dir / "outputs.json", "outputs")
    by_task = {}
    for task in tasks:
        task_output.validate_task(task)
        by_task[task["task_id"]] = task
    by_output_task = {}
    for output in outputs:
        task_output.validate_output(output)
        by_output_task.setdefault(output["task_id"], []).append(output)
    for task_id, task in by_task.items():
        task_output.validate_pair(task, by_output_task.get(task_id, []))
    rows = []
    for output in outputs:
        task = by_task[output["task_id"]]
        filename = output["filename"]
        rows.append({
            "output": output,
            "theme": task["creative"]["theme"],
            "recipe_id": task["creative"]["recipe_id"],
            "image_url": "/img/" + quote(filename) if filename else None,
        })
    return {"run_dir": str(run_dir), "tasks": tasks, "outputs": rows}


def save_selection(run_dir, output_id, selection):
    run_dir = safe_run_dir(run_dir)
    if selection not in SELECTIONS:
        raise ReviewError("selection must be selected, backup, rejected or null")
    outputs, container = _read_list(run_dir / "outputs.json", "outputs")
    target = None
    for output in outputs:
        task_output.validate_output(output)
        if output["output_id"] == output_id:
            target = output
            break
    if target is None:
        raise ReviewError("output_id not found")
    updated = []
    for output in outputs:
        if output["task_id"] == target["task_id"]:
            output["human_selection"] = {
                "reviewer_type": "human",
                "selection": selection,
                "selected": selection == "selected",
            }
            task_output.validate_output(output)
            updated.append(output)
    if len(updated) != 2 or {output["stage"] for output in updated} != {"M1", "M2"}:
        raise ReviewError("task group must contain exactly one M1 and one M2")
    _atomic_json(run_dir / "outputs.json", container)
    return updated
