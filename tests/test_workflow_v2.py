# -*- coding: utf-8 -*-
import json
from pathlib import Path
import sys
import unittest

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import workflow_v2 as wv


class WorkflowV2Tests(unittest.TestCase):
    def test_candidate_hash_and_contracts(self):
        graph = wv.load_candidate_graph()
        self.assertEqual(wv.sha256_file(wv.CANDIDATE_GRAPH), wv.CANDIDATE_GRAPH_SHA256)
        self.assertEqual(graph["16"]["class_type"], "KSampler")
        self.assertEqual(graph["26"]["class_type"], "CLIPTextEncode")
        self.assertEqual(graph["276"]["class_type"], "KSamplerAdvanced")
        self.assertEqual(graph["19"]["inputs"]["multiple"], 8)
        self.assertEqual(graph["357"]["inputs"]["value"], 2.5)

    def test_whitelisted_parameters_are_applied(self):
        graph = wv.build_parameterized_graph({
            "prompt": "一位红袍人物站在云海前",
            "moss_seed": 123,
            "moss_negative_prompt": "text, watermark",
            "krea2_seed": 456,
            "krea2_start_at_step": 4,
            "m1_prefix": "ZMF_V2_TEST_M1",
            "m2_prefix": "ZMF_V2_TEST_M2",
        })
        self.assertEqual(graph["76"]["inputs"]["value"], "一位红袍人物站在云海前")
        self.assertEqual(graph["16"]["inputs"]["seed"], 123)
        self.assertEqual(graph["26"]["inputs"]["text"], "text, watermark")
        self.assertEqual(graph["276"]["inputs"]["noise_seed"], 456)
        self.assertEqual(graph["276"]["inputs"]["start_at_step"], 4)
        self.assertEqual(graph["437"]["inputs"]["filename_prefix"], "ZMF_V2_TEST_M1")
        self.assertEqual(graph["407"]["inputs"]["filename_prefix"], "ZMF_V2_TEST_M2")

    def test_unlisted_override_is_rejected(self):
        with self.assertRaises(wv.WorkflowGuardError):
            wv.build_parameterized_graph({"moss_cfg": 3})

    def test_seed_validation(self):
        for value in (-1, 2 ** 64, True, "123"):
            with self.subTest(value=value), self.assertRaises(wv.WorkflowGuardError):
                wv.build_parameterized_graph({"moss_seed": value})

    def test_start_step_validation(self):
        for value in (-1, 8, True, "5"):
            with self.subTest(value=value), self.assertRaises(wv.WorkflowGuardError):
                wv.build_parameterized_graph({"krea2_start_at_step": value})

    def test_runtime_text_validation(self):
        with self.assertRaises(wv.WorkflowGuardError):
            wv.build_parameterized_graph({"prompt": " "})
        with self.assertRaises(wv.WorkflowGuardError):
            wv.build_parameterized_graph({"m1_prefix": "../escape"})

    def test_guard_allows_whitelisted_mutation(self):
        baseline = wv.load_candidate_graph()
        graph = wv.inject_parameters(baseline, {"moss_seed": 789})
        wv.assert_guard(graph, baseline)

    def test_guard_rejects_non_whitelisted_mutation(self):
        baseline = wv.load_candidate_graph()
        graph = json.loads(json.dumps(baseline))
        graph["357"]["inputs"]["value"] = 3
        with self.assertRaises(wv.WorkflowGuardError):
            wv.assert_guard(graph, baseline)

    def test_profile_candidate_hash_matches(self):
        profile = json.loads((ROOT / "evidence/real-samples-20261128/model_profile_v2.json").read_text(encoding="utf-8"))
        self.assertEqual(profile["workflow"]["parameterized_candidate_sha256"], wv.CANDIDATE_GRAPH_SHA256)
        self.assertEqual(profile["workflow"]["api_variant_sha256"], wv.SOURCE_GRAPH_SHA256)


if __name__ == "__main__":
    unittest.main()
