#!/usr/bin/env python3
"""Build standalone zero-CGO OHLao Ops desktop bundles, standalone .exe, and portable .cmd launcher.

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
MACOS_ICNS = ROOT / "cmd" / "desktop" / "AppIcon.icns"

ALL_TARGETS = [
    ("windows", "amd64"),
    ("darwin", "arm64"),
    ("darwin", "amd64"),
    ("linux", "amd64"),
]

PORTABLE_CMD_CONTENT = "\r\n".join([
    "@echo off",
    "setlocal EnableExtensions",
    "chcp 65001 >nul 2>&1",
    "cd /d \"%~dp0\"",
    "",
    "if exist \"%~dp0ohlao-ops-desktop.exe\" (",
    "  start \"\" \"%~dp0ohlao-ops-desktop.exe\" -portable %*",
    "  exit /b 0",
    ")",
    "",
    "for %%F in (\"%~dp0ohlao-ops-desktop-*.exe\") do (",
    "  start \"\" \"%%~fF\" -portable %*",
    "  exit /b 0",
    ")",
    "",
    "echo [ERROR] ohlao-ops-desktop executable not found in \"%~dp0\".",
    "pause",
    "exit /b 1",
    "",
])

MACOS_PORTABLE_COMMAND_CONTENT = "\n".join([
    "#!/usr/bin/env bash",
    "set -euo pipefail",
    "cd \"$(dirname \"$0\")\"",
    "if [ -d \"OHLao Ops.app\" ]; then",
    "  xattr -cr \"OHLao Ops.app\" 2>/dev/null || true",
    "  exec \"./OHLao Ops.app/Contents/MacOS/ohlao-ops-desktop\" -portable \"$@\"",
    "fi",
    "echo \"[ERROR] OHLao Ops.app not found in $(pwd)\"",
    "exit 1",
    "",
])

MACOS_PLIST_TEMPLATE = """<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh_CN</string>
  <key>CFBundleDisplayName</key>
  <string>OHLao Ops</string>
  <key>CFBundleExecutable</key>
  <string>ohlao-ops-desktop</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>com.ohlao.ops.desktop</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>OHLao Ops</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>{short_version}</string>
  <key>CFBundleVersion</key>
  <string>{short_version}</string>
  <key>LSMinimumSystemVersion</key>
  <string>11.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
"""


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


def write_portable_cmd(dest: pathlib.Path) -> pathlib.Path:
    dest.write_bytes(PORTABLE_CMD_CONTENT.encode("ascii"))
    return dest


def build_target(go_bin: str, goos: str, goarch: str, version: str) -> list[pathlib.Path]:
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
        "- Windows: 双击 ohlao-ops-desktop.exe 启动；运行 ohlao-ops-desktop-portable.cmd 启用同级 data/ 便携模式。\n"
        "- macOS: 双击 OHLao Ops.app 启动；首次运行若提示开发者未验证，或需便携模式，双击 ohlao-ops-desktop-portable.command。\n"
        "- Linux: 运行 ./ohlao-ops-desktop（支持 -portable 参数）。\n"
    )
    (stage_dir / "README.txt").write_text(readme_hint, encoding="utf-8")

    clean_version = version if version.startswith("v") else f"v{version}"
    short_version = clean_version.lstrip("v")
    base_name = f"ohlao-ops-desktop-{clean_version}-{goos}-{goarch}"
    outputs: list[pathlib.Path] = []
    if goos == "windows":
        staged_cmd = write_portable_cmd(stage_dir / "ohlao-ops-desktop-portable.cmd")
        standalone_exe = OUT_DIR / f"{base_name}.exe"
        shutil.copy2(binary_path, standalone_exe)
        outputs.append(standalone_exe)

        top_cmd = write_portable_cmd(OUT_DIR / "ohlao-ops-desktop-portable.cmd")
        outputs.append(top_cmd)

        archive_path = OUT_DIR / f"{base_name}.zip"
        with zipfile.ZipFile(archive_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            for file in stage_dir.iterdir():
                zf.write(file, arcname=file.name)
        _ = staged_cmd
        outputs.append(archive_path)
    elif goos == "darwin":
        bundle_dir = stage_dir / "OHLao Ops.app"
        contents_dir = bundle_dir / "Contents"
        macos_dir = contents_dir / "MacOS"
        res_dir = contents_dir / "Resources"
        macos_dir.mkdir(parents=True, exist_ok=True)
        res_dir.mkdir(parents=True, exist_ok=True)

        bundle_bin = macos_dir / "ohlao-ops-desktop"
        shutil.move(str(binary_path), str(bundle_bin))
        (contents_dir / "Info.plist").write_text(
            MACOS_PLIST_TEMPLATE.format(short_version=short_version),
            encoding="utf-8",
        )
        if MACOS_ICNS.is_file():
            shutil.copy2(MACOS_ICNS, res_dir / "AppIcon.icns")
        portable_cmd_mac = stage_dir / "ohlao-ops-desktop-portable.command"
        portable_cmd_mac.write_bytes(MACOS_PORTABLE_COMMAND_CONTENT.encode("utf-8"))

        archive_path = OUT_DIR / f"ohlao-ops-desktop-{clean_version}-macos-{goarch}.zip"
        with zipfile.ZipFile(archive_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            for item in sorted(stage_dir.rglob("*")):
                rel = item.relative_to(stage_dir).as_posix()
                if item.is_dir():
                    zi = zipfile.ZipInfo(rel.rstrip("/") + "/")
                    zi.create_system = 3
                    zi.external_attr = (0o040755 << 16) | 0x10
                    zf.writestr(zi, b"")
                else:
                    zi = zipfile.ZipInfo(rel)
                    zi.create_system = 3
                    is_exec = item.name in ("ohlao-ops-desktop", "ohlao-ops-desktop-portable.command")
                    mode = 0o100755 if is_exec else 0o100644
                    zi.external_attr = mode << 16
                    zf.writestr(zi, item.read_bytes(), compress_type=zipfile.ZIP_DEFLATED)
        outputs.append(archive_path)
    else:
        archive_path = OUT_DIR / f"{base_name}.tar.gz"
        with tarfile.open(archive_path, "w:gz") as tf:
            for file in stage_dir.iterdir():
                tf.add(file, arcname=file.name)
        outputs.append(archive_path)

    shutil.rmtree(stage_dir)
    return outputs


def write_checksums(artifacts: list[pathlib.Path]) -> pathlib.Path:
    seen: set[str] = set()
    unique_artifacts: list[pathlib.Path] = []
    for art in artifacts:
        if art.name not in seen and art.is_file():
            seen.add(art.name)
            unique_artifacts.append(art)

    lines: list[str] = []
    for artifact in sorted(unique_artifacts, key=lambda p: p.name):
        h = hashlib.sha256()
        with artifact.open("rb") as f:
            for chunk in iter(lambda: f.read(65536), b""):
                h.update(chunk)
        lines.append(f"{h.hexdigest()}  {artifact.name}")
    out_file = OUT_DIR / "SHA256SUMS-desktop.txt"
    out_file.write_text("\n".join(lines) + "\n", encoding="utf-8")
    return out_file


def main() -> int:
    parser = argparse.ArgumentParser(description="Build standalone OHLao Ops desktop packages")
    parser.add_argument("--version", default="v1.2.9", help="Release version tag")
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
    artifacts: list[pathlib.Path] = []
    try:
        sync_web_dist()
        for goos, goarch in targets:
            artifacts.extend(build_target(go_bin, goos, goarch, args.version))
    finally:
        restore_web_dist()

    checksum_file = write_checksums(artifacts)
    print("Built desktop artifacts:")
    for artifact in artifacts:
        print(f"  - {artifact.relative_to(ROOT)}")
    print(f"  - {checksum_file.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
