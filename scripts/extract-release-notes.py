#!/usr/bin/env python3
"""Extract structured GitHub Release notes from CHANGELOG.md (with git log fallback).

Usage:
  python3 scripts/extract-release-notes.py --tag v27.101.3 --repo ohlao/ohlao-ops --output release-notes.md
"""

from __future__ import annotations

import argparse
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
CIRCLED_NUM_RE = re.compile(r"[①②③④⑤⑥⑦⑧⑨⑩]\s*")


def run_git(args: list[str]) -> str:
    proc = subprocess.run(
        ["git", *args],
        cwd=str(ROOT),
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        text=True,
        encoding="utf-8",
        errors="replace",
    )
    return proc.stdout.strip() if proc.returncode == 0 else ""


def find_previous_tag(tag: str) -> str:
    raw = run_git(["tag", "--list", "v*", "--sort=-v:refname"])
    tags = [t.strip() for t in raw.splitlines() if t.strip()]
    is_pre = "-" in tag
    filtered = [t for t in tags if is_pre or "-" not in t]
    if tag in filtered:
        idx = filtered.index(tag)
        if idx + 1 < len(filtered):
            return filtered[idx + 1]
    for candidate in filtered:
        if candidate != tag:
            return candidate
    return ""


def parse_changelog_entry(tag: str) -> tuple[str, list[str]]:
    base_tag = tag.split("-", 1)[0]
    candidates = [ROOT / "CHANGELOG.md", ROOT / "README.md"]
    pattern = re.compile(
        rf"^-\s+\*\*{re.escape(base_tag)}\*\*\s*(.+)$",
        re.MULTILINE,
    )
    raw_line = ""
    for path in candidates:
        if not path.is_file():
            continue
        text = path.read_text(encoding="utf-8")
        m = pattern.search(text)
        if m:
            raw_line = m.group(1).strip()
            break
    if not raw_line:
        return "", []

    # Format: **Headline**：body  (or plain text)
    headline = ""
    detail = raw_line
    head_match = re.match(r"^\*\*(.+?)\*\*[：:]\s*(.+)$", raw_line)
    if head_match:
        headline = head_match.group(1).strip()
        detail = head_match.group(2).strip()

    if CIRCLED_NUM_RE.search(detail):
        parts = [p.strip().rstrip("；;").strip() for p in CIRCLED_NUM_RE.split(detail) if p.strip()]
        bullets = [p if p.endswith(("。", ".", "!", "！")) else p + "。" for p in parts]
        return headline, bullets

    return headline, [detail] if detail else []


def fallback_git_commits(prev_tag: str, tag: str) -> list[str]:
    ref_end = tag if run_git(["rev-parse", "--verify", f"refs/tags/{tag}"]) else "HEAD"
    rev_range = f"{prev_tag}..{ref_end}" if prev_tag else f"{ref_end}~10..{ref_end}"
    out = run_git(["log", "--no-merges", "--pretty=format:%s", rev_range])
    lines = [line.strip() for line in out.splitlines() if line.strip()]
    return lines[:20]


def build_release_notes(tag: str, repo: str, kind: str) -> str:
    prev_tag = find_previous_tag(tag)
    headline, items = parse_changelog_entry(tag)

    sections: list[str] = ["## 更新说明"]
    if headline:
        sections.append(f"**{headline}**")
    if items:
        if len(items) > 1:
            sections.append("\n".join(f"{idx}. {item}" for idx, item in enumerate(items, 1)))
        else:
            sections.append(items[0])
    else:
        commits = fallback_git_commits(prev_tag, tag)
        if commits:
            sections.append("\n".join(f"- {c}" for c in commits))
        else:
            sections.append(f"发布 `{tag}`。")

    image_tag = tag
    channel_note = (
        "（预发布版本，不覆盖 `:stable` / `:latest`）"
        if kind == "prerelease" or "-" in tag
        else "（稳定版，同步推进 `:stable` 与 `:latest`）"
    )
    sections.append(
        "\n".join(
            [
                f"## Docker 镜像{channel_note}",
                "",
                "```sh",
                f"docker pull ghcr.io/{repo}:{image_tag}",
                "```",
            ]
        )
    )

    links = [f"- 完整历史变更：[CHANGELOG.md](https://github.com/{repo}/blob/main/CHANGELOG.md)"]
    if prev_tag:
        links.append(f"- 完整代码对比：[`{prev_tag}...{tag}`](https://github.com/{repo}/compare/{prev_tag}...{tag})")
    sections.append("\n".join(links))
    return "\n\n".join(sections).strip() + "\n"


def main() -> int:
    parser = argparse.ArgumentParser(description="Generate structured GitHub Release notes from CHANGELOG.md")
    parser.add_argument("--tag", required=True, help="Release tag, e.g. v27.101.3")
    parser.add_argument("--repo", default="ohlao/ohlao-ops", help="GitHub owner/repo")
    parser.add_argument("--kind", default="stable", choices=["stable", "prerelease"], help="Release channel")
    parser.add_argument("--output", default="", help="Write markdown to file instead of stdout")
    args = parser.parse_args()

    notes = build_release_notes(args.tag.strip(), args.repo.strip(), args.kind)
    if args.output:
        out_path = pathlib.Path(args.output)
        out_path.write_text(notes, encoding="utf-8", newline="\n")
    else:
        sys.stdout.write(notes)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
