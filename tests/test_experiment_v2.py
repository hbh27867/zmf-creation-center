# -*- coding: utf-8 -*-
from contextlib import contextmanager
import hashlib
import json
import os
from datetime import datetime, timedelta, timezone
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
sys.path.insert(0, str(ROOT / "scripts"))
import experiment_v2 as ex
import workflow_v2 as wv
import run_night_experiments as runner


class ExperimentGraphTests(unittest.TestCase):
    def test_m2_only_removes_m1_sampler_and_keeps_prompt(self):
        graph = ex.build_graph("baseline", ("M2",), "fixed.png", {"prompt": "test"})
        self.assertNotIn("16", graph)
        self.assertNotIn("437", graph)
        self.assertEqual(graph["419"]["inputs"]["image"], "fixed.png")
        self.assertEqual(graph["441"]["inputs"]["image"], ["419", 0])
        self.assertEqual(graph["75"]["inputs"]["text"], ["76", 0])

    def test_m1_only_removes_m2_sampler_and_keeps_denoise_link(self):
        graph = ex.build_graph("baseline", ("M1",), parameters={"prompt": "test"})
        self.assertNotIn("276", graph)
        self.assertNotIn("407", graph)
        self.assertEqual(graph["16"]["inputs"]["latent_image"], ["22", 0])
        self.assertEqual(graph["16"]["inputs"]["denoise"], 1.0)
        self.assertEqual(graph["76"]["inputs"]["value"], "test")

    def test_parameters_are_written_into_runtime_nodes(self):
        graph = ex.build_graph("baseline", ("M1", "M2"), parameters={
            "prompt": "compiled prompt",
            "moss_negative_prompt": "text, watermark",
            "moss_seed": 123,
            "krea2_seed": 456,
            "krea2_start_at_step": 3,
            "m1_prefix": "ZMF_EXP_test_M1",
            "m2_prefix": "ZMF_EXP_test_M2",
        })
        self.assertEqual(graph["76"]["inputs"]["value"], "compiled prompt")
        self.assertEqual(graph["26"]["inputs"]["text"], "text, watermark")
        self.assertEqual(graph["16"]["inputs"]["seed"], 123)
        self.assertEqual(graph["276"]["inputs"]["noise_seed"], 456)
        self.assertEqual(graph["276"]["inputs"]["start_at_step"], 3)
        self.assertEqual(graph["437"]["inputs"]["filename_prefix"], "ZMF_EXP_test_M1")
        self.assertEqual(graph["407"]["inputs"]["filename_prefix"], "ZMF_EXP_test_M2")

    def test_vae_roundtrip_changes_only_the_declared_arm(self):
        direct = ex.build_graph("bicubic_only", ("M2",), "fixed.png")
        roundtrip = ex.build_graph("bicubic_plus_qwen_vae_roundtrip", ("M2",), "fixed.png")
        self.assertEqual(direct["77"]["inputs"]["pixels"], ["441", 0])
        self.assertEqual(roundtrip["77"]["inputs"]["pixels"], ["9002", 0])
        self.assertEqual(roundtrip["9001"]["inputs"]["pixels"], ["441", 0])
        self.assertEqual(roundtrip["9002"]["inputs"]["samples"], ["9001", 0])
        self.assertEqual(direct["441"], roundtrip["441"])

    def test_lora_ablation_preserves_balanced_merge(self):
        graph = ex.build_graph("no_moss_loras", ("M1", "M2"))
        self.assertEqual(graph["394"]["inputs"]["strength_model"], 0.0)
        self.assertEqual(graph["395"]["inputs"]["strength_model"], 0.0)
        self.assertEqual(graph["396"], wv.load_candidate_graph()["396"])

    def test_unknown_override_is_rejected(self):
        with self.assertRaises(wv.WorkflowGuardError):
            ex.build_graph("baseline", ("M1",), parameters={"cfg": 9})

    def test_collect_outputs_requires_unique_file(self):
        row = {"id": "T", "output_stages": ["M1", "M2"], "prefix": "ZMF_EXP_test"}
        entry = {"outputs": {
            "437": {"images": [{"filename": "ZMF_EXP_test_M1_00001_.png", "type": "output"}]},
            "407": {"images": [{"filename": "ZMF_EXP_test_M2_00001_.png", "type": "output"}]},
        }}
        self.assertEqual(len(ex.collect_outputs(entry, row)), 2)
        entry["outputs"]["437"]["images"].append(entry["outputs"]["437"]["images"][0])
        with self.assertRaises(ex.ExperimentError):
            ex.collect_outputs(entry, row)

    def test_m2_source_filename_traversal_is_rejected(self):
        with self.assertRaises(ex.ExperimentError):
            ex.build_graph("baseline", ("M2",), "../../secret.png")

    def test_dual_stage_rejects_external_source(self):
        with self.assertRaises(ex.ExperimentError):
            ex.build_graph("baseline", ("M1", "M2"), "fixed.png")

    def test_collect_outputs_rejects_history_path_traversal(self):
        row = {"id": "T", "output_stages": ["M1"], "prefix": "ZMF_EXP_test"}
        entry = {"outputs": {"437": {"images": [
            {"filename": "ZMF_EXP_test_M1_/../../outside.png", "type": "output"},
        ]}}}
        with self.assertRaises(ex.ExperimentError):
            ex.collect_outputs(entry, row)


class ExperimentExecutionTests(unittest.TestCase):
    def plan(self, directory, stages=("M1",)):
        source_image = "T.png" if stages == ("M2",) else None
        graph = ex.build_graph("baseline", stages, source_image, parameters={"prompt": "test"})
        path = Path(directory) / "graph.json"
        ex.atomic_json(path, graph)
        ex.atomic_json(Path(directory) / "manifest.json", {"schema_version": "1.0", "graphs": {
            "T": {"file": path.name, "sha256": ex.digest(path.read_bytes()), "graph_sha256": ex.graph_hash(graph)}}})
        return {"schema_version": "1.0", "experiment_id": "TEST", "status": "ready_for_dry_run", "output_count": len(stages), "items": [
            {"id": "T", "graph": "T", "variant": "baseline", "output_stages": list(stages),
             "source_image": source_image, "parameters": {"prompt": "test"}}]}

    def test_submitted_graph_contains_runtime_prefixes(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp, ("M1", "M2"))
            plan["items"][0]["human_review"] = {"selection": "selected", "selected": True}
            out = Path(tmp) / "out"
            out.mkdir()
            comfy = Path(tmp) / "comfy"
            comfy.mkdir()
            names = ["ZMF_EXP_abc_M1_00001_.png", "ZMF_EXP_abc_M2_00001_.png"]
            for name in names:
                (comfy / name).write_bytes(b"image")
            submitted = {}

            def response(base, route, body=None, timeout=60):
                if route == "/queue":
                    return {"running": 0, "pending": 0}
                if route == "/prompt":
                    submitted.update(body["prompt"])
                    return {"prompt_id": "prompt-test"}
                if route == "/history/prompt-test":
                    return {"prompt-test": {
                        "status": {"completed": True, "status_str": "success"},
                        "outputs": {
                            "437": {"images": [{"filename": names[0], "type": "output"}]},
                            "407": {"images": [{"filename": names[1], "type": "output"}]},
                        },
                    }}
                raise AssertionError(route)

            with patch.object(ex, "COMFY_OUTPUT", comfy), patch.object(ex, "request", side_effect=response), patch.object(ex.secrets, "token_hex", return_value="abc"):
                result = ex.execute(plan, out, "http://invalid", 2, 1, True)
            self.assertEqual(result["submitted_outputs"], 2)
            self.assertEqual(submitted["437"]["inputs"]["filename_prefix"], "ZMF_EXP_abc_M1")
            self.assertEqual(submitted["407"]["inputs"]["filename_prefix"], "ZMF_EXP_abc_M2")
            self.assertEqual(submitted["76"]["inputs"]["value"], "test")
            ledger = ex.read_json(out / "ledger.json")
            self.assertIsNone(ledger[0]["human_review"]["selection"])
            self.assertFalse(ledger[0]["human_review"]["selected"])

    def test_live_write_requires_explicit_confirmation(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            with patch.object(ex, "request") as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, Path(tmp) / "out", "http://invalid", 1, 1, False)
                request.assert_not_called()

    def test_upload_input_image_targets_comfyui_input_namespace(self):
        class Response:
            def __enter__(self):
                return self

            def __exit__(self, *args):
                return False

            def read(self):
                return b'{"name":"fixed.png","subfolder":"","type":"input"}'

        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / "fixed.png"
            source.write_bytes(b"image")
            with patch.object(ex, "urlopen", return_value=Response()) as opened:
                result = ex.upload_input_image("http://comfy", source)
            self.assertEqual(result["name"], "fixed.png")
            request = opened.call_args.args[0]
            self.assertEqual(request.full_url, "http://comfy/upload/image")
            self.assertIn(b'filename="fixed.png"', request.data)
            self.assertNotIn(b'name="type"', request.data)

    def test_execute_uploads_fixed_source_before_queue_and_prompt(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp, ("M2",))
            source = Path(tmp) / "source.png"
            source.write_bytes(b"source")
            plan["items"][0].update(source_path=str(source),
                                    source_sha256=hashlib.sha256(source.read_bytes()).hexdigest())
            routes = []

            def response(base, route, body=None, timeout=60):
                routes.append(route)
                if route == "/queue":
                    return {"running": 0, "pending": 0}
                if route == "/prompt":
                    return {"prompt_id": "prompt-test"}
                raise AssertionError(route)

            with patch.object(ex, "upload_input_image") as upload, patch.object(
                    ex, "request", side_effect=response), patch.object(ex, "recover_one"):
                result = ex.execute(plan, Path(tmp) / "out", "http://comfy", 1, 1, True)
            self.assertEqual(result["submitted_outputs"], 1)
            self.assertEqual(routes, ["/queue", "/prompt"])
            upload.assert_called_once()
            self.assertEqual(upload.call_args.args[1].name, "T.png")

    def test_upload_failure_stops_before_queue_and_ledger_submission(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp, ("M2",))
            source = Path(tmp) / "source.png"
            source.write_bytes(b"source")
            plan["items"][0].update(source_path=str(source),
                                    source_sha256=hashlib.sha256(source.read_bytes()).hexdigest())
            out = Path(tmp) / "out"
            with patch.object(ex, "upload_input_image", side_effect=ex.ExperimentError("upload failed")), \
                    patch.object(ex, "request") as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, out, "http://comfy", 1, 1, True)
            request.assert_not_called()
            self.assertFalse((out / "ledger.json").exists())

    def test_stop_request_prevents_new_submission(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            stop_file = Path(tmp) / "stop.json"
            stop_file.write_text("{}", encoding="utf-8")
            with patch.dict(os.environ, {"ZMF_V2_STOP_FILE": str(stop_file)}), patch.object(ex, "request") as request:
                result = ex.execute(plan, Path(tmp) / "out", "http://invalid", 1, 1, True)
            request.assert_not_called()
            self.assertEqual(result["submitted_outputs"], 0)
            self.assertEqual(result["stop_reason"], "stopped")

    def test_stop_during_submission_gate_prevents_prompt_post(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            out = Path(tmp) / "out"
            stop_file = Path(tmp) / "stop.json"
            submission_path = Path(tmp) / "submission.lock"
            holder_ready = threading.Event()
            release_holder = threading.Event()
            graph_ready = threading.Event()
            routes = []
            errors = []
            results = []
            original_token_hex = ex.secrets.token_hex

            def hold_gate():
                with ex.submission_lock():
                    holder_ready.set()
                    release_holder.wait(5)

            def token_hex(size):
                graph_ready.set()
                return original_token_hex(size)

            def response(base, route, body=None, timeout=60):
                routes.append(route)
                if route == "/queue":
                    return {"running": 0, "pending": 0}
                raise AssertionError("停止后不得提交或轮询：" + route)

            def execute():
                try:
                    results.append(ex.execute(plan, out, "http://invalid", 1, 1, True))
                except BaseException as exc:
                    errors.append(exc)

            holder = threading.Thread(target=hold_gate)
            worker = threading.Thread(target=execute)
            with patch.dict(os.environ, {"ZMF_V2_STOP_FILE": str(stop_file),
                                         "ZMF_V2_SUBMISSION_LOCK": str(submission_path)}), \
                    patch.object(ex, "request", side_effect=response), \
                    patch.object(ex.secrets, "token_hex", side_effect=token_hex):
                holder.start()
                try:
                    self.assertTrue(holder_ready.wait(2))
                    worker.start()
                    self.assertTrue(graph_ready.wait(2))
                    stop_file.write_text("{}", encoding="utf-8")
                finally:
                    release_holder.set()
                    holder.join(5)
                    worker.join(5)
            self.assertFalse(holder.is_alive())
            self.assertFalse(worker.is_alive())
            self.assertEqual(errors, [], f"routes={routes}, results={results}")
            self.assertEqual(routes, ["/queue"], f"results={results}")
            self.assertEqual(results[0]["submitted_outputs"], 0)
            self.assertEqual(results[0]["stop_reason"], "stopped")

    def test_stop_request_still_recovers_existing_accepted_output(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            out = Path(tmp) / "out"
            out.mkdir()
            row = {"id": "T", "prompt_id": "prompt-existing", "status": "accepted",
                   "output_stages": ["M1"], "files": []}
            ex.atomic_json(out / "ledger.json", [row])
            stop_file = Path(tmp) / "stop.json"
            stop_file.write_text("{}", encoding="utf-8")

            def finish(row, ledger_path, rows, output_dir, comfy, poll_seconds, deadline):
                row.update(status="done", completed_at="2026-11-29T00:00:00+08:00")
                ex.write_ledger_row(ledger_path, row)

            with patch.dict(os.environ, {"ZMF_V2_STOP_FILE": str(stop_file)}), patch.object(
                    ex, "recover_one", side_effect=finish) as recover, patch.object(ex, "request") as request:
                result = ex.execute(plan, out, "http://invalid", 1, 1, True)
            recover.assert_called_once()
            request.assert_not_called()
            self.assertEqual(result["ledger_submitted_outputs"], 1)
            self.assertEqual(ex.read_json(out / "ledger.json")[0]["status"], "done")

    def test_blocked_plan_never_submits(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            plan["status"] = "blocked_pairing"
            with patch.object(ex, "request") as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, Path(tmp) / "out", "http://invalid", 1, 1, True)
                request.assert_not_called()

    def test_ambiguous_submission_is_never_retried(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            out = Path(tmp) / "out"
            out.mkdir()
            ex.atomic_json(out / "ledger.json", [{"id": "T", "status": "submitting"}])
            with patch.object(ex, "request") as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, out, "http://invalid", 1, 1, True)
                request.assert_not_called()

    def test_busy_queue_never_submits(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            with patch.object(ex, "request", return_value={"running": 1, "pending": 0}) as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, Path(tmp) / "out", "http://invalid", 1, 1, True)
                request.assert_called_once()
                self.assertEqual(request.call_args.args[:2], ("http://invalid", "/queue"))
                self.assertGreater(request.call_args.kwargs["timeout"], 0)

    def test_source_hash_mismatch_stops_before_submission(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            source = Path(tmp) / "source.png"
            source.write_bytes(b"source")
            plan["items"][0].update(source_path=str(source), source_sha256="0" * 64)
            with patch.object(ex, "request") as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, Path(tmp) / "out", "http://invalid", 1, 1, True)
                request.assert_not_called()

    def test_junction_source_path_is_rejected(self):
        if os.name != "nt":
            self.skipTest("junction test requires Windows")
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            real = Path(tmp) / "real"
            real.mkdir()
            source = real / "source.png"
            source.write_bytes(b"source")
            link = Path(tmp) / "linked"
            result = subprocess.run(["cmd", "/c", "mklink", "/J", str(link), str(real)],
                                    capture_output=True, check=False)
            if result.returncode:
                self.skipTest("junction creation is unavailable")
            plan["items"][0].update(source_path=str(link / source.name),
                                    source_sha256=hashlib.sha256(source.read_bytes()).hexdigest())
            with patch.object(ex, "request") as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, Path(tmp) / "out", "http://invalid", 1, 1, True)
                request.assert_not_called()

    def test_parent_junction_is_rejected_before_lock_creation(self):
        if os.name != "nt":
            self.skipTest("junction test requires Windows")
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            real_parent = Path(tmp) / "real_parent"
            real_parent.mkdir()
            link = Path(tmp) / "linked_parent"
            result = subprocess.run(["cmd", "/c", "mklink", "/J", str(link), str(real_parent)],
                                    capture_output=True, check=False)
            if result.returncode:
                self.skipTest("junction creation is unavailable")
            output = link / "out"
            with patch.object(ex, "request") as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, output, "http://invalid", 1, 1, True)
                request.assert_not_called()
            self.assertFalse((real_parent / "out").exists())

    def test_no_source_parameter_drift_is_rejected(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            plan["items"][0]["parameters"]["prompt"] = "drifted"
            with self.assertRaises(ex.ExperimentError):
                ex.validate_plan(plan)

    def test_expired_deadline_never_submits(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            past = (datetime.now(timezone.utc) - timedelta(seconds=1)).isoformat(timespec="seconds")
            with patch.object(ex, "request") as request:
                result = ex.execute(plan, Path(tmp) / "out", "http://invalid", 1, 1, True, deadline_at=past)
            request.assert_not_called()
            self.assertEqual(result["stop_reason"], "deadline_reached")

    def test_graph_alias_cannot_bypass_item_validation(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            manifest = ex.read_json(Path(tmp) / "manifest.json")
            manifest["graphs"]["G"] = dict(manifest["graphs"]["T"])
            ex.atomic_json(Path(tmp) / "manifest.json", manifest)
            plan["items"][0]["graph"] = "G"
            with self.assertRaises(ex.ExperimentError):
                ex.validate_plan(plan)

    def test_persisted_deadline_cannot_be_reset(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            out = Path(tmp) / "out"
            out.mkdir()
            past = (datetime.now(timezone.utc) - timedelta(seconds=1)).isoformat(timespec="seconds")
            ex.atomic_json(out / "execution_state.json", {"schema_version": "1.0", "deadline_at": past, "max_outputs": 1})
            with patch.object(ex, "request") as request:
                result = ex.execute(plan, out, "http://invalid", 1, 12, True)
            request.assert_not_called()
            self.assertEqual(result["stop_reason"], "deadline_reached")

    def test_persisted_output_cap_cannot_expand(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            out = Path(tmp) / "out"
            out.mkdir()
            past = (datetime.now(timezone.utc) - timedelta(seconds=1)).isoformat(timespec="seconds")
            ex.atomic_json(out / "execution_state.json", {"schema_version": "1.0", "deadline_at": past, "max_outputs": 1})
            with patch.object(ex, "request") as request:
                with self.assertRaises(ex.ExperimentError):
                    ex.execute(plan, out, "http://invalid", 2, 1, True)
                request.assert_not_called()

    def test_dual_stage_item_cannot_exceed_remaining_budget(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp, ("M1", "M2"))
            out = Path(tmp) / "out"
            with patch.object(ex, "request") as request:
                result = ex.execute(plan, out, "http://invalid", 1, 1, True)
            request.assert_not_called()
            self.assertEqual(result["submitted_outputs"], 0)
            self.assertEqual(result["stop_reason"], "output_cap_reached")
            self.assertFalse((out / "ledger.json").exists())

    def test_preheld_global_lock_is_not_reacquired(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            out = Path(tmp) / "out"
            past = (datetime.now(timezone.utc) - timedelta(seconds=1)).isoformat(timespec="seconds")
            with patch.object(ex, "global_execution_lock") as global_lock:
                result = ex.execute(plan, out, "http://invalid", 1, 1, True, deadline_at=past,
                                    global_lock_held=True)
            global_lock.assert_not_called()
            self.assertEqual(result["stop_reason"], "deadline_reached")

    def test_direct_and_orchestrated_threads_share_global_first_lock_order(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            out = Path(tmp) / "out"
            past = (datetime.now(timezone.utc) - timedelta(seconds=1)).isoformat(timespec="seconds")
            real_execute = ex.execute
            thread_state = threading.local()
            global_mutex = threading.Lock()
            execution_mutex = threading.Lock()
            barrier = threading.Barrier(2)
            violations = []
            errors = []

            @contextmanager
            def fake_global_lock():
                with global_mutex:
                    thread_state.global_held = True
                    try:
                        yield
                    finally:
                        thread_state.global_held = False

            @contextmanager
            def fake_execution_lock(directory):
                with execution_mutex:
                    if not getattr(thread_state, "global_held", False):
                        violations.append(threading.current_thread().name)
                    yield

            def dispatch_execute(*args, **kwargs):
                if threading.current_thread().name == "direct-executor":
                    return real_execute(*args, **kwargs)
                return {"submitted_outputs": 0, "ledger": str(out / "ledger.json")}

            def direct():
                try:
                    barrier.wait(timeout=5)
                    real_execute(plan, out, "http://invalid", 1, 1, True, deadline_at=past)
                except Exception as exc:
                    errors.append(exc)

            def orchestrated():
                try:
                    barrier.wait(timeout=5)
                    runner.execute_plans(
                        [{"experiment_id": "TEST", "output_count": 1}],
                        out, "http://invalid", 1, 1, True,
                    )
                except Exception as exc:
                    errors.append(exc)

            threads = [threading.Thread(target=direct, name="direct-executor", daemon=True),
                       threading.Thread(target=orchestrated, name="orchestrator", daemon=True)]
            with patch.object(ex, "global_execution_lock", fake_global_lock), patch.object(
                    ex, "execution_lock", fake_execution_lock), patch.object(ex, "execute", dispatch_execute):
                for thread in threads:
                    thread.start()
                for thread in threads:
                    thread.join(timeout=5)
            self.assertFalse(any(thread.is_alive() for thread in threads))
            self.assertEqual(violations, [])
            self.assertEqual(errors, [])

    def test_late_history_receipt_is_not_marked_done(self):
        with tempfile.TemporaryDirectory() as tmp:
            comfy = Path(tmp) / "comfy"
            comfy.mkdir()
            out = Path(tmp) / "out"
            out.mkdir()
            filename = "ZMF_EXP_late_M1_00001_.png"
            (comfy / filename).write_bytes(b"image")
            row = {"id": "T", "output_stages": ["M1"], "status": "accepted", "prompt_id": "prompt-late",
                   "prefix": "ZMF_EXP_late", "files": []}
            ledger = out / "ledger.json"
            ex.atomic_json(ledger, [row])
            entry = {"prompt-late": {
                "status": {"completed": True, "status_str": "success"},
                "outputs": {"437": {"images": [{"filename": filename, "type": "output"}]}},
            }}
            deadline = (datetime.now(timezone.utc) + timedelta(seconds=5)).isoformat(timespec="seconds")
            with patch.object(ex, "COMFY_OUTPUT", comfy), patch.object(ex, "request", return_value=entry), patch.object(
                    ex, "remaining_seconds", side_effect=[1, -1]):
                with self.assertRaises(ex.ExperimentError):
                    ex.recover_one(row, ledger, [row], out, "http://invalid", 12, deadline)
            self.assertEqual(ex.read_json(ledger)[0]["status"], "accepted")

    def test_slow_output_hash_cannot_finish_after_deadline(self):
        with tempfile.TemporaryDirectory() as tmp:
            comfy = Path(tmp) / "comfy"
            comfy.mkdir()
            out = Path(tmp) / "out"
            out.mkdir()
            filename = "ZMF_EXP_slow_M1_00001_.png"
            (comfy / filename).write_bytes(b"image")
            row = {"id": "T", "output_stages": ["M1"], "status": "accepted", "prompt_id": "prompt-slow",
                   "prefix": "ZMF_EXP_slow", "files": []}
            ledger = out / "ledger.json"
            ex.atomic_json(ledger, [row])
            entry = {"prompt-slow": {
                "status": {"completed": True, "status_str": "success"},
                "outputs": {"437": {"images": [{"filename": filename, "type": "output"}]}},
            }}
            original_read = ex.read_regular_file
            hashed = False

            def slow_read(path):
                nonlocal hashed
                data = original_read(path)
                hashed = True
                return data

            def remaining(deadline):
                return -1 if hashed else 60

            deadline = (datetime.now(timezone.utc) + timedelta(minutes=1)).isoformat(timespec="seconds")
            with patch.object(ex, "COMFY_OUTPUT", comfy), patch.object(ex, "request", return_value=entry), patch.object(
                    ex, "read_regular_file", side_effect=slow_read), patch.object(
                    ex, "remaining_seconds", side_effect=remaining):
                with self.assertRaises(ex.ExperimentError):
                    ex.recover_one(row, ledger, [row], out, "http://invalid", 12, deadline)
            self.assertEqual(ex.read_json(ledger)[0]["status"], "accepted")

    def test_recovered_output_consumes_budget_and_is_not_resubmitted(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            manifest = ex.read_json(Path(tmp) / "manifest.json")
            manifest["graphs"]["T2"] = dict(manifest["graphs"]["T"])
            ex.atomic_json(Path(tmp) / "manifest.json", manifest)
            plan["items"].append({**plan["items"][0], "id": "T2", "graph": "T2"})
            plan["output_count"] = 2
            out = Path(tmp) / "out"
            out.mkdir()
            comfy = Path(tmp) / "comfy"
            comfy.mkdir()
            filename = "ZMF_EXP_abc_M1_00001_.png"
            (comfy / filename).write_bytes(b"image")
            ex.atomic_json(out / "ledger.json", [{
                "id": "T", "output_stages": ["M1"], "status": "accepted", "prompt_id": "prompt-accepted",
                "prefix": "ZMF_EXP_abc", "files": [],
            }])
            routes = []

            def response(base, route, body=None, timeout=60):
                routes.append(route)
                if route == "/history/prompt-accepted":
                    return {"prompt-accepted": {
                        "status": {"completed": True, "status_str": "success"},
                        "outputs": {"437": {"images": [{"filename": filename, "type": "output"}]}},
                    }}
                raise AssertionError(route)

            with patch.object(ex, "COMFY_OUTPUT", comfy), patch.object(ex, "request", side_effect=response):
                result = ex.execute(plan, out, "http://invalid", 1, 1, True)
            self.assertEqual(routes, ["/history/prompt-accepted"])
            self.assertEqual((out / filename).read_bytes(), b"image")
            self.assertEqual(ex.read_json(out / "ledger.json")[0]["status"], "done")
            self.assertEqual(result["submitted_outputs"], 0)
            self.assertEqual(result["ledger_submitted_outputs"], 1)
            self.assertEqual(result["stop_reason"], "output_cap_reached")

    def test_output_recovery_rejects_conflicting_local_copy(self):
        with tempfile.TemporaryDirectory() as tmp:
            comfy = Path(tmp) / "comfy"
            comfy.mkdir()
            out = Path(tmp) / "out"
            out.mkdir()
            filename = "ZMF_EXP_conflict_M1_00001_.png"
            (comfy / filename).write_bytes(b"new-image")
            (out / filename).write_bytes(b"old-image")
            with patch.object(ex, "COMFY_OUTPUT", comfy):
                with self.assertRaises(ex.ExperimentError):
                    ex.materialize_output(filename, out)
            self.assertEqual((out / filename).read_bytes(), b"old-image")

    def test_done_recovery_is_local_and_consumes_budget(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            manifest = ex.read_json(Path(tmp) / "manifest.json")
            manifest["graphs"]["T2"] = dict(manifest["graphs"]["T"])
            ex.atomic_json(Path(tmp) / "manifest.json", manifest)
            plan["items"].append({**plan["items"][0], "id": "T2", "graph": "T2"})
            plan["output_count"] = 2
            out = Path(tmp) / "out"
            out.mkdir()
            data = b"completed"
            filename = "ZMF_EXP_done_M1_00001_.png"
            (out / filename).write_bytes(data)
            ex.atomic_json(out / "ledger.json", [{
                "id": "T", "output_stages": ["M1"], "status": "done", "prefix": "ZMF_EXP_done",
                "files": [{"stage": "M1", "filename": filename, "sha256": hashlib.sha256(data).hexdigest()}],
            }])
            with patch.object(ex, "request") as request:
                result = ex.execute(plan, out, "http://invalid", 1, 1, True)
            request.assert_not_called()
            self.assertEqual(result["submitted_outputs"], 0)
            self.assertEqual(result["ledger_submitted_outputs"], 1)
            self.assertEqual(result["stop_reason"], "output_cap_reached")

    def test_global_lock_blocks_other_output_directories(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(ex, "MANIFEST", Path(tmp) / "manifest.json"):
            plan = self.plan(tmp)
            lock_path = Path(tmp) / "global.lock"
            backend = str(ROOT / "zmf-backend")
            code = (
                "import sys; sys.path.insert(0, sys.argv[1]); import experiment_v2 as ex; "
                "from pathlib import Path; p=Path(sys.argv[2]); "
                "exec('with ex._file_lock(p.parent, p.name):\\n print(\"LOCKED\", flush=True)\\n sys.stdin.readline()')"
            )
            env = {**os.environ, "PYTHONIOENCODING": "utf-8"}
            first = subprocess.Popen([sys.executable, "-c", code, backend, str(lock_path)], stdin=subprocess.PIPE,
                                     stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, env=env)
            try:
                self.assertEqual(first.stdout.readline().strip(), "LOCKED")
                with patch.object(ex, "GLOBAL_LOCK", lock_path), patch.object(ex, "request") as request:
                    with self.assertRaises(ex.ExperimentError):
                        ex.execute(plan, Path(tmp) / "other_out", "http://invalid", 1, 1, True)
                    request.assert_not_called()
            finally:
                if first.poll() is None:
                    first.communicate("release\n", timeout=10)
                self.assertEqual(first.returncode, 0)

    def test_cross_process_execution_lock_is_exclusive(self):
        with tempfile.TemporaryDirectory() as tmp:
            backend = str(ROOT / "zmf-backend")
            code = (
                "import sys; sys.path.insert(0, sys.argv[1]); import experiment_v2 as ex; "
                "exec('with ex.execution_lock(sys.argv[2]):\\n print(\"LOCKED\", flush=True)\\n sys.stdin.readline()')"
            )
            env = {**os.environ, "PYTHONIOENCODING": "utf-8"}
            first = subprocess.Popen([sys.executable, "-c", code, backend, tmp], stdin=subprocess.PIPE,
                                     stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, env=env)
            try:
                self.assertEqual(first.stdout.readline().strip(), "LOCKED")
                probe = (
                    "import sys; sys.path.insert(0, sys.argv[1]); import experiment_v2 as ex; "
                    "exec('try:\\n with ex.execution_lock(sys.argv[2]):\\n  print(\"ACQUIRED\")\\n"
                    "except ex.ExperimentError:\\n print(\"BLOCKED\")')"
                )
                result = subprocess.run([sys.executable, "-c", probe, backend, tmp], capture_output=True,
                                        text=True, encoding="utf-8", check=True, env=env, timeout=10)
                self.assertEqual(result.stdout.strip(), "BLOCKED")
            finally:
                if first.poll() is None:
                    first.communicate("release\n", timeout=10)
                self.assertEqual(first.returncode, 0)


class ExperimentPlanTests(unittest.TestCase):
    def plan(self, name):
        path = ROOT / "evidence/v2_candidate/experiment_plans" / (name + ".json")
        plan = ex.read_json(path)
        ex.validate_plan(plan)
        return plan

    def paired(self, plan):
        groups = {}
        for row in plan["items"]:
            groups.setdefault(row["pair_id"], []).append(row)
        return list(groups.values())

    def test_fixed_source_plans_use_the_prepared_input_filename(self):
        for name in ("X1", "X7"):
            plan = self.plan(name)
            for row in plan["items"]:
                self.assertEqual(row["source_image"], row["id"] + ".png")
                self.assertEqual(ex.load_graph(row["graph"])["419"]["inputs"]["image"], row["source_image"])

    def test_x2_uses_real_bilingual_pairs_and_shared_seed(self):
        plan = self.plan("X2")
        self.assertEqual((plan["item_count"], plan["output_count"]), (54, 54))
        for pair in self.paired(plan):
            self.assertEqual(len(pair), 2)
            self.assertEqual(len({row["parameters"]["moss_seed"] for row in pair}), 1)
            self.assertEqual({row["fixed_parameters"]["language"] for row in pair}, {"zh", "en"})
            for row in pair:
                language = row["fixed_parameters"]["language"]
                digest = ex.digest(row["parameters"]["prompt"].encode())
                self.assertEqual(digest, row["fixed_parameters"]["pair_text_sha256"][language])
                self.assertEqual(row["output_stages"], ["M1"])

    def test_x3_uses_sixty_unique_specs_and_shared_seed(self):
        plan = self.plan("X3")
        self.assertEqual((plan["item_count"], plan["output_count"]), (120, 120))
        self.assertEqual(len(self.paired(plan)), 60)
        self.assertEqual(len({row["source_asset_id"] for row in plan["items"]}), 60)
        for pair in self.paired(plan):
            self.assertEqual(len(pair), 2)
            self.assertEqual(len({row["parameters"]["moss_seed"] for row in pair}), 1)
            self.assertEqual({row["fixed_parameters"]["output_mode"] for row in pair}, {"natural", "bbox"})
            self.assertEqual(len({row["fixed_parameters"]["spec"]["id"] for row in pair}), 1)

    def test_x6_ablation_changes_only_two_lora_strengths(self):
        plan = self.plan("X6")
        self.assertEqual((plan["item_count"], plan["output_count"]), (160, 160))
        self.assertEqual(len(self.paired(plan)), 80)
        for pair in self.paired(plan):
            self.assertEqual(len(pair), 2)
            self.assertEqual(len({row["parameters"]["moss_seed"] for row in pair}), 1)
            self.assertEqual({row["output_stages"][0] for row in pair}, {"M1"})
            with_lora = next(row for row in pair if row["id"].endswith("WITH_LORA"))
            no_lora = next(row for row in pair if row["id"].endswith("NO_LORA"))
            baseline = ex.load_graph(with_lora["graph"])
            ablated = ex.load_graph(no_lora["graph"])
            self.assertEqual(ablated["394"]["inputs"]["strength_model"], 0.0)
            self.assertEqual(ablated["395"]["inputs"]["strength_model"], 0.0)
            self.assertEqual(ablated["396"], baseline["396"])
            changed = {key for key in baseline if baseline[key] != ablated[key]}
            self.assertEqual(changed, {"394", "395"})

    def test_y_probe_has_three_distinct_vertical_boxes_per_spec(self):
        plan = self.plan("Y_PROBE")
        self.assertEqual((plan["item_count"], plan["output_count"]), (9, 9))
        self.assertEqual(len(self.paired(plan)), 3)
        for group in self.paired(plan):
            self.assertEqual(len(group), 3)
            self.assertEqual(len({row["parameters"]["moss_seed"] for row in group}), 1)
            positions = {row["fixed_parameters"]["focal_position"]: row["fixed_parameters"]["bbox"] for row in group}
            self.assertEqual(set(positions), {"top", "center", "bottom"})
            self.assertLess(positions["top"][0], positions["center"][0])
            self.assertLess(positions["center"][0], positions["bottom"][0])
            self.assertEqual(len({tuple(box) for box in positions.values()}), 3)

    def test_all_plans_keep_human_fields_empty_and_negative_support_unverified(self):
        for name in ("X1", "X2", "X3", "X4", "X6", "X7", "Y_PROBE"):
            plan = self.plan(name)
            self.assertEqual(plan["status"], "ready_for_dry_run")
            self.assertFalse(plan["run"])
            for row in plan["items"]:
                self.assertIsNone(row["human_review"]["selection"])
                self.assertFalse(row["human_review"]["selected"])
        x4 = self.plan("X4")
        for row in x4["items"]:
            self.assertEqual(row["human_review"]["moss_negative_support"], "unverified")
            self.assertEqual(row["human_review"]["negation_semantics"], "unverified")


if __name__ == "__main__":
    unittest.main()
