# -*- coding: utf-8 -*-
import ctypes
from contextlib import contextmanager
import json
import os
from pathlib import Path
import secrets
import stat
import subprocess
import sys
from urllib.request import urlopen

import experiment_v2 as ex

REPO_ROOT = Path(os.path.abspath(Path(os.environ.get(
    "ZMF_V2_REPO_ROOT",
    r"C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-source-repo",
)).expanduser()))
RUN_ROOT = Path(os.path.abspath(Path(os.environ.get(
    "ZMF_V2_NIGHT_ROOT", r"C:\tmp_zmf\zmf_v2_night_run"
)).expanduser()))
RUNNER = REPO_ROOT / "scripts/run_night_experiments.py"
PLAN_DIR = REPO_ROOT / "evidence/v2_candidate/experiment_plans"
PLAN_ORDER = ("X1", "X7", "X4", "X2", "X3", "X6", "Y_PROBE")
CONTROL_FILE = RUN_ROOT / "controller.json"
STOP_FILE = RUN_ROOT / "stop_requested.json"
LOG_FILE = RUN_ROOT / "night_runner.log"
COMFY_QUEUE = "http://127.0.0.1:8188/queue"
CONTROL_TOKEN = secrets.token_urlsafe(32)


def authorized(token):
    return isinstance(token, str) and secrets.compare_digest(token, CONTROL_TOKEN)


class ControlError(ValueError):
    pass


def _read_json(path, default=None):
    path = Path(path)
    try:
        if not path.exists() and not ex._is_link(path):
            return default
        safe = ex.safe_path(path, path.parent)
        return json.loads(ex.read_regular_file(safe).decode("utf-8-sig"))
    except (OSError, ValueError, ex.ExperimentError):
        return default


def _process_identity(pid):
    if type(pid) is not int or pid <= 0:
        return None
    if os.name == "nt":
        from ctypes import wintypes
        kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
        kernel32.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
        kernel32.OpenProcess.restype = wintypes.HANDLE
        kernel32.GetProcessTimes.argtypes = [wintypes.HANDLE, ctypes.POINTER(wintypes.FILETIME),
                                            ctypes.POINTER(wintypes.FILETIME), ctypes.POINTER(wintypes.FILETIME),
                                            ctypes.POINTER(wintypes.FILETIME)]
        kernel32.GetProcessTimes.restype = wintypes.BOOL
        kernel32.CloseHandle.argtypes = [wintypes.HANDLE]
        kernel32.CloseHandle.restype = wintypes.BOOL
        handle = kernel32.OpenProcess(0x1000 | 0x0400, False, pid)
        if not handle:
            return None
        try:
            creation = wintypes.FILETIME()
            exit_time = wintypes.FILETIME()
            kernel_time = wintypes.FILETIME()
            user_time = wintypes.FILETIME()
            if not kernel32.GetProcessTimes(handle, ctypes.byref(creation), ctypes.byref(exit_time),
                                            ctypes.byref(kernel_time), ctypes.byref(user_time)):
                return None
            if exit_time.dwLowDateTime or exit_time.dwHighDateTime:
                return None
            return str((creation.dwHighDateTime << 32) | creation.dwLowDateTime)
        finally:
            kernel32.CloseHandle(handle)
    try:
        fields = Path(f"/proc/{pid}/stat").read_text(encoding="utf-8").rsplit(")", 1)[1].split()
        if fields[0] == "Z":
            return None
        return fields[19]
    except (OSError, IndexError):
        return None


def _active(state):
    if not isinstance(state, dict) or type(state.get("pid")) is not int or state["pid"] <= 0:
        return False
    pid = state["pid"]
    if os.name != "nt":
        try:
            reaped, _ = os.waitpid(pid, os.WNOHANG)
            if reaped == pid:
                return False
        except (ChildProcessError, OSError):
            pass
    identity = _process_identity(pid)
    return identity is not None and identity == state.get("process_identity")


def _prepare_root():
    ex.reject_symlink_components(RUN_ROOT)
    RUN_ROOT.mkdir(parents=True, exist_ok=True)
    ex.reject_symlink_components(RUN_ROOT)


@contextmanager
def _open_log_append():
    ex.reject_symlink_components(RUN_ROOT)
    path = ex.safe_path(LOG_FILE, RUN_ROOT)
    if os.name != "nt":
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_APPEND | getattr(os, "O_NOFOLLOW", 0))
        try:
            if not stat.S_ISREG(os.fstat(fd).st_mode):
                raise ControlError("夜跑日志必须是普通文件")
            with os.fdopen(fd, "ab") as handle:
                fd = None
                yield handle
        finally:
            if fd is not None:
                os.close(fd)
        return
    from ctypes import wintypes

    class FileTime(ctypes.Structure):
        _fields_ = [("low", wintypes.DWORD), ("high", wintypes.DWORD)]

    class FileInformation(ctypes.Structure):
        _fields_ = [("attributes", wintypes.DWORD), ("creation", FileTime),
                    ("access", FileTime), ("write", FileTime), ("volume", wintypes.DWORD),
                    ("size_high", wintypes.DWORD), ("size_low", wintypes.DWORD),
                    ("links", wintypes.DWORD), ("index_high", wintypes.DWORD),
                    ("index_low", wintypes.DWORD)]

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
    handle = kernel32.CreateFileW(str(path), 0x40000000, 0x00000007, None, 4,
                                  0x00200080, None)
    if handle == ctypes.c_void_p(-1).value:
        raise OSError(ctypes.WinError(ctypes.get_last_error()))
    fd = None
    try:
        info = FileInformation()
        if not kernel32.GetFileInformationByHandle(handle, ctypes.byref(info)):
            raise OSError(ctypes.WinError(ctypes.get_last_error()))
        if info.attributes & 0x00000400:
            raise ControlError("夜跑日志不能是 reparse point")
        if kernel32.GetFileType(handle) != 1:
            raise ControlError("夜跑日志必须是普通磁盘文件")
        fd = ex.msvcrt.open_osfhandle(handle, os.O_WRONLY | os.O_APPEND)
        handle = None
        with os.fdopen(fd, "ab") as stream:
            fd = None
            yield stream
    finally:
        if fd is not None:
            os.close(fd)
        if handle is not None:
            kernel32.CloseHandle(handle)


def _terminate_child(process):
    try:
        process.terminate()
    except OSError:
        pass
    try:
        process.wait(timeout=5)
    except subprocess.TimeoutExpired:
        try:
            process.kill()
        except OSError:
            pass
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired as exc:
            raise ControlError("夜跑子进程启动失败且无法确认回收") from exc


def _global_lock_busy():
    lock_path = ex.safe_path(ex.GLOBAL_LOCK, ex.GLOBAL_LOCK.parent)
    if not lock_path.exists():
        return False
    try:
        with lock_path.open("r+b") as handle:
            handle.seek(0)
            try:
                if ex.msvcrt is not None:
                    ex.msvcrt.locking(handle.fileno(), ex.msvcrt.LK_NBLCK, 1)
                else:
                    ex.fcntl.flock(handle.fileno(), ex.fcntl.LOCK_EX | ex.fcntl.LOCK_NB)
            except OSError:
                return True
            handle.seek(0)
            if ex.msvcrt is not None:
                ex.msvcrt.locking(handle.fileno(), ex.msvcrt.LK_UNLCK, 1)
            else:
                ex.fcntl.flock(handle.fileno(), ex.fcntl.LOCK_UN)
        return False
    except OSError:
        return True


def _queue_status():
    try:
        with urlopen(COMFY_QUEUE, timeout=3) as response:
            payload = json.loads(response.read())
        return {"reachable": True, "running": len(payload.get("queue_running", [])),
                "pending": len(payload.get("queue_pending", []))}
    except (OSError, ValueError, KeyError):
        return {"reachable": False, "running": None, "pending": None}


def _plan_status():
    plans = []
    for ident in PLAN_ORDER:
        plan = _read_json(PLAN_DIR / (ident + ".json"), {})
        ledger_path = RUN_ROOT / ident / "ledger.json"
        rows = _read_json(ledger_path, [])
        if not isinstance(rows, list):
            rows = []
        counts = {"submitting": 0, "accepted": 0, "done": 0}
        done_outputs = 0
        accepted_outputs = 0
        selected = 0
        for row in rows:
            if not isinstance(row, dict):
                continue
            status_value = row.get("status")
            if status_value in counts:
                counts[status_value] += 1
            stages = row.get("output_stages")
            stage_count = len(stages) if isinstance(stages, list) else 0
            if status_value == "done":
                done_outputs += stage_count
            elif status_value == "accepted":
                accepted_outputs += stage_count
            human = row.get("human_review")
            if isinstance(human, dict) and human.get("selection") == "selected":
                selected += 1
        plans.append({
            "id": ident,
            "planned_outputs": plan.get("output_count", 0),
            "ledger_rows": len(rows),
            "done_outputs": done_outputs,
            "accepted_outputs": accepted_outputs,
            "submitting_rows": counts["submitting"],
            "selected": selected,
            "ledger": str(ledger_path),
        })
    return plans


def _log_tail(limit=6000):
    try:
        path = ex.safe_path(LOG_FILE, RUN_ROOT)
        if not path.exists():
            return ""
        return ex.read_regular_file(path)[-limit:].decode("utf-8", errors="replace")[-limit:]
    except (OSError, ex.ExperimentError):
        return ""


def status():
    if RUN_ROOT.exists() or ex._is_link(RUN_ROOT):
        ex.reject_symlink_components(RUN_ROOT)
    controller = _read_json(CONTROL_FILE, {"status": "idle"})
    if not isinstance(controller, dict):
        controller = {"status": "invalid"}
    active = _active(controller)
    effective = controller.get("status", "idle")
    if not active and effective in ("starting", "running", "stopping"):
        effective = "exited"
    run = _read_json(RUN_ROOT / "night_state.json")
    plans = _plan_status()
    planned = sum(row["planned_outputs"] for row in plans)
    done = sum(row["done_outputs"] for row in plans)
    lock_busy = _global_lock_busy()
    if active and effective == "starting" and (lock_busy or (isinstance(run, dict) and run.get("status") == "running")):
        effective = "running"
    return {
        "ok": True,
        "control_token": CONTROL_TOKEN,
        "generated_at": ex.datetime.now().astimezone().isoformat(timespec="seconds"),
        "run_root": str(RUN_ROOT),
        "controller": {
            "status": effective,
            "active": active,
            "pid": controller.get("pid"),
            "started_at": controller.get("started_at"),
            "stop_requested": STOP_FILE.exists(),
            "global_lock_busy": lock_busy,
        },
        "run": run,
        "plans": plans,
        "totals": {
            "planned_outputs": planned,
            "done_outputs": done,
            "progress_percent": round(done * 100 / planned, 2) if planned else 0,
            "selected": sum(row["selected"] for row in plans),
        },
        "queue": _queue_status(),
        "log_tail": _log_tail(),
        "note": "进度来自 ledger 状态，不在此接口重校图片哈希；自动结果不等于人工入选。",
    }


def start(confirm=False):
    if confirm is not True:
        raise ControlError("启动夜跑需要显式确认")
    _prepare_root()
    if not RUNNER.is_file():
        raise ControlError("夜跑入口不存在：" + str(RUNNER))
    ex.reject_symlink_components(RUNNER)
    with ex._file_lock(RUN_ROOT, ".controller.lock"):
        controller = _read_json(CONTROL_FILE, {})
        if _active(controller):
            raise ControlError("已有单进程夜跑正在运行，不要从第二个窗口重复启动")
        if _global_lock_busy():
            raise ControlError("全局夜跑锁被占用，可能已有直接 CLI 在运行")
        STOP_FILE.unlink(missing_ok=True)
        env = os.environ.copy()
        env["ZMF_V2_STOP_FILE"] = str(STOP_FILE)
        flags = 0
        if os.name == "nt":
            flags = subprocess.CREATE_NO_WINDOW | subprocess.CREATE_NEW_PROCESS_GROUP
        with _open_log_append() as log:
            process = subprocess.Popen(
                [sys.executable, "-X", "utf8", "-I", str(RUNNER), "--run", "--confirm-live-write",
                 "--output", str(RUN_ROOT), "--max-outputs", "406", "--hours", "12"],
                cwd=REPO_ROOT, env=env, stdin=subprocess.DEVNULL, stdout=log, stderr=subprocess.STDOUT,
                creationflags=flags, start_new_session=os.name != "nt",
            )
        try:
            identity = _process_identity(process.pid)
            if identity is None:
                raise ControlError("无法确认夜跑进程身份，已撤回本次启动；没有留下活动控制器")
            controller = {
                "schema_version": "1.0",
                "status": "starting",
                "pid": process.pid,
                "process_identity": identity,
                "started_at": ex.datetime.now().astimezone().isoformat(timespec="seconds"),
                "runner": str(RUNNER),
                "run_root": str(RUN_ROOT),
            }
            ex.atomic_json(CONTROL_FILE, controller)
        except BaseException:
            _terminate_child(process)
            raise
    return status()


def stop(confirm=False):
    if confirm is not True:
        raise ControlError("停止夜跑需要显式确认")
    _prepare_root()
    with ex._file_lock(RUN_ROOT, ".controller.lock"):
        controller = _read_json(CONTROL_FILE, {})
        if not _active(controller):
            raise ControlError("没有正在运行的单进程夜跑")
        with ex.submission_lock():
            ex.atomic_json(STOP_FILE, {
                "requested_at": ex.datetime.now().astimezone().isoformat(timespec="seconds"),
                "pid": controller.get("pid"),
            })
            controller["status"] = "stopping"
            ex.atomic_json(CONTROL_FILE, controller)
    return status()
