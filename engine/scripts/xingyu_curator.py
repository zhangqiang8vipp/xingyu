#!/usr/bin/env python3
"""
XINGYU Curator / Dedicated Summarizer (xingyu_curator.py)

Automated, model-upgraded rollups without a human curation step:
  - raw notes are written by each agent independently (local `.ai/daily/*` + cloud raw)
  - when all expected agents in a batch have finished, the dedicated curator
    (model endpoint or CLI) is triggered once to summarize the day
  - daily -> weekly -> monthly: each layer calls the model ONCE, reads only the
    previous layer (weekly reads daily summaries; monthly reads weekly summaries)
  - the generated Markdown is mirrored byte-for-byte to local project files and
    cloud Tier-2 summary docs (never generated twice)
  - project-level `notes.md` / `decisions.md` are automatically distilled
  - incremental/idempotent: source hashes are stored in `.ai/.curator-state.json`
    so unchanged inputs skip the model and cloud calls

All summaries stay deterministic in structure (frontmatter + fixed sections) and
the prompt forbids secrets/tokens in the output.
"""

from __future__ import annotations

import datetime as _dt
import hashlib
import json
import os
import re
import subprocess
import time
import urllib.request
from pathlib import Path
from typing import Any, Callable

import xingyu_knowledge as xk
import xingyu_agent_journal as xy_journal
from xingyu_agent_bootstrap import slug_part

UA = "XingyuCurator/1.0"
STATE_REL = Path(".ai") / ".curator-state.json"
BATCH_DIR_REL = Path(".ai") / ".curator-batches"

SUMMARY_SECTIONS = (
    "## 1. 核心决策 (ADR)",
    "## 2. 关键进展与里程碑",
    "## 3. 红线、踩坑与规则",
    "## 4. 待办与风险",
)


def _now_iso() -> str:
    return _dt.datetime.now(_dt.timezone.utc).isoformat()


def _sha(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def _atomic_write(path: Path, content: str) -> bool:
    path.parent.mkdir(parents=True, exist_ok=True)
    if path.is_file():
        try:
            if path.read_text(encoding="utf-8") == content:
                return False
        except Exception:
            pass
    tmp = path.with_name(path.name + ".tmp-xingyu")
    tmp.write_text(content, encoding="utf-8")
    os.replace(tmp, path)
    return True


def _load_state(project_dir: Path) -> dict[str, Any]:
    p = project_dir / STATE_REL
    if not p.is_file():
        return {"schema": 1, "layers": {}}
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
        if isinstance(data, dict):
            data.setdefault("layers", {})
            return data
    except Exception:
        pass
    return {"schema": 1, "layers": {}}


def _save_state(project_dir: Path, state: dict[str, Any]) -> None:
    _atomic_write(
        project_dir / STATE_REL,
        json.dumps(state, ensure_ascii=False, indent=2, sort_keys=True) + "\n",
    )


def _clean_summary_output(text: str) -> str:
    raw = (text or "").strip()
    raw = xy_journal.redact_sensitive(raw)
    fence = re.search(r"^```(?:markdown|md)?\s*\n(.*?)\n```\s*$", raw, re.S | re.I)
    if fence:
        raw = fence.group(1).strip()
    # Drop a model-provided H1/frontmatter; we supply canonical frontmatter/header.
    raw = re.sub(r"^---\n.*?\n---\n+", "", raw, flags=re.S)
    lines = raw.splitlines()
    if lines and lines[0].lstrip().startswith("# "):
        lines = lines[1:]
        while lines and not lines[0].strip():
            lines = lines[1:]
    raw = "\n".join(lines).strip()
    if not any(h in raw for h in SUMMARY_SECTIONS):
        # Ensure the fixed section contract exists even if the model omitted headings.
        raw = f"{SUMMARY_SECTIONS[0]}\n\n- {raw or '（无新增内容）'}\n\n" + "\n\n".join(
            [f"{h}\n\n- （无）" for h in SUMMARY_SECTIONS[1:]]
        )
    return raw


def call_openai_compatible(prompt: str, model_cfg: dict[str, Any]) -> str:
    """Call a dedicated summarizer model via an OpenAI-compatible chat endpoint."""
    base_url = str(model_cfg.get("base_url") or "").rstrip("/")
    model = str(model_cfg.get("model") or "").strip()
    api_key = str(model_cfg.get("api_key") or "").strip()
    if not api_key:
        env_name = str(model_cfg.get("api_key_env") or "").strip() or "XINGYU_CURATOR_API_KEY"
        api_key = os.environ.get(env_name, "").strip()
    if not base_url or not model:
        raise ValueError("curator.model requires base_url and model")
    if not api_key:
        env_name = str(model_cfg.get("api_key_env") or "XINGYU_CURATOR_API_KEY")
        raise ValueError(f"curator model api key missing (set {env_name})")
    endpoint = base_url
    if not endpoint.endswith("/chat/completions"):
        endpoint = endpoint + "/chat/completions"
    payload = {
        "model": model,
        "temperature": float(model_cfg.get("temperature", 0.2)),
        "messages": [
            {
                "role": "system",
                "content": "你是团队的自动化知识整理员，只输出结构化 Markdown，不编造未出现的事实，严禁输出密钥/Token/隐私。",
            },
            {"role": "user", "content": prompt},
        ],
    }
    if model_cfg.get("max_tokens"):
        payload["max_tokens"] = int(model_cfg["max_tokens"])
    req = urllib.request.Request(
        endpoint,
        data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {api_key}",
            "Content-Type": "application/json",
            "User-Agent": UA,
        },
        method="POST",
    )
    timeout = float(model_cfg.get("timeout_sec", 120))
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        data = json.loads(resp.read().decode("utf-8", "replace"))
    choices = data.get("choices") or []
    if not choices:
        raise RuntimeError(f"curator model returned no choices: {str(data)[:300]}")
    msg = choices[0].get("message") or {}
    content = msg.get("content")
    if isinstance(content, list):
        content = "".join(str(part.get("text") or "") for part in content if isinstance(part, dict))
    return str(content or "").strip()


def call_curator_cli(prompt: str, cli_cfg: dict[str, Any]) -> str:
    """Call a dedicated curator CLI; prompt is passed on stdin."""
    command = cli_cfg.get("command") or cli_cfg.get("cmd") or ""
    if isinstance(command, str):
        cmd = [command]
    elif isinstance(command, (list, tuple)):
        cmd = [str(x) for x in command]
    else:
        cmd = []
    if not cmd:
        raise ValueError("curator.cli.command is required")
    extra = cli_cfg.get("args") or []
    if isinstance(extra, str):
        extra = [extra]
    cmd.extend(str(x) for x in extra)
    timeout = float(cli_cfg.get("timeout_sec", 300))
    proc = subprocess.run(
        cmd,
        input=prompt,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=timeout,
    )
    if proc.returncode != 0:
        raise RuntimeError(f"curator CLI failed ({proc.returncode}): {(proc.stderr or '')[-500:]}")
    return (proc.stdout or "").strip()


def make_summarizer(
    cfg: dict[str, Any] | None = None,
    *,
    complete_fn: Callable[[str], str] | None = None,
) -> Callable[[str], str]:
    """Build a prompt -> Markdown callable from injected fn, model cfg, or CLI cfg."""
    if complete_fn is not None:
        return complete_fn
    ccfg = dict((cfg or {}).get("curator") or {})
    backend = str(ccfg.get("backend") or "model").strip().lower()
    if backend == "cli":
        cli_cfg = dict(ccfg.get("cli") or {})
        return lambda prompt: call_curator_cli(prompt, cli_cfg)
    model_cfg = dict(ccfg.get("model") or {})
    return lambda prompt: call_openai_compatible(prompt, model_cfg)


def build_summary_prompt(layer: str, label: str, room: str, source_text: str) -> str:
    layer_name = {"daily": "每日", "weekly": "每周", "monthly": "每月"}.get(layer, layer)
    return f"""你是星屿项目的专用知识整理员（Curator）。请对 `{room}` 的{layer_name}记录 `{label}` 做一次升维归纳。

要求：
1. 只依据下面的输入内容，不编造；保留关键锚点、证据与 `raw:`/文档溯源。
2. 输出必须是 Markdown，且严格包含以下四个二级标题（标题文字原样保留）：
   ## 1. 核心决策 (ADR)
   ## 2. 关键进展与里程碑
   ## 3. 红线、踩坑与规则
   ## 4. 待办与风险
3. 每节用简短项目符号；没有内容写 `- （无）`。
4. 不要输出一级标题、YAML frontmatter、代码围栏或额外说明。
5. 严禁输出密码、Token、API Key、Cookie、个人隐私等敏感信息。

[INPUT · {layer} {label}]
{source_text}
"""


def _frontmatter(room: str, tier: str, label_key: str, label: str, extra: dict[str, str], source_hash: str) -> str:
    lines = ["---", f"project: {room}", f"tier: {tier}", f"{label_key}: {label}"]
    for k, v in extra.items():
        lines.append(f"{k}: {v}")
    lines.append(f"source_hash: {source_hash}")
    lines.append("generated_by: curator")
    lines.append("---")
    return "\n".join(lines)


def _extract_section(markdown: str, heading_keyword: str) -> str:
    lines = markdown.splitlines()
    collecting = False
    out: list[str] = []
    for ln in lines:
        if ln.startswith("## "):
            if collecting:
                break
            if heading_keyword in ln:
                collecting = True
            continue
        if collecting:
            out.append(ln)
    return "\n".join(out).strip()


def _upsert_notes_section(path: Path, heading: str, body: str) -> bool:
    """Replace/insert a dated section in notes.md without touching other sections."""
    text = path.read_text(encoding="utf-8") if path.is_file() else "# 项目笔记（.ai/notes.md）\n"
    marker = f"## {heading}"
    pattern = re.compile(rf"(?ms)^{re.escape(marker)}\n.*?(?=^## |\Z)")
    section = f"{marker}\n\n{body.strip()}\n\n"
    if pattern.search(text):
        new_text = pattern.sub(section, text, count=1)
    else:
        new_text = text.rstrip() + "\n\n" + section
    return _atomic_write(path, new_text.rstrip() + "\n")


def _extract_bullets(section_text: str) -> list[str]:
    out: list[str] = []
    for ln in section_text.splitlines():
        s = ln.strip()
        if s.startswith(("- ", "* ")):
            item = s[2:].strip()
            if item and item not in ("（无）", "（无新增内容）") and item not in out:
                out.append(item)
    return out


def _append_decisions(path: Path, heading: str, bullets: list[str]) -> bool:
    if not bullets:
        return False
    text = path.read_text(encoding="utf-8") if path.is_file() else "# 自动提炼决策（.ai/decisions.md）\n"
    added = [b for b in bullets if b not in text]
    if not added:
        return False
    block = f"\n## {heading}\n\n" + "\n".join(f"- {b}" for b in added) + "\n"
    return _atomic_write(path, text.rstrip() + "\n" + block)


def _mirror_project_artifacts(project_dir: Path, layer: str, label: str, summary_body: str) -> dict[str, Any]:
    notes_path = project_dir / ".ai" / "notes.md"
    decisions_path = project_dir / ".ai" / "decisions.md"
    heading = f"{label} 自动提炼（{layer}）"
    notes_changed = _upsert_notes_section(notes_path, heading, summary_body)
    decision_sec = _extract_section(summary_body, "核心决策")
    bullets = _extract_bullets(decision_sec)
    decisions_changed = _append_decisions(decisions_path, heading, bullets)
    return {
        "notes": {"path": str(notes_path), "changed": notes_changed},
        "decisions": {"path": str(decisions_path), "changed": decisions_changed},
    }


def _doc_body(doc: dict[str, Any]) -> str:
    return str(doc.get("content_markdown") or doc.get("content") or "")


def upsert_cloud_summary_doc(
    url: str,
    pat: str,
    *,
    log_space_id: str,
    room: str,
    slug: str,
    title: str,
    content_markdown: str,
    idempotency_key: str,
    call_fn: Callable[..., dict[str, Any]] = xk.mcp_call,
) -> dict[str, Any]:
    """Create or update a Tier-2 summary doc with byte-identical markdown."""
    docs = (call_fn(url, pat, "document_list", {"space_id": log_space_id, "limit": 200}) or {}).get("documents") or []
    existing_id = ""
    for d in docs:
        if str(d.get("slug") or "").strip() == slug:
            existing_id = str(d.get("id") or d.get("document_id") or "")
            break
    if existing_id:
        cur = call_fn(url, pat, "document_get", {"document_id": existing_id, "mode": "full"}) or {}
        if _doc_body(cur).strip() == content_markdown.strip():
            return {"ok": True, "changed": False, "doc_id": existing_id, "slug": slug, "head_version": cur.get("head_version")}
        res = call_fn(url, pat, "document_update", {
            "document_id": existing_id,
            "base_version": int(cur.get("head_version") or 1),
            "title": title,
            "content_markdown": content_markdown,
            "change_summary": f"Curator 刷新 {slug}",
        }) or {}
        return {"ok": True, "changed": True, "doc_id": existing_id, "slug": slug, "head_version": res.get("head_version")}
    created = call_fn(url, pat, "document_create", {
        "space_id": log_space_id,
        "title": title,
        "slug": slug,
        "ownership_type": "personal",
        "idempotency_key": idempotency_key,
        "content_markdown": content_markdown,
    }) or {}
    return {
        "ok": True,
        "changed": True,
        "doc_id": str(created.get("document_id") or created.get("id") or ""),
        "slug": slug,
        "head_version": created.get("head_version", 1),
    }


def _maybe_cloud_doc(
    url: str, pat: str, log_space_id: str, room: str, slug: str, title: str,
    markdown: str, idempotency_key: str, call_fn: Callable[..., dict[str, Any]],
) -> dict[str, Any]:
    if not (url and pat and log_space_id.strip()):
        return {"ok": True, "skipped": True, "reason": "cloud summary doc disabled (missing url/pat/log_space_id)"}
    try:
        return upsert_cloud_summary_doc(
            url, pat, log_space_id=log_space_id, room=room, slug=slug,
            title=title, content_markdown=markdown, idempotency_key=idempotency_key,
            call_fn=call_fn,
        )
    except Exception as exc:
        return {"ok": False, "error": str(exc)}


def summarize_daily(
    project_dir: Path,
    room: str,
    day: _dt.date | str | None = None,
    *,
    complete_fn: Callable[[str], str] | None = None,
    config: dict[str, Any] | None = None,
    url: str = "",
    pat: str = "",
    project_space_id: str = "",
    log_space_id: str = "",
    call_fn: Callable[..., dict[str, Any]] = xk.mcp_call,
    force: bool = False,
) -> dict[str, Any]:
    project_dir = Path(project_dir).resolve()
    d = _dt.date.fromisoformat(day) if isinstance(day, str) else (day or _dt.date.today())
    day_str = d.isoformat()
    records = xy_journal.read_local_daily_records(project_dir, day_str)
    if not records:
        return {"ok": True, "skipped": True, "layer": "daily", "day": day_str, "reason": "no raw agent records found"}

    source_text = "\n\n".join(r["text"] for r in records)
    source_hash = _sha(source_text)
    state = _load_state(project_dir)
    key = f"daily:{day_str}"
    prev = (state.get("layers") or {}).get(key) or {}
    local_path = project_dir / ".ai" / "daily" / f"{day_str}-curator-summary.md"
    if not force and prev.get("source_hash") == source_hash and local_path.is_file():
        return {
            "ok": True, "skipped": True, "cached": True, "layer": "daily", "day": day_str,
            "local_path": str(local_path), "source_hash": source_hash,
            "output_hash": prev.get("output_hash", ""),
        }

    caller = make_summarizer(config, complete_fn=complete_fn)
    prompt = build_summary_prompt("daily", day_str, room, source_text)
    raw_out = _clean_summary_output(caller(prompt))
    agents = sorted({r["agent"] for r in records if r["agent"]})
    fm = _frontmatter(room, "daily", "date", day_str, {
        "week": xk.iso_week_label(d),
        "month": day_str[:7],
        "agents": "[" + ", ".join(agents) + "]",
    }, source_hash)
    markdown = (
        f"{fm}\n\n# {day_str} · 每日总结（{room}）\n\n"
        f"> Curator 自动汇总 {len(records)} 份 Agent 原始记录（{', '.join('@' + a for a in agents)}），"
        f"与云端 `daily-{day_str}` 同内容双写。\n\n{raw_out}\n"
    )
    _atomic_write(local_path, markdown)
    artifacts = _mirror_project_artifacts(project_dir, "daily", day_str, raw_out)
    cloud = _maybe_cloud_doc(
        url, pat, log_space_id, room, f"daily-{day_str}",
        f"{day_str} · 每日总结（{room}）", markdown,
        f"xy-curator-daily:{slug_part(room)}:{day_str}", call_fn,
    )
    if cloud.get("ok"):
        state.setdefault("layers", {})[key] = {
            "source_hash": source_hash,
            "output_hash": _sha(markdown),
            "local_path": str(local_path),
            "cloud_doc_id": cloud.get("doc_id", ""),
            "ran_at": _now_iso(),
        }
        _save_state(project_dir, state)
    return {
        "ok": bool(cloud.get("ok")),
        "skipped": False,
        "layer": "daily",
        "day": day_str,
        "source_count": len(records),
        "source_hash": source_hash,
        "output_hash": _sha(markdown),
        "local_path": str(local_path),
        "markdown": markdown,
        "artifacts": artifacts,
        "cloud": cloud,
    }


def _week_cover_month(week_label: str) -> str:
    m = re.match(r"^(\d{4})-W(\d{2})$", week_label)
    if not m:
        return ""
    year, week = int(m.group(1)), int(m.group(2))
    try:
        monday = _dt.date.fromisocalendar(year, week, 1)
        thursday = monday + _dt.timedelta(days=3)
        return f"{thursday.year:04d}-{thursday.month:02d}"
    except Exception:
        return ""


def summarize_weekly(
    project_dir: Path,
    room: str,
    week_label: str = "",
    *,
    day_hint: _dt.date | None = None,
    complete_fn: Callable[[str], str] | None = None,
    config: dict[str, Any] | None = None,
    url: str = "",
    pat: str = "",
    project_space_id: str = "",
    log_space_id: str = "",
    call_fn: Callable[..., dict[str, Any]] = xk.mcp_call,
    force: bool = False,
) -> dict[str, Any]:
    project_dir = Path(project_dir).resolve()
    week = week_label.strip() or xk.iso_week_label(day_hint or _dt.date.today())
    daily_summaries = xy_journal.read_local_weekly_summaries(project_dir, week)
    if not daily_summaries:
        return {"ok": True, "skipped": True, "layer": "weekly", "week": week, "reason": "no daily curator summaries for week"}

    source_text = "\n\n".join(f"<!-- {s['day']} -->\n{s['text']}" for s in daily_summaries)
    source_hash = _sha(source_text)
    state = _load_state(project_dir)
    key = f"weekly:{week}"
    prev = (state.get("layers") or {}).get(key) or {}
    local_path = project_dir / ".ai" / "weekly" / f"{week}.md"
    if not force and prev.get("source_hash") == source_hash and local_path.is_file():
        return {
            "ok": True, "skipped": True, "cached": True, "layer": "weekly", "week": week,
            "local_path": str(local_path), "source_hash": source_hash,
            "output_hash": prev.get("output_hash", ""),
        }

    caller = make_summarizer(config, complete_fn=complete_fn)
    prompt = build_summary_prompt("weekly", week, room, source_text)
    raw_out = _clean_summary_output(caller(prompt))
    month = _week_cover_month(week) or daily_summaries[-1]["day"][:7]
    fm = _frontmatter(room, "weekly", "week", week, {
        "month": month,
        "days": "[" + ", ".join(s["day"] for s in daily_summaries) + "]",
    }, source_hash)
    markdown = (
        f"{fm}\n\n# {week} · 每周总结（{room}）\n\n"
        f"> Curator 只读取本周每日总结（{len(daily_summaries)} 篇）升维归纳，"
        f"与云端 `weekly-{week}` 同内容双写。\n\n{raw_out}\n"
    )
    _atomic_write(local_path, markdown)
    artifacts = _mirror_project_artifacts(project_dir, "weekly", week, raw_out)
    cloud = _maybe_cloud_doc(
        url, pat, log_space_id, room, f"weekly-{week}",
        f"{week} · 每周总结（{room}）", markdown,
        f"xy-curator-weekly:{slug_part(room)}:{week}", call_fn,
    )
    if cloud.get("ok"):
        state.setdefault("layers", {})[key] = {
            "source_hash": source_hash,
            "output_hash": _sha(markdown),
            "local_path": str(local_path),
            "cloud_doc_id": cloud.get("doc_id", ""),
            "ran_at": _now_iso(),
        }
        _save_state(project_dir, state)
    return {
        "ok": bool(cloud.get("ok")),
        "skipped": False,
        "layer": "weekly",
        "week": week,
        "source_count": len(daily_summaries),
        "source_hash": source_hash,
        "output_hash": _sha(markdown),
        "local_path": str(local_path),
        "markdown": markdown,
        "artifacts": artifacts,
        "cloud": cloud,
    }


def _read_weekly_summaries_for_month(project_dir: Path, month_label: str) -> list[dict[str, str]]:
    weekly_dir = Path(project_dir) / ".ai" / "weekly"
    if not weekly_dir.is_dir():
        return []
    out: list[dict[str, str]] = []
    for p in sorted(weekly_dir.glob("*.md")):
        try:
            text = p.read_text(encoding="utf-8")
        except Exception:
            continue
        m = re.search(r"^month:\s*([0-9]{4}-[0-9]{2})\s*$", text, re.M)
        mon = m.group(1) if m else _week_cover_month(p.stem)
        if mon == month_label:
            out.append({"week": p.stem, "path": str(p), "text": text})
    return out


def summarize_monthly(
    project_dir: Path,
    room: str,
    month_label: str = "",
    *,
    complete_fn: Callable[[str], str] | None = None,
    config: dict[str, Any] | None = None,
    url: str = "",
    pat: str = "",
    project_space_id: str = "",
    log_space_id: str = "",
    call_fn: Callable[..., dict[str, Any]] = xk.mcp_call,
    force: bool = False,
) -> dict[str, Any]:
    project_dir = Path(project_dir).resolve()
    month = month_label.strip() or _dt.date.today().strftime("%Y-%m")
    weekly_summaries = _read_weekly_summaries_for_month(project_dir, month)
    if not weekly_summaries:
        return {"ok": True, "skipped": True, "layer": "monthly", "month": month, "reason": "no weekly curator summaries for month"}

    source_text = "\n\n".join(f"<!-- {s['week']} -->\n{s['text']}" for s in weekly_summaries)
    source_hash = _sha(source_text)
    state = _load_state(project_dir)
    key = f"monthly:{month}"
    prev = (state.get("layers") or {}).get(key) or {}
    local_path = project_dir / ".ai" / "monthly" / f"{month}.md"
    if not force and prev.get("source_hash") == source_hash and local_path.is_file():
        return {
            "ok": True, "skipped": True, "cached": True, "layer": "monthly", "month": month,
            "local_path": str(local_path), "source_hash": source_hash,
            "output_hash": prev.get("output_hash", ""),
        }

    caller = make_summarizer(config, complete_fn=complete_fn)
    prompt = build_summary_prompt("monthly", month, room, source_text)
    raw_out = _clean_summary_output(caller(prompt))
    fm = _frontmatter(room, "monthly", "month", month, {
        "weeks": "[" + ", ".join(s["week"] for s in weekly_summaries) + "]",
    }, source_hash)
    markdown = (
        f"{fm}\n\n# {month} · 月度总结（{room}）\n\n"
        f"> Curator 只读取本月每周总结（{len(weekly_summaries)} 篇）升维归纳，"
        f"与云端 `monthly-{month}` 同内容双写。\n\n{raw_out}\n"
    )
    _atomic_write(local_path, markdown)
    artifacts = _mirror_project_artifacts(project_dir, "monthly", month, raw_out)
    cloud = _maybe_cloud_doc(
        url, pat, log_space_id, room, f"monthly-{month}",
        f"{month} · 月度总结（{room}）", markdown,
        f"xy-curator-monthly:{slug_part(room)}:{month}", call_fn,
    )
    if cloud.get("ok"):
        state.setdefault("layers", {})[key] = {
            "source_hash": source_hash,
            "output_hash": _sha(markdown),
            "local_path": str(local_path),
            "cloud_doc_id": cloud.get("doc_id", ""),
            "ran_at": _now_iso(),
        }
        _save_state(project_dir, state)
    return {
        "ok": bool(cloud.get("ok")),
        "skipped": False,
        "layer": "monthly",
        "month": month,
        "source_count": len(weekly_summaries),
        "source_hash": source_hash,
        "output_hash": _sha(markdown),
        "local_path": str(local_path),
        "markdown": markdown,
        "artifacts": artifacts,
        "cloud": cloud,
    }


# ---------------------------------------------------------------------------
# Batch completion barrier: all expected agents done -> summarize once.
# ---------------------------------------------------------------------------

def _batch_dir(project_dir: Path, batch_id: str) -> Path:
    return Path(project_dir) / BATCH_DIR_REL / slug_part(batch_id, "batch")


def create_batch(
    project_dir: Path,
    batch_id: str,
    *,
    room: str,
    day: str = "",
    expected_agents: list[str],
    expected: list[str] | None = None,
) -> dict[str, Any]:
    """Register a batch. `expected` is an alias accepted for callers' convenience."""
    agents = expected_agents if expected_agents is not None else (expected or [])
    agents = sorted({str(a).strip().lower() for a in agents if str(a).strip()})
    bdir = _batch_dir(project_dir, batch_id)
    payload = {
        "batch_id": batch_id,
        "room": room,
        "day": day or _dt.date.today().isoformat(),
        "expected_agents": agents,
        "created_at": _now_iso(),
    }
    _atomic_write(bdir / "batch.json", json.dumps(payload, ensure_ascii=False, indent=2) + "\n")
    return {"ok": True, **payload}


def mark_agent_completed(
    project_dir: Path,
    batch_id: str,
    agent: str,
    *,
    status: str = "done",
    summary: str = "",
    meta: dict[str, Any] | None = None,
) -> dict[str, Any]:
    """Per-agent completion marker (separate file avoids concurrent write races)."""
    bdir = _batch_dir(project_dir, batch_id)
    payload = {
        "agent": agent.strip().lower(),
        "status": status,
        "summary": summary[:400],
        "meta": meta or {},
        "completed_at": _now_iso(),
    }
    _atomic_write(
        bdir / f"done-{slug_part(agent, 'agent')}.json",
        json.dumps(payload, ensure_ascii=False, indent=2) + "\n",
    )
    return {"ok": True, **payload}


def batch_status(project_dir: Path, batch_id: str) -> dict[str, Any]:
    bdir = _batch_dir(project_dir, batch_id)
    batch_file = bdir / "batch.json"
    if not batch_file.is_file():
        return {"ok": False, "error": f"batch not found: {batch_id}"}
    batch = json.loads(batch_file.read_text(encoding="utf-8"))
    expected = sorted({str(a).lower() for a in batch.get("expected_agents") or [] if str(a).strip()})
    done: set[str] = set()
    for p in bdir.glob("done-*.json"):
        try:
            item = json.loads(p.read_text(encoding="utf-8"))
            if str(item.get("status") or "") == "done" and item.get("agent"):
                done.add(str(item["agent"]).lower())
        except Exception:
            pass
    missing = [a for a in expected if a not in done]
    summarized_file = bdir / "summarized.json"
    return {
        "ok": True,
        "batch_id": batch_id,
        "room": batch.get("room", ""),
        "day": batch.get("day", "") or _dt.date.today().isoformat(),
        "expected_agents": expected,
        "done_agents": sorted(done),
        "missing_agents": missing,
        "ready": bool(expected) and not missing,
        "summarized": summarized_file.is_file(),
    }


def maybe_trigger_batch_summary(
    project_dir: Path,
    batch_id: str,
    *,
    complete_fn: Callable[[str], str] | None = None,
    config: dict[str, Any] | None = None,
    url: str = "",
    pat: str = "",
    project_space_id: str = "",
    log_space_id: str = "",
    call_fn: Callable[..., dict[str, Any]] = xk.mcp_call,
    force: bool = False,
) -> dict[str, Any]:
    """If every expected agent in the batch is done, run daily summary at most once."""
    st = batch_status(project_dir, batch_id)
    if not st.get("ok"):
        return st
    if not st.get("ready"):
        return {"ok": True, "triggered": False, "reason": "not all agents completed", **st}
    if st.get("summarized") and not force:
        return {"ok": True, "triggered": False, "reason": "batch already summarized", **st}
    res = summarize_daily(
        project_dir,
        st["room"],
        st["day"],
        complete_fn=complete_fn,
        config=config,
        url=url,
        pat=pat,
        project_space_id=project_space_id,
        log_space_id=log_space_id,
        call_fn=call_fn,
        force=force,
    )
    if res.get("ok"):
        bdir = _batch_dir(project_dir, batch_id)
        _atomic_write(
            bdir / "summarized.json",
            json.dumps({
                "batch_id": batch_id,
                "day": st["day"],
                "summary_output_hash": res.get("output_hash", ""),
                "local_path": res.get("local_path", ""),
                "cloud_doc_id": (res.get("cloud") or {}).get("doc_id", ""),
                "summarized_at": _now_iso(),
            }, ensure_ascii=False, indent=2) + "\n",
        )
    return {"ok": bool(res.get("ok")), "triggered": not res.get("skipped"), "summary": res, **st}


def process_ready_batches(
    project_dir: Path,
    *,
    complete_fn: Callable[[str], str] | None = None,
    config: dict[str, Any] | None = None,
    url: str = "",
    pat: str = "",
    project_space_id: str = "",
    log_space_id: str = "",
    call_fn: Callable[..., dict[str, Any]] = xk.mcp_call,
) -> list[dict[str, Any]]:
    """One-shot watcher pass: trigger every ready, unsummarized local batch."""
    root = Path(project_dir) / BATCH_DIR_REL
    if not root.is_dir():
        return []
    results: list[dict[str, Any]] = []
    for bdir in sorted(p for p in root.iterdir() if p.is_dir()):
        st = batch_status(project_dir, bdir.name)
        if st.get("ready") and not st.get("summarized"):
            results.append(maybe_trigger_batch_summary(
                project_dir, bdir.name, complete_fn=complete_fn, config=config,
                url=url, pat=pat, project_space_id=project_space_id,
                log_space_id=log_space_id, call_fn=call_fn,
            ))
    return results


def main() -> int:
    import argparse

    p = argparse.ArgumentParser(description="XINGYU dedicated Curator / summarizer")
    sub = p.add_subparsers(dest="cmd", required=True)
    for name in ("daily", "weekly", "monthly"):
        sp = sub.add_parser(name)
        sp.add_argument("--dir", default=".")
        sp.add_argument("--room", required=True)
        sp.add_argument("--date", default=argparse.SUPPRESS)
        sp.add_argument("--week", default=argparse.SUPPRESS)
        sp.add_argument("--month", default=argparse.SUPPRESS)
        sp.add_argument("--url", default=os.environ.get("XINGYU_MCP_URL", ""))
        sp.add_argument("--pat", default=os.environ.get("XINGYU_PAT", ""))
        sp.add_argument("--project-space-id", default="")
        sp.add_argument("--log-space-id", default="")
        sp.add_argument("--force", action="store_true")
    args = p.parse_args()

    project_dir = Path(args.dir).resolve()
    common = dict(url=args.url, pat=args.pat, project_space_id=args.project_space_id,
                  log_space_id=args.log_space_id, force=args.force)
    if args.cmd == "daily":
        res = summarize_daily(project_dir, args.room, getattr(args, "date", None), **common)
    elif args.cmd == "weekly":
        res = summarize_weekly(project_dir, args.room, getattr(args, "week", ""), **common)
    else:
        res = summarize_monthly(project_dir, args.room, getattr(args, "month", ""), **common)
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


if __name__ == "__main__":
    raise SystemExit(main())