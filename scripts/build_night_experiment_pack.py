# -*- coding: utf-8 -*-
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUTPUT = ROOT / "evidence/v2_candidate/night_experiment_pack_20261129.json"

EXPERIMENTS = [
    {
        "id": "X5",
        "title": "提示词 token 与截断审计",
        "kind": "audit_only",
        "outputs": 0,
        "requires_generation": False,
        "evidence": ["tokenizer", "max_length", "special_tokens", "truncation_behavior"],
    },
    {
        "id": "X1",
        "title": "Krea2 start_at_step 对照",
        "kind": "m2_only",
        "source_m1_count": 10,
        "variants_per_source": 3,
        "outputs": 30,
        "requires_generation": True,
        "guard": "只改 start_at_step；M1 源图、prompt、seed、CFG、sampler、scheduler 固定",
    },
    {
        "id": "X7",
        "title": "缩放与 VAE 往返损失对照",
        "kind": "paired_control",
        "task_count": 5,
        "arms": ["bicubic_only", "bicubic_plus_qwen_vae_roundtrip"],
        "outputs": 10,
        "requires_generation": True,
        "guard": "两臂使用同一 M1 源图与同一 1.5× bicubic 缩放",
    },
    {
        "id": "X4",
        "title": "负向词条件清理对照",
        "kind": "m1_only",
        "outputs": 23,
        "requires_generation": True,
        "guard": "MOSS 负向支持与否定语义反应仍标为未核实；自动分不得写人工字段",
    },
    {
        "id": "X2",
        "title": "英文散文编译器对照",
        "kind": "m1_only",
        "outputs": 54,
        "requires_generation": True,
        "guard": "只比较编译结果，不改变模型、SFT、LoRA、steps、CFG、分辨率",
    },
    {
        "id": "X3",
        "title": "输出模式三臂/两臂对照",
        "kind": "dual_output",
        "full": {"task_count": 60, "outputs": 120},
        "reduced": {"task_count": 40, "outputs": 80},
        "outputs": 120,
        "requires_generation": True,
        "guard": "bbox 仅实验模式；y 轴未核实前不得作为默认",
    },
    {
        "id": "X6",
        "title": "MOSS LoRA 消融",
        "kind": "dual_output",
        "task_count": 80,
        "outputs": 160,
        "requires_generation": True,
        "guard": "只消融两个 M1 LoRA；Balanced 逐层权重冻结，不修改 MOSSMergePreset",
    },
]


def total_without_x6(reduced=False):
    x3 = 80 if reduced else 120
    return sum(item["outputs"] for item in EXPERIMENTS if item["id"] not in ("X3", "X6")) + x3


def main():
    without_x6 = total_without_x6()
    without_x6_reduced = total_without_x6(reduced=True)
    with_x6 = without_x6 + 160
    with_x6_reduced = without_x6_reduced + 160
    assert (without_x6, without_x6_reduced, with_x6, with_x6_reduced) == (237, 197, 397, 357)
    pack = {
        "schema_version": "1.0",
        "date": "2026-11-29",
        "status": "planned_not_run",
        "production_workflow_sha256": "78992238130316f39bbbe70170e58e8f3072dfe13b13e1eb9bfbafb982cc83fd",
        "candidate_workflow_sha256": "b7247dfb3b07f22c32269578fd4bc6c3cb66b7f446d314b60c851ba06ffb3d77",
        "budget": {
            "without_x6_full_x3": without_x6,
            "without_x6_reduced_x3": without_x6_reduced,
            "with_x6_full_x3": with_x6,
            "with_x6_reduced_x3": with_x6_reduced,
        },
        "execution": {
            "run": False,
            "restart_8191": False,
            "modify_formal_workflow": False,
            "note": "本文件只描述夜间实验任务包；任何真实提交须另行明确批准。",
        },
        "experiments": EXPERIMENTS,
    }
    OUTPUT.parent.mkdir(parents=True, exist_ok=True)
    OUTPUT.write_text(json.dumps(pack, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"output": str(OUTPUT), "budget": pack["budget"], "status": pack["status"]}, ensure_ascii=False))


if __name__ == "__main__":
    main()
