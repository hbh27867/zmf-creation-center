# -*- coding: utf-8 -*-
from contextlib import contextmanager
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import experiment_v2 as ex
import night_experiment_control as control


class NightExperimentControlTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.run = self.root / "shared-run"
        self.plans = self.root / "plans"
        self.plans.mkdir()
        for ident, count in zip(control.PLAN_ORDER, (30, 10, 23, 54, 120, 160, 9)):
            ex.atomic_json(self.plans / (ident + ".json"), {"output_count": count})
        self.runner = self.root / "run_night_experiments.py"
        self.runner.write_text("# test runner\n", encoding="utf-8")
        self.patches = [
            patch.object(control, "RUN_ROOT", self.run),
            patch.object(control, "CONTROL_FILE", self.run / "controller.json"),
            patch.object(control, "STOP_FILE", self.run / "stop_requested.json"),
            patch.object(control, "LOG_FILE", self.run / "night_runner.log"),
            patch.object(control, "RUNNER", self.runner),
            patch.object(control, "PLAN_DIR", self.plans),
            patch.object(ex, "GLOBAL_LOCK", self.root / "global.lock"),
            patch.object(control, "_queue_status", return_value={
                "reachable": True, "running": 0, "pending": 0,
            }),
            patch.dict(os.environ, {"ZMF_V2_SUBMISSION_LOCK": str(self.root / "submission.lock")}),
        ]
        for item in self.patches:
            item.start()
            self.addCleanup(item.stop)

    def controller_state(self, status="running"):
        return {
            "schema_version": "1.0",
            "status": status,
            "pid": os.getpid(),
            "process_identity": control._process_identity(os.getpid()),
            "started_at": "2026-11-29T00:00:00+08:00",
            "runner": str(self.runner),
            "run_root": str(self.run),
        }

    def test_status_is_read_only_and_shared(self):
        first = control.status()
        second = control.status()
        self.assertFalse(self.run.exists())
        self.assertEqual(first["controller"]["status"], "idle")
        self.assertEqual(first["run_root"], str(self.run))
        self.assertEqual(first["totals"]["planned_outputs"], 406)
        self.assertEqual(first["totals"], second["totals"])
        self.assertEqual([row["id"] for row in first["plans"]], list(control.PLAN_ORDER))
        self.assertFalse((self.root / "global.lock").exists())

    def test_start_requires_confirmation(self):
        with patch.object(control.subprocess, "Popen") as popen:
            with self.assertRaises(control.ControlError):
                control.start()
            popen.assert_not_called()
        self.assertFalse(self.run.exists())

    def test_duplicate_start_is_rejected(self):
        process = SimpleNamespace(pid=os.getpid())
        with patch.object(control.subprocess, "Popen", return_value=process) as popen:
            result = control.start(True)
            self.assertTrue(result["controller"]["active"])
            self.assertEqual(result["controller"]["pid"], os.getpid())
            with self.assertRaises(control.ControlError):
                control.start(True)
            popen.assert_called_once()
        command = popen.call_args.args[0]
        self.assertIn("-I", command)
        self.assertIn("--run", command)
        self.assertIn("--confirm-live-write", command)
        self.assertEqual(popen.call_args.kwargs["env"]["ZMF_V2_STOP_FILE"], str(control.STOP_FILE))

    def test_starting_controller_becomes_running_when_lock_is_held(self):
        self.run.mkdir()
        ex.atomic_json(control.CONTROL_FILE, self.controller_state("starting"))
        with patch.object(control, "_global_lock_busy", return_value=True):
            result = control.status()
        self.assertEqual(result["controller"]["status"], "running")

    def test_unverifiable_child_is_terminated_before_controller_write(self):
        process = Mock(pid=424242)
        with patch.object(control.subprocess, "Popen", return_value=process), patch.object(
                control, "_process_identity", return_value=None):
            with self.assertRaises(control.ControlError):
                control.start(True)
        process.terminate.assert_called_once()
        process.wait.assert_called_once()
        self.assertFalse(control.CONTROL_FILE.exists())

    def test_controller_write_failure_terminates_started_child(self):
        process = Mock(pid=os.getpid())
        with patch.object(control.subprocess, "Popen", return_value=process), patch.object(
                control.ex, "atomic_json", side_effect=OSError("controller write failed")):
            with self.assertRaises(OSError):
                control.start(True)
        process.terminate.assert_called_once()
        process.wait.assert_called_once()
        self.assertFalse(control.CONTROL_FILE.exists())

    def test_control_token_is_required_and_constant_time_compared(self):
        self.assertTrue(control.authorized(control.CONTROL_TOKEN))
        self.assertFalse(control.authorized("wrong-token"))
        self.assertFalse(control.authorized(None))

    def test_stop_writes_request_while_holding_submission_gate(self):
        self.run.mkdir()
        ex.atomic_json(control.CONTROL_FILE, self.controller_state())
        gate = {"active": False}
        original = ex.atomic_json

        @contextmanager
        def submission_gate():
            gate["active"] = True
            try:
                yield
            finally:
                gate["active"] = False

        def checked_json(path, value):
            self.assertTrue(gate["active"])
            return original(path, value)

        with patch.object(control.ex, "submission_lock", submission_gate), patch.object(
                control.ex, "atomic_json", side_effect=checked_json):
            control.stop(True)
        self.assertTrue(control.STOP_FILE.exists())

    def test_global_lock_blocks_controller_start(self):
        with patch.object(control, "_global_lock_busy", return_value=True), patch.object(
                control.subprocess, "Popen") as popen:
            with self.assertRaises(control.ControlError):
                control.start(True)
            popen.assert_not_called()

    def test_stop_requires_confirmation(self):
        self.run.mkdir()
        ex.atomic_json(control.CONTROL_FILE, self.controller_state())
        with self.assertRaises(control.ControlError):
            control.stop()
        self.assertFalse(control.STOP_FILE.exists())

    def test_stop_requests_cooperative_exit_without_killing(self):
        self.run.mkdir()
        ex.atomic_json(control.CONTROL_FILE, self.controller_state())
        with patch.object(control.os, "kill") as kill:
            result = control.stop(True)
            kill.assert_not_called()
        request = ex.read_json(control.STOP_FILE)
        self.assertEqual(request["pid"], os.getpid())
        self.assertEqual(ex.read_json(control.CONTROL_FILE)["status"], "stopping")
        self.assertTrue(result["controller"]["active"])
        self.assertTrue(result["controller"]["stop_requested"])

    def test_stale_controller_pid_is_not_active(self):
        self.run.mkdir()
        state = self.controller_state()
        state["process_identity"] = "stale-creation-time"
        ex.atomic_json(control.CONTROL_FILE, state)
        with patch.object(control, "_process_identity", return_value=None):
            result = control.status()
        self.assertFalse(result["controller"]["active"])
        self.assertEqual(result["controller"]["status"], "exited")

    def test_real_child_process_identity_is_readable_and_clears_after_exit(self):
        flags = subprocess.CREATE_NO_WINDOW if os.name == "nt" else 0
        process = subprocess.Popen(
            [sys.executable, "-c", "import time; time.sleep(30)"],
            creationflags=flags,
        )

        def cleanup():
            if process.poll() is None:
                process.terminate()
            process.wait(timeout=5)

        self.addCleanup(cleanup)
        identity = control._process_identity(process.pid)
        self.assertIsNotNone(identity)
        self.assertEqual(identity, control._process_identity(process.pid))
        process.terminate()
        process.wait(timeout=5)
        self.assertIsNone(control._process_identity(process.pid))

    def test_plan_status_counts_outputs_not_rows(self):
        run = self.run / "X1"
        run.mkdir(parents=True)
        ex.atomic_json(run / "ledger.json", [
            {"status": "done", "output_stages": ["M1", "M2"],
             "human_review": {"selection": "selected", "selected": True}},
            {"status": "accepted", "output_stages": ["M1"], "human_review": {}},
            {"status": "submitting", "output_stages": ["M2"], "human_review": {}},
        ])
        result = control.status()
        x1 = result["plans"][0]
        self.assertEqual(x1["ledger_rows"], 3)
        self.assertEqual(x1["done_outputs"], 2)
        self.assertEqual(x1["accepted_outputs"], 1)
        self.assertEqual(x1["submitting_rows"], 1)
        self.assertEqual(result["totals"]["selected"], 1)
        self.assertEqual(result["totals"]["progress_percent"], round(2 * 100 / 406, 2))


if __name__ == "__main__":
    unittest.main()
