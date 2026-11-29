# -*- coding: utf-8 -*-
import hashlib
import json
from datetime import datetime, timedelta, timezone
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
sys.path.insert(0, str(ROOT / "scripts"))
import experiment_v2 as ex
import run_night_experiments as runner
import summarize_night_experiments as summary


class NightRunnerTests(unittest.TestCase):
    def plans(self):
        return [{"experiment_id": name, "output_count": count} for name, count in
                (("X1", 30), ("X7", 10), ("X4", 23), ("X2", 54), ("X3", 120), ("X6", 160), ("Y_PROBE", 9))]

    def test_real_plans_total_406_and_validate(self):
        plans = runner.load_plans()
        self.assertEqual([plan["experiment_id"] for plan in plans], list(runner.PLAN_ORDER))
        self.assertEqual(sum(plan["output_count"] for plan in plans), 406)

    def test_live_write_requires_explicit_confirmation(self):
        with tempfile.TemporaryDirectory() as tmp:
            with patch.object(ex, "execute") as execute:
                with self.assertRaises(ex.ExperimentError):
                    runner.execute_plans(self.plans(), Path(tmp) / "out", "http://invalid", 1, 1, False)
                execute.assert_not_called()
                self.assertFalse((Path(tmp) / "out").exists())

    def test_stop_request_prevents_all_plan_submissions(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "stop_requested", return_value=True), patch.object(ex, "execute") as execute:
            state = runner.execute_plans(self.plans(), Path(tmp) / "out", "http://invalid", 406, 12, True)
            execute.assert_not_called()
            self.assertEqual(state["status"], "stopped")
            self.assertEqual(state["submitted_outputs"], 0)

    def test_orchestrator_holds_global_lock_for_entire_run(self):
        with tempfile.TemporaryDirectory() as tmp:
            lock_path = Path(tmp) / "global.lock"
            code = (
                "import sys; sys.path.insert(0, sys.argv[1]); sys.path.insert(0, sys.argv[2]); "
                "from pathlib import Path; import run_night_experiments as runner; "
                "runner.execute_plans([{'experiment_id':'X1','output_count':1}], Path(sys.argv[3]), "
                "'http://invalid', 1, 1, True)"
            )
            env = {**os.environ, "ZMF_V2_GLOBAL_LOCK": str(lock_path), "PYTHONIOENCODING": "utf-8"}
            with patch.object(ex, "GLOBAL_LOCK", lock_path), ex.global_execution_lock():
                result = subprocess.run(
                    [sys.executable, "-c", code, str(ROOT / "zmf-backend"), str(ROOT / "scripts"), str(Path(tmp) / "out")],
                    capture_output=True, text=True, encoding="utf-8", errors="replace", env=env, timeout=15)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("另一个进程正在占用运行锁", result.stderr)

    def test_global_output_cap_is_shared_across_plans(self):
        calls = []

        def fake_execute(plan, output, comfy, max_outputs, hours, confirmed, deadline_at=None, global_lock_held=False):
            calls.append((plan["experiment_id"], max_outputs))
            return {"submitted_outputs": min(max_outputs, plan["output_count"]), "ledger": str(output / "ledger.json")}

        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "execute", side_effect=fake_execute):
            state = runner.execute_plans(self.plans(), Path(tmp) / "out", "http://invalid", 46, 1, True)
            self.assertEqual(calls, [("X1", 46), ("X7", 16), ("X4", 6)])
            self.assertEqual(state["submitted_outputs"], 46)
            self.assertEqual(state["status"], "output_cap_reached")
            saved = json.loads((Path(tmp) / "out/night_state.json").read_text(encoding="utf-8"))
            self.assertEqual(saved["submitted_outputs"], 46)

    def test_failure_stops_later_plans_and_records_state(self):
        calls = []

        def fake_execute(plan, output, comfy, max_outputs, hours, confirmed, deadline_at=None, global_lock_held=False):
            calls.append(plan["experiment_id"])
            if plan["experiment_id"] == "X7":
                raise ex.ExperimentError("queue busy")
            return {"submitted_outputs": plan["output_count"], "ledger": str(output / "ledger.json")}

        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "execute", side_effect=fake_execute):
            with self.assertRaises(ex.ExperimentError):
                runner.execute_plans(self.plans(), Path(tmp) / "out", "http://invalid", 406, 1, True)
            self.assertEqual(calls, ["X1", "X7"])
            saved = json.loads((Path(tmp) / "out/night_state.json").read_text(encoding="utf-8"))
            self.assertEqual(saved["status"], "failed")
            self.assertEqual(saved["current_plan"], "X7")


    def test_failure_state_reconciles_newly_submitted_outputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "out"

            def fake_execute(plan, output, comfy, max_outputs, hours, confirmed, deadline_at=None, global_lock_held=False):
                output.mkdir(parents=True)
                ex.atomic_json(output / "ledger.json", [{
                    "id": plan["experiment_id"] + "_T001", "status": "accepted", "output_stages": ["M1"],
                }])
                raise ex.ExperimentError("connection lost after acceptance")

            with patch.object(ex, "execute", side_effect=fake_execute):
                with self.assertRaises(ex.ExperimentError):
                    runner.execute_plans(self.plans(), out, "http://invalid", 406, 1, True)
            saved = ex.read_json(out / "night_state.json")
            self.assertEqual(saved["status"], "failed")
            self.assertEqual(saved["submitted_outputs"], 1)
            self.assertEqual(saved["current_plan"], "X1")

    def test_resume_preserves_absolute_deadline_and_consumed_budget(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "out"
            out.mkdir()
            deadline = (datetime.now(timezone.utc) + timedelta(hours=1)).isoformat(timespec="seconds")
            state = {
                "schema_version": "1.0", "started_at": "2026-11-28T10:00:00+00:00",
                "deadline_at": deadline, "status": "failed", "max_outputs": 10,
                "submitted_outputs": 8, "plan_order": [row["experiment_id"] for row in self.plans()],
                "plans": [{"id": "X1", "submitted_outputs": 8, "ledger": str(out / "X1/ledger.json")}],
            }
            (out / "night_state.json").write_text(json.dumps(state), encoding="utf-8")
            calls = []

            def fake_execute(plan, output, comfy, max_outputs, hours, confirmed, deadline_at=None, global_lock_held=False):
                calls.append((max_outputs, deadline_at))
                return {"submitted_outputs": 2, "ledger": str(output / "ledger.json")}

            with patch.object(ex, "execute", side_effect=fake_execute):
                resumed = runner.execute_plans(self.plans(), out, "http://invalid", 10, 12, True)
            self.assertEqual(calls, [(2, deadline)])
            self.assertEqual(resumed["deadline_at"], deadline)
            self.assertEqual(resumed["started_at"], state["started_at"])
            self.assertEqual(resumed["submitted_outputs"], 10)
            self.assertEqual(resumed["status"], "output_cap_reached")
            with patch.object(ex, "execute") as execute:
                with self.assertRaises(ex.ExperimentError):
                    runner.execute_plans(self.plans(), out, "http://invalid", 11, 12, True)
                execute.assert_not_called()

    def test_output_cap_resume_recovers_existing_accepted_rows(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "out"
            run = out / "X1"
            run.mkdir(parents=True)
            deadline = (datetime.now(timezone.utc) + timedelta(hours=1)).isoformat(timespec="seconds")
            state = {
                "schema_version": "1.0", "started_at": "2026-11-28T10:00:00+00:00",
                "deadline_at": deadline, "status": "failed", "max_outputs": 1,
                "submitted_outputs": 1, "plan_order": [row["experiment_id"] for row in self.plans()],
                "plans": [{"id": "X1", "submitted_outputs": 1, "ledger": str(run / "ledger.json")}],
            }
            ex.atomic_json(out / "night_state.json", state)
            ex.atomic_json(run / "ledger.json", [{
                "id": "X1_T001", "prompt_id": "prompt-existing", "status": "accepted",
                "output_stages": ["M1"], "files": [],
            }])

            def finish_recovery(row, ledger_path, rows, output_dir, comfy, poll_seconds, deadline):
                row.update(status="done", completed_at="2026-11-28T10:01:00+00:00")
                ex.write_ledger_row(ledger_path, row)

            with patch.object(ex, "execute") as execute, patch.object(
                    ex, "recover_one", side_effect=finish_recovery) as recover:
                resumed = runner.execute_plans(self.plans(), out, "http://invalid", 1, 1, True)
            execute.assert_not_called()
            recover.assert_called_once()
            self.assertEqual(resumed["status"], "output_cap_reached")
            self.assertEqual(resumed["submitted_outputs"], 1)
            self.assertEqual(ex.read_json(run / "ledger.json")[0]["status"], "done")

    def test_expired_resume_never_submits(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "out"
            out.mkdir()
            state = {
                "schema_version": "1.0", "started_at": "2026-11-28T10:00:00+00:00",
                "deadline_at": "2026-11-28T11:00:00+00:00", "status": "failed", "max_outputs": 10,
                "submitted_outputs": 0, "plan_order": [row["experiment_id"] for row in self.plans()], "plans": [],
            }
            (out / "night_state.json").write_text(json.dumps(state), encoding="utf-8")
            with patch.object(ex, "execute") as execute:
                resumed = runner.execute_plans(self.plans(), out, "http://invalid", 10, 12, True)
            execute.assert_not_called()
            self.assertEqual(resumed["status"], "deadline_reached")
            self.assertEqual(resumed["deadline_at"], state["deadline_at"])


class NightSummaryTests(unittest.TestCase):
    def make_ledger(self, root):
        run = root / "X1"
        run.mkdir()
        data = b"completed image"
        (run / "X1_T001_WITH_LORA.png").write_bytes(data)
        rows = [
            {"id": "X1_T001_WITH_LORA", "pair_id": "T001", "variant": "baseline", "status": "done",
             "output_stages": ["M1"],
             "human_review": {"selection": "selected", "selected": True},
             "files": [{"stage": "M1", "filename": "X1_T001_WITH_LORA.png", "sha256": hashlib.sha256(data).hexdigest()}]},
            {"id": "X1_T001_NO_LORA", "pair_id": "T001", "variant": "no_moss_loras", "status": "accepted",
             "output_stages": ["M1"],
             "human_review": {"selection": None, "selected": False}, "files": []},
        ]
        (run / "ledger.json").write_text(json.dumps(rows, ensure_ascii=False), encoding="utf-8")
        return run

    def test_summary_reconciles_files_and_independent_selections(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.make_ledger(root)
            report = summary.summarize(root)
            self.assertEqual(report["totals"]["planned_outputs"], 406)
            self.assertEqual(report["totals"]["ledger_rows"], 2)
            self.assertEqual(report["totals"]["done_outputs"], 1)
            self.assertEqual(report["totals"]["selected"], 1)
            self.assertEqual(report["totals"]["unreviewed"], 0)
            x1 = report["plans"][0]
            self.assertFalse(x1["all_completed_files_verified"])
            self.assertTrue(x1["pairs"][0]["arms"][0]["files"][0]["hash_ok"])
            self.assertEqual([arm["selection"] for arm in x1["pairs"][0]["arms"]], ["selected", None])

    def test_summary_rejects_duplicate_filename_across_rows(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run = self.make_ledger(root)
            rows = json.loads((run / "ledger.json").read_text(encoding="utf-8"))
            duplicate = json.loads(json.dumps(rows[0]))
            duplicate["id"] = "X1_T001_DUPLICATE"
            rows.append(duplicate)
            (run / "ledger.json").write_text(json.dumps(rows), encoding="utf-8")
            x1 = summary.summarize_plan(root, "X1")
            self.assertEqual(x1["done_outputs"], 0)
            self.assertEqual(x1["completed_bytes"], 0)
            self.assertEqual(x1["invalid_done_rows"], 2)

    def test_summary_detects_changed_output_hash(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run = self.make_ledger(root)
            (run / "X1_T001_WITH_LORA.png").write_bytes(b"changed")
            x1 = summary.summarize_plan(root, "X1")
            self.assertFalse(x1["pairs"][0]["arms"][0]["files"][0]["hash_ok"])
            self.assertEqual(x1["done_outputs"], 0)
            self.assertEqual(x1["completed_bytes"], 0)
            self.assertEqual(x1["invalid_done_rows"], 1)

    def test_summary_detects_missing_output_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run = self.make_ledger(root)
            (run / "X1_T001_WITH_LORA.png").unlink()
            x1 = summary.summarize_plan(root, "X1")
            self.assertEqual(x1["done_outputs"], 0)
            self.assertEqual(x1["completed_bytes"], 0)
            self.assertEqual(x1["invalid_done_rows"], 1)
            self.assertFalse(x1["all_completed_files_verified"])

    def test_done_without_files_is_not_verified(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run = self.make_ledger(root)
            rows = json.loads((run / "ledger.json").read_text(encoding="utf-8"))
            rows[0]["files"] = []
            (run / "ledger.json").write_text(json.dumps(rows), encoding="utf-8")
            x1 = summary.summarize_plan(root, "X1")
            self.assertEqual(x1["done_outputs"], 0)
            self.assertEqual(x1["invalid_done_rows"], 1)
            self.assertFalse(x1["all_completed_files_verified"])

    def test_summary_rejects_output_path_traversal(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run = self.make_ledger(root)
            rows = json.loads((run / "ledger.json").read_text(encoding="utf-8"))
            rows[0]["files"][0]["filename"] = "../outside.png"
            (run / "ledger.json").write_text(json.dumps(rows), encoding="utf-8")
            with self.assertRaises(ValueError):
                summary.summarize_plan(root, "X1")


if __name__ == "__main__":
    unittest.main()
