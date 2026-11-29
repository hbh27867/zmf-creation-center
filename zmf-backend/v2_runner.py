# -*- coding: utf-8 -*-
import argparse
from datetime import datetime
import json
from pathlib import Path
import sys
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import server as gallery_server
import task_output as task_output
import wallpaper_spec as ws
import workflow_v2 as workflow_v2

LOCAL_PROFILE = HERE / "model_profile_v2.json"
PROFILE = LOCAL_PROFILE if LOCAL_PROFILE.exists() else ROOT / "evidence/real-samples-20261128/model_profile_v2.json"


def load_hub():
    return gallery_server.current_catalog()


def atomic_json(path, value):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    tmp.replace(path)


def api(gallery, route, body=None):
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode("utf-8")
    request = urllib.request.Request(gallery + route, data=data, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(request, timeout=60) as response:
        return json.loads(response.read().decode("utf-8"))


def build(plan_path):
    plan = json.loads(Path(plan_path).read_text(encoding="utf-8-sig"))
    if not isinstance(plan, dict) or not isinstance(plan.get("items"), list) or not plan["items"]:
        raise ValueError("计划必须是包含非空 items 的 JSON 对象")
    hub = load_hub()
    recipes = {q["id"]: q for q in hub["RECIPES"] if q.get("auto")}
    profile_sha256 = ws.model_profile_hash(PROFILE)
    created_at = datetime.now().astimezone().isoformat(timespec="seconds")
    tasks = []
    outputs = []
    for index, item in enumerate(plan["items"]):
        if not isinstance(item, dict) or not isinstance(item.get("id"), str) or not item["id"]:
            raise ValueError(f"第 {index + 1} 项缺少有效 id")
        recipe_id = item.get("recipe")
        if recipe_id not in recipes:
            raise ValueError(f"{item['id']} 配方不存在、已暂停或已移出生产池：{recipe_id}")
        theme = item.get("theme") or item.get("prompt")
        if not isinstance(theme, str) or not theme.strip():
            raise ValueError(f"{item['id']} 缺少 theme")
        request = {
            "prompt": theme,
            "recipe": recipe_id,
            "pool_revision": hub["POOL_REVISION"],
            "source_asset_id": item.get("source_asset_id", recipes[recipe_id].get("source", "")),
            "theme_id": item.get("theme_id", recipes[recipe_id].get("series", recipe_id)),
            "hero_subject": item.get("hero_subject", theme),
            "hero_appearance": item.get("hero_appearance", theme),
        }
        for field in (
            "hero_action", "hero_relation", "visual_hook", "focal_scale", "focal_position",
            "layout_id", "color_id", "style_id", "quiet_zone", "supporting_environment",
            "conditional_avoid", "output_mode", "subject_type",
        ):
            if field in item:
                request[field] = item[field]
        result = ws.compile_request(request, hub, PROFILE)
        spec = result["spec"]
        spec.update({
            "id": item["id"],
            "theme_id": item.get("theme_id", recipes[recipe_id].get("series", recipe_id)),
            "source_asset_id": item.get("source_asset_id", recipes[recipe_id].get("source", "")),
        })
        default_seed = 20261129 + index
        moss_seed = item.get("moss_seed", item.get("seed", default_seed))
        krea2_seed = item.get("krea2_seed", item.get("seed", default_seed))
        start_at_step = item.get("krea2_start_at_step", 5)
        task = task_output.new_task(
            task_id=item["id"], created_at=created_at, theme=theme, recipe_id=recipe_id,
            source_asset_ids=spec["source_asset_ids"], spec=spec, prompt=result["prompt"],
            negative_prompt=result["negative_prompt"], compiler_version=result["compiler_version"],
            source_data_hash=spec["source_data_hash"], pool_revision=hub["POOL_REVISION"],
            profile_sha256=profile_sha256, workflow_graph_sha256=workflow_v2.CANDIDATE_GRAPH_SHA256,
            moss_seed=moss_seed, krea2_seed=krea2_seed, krea2_start_at_step=start_at_step,
        )
        task_outputs = [task_output.new_output(task_id=task["task_id"], stage=stage, created_at=created_at)
                        for stage in ("M1", "M2")]
        task_output.validate_pair(task, task_outputs)
        tasks.append(task)
        outputs.extend(task_outputs)

    report = ws.dedup_report([task["creative"]["spec"] for task in tasks])
    rejected = {row["index"] for row in report["rejected"]}
    tasks = [task for index, task in enumerate(tasks) if index not in rejected]
    kept_ids = {task["task_id"] for task in tasks}
    outputs = [output for output in outputs if output["task_id"] in kept_ids]
    return {"tasks": tasks, "outputs": outputs, "dedup_report": report, "pool_revision": hub["POOL_REVISION"]}


def write_bundle(bundle, output_dir):
    output_dir = Path(output_dir)
    atomic_json(output_dir / "tasks.json", {"schema_version": task_output.SCHEMA_VERSION, "tasks": bundle["tasks"]})
    atomic_json(output_dir / "outputs.json", {"schema_version": task_output.SCHEMA_VERSION, "outputs": bundle["outputs"]})
    atomic_json(output_dir / "dedup_report.json", bundle["dedup_report"])
    atomic_json(output_dir / "bundle.json", {
        "schema_version": task_output.SCHEMA_VERSION,
        "mode": "candidate_v2_dry_run",
        "pool_revision": bundle["pool_revision"],
        "task_count": len(bundle["tasks"]),
        "output_count": len(bundle["outputs"]),
        "model_profile_sha256": ws.model_profile_hash(PROFILE),
        "workflow_graph_sha256": workflow_v2.CANDIDATE_GRAPH_SHA256,
    })


def run(bundle, output_dir, gallery, max_groups):
    output_dir = Path(output_dir)
    submissions_path = output_dir / "submissions.json"
    submissions = json.loads(submissions_path.read_text(encoding="utf-8")) if submissions_path.exists() else []
    done = {row["task_id"] for row in submissions if row.get("state") == "accepted"}
    outputs = bundle["outputs"]
    accepted = {row["task_id"]: row["prompt_id"] for row in submissions if row.get("state") == "accepted"}
    for output in outputs:
        if output["task_id"] in accepted:
            output["state"] = "accepted"
            output["prompt_id"] = accepted[output["task_id"]]
            task_output.validate_output(output)
    atomic_json(output_dir / "outputs.json", {"schema_version": task_output.SCHEMA_VERSION, "outputs": outputs})
    for task in bundle["tasks"]:
        if len(done) >= max_groups:
            break
        if task["task_id"] in done:
            continue
        body = {
            "spec": task["creative"]["spec"],
            "recipe": task["creative"]["recipe_id"],
            "pool_revision": task["compilation"]["pool_revision"],
            "tag": task["task_id"],
            "moss_seed": task["parameters"]["moss_seed"],
            "krea2_seed": task["parameters"]["krea2_seed"],
            "krea2_start_at_step": task["parameters"]["krea2_start_at_step"],
        }
        result = api(gallery, "/api/generate_dual_v2", body)
        if not result.get("ok") or not result.get("prompt_id"):
            submissions.append({"task_id": task["task_id"], "state": "failed", "response": result})
            atomic_json(submissions_path, submissions)
            raise ValueError(f"{task['task_id']} 未取得任务回执，停止且不重提")
        for output in outputs:
            if output["task_id"] == task["task_id"]:
                output["state"] = "accepted"
                output["prompt_id"] = result["prompt_id"]
                task_output.validate_output(output)
        submissions.append({
            "task_id": task["task_id"], "state": "accepted", "prompt_id": result["prompt_id"],
            "workflow_graph_sha256": result.get("workflow_graph_sha256"),
            "moss_seed": result.get("moss_seed"), "krea2_seed": result.get("krea2_seed"),
            "krea2_start_at_step": result.get("krea2_start_at_step"),
        })
        done.add(task["task_id"])
        atomic_json(submissions_path, submissions)
        atomic_json(output_dir / "outputs.json", {"schema_version": task_output.SCHEMA_VERSION, "outputs": outputs})


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("plan", type=Path)
    parser.add_argument("--output", type=Path, default=ROOT / "v2_candidate_output")
    parser.add_argument("--gallery", default="http://127.0.0.1:8191")
    parser.add_argument("--run", action="store_true")
    parser.add_argument("--max-groups", type=int, default=3)
    args = parser.parse_args()
    if not 1 <= args.max_groups <= 300:
        parser.error("--max-groups 须为 1–300")
    bundle = build(args.plan)
    write_bundle(bundle, args.output)
    print(json.dumps({
        "mode": "run" if args.run else "dry-run",
        "tasks": len(bundle["tasks"]), "outputs": len(bundle["outputs"]),
        "rejected": len(bundle["dedup_report"]["rejected"]), "output_dir": str(args.output),
    }, ensure_ascii=False))
    if args.run:
        run(bundle, args.output, args.gallery, args.max_groups)


if __name__ == "__main__":
    main()
