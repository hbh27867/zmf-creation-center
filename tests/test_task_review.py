# -*- coding: utf-8 -*-
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'zmf-backend'))
import task_output
import task_review


class TaskReviewTests(unittest.TestCase):
    def make_run(self, root):
        run = root / "run"
        run.mkdir()
        task = task_output.new_task(
            task_id="T1", created_at="2026-11-29T00:00:00+08:00",
            theme="红袍人物立于云海", recipe_id="R1", source_asset_ids=["S1"],
            spec={"hero_subject": "红袍人物"}, prompt="compiled prompt", negative_prompt="text, watermark",
            compiler_version="1.0", source_data_hash="a" * 64, pool_revision="p",
            profile_sha256="b" * 64, workflow_graph_sha256="c" * 64,
            moss_seed=1, krea2_seed=2, krea2_start_at_step=5,
        )
        outputs = [task_output.new_output(task_id="T1", stage=stage,
                                         created_at="2026-11-29T00:00:00+08:00")
                   for stage in ("M1", "M2")]
        outputs[0].update(state="completed", filename="ZMF_V2_T1_M1_00001_.png",
                          sha256="d" * 64, width=1344, height=768)
        for output in outputs:
            task_output.validate_output(output)
        (run / "tasks.json").write_text(json.dumps({"schema_version": "1.0", "tasks": [task]}, ensure_ascii=False), encoding="utf-8")
        (run / "outputs.json").write_text(json.dumps({"schema_version": "1.0", "outputs": outputs}, ensure_ascii=False), encoding="utf-8")
        return run, task, outputs

    def test_load_and_save_keep_automatic_verdict_separate(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, task, outputs = self.make_run(root)
            with patch.object(task_review, "RUN_ROOT", root):
                loaded = task_review.load_run(str(run))
                self.assertEqual(loaded["outputs"][0]["image_url"], "/img/ZMF_V2_T1_M1_00001_.png")
                saved = task_review.save_selection(str(run), "T1_M1", "selected")
                self.assertEqual(len(saved), 2)
                self.assertTrue(all(output["human_selection"]["selected"] for output in saved))
                self.assertEqual(saved[0]["automatic_verdict"]["pass"], False)
                reloaded = task_review.load_run(str(run))
                self.assertTrue(all(row["output"]["human_selection"]["selection"] == "selected" for row in reloaded["outputs"]))
                saved = task_review.save_selection(str(run), "T1_M2", "backup")
                self.assertEqual({output["human_selection"]["selection"] for output in saved}, {"backup"})
                saved = task_review.save_selection(str(run), "T1_M2", None)
                self.assertEqual({output["human_selection"]["selection"] for output in saved}, {None})

    def test_path_outside_root_is_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            with patch.object(task_review, "RUN_ROOT", root / "allowed"):
                with self.assertRaises(task_review.ReviewError):
                    task_review.load_run(str(root))

    def test_invalid_selection_and_missing_output_are_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            run, _, _ = self.make_run(root)
            with patch.object(task_review, "RUN_ROOT", root):
                with self.assertRaises(task_review.ReviewError):
                    task_review.save_selection(str(run), "T1_M1", "approved")
                with self.assertRaises(task_review.ReviewError):
                    task_review.save_selection(str(run), "missing", "selected")


if __name__ == "__main__":
    unittest.main()
