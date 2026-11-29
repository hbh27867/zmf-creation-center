# -*- coding: utf-8 -*-
import argparse
from datetime import datetime, timedelta, timezone
import json
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import experiment_v2 as ex

PLAN_DIR = ROOT / "evidence/v2_candidate/experiment_plans"
PLAN_ORDER = ("X1", "X7", "X4", "X2", "X3", "X6", "Y_PROBE")


def load_plans(plan_dir=PLAN_DIR):
    plans = []
    for name in PLAN_ORDER:
        plan = ex.read_json(Path(plan_dir) / (name + ".json"))
        ex.validate_plan(plan)
        plans.append(plan)
    return plans


def execute_plans(plans, output_root, comfy, max_outputs, hours, require_confirmation):
    if not require_confirmation:
        raise ex.ExperimentError("真实执行必须显式确认")
    if type(max_outputs) is not int or not 1 <= max_outputs <= 1000 or not 0 < hours <= 12:
        raise ex.ExperimentError("输出数须为 1–1000，时长须大于 0 且不超过 12 小时")
    output_root = Path(output_root)
    if ex._is_link(output_root):
        raise ex.ExperimentError("输出目录不能是符号链接或 junction")
    with ex.global_execution_lock(), ex.execution_lock(output_root):
        state_path = ex.safe_path(output_root / "night_state.json", output_root)
        plan_order = [plan["experiment_id"] for plan in plans]
        previous = ex.read_json(state_path) if state_path.exists() else None
        if previous is not None:
            if previous.get("schema_version") != "1.0" or previous.get("plan_order") != plan_order:
                raise ex.ExperimentError("夜跑状态与计划顺序不一致，拒绝恢复")
            if previous.get("max_outputs") != max_outputs:
                raise ex.ExperimentError("恢复不得改变全局输出上限")
            ex.parse_deadline(previous.get("deadline_at"))
            state = previous
            state["status"] = "running"
            state.pop("finished_at", None)
            state.pop("error", None)
            state.pop("current_plan", None)
        else:
            now = datetime.now(timezone.utc)
            state = {
                "schema_version": "1.0",
                "started_at": now.isoformat(timespec="seconds"),
                "deadline_at": (now + timedelta(hours=hours)).isoformat(timespec="seconds"),
                "status": "running",
                "plan_order": plan_order,
                "max_outputs": max_outputs,
                "submitted_outputs": 0,
                "plans": [],
            }
        deadline = ex.parse_deadline(state["deadline_at"])
        plan_records = {row["id"]: row for row in state.get("plans", [])}
        totals = {}
        for plan in plans:
            ident = plan["experiment_id"]
            actual = ex.plan_submitted_outputs(output_root / ident)
            totals[ident] = max(actual, plan_records.get(ident, {}).get("submitted_outputs", 0))
        submitted_floor = state.get("submitted_outputs", 0)
        if type(submitted_floor) is not int or submitted_floor < 0:
            raise ex.ExperimentError("夜跑状态 submitted_outputs 无效")
        state["submitted_outputs"] = max(submitted_floor, sum(totals.values()))
        stopped_reason = "completed"
        current_plan = None
        try:
            for plan in plans:
                current_plan = plan["experiment_id"]
                if ex.stop_requested():
                    stopped_reason = "stopped"
                    break
                if ex.remaining_seconds(deadline) <= 0:
                    stopped_reason = "deadline_reached"
                    break
                if state["submitted_outputs"] >= max_outputs:
                    stopped_reason = "output_cap_reached"
                    for recovery_plan in plans:
                        current_plan = recovery_plan["experiment_id"]
                        result = ex.recover_existing(
                            output_root / current_plan,
                            comfy,
                            state["deadline_at"],
                            global_lock_held=True,
                        )
                        totals[current_plan] = max(
                            totals.get(current_plan, 0),
                            result["ledger_submitted_outputs"],
                        )
                        state["submitted_outputs"] = max(submitted_floor, sum(totals.values()))
                        plan_records[current_plan] = {
                            "id": current_plan,
                            "submitted_outputs": totals[current_plan],
                            "ledger": result["ledger"],
                        }
                        state["plans"] = list(plan_records.values())
                        ex.atomic_json(state_path, state)
                    break
                before = totals.get(current_plan, 0)
                result = ex.execute(
                    plan,
                    output_root / current_plan,
                    comfy,
                    max_outputs - state["submitted_outputs"],
                    hours,
                    True,
                    deadline_at=state["deadline_at"],
                    global_lock_held=True,
                )
                ledger_path = output_root / current_plan / "ledger.json"
                after = ex.plan_submitted_outputs(output_root / current_plan) if ledger_path.exists() else (
                    before + result["submitted_outputs"])
                totals[current_plan] = max(before, after, result.get("ledger_submitted_outputs", 0))
                state["submitted_outputs"] = max(submitted_floor, sum(totals.values()))
                plan_records[current_plan] = {
                    "id": current_plan,
                    "submitted_outputs": totals[current_plan],
                    "ledger": result["ledger"],
                }
                state["plans"] = list(plan_records.values())
                ex.atomic_json(state_path, state)
                if result.get("stop_reason"):
                    stopped_reason = result["stop_reason"]
                    break
            state["status"] = stopped_reason
            state["finished_at"] = datetime.now().astimezone().isoformat(timespec="seconds")
            ex.atomic_json(state_path, state)
        except Exception as exc:
            if current_plan is not None:
                try:
                    totals[current_plan] = max(
                        totals.get(current_plan, 0),
                        ex.plan_submitted_outputs(output_root / current_plan),
                    )
                    state["submitted_outputs"] = max(submitted_floor, sum(totals.values()))
                except Exception:
                    pass
            state["status"] = "failed"
            state["current_plan"] = current_plan
            state["error"] = {"type": type(exc).__name__, "message": str(exc)}
            state["finished_at"] = datetime.now().astimezone().isoformat(timespec="seconds")
            ex.atomic_json(state_path, state)
            raise
        return state


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path)
    parser.add_argument("--comfy", default="http://127.0.0.1:8188")
    parser.add_argument("--max-outputs", type=int, default=406)
    parser.add_argument("--hours", type=float, default=12)
    parser.add_argument("--run", action="store_true")
    parser.add_argument("--confirm-live-write", action="store_true")
    args = parser.parse_args()
    plans = load_plans()
    total = sum(plan["output_count"] for plan in plans)
    if not args.run:
        print(json.dumps({"mode": "dry-run", "plans": len(plans), "outputs": total, "submitted": 0}, ensure_ascii=False))
        return
    if not args.confirm_live_write:
        parser.error("真实执行还须 --confirm-live-write")
    if args.output is None:
        parser.error("真实执行必须指定 --output")
    state = execute_plans(plans, args.output, args.comfy, args.max_outputs, args.hours, True)
    print(json.dumps(state, ensure_ascii=False))


if __name__ == "__main__":
    main()
