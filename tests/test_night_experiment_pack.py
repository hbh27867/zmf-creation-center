# -*- coding: utf-8 -*-
import json
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[1]


class NightExperimentPackTests(unittest.TestCase):
    def test_budget_and_safety_flags(self):
        path = ROOT / "evidence/v2_candidate/night_experiment_pack_20261129.json"
        pack = json.loads(path.read_text(encoding="utf-8"))
        self.assertEqual(pack["status"], "planned_not_run")
        self.assertEqual(pack["execution"]["run"], False)
        self.assertEqual(pack["execution"]["restart_8191"], False)
        self.assertEqual(pack["budget"], {
            "without_x6_full_x3": 237,
            "without_x6_reduced_x3": 197,
            "with_x6_full_x3": 397,
            "with_x6_reduced_x3": 357,
        })
        self.assertEqual({x["id"] for x in pack["experiments"]}, {"X5", "X1", "X7", "X4", "X2", "X3", "X6"})
        self.assertEqual(pack["supplemental_experiments"][0]["id"], "Y_PROBE")
        self.assertFalse(pack["supplemental_experiments"][0]["included_in_original_budget"])
        self.assertEqual(pack["review"]["selection_scope"], "每个实验臂独立 selected / backup / rejected")
        self.assertFalse(pack["review"]["automatic_verdict_writes_human_fields"])


if __name__ == "__main__":
    unittest.main()
