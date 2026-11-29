# -*- coding: utf-8 -*-
import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import experiment_review


class ExperimentReviewTests(unittest.TestCase):
    def make_run(self, root):
        run = root / "run"
        run.mkdir()
        rows = []
        for ident, variant in (("X6_T001_WITH_LORA", "baseline"), ("X6_T001_NO_LORA", "no_moss_loras")):
            filename = ident + ".png"
            data = ("image:" + ident).encode()
            (run / filename).write_bytes(data)
            rows.append({
                "id": ident, "variant": variant, "output_stages": ["M1"], "status": "done",
                "pair_id": "T001", "source_asset_id": "S1", "parameters": {"prompt": "test", "moss_seed": 42},
                "fixed_parameters": {}, "human_review": {"selection": None, "selected": False},
                "files": [{"stage": "M1", "filename": filename, "sha256": hashlib.sha256(data).hexdigest(), "bytes": len(data)}],
            })
        (run / "ledger.json").write_text(json.dumps(rows, ensure_ascii=False), encoding="utf-8")
        return run, rows

    def test_paired_arms_load_and_save_independently(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, _ = self.make_run(root)
            with patch.object(experiment_review, "RUN_ROOT", root):
                loaded = experiment_review.load_run(str(run))
                self.assertEqual(len(loaded["outputs"]), 2)
                self.assertEqual({row["pair_id"] for row in loaded["outputs"]}, {"T001"})
                self.assertTrue(all(row["image_url"].startswith("/api/v2/experiment-image?") for row in loaded["outputs"]))
                self.assertEqual(experiment_review.read_image(str(run), "X6_T001_WITH_LORA.png"), b"image:X6_T001_WITH_LORA")
                saved = experiment_review.save_selection(str(run), "X6_T001_WITH_LORA", "selected")
                self.assertTrue(saved["human_selection"]["selected"])
                reloaded = experiment_review.load_run(str(run))
                self.assertEqual({row["output_id"]: row["human_selection"]["selection"] for row in reloaded["outputs"]},
                                 {"X6_T001_WITH_LORA": "selected", "X6_T001_NO_LORA": None})
                cleared = experiment_review.save_selection(str(run), "X6_T001_WITH_LORA", None)
                self.assertFalse(cleared["human_selection"]["selected"])

    def test_image_path_requires_completed_ledger_filename(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, _ = self.make_run(root)
            with patch.object(experiment_review, "RUN_ROOT", root):
                self.assertEqual(experiment_review.image_path(str(run), "X6_T001_WITH_LORA.png"), (run / "X6_T001_WITH_LORA.png").resolve())
                for filename in ("../ledger.json", "missing.png", "X6_T001_WITH_LORA.png/extra"):
                    with self.assertRaises(experiment_review.ReviewError):
                        experiment_review.image_path(str(run), filename)

    def test_hash_mismatch_blocks_review(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, _ = self.make_run(root)
            (run / "X6_T001_WITH_LORA.png").write_bytes(b"changed")
            with patch.object(experiment_review, "RUN_ROOT", root):
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.save_selection(str(run), "X6_T001_WITH_LORA", "selected")
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.image_path(str(run), "X6_T001_WITH_LORA.png")
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.read_image(str(run), "X6_T001_WITH_LORA.png")

    def test_duplicate_filename_across_rows_is_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, rows = self.make_run(root)
            rows[1]["files"] = [dict(rows[0]["files"][0])]
            (run / "ledger.json").write_text(json.dumps(rows, ensure_ascii=False), encoding="utf-8")
            with patch.object(experiment_review, "RUN_ROOT", root):
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.load_run(str(run))
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.read_image(str(run), rows[0]["files"][0]["filename"])

    def test_stale_recovery_snapshot_preserves_human_selection(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, rows = self.make_run(root)
            stale = json.loads(json.dumps(rows))
            with patch.object(experiment_review, "RUN_ROOT", root):
                experiment_review.save_selection(str(run), "X6_T001_WITH_LORA", "selected")
                stale[1]["completed_at"] = "2026-11-28T23:00:00+08:00"
                experiment_review.ex.write_ledger_row(run / "ledger.json", stale[1])
                reloaded = experiment_review.load_run(str(run))
            selected = next(row for row in reloaded["outputs"] if row["output_id"] == "X6_T001_WITH_LORA")
            self.assertEqual(selected["human_selection"]["selection"], "selected")

    def test_symlinked_output_is_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, _ = self.make_run(root)
            target = run / "X6_T001_WITH_LORA.png"
            real = root / "real.png"
            target.rename(real)
            try:
                target.symlink_to(real)
            except OSError:
                self.skipTest("symlink creation is unavailable")
            with patch.object(experiment_review, "RUN_ROOT", root):
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.image_path(str(run), target.name)

    def test_invalid_selection_missing_output_and_outside_path_are_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, _ = self.make_run(root)
            with patch.object(experiment_review, "RUN_ROOT", root):
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.save_selection(str(run), "X6_T001_WITH_LORA", "approved")
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.save_selection(str(run), "missing", "selected")
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.load_run(str(root))

    def test_unfinished_output_cannot_be_reviewed(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, rows = self.make_run(root)
            rows[0]["status"] = "accepted"
            rows[0]["files"] = []
            (run / "ledger.json").write_text(json.dumps(rows, ensure_ascii=False), encoding="utf-8")
            with patch.object(experiment_review, "RUN_ROOT", root):
                with self.assertRaises(experiment_review.ReviewError):
                    experiment_review.save_selection(str(run), "X6_T001_WITH_LORA", "selected")


if __name__ == "__main__":
    unittest.main()
