#!/usr/bin/env python3
"""
XINGYU Per-Project Token-Budgeted Context Sync (xingyu_context_sync.py)

Builds a compact, project-scoped brief (<repo>/.xingyu-context.md, <= 1600 chars)
balancing project overview + project engineering rules + project pitfall memories
without bloating CLI token usage:
  - Scoped strictly to the current project (`room`), NOT noisy global dumps.
  - Hard character budget (default 1600 chars ~= 450 tokens).
  - Local TTL cache (default 15 min) so repeated dispatches cost 0 extra API calls.
  - Injected ONLY on turn 1 of a new CLI session; resumed turns skip re-injection.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import time
import urllib.request
from pathlib import Path

UA = "XingyuContextSync/2.6"
CONTEXT_FILENAME = ".xingyu-context.md"
DEFAULT_MAX_CHARS = 1000
DEFAULT_TTL_SEC = 900  # 15 minutes

NON_INTERACTIVE_DIRECTIVE = (
    "[XINGYU HEADLESS] Execute pragmatically without routine Y/N prompts. "
    "Only if truly blocked by a destructive/ambiguous choice, stop and output:\n"
    "[NEED_DECISION]\nQuestion: <1 sentence>\nOptions:\n1. <best> (Recommended)\n2. <alt>"
)


def _mcp_call(url: str, pat: str, tool_name: str, arguments: dict) -> dict:
    payload = {
        "jsonrpc": "2.0",
        "id": int(time.time() * 1000) % 1_000_000,
        "method": "tools/call",
        "params": {"name": tool_name, "arguments": arguments},
    }
    req = urllib.request.Request(
        url,
        data=json.dumps(payload).encode("utf-8"),
        headers={"Authorization": f"Bearer {pat}", "Content-Type": "application/json", "User-Agent": UA},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=15) as resp:
        data = json.loads(resp.read().decode("utf-8", "replace"))
    if "error" in data:
        raise RuntimeError(str(data["error"]))
    return json.loads(data["result"]["content"][0]["text"])


def _extract_local_overview(repo_dir: Path, max_chars: int = 420) -> str:
    """Extract a tight project overview from README.md (stripping images/badges/HTML)."""
    readme = repo_dir / "README.md"
    if not readme.is_file():
        return ""
    try:
        raw = readme.read_text(encoding="utf-8", errors="ignore")
    except Exception:
        return ""
    lines: list[str] = []
    for ln in raw.splitlines():
        s = ln.strip()
        if not s or s.startswith("<") or s.startswith("![") or s.startswith("---") or s.startswith("```"):
            continue
        s = re.sub(r"!\[[^\]]*\]\([^)]*\)", "", s)
        s = re.sub(r"<[^>]+>", "", s).strip()
        if s:
            lines.append(s)
        if sum(len(x) for x in lines) >= max_chars:
            break
    text = " | ".join(lines)
    return text[:max_chars].strip()


def sync_project_brief(
    url: str,
    pat: str,
    room: str,
    repo_dir: Path,
    *,
    space_id: str = "",
    max_chars: int = DEFAULT_MAX_CHARS,
    ttl_sec: int = DEFAULT_TTL_SEC,
    force: bool = False,
) -> str:
    """Fetch & cache a token-budgeted project brief (<repo>/.xingyu-context.md) scoped to `room`."""
    ctx_file = repo_dir / CONTEXT_FILENAME
    if not force and ctx_file.is_file():
        age = time.time() - ctx_file.stat().st_mtime
        if age < ttl_sec:
            try:
                cached = ctx_file.read_text(encoding="utf-8").strip()
                if cached:
                    return cached[:max_chars]
            except Exception:
                pass

    sections: list[str] = [f"# Project Brief: {room}"]

    # 1. Local project overview (fast, zero network cost)
    overview = _extract_local_overview(repo_dir, max_chars=260)
    if overview:
        sections.append(f"## Overview\n{overview}")

    # 2. Single-call context_pack (memories + project docs + recent ADR decisions)
    if url and pat:
        try:
            cp_args: dict = {
                "query": f"{room} 架构 规范 踩坑 决策",
                "token_budget": 400,
                "include_memories": True,
                "include_relations": False,
            }
            if space_id.strip():
                cp_args["space_id"] = space_id.strip()
            cp = _mcp_call(url, pat, "context_pack", cp_args)

            mems = cp.get("memories") or []
            mem_lines: list[str] = []
            for m in mems[:4]:
                key = str(m.get("canonical_key") or m.get("key") or "").strip()
                content = m.get("content")
                if isinstance(content, dict):
                    val = content.get("summary") or content.get("rule") or content.get("value") or json.dumps(content, ensure_ascii=False)
                else:
                    val = str(content or "")
                line = f"- {key}: {str(val).strip()[:100]}" if key else f"- {str(val).strip()[:110]}"
                if line.strip("-: "):
                    mem_lines.append(line)
            if mem_lines:
                sections.append("## Rules\n" + "\n".join(mem_lines))

            chunks = cp.get("chunks") or cp.get("hits") or []
            doc_lines: list[str] = []
            room_token = room.strip().lower()
            for ch in chunks[:2]:
                title = str(ch.get("title") or "").strip()
                snip = re.sub(r"\s+", " ", str(ch.get("snippet") or ch.get("content") or "")).strip()[:130]
                # 未绑定 space_id 时防止新项目串台召回完全不相关的其他项目文档
                if not space_id.strip() and room_token and room_token not in title.lower() and room_token not in snip.lower():
                    continue
                if snip:
                    doc_lines.append(f"- [{title}] {snip}" if title else f"- {snip}")
            if doc_lines:
                sections.append("## Context\n" + "\n".join(doc_lines))

            decisions = cp.get("recent_decisions") or []
            if decisions:
                dec_lines = [
                    f"- ({d.get('at', '')[:10]}) {re.sub(r'\\s+', ' ', str(d.get('body', ''))).strip()[:110]}"
                    for d in decisions[:2]
                ]
                sections.append("## ADRs\n" + "\n".join(dec_lines))
        except Exception:
            pass

    brief = "\n\n".join(sections).strip()
    if len(brief) > max_chars:
        brief = brief[: max_chars - 24].rstrip() + "\n...(budget-trimmed)"

    try:
        ctx_file.write_text(brief + "\n", encoding="utf-8")
    except Exception:
        pass
    return brief


def build_dispatched_prompt(
    task_body: str,
    *,
    is_new_session: bool,
    project_brief: str = "",
    first_turn: bool | None = None,
    needs_project_bootstrap: bool = False,
    agent: str = "",
    room: str = "",
) -> str:
    """Wrap a War Room dispatch prompt: inject autonomy/rules ONLY on turn 1.

    On the first interaction the agent is told that adopting an identity is its
    own decision (no role template is prescribed), and—if the local manifest is
    missing/incomplete—that it should orchestrate project bootstrap itself.
    """
    clean_task = task_body.strip()
    show_first = is_new_session if first_turn is None else bool(first_turn)
    if not is_new_session and not show_first:
        return clean_task
    parts: list[str] = [NON_INTERACTIVE_DIRECTIVE]
    if show_first:
        try:
            from xingyu_agent_bootstrap import build_first_turn_notice

            parts.append(
                build_first_turn_notice(
                    needs_project_bootstrap,
                    agent=agent,
                    room=room,
                    english=(agent or "").strip().lower() in {"claude", "claude-us"},
                )
            )
        except Exception:
            if needs_project_bootstrap:
                parts.append("[PROJECT BOOTSTRAP REQUIRED] 请先由你统一调度完成当前项目的云端规则/技能/MCP 自举。")
    if project_brief.strip():
        parts.append(project_brief.strip())
    parts.append(f"[TASK]\n{clean_task}")
    return "\n\n".join(parts)


def needs_decision(text: str) -> bool:
    return "[NEED_DECISION]" in (text or "")


def main() -> int:
    p = argparse.ArgumentParser(description="Sync a compact, token-budgeted per-project brief from XINGYU")
    p.add_argument("--url", default=os.environ.get("XINGYU_MCP_URL", "https://zhangwansen.click/mcp"))
    p.add_argument("--pat", default=os.environ.get("XINGYU_PAT", ""))
    p.add_argument("--room", required=True)
    p.add_argument("--dir", default=".")
    p.add_argument("--max-chars", type=int, default=DEFAULT_MAX_CHARS)
    p.add_argument("--force", action="store_true")
    args = p.parse_args()
    brief = sync_project_brief(
        args.url, args.pat, args.room, Path(args.dir).resolve(),
        max_chars=args.max_chars, force=args.force,
    )
    print(brief)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
