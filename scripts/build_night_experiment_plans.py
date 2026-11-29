# -*- coding: utf-8 -*-
import json
from copy import deepcopy
from pathlib import Path
import sys
from urllib.request import urlopen

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "zmf-backend"))
import experiment_v2 as ex
import wallpaper_spec as ws
import workflow_v2 as wv

OUT = ROOT / "evidence/v2_candidate/experiment_plans"
GALLERY = "http://127.0.0.1:8191"
SOURCE_RUNS = {
    "X1": "ZMF_CREATIVE20_20261128",
    "X7": "ZMF_CREATIVE20_20261128",
    "X4": "ZMF_DAILY_20261127",
    "X6": "ZMF_DAILY_20261127",
}


def write_graphs():
    directory = ROOT / "evidence/v2_candidate/experiment_graphs"
    directory.mkdir(parents=True, exist_ok=True)
    graphs = {}
    for name, stages, variant in (
        ("baseline_dual", ("M1", "M2"), "baseline"),
        ("baseline_m1", ("M1",), "baseline"),
        ("baseline_m2", ("M2",), "baseline"),
        ("bicubic_only_m2", ("M2",), "bicubic_only"),
        ("qwen_roundtrip_m2", ("M2",), "bicubic_plus_qwen_vae_roundtrip"),
        ("no_moss_loras_dual", ("M1", "M2"), "no_moss_loras"),
    ):
        graph = ex.build_graph(variant, stages, "source.png")
        path = directory / (name + ".json")
        path.write_text(json.dumps(graph, ensure_ascii=False, indent=2) + "\n", encoding="utf-8", newline="\n")
        graphs[name] = {"file": path.name, "sha256": ex.digest(path.read_bytes()),
                        "graph_sha256": ex.graph_hash(graph), "variant": variant,
                        "output_stages": list(stages)}
    ex.atomic_json(directory / "manifest.json", {"schema_version": "1.0", "graphs": graphs})


def gallery_rows():
    manifest = ex.request(GALLERY, "/manifest.json")
    batches = sorted(manifest["batches"], key=lambda batch: max(
        (Path(image.get("file", "")).stem for prompt in batch.get("prompts", []) for image in prompt.get("images", [])), default=""))
    output_dir = Path(manifest["outputDir"])
    result = {}
    for batch in batches:
        for prompt in batch.get("prompts", []):
            m1 = [image for image in prompt.get("images", []) if image.get("mode", "").startswith("MOSS")]
            if len(m1) == 1:
                filename = m1[0]["file"]
                if not isinstance(filename, str) or not ex.OUTPUT_FILENAME.fullmatch(filename):
                    raise ValueError("图库 manifest 含非法图片文件名")
                path = ex.safe_path(output_dir / filename, output_dir, must_exist=True)
                result.setdefault(filename.rsplit("_M1_", 1)[0].rsplit("_T", 1)[0], []).append({
                    "filename": path.name, "path": str(path), "sha256": ex.digest(ex.read_regular_file(path)),
                    "prompt": prompt.get("prompt", ""),
                })
    return result


def bilingual_pairs():
    path = Path(r"C:\Users\hello Teng\Documents\UP主风格研究\data.js")
    text = path.read_text(encoding="utf-8-sig")
    rows = json.JSONDecoder().raw_decode(text[text.index("["):])[0]
    grouped = {}
    for row in rows:
        ann = row.get("ann", {})
        zh, en = ann.get("prompt_moss"), ann.get("prompt_en")
        source = row.get("source_frame_sha256") or row.get("source_sha256")
        if not isinstance(zh, str) or not isinstance(en, str) or not zh.strip() or not en.strip() or not source:
            continue
        if len(zh) > 4000 or len(en) > 4000:
            continue
        grouped.setdefault(row.get("series", ""), []).append({
            "key": f"{row['bvid']}/s{row['scene']:02d}", "series": row.get("series", ""),
            "title": ann.get("title", ""), "zh": zh, "en": en, "source_sha256": source,
        })
    selected = []
    seen = set()
    while len(selected) < 27:
        added = False
        for series in sorted(grouped):
            candidates = grouped[series]
            if not candidates:
                continue
            row = candidates.pop(0)
            if row["key"] in seen or row["zh"] == row["en"]:
                continue
            seen.add(row["key"])
            selected.append(row)
            added = True
            if len(selected) == 27:
                break
        if not added:
            break
    if len(selected) != 27:
        raise ValueError("不足 27 组真实中英文成稿")
    return selected


def structured_tasks():
    import urllib.request
    with urllib.request.urlopen(GALLERY + "/handraw/gallery/zmf-data.js") as response:
        text = response.read().decode("utf-8")
    hub = json.JSONDecoder().raw_decode(text[text.index("{"):])[0]
    recipes = {row["id"]: row for row in hub["RECIPES"] if row.get("auto")}
    daily = ex.read_json(Path(r"C:\tmp_zmf\zmf_mj45_v2_daily_20261127\catalog.json"))
    profile = ROOT / "evidence/real-samples-20261128/model_profile_v2.json"
    specs = []
    seen_themes = set()
    for row in daily:
        recipe = recipes.get(row.get("recipe"))
        theme = row.get("theme_zh")
        if not recipe or not isinstance(theme, str) or not theme.strip() or theme in seen_themes:
            continue
        try:
            spec = ws.spec_from_recipe(hub, recipe, theme, profile)
            spec.update(id=row["key"], theme_id=theme, hero_subject=theme,
                        hero_appearance=row.get("theme_en") or theme,
                        hero_action="以主题所述姿态保持主体动作清晰",
                        hero_relation="主体与主题场景形成明确主次关系",
                        visual_hook=theme + "的主题轮廓作为唯一视觉焦点",
                        focal_position="center", output_mode="natural")
            ws.compile_wallpaper_spec(spec, hub, profile)
        except (ValueError, KeyError):
            continue
        seen_themes.add(theme)
        specs.append(spec)
    report = ws.dedup_report(specs)
    rejected = {row["index"] for row in report["rejected"]}
    accepted = [row for index, row in enumerate(specs) if index not in rejected]
    if len(accepted) < 60:
        raise ValueError(f"去重后仅 {len(accepted)} 个结构化任务，不足 60")
    return hub, accepted[:60], profile


def make_plan(experiment_id, rows):
    items = []
    for row in rows:
        items.append({"id": row["id"], "variant": row["variant"], "graph": row["id"],
                      "output_stages": row["stages"], "source_path": row.get("path"),
                      "source_image": row["id"] + ".png" if row.get("path") else None,
                      "source_sha256": row.get("sha256"), "source_asset_id": row.get("source_id"),
                      "parameters": row.get("parameters", {}), "pair_id": row.get("pair_id"),
                      "fixed_parameters": row.get("fixed", {}),
                      "human_review": row.get("human_review", {"selection": None, "selected": False})})
    return {"schema_version": "1.0", "experiment_id": experiment_id, "status": "ready_for_dry_run",
            "run": False, "output_count": sum(len(row["stages"]) for row in rows), "items": items}


def main():
    with ex.global_execution_lock():
        _build_plans()


def _build_plans():
    write_graphs()
    sources = gallery_rows()
    plans = []
    x1 = []
    for index, source in enumerate(sources[SOURCE_RUNS["X1"]][:10]):
        for step in (0, 3, 5):
            ident = f"X1_S{index + 1:02d}_STEP{step}"
            x1.append({"id": ident, "variant": "baseline", "stages": ["M2"], "path": source["path"],
                       "sha256": source["sha256"], "source_id": source["filename"], "pair_id": f"S{index + 1:02d}",
                       "parameters": {"prompt": source["prompt"], "krea2_start_at_step": step, "krea2_seed": 71001 + index},
                       "fixed": {"source_sha256": source["sha256"], "prompt": source["prompt"],
                                 "steps": 8, "cfg": 1.0, "sampler": "er_sde", "scheduler": "beta"}})
    plans.append(make_plan("X1", x1))
    x7 = []
    for index, source in enumerate(sources[SOURCE_RUNS["X7"]][:5]):
        for arm in ("bicubic_only", "bicubic_plus_qwen_vae_roundtrip"):
            x7.append({"id": f"X7_S{index + 1:02d}_{'BICUBIC' if arm == 'bicubic_only' else 'ROUNDTRIP'}",
                       "variant": arm, "stages": ["M2"], "path": source["path"], "sha256": source["sha256"],
                       "source_id": source["filename"], "pair_id": f"S{index + 1:02d}",
                       "parameters": {"prompt": source["prompt"], "krea2_seed": 72001 + index},
                       "fixed": {"scale": 1.5, "method": "bicubic", "prompt": source["prompt"]}})
    plans.append(make_plan("X7", x7))
    x4 = []
    for index, source in enumerate(sources[SOURCE_RUNS["X4"]][:23]):
        x4.append({"id": f"X4_T{index + 1:03d}", "variant": "baseline", "stages": ["M1"],
                   "source_id": source["filename"], "parameters": {"prompt": source["prompt"], "moss_seed": 74001 + index,
                                                                    "moss_negative_prompt": ""},
                   "fixed": {"baseline_negative_prompt_retained_in_gallery_record": True},
                   "human_review": {"selection": None, "selected": False,
                                    "moss_negative_support": "unverified", "negation_semantics": "unverified"}})
    plans.append(make_plan("X4", x4))
    x6 = []
    for index, source in enumerate(sources[SOURCE_RUNS["X6"]][:80]):
        for arm, variant in (("WITH_LORA", "baseline"), ("NO_LORA", "no_moss_loras")):
            x6.append({"id": f"X6_T{index + 1:03d}_{arm}", "variant": variant, "stages": ["M1"],
                       "source_id": source["filename"], "pair_id": f"T{index + 1:03d}",
                       "parameters": {"prompt": source["prompt"], "moss_seed": 76001 + index},
                       "fixed": {"merge_preset": "Balanced", "merge_strength": 1.0,
                                 "balanced_merge_info_sha256": ex.digest(ex.load_graph("baseline_dual")["396"]["inputs"]["merge_info"].encode())}})
    plans.append(make_plan("X6", x6))
    x2 = []
    for index, pair in enumerate(bilingual_pairs()):
        for arm, language in (("ZH", "zh"), ("EN", "en")):
            x2.append({"id": f"X2_T{index + 1:02d}_{arm}", "variant": "baseline", "stages": ["M1"],
                       "source_id": pair["key"], "pair_id": f"T{index + 1:02d}",
                       "parameters": {"prompt": pair[language], "moss_seed": 78001 + index},
                       "fixed": {"language": language, "source_frame_sha256": pair["source_sha256"],
                                 "pair_text_sha256": {"zh": ex.digest(pair["zh"].encode()), "en": ex.digest(pair["en"].encode())},
                                 "title": pair["title"], "series": pair["series"]}})
    plans.append(make_plan("X2", x2))
    hub, tasks, profile = structured_tasks()
    x3 = []
    for index, spec in enumerate(tasks):
        for arm, mode in (("NATURAL", "natural"), ("BBOX", "bbox")):
            compiled = ws.compile_wallpaper_spec(spec, hub, profile, mode)
            x3.append({"id": f"X3_T{index + 1:02d}_{arm}", "variant": "baseline", "stages": ["M1"],
                       "source_id": spec["id"], "pair_id": f"T{index + 1:02d}",
                       "parameters": {"prompt": compiled["prompt"], "moss_seed": 79001 + index,
                                      "moss_negative_prompt": compiled["negative_prompt"]},
                       "fixed": {"output_mode": mode, "spec": compiled["spec"],
                                 "compiler_version": compiled["compiler_version"],
                                 "prompt_sha256": ex.digest(compiled["prompt"].encode())}})
    plans.append(make_plan("X3", x3))
    y_probe = []
    for index, spec in enumerate(tasks[:3]):
        for position in ("top", "center", "bottom"):
            probe_spec = deepcopy(spec)
            probe_spec["focal_position"] = position
            compiled = ws.compile_wallpaper_spec(probe_spec, hub, profile, "bbox")
            y_probe.append({"id": f"YPROBE_T{index + 1:02d}_{position.upper()}", "variant": "baseline", "stages": ["M1"],
                            "source_id": spec["id"], "pair_id": f"Y{index + 1:02d}",
                            "parameters": {"prompt": compiled["prompt"], "moss_seed": 80001 + index,
                                           "moss_negative_prompt": compiled["negative_prompt"]},
                            "fixed": {"focal_position": position, "bbox": compiled["layout"]["items"][0]["bbox"],
                                      "bbox_coord_space": "abs_centralized", "bbox_format": "yxyx"}})
    plans.append(make_plan("Y_PROBE", y_probe))
    for plan in plans:
        for row in plan["items"]:
            row["graph"] = row["id"]
            graph = ex.build_graph(row["variant"], tuple(row["output_stages"]), row["source_image"], row["parameters"])
            ex.atomic_json(ex.MANIFEST.parent / (row["id"] + ".json"), graph)
            manifest = ex.manifest_hashes()
            manifest["graphs"][row["id"]] = {"file": row["id"] + ".json",
                "sha256": ex.digest((ex.MANIFEST.parent / (row["id"] + ".json")).read_bytes()),
                "graph_sha256": ex.graph_hash(graph), "variant": row["variant"], "output_stages": row["output_stages"]}
            ex.atomic_json(ex.MANIFEST, manifest)
        plan["item_count"] = len(plan["items"])
        ex.validate_plan(plan)
        path = OUT / (plan["experiment_id"] + ".json")
        ex.atomic_json(path, plan)
        print(plan["experiment_id"], plan["item_count"], plan["output_count"], path)
    blockers = {}
    ex.atomic_json(OUT / "blocked_inputs.json", blockers)
    print("BLOCKED", json.dumps(blockers, ensure_ascii=False))


if __name__ == "__main__":
    main()
