# -*- coding: utf-8 -*-
import argparse
from datetime import datetime
import hashlib
import json
from pathlib import Path
import shutil


def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("package", type=Path)
    parser.add_argument("--apply", action="store_true")
    parser.add_argument("--confirm-live-write", action="store_true")
    args = parser.parse_args()
    package = args.package.resolve()
    manifest_path = package / "deployment_manifest.json"
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    if manifest.get("status") != "staged_not_activated":
        raise SystemExit(f"部署包状态不允许激活：{manifest.get('status')}")
    target = Path(manifest["target"])

    for entry in manifest["files"]:
        source = package / entry["name"]
        if sha256(source) != entry["sha256"]:
            raise SystemExit(f"候选文件哈希不匹配：{source}")
        destination = target / entry["name"]
        current = sha256(destination) if destination.exists() else None
        if current != entry["pre_activation_sha256"]:
            raise SystemExit(f"目标已漂移，拒绝覆盖：{destination}")

    plan = {
        "target": str(target),
        "file_count": len(manifest["files"]),
        "files": [entry["name"] for entry in manifest["files"]],
        "restart_8191": False,
        "generate_images": False,
    }
    if not args.apply:
        print(json.dumps({"mode": "dry_run", **plan}, ensure_ascii=False, indent=2))
        return
    if not args.confirm_live_write:
        raise SystemExit("实际覆盖需要同时传入 --apply --confirm-live-write")

    stamp = datetime.now().strftime("%Y%m%d_%H%M%S")
    backup = target / f"_backup_v2_{stamp}"
    backup.mkdir(parents=True, exist_ok=False)
    changed = []
    try:
        for entry in manifest["files"]:
            destination = target / entry["name"]
            if destination.exists():
                shutil.copy2(destination, backup / entry["name"])
        for entry in manifest["files"]:
            destination = target / entry["name"]
            temporary = target / (entry["name"] + ".v2tmp")
            shutil.copy2(package / entry["name"], temporary)
            temporary.replace(destination)
            changed.append(entry["name"])
    except Exception:
        for name in reversed(changed):
            saved = backup / name
            destination = target / name
            if saved.exists():
                shutil.copy2(saved, destination)
            elif destination.exists():
                destination.unlink()
        raise

    record = {
        "activated_at": datetime.now().astimezone().isoformat(timespec="seconds"),
        "backup": str(backup),
        "files": changed,
        "restart_8191": False,
        "generate_images": False,
    }
    (target / "v2_activation_record.json").write_text(
        json.dumps(record, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    print(json.dumps({"mode": "applied", **record}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
