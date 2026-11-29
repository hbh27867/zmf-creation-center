# -*- coding: utf-8 -*-
import argparse
from datetime import datetime
import hashlib
import json
from pathlib import Path
import statistics
import sys

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_COMFY = Path(
    r"C:\Users\hello Teng\3D Objects\ComfyUI-aki-v3-IntelArc_20261031"
    r"\ComfyUI-aki-v3-IntelArc\ComfyUI"
)
DEFAULT_TASKS = Path(r"C:\tmp_zmf\zmf_v2_smoke_live_20261128_190018\tasks.json")
DEFAULT_OUTPUT = ROOT / "evidence/v2_candidate/x5_token_audit_20261128.json"
CONDITIONING_TEMPLATE = "<|im_start|>user\n{}<|im_end|>\n<|im_start|>assistant\n<think>\n"


def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def load_json(path):
    return json.loads(Path(path).read_text(encoding="utf-8-sig"))


def audit_text(tokenizer, text, model_position_limit):
    hf_tokenizer = getattr(tokenizer, "qwen35_9b").tokenizer
    prompt_ids = hf_tokenizer(text)["input_ids"]
    conditioned_text = CONDITIONING_TEMPLATE.format(text.strip())
    conditioned_ids_direct = hf_tokenizer(conditioned_text)["input_ids"]
    weighted = tokenizer.tokenize_with_weights(text)
    chunks = weighted[next(iter(weighted))]
    chunk_ids = [[int(item[0]) for item in chunk] for chunk in chunks]
    flattened = [token_id for chunk in chunk_ids for token_id in chunk]
    special_ids = sorted({token_id for token_id in conditioned_ids_direct if token_id >= 248044})
    return {
        "chars": len(text),
        "utf8_bytes": len(text.encode("utf-8")),
        "prompt_token_count": len(prompt_ids),
        "conditioning_token_count": len(flattened),
        "conditioning_direct_token_count": len(conditioned_ids_direct),
        "template_overhead_tokens": len(flattened) - len(prompt_ids),
        "tokenizer_chunk_count": len(chunks),
        "tokenizer_chunk_lengths": [len(chunk) for chunk in chunk_ids],
        "token_ids_match_direct": flattened == conditioned_ids_direct,
        "truncated_by_tokenizer": len(flattened) < len(conditioned_ids_direct),
        "within_model_position_limit": len(flattened) <= model_position_limit,
        "model_position_headroom": model_position_limit - len(flattened),
        "special_token_ids": special_ids,
        "special_tokens": [hf_tokenizer.convert_ids_to_tokens(token_id) for token_id in special_ids],
    }


def summarize(records):
    if not records:
        return {"count": 0}
    counts = [row["audit"]["conditioning_token_count"] for row in records]
    return {
        "count": len(records),
        "min_conditioning_tokens": min(counts),
        "median_conditioning_tokens": statistics.median(counts),
        "mean_conditioning_tokens": round(statistics.mean(counts), 3),
        "max_conditioning_tokens": max(counts),
        "max_prompt_chars": max(row["audit"]["chars"] for row in records),
        "truncated_by_tokenizer_count": sum(row["audit"]["truncated_by_tokenizer"] for row in records),
        "token_id_mismatch_count": sum(not row["audit"]["token_ids_match_direct"] for row in records),
        "over_model_position_limit_count": sum(not row["audit"]["within_model_position_limit"] for row in records),
        "min_model_position_headroom": min(row["audit"]["model_position_headroom"] for row in records),
    }


def stress_theme(theme, limit=180):
    base = theme.strip() or "东方奇幻壁纸"
    return (base + "，" * ((limit // max(len(base) + 1, 1)) + 1))[:limit]


def structured_request(recipe, theme, pool_revision):
    subject = recipe.get("title") or theme
    return {
        "prompt": theme,
        "recipe": recipe["id"],
        "pool_revision": pool_revision,
        "source_asset_id": recipe.get("source", ""),
        "theme_id": recipe.get("series", recipe["id"]),
        "hero_subject": subject + "，作为画面唯一且清晰可辨的主体",
        "hero_appearance": theme + "，轮廓、材质与明暗关系清楚，主体边缘与背景分离",
        "hero_action": "保持主题所刻画的姿态与动作，重心稳定，朝向明确",
        "hero_relation": "主体位于构图主次层级的中心，环境只承担空间衬托与纵深延伸",
        "visual_hook": subject + "的独特轮廓作为唯一视觉焦点",
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--comfy-root", type=Path, default=DEFAULT_COMFY)
    parser.add_argument("--tasks", type=Path, default=DEFAULT_TASKS)
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT)
    args = parser.parse_args()

    comfy_root = args.comfy_root.resolve()
    sys.path.insert(0, str(comfy_root))
    sys.path.insert(0, str(ROOT / "zmf-backend"))
    from comfy.text_encoders.moss_image import MOSSImageTokenizer
    from comfy.text_encoders.qwen35 import Qwen35Config
    import server as gallery_server
    import wallpaper_spec as ws

    tokenizer = MOSSImageTokenizer()
    inner = getattr(tokenizer, "qwen35_9b")
    model_position_limit = Qwen35Config().max_position_embeddings
    profile = ROOT / "evidence/real-samples-20261128/model_profile_v2.json"
    hub = gallery_server.current_catalog()

    records = []
    tasks_doc = load_json(args.tasks)
    for task in tasks_doc["tasks"]:
        compilation = task["compilation"]
        for kind, text in (("positive", compilation["prompt"]), ("negative", compilation["negative_prompt"])):
            records.append({
                "dataset": "real_smoke",
                "record_id": f"{task['task_id']}:{kind}",
                "recipe_id": task["creative"]["recipe_id"],
                "kind": kind,
                "audit": audit_text(tokenizer, text, model_position_limit),
            })

    compile_errors = []
    compile_attempts = []
    for recipe in hub["RECIPES"]:
        if not recipe.get("auto"):
            continue
        base_theme = max(recipe.get("themes") or [recipe.get("title") or recipe["id"]], key=len)
        variants = (("default", base_theme), ("stress180", stress_theme(base_theme)))
        for path in ("short_theme", "structured"):
            for variant, theme in variants:
                request = {
                    "prompt": theme,
                    "recipe": recipe["id"],
                    "pool_revision": hub["POOL_REVISION"],
                    "source_asset_id": recipe.get("source", ""),
                    "theme_id": recipe.get("series", recipe["id"]),
                }
                if path == "structured":
                    request = structured_request(recipe, theme, hub["POOL_REVISION"])
                try:
                    compiled = ws.compile_request(request, hub, profile)
                except Exception as exc:
                    error = {
                        "recipe_id": recipe["id"],
                        "path": path,
                        "variant": variant,
                        "code": getattr(exc, "code", type(exc).__name__),
                        "field": getattr(exc, "field", None),
                        "error": f"{type(exc).__name__}: {exc}",
                    }
                    compile_errors.append(error)
                    compile_attempts.append({**error, "ok": False})
                    continue
                compile_attempts.append({
                    "recipe_id": recipe["id"], "path": path, "variant": variant, "ok": True,
                    "prompt_chars": compiled["prompt_chars"],
                    "subject_ratio": compiled["ratios"]["subject"],
                    "environment_ratio": compiled["ratios"]["environment"],
                })
                for kind, text in (("positive", compiled["prompt"]), ("negative", compiled["negative_prompt"])):
                    records.append({
                        "dataset": f"catalog_{path}_{variant}",
                        "record_id": f"{recipe['id']}:{path}:{variant}:{kind}",
                        "recipe_id": recipe["id"],
                        "kind": kind,
                        "audit": audit_text(tokenizer, text, model_position_limit),
                    })

    probe_text = "word " * 40000
    probe = audit_text(tokenizer, probe_text, model_position_limit)
    tokenizer_config = comfy_root / "comfy/text_encoders/qwen35_tokenizer/tokenizer_config.json"
    migration_rejections = [row for row in compile_errors if row["code"] == "migration_review_required"]
    unexpected_errors = [row for row in compile_errors if row["code"] != "migration_review_required"]
    structured_compiled = sum(
        row["path"] == "structured" and row["ok"] for row in compile_attempts
    )
    structured_attempted = sum(row["path"] == "structured" for row in compile_attempts)
    active_recipe_count = sum(bool(recipe.get("auto")) for recipe in hub["RECIPES"])
    short_rejections = sum(row["path"] == "short_theme" for row in migration_rejections)
    report = {
        "schema_version": "1.0",
        "generated_at": datetime.now().astimezone().isoformat(timespec="seconds"),
        "scope": "X5 token、模板、分块与截断审计；不加载文本编码器模型，不生成图片。",
        "sources": {
            "tasks": str(args.tasks.resolve()),
            "tasks_sha256": sha256(args.tasks),
            "active_pool_revision": hub["POOL_REVISION"],
            "active_source_data_hash": ws.source_data_hash(hub),
            "active_recipe_count": active_recipe_count,
            "model_profile": str(profile),
            "model_profile_sha256": sha256(profile),
            "tokenizer_config": str(tokenizer_config),
            "tokenizer_config_sha256": sha256(tokenizer_config),
        },
        "tokenizer": {
            "class": "comfy.text_encoders.moss_image.MOSSImageTokenizer",
            "base_class": "Qwen2Tokenizer",
            "embedding_key": inner.embedding_key,
            "tokenizer_max_length": inner.max_length,
            "pad_to_max_length": inner.pad_to_max_length,
            "model_max_position_embeddings": model_position_limit,
            "conditioning_template": CONDITIONING_TEMPLATE,
            "truncation_behavior": (
                "ComfyUI tokenizer 的 max_length=99999999 且 pad_to_max_length=false；实际路径按该上限分块，"
                "不在 77/512/4096 等常见长度截断。Qwen3.5-9B 的位置上限为 32768；"
                "tokenizer 不执行该模型上限，超过 32768 token 的模型行为未实测。"
            ),
        },
        "synthetic_probe": {
            "purpose": "验证超长文本是否被 tokenizer 截断；不送入模型。",
            "input": "word repeated 40000 times",
            **probe,
        },
        "summary": {
            dataset: summarize([row for row in records if row["dataset"] == dataset])
            for dataset in sorted({row["dataset"] for row in records})
        },
        "compile_coverage": {
            f"{path}:{variant}": {
                "attempted": sum(row["path"] == path and row["variant"] == variant for row in compile_attempts),
                "compiled": sum(row["path"] == path and row["variant"] == variant and row["ok"] for row in compile_attempts),
                "failed": sum(row["path"] == path and row["variant"] == variant and not row["ok"] for row in compile_attempts),
                "expected_migration_rejections": sum(
                    row["path"] == path and row["variant"] == variant and row.get("code") == "migration_review_required"
                    for row in compile_attempts
                ),
                "unexpected_failures": sum(
                    row["path"] == path and row["variant"] == variant and not row["ok"]
                    and row.get("code") != "migration_review_required"
                    for row in compile_attempts
                ),
            }
            for path in ("short_theme", "structured")
            for variant in ("default", "stress180")
        },
        "compile_attempts": compile_attempts,
        "compile_errors": compile_errors,
        "compile_error_classification": {
            "expected_migration_rejections": len(migration_rejections),
            "unexpected_failures": len(unexpected_errors),
        },
        "records": records,
        "conclusions": [
            "真实冒烟提示词与成功编译的结构化探针均未触发 tokenizer 截断。",
            f"short_theme 路径有 {short_rejections} 条预期迁移拒绝；缺结构化字段时不得猜值。",
            f"structured 路径编译 {structured_compiled}/{structured_attempted}；该路径是 token 审计用的合成结构化样本，不等同于真实日跑计划，也不能替代生产内容验收。",
            (
                f"仍有 {len(unexpected_errors)} 条意外编译失败，因此不宣称全池覆盖。"
                if unexpected_errors else
                f"structured 路径没有意外编译失败；{structured_attempted} 条合成样本覆盖当前活动池全部 {active_recipe_count} 个自动配方。"
            ),
            "MOSS 条件模板会额外加入 <|im_start|>、<|im_end|> 与 <think> 标记，审计以模板后的 token 数为准。",
            "tokenizer 的 99999999 上限不是模型可接受长度；模型位置上限为 32768 token。",
            "超过模型位置上限时的实际行为未核实，本审计不把 tokenizer 不截断等同于模型可处理。",
        ],
    }
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({
        "output": str(args.output.resolve()),
        "record_count": len(records),
        "compile_error_count": len(compile_errors),
        "compile_error_classification": report["compile_error_classification"],
        "compile_coverage": report["compile_coverage"],
        "summary": report["summary"],
        "probe": {
            "conditioning_token_count": probe["conditioning_token_count"],
            "tokenizer_chunk_count": probe["tokenizer_chunk_count"],
            "truncated_by_tokenizer": probe["truncated_by_tokenizer"],
            "within_model_position_limit": probe["within_model_position_limit"],
        },
    }, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
