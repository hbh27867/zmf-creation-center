# -*- coding: utf-8 -*-
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SOURCE = Path(r"C:\Users\hello Teng\3D Objects\ComfyUI-aki-v3-IntelArc_20261031\ComfyUI-aki-v3-IntelArc\ComfyUI\user\default\workflows\zmf-default-mj45-v2-api.json")
SOURCE_SHA256 = "92a233d9b91b6b5a4f22b53b9644d2658b7bccdf276e8506e567ec8d118009d3"
OUTPUT = ROOT / "evidence/v2_candidate/api_graph_mj45_v2_parameterized.json"


def main():
    raw = SOURCE.read_bytes()
    actual = hashlib.sha256(raw).hexdigest()
    if actual != SOURCE_SHA256:
        raise RuntimeError(f"source graph hash changed: {actual}")
    graph = json.loads(raw.decode("utf-8"))
    expected = {
        "16": {"class_type": "KSampler"},
        "26": {"class_type": "CLIPTextEncode"},
        "276": {"class_type": "KSamplerAdvanced"},
    }
    for node_id, contract in expected.items():
        if graph[node_id]["class_type"] != contract["class_type"]:
            raise RuntimeError(f"node {node_id} contract changed")
    OUTPUT.parent.mkdir(parents=True, exist_ok=True)
    with OUTPUT.open("w", encoding="utf-8", newline="\n") as handle:
        handle.write(json.dumps(graph, ensure_ascii=False, indent=2) + "\n")
    print(OUTPUT)
    print(hashlib.sha256(OUTPUT.read_bytes()).hexdigest())


if __name__ == "__main__":
    main()
