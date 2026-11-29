# -*- coding: utf-8 -*-
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import task_output as to
import v2_runner as runner
import wallpaper_spec as ws


class V2RunnerTests(unittest.TestCase):
    def plan(self, tmp):
        hub = runner.load_hub()
        recipe = next(q for q in hub["RECIPES"] if q.get("auto") and not ws.is_blocked_style(q["style"]))
        path = Path(tmp) / "plan.json"
        theme = "一位身着红袍的侠女立于云海崖边，衣摆层叠，金色纹样沿领袖与袖口展开，发冠轮廓清晰，面部朝向画面右前方，整体形成鲜明而稳定的人物剪影"
        path.write_text(json.dumps({"items": [{
            "id": "T1", "recipe": recipe["id"], "theme": theme,
            "hero_subject": "一位身着红袍的侠女立于云海崖边，金色纹样与发冠形成清晰剪影",
            "hero_action": "侠女静立崖边，衣摆沿风向展开",
            "hero_relation": "人物位于画面中心，云海与远山退居远景",
            "visual_hook": "红袍人物与金色纹样在青蓝云海中形成唯一高对比焦点",
            "moss_seed": 101, "krea2_seed": 202, "krea2_start_at_step": 4,
        }]}, ensure_ascii=False), encoding="utf-8")
        return path

    def test_catalog_matches_server_active_pool(self):
        hub = runner.load_hub()
        self.assertEqual(hub["POOL_REVISION"], runner.gallery_server.current_catalog()["POOL_REVISION"])
        self.assertTrue(all(not ws.is_blocked_style(q["style"]) for q in hub["RECIPES"]))

    def test_dry_run_builds_task_and_two_outputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            plan = self.plan(tmp)
            bundle = runner.build(plan)
            self.assertEqual(len(bundle["tasks"]), 1)
            self.assertEqual(len(bundle["outputs"]), 2)
            to.validate_pair(bundle["tasks"][0], bundle["outputs"])
            runner.write_bundle(bundle, Path(tmp) / "out")
            self.assertTrue((Path(tmp) / "out/tasks.json").exists())
            self.assertTrue((Path(tmp) / "out/outputs.json").exists())
            self.assertFalse((Path(tmp) / "out/submissions.json").exists())

    def test_resume_preserves_accepted_outputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            plan = self.plan(tmp)
            bundle = runner.build(plan)
            out = Path(tmp) / "out"
            runner.write_bundle(bundle, out)
            (out / "submissions.json").write_text(json.dumps([{
                "task_id": "T1", "state": "accepted", "prompt_id": "already-done",
            }]), encoding="utf-8")
            with patch.object(runner, "api") as api:
                runner.run(bundle, out, "http://example.invalid", 3)
            api.assert_not_called()
            outputs = json.loads((out / "outputs.json").read_text(encoding="utf-8"))["outputs"]
            self.assertTrue(all(x["state"] == "accepted" and x["prompt_id"] == "already-done" for x in outputs))

    def test_run_records_prompt_id_for_both_outputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            plan = self.plan(tmp)
            bundle = runner.build(plan)
            out = Path(tmp) / "out"
            runner.write_bundle(bundle, out)
            response = {"ok": True, "prompt_id": "prompt-1", "workflow_graph_sha256": runner.workflow_v2.CANDIDATE_GRAPH_SHA256,
                        "moss_seed": 101, "krea2_seed": 202, "krea2_start_at_step": 4}
            with patch.object(runner, "api", return_value=response) as api:
                runner.run(bundle, out, "http://example.invalid", 1)
            self.assertEqual(api.call_count, 1)
            self.assertEqual(api.call_args.args[1], "/api/generate_dual_v2")
            submissions = json.loads((out / "submissions.json").read_text(encoding="utf-8"))
            self.assertEqual(submissions[0]["state"], "accepted")
            self.assertTrue(all(x["state"] == "accepted" and x["prompt_id"] == "prompt-1" for x in bundle["outputs"]))


if __name__ == "__main__":
    unittest.main()
