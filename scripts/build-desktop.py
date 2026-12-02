#!/usr/bin/env python3
"""Build standalone zero-CGO OHLao Ops desktop bundles with embedded frontend assets.

Always restores web/dist/ back to a clean .gitkeep placeholder after packaging so
tracked repository state stays spotless.
"""

from __future__ import annotations

import argparse
import hashlib
import os
import pathlib
import shutil
import subprocess
import tarfile
import zipfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
FRONTEND_DIR = ROOT / "frontend"
FRONTEND_DIST = FRONTEND_DIR / "dist"
WEB_DIST = ROOT / "web" / "dist"
OUT_DIR = ROOT / "dist-desktop"

ALL_TARGETS = [
    ("windows", "amd64"),
    ("darwin", "arm64"),
    ("darwin", "amd64"),
    ("linux", "amd64"),
]


def run(cmd: list[str], cwd: pathlib.Path, env: dict[str, str] | None = None) -> None:
    merged = os.environ.copy()
    if env:
        merged.update(env)
    proc = subprocess.run(cmd, cwd=str(cwd), env=merged, check=False)
    if proc.returncode != 0:
        raise RuntimeError(f"command failed ({proc.returncode}): {' '.join(cmd)}")


def sync_web_dist() -> None:
    WEB_DIST.mkdir(parents=True, exist_ok=True)
    for item in WEB_DIST.iterdir():
        if item.name == ".gitkeep":
            continue
        if item.is_dir():
            shutil.rmtree(item)
        else:
            item.unlink()
    for item in FRONTEND_DIST.iterdir():
        dest = WEB_DIST / item.name
        if item.is_dir():
            shutil.copytree(item, dest)
        else:
            shutil.copy2(item, dest)


def restore_web_dist() -> None:
    WEB_DIST.mkdir(parents=True, exist_ok=True)
    for item in WEB_DIST.iterdir():
        if item.name == ".gitkeep":
            continue
        if item.is_dir():
            shutil.rmtree(item)
        else:
            item.unlink()
    gitkeep = WEB_DIST / ".gitkeep"
    if not gitkeep.exists():
        gitkeep.write_text("", encoding="utf-8")


def build_target(go_bin: str, goos: str, goarch: str, version: str) -> pathlib.Path:
    ext = ".exe" if goos == "windows" else ""
    bin_name = f"ohlao-ops-desktop{ext}"
    stage_dir = OUT_DIR / f"_stage_{goos}_{goarch}"
    if stage_dir.exists():
        shutil.rmtree(stage_dir)
    stage_dir.mkdir(parents=True, exist_ok=True)

    ldflags = "-s -w -H=windowsgui" if goos == "windows" else "-s -w"
    binary_path = stage_dir / bin_name
    run(
        [go_bin, "build", "-trimpath", f"-ldflags={ldflags}", "-o", str(binary_path), "./cmd/desktop"],
        ROOT,
        env={"CGO_ENABLED": "0", "GOOS": goos, "GOARCH": goarch},
    )

    readme_hint = (
        f"OHLao Ops Desktop {version} ({goos}/{goarch})\n"
        "- Double-click or run ohlao-ops-desktop to open the local workbench.\n"
        "- Create an empty .portable file beside the executable (or pass -portable) for portable storage.\n"
    )
    (stage_dir / "README.txt").write_text(readme_hint, encoding="utf-8")

    clean_version = version if version.startswith("v") else f"v{version}"
    base_name = f"ohlao-ops-desktop-{clean_version}-{goos}-{goarch}"
    if goos == "windows":
        archive_path = OUT_DIR / f"{base_name}.zip"
        with zipfile.ZipFile(archive_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            for file in stage_dir.iterdir():
                zf.write(file, arcname=file.name)
    else:
        archive_path = OUT_DIR / f"{base_name}.tar.gz"
        with tarfile.open(archive_path, "w:gz") as tf:
            for file in stage_dir.iterdir():
                tf.add(file, arcname=file.name)

    shutil.rmtree(stage_dir)
    return archive_path


def write_checksums(archives: list[pathlib.Path]) -> pathlib.Path:
    lines: list[str] = []
    for archive in sorted(archives, key=lambda p: p.name):
        h = hashlib.sha256()
        with archive.open("rb") as f:
            for chunk in iter(lambda: f.read(65536), b""):
                h.update(chunk)
        lines.append(f"{h.hexdigest()}  {archive.name}")
    out_file = OUT_DIR / "SHA256SUMS-desktop.txt"
    out_file.write_text("\n".join(lines) + "\n", encoding="utf-8")
    return out_file


def main() -> int:
    parser = argparse.ArgumentParser(description="Build standalone OHLao Ops desktop packages")
    parser.add_argument("--version", default="v1.1.7", help="Release version tag")
    parser.add_argument("--target", action="append", default=[], help="Target OS/ARCH (e.g. windows/amd64)")
    parser.add_argument("--all", action="store_true", help="Build all desktop targets")
    parser.add_argument("--skip-frontend", action="store_true", help="Reuse existing frontend/dist")
    args = parser.parse_args()

    targets: list[tuple[str, str]] = []
    if args.all:
        targets = list(ALL_TARGETS)
    elif args.target:
        for t in args.target:
            parts = t.strip().split("/")
            if len(parts) != 2:
                raise ValueError(f"invalid target {t!r}, expected os/arch")
            targets.append((parts[0], parts[1]))
    else:
        targets = [("windows", "amd64")]

    pnpm_bin = shutil.which("pnpm.cmd") or shutil.which("pnpm") or "pnpm"
    go_bin = shutil.which("go") or "go"

    if not args.skip_frontend or not (FRONTEND_DIST / "index.html").is_file():
        run([pnpm_bin, "install", "--frozen-lockfile"], FRONTEND_DIR, env={"CI": "true"})
        run([pnpm_bin, "build"], FRONTEND_DIR, env={"CI": "true"})

    OUT_DIR.mkdir(parents=True, exist_ok=True)
    archives: list[pathlib.Path] = []
    try:
        sync_web_dist()
        for goos, goarch in targets:
            archives.append(build_target(go_bin, goos, goarch, args.version))
    finally:
        restore_web_dist()

    checksum_file = write_checksums(archives)
    print("Built desktop packages:")
    for archive in archives:
        print(f"  - {archive.relative_to(ROOT)}")
    print(f"  - {checksum_file.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
