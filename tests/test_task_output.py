# -*- coding: utf-8 -*-
from pathlib import Path
import sys
import unittest

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import task_output as to


class TaskOutputTests(unittest.TestCase):
    def pair(self):
        task = to.new_task(
            task_id="T1", created_at="2026-11-29T00:00:00+08:00", theme="红袍人物",
            recipe_id="R1", source_asset_ids=["S1"], spec={"hero_subject": "红袍人物"},
            prompt="compiled prompt", negative_prompt="text, watermark", compiler_version="test",
            source_data_hash="a" * 64, pool_revision="pool", profile_sha256="b" * 64,
            workflow_graph_sha256="c" * 64, moss_seed=1, krea2_seed=2, krea2_start_at_step=5,
        )
        outputs = [to.new_output(task_id="T1", stage=stage, created_at=task["created_at"]) for stage in ("M1", "M2")]
        return task, outputs

    def test_valid_pair(self):
        task, outputs = self.pair()
        to.validate_pair(task, outputs)
        self.assertEqual(len(outputs), 2)

    def test_automatic_pass_cannot_select_human_output(self):
        _, outputs = self.pair()
        outputs[0]["automatic_verdict"]["pass"] = True
        outputs[0]["human_selection"]["selected"] = True
        with self.assertRaises(to.RecordError):
            to.validate_output(outputs[0])

    def test_completed_output_requires_file_evidence(self):
        _, outputs = self.pair()
        outputs[0]["state"] = "completed"
        with self.assertRaises(to.RecordError):
            to.validate_output(outputs[0])
        outputs[0].update(filename="T1_M1.png", sha256="d" * 64, width=1360, height=768)
        to.validate_output(outputs[0])

    def test_pair_rejects_task_id_mismatch(self):
        task, outputs = self.pair()
        outputs[0]["task_id"] = "OTHER"
        with self.assertRaises(to.RecordError):
            to.validate_pair(task, outputs)

    def test_extra_fields_are_rejected(self):
        task, _ = self.pair()
        task["selected"] = True
        with self.assertRaises(to.RecordError):
            to.validate_task(task)


if __name__ == "__main__":
    unittest.main()
