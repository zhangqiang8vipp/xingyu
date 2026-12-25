#!/usr/bin/env python3
"""
Unified non-focus-stealing adapters for desktop + CLI agents (Phase 2).

Covers:
  - WorkBuddy embedded `codebuddy` CLI (`--bg`, `--mcp-config`, `--channels`,
    `--serve` `/api/v1/health` & `/api/v1/sessions/live` idle/busy check via `writerOccupied`).
  - Antigravity Desktop `ConversationService` (`GetConversation` runState check,
    `CreateConversation` headless session creation; never assumes append-to-existing support).

Zero third-party dependencies (Python stdlib only).
"""

from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import shutil
import sys
from typing import Any
import urllib.error
import urllib.request

DEFAULT_CODEBUDDY_SERVE_URL = "http://127.0.0.1:4096"


def workbuddy_mcp_config_path() -> Path:
    """Return WorkBuddy Desktop MCP config path (~/.workbuddy-ai/mcp.json)."""
    override = os.environ.get("WORKBUDDY_MCP_CONFIG", "").strip()
    if override:
        return Path(os.path.expanduser(override))
    return Path.home() / ".workbuddy-ai" / "mcp.json"


def _version_sort_key(path: Path) -> tuple[int, ...]:
    """Extract numeric version segments from a path (e.g. versions/5.12.5/...) for latest-first sorting."""
    nums: list[int] = []
    for part in path.parts:
        if all(c.isdigit() or c == "." for c in part) and any(c.isdigit() for c in part):
            nums.extend(int(x) for x in part.split(".") if x.isdigit())
    return tuple(nums)


def find_codebuddy_cli() -> str | None:
    """Locate WorkBuddy's embedded `codebuddy` binary/script or a standalone PATH install."""
    explicit = os.environ.get("WORKBUDDY_CODEBUDDY_CLI", "").strip()
    if explicit and Path(os.path.expanduser(explicit)).exists():
        return str(Path(os.path.expanduser(explicit)))
    on_path = shutil.which("codebuddy")
    if on_path:
        return on_path
    roots: list[Path] = []
    local_app = os.environ.get("LOCALAPPDATA", "").strip()
    if local_app:
        roots.append(Path(local_app) / "Programs")
    seen_roots = {str(r).lower() for r in roots}
    if os.name == "nt":
        import string
        for drive in string.ascii_uppercase:
            for sub in (f"{drive}:\\Programs", f"{drive}:\\Program Files"):
                p = Path(sub)
                if str(p).lower() not in seen_roots and p.is_dir():
                    seen_roots.add(str(p).lower())
                    roots.append(p)
    candidates: list[Path] = []
    rel_paths = (
        "resources/app.asar.unpacked/cli/bin/codebuddy.exe",
        "resources/app.asar.unpacked/cli/bin/codebuddy.cmd",
        "resources/app.asar.unpacked/cli/bin/codebuddy",
    )
    for prog_dir in roots:
        if not prog_dir.is_dir():
            continue
        for wb_root in sorted(prog_dir.glob("WorkBuddy*")):
            for rel in rel_paths:
                p = wb_root / rel
                if p.is_file():
                    candidates.append(p)
            versions_dir = wb_root / "versions"
            if versions_dir.is_dir():
                for ver in versions_dir.iterdir():
                    if not ver.is_dir():
                        continue
                    for rel in rel_paths:
                        p = ver / rel
                        if p.is_file():
                            candidates.append(p)
    for mac_root in (Path("/Applications/WorkBuddy.app/Contents/Resources/app.asar.unpacked/cli/bin/codebuddy"),):
        if mac_root.is_file():
            candidates.append(mac_root)
    if not candidates:
        return None
    candidates.sort(key=_version_sort_key, reverse=True)
    return str(candidates[0])


def codebuddy_argv0(cli_path: str) -> list[str]:
    """Return executable argv0; wraps extensionless Node shebang scripts with `node` on Windows."""
    p = Path(cli_path)
    if os.name == "nt" and p.suffix.lower() not in (".exe", ".cmd", ".bat"):
        try:
            first_line = p.read_text(encoding="utf-8", errors="ignore").splitlines()[0]
        except Exception:
            first_line = ""
        if "node" in first_line.lower():
            return [shutil.which("node") or "node", str(p)]
    return [str(p)]


def build_codebuddy_dispatch_cmd(
    prompt: str,
    *,
    cli_path: str | None = None,
    bg: bool = True,
    mcp_config: str | Path | None = None,
    model: str = "",
    effort: str = "",
    context_window: str = "",
    channels: list[str] | None = None,
    print_mode: bool = False,
    use_stdin: bool = False,
    native_session: str = "",
    fork_session: bool = False,
    safe: bool = False,
    auto_approve: bool = False,
) -> list[str]:
    """
    Build a non-focus-stealing `codebuddy` command aligned to WorkBuddy Desktop's MCP config.

    When `mcp_config` is omitted, automatically attaches `~/.workbuddy-ai/mcp.json` if it exists
    because standalone `codebuddy` defaults to `~/.codebuddy` and does not share Desktop MCP config.
    """
    exe = cli_path or find_codebuddy_cli() or "codebuddy"
    cmd = list(codebuddy_argv0(exe))
    cfg_path: Path | None = None
    if mcp_config is not None:
        p = Path(os.path.expanduser(str(mcp_config)))
        if p.is_file():
            cfg_path = p
    else:
        default_cfg = workbuddy_mcp_config_path()
        if default_cfg.is_file():
            cfg_path = default_cfg
    if cfg_path is not None:
        cmd += ["--mcp-config", str(cfg_path)]
    if model.strip():
        cmd += ["--model", model.strip()]
    if effort.strip():
        cmd += ["--effort", effort.strip()]
    if context_window.strip():
        cmd += ["--context-window", context_window.strip()]
    if native_session.strip():
        cmd += ["--resume", native_session.strip()]
        if fork_session:
            cmd.append("--fork-session")
    if safe:
        cmd += ["--permission-mode", "plan"]
    elif auto_approve:
        cmd += ["--permission-mode", "bypassPermissions", "--dangerously-skip-permissions"]
    for ch in channels or []:
        if ch.strip():
            cmd += ["--channels", ch.strip()]
    if bg:
        cmd.append("--bg")
    elif print_mode:
        if use_stdin:
            cmd += ["-p", "--output-format", "json"]
        else:
            cmd += ["-p", prompt, "--output-format", "json"]
        return cmd
    cmd.append(prompt)
    return cmd


def _http_get_json(url: str, timeout: float = 3.0) -> dict[str, Any]:
    req = urllib.request.Request(url, headers={"Accept": "application/json"}, method="GET")
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        data = json.loads(resp.read().decode("utf-8", "replace"))
    return data if isinstance(data, dict) else {"data": data}


def codebuddy_serve_health(base_url: str = DEFAULT_CODEBUDDY_SERVE_URL, timeout: float = 2.0) -> dict[str, Any]:
    """Check `codebuddy --serve` health endpoint (/api/v1/health)."""
    url = base_url.rstrip("/") + "/api/v1/health"
    try:
        body = _http_get_json(url, timeout=timeout)
        return {"ok": True, "url": url, "health": body}
    except Exception as exc:
        return {"ok": False, "url": url, "error": str(exc)}


def codebuddy_live_sessions(base_url: str = DEFAULT_CODEBUDDY_SERVE_URL, timeout: float = 2.5) -> dict[str, Any]:
    """Query `/api/v1/sessions/live` and normalize idle/busy status from `writerOccupied`."""
    url = base_url.rstrip("/") + "/api/v1/sessions/live"
    try:
        raw = _http_get_json(url, timeout=timeout)
    except Exception as exc:
        return {"ok": False, "url": url, "sessions": [], "error": str(exc)}
    if isinstance(raw.get("sessions"), list):
        items = raw["sessions"]
    elif isinstance(raw.get("data"), list):
        items = raw["data"]
    elif "writerOccupied" in raw or "sessionId" in raw:
        items = [raw]
    else:
        items = []
    sessions: list[dict[str, Any]] = []
    for item in items:
        if not isinstance(item, dict):
            continue
        occupied = bool(item.get("writerOccupied"))
        sessions.append({
            "id": str(item.get("id") or item.get("sessionId") or ""),
            "writer_occupied": occupied,
            "idle": not occupied,
            "title": str(item.get("title") or ""),
        })
    return {"ok": True, "url": url, "sessions": sessions}


def _agy_call(method: str, body: dict[str, Any], timeout: float = 6.0) -> dict[str, Any]:
    addr = os.environ.get("ANTIGRAVITY_LS_ADDRESS", "").strip()
    csrf = os.environ.get("ANTIGRAVITY_CSRF_TOKEN", "").strip()
    if not addr or not csrf:
        return {"ok": False, "error": "ANTIGRAVITY_LS_ADDRESS or ANTIGRAVITY_CSRF_TOKEN not set"}
    url = f"http://{addr}/product.v1.ConversationService/{method}"
    req = urllib.request.Request(
        url,
        data=json.dumps(body).encode("utf-8"),
        headers={
            "Content-Type": "application/json",
            "Connect-Protocol-Version": "1",
            "x-antigravity-csrf-token": csrf,
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            data = json.loads(resp.read().decode("utf-8", "replace"))
        return {"ok": True, "data": data}
    except Exception as exc:
        return {"ok": False, "error": str(exc)}


def agy_get_conversation_state(conversation_id: str) -> dict[str, Any]:
    """Query Antigravity ConversationService/GetConversation for runState."""
    cid = str(conversation_id or "").strip()
    if not cid:
        return {"ok": False, "error": "conversation_id is required"}
    res = _agy_call("GetConversation", {"conversationId": cid})
    if not res.get("ok"):
        return res
    data = res.get("data") or {}
    conv = data.get("conversation") if isinstance(data.get("conversation"), dict) else data
    run_state = str(conv.get("runState") or (conv.get("state") or {}).get("runState") or "")
    is_idle = run_state.upper() in ("", "IDLE", "DONE", "STOPPED", "COMPLETED", "RUN_STATE_IDLE")
    return {"ok": True, "conversation_id": cid, "run_state": run_state, "idle": is_idle, "raw": data}


def agy_create_conversation(prompt: str, *, project_id: str = "", title: str = "") -> dict[str, Any]:
    """
    Create a new Antigravity conversation with an initial prompt (no desktop focus theft).

    Note: ConversationService only supports creating new conversations; appending prompts to an
    existing cross-project conversation is not supported by the local Connect API.
    """
    text = str(prompt or "").strip()
    if not text:
        return {"ok": False, "error": "prompt is required"}
    body: dict[str, Any] = {"prompt": [{"text": text}]}
    pid = (project_id or os.environ.get("ANTIGRAVITY_PROJECT_ID", "")).strip()
    if pid:
        body["projectId"] = pid
    if title.strip():
        body["title"] = title.strip()
    return _agy_call("CreateConversation", body)


def probe_adapters(serve_url: str = DEFAULT_CODEBUDDY_SERVE_URL) -> dict[str, Any]:
    """Return a concise readiness snapshot of WorkBuddy/codebuddy and Antigravity adapters."""
    cb_bin = find_codebuddy_cli()
    wb_mcp = workbuddy_mcp_config_path()
    return {
        "codebuddy": {
            "cli_path": cb_bin or "",
            "cli_found": bool(cb_bin),
            "workbuddy_mcp_config": str(wb_mcp),
            "workbuddy_mcp_exists": wb_mcp.is_file(),
            "serve": codebuddy_serve_health(serve_url, timeout=1.5),
        },
        "antigravity": {
            "ls_address_set": bool(os.environ.get("ANTIGRAVITY_LS_ADDRESS", "").strip()),
            "csrf_token_set": bool(os.environ.get("ANTIGRAVITY_CSRF_TOKEN", "").strip()),
            "agy_cli": shutil.which("agy") or "",
        },
    }


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description="XINGYU Phase 2 native/CLI adapters (WorkBuddy codebuddy + Antigravity)")
    sub = p.add_subparsers(dest="cmd", required=True)

    st = sub.add_parser("status", help="Inspect adapter readiness")
    st.add_argument("--serve-url", default=os.environ.get("CODEBUDDY_SERVE_URL", DEFAULT_CODEBUDDY_SERVE_URL))

    ch = sub.add_parser("codebuddy-health", help="Check codebuddy --serve /api/v1/health")
    ch.add_argument("--serve-url", default=os.environ.get("CODEBUDDY_SERVE_URL", DEFAULT_CODEBUDDY_SERVE_URL))

    cl = sub.add_parser("codebuddy-live", help="List live codebuddy sessions with idle/busy state")
    cl.add_argument("--serve-url", default=os.environ.get("CODEBUDDY_SERVE_URL", DEFAULT_CODEBUDDY_SERVE_URL))

    ac = sub.add_parser("agy-create", help="Create a new Antigravity conversation via ConversationService")
    ac.add_argument("--prompt", required=True)
    ac.add_argument("--project-id", default="")
    ac.add_argument("--title", default="")

    ags = sub.add_parser("agy-state", help="Get runState of an Antigravity conversation")
    ags.add_argument("--id", required=True)

    args = p.parse_args(argv)
    if args.cmd == "status":
        out = probe_adapters(args.serve_url)
    elif args.cmd == "codebuddy-health":
        out = codebuddy_serve_health(args.serve_url)
    elif args.cmd == "codebuddy-live":
        out = codebuddy_live_sessions(args.serve_url)
    elif args.cmd == "agy-create":
        out = agy_create_conversation(args.prompt, project_id=args.project_id, title=args.title)
    else:
        out = agy_get_conversation_state(args.id)
    print(json.dumps(out, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
