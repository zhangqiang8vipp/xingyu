#!/usr/bin/env python3
"""
XINGYU worktree helpers (xingyu_worktree.py):
1) Parse optional <repo>/xingyu.json (preferred standard format) or <repo>/xingyu.yaml fallback
   (shared_dirs / shared_files / copy_files) with zero external deps.
2) Share dependency directories (Windows junction / POSIX symlink) and config files into new worktrees.
3) Safely clean up finished worktrees + branches (unlink shared links FIRST so real repo targets are never deleted,
   refuse dirty worktrees or unmerged branches unless force=True).
"""

from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from typing import Any


SUPPORTED_LIST_KEYS = ("shared_dirs", "shared_files", "copy_files")


def _strip_yaml_quotes(val: str) -> str:
    s = val.strip()
    if len(s) >= 2 and s[0] == s[-1] and s[0] in ("'", '"'):
        return s[1:-1].strip()
    return s


def _validate_rel_path(raw: str) -> str | None:
    s = _strip_yaml_quotes(raw).replace("\\", "/").strip()
    if not s:
        return None
    if s.startswith("/") or s.startswith("~"):
        return None
    if len(s) >= 2 and s[1] == ":":
        return None
    parts = [p for p in s.split("/") if p != ""]
    if not parts or any(p in (".", "..") for p in parts):
        return None
    return "/".join(parts)


def parse_xingyu_yaml(text: str) -> dict[str, list[str]]:
    """Parse a strict, safe subset of xingyu.yaml supporting list fields only."""
    cfg: dict[str, list[str]] = {k: [] for k in SUPPORTED_LIST_KEYS}
    current_key: str | None = None
    for raw_line in (text or "").splitlines():
        line = raw_line.split("#", 1)[0].rstrip()
        if not line.strip():
            continue
        stripped = line.lstrip()
        if not stripped.startswith("-") and ":" in stripped:
            key, rest = stripped.split(":", 1)
            key = key.strip()
            current_key = key if key in SUPPORTED_LIST_KEYS else None
            rest = rest.strip()
            if current_key and rest.startswith("[") and rest.endswith("]"):
                inner = rest[1:-1].strip()
                if inner:
                    for item in inner.split(","):
                        rel = _validate_rel_path(item)
                        if rel and rel not in cfg[current_key]:
                            cfg[current_key].append(rel)
                current_key = None
            continue
        if current_key and stripped.startswith("-"):
            rel = _validate_rel_path(stripped[1:])
            if rel and rel not in cfg[current_key]:
                cfg[current_key].append(rel)
    return cfg


def parse_xingyu_json(text: str) -> dict[str, list[str]]:
    """Parse xingyu.json supporting only validated relative path lists for known keys."""
    cfg: dict[str, list[str]] = {k: [] for k in SUPPORTED_LIST_KEYS}
    raw = json.loads(text or "{}")
    if not isinstance(raw, dict):
        return cfg
    for key in SUPPORTED_LIST_KEYS:
        val = raw.get(key)
        if not isinstance(val, list):
            continue
        for item in val:
            if not isinstance(item, str):
                continue
            rel = _validate_rel_path(item)
            if rel and rel not in cfg[key]:
                cfg[key].append(rel)
    return cfg


def load_xingyu_config(repo_dir: Path) -> dict[str, list[str]]:
    json_path = repo_dir / "xingyu.json"
    if json_path.is_file():
        return parse_xingyu_json(json_path.read_text(encoding="utf-8"))
    yaml_path = repo_dir / "xingyu.yaml"
    if yaml_path.is_file():
        return parse_xingyu_yaml(yaml_path.read_text(encoding="utf-8"))
    return {k: [] for k in SUPPORTED_LIST_KEYS}


def _resolve_within(root: Path, rel: str) -> Path | None:
    norm = _validate_rel_path(rel)
    if not norm:
        return None
    root_res = root.resolve()
    raw_target = root_res / norm
    # Check lexical containment without following the leaf symlink/junction,
    # otherwise Windows Path.resolve() follows a shared junction back into main repo.
    try:
        raw_target.relative_to(root_res)
    except ValueError:
        return None
    parent_res = raw_target.parent.resolve(strict=False)
    try:
        parent_res.relative_to(root_res)
    except ValueError:
        return None
    return raw_target


def _is_link_or_junction(p: Path) -> bool:
    if p.is_symlink():
        return True
    is_junc = getattr(p, "is_junction", None)
    if callable(is_junc):
        try:
            return bool(is_junc())
        except OSError:
            return False
    return False


def _remove_link_only(p: Path) -> bool:
    """Remove a symlink or Windows NTFS junction WITHOUT touching its target directory."""
    if not (p.exists() or p.is_symlink() or _is_link_or_junction(p)):
        return False
    if os.name == "nt" and (_is_link_or_junction(p) or p.is_dir()):
        # `rmdir` on a Windows junction removes only the reparse point, never target contents.
        res = subprocess.run(["cmd", "/c", "rmdir", str(p)], capture_output=True, text=True)
        return res.returncode == 0
    try:
        p.unlink()
        return True
    except OSError:
        return False


def link_shared_paths(repo_dir: Path, wt_dir: Path, cfg: dict[str, list[str]] | None = None) -> dict[str, list[str]]:
    """Idempotently link shared dirs/files and copy seed files from repo_dir into wt_dir."""
    data = cfg if cfg is not None else load_xingyu_config(repo_dir)
    result: dict[str, list[str]] = {"linked_dirs": [], "linked_files": [], "copied_files": [], "skipped": []}

    for rel in data.get("shared_dirs", []):
        src = _resolve_within(repo_dir, rel)
        dst = _resolve_within(wt_dir, rel)
        if not src or not dst or not src.is_dir():
            result["skipped"].append(rel)
            continue
        if dst.exists() or _is_link_or_junction(dst):
            result["skipped"].append(rel)
            continue
        dst.parent.mkdir(parents=True, exist_ok=True)
        if os.name == "nt":
            proc = subprocess.run(["cmd", "/c", "mklink", "/J", str(dst), str(src)], capture_output=True, text=True)
            if proc.returncode == 0:
                result["linked_dirs"].append(rel)
            else:
                result["skipped"].append(rel)
        else:
            os.symlink(src, dst, target_is_directory=True)
            result["linked_dirs"].append(rel)

    for rel in data.get("shared_files", []):
        src = _resolve_within(repo_dir, rel)
        dst = _resolve_within(wt_dir, rel)
        if not src or not dst or not src.is_file():
            result["skipped"].append(rel)
            continue
        if dst.exists() or dst.is_symlink():
            result["skipped"].append(rel)
            continue
        dst.parent.mkdir(parents=True, exist_ok=True)
        try:
            os.link(src, dst)
            result["linked_files"].append(rel)
        except OSError:
            try:
                os.symlink(src, dst)
                result["linked_files"].append(rel)
            except OSError:
                shutil.copy2(src, dst)
                result["copied_files"].append(rel)

    for rel in data.get("copy_files", []):
        src = _resolve_within(repo_dir, rel)
        dst = _resolve_within(wt_dir, rel)
        if not src or not dst or not src.is_file():
            result["skipped"].append(rel)
            continue
        if dst.exists():
            result["skipped"].append(rel)
            continue
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)
        result["copied_files"].append(rel)

    return result


def cleanup_worktree(
    repo_dir: Path,
    wt_dir: Path,
    branch: str = "",
    force: bool = False,
) -> dict[str, Any]:
    """Safely remove a git worktree and optional branch after unlinking shared junctions/symlinks."""
    repo_dir = repo_dir.resolve()
    wt_dir = wt_dir.resolve()
    if wt_dir == repo_dir:
        return {"ok": False, "reason": "refuse_main_repo", "message": "Refusing to remove main repository"}
    if not wt_dir.exists():
        return {"ok": False, "reason": "not_found", "message": f"Worktree not found: {wt_dir}"}

    # 1) Determine branch name before removal if omitted.
    if not branch:
        br = subprocess.run(["git", "rev-parse", "--abbrev-ref", "HEAD"], cwd=str(wt_dir), capture_output=True, text=True)
        if br.returncode == 0:
            name = br.stdout.strip()
            if name and name != "HEAD":
                branch = name

    # 2) Refuse dirty worktree unless force=True.
    if not force:
        st = subprocess.run(["git", "status", "--porcelain"], cwd=str(wt_dir), capture_output=True, text=True)
        dirty_lines = [ln for ln in st.stdout.splitlines() if ln.strip()] if st.returncode == 0 else []
        if dirty_lines:
            return {
                "ok": False,
                "reason": "dirty_worktree",
                "dirty_count": len(dirty_lines),
                "message": f"Worktree has {len(dirty_lines)} uncommitted change(s); pass force=True to discard.",
            }

    # 3) Refuse branch with unmerged commits relative to repo HEAD unless force=True.
    if branch and not force:
        ahead = subprocess.run(
            ["git", "rev-list", "--count", f"HEAD..{branch}"],
            cwd=str(repo_dir),
            capture_output=True,
            text=True,
        )
        if ahead.returncode == 0 and ahead.stdout.strip().isdigit() and int(ahead.stdout.strip()) > 0:
            cnt = int(ahead.stdout.strip())
            return {
                "ok": False,
                "reason": "unmerged_commits",
                "ahead_count": cnt,
                "branch": branch,
                "message": f"Branch {branch} has {cnt} unmerged commit(s); merge first or pass force=True.",
            }

    # 4) Remove shared junctions/symlinks FIRST so git/rmdir can never traverse into main repo directories.
    cfg = load_xingyu_config(repo_dir)
    unlinked: list[str] = []
    for rel in list(cfg.get("shared_dirs", [])) + list(cfg.get("shared_files", [])):
        cand = _resolve_within(wt_dir, rel)
        if cand and _is_link_or_junction(cand):
            if _remove_link_only(cand):
                unlinked.append(rel)

    # 5) Remove worktree via git.
    rm_cmd = ["git", "worktree", "remove"]
    if force:
        rm_cmd.append("--force")
    rm_cmd.append(str(wt_dir))
    rm = subprocess.run(rm_cmd, cwd=str(repo_dir), capture_output=True, text=True)
    if rm.returncode != 0:
        return {"ok": False, "reason": "git_remove_failed", "message": rm.stderr.strip(), "unlinked": unlinked}

    # 6) Delete branch (safe -d unless force=True).
    branch_deleted = False
    branch_note = ""
    if branch:
        flag = "-D" if force else "-d"
        bd = subprocess.run(["git", "branch", flag, branch], cwd=str(repo_dir), capture_output=True, text=True)
        if bd.returncode == 0:
            branch_deleted = True
        else:
            branch_note = bd.stderr.strip()

    return {
        "ok": True,
        "worktree": str(wt_dir),
        "branch": branch,
        "branch_deleted": branch_deleted,
        "branch_note": branch_note,
        "unlinked": unlinked,
    }


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description="XINGYU worktree sharing & safe cleanup helper")
    sub = p.add_subparsers(dest="cmd", required=True)

    p_link = sub.add_parser("link", help="Link shared_dirs/shared_files/copy_files from xingyu.yaml into a worktree")
    p_link.add_argument("repo_dir", type=Path)
    p_link.add_argument("wt_dir", type=Path)

    p_clean = sub.add_parser("cleanup", help="Safely remove a finished worktree and its branch")
    p_clean.add_argument("repo_dir", type=Path)
    p_clean.add_argument("wt_dir", type=Path)
    p_clean.add_argument("--branch", default="")
    p_clean.add_argument("--force", action="store_true")

    args = p.parse_args(argv)
    if args.cmd == "link":
        res = link_shared_paths(args.repo_dir, args.wt_dir)
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0
    if args.cmd == "cleanup":
        res = cleanup_worktree(args.repo_dir, args.wt_dir, branch=args.branch, force=args.force)
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0 if res.get("ok") else 1
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
