# -*- coding: utf-8 -*-
"""Candidate-only, serial V2 experiments with graph and receipt reconciliation."""
import argparse
from contextlib import contextmanager, ExitStack
from copy import deepcopy
from datetime import datetime, timedelta, timezone
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import stat
import tempfile
import threading
import time
from urllib.request import Request, urlopen

try:
    import msvcrt
except ImportError:
    msvcrt = None
try:
    import fcntl
except ImportError:
    fcntl = None

import workflow_v2 as wv

ROOT = Path(__file__).resolve().parents[1]
MANIFEST = ROOT / "evidence/v2_candidate/experiment_graphs/manifest.json"
LABEL = re.compile(r"[A-Za-z0-9_-]{1,100}")
OUTPUT_FILENAME = re.compile(r"^[A-Za-z0-9_-]+\.png$")
LOCKS = {}
LOCKS_GUARD = threading.Lock()
GLOBAL_LOCK = Path(os.environ.get("ZMF_V2_GLOBAL_LOCK", r"C:\tmp_zmf\.zmf-v2-experiments.lock"))
COMFY_OUTPUT = Path(os.environ.get(
    "ZMF_V2_COMFY_OUTPUT",
    r"C:\Users\hello Teng\3D Objects\ComfyUI-aki-v3-IntelArc_20261031\ComfyUI-aki-v3-IntelArc\ComfyUI\output",
))
SAVE_NODES = {"M1": "437", "M2": "407"}
M1_BRANCH = {"16", "22", "23", "25", "26", "27", "28", "29", "394", "395", "396", "397", "408", "415", "417", "421", "424", "427", "429", "437"}
M2_BRANCH = {"66", "75", "77", "85", "269", "270", "271", "276", "277", "355", "358", "360", "407", "408", "415", "417", "419", "420", "421", "424", "427", "429", "433", "435", "436", "441"}
VARIANTS = {
    "baseline": {},
    "bicubic_only": {"77": {"pixels": ["441", 0]}},
    "bicubic_plus_qwen_vae_roundtrip": {
        "77": {"pixels": ["9002", 0]},
        "9001": {"class_type": "VAEEncode", "inputs": {"pixels": ["441", 0], "vae": ["271", 0]}},
        "9002": {"class_type": "VAEDecode", "inputs": {"samples": ["9001", 0], "vae": ["271", 0]}},
    },
    "no_moss_loras": {"394": {"strength_model": 0.0}, "395": {"strength_model": 0.0}},
}


class ExperimentError(ValueError):
    pass


def digest(data):
    return hashlib.sha256(data).hexdigest()


def canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def atomic_json(path, value):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    fd, name = tempfile.mkstemp(dir=path.parent, prefix=".experiment-")
    try:
        with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as handle:
            json.dump(value, handle, ensure_ascii=False, indent=2)
            handle.write("\n")
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(name, path)
    finally:
        Path(name).unlink(missing_ok=True)


def read_json(path):
    return json.loads(Path(path).read_text(encoding="utf-8-sig"))


def _is_link(path):
    return path.is_symlink() or getattr(path, "is_junction", lambda: False)()


def reject_symlink_components(path):
    path = Path(os.path.abspath(Path(path).expanduser()))
    for candidate in (path, *path.parents):
        if _is_link(candidate):
            raise ExperimentError("路径包含符号链接或 junction：" + str(candidate))
    return path


def safe_path(path, root, must_exist=False):
    root = Path(root)
    if _is_link(root):
        raise ExperimentError("根目录不能是符号链接或 junction")
    root_absolute = Path(os.path.abspath(root))
    root_resolved = root.resolve()
    raw = Path(os.path.abspath(path))
    try:
        relative = raw.relative_to(root_absolute)
    except ValueError as exc:
        raise ExperimentError("路径越界：" + str(path)) from exc
    cursor = root_absolute
    for part in relative.parts:
        cursor = cursor / part
        if _is_link(cursor):
            raise ExperimentError("路径包含符号链接或 junction：" + str(cursor))
    resolved = raw.resolve()
    try:
        resolved.relative_to(root_resolved)
    except ValueError as exc:
        raise ExperimentError("路径解析后越界：" + str(path)) from exc
    if must_exist and not resolved.is_file():
        raise ExperimentError("文件不存在：" + str(resolved))
    return resolved


def safe_source_file(path):
    raw = reject_symlink_components(path)
    if not raw.is_file():
        raise ExperimentError("源图不存在：" + str(raw))
    return raw


def read_regular_file(path):
    try:
        if os.name == "nt":
            import ctypes
            from ctypes import wintypes

            class FileTime(ctypes.Structure):
                _fields_ = [("low", wintypes.DWORD), ("high", wintypes.DWORD)]

            class FileInformation(ctypes.Structure):
                _fields_ = [
                    ("attributes", wintypes.DWORD),
                    ("creation", FileTime),
                    ("access", FileTime),
                    ("write", FileTime),
                    ("volume", wintypes.DWORD),
                    ("size_high", wintypes.DWORD),
                    ("size_low", wintypes.DWORD),
                    ("links", wintypes.DWORD),
                    ("index_high", wintypes.DWORD),
                    ("index_low", wintypes.DWORD),
                ]

            kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
            kernel32.CreateFileW.argtypes = [wintypes.LPCWSTR, wintypes.DWORD, wintypes.DWORD,
                                             wintypes.LPVOID, wintypes.DWORD, wintypes.DWORD, wintypes.HANDLE]
            kernel32.CreateFileW.restype = wintypes.HANDLE
            kernel32.GetFileInformationByHandle.argtypes = [wintypes.HANDLE, ctypes.POINTER(FileInformation)]
            kernel32.GetFileInformationByHandle.restype = wintypes.BOOL
            kernel32.GetFileType.argtypes = [wintypes.HANDLE]
            kernel32.GetFileType.restype = wintypes.DWORD
            kernel32.CloseHandle.argtypes = [wintypes.HANDLE]
            kernel32.CloseHandle.restype = wintypes.BOOL
            invalid = ctypes.c_void_p(-1).value
            handle = kernel32.CreateFileW(str(path), 0x80000000, 0x00000007, None, 3, 0x00200080, None)
            if handle == invalid:
                raise OSError(ctypes.WinError(ctypes.get_last_error()))
            fd = None
            try:
                info = FileInformation()
                if not kernel32.GetFileInformationByHandle(handle, ctypes.byref(info)):
                    raise OSError(ctypes.WinError(ctypes.get_last_error()))
                if info.attributes & 0x00000400:
                    raise ExperimentError("拒绝读取 reparse point：" + str(path))
                if kernel32.GetFileType(handle) != 1:
                    raise ExperimentError("拒绝读取非磁盘普通文件：" + str(path))
                fd = msvcrt.open_osfhandle(handle, os.O_RDONLY)
                handle = None
                with os.fdopen(fd, "rb") as source:
                    fd = None
                    return source.read()
            finally:
                if fd is not None:
                    os.close(fd)
                if handle is not None:
                    kernel32.CloseHandle(handle)
        flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0)
        fd = os.open(path, flags)
        with os.fdopen(fd, "rb") as source:
            if not stat.S_ISREG(os.fstat(source.fileno()).st_mode):
                raise ExperimentError("拒绝读取非普通文件：" + str(path))
            return source.read()
    except OSError as exc:
        raise ExperimentError("无法安全读取文件：" + str(path)) from exc


@contextmanager
def _file_lock(directory, name):
    directory = reject_symlink_components(directory)
    directory.mkdir(parents=True, exist_ok=True)
    lock_path = safe_path(directory / name, directory)
    key = str(lock_path)
    with LOCKS_GUARD:
        thread_lock = LOCKS.setdefault(key, threading.Lock())
    with thread_lock:
        with lock_path.open("a+b") as handle:
            if handle.seek(0, os.SEEK_END) == 0:
                handle.write(b"\0")
                handle.flush()
            handle.seek(0)
            try:
                if msvcrt is not None:
                    msvcrt.locking(handle.fileno(), msvcrt.LK_NBLCK, 1)
                else:
                    fcntl.flock(handle.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
            except OSError as exc:
                raise ExperimentError("另一个进程正在占用运行锁：" + str(lock_path)) from exc
            try:
                yield
            finally:
                handle.seek(0)
                if msvcrt is not None:
                    msvcrt.locking(handle.fileno(), msvcrt.LK_UNLCK, 1)
                else:
                    fcntl.flock(handle.fileno(), fcntl.LOCK_UN)


def execution_lock(directory):
    return _file_lock(directory, ".execute.lock")


@contextmanager
def global_execution_lock():
    with _file_lock(GLOBAL_LOCK.parent, GLOBAL_LOCK.name):
        yield


def submission_lock():
    path = Path(os.environ.get("ZMF_V2_SUBMISSION_LOCK", str(GLOBAL_LOCK) + ".submit"))
    return _file_lock(path.parent, path.name)


def ledger_lock(directory):
    return _file_lock(directory, ".ledger.lock")


def submitted_output_count(rows):
    return sum(len(row.get("output_stages", [])) for row in rows
               if row.get("status") in ("submitting", "accepted", "done"))


def plan_submitted_outputs(plan_dir):
    plan_dir = Path(plan_dir)
    path = safe_path(plan_dir / "ledger.json", plan_dir)
    if not path.exists():
        return 0
    rows = read_json(path)
    if not isinstance(rows, list):
        raise ExperimentError("ledger.json 必须是列表")
    return submitted_output_count(rows)


def write_ledger_row(ledger_path, row):
    ledger_path = safe_path(ledger_path, Path(ledger_path).parent)
    with ledger_lock(ledger_path.parent):
        rows = read_json(ledger_path) if ledger_path.exists() else []
        if not isinstance(rows, list):
            raise ExperimentError("ledger.json 必须是列表")
        for index, existing in enumerate(rows):
            if existing.get("id") == row["id"]:
                human = existing.get("human_review")
                if human is not None:
                    row["human_review"] = deepcopy(human)
                rows[index] = row
                break
        else:
            rows.append(row)
        declared = [item.get("filename") for existing in rows for item in existing.get("files", [])
                    if isinstance(item, dict) and isinstance(item.get("filename"), str)]
        if len(declared) != len(set(declared)):
            raise ExperimentError("台账输出文件名必须全局唯一")
        atomic_json(ledger_path, rows)


def parse_deadline(value):
    if not isinstance(value, str):
        raise ExperimentError("deadline_at 必须是 ISO 时间")
    try:
        deadline = datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError as exc:
        raise ExperimentError("deadline_at 格式无效") from exc
    if deadline.tzinfo is None:
        raise ExperimentError("deadline_at 必须包含时区")
    return deadline.astimezone(timezone.utc)


def remaining_seconds(deadline):
    return (deadline - datetime.now(timezone.utc)).total_seconds()


def stop_requested():
    value = os.environ.get("ZMF_V2_STOP_FILE")
    return bool(value and Path(value).exists())


def build_graph(variant, output_stages, source_image=None, parameters=None):
    if variant not in VARIANTS or output_stages not in (("M1",), ("M2",), ("M1", "M2")):
        raise ExperimentError("未知实验图或输出集合")
    if output_stages == ("M2",) and (
            not isinstance(source_image, str) or not OUTPUT_FILENAME.fullmatch(source_image)):
        raise ExperimentError("M2-only 必须提供安全的固定 M1 源图文件名")
    if output_stages == ("M1", "M2") and source_image is not None:
        raise ExperimentError("双阶段实验由 M1 输出驱动 M2，不接受外部固定源图")
    graph = wv.load_candidate_graph()
    if output_stages == ("M1",):
        graph["16"]["inputs"].update(latent_image=["22", 0], denoise=1.0)
        graph = {key: value for key, value in graph.items() if key not in M2_BRANCH}
    elif output_stages == ("M2",):
        graph = {key: value for key, value in graph.items() if key not in M1_BRANCH}
        graph["441"]["inputs"]["image"] = ["419", 0]
        graph["419"]["inputs"]["image"] = source_image
    for node_id, value in VARIANTS[variant].items():
        inputs = value.get("inputs", value)
        if node_id not in graph:
            graph[node_id] = {"class_type": value.get("class_type", "VAEDecode"), "inputs": {}}
        graph[node_id]["inputs"].update(deepcopy(inputs))
    graph = wv.inject_parameters(graph, parameters or {})
    for node_id, node in graph.items():
        for value in node.get("inputs", {}).values():
            if isinstance(value, list) and len(value) == 2 and isinstance(value[0], str) and isinstance(value[1], int):
                if value[0] not in graph:
                    raise ExperimentError(f"实验图节点 {node_id} 存在悬空连线：{value[0]}")
    return graph


def graph_hash(graph):
    return digest((canonical(graph) + "\n").encode("utf-8"))


def manifest_hashes():
    manifest = read_json(MANIFEST)
    if manifest.get("schema_version") != "1.0":
        raise ExperimentError("实验图清单版本不支持")
    return manifest


def load_graph(name):
    manifest = manifest_hashes()
    row = manifest["graphs"].get(name)
    if not row:
        raise ExperimentError("实验图未登记：" + name)
    if not isinstance(row.get("file"), str) or not re.fullmatch(r"[A-Za-z0-9_-]+\.json", row["file"]):
        raise ExperimentError("实验图文件名无效：" + name)
    path = safe_path(MANIFEST.parent / row["file"], MANIFEST.parent, must_exist=True)
    if digest(path.read_bytes()) != row["sha256"]:
        raise ExperimentError("实验图哈希不符：" + name)
    graph = read_json(path)
    if graph_hash(graph) != row["graph_sha256"]:
        raise ExperimentError("实验图规范哈希不符：" + name)
    return graph


def validate_plan(plan):
    if not isinstance(plan, dict) or plan.get("schema_version") != "1.0" or not plan.get("experiment_id"):
        raise ExperimentError("计划格式无效")
    if not isinstance(plan.get("items"), list) or not plan["items"]:
        raise ExperimentError("计划 items 必须非空")
    seen = set()
    hashes = manifest_hashes()
    total_outputs = 0
    for row in plan["items"]:
        if not isinstance(row, dict) or not LABEL.fullmatch(str(row.get("id", ""))):
            raise ExperimentError("实验项 id 无效")
        if row.get("variant") not in VARIANTS or not isinstance(row.get("parameters"), dict):
            raise ExperimentError(row["id"] + " 实验参数无效")
        if row["id"] in seen:
            raise ExperimentError("实验项 id 重复：" + row["id"])
        seen.add(row["id"])
        stages = row.get("output_stages")
        if stages not in (["M1"], ["M2"], ["M1", "M2"]):
            raise ExperimentError(row["id"] + " output_stages 无效")
        if stages == ["M1", "M2"] and row.get("source_path"):
            raise ExperimentError(row["id"] + " 双阶段实验不接受外部固定源图")
        total_outputs += len(stages)
        if row.get("graph") != row.get("id"):
            raise ExperimentError(row["id"] + " 实验图必须与实验项 id 同名")
        name = row.get("graph")
        if name not in hashes["graphs"]:
            raise ExperimentError(row["id"] + " 实验图未登记")
        graph = load_graph(name)
        expected = build_graph(row["variant"], tuple(stages), row.get("source_image"), row.get("parameters"))
        if canonical(graph) != canonical(expected):
            raise ExperimentError(row["id"] + " 实验图与登记不符")
        if row.get("source_path"):
            source = safe_source_file(row["source_path"])
            if digest(read_regular_file(source)) != row.get("source_sha256"):
                raise ExperimentError("源图缺失或哈希不符：" + row["id"])
    if plan.get("output_count") != total_outputs:
        raise ExperimentError("output_count 与 items 不一致")
    return plan


def prepare_plan(plan, input_dir):
    plan = validate_plan(deepcopy(plan))
    input_dir = reject_symlink_components(Path(input_dir))
    input_dir.mkdir(parents=True, exist_ok=True)
    for row in plan["items"]:
        if not row.get("source_path"):
            continue
        source = safe_source_file(row["source_path"])
        data = read_regular_file(source)
        actual = digest(data)
        if actual != row.get("source_sha256"):
            raise ExperimentError("源图哈希不符：" + row["id"])
        target = safe_path(input_dir / (row["id"] + ".png"), input_dir)
        if target.exists() and digest(target.read_bytes()) != actual:
            raise ExperimentError("输入目标已有不同内容：" + str(target))
        if not target.exists():
            target.write_bytes(data)
        row["source_path"] = str(source.resolve())
        row["source_image"] = target.name
        expected = build_graph(row["variant"], tuple(row["output_stages"]), target.name, row.get("parameters"))
        if canonical(load_graph(row["id"])) != canonical(expected):
            raise ExperimentError("固定源图实验图未正确参数化：" + row["id"])
        row["graph"] = row["id"]
    return plan


def request(base, route, body=None, timeout=60):
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode("utf-8")
    req = Request(base + route, data=data, headers={"Content-Type": "application/json"})
    with urlopen(req, timeout=timeout) as response:
        return json.loads(response.read().decode("utf-8"))


def upload_input_image(base, path, timeout=60):
    path = Path(path)
    data = read_regular_file(path)
    boundary = "zmf-exp-" + secrets.token_hex(16)
    payload = b"".join([
        ("--%s\r\nContent-Disposition: form-data; name=\"image\"; filename=\"%s\"\r\n"
         "Content-Type: application/octet-stream\r\n\r\n" % (boundary, path.name)).encode(),
        data,
        ("\r\n--%s\r\nContent-Disposition: form-data; name=\"overwrite\"\r\n\r\ntrue\r\n"
         "\r\n--%s--\r\n" % (boundary, boundary)).encode(),
    ])
    req = Request(base + "/upload/image", data=payload,
                  headers={"Content-Type": "multipart/form-data; boundary=" + boundary})
    try:
        with urlopen(req, timeout=timeout) as response:
            result = json.loads(response.read().decode("utf-8"))
    except (OSError, ValueError) as exc:
        raise ExperimentError("ComfyUI 输入图上传失败：" + path.name) from exc
    if result.get("name") != path.name or result.get("subfolder"):
        raise ExperimentError("ComfyUI 输入图上传结果不符：" + path.name)
    return result


def collect_outputs(entry, row):
    outputs = []
    prefix = row.get("prefix")
    if not isinstance(prefix, str) or not prefix.startswith("ZMF_EXP_") or not LABEL.fullmatch(prefix):
        raise ExperimentError("输出前缀无效")
    for stage in row["output_stages"]:
        images = entry.get("outputs", {}).get(SAVE_NODES[stage], {}).get("images", [])
        names = []
        for item in images:
            if not isinstance(item, dict) or item.get("type") != "output" or item.get("subfolder"):
                continue
            filename = item.get("filename")
            if not isinstance(filename, str) or not OUTPUT_FILENAME.fullmatch(filename):
                raise ExperimentError("ComfyUI 返回了非法输出文件名")
            if filename.startswith(prefix + "_" + stage + "_"):
                names.append(filename)
        if len(names) != 1:
            raise ExperimentError(f"{row['id']} {stage} 未返回唯一输出文件")
        outputs.append({"stage": stage, "filename": names[0]})
    return outputs


def materialize_output(filename, output_dir):
    source = safe_path(COMFY_OUTPUT / filename, COMFY_OUTPUT, must_exist=True)
    data = read_regular_file(source)
    target = safe_path(Path(output_dir) / filename, output_dir)
    if target.exists():
        if digest(read_regular_file(target)) != digest(data):
            raise ExperimentError("夜跑输出目标已有不同内容：" + filename)
        return target
    fd, name = tempfile.mkstemp(dir=output_dir, prefix=".experiment-output-", suffix=".png")
    try:
        with os.fdopen(fd, "wb") as handle:
            handle.write(data)
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(name, target)
    finally:
        Path(name).unlink(missing_ok=True)
    return target


def recover_one(row, ledger_path, state, output_dir, comfy, poll_seconds, deadline):
    pid = row.get("prompt_id")
    if not isinstance(pid, str) or not LABEL.fullmatch(pid):
        raise ExperimentError("回执不明，停止且不自动重发：" + row["id"])
    if isinstance(deadline, str):
        deadline = parse_deadline(deadline)
    while True:
        remaining = remaining_seconds(deadline)
        if remaining <= 0:
            raise ExperimentError("已超过全局截止时间，保留台账且不重发：" + row["id"])
        entry = request(comfy, "/history/" + pid, timeout=min(60, remaining)).get(pid)
        if entry and entry.get("status", {}).get("completed"):
            if entry.get("status", {}).get("status_str") == "error":
                raise ExperimentError("ComfyUI 报错：" + pid)
            files = collect_outputs(entry, row)
            break
        remaining = remaining_seconds(deadline)
        if remaining <= 0:
            raise ExperimentError("等待 history 超时，保留台账且不重发：" + pid)
        time.sleep(min(poll_seconds, remaining))
    if remaining_seconds(deadline) <= 0:
        raise ExperimentError("完成回执已超过全局截止时间，保留台账且不重发：" + row["id"])
    for item in files:
        path = materialize_output(item["filename"], output_dir)
        data = read_regular_file(path)
        item.update(sha256=digest(data), bytes=len(data))
    if remaining_seconds(deadline) <= 0:
        raise ExperimentError("输出校验已超过全局截止时间，保留台账且不重发：" + row["id"])
    row.update(status="done", files=files, completed_at=datetime.now().astimezone().isoformat(timespec="seconds"))
    write_ledger_row(ledger_path, row)


def recover_existing(output_dir, comfy, deadline, global_lock_held=False):
    output_dir = Path(output_dir)
    if _is_link(output_dir):
        raise ExperimentError("输出目录不能是符号链接或 junction")
    deadline = parse_deadline(deadline)
    if remaining_seconds(deadline) <= 0:
        raise ExperimentError("已超过全局截止时间，不恢复既有输出")
    with ExitStack() as stack:
        if not global_lock_held:
            stack.enter_context(global_execution_lock())
        stack.enter_context(execution_lock(output_dir))
        ledger_path = safe_path(output_dir / "ledger.json", output_dir)
        if not ledger_path.exists():
            return {"ledger_submitted_outputs": 0, "ledger": str(ledger_path)}
        with ledger_lock(output_dir):
            rows = read_json(ledger_path)
        if not isinstance(rows, list):
            raise ExperimentError("ledger.json 必须是列表")
        for row in rows:
            if not isinstance(row, dict) or not isinstance(row.get("id"), str):
                raise ExperimentError("台账行格式无效")
            status = row.get("status")
            if status == "submitting":
                raise ExperimentError("回执不明，停止且不自动重发：" + row["id"])
            if status == "done":
                files = row.get("files", [])
                if not isinstance(files, list) or len(files) != len(row.get("output_stages", [])):
                    raise ExperimentError("已完成台账文件不完整：" + row["id"])
                for item in files:
                    path = safe_path(output_dir / item["filename"], output_dir, must_exist=True)
                    if digest(read_regular_file(path)) != item.get("sha256"):
                        raise ExperimentError("已完成输出哈希不符：" + row["id"])
            elif status == "accepted":
                recover_one(row, ledger_path, rows, output_dir, comfy, 12, deadline)
            else:
                raise ExperimentError("台账状态无效：" + row["id"])
        return {"ledger_submitted_outputs": submitted_output_count(rows), "ledger": str(ledger_path)}


def execute(plan, output_dir, comfy, max_outputs, hours, require_confirmation, deadline_at=None,
            global_lock_held=False):
    if not require_confirmation:
        raise ExperimentError("真实执行必须显式确认")
    if type(max_outputs) is not int or not 1 <= max_outputs <= 1000 or not 0 < hours <= 12:
        raise ExperimentError("输出数须为 1–1000，时长须大于 0 且不超过 12 小时")
    if plan.get("status") != "ready_for_dry_run":
        raise ExperimentError("计划尚未解除配对或输入阻塞，不得执行")
    output_dir = Path(output_dir)
    if _is_link(output_dir):
        raise ExperimentError("输出目录不能是符号链接或 junction")
    with ExitStack() as stack:
        if not global_lock_held:
            stack.enter_context(global_execution_lock())
        stack.enter_context(execution_lock(output_dir))
        input_dir = Path(output_dir) / "inputs"
        plan = prepare_plan(plan, input_dir)
        ledger_path = safe_path(Path(output_dir) / "ledger.json", output_dir)
        with ledger_lock(output_dir):
            state = read_json(ledger_path) if ledger_path.exists() else []
        if not isinstance(state, list):
            raise ExperimentError("ledger.json 必须是列表")
        by_id = {row["id"]: row for row in state}
        ledger_submitted = submitted_output_count(state)
        execution_state_path = safe_path(Path(output_dir) / "execution_state.json", output_dir)
        requested_deadline = parse_deadline(deadline_at) if deadline_at else None
        if execution_state_path.exists():
            run_state = read_json(execution_state_path)
            if not isinstance(run_state, dict) or run_state.get("schema_version") != "1.0":
                raise ExperimentError("计划执行状态格式无效")
            persisted_cap = run_state.get("max_outputs")
            if type(persisted_cap) is not int or not 1 <= persisted_cap <= 1000:
                raise ExperimentError("计划执行状态 max_outputs 无效")
            if max_outputs > persisted_cap:
                raise ExperimentError("恢复不得扩大计划输出上限")
            max_outputs = min(max_outputs, persisted_cap)
            persisted_deadline = parse_deadline(run_state.get("deadline_at"))
            deadline = min(persisted_deadline, requested_deadline) if requested_deadline else persisted_deadline
            run_state["deadline_at"] = deadline.isoformat(timespec="seconds")
            run_state["max_outputs"] = max_outputs
            atomic_json(execution_state_path, run_state)
        else:
            deadline = requested_deadline or (datetime.now(timezone.utc) + timedelta(hours=hours))
            atomic_json(execution_state_path, {
                "schema_version": "1.0",
                "started_at": datetime.now(timezone.utc).isoformat(timespec="seconds"),
                "deadline_at": deadline.isoformat(timespec="seconds"),
                "max_outputs": max_outputs,
            })
        submitted = 0
        stopped_reason = None
        for planned in plan["items"]:
            row = by_id.get(planned["id"])
            if row:
                if row.get("status") == "submitting":
                    raise ExperimentError("上次提交状态不明，先人工核对，不重发：" + row["id"])
                if row.get("status") == "done":
                    files = row.get("files", [])
                    if not isinstance(files, list) or len(files) != len(row.get("output_stages", [])):
                        raise ExperimentError("已完成台账文件不完整：" + row["id"])
                    for item in files:
                        path = safe_path(Path(output_dir) / item["filename"], output_dir, must_exist=True)
                        if digest(read_regular_file(path)) != item.get("sha256"):
                            raise ExperimentError("已完成输出哈希不符：" + row["id"])
                    continue
                if row.get("status") == "accepted":
                    recover_one(row, ledger_path, state, output_dir, comfy, 12, deadline)
                    continue
            if stop_requested():
                stopped_reason = "stopped"
                break
            item_outputs = len(planned["output_stages"])
            if ledger_submitted + item_outputs > max_outputs:
                stopped_reason = "output_cap_reached"
                break
            remaining = remaining_seconds(deadline)
            if remaining <= 0:
                stopped_reason = "deadline_reached"
                break
            if planned.get("source_image"):
                upload_input_image(comfy, safe_path(input_dir / planned["source_image"], input_dir,
                                                   must_exist=True), timeout=min(60, remaining))
            queue = request(comfy, "/queue", timeout=min(60, remaining))
            if queue.get("running") or queue.get("pending"):
                raise ExperimentError("队列非空，停止提交")
            if remaining_seconds(deadline) <= 0:
                stopped_reason = "deadline_reached"
                break
            graph = load_graph(planned["id"])
            prefix = "ZMF_EXP_" + secrets.token_hex(10)
            overrides = {}
            if "M1" in planned["output_stages"]:
                overrides["m1_prefix"] = prefix + "_M1"
            if "M2" in planned["output_stages"]:
                overrides["m2_prefix"] = prefix + "_M2"
            graph = wv.inject_parameters(graph, overrides)
            remaining = remaining_seconds(deadline)
            if remaining <= 0:
                stopped_reason = "deadline_reached"
                break
            # Stop requests share this lock, so the final check and /prompt have one order.
            with submission_lock():
                if stop_requested():
                    stopped_reason = "stopped"
                    break
                row = {**deepcopy(planned), "prefix": prefix, "status": "submitting",
                       "workflow_graph_sha256": graph_hash(graph),
                       "human_review": {"selection": None, "selected": False}}
                state.append(row)
                write_ledger_row(ledger_path, row)
                remaining = remaining_seconds(deadline)
                if remaining <= 0:
                    raise ExperimentError("提交前已超过全局截止时间，保留台账且不重发：" + row["id"])
                response = request(comfy, "/prompt", {"prompt": graph, "client_id": "zmf-candidate-experiment"},
                                   timeout=min(60, remaining))
                pid = response.get("prompt_id")
                if not pid:
                    raise ExperimentError("未取得 prompt_id，停止且不自动重发：" + row["id"])
                row.update(prompt_id=pid, status="accepted")
                write_ledger_row(ledger_path, row)
            count = len(row["output_stages"])
            submitted += count
            ledger_submitted += count
            recover_one(row, ledger_path, state, output_dir, comfy, 12, deadline)
        return {"submitted_outputs": submitted, "ledger_submitted_outputs": ledger_submitted,
                "stop_reason": stopped_reason, "ledger": str(ledger_path)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--comfy", default="http://127.0.0.1:8188")
    parser.add_argument("--max-outputs", type=int, default=1)
    parser.add_argument("--hours", type=float, default=1)
    parser.add_argument("--run", action="store_true")
    parser.add_argument("--confirm-live-write", action="store_true")
    args = parser.parse_args()
    if not 1 <= args.max_outputs <= 1000 or not 0 < args.hours <= 12:
        parser.error("输出数须为 1–1000，时长须大于 0 且不超过 12 小时")
    plan = read_json(args.plan)
    validate_plan(plan)
    if not args.run:
        print(json.dumps({"mode": "dry-run", "outputs": plan["output_count"], "submitted": 0}, ensure_ascii=False))
        return
    if not args.confirm_live_write:
        parser.error("真实执行还须 --confirm-live-write")
    print(json.dumps(execute(plan, args.output, args.comfy, args.max_outputs, args.hours, True), ensure_ascii=False))


if __name__ == "__main__":
    main()
