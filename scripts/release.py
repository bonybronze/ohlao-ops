#!/usr/bin/env python3
"""Single-entrypoint local audit, verification, and release planning helper for OHLao Ops.

Safety:
- Read-only with respect to production hosts, Git remotes, and production databases.
- Designed so local builds/tests and leak audits run cleanly in CI or on any contributor machine.
"""

from __future__ import annotations

import argparse
import json
import os
import pathlib
import re
import shutil
import subprocess
from datetime import datetime, timezone

ROOT = pathlib.Path(__file__).resolve().parent.parent

PRIVATE_KEY_RE = re.compile(r"-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----")
PERSONAL_EMAIL_RE = re.compile(r"\b[A-Za-z0-9._%+-]+@(?:qq|163|126|foxmail|sina|yeah)\.(?:com|net)\b", re.IGNORECASE)
LOCAL_WORKSPACE_PATH_RE = re.compile(r"[A-Za-z]:\\(?:wiki|Users)\\", re.IGNORECASE)
FORBIDDEN_TRACKED_FILES = {".env", ".env.production", "config.yaml", "data/config.yaml"}

AUDIT_RULES: list[tuple[str, re.Pattern[str]]] = [
    ("tailscale_cgnat_ip", re.compile(r"\b100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.\d{1,3}\.\d{1,3}\b")),
    ("bridge_host_ip", re.compile(r"\b172\.18\.0\.1\b")),
    ("local_user_or_ssh_path", re.compile(
        r"(?:"
        + r"C:/Users/|C:\\\\Users\\\\|/Users/|/home/|"
        + r"\.ssh/[A-Za-z0-9_.-]+|"
        + r"[A-Za-z0-9_.-]+\.(?:pem|key)\b"
        + r")"
    )),
]

# Allowed test fixture / benign matches where pattern words are strictly standard code syntax
ALLOWED_EXT_PATH_EXCEPTIONS = re.compile(r"(?:\.key\b|self\.key|item\.key|window\.key|group\.key|api\.key|ssh_key)", re.IGNORECASE)
# RFC 6598 documentation/test placeholder subnet allowed inside test files only
TEST_CGNAT_PLACEHOLDER_RE = re.compile(r"^100\.64\.0\.\d{1,3}$")


def run(cmd: list[str], cwd: pathlib.Path, env: dict[str, str] | None = None) -> tuple[int, str]:
    merged_env = os.environ.copy()
    if env:
        merged_env.update(env)
    proc = subprocess.run(
        cmd,
        cwd=str(cwd),
        env=merged_env,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        encoding="utf-8",
        errors="replace",
    )
    return proc.returncode, proc.stdout.strip()


def read_app_version() -> str:
    version_file = ROOT / "backend" / "global" / "version.go"
    m = re.search(r'VERSION\s*=\s*"([^"]+)"', version_file.read_text(encoding="utf-8"))
    if not m:
        raise RuntimeError("Cannot find VERSION in backend/global/version.go")
    return m.group(1)


def scan_tracked_audit() -> list[dict[str, object]]:
    rc, out = run(["git", "ls-files"], ROOT)
    if rc != 0:
        return [{"file": "<git>", "rule": "git_ls_files_error", "detail": out}]
    extra_rules: list[tuple[str, re.Pattern[str]]] = []
    extra_raw = os.environ.get("OPS_AUDIT_EXTRA_PATTERNS", "").strip()
    if extra_raw:
        for idx, pat in enumerate(p.strip() for p in extra_raw.split(",") if p.strip()):
            extra_rules.append((f"custom_denylist_{idx + 1}", re.compile(pat, re.IGNORECASE)))
    active_rules = AUDIT_RULES + extra_rules

    findings: list[dict[str, object]] = []
    for rel in out.splitlines():
        rel_norm = rel.strip().replace("\\", "/")
        if not rel_norm:
            continue
        if rel_norm in FORBIDDEN_TRACKED_FILES or rel_norm.endswith(".pem") or rel_norm.endswith(".key"):
            findings.append({"file": rel_norm, "rule": "forbidden_sensitive_file", "line": 0})
            continue
        p = ROOT / rel_norm
        if not p.is_file() or p.stat().st_size > 2 * 1024 * 1024:
            continue
        if rel_norm == "scripts/release.py":
            continue
        is_test_file = rel_norm.endswith("_test.go") or rel_norm.endswith(".test.ts") or rel_norm.endswith(".test.tsx")
        try:
            text = p.read_text(encoding="utf-8")
        except UnicodeDecodeError:
            continue
        for lineno, line in enumerate(text.splitlines(), 1):
            if PRIVATE_KEY_RE.search(line):
                findings.append({"file": rel_norm, "rule": "private_key_block", "line": lineno})
            if m := PERSONAL_EMAIL_RE.search(line):
                findings.append({"file": rel_norm, "rule": "personal_email_address", "line": lineno, "match": m.group(0)})
            if m := LOCAL_WORKSPACE_PATH_RE.search(line):
                findings.append({"file": rel_norm, "rule": "local_workspace_path", "line": lineno, "match": m.group(0)})
            if is_test_file:
                for m in AUDIT_RULES[0][1].finditer(line):
                    matched = m.group(0)
                    if not TEST_CGNAT_PLACEHOLDER_RE.match(matched):
                        findings.append({"file": rel_norm, "rule": "tailscale_cgnat_ip", "line": lineno, "match": matched})
                continue
            if (
                rel_norm == "README.md"
                or rel_norm.startswith("docs/")
                or rel_norm.startswith("deploy/")
                or rel_norm.startswith("docker-compose")
            ) and "VITE_BASE_PATH" in line:
                findings.append({"file": rel_norm, "rule": "deprecated_vite_base_path_doc", "line": lineno, "match": "VITE_BASE_PATH"})
            for rule_name, pattern in active_rules:
                for m in pattern.finditer(line):
                    matched = m.group(0)
                    if rule_name == "local_user_or_ssh_path" and matched.endswith(".key") and ALLOWED_EXT_PATH_EXCEPTIONS.search(line):
                        continue
                    findings.append({"file": rel_norm, "rule": rule_name, "line": lineno, "match": matched})
    readme_path = ROOT / "README.md"
    expected_version = read_app_version()
    if readme_path.is_file():
        readme_text = readme_path.read_text(encoding="utf-8")
        badge_match = re.search(r"Release-v(\d+\.\d+\.\d+)-", readme_text)
        if not badge_match:
            findings.append({"file": "README.md", "rule": "readme_version_mismatch", "line": 0, "match": f"missing badge for v{expected_version}"})
        elif badge_match.group(1) != expected_version:
            findings.append({"file": "README.md", "rule": "readme_version_mismatch", "line": 0, "match": f"badge v{badge_match.group(1)} != v{expected_version}"})
    frontend_pkg = ROOT / "frontend" / "package.json"
    if frontend_pkg.is_file():
        try:
            pkg_ver = str(json.loads(frontend_pkg.read_text(encoding="utf-8")).get("version") or "").strip()
        except Exception as exc:
            findings.append({"file": "frontend/package.json", "rule": "frontend_version_parse_error", "line": 0, "match": str(exc)})
        else:
            if pkg_ver != expected_version:
                findings.append({"file": "frontend/package.json", "rule": "frontend_version_mismatch", "line": 0, "match": f"package.json {pkg_ver} != version.go {expected_version}"})
    return findings


def cmd_audit(_args: argparse.Namespace) -> int:
    findings = scan_tracked_audit()
    report = {
        "checked_at": datetime.now(timezone.utc).isoformat(),
        "ok": len(findings) == 0,
        "count": len(findings),
        "findings": findings,
    }
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if len(findings) == 0 else 1


def cmd_verify(args: argparse.Namespace) -> int:
    rc_head, head = run(["git", "rev-parse", "HEAD"], ROOT)
    rc_branch, branch = run(["git", "rev-parse", "--abbrev-ref", "HEAD"], ROOT)
    _, status_out = run(["git", "status", "--porcelain"], ROOT)
    dirty = bool(status_out.strip())
    version = read_app_version()

    report: dict[str, object] = {
        "checked_at": datetime.now(timezone.utc).isoformat(),
        "version": version,
        "branch": branch if rc_branch == 0 else "",
        "head": head if rc_head == 0 else "",
        "dirty": dirty,
        "steps": [],
    }

    if dirty and not args.allow_dirty:
        report["ok"] = False
        report["error"] = "working tree is dirty; commit changes or pass --allow-dirty"
        print(json.dumps(report, ensure_ascii=False, indent=2))
        return 1

    audit_findings = scan_tracked_audit()
    report["steps"].append({"name": "audit", "ok": len(audit_findings) == 0, "findings": audit_findings})
    if audit_findings:
        report["ok"] = False
        print(json.dumps(report, ensure_ascii=False, indent=2))
        return 1

    go_bin = shutil.which("go") or "go"
    node_bin = shutil.which("node") or "node"
    pnpm_bin = shutil.which("pnpm.cmd") or shutil.which("pnpm") or "pnpm"

    checks: list[tuple[str, list[str], pathlib.Path, dict[str, str] | None]] = [
        ("css_layers", [node_bin, "scripts/check-css-layers.mjs"], ROOT, None),
        ("frontend_arch", [node_bin, "scripts/check-frontend-arch.mjs"], ROOT, None),
        ("go_vet", [go_bin, "vet", "./..."], ROOT, None),
        ("go_test", [go_bin, "test", "./backend/...", "./cmd/..."], ROOT, None),
        ("frontend_test", [pnpm_bin, "test"], ROOT / "frontend", {"CI": "true"}),
        ("frontend_typecheck", [pnpm_bin, "typecheck"], ROOT / "frontend", {"CI": "true"}),
        ("frontend_build", [pnpm_bin, "build"], ROOT / "frontend", {"CI": "true"}),
    ]
    if args.skip_frontend:
        checks = [c for c in checks if not c[0].startswith("frontend_") and c[0] != "css_layers"]

    all_ok = True
    for name, cmd, cwd, env in checks:
        rc, out = run(cmd, cwd, env=env)
        tail = "\n".join(out.splitlines()[-25:])
        report["steps"].append({"name": name, "ok": rc == 0, "exit_code": rc, "output_tail": tail})
        if rc != 0:
            all_ok = False
            break

    report["ok"] = all_ok
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if all_ok else 1


def cmd_plan(args: argparse.Namespace) -> int:
    tag = args.tag.strip()
    if not re.match(r"^v[0-9]+\.[0-9]+\.[0-9]+$", tag):
        raise SystemExit(f"Invalid release tag {tag!r}; expected vX.Y.Z")
    version = read_app_version()
    expected_version = tag.lstrip("v")
    _, head = run(["git", "rev-parse", "HEAD"], ROOT)
    _, branch = run(["git", "rev-parse", "--abbrev-ref", "HEAD"], ROOT)

    image = f"ohlao-ops:{tag}"
    app_dir = args.app_dir.rstrip("/")
    plan = {
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "tag": tag,
        "app_version_file": version,
        "version_matches_tag": version == expected_version,
        "branch": branch,
        "source_sha": head,
        "target_host": args.host,
        "commands": [
            f"git fetch origin --tags && git checkout {head}",
            (
                f"docker build "
                f"--label org.opencontainers.image.revision={head} -t {image} ."
            ),
            (
                f"sudo env OPS_APP_DIR='{app_dir}' OPS_RELEASE_SHA='{head}' "
                f"bash '{app_dir}/source/deploy/ops-release-deploy.sh' '{tag}' '{image}'"
            ),
        ],
    }
    print(json.dumps(plan, ensure_ascii=False, indent=2))
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="OHLao Ops local release, audit & verify helper")
    sub = parser.add_subparsers(dest="command", required=True)

    p_audit = sub.add_parser("audit", help="Scan tracked files for private IPs, domains, keys, and local paths")
    p_audit.set_defaults(func=cmd_audit)

    p_verify = sub.add_parser("verify", help="Run audit, Go vet/tests, and frontend Vitest/typecheck/build locally")
    p_verify.add_argument("--allow-dirty", action="store_true", help="Allow running with uncommitted local edits")
    p_verify.add_argument("--skip-frontend", action="store_true", help="Skip frontend checks")
    p_verify.set_defaults(func=cmd_verify)

    p_plan = sub.add_parser("plan", help="Print immutable SHA build & deploy plan without executing remotely")
    p_plan.add_argument("--tag", required=True, help="Release tag such as v26.1229.1")
    p_plan.add_argument("--app-dir", default="/opt/ohlao-ops", help="Target host app directory")
    p_plan.add_argument("--host", default="your-ops-host", help="Target host label")
    p_plan.set_defaults(func=cmd_plan)

    args = parser.parse_args()
    return args.func(args)


if __name__ == "__main__":
    raise SystemExit(main())
