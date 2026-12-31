#!/usr/bin/env python3
"""Build self-contained Dockyard installation ZIPs and SHA256SUMS."""
import argparse
import hashlib
import json
import os
import pathlib
import subprocess
import tempfile
import zipfile

root = pathlib.Path(__file__).resolve().parents[1]

parser = argparse.ArgumentParser()
parser.add_argument("--os", choices=["linux", "windows", "darwin"])
parser.add_argument("--arch", choices=["amd64", "arm64"])
args = parser.parse_args()

if bool(args.os) != bool(args.arch):
    parser.error("--os and --arch must be provided together")
if args.os:
    targets = [(args.os, args.arch)]
else:
    targets = [
        (goos, goarch)
        for goos in ("linux", "windows", "darwin")
        for goarch in ("amd64", "arm64")
    ]

manifest = json.loads((root / "plugin.json").read_text(encoding="utf-8"))
plugin_id = manifest["id"]
version = manifest["version"]
command = manifest["runtime"]["command"]
binary_base = command[:-4] if command.endswith(".exe") else command
dest = root / "dist"
dest.mkdir(exist_ok=True)
for old in dest.glob(f"{plugin_id}-*.zip"):
    old.unlink()

for goos, goarch in targets:
    binary = binary_base + (".exe" if goos == "windows" else "")
    archive = dest / f"{plugin_id}-{version}-{goos}-{goarch}.zip"
    with tempfile.TemporaryDirectory() as tmp:
        target = pathlib.Path(tmp) / binary
        env = dict(os.environ, GOOS=goos, GOARCH=goarch, CGO_ENABLED="0")
        subprocess.run(
            [
                "go",
                "build",
                "-buildvcs=false",
                "-trimpath",
                "-ldflags=-s -w",
                "-o",
                str(target),
                ".",
            ],
            cwd=root,
            env=env,
            check=True,
        )
        package_manifest = json.loads(json.dumps(manifest))
        package_manifest["runtime"]["command"] = binary
        with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as z:
            z.write(target, binary)
            z.writestr(
                "plugin.json",
                json.dumps(package_manifest, ensure_ascii=False, indent=2) + "\n",
            )
            z.writestr(
                "dockyard-package.json",
                json.dumps({"os": goos, "arch": goarch}, separators=(",", ":")) + "\n",
            )
    print(archive)

checksums = []
for archive in sorted(dest.glob(f"{plugin_id}-*.zip")):
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    checksums.append(f"{digest}  {archive.name}\n")
(dest / "SHA256SUMS").write_text("".join(checksums), encoding="utf-8")
print(dest / "SHA256SUMS")
