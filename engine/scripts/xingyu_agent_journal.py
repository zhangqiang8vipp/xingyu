#!/usr/bin/env python3
"""
XINGYU Agent Journal Dual-Write (xingyu_agent_journal.py)

Each agent writes only its own record. One Markdown block is generated once and
written to BOTH:
  - local project `.ai/daily/<date>-<time>-<agent>-<topic>-<hash>.md`
  - cloud Tier-2 `raw-YYYY-MM-DD-<agent>`
No extra LLM call is made for raw capture; local and cloud receive the exact
same anchored Markdown block.
"""

from __future__ import annotations

import datetime as _dt
import hashlib
import os
import re
from pathlib import Path
from typing import Any, Callable

import xingyu_knowledge as xk
from xingyu_agent_bootstrap import ensure_ai_standard


_SECRET_PATTERNS: tuple[tuple[re.Pattern[str], str], ...] = (
    (re.compile(r"(?i)(bearer\s+)[A-Za-z0-9._\-]+"), r"\1[REDACTED]"),
    (re.compile(r"\bsk-[A-Za-z0-9_\-]{8,}\b"), "[REDACTED_KEY]"),
    (re.compile(r"\bghp_[A-Za-z0-9]{10,}\b"), "[REDACTED_KEY]"),
    (re.compile(r"\bxox[baprs]-[A-Za-z0-9\-]{10,}\b"), "[REDACTED_KEY]"),
    (re.compile(r"\bAKIA[0-9A-Z]{16}\b"), "[REDACTED_KEY]"),
    (
        re.compile(r"(?i)\b(api[_-]?key|access[_-]?token|refresh[_-]?token|token|password|passwd|secret)\b(\s*[:=]\s*)([^\s,;]+)"),
        r"\1\2[REDACTED]",
    ),
)


def redact_sensitive(text: str) -> str:
    """Strip obvious credentials before writing local/cloud journals or summaries."""
    out = str(text or "")
    for pattern, repl in _SECRET_PATTERNS:
        out = pattern.sub(repl, out)
    return out


def _slug(text: str, fallback: str = "task") -> str:
    s = re.sub(r"[^a-zA-Z0-9\u4e00-\u9fff_-]+", "-", str(text or "").strip().lower()).strip("-")
    return s[:48] or fallback


def _entry_hash(*parts: str) -> str:
    return hashlib.sha256("|".join(parts).encode("utf-8")).hexdigest()[:8]


def build_entry_block(
    *,
    room: str,
    agent: str,
    entry_title: str,
    summary: str,
    section_key: str = "milestone",
    module: str = "",
    tags: list[str] | str | None = None,
    anchors: list[str] | str | None = None,
    reason: str = "",
    ref: str = "",
    day_str: str = "",
    time_str: str = "",
) -> str:
    """Build the single canonical Markdown block shared by local and cloud."""
    day = day_str or _dt.date.today().isoformat()
    ts = time_str or _dt.datetime.now().strftime("%H:%M:%S")
    heading = xk.VALID_SECTIONS.get(section_key.strip().lower(), section_key.strip())
    raw_slug = f"raw-{day}-{_slug(agent, 'agent')}"
    return xk.format_structured_entry(
        entry_title,
        summary,
        section_heading=heading,
        agent=_slug(agent, "agent"),
        module=module,
        tags=tags,
        anchors=anchors,
        reason=reason,
        ref=ref,
        raw_slug=raw_slug,
        day_str=day,
        time_str=ts[:5],
    )


def local_record_path(
    project_dir: Path,
    *,
    room: str,
    agent: str,
    entry_title: str,
    ref: str = "",
    day_str: str = "",
    time_str: str = "",
) -> Path:
    day = day_str or _dt.date.today().isoformat()
    hhmmss = (time_str or _dt.datetime.now().strftime("%H:%M:%S")).replace(":", "")[:6]
    ag = _slug(agent, "agent")
    title = _slug(entry_title, "record")
    h = _entry_hash(room, ag, day, ref or entry_title)
    return Path(project_dir) / ".ai" / "daily" / f"{day}-{hhmmss}-{ag}-{title}-{h}.md"


def _local_file_markdown(room: str, agent: str, day: str, entry_block: str) -> str:
    return (
        "---\n"
        f"project: {room}\n"
        f"tier: raw\n"
        f"agent: {agent}\n"
        f"date: {day}\n"
        "source: xingyu-agent-journal\n"
        "---\n\n"
        f"# {day} · @{agent} 工作记录（{room}）\n\n"
        "> 本文件由 Agent 完成后自动写入，并与云端 Tier-2 raw 文档保存同一 Markdown 记录块；"
        "日/周/月总结由 Curator 统一调度生成。\n\n"
        f"{entry_block.strip()}\n"
    )


def write_local_block(
    project_dir: Path,
    *,
    room: str,
    agent: str,
    entry_title: str,
    entry_block: str,
    ref: str = "",
    day: _dt.date | None = None,
    time_str: str = "",
) -> dict[str, Any]:
    """Mirror an already-generated Markdown block into this agent's `.ai/daily` file."""
    project_dir = Path(project_dir).resolve()
    day_obj = day or _dt.date.today()
    day_str = day_obj.isoformat()
    ts = time_str or _dt.datetime.now().strftime("%H:%M:%S")
    try:
        ensure_ai_standard(project_dir)
        lp = local_record_path(
            project_dir, room=room, agent=agent, entry_title=entry_title,
            ref=ref, day_str=day_str, time_str=ts,
        )
        content = _local_file_markdown(room, agent, day_str, entry_block)
        lp.parent.mkdir(parents=True, exist_ok=True)
        if lp.is_file() and lp.read_text(encoding="utf-8") == content:
            return {"ok": True, "path": str(lp), "written": False, "skipped": True}
        tmp = lp.with_name(lp.name + ".tmp-xingyu")
        tmp.write_text(content, encoding="utf-8")
        os.replace(tmp, lp)
        return {"ok": True, "path": str(lp), "written": True, "skipped": False}
    except Exception as exc:
        return {"ok": False, "error": str(exc), "written": False}


def record_agent_work(
    project_dir: Path,
    *,
    room: str,
    agent: str,
    entry_title: str,
    summary: str,
    section_key: str = "milestone",
    module: str = "",
    tags: list[str] | str | None = None,
    anchors: list[str] | str | None = None,
    reason: str = "",
    ref: str = "",
    day: _dt.date | None = None,
    time_str: str = "",
    url: str = "",
    pat: str = "",
    project_space_id: str = "",
    log_space_id: str = "",
    write_local: bool = True,
    write_cloud: bool = True,
    call_fn: Callable[..., dict[str, Any]] = xk.mcp_call,
) -> dict[str, Any]:
    """Dual-write one agent record (same Markdown block locally + cloud).

    Returns structured status; a cloud failure does not discard the local
    journal write (and vice versa), but `ok` becomes False so callers can log it.
    """
    project_dir = Path(project_dir).resolve()
    day_obj = day or _dt.date.today()
    day_str = day_obj.isoformat()
    ts = time_str or _dt.datetime.now().strftime("%H:%M:%S")
    entry_title = redact_sensitive(entry_title)
    summary = redact_sensitive(summary)
    reason = redact_sensitive(reason)
    if xk.is_noise_entry(entry_title, summary):
        return {"ok": False, "skipped": True, "reason": "filtered as noise/too short"}

    block = build_entry_block(
        room=room,
        agent=agent,
        entry_title=entry_title,
        summary=summary,
        section_key=section_key,
        module=module,
        tags=tags,
        anchors=anchors,
        reason=reason,
        ref=ref,
        day_str=day_str,
        time_str=ts,
    )

    local_info: dict[str, Any] = {}
    local_ok = True
    if write_local:
        try:
            ensure_ai_standard(project_dir)
            lp = local_record_path(
                project_dir,
                room=room,
                agent=agent,
                entry_title=entry_title,
                ref=ref,
                day_str=day_str,
                time_str=ts,
            )
            content = _local_file_markdown(room, agent, day_str, block)
            lp.parent.mkdir(parents=True, exist_ok=True)
            if lp.is_file() and lp.read_text(encoding="utf-8") == content:
                local_info = {"path": str(lp), "written": False, "skipped": True}
            else:
                tmp = lp.with_name(lp.name + ".tmp-xingyu")
                tmp.write_text(content, encoding="utf-8")
                os.replace(tmp, lp)
                local_info = {"path": str(lp), "written": True, "skipped": False}
        except Exception as exc:
            local_ok = False
            local_info = {"error": str(exc), "written": False}

    cloud_info: dict[str, Any] = {}
    cloud_ok = True
    if write_cloud:
        if not (url and pat and project_space_id and log_space_id):
            cloud_ok = False
            cloud_info = {"ok": False, "error": "cloud credentials/space bindings missing"}
        else:
            try:
                cloud_info = xk.record_raw_note(
                    url,
                    pat,
                    room=room,
                    project_space_id=project_space_id,
                    log_space_id=log_space_id,
                    agent=agent,
                    section_key=section_key,
                    entry_title=entry_title,
                    summary=summary,
                    module=module,
                    tags=tags,
                    anchors=anchors,
                    reason=reason,
                    ref=ref,
                    day=day_obj,
                    time_str=ts,
                    entry_block=block,
                    dedup_token=ref,
                    call_fn=call_fn,
                )
                cloud_ok = bool(cloud_info.get("ok"))
            except Exception as exc:
                cloud_ok = False
                cloud_info = {"ok": False, "error": str(exc)}
    else:
        cloud_info = {"ok": True, "skipped": True, "reason": "cloud write disabled"}

    return {
        "ok": bool(local_ok and cloud_ok),
        "local_ok": local_ok,
        "cloud_ok": cloud_ok,
        "local": local_info,
        "cloud": cloud_info,
        "entry_block": block,
        "entry_hash": hashlib.sha256(block.encode("utf-8")).hexdigest(),
        "day": day_str,
        "agent": agent,
        "room": room,
    }


_FRONTMATTER_AGENT = re.compile(r"^agent:\s*(.+?)\s*$", re.M)


def read_local_daily_records(project_dir: Path, day_str: str) -> list[dict[str, Any]]:
    """Collect this agent's raw daily notes (exclude Curator summaries)."""
    daily = Path(project_dir) / ".ai" / "daily"
    if not daily.is_dir():
        return []
    out: list[dict[str, Any]] = []
    for p in sorted(daily.glob(f"{day_str}-*.md")):
        if "curator-summary" in p.name:
            continue
        try:
            text = p.read_text(encoding="utf-8")
        except Exception:
            continue
        m = _FRONTMATTER_AGENT.search(text)
        agent = m.group(1).strip() if m else ""
        out.append({"path": str(p), "name": p.name, "agent": agent, "text": text, "day": day_str})
    return out


def read_local_daily_summary(project_dir: Path, day_str: str) -> str:
    p = Path(project_dir) / ".ai" / "daily" / f"{day_str}-curator-summary.md"
    return p.read_text(encoding="utf-8") if p.is_file() else ""


def read_local_weekly_summaries(project_dir: Path, week_label: str) -> list[dict[str, str]]:
    """Read all daily summaries within ISO week `YYYY-Www` for monthly rollup."""
    daily = Path(project_dir) / ".ai" / "daily"
    if not daily.is_dir():
        return []
    out: list[dict[str, str]] = []
    for p in sorted(daily.glob("*-curator-summary.md")):
        day_part = p.name[:10]
        try:
            d = _dt.date.fromisoformat(day_part)
        except Exception:
            continue
        if xk.iso_week_label(d) == week_label:
            out.append({"day": day_part, "path": str(p), "text": p.read_text(encoding="utf-8")})
    return out


def read_local_weekly_summary(project_dir: Path, week_label: str) -> str:
    p = Path(project_dir) / ".ai" / "weekly" / f"{week_label}.md"
    return p.read_text(encoding="utf-8") if p.is_file() else ""