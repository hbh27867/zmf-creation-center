# -*- coding: utf-8 -*-
import copy
import difflib
import glob
import hashlib
import importlib.util
import json
import re
import threading
import time
import unicodedata
import urllib.error
import urllib.parse
import urllib.request
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent
TMP = Path("C:/tmp_zmf")
HUB_DATA = Path("C:/Users/hello Teng/.zcode/skills/handraw-skill/gallery/zmf-data.js")
TRACKS_API = Path("C:/tmp_zmf/gallery/tracks_api.py")
GRAPH = ROOT / "api_graph_mj45_v2_1mp.json"
EXPECTED_GRAPH_SHA256 = "78992238130316f39bbbe70170e58e8f3072dfe13b13e1eb9bfbafb982cc83fd"
GALLERY = "http://127.0.0.1:8191"
LLM_CONFIG = Path("C:/Users/hello Teng/Documents/Qoder/2026-10-28/5a63e8c8/amd_27b.json")
NO_THINK_PREFIX = ("DIRECT OUTPUT MODE - do not use internal reasoning, thinking, or chain-of-thought. "
                   "Do not analyze first. Write the requested JSON immediately and directly. 禁止思维链，跳过分析，直接输出。\n\n")
_LLM_LOCK = threading.Lock()
_LLM_LAST_START = 0.0
PICK_SEED = 20261127
TARGET_GROUPS = 440
CACHE = ROOT / "prompt_cache"
PROGRESS = ROOT / "generation_progress.json"


def now_iso():
    return datetime.now().astimezone().isoformat(timespec="seconds")


def load_json(path, default=None):
    path = Path(path)
    return json.loads(path.read_text(encoding="utf-8-sig")) if path.exists() else default


def atomic_json(path, data):
    path = Path(path)
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    tmp.replace(path)


def sha256_text(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def sha256_file(path):
    digest = hashlib.sha256()
    with Path(path).open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def normalize(text):
    text = unicodedata.normalize("NFKC", str(text or "")).casefold()
    return "".join(ch for ch in text if not ch.isspace() and not unicodedata.category(ch).startswith("P"))


def http_json(url, payload=None, timeout=60):
    body = None if payload is None else json.dumps(payload, ensure_ascii=False).encode("utf-8")
    request = urllib.request.Request(url, data=body, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            raw = response.read().decode("utf-8")
            return response.status, json.loads(raw) if raw else {}
    except urllib.error.HTTPError as exc:
        raw = exc.read().decode("utf-8", "replace")
        try:
            payload = json.loads(raw)
        except ValueError:
            payload = {"raw": raw}
        return exc.code, payload


def load_hub():
    text = HUB_DATA.read_text(encoding="utf-8-sig")
    match = re.search(r"const\s+ZMF_DATA\s*=\s*(\{.*\})\s*;?\s*$", text, re.S)
    if not match:
        raise RuntimeError("ZMF_DATA JSON not found")
    return json.loads(match.group(1))


def load_tracks_module():
    spec = importlib.util.spec_from_file_location("daily_tracks_api", TRACKS_API)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def denied_sources(hub):
    denied = set(hub.get("EXCLUDED_SOURCES", []))
    files = sorted(glob.glob(str(TMP / "不借鉴清单_*.json")))
    if files:
        data = load_json(files[-1], {})
        for row in data.get("items", []):
            denied.add("%s/s%02d" % (row["bvid"], int(row["scene"])))
    cascade = TMP / "gallery/gallery_cascade_state.json"
    if cascade.exists():
        data = load_json(cascade, {})
        for row in data.get("items", []):
            denied.add("%s/s%02d" % (row["bvid"], int(row["scene"])))
    return denied


def verify_graph():
    if not GRAPH.exists():
        raise RuntimeError("daily graph missing")
    digest = sha256_file(GRAPH)
    if digest != EXPECTED_GRAPH_SHA256:
        raise RuntimeError("graph hash mismatch: %s" % digest)
    graph = json.loads(GRAPH.read_text(encoding="utf-8"))
    expected = {
        "19": {"aspect_ratio": "16:9 (Widescreen)", "megapixels": 1.0, "multiple": 16},
        "415": {"value": False},
        "417": {"value": 0.8},
        "429": {"switch": ["415", 0], "on_false": ["427", 0], "on_true": ["417", 0]},
    }
    for node, inputs in expected.items():
        if graph[node]["inputs"] != inputs:
            raise RuntimeError("graph node %s changed" % node)
    return digest, graph


def get_random_deck(revision):
    rounds = []
    unique = {}
    seed = PICK_SEED
    for round_index in range(8):
        cursor = 0
        round_picks = []
        while True:
            status, response = http_json(GALLERY + "/api/random", {
                "pool_revision": revision,
                "pick_seed": seed,
                "cursor": cursor,
                "n": 8,
            }, timeout=60)
            if status == 409:
                status, fresh = http_json(GALLERY + "/api/hub", timeout=30)
                if status != 200:
                    raise RuntimeError("hub refresh failed")
                revision = fresh["pool_revision"]
                status, response = http_json(GALLERY + "/api/random", {
                    "pool_revision": revision,
                    "pick_seed": seed,
                    "cursor": cursor,
                    "n": 8,
                }, timeout=60)
            if status != 200 or not response.get("ok"):
                raise RuntimeError("random API failed: %s %s" % (status, response))
            picks = response.get("seeds", [])
            if not picks:
                break
            for pick in picks:
                key = (pick["recipe"], pick["theme"])
                if key not in unique:
                    unique[key] = pick
                    round_picks.append(pick)
            cursor = int(response.get("next_cursor", cursor + len(picks)))
            if cursor >= int(response.get("total", cursor)):
                break
        rounds.append({"pick_seed": seed, "new_count": len(round_picks), "total": response.get("total")})
        if len(round_picks) == 0:
            break
        if len(unique) >= sum(len(q.get("themes", [])) for q in load_hub()["RECIPES"] if q.get("auto")):
            break
        seed += 1
    deck = list(unique.values())
    if len(deck) != 99:
        raise RuntimeError("expected 99 unique automatic themes, got %d" % len(deck))
    return revision, deck, rounds


def assemble_deck(revision, deck):
    assembled = []
    for index, pick in enumerate(deck, 1):
        status, response = http_json(GALLERY + "/api/assemble", {
            "pool_revision": revision,
            "recipe": pick["recipe"],
            "theme": pick["theme"],
        }, timeout=60)
        if status != 200 or not response.get("ok"):
            raise RuntimeError("assemble failed for %s: %s %s" % (pick["recipe"], status, response))
        if response.get("source") != pick.get("source"):
            raise RuntimeError("assembled source mismatch for %s" % pick["recipe"])
        assembled.append({"deck_index": index, **response})
    return assembled


def prior_records():
    fingerprints = set()
    keys = set()
    themes = set()
    for path in sorted(TMP.glob("*/ledger.json")):
        if path.parent == ROOT:
            continue
        try:
            rows = load_json(path, [])
        except Exception:
            continue
        for row in rows:
            if row.get("key"):
                keys.add(normalize(row["key"]))
            if row.get("prompt"):
                fingerprints.add(normalize(row["prompt"]))
            if row.get("sha256"):
                fingerprints.add(normalize(row["sha256"]))
    manifest = load_json(TMP / "gallery/manifest.json", {})
    for batch in manifest.get("batches", []):
        for row in batch.get("prompts", []):
            if row.get("prompt"):
                fingerprints.add(normalize(row["prompt"]))
            if row.get("name"):
                themes.add(normalize(row["name"]))
    simple = load_json(TMP / "simple_create_records.json", [])
    for row in simple:
        if row.get("theme"):
            themes.add(normalize(row["theme"]))
        if row.get("name"):
            themes.add(normalize(row["name"]))
        if row.get("skeleton_head"):
            fingerprints.add(normalize(row["skeleton_head"]))
        if row.get("tag"):
            keys.add(normalize(row["tag"]))
    return fingerprints, keys, themes


def source_snapshot(hub, recipes, denied):
    module = load_tracks_module()
    data = module._load_data()
    by_source = {}
    for recipe in recipes:
        source = recipe["source"]
        if source in denied or denied.intersection(recipe.get("sources", [])):
            raise RuntimeError("excluded source selected: %s" % source)
        bvid, scene_text = source.split("/s")
        row = next((item for item in data if item.get("bvid") == bvid and item.get("scene") == int(scene_text)), None)
        if not row:
            raise RuntimeError("source track missing: %s" % source)
        ann = row.get("ann") or {}
        tracks = {name: ann.get(name, "") for name in ("prompt_visual", "prompt_full", "prompt_moss", "prompt_en", "prompt_static")}
        if not all(tracks.values()):
            raise RuntimeError("five-track source incomplete: %s" % source)
        by_source[source] = {
            "source": source,
            "bvid": bvid,
            "scene": int(scene_text),
            "series": row.get("series", ""),
            "title": ann.get("title", ""),
            "tracks": tracks,
        }
    atomic_json(ROOT / "source_tracks.json", by_source)
    return by_source


def llm_call(system, user, max_tokens=16384, temperature=0.65):
    global _LLM_LAST_START
    cfg = load_json(LLM_CONFIG, {})
    if not cfg.get("api_key") or not cfg.get("base_url") or not cfg.get("model"):
        raise RuntimeError("LLM config incomplete")
    endpoint = cfg["base_url"].rstrip("/")
    if not endpoint.endswith("/chat/completions"):
        endpoint += "/chat/completions"
    payload = {
        "model": cfg["model"],
        "messages": [{"role": "system", "content": NO_THINK_PREFIX + system}, {"role": "user", "content": user}],
        "temperature": temperature,
        "max_tokens": max_tokens,
        "stream": True,
    }

    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args, **kwargs):
            return None

    with _LLM_LOCK:
        wait = 3.2 - (time.time() - _LLM_LAST_START)
        if wait > 0:
            time.sleep(wait)
        _LLM_LAST_START = time.time()
    request = urllib.request.Request(endpoint, data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
                                     headers={"Content-Type": "application/json", "Authorization": "Bearer " + cfg["api_key"]})
    for attempt in range(1, 4):
        try:
            with urllib.request.build_opener(NoRedirect()).open(request, timeout=600) as response:
                content_type = response.headers.get("Content-Type", "")
                if "text/event-stream" not in content_type:
                    result = json.load(response)
                    choice = result["choices"][0]
                    text = choice["message"].get("content", "").strip()
                    usage = result.get("usage")
                    finish = choice.get("finish_reason")
                else:
                    parts = []
                    usage = None
                    finish = None
                    for raw_line in response:
                        line = raw_line.decode("utf-8").strip()
                        if not line.startswith("data:"):
                            continue
                        data = line[5:].strip()
                        if data == "[DONE]":
                            break
                        chunk = json.loads(data)
                        if chunk.get("error"):
                            error = chunk["error"]
                            message = error.get("message") if isinstance(error, dict) else error
                            raise RuntimeError("gateway: " + str(message)[:200])
                        if chunk.get("usage"):
                            usage = chunk["usage"]
                        choices = chunk.get("choices") or []
                        if not choices:
                            continue
                        choice = choices[0]
                        delta = choice.get("delta") or {}
                        content = delta.get("content")
                        if content:
                            parts.append(content)
                        if choice.get("finish_reason") is not None:
                            finish = choice["finish_reason"]
                    text = "".join(parts).strip()
            break
        except urllib.error.HTTPError as exc:
            if exc.code == 429 and attempt < 3:
                time.sleep(6 * attempt)
                continue
            raise
    if finish not in (None, "stop"):
        raise RuntimeError("LLM finish_reason=%r" % finish)
    if not text:
        raise RuntimeError("LLM returned empty content")
    if text.startswith("```"):
        text = text.split("\n", 1)[1].rsplit("```", 1)[0].strip()
    return json.loads(text), finish, usage


SYSTEM_PROMPT = """You write production-ready English MOSS still-image prompts for one ZMF theme at a time.
Return only a JSON object with an items array. The array length must equal variant_count. Each item must contain variant (integer), title (short English title), and prompt (the full English prose body).

Hard rules:
- Use only the supplied same-recipe, same-source five-track evidence. Never mix another recipe or source.
- The theme controls subject count, identity, action, location, and whether the scene is empty. The source tracks control visible environment, material, composition evidence, and light. Remove source people when the theme is empty; never add a person to an empty theme.
- Every prompt starts exactly with 'A wide horizontal '. Do not write pixel dimensions, 16:9, negative prompt, JSON, coordinates, node numbers, sampler settings, or workflow parameters.
- Write 7-8 prose paragraphs separated by blank lines. Each prompt must be 2000-2800 English characters so it remains inside the required 1800-3000 range.
- In the first two paragraphs place 3-5 concrete anchors: exact subject count, screen position, occupied area, orientation, and one key occlusion.
- For unseen body parts or hidden structures use unclear, obscured, cropped, or uncertain. Do not guess them.
- Keep the recipe's layout mechanism, style traits, four lamp locks, palette placement, and avoid note unchanged across every variant.
- State the key light direction, the color taken by lit surfaces, where the shadows remain, and how cool color separates near and far layers. Put primary, secondary, and accent colors on named objects.
- Use only materials consistent with the supplied style. No abstract praise, no masterpiece/best quality/8k, no invented people, fog, gold dust, or extra objects.
- Variants for the same theme must be genuinely different stagings: change action phase, subject placement inside the same layout, occlusion, or depth focus. Do not merely change wardrobe, color, wording, or camera crop.
- The final paragraph must end with this exact sentence: 'No text, watermark, interface elements, or extra objects appear in the image.'
- Do not mention breathing. Do not include markdown fences or commentary.
"""


def validate_prompt(prompt):
    errors = []
    if not isinstance(prompt, str):
        return ["prompt not string"]
    if not prompt.startswith("A wide horizontal "):
        errors.append("opening")
    if not 1800 <= len(prompt) <= 3000:
        errors.append("length:%d" % len(prompt))
    paragraphs = [part.strip() for part in re.split(r"\n\s*\n", prompt) if part.strip()]
    if not 6 <= len(paragraphs) <= 9:
        errors.append("paragraphs:%d" % len(paragraphs))
    if re.search(r"[\u3400-\u9fff]", prompt):
        errors.append("cjk")
    if re.search(r"\b16\s*:\s*9\b|\b\d{3,4}\s*[x×]\s*\d{3,4}\b", prompt, re.I):
        errors.append("dimensions")
    if re.search(r"negative\s+prompt|masterpiece|best\s+quality|8k|award[- ]winning|ultra[- ]detailed", prompt, re.I):
        errors.append("banned_quality")
    if re.search(r"\bjson\b|workflow|node\s*\d|sampler|cfg\s*[:=]", prompt, re.I):
        errors.append("workflow_terms")
    if re.search(r"\bbreath(?:ing)?\b", prompt, re.I):
        errors.append("breathing")
    if "No text, watermark, interface elements, or extra objects appear in the image." not in paragraphs[-1] if paragraphs else True:
        errors.append("ending")
    first = "\n".join(paragraphs[:max(1, (len(paragraphs) + 2) // 3)]).lower()
    anchors = sum(bool(re.search(pattern, first)) for pattern in (
        r"\b(one|two|three|four|five|six|no)\b", r"\b(left|right|center|centre|lower|upper|middle)\b",
        r"\b(occupies|fills|covers|area|foreground|background)\b", r"\b(faces?|turned|orientation|toward|towards)\b",
        r"\b(obscured|cropped|hidden|unclear|uncertain|occlud)\w*\b"))
    if anchors < 3:
        errors.append("anchors:%d" % anchors)
    lower = prompt.lower()
    if not re.search(r"\b(left|right|above|below|side|overhead|upper|lower)\b", lower):
        errors.append("light_direction")
    if not re.search(r"\b(shadow|shadows|dark|backlit|shaded)\b", lower):
        errors.append("shadow_lock")
    if not re.search(r"\b(cool|blue|grey|gray|teal|indigo)\b", lower):
        errors.append("cool_lock")
    return errors


def variant_similarity(items):
    worst = 0.0
    by_theme = defaultdict(list)
    for item in items:
        by_theme[item["theme_index"]].append(item["prompt"])
    for prompts in by_theme.values():
        for i in range(len(prompts)):
            for j in range(i + 1, len(prompts)):
                a = set(re.findall(r"[a-z0-9]+", prompts[i].lower()))
                b = set(re.findall(r"[a-z0-9]+", prompts[j].lower()))
                score = len(a & b) / max(1, len(a | b))
                worst = max(worst, score)
    return worst


def build_theme_request(recipe, theme_index, theme_text, source, color, layout, style, translation, variant_count):
    color_id = recipe["color"]
    color_en = translation["colors"][color_id]
    hub = load_hub()
    return {
        "recipe": {
            "id": recipe["id"],
            "series": recipe["series"],
            "title": recipe["title"],
            "source": recipe["source"],
            "style": recipe["style"],
            "color": recipe["color"],
            "layout": recipe["layout"],
        },
        "constraints": {
            "style_traits_zh": style.get("traits", ""),
            "layout_mechanism_zh": layout.get("mechanism", ""),
            "composition_guide_zh": hub["COMPGUIDE"].get(recipe["layout"], ""),
            "palette_zh": color.get("prompt_zh", ""),
            "hex": color.get("hex", []),
            "lamp_zh": hub["LAMP"][color_id],
            "palette_en": color_en["palette"],
            "lamp_locks_en": color_en["locks"],
            "avoid_en": color_en["avoid"],
        },
        "source_tracks": source["tracks"],
        "theme": {
            "theme_index": theme_index,
            "theme_zh": theme_text,
            "theme_en": translation["themes"]["%s-T%d" % (recipe["id"], theme_index)],
            "variant_count": variant_count,
        },
    }


def generate_theme(recipe, theme_index, theme_text, source, color, layout, style, translation, variant_count):
    cache_path = CACHE / ("%s_T%02d.json" % (recipe["id"], theme_index))
    if cache_path.exists():
        cached = load_json(cache_path, {})
        if cached.get("ok") and len(cached.get("items", [])) == variant_count:
            print("cache", recipe["id"], theme_index, variant_count, flush=True)
            return cached["items"]
    request = build_theme_request(recipe, theme_index, theme_text, source, color, layout, style, translation, variant_count)
    user = json.dumps(request, ensure_ascii=False)
    last_errors = []
    for attempt in range(1, 4):
        try:
            result, finish, usage = llm_call(SYSTEM_PROMPT, user, max_tokens=16384, temperature=0.65 + attempt * 0.03)
            items = result.get("items")
            if not isinstance(items, list):
                raise ValueError("items missing")
            expected = set(range(1, variant_count + 1))
            actual = {int(item.get("variant", -1)) for item in items}
            if actual != expected or len(items) != variant_count:
                raise ValueError("variant IDs mismatch: missing=%s extra=%s" % (sorted(expected - actual), sorted(actual - expected)))
            errors = []
            for item in items:
                item["theme_index"] = theme_index
                if not isinstance(item.get("title"), str) or not item["title"].strip() or len(item["title"]) > 100:
                    errors.append("title:V%s" % item.get("variant"))
                errors.extend("V%s:%s" % (item.get("variant"), err) for err in validate_prompt(item.get("prompt")))
            fingerprints = [sha256_text(item["prompt"]) for item in items]
            if len(set(fingerprints)) != len(fingerprints):
                errors.append("duplicate_prompt")
            similarity = variant_similarity(items)
            if similarity > 0.93:
                errors.append("variants_too_similar:%.3f" % similarity)
            if errors:
                last_errors = errors
                print("invalid", recipe["id"], theme_index, "attempt", attempt, errors[:12], flush=True)
                user = json.dumps({"original_request": request, "correction": "Regenerate all items. Fix these validation errors: " + errors}, ensure_ascii=False)
                continue
            record = {
                "ok": True,
                "recipe": recipe["id"],
                "theme_index": theme_index,
                "generated_at": now_iso(),
                "finish_reason": finish,
                "usage": usage,
                "max_variant_jaccard": similarity,
                "items": items,
            }
            atomic_json(cache_path, record)
            print("generated", recipe["id"], theme_index, len(items), "similarity", round(similarity, 3), flush=True)
            return items
        except Exception as exc:
            last_errors = [repr(exc)]
            print("error", recipe["id"], theme_index, "attempt", attempt, repr(exc), flush=True)
            time.sleep(2)
    raise RuntimeError("theme generation failed %s-T%02d: %s" % (recipe["id"], theme_index, last_errors[:20]))


def deterministic_seed(key, used):
    salt = 0
    while True:
        value = int.from_bytes(hashlib.sha256(("ZMF_DAILY_20261127:%s:%d" % (key, salt)).encode("utf-8")).digest()[:8], "big") % (2**53 - 1) + 1
        if value not in used:
            used.add(value)
            return value
        salt += 1


def main():
    started = time.time()
    CACHE.mkdir(exist_ok=True)
    graph_hash, graph = verify_graph()
    status, hub_response = http_json(GALLERY + "/api/hub", timeout=30)
    if status != 200 or not hub_response.get("ok"):
        raise RuntimeError("hub API failed")
    revision = hub_response["pool_revision"]
    hub = load_hub()
    denied = denied_sources(hub)
    recipes = [q for q in hub["RECIPES"] if q.get("auto") and not denied.intersection(q.get("sources", []))]
    if len(recipes) != 33:
        raise RuntimeError("expected 33 eligible auto recipes, got %d" % len(recipes))
    by_id = {q["id"]: q for q in recipes}
    revision, deck, rounds = get_random_deck(revision)
    for pick in deck:
        pick["theme_index"] = by_id[pick["recipe"]]["themes"].index(pick["theme"]) + 1
    assembled = assemble_deck(revision, deck)
    atomic_json(ROOT / "random_deck.json", {"pool_revision": revision, "pick_seed": PICK_SEED, "rounds": rounds, "picks": deck})
    atomic_json(ROOT / "assembled_deck.json", assembled)
    fingerprints, prior_keys, prior_themes = prior_records()
    fresh = [pick for pick in deck if normalize(pick["theme"]) not in prior_themes]
    if len(fresh) < 44:
        raise RuntimeError("not enough fresh themes for fifth variants: %d" % len(fresh))
    fifth_keys = {(pick["recipe"], pick["theme"]) for pick in fresh[:44]}
    translation_record = load_json(ROOT / "llm_translation.json", {})
    if not translation_record.get("ok"):
        raise RuntimeError("translation record missing")
    translation = translation_record["translations"]
    snapshots = source_snapshot(hub, recipes, denied)
    colors = {row["id"]: row for row in hub["COLORS"]}
    layouts = {row["id"]: row for row in hub["LAYOUTS"]}
    styles = {row["number"]: row for row in hub["STYLES"]}
    grouped = defaultdict(list)
    for pick in deck:
        grouped[pick["recipe"]].append(pick)
    jobs = []
    for recipe in recipes:
        for pick in grouped[recipe["id"]]:
            theme_index = int(pick["theme_index"])
            variant_count = 5 if (recipe["id"], pick["theme"]) in fifth_keys else 4
            jobs.append((recipe, theme_index, pick["theme"], variant_count))
    all_items = {}
    total_expected = TARGET_GROUPS
    completed = 0
    completed_themes = 0
    with ThreadPoolExecutor(max_workers=3) as executor:
        future_map = {
            executor.submit(
                generate_theme, recipe, theme_index, theme_text,
                snapshots[recipe["source"]], colors[recipe["color"]],
                layouts[recipe["layout"]], styles[recipe["style"]],
                translation, variant_count,
            ): (recipe, theme_index)
            for recipe, theme_index, theme_text, variant_count in jobs
        }
        for future in as_completed(future_map):
            recipe, theme_index = future_map[future]
            items = future.result()
            for item in items:
                all_items[(recipe["id"], theme_index, int(item["variant"]))] = item
            completed += len(items)
            completed_themes += 1
            atomic_json(PROGRESS, {
                "updated_at": now_iso(), "completed_themes": completed_themes,
                "theme_count": len(jobs), "last_recipe": recipe["id"], "last_theme_index": theme_index,
                "completed_prompts": completed, "target_prompts": total_expected,
                "elapsed_seconds": round(time.time() - started, 1),
            })
    catalog = []
    skipped = []
    used_seeds = set()
    used_fingerprints = set()
    theme_to_deck = {(pick["recipe"], pick["theme"]): index for index, pick in enumerate(deck, 1)}
    for pick in deck:
        recipe = by_id[pick["recipe"]]
        theme_index = int(pick["theme_index"])
        count = 5 if (recipe["id"], pick["theme"]) in fifth_keys else 4
        for variant in range(1, count + 1):
            item = all_items[(recipe["id"], theme_index, variant)]
            prompt = item["prompt"]
            fingerprint = normalize(prompt)
            digest = sha256_text(prompt)
            key = "%s-T%02d-V%d" % (recipe["id"], theme_index, variant)
            if fingerprint in fingerprints or fingerprint in used_fingerprints or normalize(key) in prior_keys:
                skipped.append({"key": key, "reason": "prior fingerprint or key"})
                continue
            index = len(catalog) + 1
            catalog.append({
                "index": index,
                "key": key,
                "title": item["title"],
                "series": recipe["series"],
                "prompt": prompt,
                "sha256": digest,
                "seed": deterministic_seed(key, used_seeds),
                "tag": "T%03d" % index,
                "recipe": recipe["id"],
                "theme_index": theme_index,
                "theme_zh": pick["theme"],
                "theme_en": translation["themes"]["%s-T%d" % (recipe["id"], theme_index)],
                "variant": variant,
                "source": recipe["source"],
                "style": recipe["style"],
                "color": recipe["color"],
                "layout": recipe["layout"],
                "deck_index": theme_to_deck[(recipe["id"], pick["theme"])],
            })
            used_fingerprints.add(fingerprint)
    if skipped or len(catalog) != TARGET_GROUPS:
        raise RuntimeError("catalog count %d, skipped %d" % (len(catalog), len(skipped)))
    if len({row["prompt"] for row in catalog}) != TARGET_GROUPS or len({row["seed"] for row in catalog}) != TARGET_GROUPS:
        raise RuntimeError("prompt or seed not unique")
    lengths = [len(row["prompt"]) for row in catalog]
    paragraph_counts = [len([p for p in re.split(r"\n\s*\n", row["prompt"]) if p.strip()]) for row in catalog]
    audit = {
        "status": "PASS",
        "prepared_at": now_iso(),
        "workflow": "MJ4.5 V2 dual 1MP",
        "graph_sha256": graph_hash,
        "node19": graph["19"]["inputs"],
        "node415": graph["415"]["inputs"],
        "node417": graph["417"]["inputs"],
        "node429": graph["429"]["inputs"],
        "pool_revision": revision,
        "hub_counts": hub_response.get("counts"),
        "eligible_auto_recipes": len(recipes),
        "automatic_themes": len(deck),
        "excluded_sources": len(denied),
        "excluded_matches": [],
        "source_tracks": len(snapshots),
        "catalog_groups": len(catalog),
        "unique_prompts": len({row["sha256"] for row in catalog}),
        "unique_seeds": len({row["seed"] for row in catalog}),
        "prompt_chars_min": min(lengths),
        "prompt_chars_max": max(lengths),
        "paragraphs_min": min(paragraph_counts),
        "paragraphs_max": max(paragraph_counts),
        "prior_theme_matches": len(deck) - len(fresh),
        "fifth_variant_themes": len(fifth_keys),
        "visual_acceptance": "not_run",
        "errors": [],
    }
    atomic_json(ROOT / "catalog.json", catalog)
    atomic_json(ROOT / "input_audit.json", audit)
    atomic_json(ROOT / "dedup_report.json", {
        "status": "PASS", "prior_fingerprints": len(fingerprints), "prior_keys": len(prior_keys),
        "prior_themes": len(prior_themes), "prior_theme_matches": len(deck) - len(fresh),
        "skipped": skipped, "catalog_count": len(catalog),
    })
    atomic_json(ROOT / "generation_summary.json", {
        "status": "PASS", "started_at": started, "finished_at": now_iso(),
        "elapsed_seconds": round(time.time() - started, 1), "catalog_count": len(catalog),
        "llm_model": load_json(LLM_CONFIG, {}).get("model"), "translation_usage": translation_record.get("usage"),
    })
    print("CATALOG_READY", len(catalog), "prompts", min(lengths), max(lengths), "chars", flush=True)


if __name__ == "__main__":
    main()
