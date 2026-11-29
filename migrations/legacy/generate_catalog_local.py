# -*- coding: utf-8 -*-
import importlib.util
import json
import re
import time
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent
BASE_PATH = ROOT / "generate_catalog.py"
SPEC = importlib.util.spec_from_file_location("daily_base", BASE_PATH)
BASE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BASE)
CACHE = ROOT / "environment_cache"
PROGRESS = ROOT / "generation_progress.json"

BANK_SYSTEM = """You distill one ZMF source into reusable English environment evidence.
Return only a JSON object with exactly these keys: layout_en, style_en, light_direction_en, environment, materials, depth.
- layout_en: one English sentence describing the supplied layout mechanism.
- style_en: one English sentence describing the supplied style traits and materials.
- light_direction_en: one short English phrase naming the key light direction.
- environment: an array of 10-12 English sentences describing only visible architecture, landscape, water, clouds, objects, and spatial relationships from the source.
- materials: an array of 3-4 short English phrases for visible surfaces and fabrics.
- depth: an array of 3 short English phrases for near-to-far separation and occlusion.
Use only the supplied same-source evidence. Do not mention any person, traveler, woman, man, child, figure, or human. Do not invent people, fog, gold dust, extra objects, camera motion, pixel dimensions, 16:9, quality praise, or workflow terms. Preserve fog only when it is explicit in the source. Every sentence must be plain English prose. Do not use markdown or commentary.
"""

ANCHORS = [
    "The main subject stays in the primary focal zone, occupying the central third of the frame, with its orientation turned toward the open side of the composition.",
    "The action is caught one beat earlier. The main subject shifts into the left focal third, occupies a smaller area, and turns slightly inward while a near edge obscures one side.",
    "The action is caught one beat later. The main subject settles into the right focal third, occupies a broader lower area, and angles toward the depth while a foreground overlap crops the far edge.",
    "A closer depth reading keeps the main subject in the upper focal third, reduces its occupied area, and turns it across the composition so a side structure obscures the rear contour.",
    "The clearest silhouette sits in the opposite focal third, with the largest area of open space around it. Its orientation crosses the layout diagonal and the nearest layer obscures the lower contour.",
]

ACTIONS = [
    "The pose reads as the first held phase of the theme: weight, gaze, and gesture remain legible, while hidden joints and the far side of the body stay unclear. The key occlusion is retained rather than guessed.",
    "The pose reads as the preparation phase: the same subject count and identity remain, but the gesture has not yet reached its final direction. A near architectural or natural edge covers the outer limb, and the unseen contact point remains uncertain.",
    "The pose reads as the settling phase after the named action. The subject count does not change. The far hand or lower structure is cropped or obscured, and only the visible contact surface is described.",
    "The pose is read through a tighter foreground layer. The subject keeps the theme's action and count, but the rear plane is partly hidden. The visible orientation is certain; concealed joints and supports remain unclear.",
    "The pose is reduced to its strongest readable silhouette. The theme's action is held at its clearest angle, with one foreground overlap and one cropped far edge. Nothing hidden is reconstructed.",
]


def now_iso():
    return BASE.now_iso()


def validate_bank(bank):
    errors = []
    for key in ("layout_en", "style_en", "light_direction_en"):
        if not isinstance(bank.get(key), str) or not bank[key].strip():
            errors.append(key)
    for key, minimum, maximum in (("environment", 10, 12), ("materials", 3, 4), ("depth", 3, 3)):
        values = bank.get(key)
        if not isinstance(values, list) or not minimum <= len(values) <= maximum:
            errors.append("%s_count" % key)
            continue
        for value in values:
            if not isinstance(value, str) or len(value.strip()) < 12:
                errors.append("%s_value" % key)
            elif re.search(r"[\u3400-\u9fff]", value):
                errors.append("%s_cjk" % key)
    joined = " ".join(bank.get("environment", [])).lower()
    if re.search(r"\b(woman|man|child|girl|boy|person|people|human|traveler|traveller|figure)\b", joined):
        errors.append("environment_person")
    if re.search(r"\b16\s*:\s*9\b|\b\d{3,4}\s*[x×]\s*\d{3,4}\b", joined):
        errors.append("environment_dimensions")
    return errors


def generate_bank(recipe, source, color, layout, style, translation):
    CACHE.mkdir(exist_ok=True)
    cache_path = CACHE / (recipe["id"] + ".json")
    if cache_path.exists():
        cached = BASE.load_json(cache_path, {})
        if cached.get("ok") and not validate_bank(cached.get("bank", {})):
            print("bank_cache", recipe["id"], flush=True)
            return cached["bank"]
    color_en = translation["colors"][recipe["color"]]
    request = {
        "recipe": {"id": recipe["id"], "source": recipe["source"], "series": recipe["series"]},
        "layout_zh": layout.get("mechanism", ""),
        "style_zh": style.get("traits", ""),
        "palette_en": color_en["palette"],
        "lamp_locks_en": color_en["locks"],
        "avoid_en": color_en["avoid"],
        "source_visual_track": source["tracks"]["prompt_visual"],
        "source_english_track": source["tracks"]["prompt_en"],
        "source_static_track": source["tracks"]["prompt_static"],
        "source_moss_track_excerpt": source["tracks"]["prompt_moss"][:3500],
        "source_full_track": source["tracks"]["prompt_full"],
    }
    user = json.dumps(request, ensure_ascii=False)
    last_errors = []
    for attempt in range(1, 4):
        try:
            result, finish, usage = BASE.llm_call(BANK_SYSTEM, user, max_tokens=4096, temperature=0.45 + attempt * 0.05)
            errors = validate_bank(result)
            if errors:
                last_errors = errors
                print("bank_invalid", recipe["id"], attempt, errors, flush=True)
                user = json.dumps({"original_request": request, "correction": "Regenerate the JSON and fix: " + repr(errors)}, ensure_ascii=False)
                continue
            record = {"ok": True, "recipe": recipe["id"], "generated_at": now_iso(), "usage": usage, "bank": result}
            BASE.atomic_json(cache_path, record)
            print("bank_ready", recipe["id"], len(result["environment"]), flush=True)
            return result
        except Exception as exc:
            last_errors = [repr(exc)]
            print("bank_error", recipe["id"], attempt, repr(exc), flush=True)
            time.sleep(2)
    raise RuntimeError("bank failed %s: %s" % (recipe["id"], last_errors))


def clip_text(text, limit):
    text = text.strip()
    if len(text) <= limit:
        return text
    cut = text[:limit]
    boundary = max(cut.rfind(". "), cut.rfind("; "), cut.rfind(", "))
    return cut[:boundary + 1].strip() if boundary > limit // 2 else cut.rsplit(" ", 1)[0].strip() + "."


def compose_prompt(recipe, pick, variant, bank, color_en):
    theme_index = int(pick["theme_index"])
    theme_en = pick["theme_en"]
    variant_index = variant - 1
    env = sorted(bank["environment"], key=len)[:8]
    start = (variant_index * 2 + theme_index) % max(1, len(env) - 3)
    env_a = env[start:start + 2]
    env_b = env[(start + 2) % len(env):(start + 2) % len(env) + 2]
    if len(env_b) < 2:
        env_b = (env_b + env)[:2]
    materials = sorted(bank["materials"], key=len)[:2]
    depth = bank["depth"][variant_index % len(bank["depth"])]
    layout_text = clip_text(bank["layout_en"], 280)
    style_text = clip_text(bank["style_en"], 360)

    theme_text = theme_en.strip().rstrip(".")
    theme_text = theme_text[:1].lower() + theme_text[1:]

    def build(first, second):
        return "\n\n".join([
            "A wide horizontal scene of " + theme_text + ". " + ANCHORS[variant_index],
            ACTIONS[variant_index],
            layout_text.rstrip(".") + ". The composition remains fixed within that mechanism; no camera orbit, pan, zoom, or reframing is introduced. " + depth.rstrip(".") + ".",
            " ".join(sentence.rstrip(".") + "." for sentence in first),
            " ".join(sentence.rstrip(".") + "." for sentence in second) + " The near and far layers keep distinct edges and values rather than merging into one silhouette.",
            style_text.rstrip(".") + ". Visible surfaces include " + ", ".join(phrase.rstrip(".") for phrase in materials) + ". Hidden joins and reverse faces remain obscured or uncertain.",
            "The key light comes from " + bank["light_direction_en"].rstrip(".") + ". " + " ".join(lock.rstrip(".") + "." for lock in color_en["locks"]) + " Primary, secondary, and accent colors stay attached to the named objects in the palette. Shadows remain in the cool recesses, and lit surfaces keep their local color. Avoid " + color_en["avoid"].rstrip(".") + ".",
            "The frame preserves the exact subject count stated by the theme. Unseen body parts, supports, and reverse structures remain unclear, obscured, cropped, or uncertain. No text, watermark, interface elements, or extra objects appear in the image.",
        ])

    prompt = build(env_a, env_b)
    if len(prompt) > 3000:
        prompt = build(env_a[:1], env_b[:1])
    if len(prompt) < 1800:
        extras = [sentence for sentence in env if sentence not in env_a and sentence not in env_b]
        prompt = build(env_a, env_b + extras[:2])
    return prompt


def main():
    started = time.time()
    CACHE.mkdir(exist_ok=True)
    graph_hash, graph = BASE.verify_graph()
    status, hub_response = BASE.http_json(BASE.GALLERY + "/api/hub", timeout=30)
    if status != 200 or not hub_response.get("ok"):
        raise RuntimeError("hub API failed")
    hub = BASE.load_hub()
    denied = BASE.denied_sources(hub)
    recipes = [q for q in hub["RECIPES"] if q.get("auto") and not denied.intersection(q.get("sources", []))]
    if len(recipes) != 33:
        raise RuntimeError("expected 33 recipes")
    by_id = {q["id"]: q for q in recipes}
    revision, deck, rounds = BASE.get_random_deck(hub_response["pool_revision"])
    for pick in deck:
        pick["theme_index"] = by_id[pick["recipe"]]["themes"].index(pick["theme"]) + 1
    assembled = BASE.assemble_deck(revision, deck)
    BASE.atomic_json(ROOT / "random_deck.json", {"pool_revision": revision, "pick_seed": BASE.PICK_SEED, "rounds": rounds, "picks": deck})
    BASE.atomic_json(ROOT / "assembled_deck.json", assembled)
    fingerprints, prior_keys, prior_themes = BASE.prior_records()
    fresh = [pick for pick in deck if BASE.normalize(pick["theme"]) not in prior_themes]
    if len(fresh) < 44:
        raise RuntimeError("not enough fresh themes")
    fifth_keys = {(pick["recipe"], pick["theme"]) for pick in fresh[:44]}
    translation_record = BASE.load_json(ROOT / "llm_translation.json", {})
    translation = translation_record["translations"]
    snapshots = BASE.source_snapshot(hub, recipes, denied)
    colors = {row["id"]: row for row in hub["COLORS"]}
    layouts = {row["id"]: row for row in hub["LAYOUTS"]}
    styles = {row["number"]: row for row in hub["STYLES"]}
    banks = {}
    with ThreadPoolExecutor(max_workers=3) as executor:
        future_map = {
            executor.submit(generate_bank, recipe, snapshots[recipe["source"]], colors[recipe["color"]],
                            layouts[recipe["layout"]], styles[recipe["style"]], translation): recipe["id"]
            for recipe in recipes
        }
        for future in as_completed(future_map):
            recipe_id = future_map[future]
            banks[recipe_id] = future.result()
            BASE.atomic_json(PROGRESS, {
                "updated_at": now_iso(), "completed_banks": len(banks), "target_banks": len(recipes),
                "last_recipe": recipe_id, "elapsed_seconds": round(time.time() - started, 1),
            })
    catalog = []
    skipped = []
    used_seeds = set()
    used_fingerprints = set()
    completed_prompts = {
        row.get("key"): row for row in BASE.load_json(ROOT / "ledger.json", [])
        if row.get("status") == "complete"
    }
    for pick in deck:
        recipe = by_id[pick["recipe"]]
        pick["theme_en"] = translation["themes"]["%s-T%d" % (recipe["id"], int(pick["theme_index"]))]
        count = 5 if (recipe["id"], pick["theme"]) in fifth_keys else 4
        color_en = translation["colors"][recipe["color"]]
        for variant in range(1, count + 1):
            key = "%s-T%02d-V%d" % (recipe["id"], int(pick["theme_index"]), variant)
            completed = completed_prompts.get(key)
            if completed:
                prompt = completed["prompt"]
                prompt_hash = completed["sha256"]
            else:
                prompt = compose_prompt(recipe, pick, variant, banks[recipe["id"]], color_en)
                prompt_hash = BASE.sha256_text(prompt)
            errors = BASE.validate_prompt(prompt)
            if errors:
                raise RuntimeError("prompt validation failed %s-T%02d-V%d: %s" % (recipe["id"], pick["theme_index"], variant, errors))
            fingerprint = BASE.normalize(prompt)
            if fingerprint in fingerprints or fingerprint in used_fingerprints or BASE.normalize(key) in prior_keys:
                skipped.append({"key": key, "reason": "prior fingerprint or key"})
                continue
            index = len(catalog) + 1
            title = pick["theme_en"][:72].rstrip() + " · V%d" % variant
            catalog.append({
                "index": index, "key": key, "title": title, "series": recipe["series"],
                "prompt": prompt, "sha256": prompt_hash,
                "seed": BASE.deterministic_seed(key, used_seeds), "tag": "T%03d" % index,
                "recipe": recipe["id"], "theme_index": int(pick["theme_index"]),
                "theme_zh": pick["theme"], "theme_en": pick["theme_en"], "variant": variant,
                "source": recipe["source"], "style": recipe["style"], "color": recipe["color"],
                "layout": recipe["layout"], "deck_index": deck.index(pick) + 1,
                "generation_method": "same-source environment bank + deterministic variant staging",
            })
            used_fingerprints.add(fingerprint)
    if skipped or len(catalog) != BASE.TARGET_GROUPS:
        raise RuntimeError("catalog count %d skipped %s" % (len(catalog), skipped))
    lengths = [len(row["prompt"]) for row in catalog]
    paragraph_counts = [len(re.split(r"\n\s*\n", row["prompt"])) for row in catalog]
    audit = {
        "status": "PASS", "prepared_at": now_iso(), "workflow": "MJ4.5 V2 dual 1MP",
        "prompt_prefix_version": 2,
        "graph_sha256": graph_hash, "node19": graph["19"]["inputs"], "node415": graph["415"]["inputs"],
        "node417": graph["417"]["inputs"], "node429": graph["429"]["inputs"],
        "pool_revision": revision, "hub_counts": hub_response.get("counts"),
        "eligible_auto_recipes": len(recipes), "automatic_themes": len(deck),
        "excluded_sources": len(denied), "excluded_matches": [], "source_tracks": len(snapshots),
        "environment_banks": len(banks), "catalog_groups": len(catalog),
        "unique_prompts": len({row["sha256"] for row in catalog}),
        "unique_seeds": len({row["seed"] for row in catalog}),
        "prompt_chars_min": min(lengths), "prompt_chars_max": max(lengths),
        "paragraphs_min": min(paragraph_counts), "paragraphs_max": max(paragraph_counts),
        "prior_theme_matches": len(deck) - len(fresh), "fifth_variant_themes": len(fifth_keys),
        "visual_acceptance": "not_run", "errors": [],
    }
    BASE.atomic_json(ROOT / "catalog.json", catalog)
    BASE.atomic_json(ROOT / "input_audit.json", audit)
    BASE.atomic_json(ROOT / "dedup_report.json", {
        "status": "PASS", "prior_fingerprints": len(fingerprints), "prior_keys": len(prior_keys),
        "prior_themes": len(prior_themes), "prior_theme_matches": len(deck) - len(fresh),
        "skipped": skipped, "catalog_count": len(catalog),
    })
    BASE.atomic_json(ROOT / "generation_summary.json", {
        "status": "PASS", "started_at": started, "finished_at": now_iso(),
        "elapsed_seconds": round(time.time() - started, 1), "catalog_count": len(catalog),
        "environment_bank_model": BASE.load_json(BASE.LLM_CONFIG, {}).get("model"),
        "method": "33 same-source environment banks plus deterministic 440-variant staging",
    })
    print("CATALOG_READY", len(catalog), "prompts", min(lengths), max(lengths), "chars", flush=True)


if __name__ == "__main__":
    main()
