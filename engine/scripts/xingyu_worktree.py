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
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
from typing import Any, Callable


SUPPORTED_LIST_KEYS = ("shared_dirs", "shared_files", "copy_files")
_ENV_KEY_RE = re.compile(r"^[A-Z_][A-Z0-9_]*$")
DEFAULT_POST_TASK = {
    "auto_push": False,
    "auto_pr": False,
    "wait_ci": False,
    "auto_cleanup": False,
    "base_branch": "main",
    "pr_draft": False,
    "ci_timeout_sec": 600,
}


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


def _parse_ports_map(raw: Any) -> dict[str, int]:
    out: dict[str, int] = {}
    if not isinstance(raw, dict):
        return out
    for k, v in raw.items():
        key = str(k or "").strip().upper()
        if not _ENV_KEY_RE.match(key):
            continue
        if isinstance(v, bool):
            continue
        try:
            port = int(v)
        except (TypeError, ValueError):
            continue
        if 1 <= port <= 64000:
            out[key] = port
    return out


def _parse_env_template(raw: Any) -> dict[str, str]:
    out: dict[str, str] = {}
    if not isinstance(raw, dict):
        return out
    for k, v in raw.items():
        key = str(k or "").strip().upper()
        if not _ENV_KEY_RE.match(key):
            continue
        if isinstance(v, (str, int, float, bool)):
            out[key] = str(v)
    return out


def _parse_post_task(raw: Any) -> dict[str, Any]:
    out = dict(DEFAULT_POST_TASK)
    if not isinstance(raw, dict):
        return out
    for bkey in ("auto_push", "auto_pr", "wait_ci", "auto_cleanup", "pr_draft"):
        if isinstance(raw.get(bkey), bool):
            out[bkey] = raw[bkey]
    base_br = str(raw.get("base_branch") or "").strip()
    if base_br and re.match(r"^[A-Za-z0-9._/\-]+$", base_br) and ".." not in base_br:
        out["base_branch"] = base_br
    if isinstance(raw.get("ci_timeout_sec"), (int, float)) and not isinstance(raw.get("ci_timeout_sec"), bool):
        out["ci_timeout_sec"] = max(30, min(3600, int(raw["ci_timeout_sec"])))
    return out


def parse_xingyu_json_full(text: str) -> dict[str, Any]:
    """Parse full xingyu.json including shared paths, port/env isolation, and post_task hooks."""
    lists = parse_xingyu_json(text)
    raw = json.loads(text or "{}")
    if not isinstance(raw, dict):
        raw = {}
    env_file = _validate_rel_path(str(raw.get("env_file") or ".env.local")) or ".env.local"
    return {
        **lists,
        "env_file": env_file,
        "ports": _parse_ports_map(raw.get("ports")),
        "env_template": _parse_env_template(raw.get("env_template")),
        "post_task": _parse_post_task(raw.get("post_task")),
    }


def load_xingyu_config(repo_dir: Path) -> dict[str, list[str]]:
    json_path = repo_dir / "xingyu.json"
    if json_path.is_file():
        return parse_xingyu_json(json_path.read_text(encoding="utf-8"))
    yaml_path = repo_dir / "xingyu.yaml"
    if yaml_path.is_file():
        return parse_xingyu_yaml(yaml_path.read_text(encoding="utf-8"))
    return {k: [] for k in SUPPORTED_LIST_KEYS}


def load_xingyu_full_config(repo_dir: Path) -> dict[str, Any]:
    json_path = repo_dir / "xingyu.json"
    if json_path.is_file():
        return parse_xingyu_json_full(json_path.read_text(encoding="utf-8"))
    yaml_path = repo_dir / "xingyu.yaml"
    base = parse_xingyu_yaml(yaml_path.read_text(encoding="utf-8")) if yaml_path.is_file() else {k: [] for k in SUPPORTED_LIST_KEYS}
    return {
        **base,
        "env_file": ".env.local",
        "ports": {},
        "env_template": {},
        "post_task": dict(DEFAULT_POST_TASK),
    }


def _port_is_free(port: int) -> bool:
    if not (1 <= port <= 65535):
        return False
    sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    try:
        sock.bind(("127.0.0.1", port))
        return True
    except OSError:
        return False
    finally:
        sock.close()


def allocate_port_slot(
    wt_dir: Path,
    ports: dict[str, int],
    *,
    max_slots: int = 99,
    port_free_fn: Callable[[int], bool] | None = None,
) -> int:
    """Deterministically allocate a per-worktree port offset slot (1..max_slots), probing free ports."""
    slots = max(1, int(max_slots))
    digest = hashlib.sha256(str(wt_dir.resolve()).lower().encode("utf-8")).hexdigest()
    start = (int(digest[:8], 16) % slots) + 1
    if not ports:
        return start
    checker = port_free_fn or _port_is_free
    for offset in range(slots):
        slot = ((start - 1 + offset) % slots) + 1
        if all((base + slot) <= 65535 and checker(base + slot) for base in ports.values()):
            return slot
    return start


def setup_worktree_env(
    repo_dir: Path,
    wt_dir: Path,
    cfg: dict[str, Any] | None = None,
    *,
    branch: str = "",
    force: bool = False,
    port_free_fn: Callable[[int], bool] | None = None,
) -> dict[str, Any]:
    """Generate isolated per-worktree env file with deterministic port offsets and template expansion."""
    data = cfg if cfg is not None else load_xingyu_full_config(repo_dir)
    ports: dict[str, int] = data.get("ports") or {}
    env_tpl: dict[str, str] = data.get("env_template") or {}
    env_rel = _validate_rel_path(str(data.get("env_file") or ".env.local")) or ".env.local"
    if not ports and not env_tpl:
        return {"ok": True, "written": False, "env_file": env_rel, "reason": "no_env_config"}

    dst = _resolve_within(wt_dir, env_rel)
    if dst is None:
        return {"ok": False, "written": False, "env_file": env_rel, "reason": "invalid_env_path"}
    if dst.is_file() and not force:
        existing = dst.read_text(encoding="utf-8", errors="replace")
        if "XINGYU_WORKTREE_SLOT=" in existing:
            return {"ok": True, "written": False, "env_file": env_rel, "reason": "already_exists"}

    slot = allocate_port_slot(wt_dir, ports, port_free_fn=port_free_fn)
    allocated = {k: base + slot for k, base in ports.items()}
    safe_slug = re.sub(r"[^a-z0-9_]+", "_", wt_dir.name.lower()).strip("_")[:32] or "wt"
    repo_slug = re.sub(r"[^a-z0-9-]+", "-", repo_dir.name.lower()).strip("-")[:32] or "repo"
    db_schema = f"wt_{safe_slug}_s{slot}"
    compose_project = f"{repo_slug}-s{slot}"
    ctx_vars: dict[str, Any] = {
        "slot": slot,
        "worktree_name": wt_dir.name,
        "branch": branch or wt_dir.name,
        "repo_name": repo_dir.name,
        "db_schema": db_schema,
        "compose_project": compose_project,
        **allocated,
    }
    lines = [
        "# Generated by xingyu_worktree.py (isolated runtime stack)",
        f"XINGYU_WORKTREE_SLOT={slot}",
        f"XINGYU_WORKTREE_NAME={wt_dir.name}",
        f"XINGYU_DB_SCHEMA={db_schema}",
        f"XINGYU_COMPOSE_PROJECT={compose_project}",
    ]
    if branch:
        lines.append(f"XINGYU_WORKTREE_BRANCH={branch}")
    for key in sorted(allocated):
        lines.append(f"{key}={allocated[key]}")
    for key in sorted(env_tpl):
        raw_val = env_tpl[key]
        try:
            rendered = raw_val.format(**ctx_vars)
        except Exception:
            rendered = raw_val
        lines.append(f"{key}={rendered}")
    dst.parent.mkdir(parents=True, exist_ok=True)
    dst.write_text("\n".join(lines) + "\n", encoding="utf-8")
    return {"ok": True, "written": True, "env_file": env_rel, "slot": slot, "ports": allocated}


def _default_run(cmd: list[str], cwd: Path, timeout: int) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, cwd=str(cwd), capture_output=True, text=True, timeout=timeout)


def run_post_task_hooks(
    repo_dir: Path,
    wt_dir: Path,
    *,
    branch: str = "",
    title: str = "",
    body: str = "",
    cfg: dict[str, Any] | None = None,
    dry_run: bool = False,
    run_fn: Callable[..., subprocess.CompletedProcess[str]] | None = None,
) -> dict[str, Any]:
    """Run configured post_task lifecycle hooks: push -> PR -> wait CI -> safe cleanup."""
    data = cfg if cfg is not None else load_xingyu_full_config(repo_dir)
    pt = _parse_post_task(data.get("post_task"))
    runner = run_fn or _default_run
    steps: list[dict[str, Any]] = []
    wt_resolved = wt_dir.resolve()
    repo_resolved = repo_dir.resolve()

    if not branch:
        br = runner(["git", "rev-parse", "--abbrev-ref", "HEAD"], wt_resolved, 15)
        if br.returncode == 0:
            name = (br.stdout or "").strip()
            if name and name != "HEAD":
                branch = name
    if not branch:
        return {"ok": False, "reason": "branch_required", "steps": steps}

    def exec_step(name: str, cmd: list[str], cwd: Path, timeout: int = 120) -> subprocess.CompletedProcess[str] | None:
        if dry_run:
            steps.append({"step": name, "cmd": cmd, "dry_run": True, "ok": True})
            return None
        res = runner(cmd, cwd, timeout)
        steps.append({
            "step": name,
            "cmd": cmd,
            "ok": res.returncode == 0,
            "code": res.returncode,
            "stdout": (res.stdout or "").strip()[-800:],
            "stderr": (res.stderr or "").strip()[-800:],
        })
        return res

    if pt["auto_push"]:
        r_push = exec_step("push", ["git", "push", "-u", "origin", branch], wt_resolved, 120)
        if r_push is not None and r_push.returncode != 0:
            return {"ok": False, "reason": "push_failed", "branch": branch, "steps": steps}

    pr_url = ""
    if pt["auto_pr"]:
        pr_title = title.strip() or f"chore: {branch}"
        pr_body = body.strip() or f"Automated PR created by XINGYU post-task hook for branch `{branch}`."
        pr_cmd = ["gh", "pr", "create", "--base", pt["base_branch"], "--head", branch, "--title", pr_title, "--body", pr_body]
        if pt["pr_draft"]:
            pr_cmd.append("--draft")
        r_pr = exec_step("pr_create", pr_cmd, wt_resolved, 60)
        if r_pr is not None:
            if r_pr.returncode == 0:
                pr_url = (r_pr.stdout or "").strip()
            elif "already exists" not in (r_pr.stderr or "").lower():
                return {"ok": False, "reason": "pr_failed", "branch": branch, "steps": steps}

    if pt["wait_ci"]:
        r_ci = exec_step("wait_ci", ["gh", "pr", "checks", branch, "--watch", "--interval", "10"], wt_resolved, pt["ci_timeout_sec"])
        if r_ci is not None and r_ci.returncode != 0:
            return {"ok": False, "reason": "ci_failed", "branch": branch, "pr_url": pr_url, "steps": steps}

    cleanup_res: dict[str, Any] | None = None
    if pt["auto_cleanup"]:
        if dry_run:
            steps.append({"step": "cleanup", "dry_run": True, "ok": True, "branch": branch})
        else:
            cleanup_res = cleanup_worktree(repo_resolved, wt_resolved, branch=branch, force=False)
            steps.append({"step": "cleanup", "ok": bool(cleanup_res.get("ok")), "detail": cleanup_res})
            if not cleanup_res.get("ok"):
                return {"ok": False, "reason": "cleanup_failed", "branch": branch, "pr_url": pr_url, "steps": steps}

    return {"ok": True, "branch": branch, "pr_url": pr_url, "steps": steps}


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

    p_link = sub.add_parser("link", help="Link shared_dirs/shared_files/copy_files from xingyu.json/xingyu.yaml into a worktree")
    p_link.add_argument("repo_dir", type=Path)
    p_link.add_argument("wt_dir", type=Path)

    p_env = sub.add_parser("env", help="Generate isolated per-worktree env file with deterministic ports")
    p_env.add_argument("repo_dir", type=Path)
    p_env.add_argument("wt_dir", type=Path)
    p_env.add_argument("--branch", default="")
    p_env.add_argument("--force", action="store_true")

    p_finish = sub.add_parser("finish", help="Run configured post_task hooks (push / PR / CI / cleanup)")
    p_finish.add_argument("repo_dir", type=Path)
    p_finish.add_argument("wt_dir", type=Path)
    p_finish.add_argument("--branch", default="")
    p_finish.add_argument("--title", default="")
    p_finish.add_argument("--body", default="")
    p_finish.add_argument("--dry-run", action="store_true")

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
    if args.cmd == "env":
        res = setup_worktree_env(args.repo_dir, args.wt_dir, branch=args.branch, force=args.force)
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0 if res.get("ok") else 1
    if args.cmd == "finish":
        res = run_post_task_hooks(
            args.repo_dir, args.wt_dir, branch=args.branch, title=args.title, body=args.body, dry_run=args.dry_run
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0 if res.get("ok") else 1
    if args.cmd == "cleanup":
        res = cleanup_worktree(args.repo_dir, args.wt_dir, branch=args.branch, force=args.force)
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0 if res.get("ok") else 1
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
