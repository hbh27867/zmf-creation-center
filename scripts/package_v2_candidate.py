# -*- coding: utf-8 -*-
import argparse
from datetime import datetime
import hashlib
import json
from pathlib import Path
import shutil

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_OUTPUT = Path(r"C:\tmp_zmf\zmf_v2_candidate_20261129")
DEFAULT_TARGET = Path(r"C:\tmp_zmf\gallery")
FILES = {
    "server.py": ROOT / "zmf-backend/server.py",
    "workflow_v2.py": ROOT / "zmf-backend/workflow_v2.py",
    "wallpaper_spec.py": ROOT / "zmf-backend/wallpaper_spec.py",
    "wallpaper_spec.schema.json": ROOT / "zmf-backend/wallpaper_spec.schema.json",
    "wallpaper_spec_config.json": ROOT / "zmf-backend/wallpaper_spec_config.json",
    "rating_feedback.py": ROOT / "zmf-backend/rating_feedback.py",
    "task_output.py": ROOT / "zmf-backend/task_output.py",
    "task_output.schema.json": ROOT / "zmf-backend/task_output.schema.json",
    "task_review.py": ROOT / "zmf-backend/task_review.py",
    "task_review.html": ROOT / "zmf-backend/task_review.html",
    "experiment_v2.py": ROOT / "zmf-backend/experiment_v2.py",
    "experiment_review.py": ROOT / "zmf-backend/experiment_review.py",
    "experiment_review.html": ROOT / "zmf-backend/experiment_review.html",
    "night_experiment_control.py": ROOT / "zmf-backend/night_experiment_control.py",
    "night_experiment_control.html": ROOT / "zmf-backend/night_experiment_control.html",
    "night_core.py": ROOT / "zmf-backend/night_core.py",
    "night_worker.py": ROOT / "zmf-backend/night_worker.py",
    "tracks_api.py": ROOT / "zmf-backend/tracks_api.py",
    "v2_runner.py": ROOT / "zmf-backend/v2_runner.py",
    "model_profile.json": ROOT / "evidence/real-samples-20261128/model_profile.json",
    "model_profile_v2.json": ROOT / "evidence/real-samples-20261128/model_profile_v2.json",
    "api_graph_mj45_v2_parameterized.json": ROOT / "evidence/v2_candidate/api_graph_mj45_v2_parameterized.json",
}
FORMAL_WORKFLOW = Path(
    r"C:\Users\hello Teng\3D Objects\ComfyUI-aki-v3-IntelArc_20261031"
    r"\ComfyUI-aki-v3-IntelArc\ComfyUI\user\default\workflows"
    r"\【在下鱼酥】MJ工作流4.5-V2本机适配.json"
)


def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument("--target", type=Path, default=DEFAULT_TARGET)
    parser.add_argument("--force", action="store_true")
    args = parser.parse_args()
    output = args.output.resolve()
    if output.exists():
        if not args.force:
            raise SystemExit(f"输出目录已存在，未覆盖：{output}")
        shutil.rmtree(output)
    output.mkdir(parents=True)

    entries = []
    for name, source in FILES.items():
        if not source.exists():
            raise SystemExit(f"缺少候选文件：{source}")
        destination = output / name
        shutil.copy2(source, destination)
        target = args.target / name
        entries.append({
            "name": name,
            "source": str(source),
            "sha256": sha256(destination),
            "target": str(target),
            "pre_activation_sha256": sha256(target) if target.exists() else None,
        })

    manifest = {
        "schema_version": "1.0",
        "created_at": datetime.now().astimezone().isoformat(timespec="seconds"),
        "status": "staged_not_activated",
        "target": str(args.target.resolve()),
        "files": entries,
        "formal_workflow": {
            "path": str(FORMAL_WORKFLOW),
            "sha256": sha256(FORMAL_WORKFLOW) if FORMAL_WORKFLOW.exists() else None,
        },
        "notes": [
            "本目录只暂存候选文件，不包含 manifest、评分、ledger、API key 或历史图片。",
            "激活脚本默认 dry-run；覆盖前校验目标哈希，覆盖后不自动重启 8191。",
        ],
    }
    (output / "deployment_manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    print(json.dumps({
        "output": str(output),
        "file_count": len(entries),
        "status": manifest["status"],
        "formal_workflow_sha256": manifest["formal_workflow"]["sha256"],
    }, ensure_ascii=False))


if __name__ == "__main__":
    main()
