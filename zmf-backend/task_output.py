# -*- coding: utf-8 -*-
import hashlib
import re

SCHEMA_VERSION = "1.0"
HASH_RE = re.compile(r"^[0-9a-f]{64}$")


class RecordError(ValueError):
    pass


def _exact_keys(value, keys, field):
    if not isinstance(value, dict):
        raise RecordError(f"{field} must be an object")
    missing = sorted(set(keys) - set(value))
    extra = sorted(set(value) - set(keys))
    if missing or extra:
        raise RecordError(f"{field} keys invalid: missing={missing}, extra={extra}")


def _text(value, field):
    if not isinstance(value, str) or not value:
        raise RecordError(f"{field} must be a non-empty string")


def _hash(value, field):
    if not isinstance(value, str) or not HASH_RE.fullmatch(value):
        raise RecordError(f"{field} must be a sha256 hex string")


def _seed(value, field):
    if type(value) is not int or not 0 <= value < 2 ** 64:
        raise RecordError(f"{field} must be an unsigned 64-bit integer")


def validate_task(task):
    keys = {"schema_version", "task_id", "created_at", "creative", "compilation", "model", "parameters", "output_ids"}
    _exact_keys(task, keys, "task")
    if task["schema_version"] != SCHEMA_VERSION:
        raise RecordError("task.schema_version unsupported")
    _text(task["task_id"], "task.task_id")
    _text(task["created_at"], "task.created_at")

    creative = task["creative"]
    _exact_keys(creative, {"theme", "recipe_id", "source_asset_ids", "spec"}, "task.creative")
    _text(creative["theme"], "task.creative.theme")
    _text(creative["recipe_id"], "task.creative.recipe_id")
    if not isinstance(creative["source_asset_ids"], list) or not all(isinstance(x, str) and x for x in creative["source_asset_ids"]):
        raise RecordError("task.creative.source_asset_ids invalid")
    if not isinstance(creative["spec"], dict):
        raise RecordError("task.creative.spec must be an object")

    compilation = task["compilation"]
    _exact_keys(compilation, {"prompt", "prompt_sha256", "negative_prompt", "compiler_version", "source_data_hash", "pool_revision"}, "task.compilation")
    _text(compilation["prompt"], "task.compilation.prompt")
    _hash(compilation["prompt_sha256"], "task.compilation.prompt_sha256")
    if not isinstance(compilation["negative_prompt"], str):
        raise RecordError("task.compilation.negative_prompt must be a string")
    _text(compilation["compiler_version"], "task.compilation.compiler_version")
    _hash(compilation["source_data_hash"], "task.compilation.source_data_hash")
    _text(compilation["pool_revision"], "task.compilation.pool_revision")

    model = task["model"]
    _exact_keys(model, {"profile_sha256", "workflow_graph_sha256"}, "task.model")
    _hash(model["profile_sha256"], "task.model.profile_sha256")
    _hash(model["workflow_graph_sha256"], "task.model.workflow_graph_sha256")

    parameters = task["parameters"]
    _exact_keys(parameters, {"moss_seed", "krea2_seed", "krea2_start_at_step"}, "task.parameters")
    _seed(parameters["moss_seed"], "task.parameters.moss_seed")
    _seed(parameters["krea2_seed"], "task.parameters.krea2_seed")
    start = parameters["krea2_start_at_step"]
    if type(start) is not int or not 0 <= start < 8:
        raise RecordError("task.parameters.krea2_start_at_step must be between 0 and 7")

    output_ids = task["output_ids"]
    if not isinstance(output_ids, list) or len(output_ids) != 2 or not all(isinstance(x, str) and x for x in output_ids):
        raise RecordError("task.output_ids must contain exactly two non-empty strings")
    if len(set(output_ids)) != 2:
        raise RecordError("task.output_ids must be unique")
    return task


def validate_output(output):
    keys = {"schema_version", "output_id", "task_id", "stage", "state", "prompt_id", "filename", "sha256", "width", "height", "created_at", "automatic_verdict", "human_selection"}
    _exact_keys(output, keys, "output")
    if output["schema_version"] != SCHEMA_VERSION:
        raise RecordError("output.schema_version unsupported")
    _text(output["output_id"], "output.output_id")
    _text(output["task_id"], "output.task_id")
    if output["stage"] not in ("M1", "M2"):
        raise RecordError("output.stage must be M1 or M2")
    if output["state"] not in ("planned", "accepted", "completed", "failed"):
        raise RecordError("output.state invalid")
    if output["prompt_id"] is not None and not isinstance(output["prompt_id"], str):
        raise RecordError("output.prompt_id must be a string or null")
    if output["filename"] is not None and (not isinstance(output["filename"], str) or not output["filename"]):
        raise RecordError("output.filename must be a non-empty string or null")
    if output["sha256"] is not None:
        _hash(output["sha256"], "output.sha256")
    for name in ("width", "height"):
        if output[name] is not None and (type(output[name]) is not int or output[name] < 1):
            raise RecordError(f"output.{name} must be a positive integer or null")
    _text(output["created_at"], "output.created_at")

    automatic = output["automatic_verdict"]
    _exact_keys(automatic, {"reviewer_type", "pass"}, "output.automatic_verdict")
    if automatic["reviewer_type"] not in ("automatic", "automatic_vision") or type(automatic["pass"]) is not bool:
        raise RecordError("output.automatic_verdict invalid")

    human = output["human_selection"]
    _exact_keys(human, {"reviewer_type", "selection", "selected"}, "output.human_selection")
    if human["reviewer_type"] != "human":
        raise RecordError("output.human_selection.reviewer_type must be human")
    if human["selection"] not in (None, "selected", "backup", "rejected"):
        raise RecordError("output.human_selection.selection invalid")
    if type(human["selected"]) is not bool or human["selected"] != (human["selection"] == "selected"):
        raise RecordError("output.human_selection.selected must match selection")

    if output["state"] == "accepted" and not output["prompt_id"]:
        raise RecordError("accepted output requires prompt_id")
    if output["state"] == "completed" and not all(output[name] is not None for name in ("filename", "sha256", "width", "height")):
        raise RecordError("completed output requires filename, sha256, width and height")
    return output


def validate_pair(task, outputs):
    validate_task(task)
    if not isinstance(outputs, list) or len(outputs) != 2:
        raise RecordError("a task must have exactly two outputs")
    for output in outputs:
        validate_output(output)
    if {x["output_id"] for x in outputs} != set(task["output_ids"]):
        raise RecordError("output ids do not match task.output_ids")
    if any(x["task_id"] != task["task_id"] for x in outputs):
        raise RecordError("output task_id does not match task")
    if {x["stage"] for x in outputs} != {"M1", "M2"}:
        raise RecordError("task outputs must contain one M1 and one M2")
    return task, outputs


def new_task(*, task_id, created_at, theme, recipe_id, source_asset_ids, spec, prompt,
             negative_prompt, compiler_version, source_data_hash, pool_revision,
             profile_sha256, workflow_graph_sha256, moss_seed, krea2_seed,
             krea2_start_at_step):
    task = {
        "schema_version": SCHEMA_VERSION,
        "task_id": task_id,
        "created_at": created_at,
        "creative": {"theme": theme, "recipe_id": recipe_id, "source_asset_ids": source_asset_ids, "spec": spec},
        "compilation": {
            "prompt": prompt,
            "prompt_sha256": hashlib.sha256(prompt.encode("utf-8")).hexdigest(),
            "negative_prompt": negative_prompt,
            "compiler_version": compiler_version,
            "source_data_hash": source_data_hash,
            "pool_revision": pool_revision,
        },
        "model": {"profile_sha256": profile_sha256, "workflow_graph_sha256": workflow_graph_sha256},
        "parameters": {"moss_seed": moss_seed, "krea2_seed": krea2_seed, "krea2_start_at_step": krea2_start_at_step},
        "output_ids": [f"{task_id}_M1", f"{task_id}_M2"],
    }
    return validate_task(task)


def new_output(*, task_id, stage, created_at):
    output = {
        "schema_version": SCHEMA_VERSION,
        "output_id": f"{task_id}_{stage}",
        "task_id": task_id,
        "stage": stage,
        "state": "planned",
        "prompt_id": None,
        "filename": None,
        "sha256": None,
        "width": None,
        "height": None,
        "created_at": created_at,
        "automatic_verdict": {"reviewer_type": "automatic", "pass": False},
        "human_selection": {"reviewer_type": "human", "selection": None, "selected": False},
    }
    return validate_output(output)
