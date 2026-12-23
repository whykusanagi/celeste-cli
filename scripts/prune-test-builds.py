"""Retire local test binaries and ZIPs after a successful smoke build."""

import hashlib
import json
from pathlib import Path
import re
import sys


def regular(path):
    return not path.is_symlink() and path.is_file()


def recorded(path):
    if not regular(path):
        return {}
    return {name: digest for digest, name in
            (line.split(maxsplit=1) for line in path.read_text().splitlines() if line.strip())}


def remove_verified(path, expected):
    if not expected or not regular(path):
        return
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    if digest.hexdigest() != expected:
        print(f"Keeping modified artifact {path}", file=sys.stderr)
        return
    path.unlink()
    print(f"Retired {path.name} from {path.parent.name}", file=sys.stderr)


def prune(out, newest):
    if out.is_symlink() or out.parent.is_symlink():
        raise ValueError("Refusing redirected build directory")
    builds = [
        d for d in out.iterdir()
        if re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", d.name)
        and not d.is_symlink() and d.is_dir()
        and all(regular(d / name) for name in ("SHA256SUMS", "BUILD.txt", "smoke.log"))
        and "Native smoke passed" in (d / "smoke.log").read_text()
    ]
    builds.sort(key=lambda d: (d / "SHA256SUMS").stat().st_mtime_ns, reverse=True)
    if out / newest not in builds:
        raise ValueError("Missing completed build")
    pointer = out / "CURRENT-WINDOWS.json"
    protected = {newest}
    if pointer.is_symlink():
        raise ValueError("Refusing redirected Windows pointer")
    if pointer.exists():
        data = json.loads(pointer.read_text())
        for field in ("folder", "previous_folder"):
            folder = data[field]
            protected.update(d.name for d in builds if folder == f"2.1.0-test.{d.name}-windows-x64")

    archives = recorded(out / "archives.sha256")
    for d in builds[3:]:
        if d.name in protected:
            continue
        checksums = recorded(d / "SHA256SUMS")
        for name in ("celeste", "celeste.exe"):
            remove_verified(d / name, checksums.get(name))
        for platform in ("macos-arm64", "windows-x64"):
            name = f"celeste-2.1.0-test.{d.name}-{platform}.zip"
            remove_verified(out / name, archives.get(name))


if __name__ == "__main__":
    prune(Path(__file__).resolve().parents[1] / "dist" / "smoke-2.1", sys.argv[1])
