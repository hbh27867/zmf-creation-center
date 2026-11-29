# -*- coding: utf-8 -*-
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
ACTIVATE = ROOT / "scripts/activate_v2_candidate.py"
PACKAGE = ROOT / "scripts/package_v2_candidate.py"


def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


class DeploymentTests(unittest.TestCase):
    def make_package(self, root):
        package = root / "package"
        target = root / "target"
        package.mkdir()
        target.mkdir()
        (package / "server.py").write_text("new", encoding="utf-8")
        (target / "server.py").write_text("old", encoding="utf-8")
        manifest = {
            "schema_version": "1.0",
            "status": "staged_not_activated",
            "target": str(target),
            "files": [{
                "name": "server.py",
                "sha256": sha256(package / "server.py"),
                "pre_activation_sha256": sha256(target / "server.py"),
            }],
        }
        (package / "deployment_manifest.json").write_text(
            json.dumps(manifest), encoding="utf-8"
        )
        return package, target

    def activate(self, package, *extra):
        return subprocess.run(
            [sys.executable, str(ACTIVATE), str(package), *extra],
            capture_output=True, text=True, encoding="utf-8", check=False,
            env={**os.environ, "PYTHONIOENCODING": "utf-8"},
        )

    def test_dry_run_does_not_write(self):
        with tempfile.TemporaryDirectory() as tmp:
            package, target = self.make_package(Path(tmp))
            result = self.activate(package)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual((target / "server.py").read_text(encoding="utf-8"), "old")
            self.assertEqual(json.loads(result.stdout)["mode"], "dry_run")

    def test_apply_requires_explicit_confirmation(self):
        with tempfile.TemporaryDirectory() as tmp:
            package, target = self.make_package(Path(tmp))
            result = self.activate(package, "--apply")
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual((target / "server.py").read_text(encoding="utf-8"), "old")

    def test_apply_backs_up_and_replaces(self):
        with tempfile.TemporaryDirectory() as tmp:
            package, target = self.make_package(Path(tmp))
            result = self.activate(package, "--apply", "--confirm-live-write")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual((target / "server.py").read_text(encoding="utf-8"), "new")
            record = json.loads((target / "v2_activation_record.json").read_text(encoding="utf-8"))
            self.assertEqual(record["restart_8191"], False)
            self.assertEqual(record["generate_images"], False)
            self.assertEqual((Path(record["backup"]) / "server.py").read_text(encoding="utf-8"), "old")

    def test_server_imports_under_isolated_mode(self):
        server = ROOT / "zmf-backend/server.py"
        result = subprocess.run(
            [sys.executable, "-I", "-c", f"import runpy; runpy.run_path({str(server)!r}, run_name='zmf_import_test')"],
            capture_output=True, text=True, check=False,
        )
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_packaged_server_imports_under_isolated_mode(self):
        with tempfile.TemporaryDirectory() as tmp:
            package = Path(tmp) / "package"
            target = Path(tmp) / "target"
            target.mkdir()
            built = subprocess.run(
                [sys.executable, str(PACKAGE), "--output", str(package), "--target", str(target)],
                capture_output=True, text=True, check=False,
            )
            self.assertEqual(built.returncode, 0, built.stderr)
            self.assertTrue((package / "experiment_v2.py").is_file())
            self.assertTrue((package / "experiment_review.py").is_file())
            self.assertTrue((package / "experiment_review.html").is_file())
            self.assertTrue((package / "night_experiment_control.py").is_file())
            self.assertTrue((package / "night_experiment_control.html").is_file())
            result = subprocess.run(
                [sys.executable, "-I", "-c", f"import runpy; runpy.run_path({str(package / 'server.py')!r}, run_name='zmf_import_test')"],
                capture_output=True, text=True, check=False,
            )
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_target_drift_aborts_before_write(self):
        with tempfile.TemporaryDirectory() as tmp:
            package, target = self.make_package(Path(tmp))
            (target / "server.py").write_text("drift", encoding="utf-8")
            result = self.activate(package, "--apply", "--confirm-live-write")
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("目标已漂移", result.stderr)
            self.assertEqual((target / "server.py").read_text(encoding="utf-8"), "drift")


if __name__ == "__main__":
    unittest.main()
