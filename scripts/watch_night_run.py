# -*- coding: utf-8 -*-
import argparse
from datetime import datetime
import json
import os
from pathlib import Path
import sys
import time
import traceback

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import experiment_v2 as ex
import night_experiment_control as ctl

PLAN_ORDER = ("X1", "X7", "X4", "X2", "X3", "X6", "Y_PROBE")


def emit(event, **fields):
    payload = {"at": datetime.now().astimezone().isoformat(timespec="seconds"), "event": event, **fields}
    print(json.dumps(payload, ensure_ascii=False), flush=True)


def snapshot():
    status = ctl.status()
    plans = []
    for plan in status.get("plans", []):
        plans.append({key: plan.get(key) for key in (
            "id", "planned_outputs", "done_outputs", "accepted_outputs", "submitting_rows", "ledger")})
    return {
        "controller": status.get("controller"),
        "queue": status.get("queue"),
        "run": status.get("run"),
        "totals": status.get("totals"),
        "plans": plans,
        "log_tail": status.get("log_tail", "")[-2000:],
    }


def ledger_rows(path):
    try:
        rows = ex.read_json(path)
        return rows if isinstance(rows, list) else []
    except (OSError, ValueError, ex.ExperimentError):
        return []


def safe_to_resume(state):
    if state["controller"].get("stop_requested"):
        return False, "stop_requested"
    run = state.get("run") or {}
    if run.get("status") == "completed":
        return False, "completed"
    try:
        if ex.remaining_seconds(ex.parse_deadline(run.get("deadline_at"))) <= 0:
            return False, "deadline_reached"
    except ex.ExperimentError:
        return False, "invalid_deadline"
    if state["totals"].get("done_outputs", 0) >= state["totals"].get("planned_outputs", 406):
        return False, "output_cap_reached"
    for plan in state["plans"]:
        rows = ledger_rows(plan["ledger"])
        if any(isinstance(row, dict) and row.get("status") == "submitting" for row in rows):
            return False, "ambiguous_submitting_row:" + plan["id"]
    return True, ""


def recover_accepted(state):
    run = state.get("run") or {}
    deadline = run.get("deadline_at")
    recovered = 0
    for plan in state["plans"]:
        rows = ledger_rows(plan["ledger"])
        if any(isinstance(row, dict) and row.get("status") == "accepted" for row in rows):
            ex.recover_existing(Path(plan["ledger"]).parent, "http://127.0.0.1:8188", deadline)
            recovered += 1
    return recovered


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--interval", type=int, default=20)
    parser.add_argument("--max-auto-resumes", type=int, default=5)
    parser.add_argument("--stall-seconds", type=int, default=1200)
    args = parser.parse_args()
    if not 5 <= args.interval <= 300 or not 0 <= args.max_auto_resumes <= 20 or args.stall_seconds < 300:
        parser.error("invalid watchdog limits")

    state_path = Path(r"C:\tmp_zmf\zmf_v2_night_watchdog_state.json")
    log_path = Path(r"C:\tmp_zmf\zmf_v2_night_watchdog.log")
    auto_resumes = 0
    error_counts = {}
    last_done = -1
    last_progress_at = time.monotonic()
    last_milestone = -1
    last_active = None
    last_queue = None
    backoff_until = 0.0

    emit("watchdog_started", interval=args.interval, max_auto_resumes=args.max_auto_resumes,
         stall_seconds=args.stall_seconds)
    while True:
        try:
            state = snapshot()
            done = state["totals"].get("done_outputs", 0)
            active = bool(state["controller"].get("active"))
            queue = state["queue"]
            queue_key = (queue.get("reachable"), queue.get("running"), queue.get("pending"))
            now = time.monotonic()
            if done > last_done:
                last_done = done
                last_progress_at = now
            milestone = done // 10
            if milestone > last_milestone:
                last_milestone = milestone
                emit("progress", done=done, planned=state["totals"].get("planned_outputs"),
                     percent=state["totals"].get("progress_percent"), active=active, queue=queue)
            if active != last_active or queue_key != last_queue:
                emit("state_change", active=active, controller_status=state["controller"].get("status"),
                     pid=state["controller"].get("pid"), queue=queue, done=done)
                last_active = active
                last_queue = queue_key

            ex.atomic_json(state_path, state)
            with log_path.open("a", encoding="utf-8") as handle:
                handle.write(json.dumps({"at": datetime.now().astimezone().isoformat(timespec="seconds"),
                                         "done": done, "active": active, "queue": queue,
                                         "run_status": (state.get("run") or {}).get("status")},
                                        ensure_ascii=False) + "\n")

            run = state.get("run") or {}
            if state["controller"].get("stop_requested"):
                emit("stop_requested", done=done)
                return 0
            if run.get("status") == "completed":
                emit("completed", done=done)
                return 0
            try:
                if ex.remaining_seconds(ex.parse_deadline(run.get("deadline_at"))) <= 0:
                    emit("deadline_reached", done=done)
                    return 0
            except ex.ExperimentError:
                emit("invalid_deadline", done=done, run=run)
                return 2

            if active:
                if queue.get("reachable") and queue.get("running") == 0 and queue.get("pending") == 0:
                    if now - last_progress_at >= args.stall_seconds:
                        emit("stall_detected", done=done, idle_seconds=int(now - last_progress_at),
                             pid=state["controller"].get("pid"), log_tail=state.get("log_tail"))
                        last_progress_at = now
                time.sleep(args.interval)
                continue

            allowed, reason = safe_to_resume(state)
            if not allowed:
                emit("not_resumable", reason=reason, done=done, run=run,
                     submitting=[p["id"] for p in state["plans"] if p.get("submitting_rows")])
                return 3

            if not queue.get("reachable") or queue.get("running") or queue.get("pending"):
                emit("waiting_for_comfy", queue=queue, done=done)
                time.sleep(args.interval)
                continue

            if time.monotonic() < backoff_until:
                time.sleep(args.interval)
                continue

            error = run.get("error") or {}
            signature = str(error.get("type", "")) + ":" + str(error.get("message", ""))
            error_counts[signature] = error_counts.get(signature, 0) + 1
            if error_counts[signature] >= 3:
                emit("persistent_failure", signature=signature, attempts=error_counts[signature],
                     done=done, log_tail=state.get("log_tail"))
                return 4
            if auto_resumes >= args.max_auto_resumes:
                emit("auto_resume_limit", limit=args.max_auto_resumes, done=done, run=run)
                return 5

            try:
                recovered = recover_accepted(state)
            except Exception as exc:
                emit("recovery_failed", error_type=type(exc).__name__, message=str(exc), done=done)
                backoff_until = time.monotonic() + 60
                time.sleep(args.interval)
                continue

            auto_resumes += 1
            emit("auto_resume", attempt=auto_resumes, recovered_plans=recovered, done=done,
                 previous_error=error, deadline_at=run.get("deadline_at"))
            resumed = ctl.start(confirm=True)
            emit("auto_resume_started", attempt=auto_resumes,
                 controller=resumed.get("controller"), queue=resumed.get("queue"))
            backoff_until = time.monotonic() + 30
            last_progress_at = time.monotonic()
        except Exception as exc:
            emit("watchdog_error", error_type=type(exc).__name__, message=str(exc),
                 traceback=traceback.format_exc(limit=3))
            time.sleep(args.interval)


if __name__ == "__main__":
    raise SystemExit(main())
