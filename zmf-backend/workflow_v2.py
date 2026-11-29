# -*- coding: utf-8 -*-
import hashlib
import json
from copy import deepcopy
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[1]
LOCAL_GRAPH = Path(__file__).with_name("api_graph_mj45_v2_parameterized.json")
CANDIDATE_GRAPH = LOCAL_GRAPH if LOCAL_GRAPH.exists() else ROOT / "evidence/v2_candidate/api_graph_mj45_v2_parameterized.json"
SOURCE_GRAPH_SHA256 = "92a233d9b91b6b5a4f22b53b9644d2658b7bccdf276e8506e567ec8d118009d3"
CANDIDATE_GRAPH_SHA256 = "b7247dfb3b07f22c32269578fd4bc6c3cb66b7f446d314b60c851ba06ffb3d77"
PARAMETER_PATHS = {
    "moss_seed": ("16", "inputs", "seed"),
    "moss_negative_prompt": ("26", "inputs", "text"),
    "krea2_seed": ("276", "inputs", "noise_seed"),
    "krea2_start_at_step": ("276", "inputs", "start_at_step"),
}
RUNTIME_PATHS = {
    "prompt": ("76", "inputs", "value"),
    "m1_prefix": ("437", "inputs", "filename_prefix"),
    "m2_prefix": ("407", "inputs", "filename_prefix"),
}
MUTABLE_PATHS = {**PARAMETER_PATHS, **RUNTIME_PATHS}


class WorkflowGuardError(ValueError):
    pass


def sha256_file(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def canonical_json(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def _delete_path(document, path):
    cursor = document
    for key in path[:-1]:
        cursor = cursor[key]
    cursor.pop(path[-1], None)


def _set_path(document, path, value):
    cursor = document
    for key in path[:-1]:
        cursor = cursor[key]
    cursor[path[-1]] = value


def _without_mutable_fields(graph):
    result = deepcopy(graph)
    for path in MUTABLE_PATHS.values():
        _delete_path(result, path)
    return result


def load_candidate_graph(path=None):
    path = Path(path or CANDIDATE_GRAPH)
    actual = sha256_file(path)
    if actual != CANDIDATE_GRAPH_SHA256:
        raise WorkflowGuardError(f"candidate graph hash changed: {actual}")
    graph = json.loads(path.read_text(encoding="utf-8"))
    contracts = {
        "16": "KSampler",
        "26": "CLIPTextEncode",
        "276": "KSamplerAdvanced",
    }
    for node_id, class_type in contracts.items():
        if graph[node_id]["class_type"] != class_type:
            raise WorkflowGuardError(f"node {node_id} contract changed")
    return graph


def inject_parameters(graph, parameters):
    unknown = sorted(set(parameters) - set(MUTABLE_PATHS))
    if unknown:
        raise WorkflowGuardError(f"unapproved workflow overrides: {', '.join(unknown)}")
    result = deepcopy(graph)
    for name, value in parameters.items():
        if name in ("moss_seed", "krea2_seed"):
            if type(value) is not int or not 0 <= value < 2 ** 64:
                raise WorkflowGuardError(f"{name} must be an unsigned 64-bit integer")
        elif name == "krea2_start_at_step":
            steps = result["358"]["inputs"]["value"]
            if type(value) is not int or not 0 <= value < steps:
                raise WorkflowGuardError(f"{name} must be between 0 and {steps - 1}")
        elif name == "moss_negative_prompt":
            if not isinstance(value, str):
                raise WorkflowGuardError(f"{name} must be a string")
        elif name == "prompt":
            if not isinstance(value, str) or not value.strip():
                raise WorkflowGuardError(f"{name} must be a non-empty string")
        elif name in ("m1_prefix", "m2_prefix"):
            if not isinstance(value, str) or not re.fullmatch(r"[A-Za-z0-9_\-]+", value):
                raise WorkflowGuardError(f"{name} contains unsupported characters")
        _set_path(result, MUTABLE_PATHS[name], value)
    return result


def assert_guard(graph, baseline=None):
    baseline = baseline or load_candidate_graph()
    if canonical_json(_without_mutable_fields(graph)) != canonical_json(_without_mutable_fields(baseline)):
        raise WorkflowGuardError("workflow changed outside the approved whitelist")


def build_parameterized_graph(parameters):
    baseline = load_candidate_graph()
    graph = inject_parameters(baseline, parameters)
    assert_guard(graph, baseline)
    return graph
