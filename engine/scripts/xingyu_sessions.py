#!/usr/bin/env python3
"""
XINGYU Unified Session Discovery, Attach & Title Normalizer (xingyu_sessions.py)

Solves two pain points of multi-agent CLI collaboration:
  1. Avoids spawning a brand-new CLI session window every time — discovers existing
     local CLI sessions (claude, codex, agy) for a project directory, supports
     explicit `native_session_id` attach OR automatic topic/tag matching.
  2. Standardizes chaotic AI-generated session titles into one unified format:
        [XY:<room>/<session>] <concise-topic>
     written BOTH to ~/.xingyu/relay-sessions.json AND back to each CLI's native
     session title store (Claude custom-title JSONL, Codex session_index.jsonl,
     Antigravity ConversationService/UpdateConversation).
"""

from __future__ import annotations

import argparse
import glob
import json
import os
import re
import sqlite3
import threading
import time
import urllib.parse
import urllib.request
from collections import Counter
from datetime import datetime, timezone
from pathlib import Path

SESSIONS_PATH = Path.home() / ".xingyu" / "relay-sessions.json"
_REGISTRY_LOCK = threading.Lock()
XY_TITLE_RE = re.compile(r"^\[XY:([^/\]]+)/([^\]]+)\]\s*(.*)$")


def format_unified_title(room: str, session_name: str, topic: str = "", fallback_body: str = "") -> str:
    """Format a standardized War Room session title: [XY:<room>/<session>] <topic>."""
    r = (room or "default").strip()
    s = (session_name or "default").strip()
    raw = (topic or "").strip()
    if raw:
        m = XY_TITLE_RE.match(raw)
        if m:
            raw = m.group(3).strip()
    if not raw and fallback_body:
        first_line = next((ln.strip() for ln in fallback_body.splitlines() if ln.strip()), "")
        first_line = re.sub(r"^[#*\-\s>`]+", "", first_line).strip()
        raw = first_line[:42]
    if not raw:
        raw = s
    raw = re.sub(r"\s+", " ", raw).strip()[:60]
    return f"[XY:{r}/{s}] {raw}"


def parse_xy_title(title: str) -> tuple[str, str, str] | None:
    m = XY_TITLE_RE.match((title or "").strip())
    if not m:
        return None
    return m.group(1).strip(), m.group(2).strip(), m.group(3).strip()


def _norm_path(p: str | Path) -> str:
    if not p:
        return ""
    try:
        return os.path.normcase(os.path.normpath(os.path.abspath(str(p)))).rstrip("\\/")
    except Exception:
        return str(p).lower().rstrip("\\/")


def _is_all_projects(repo_dir: Path | str) -> bool:
    return str(repo_dir or "").strip() in ("", "*", "__all__")


def _cwd_matches_repo(cwd: str, repo_dir: Path) -> bool:
    if _is_all_projects(repo_dir):
        return True
    if not cwd:
        return False
    nc = _norm_path(cwd)
    nr = _norm_path(repo_dir)
    if nc == nr:
        return True
    # Match subdirectories (e.g. desktop/src-tauri) and git worktrees under the repo root
    if nc.startswith(nr + os.sep):
        return True
    return False


# ---------------------------------------------------------------------------
# Unified local registry (~/.xingyu/relay-sessions.json)
# Backward-compatible with legacy {key: "sid"} string values.
# ---------------------------------------------------------------------------

def _load_registry_unlocked() -> dict[str, dict]:
    if not SESSIONS_PATH.exists():
        return {}
    try:
        raw = json.loads(SESSIONS_PATH.read_text(encoding="utf-8"))
    except Exception:
        return {}
    out: dict[str, dict] = {}
    if isinstance(raw, dict):
        for k, v in raw.items():
            if isinstance(v, str) and v.strip():
                out[k] = {"native_session_id": v.strip()}
            elif isinstance(v, dict) and v.get("native_session_id"):
                out[k] = v
    return out


def _save_registry_unlocked(data: dict[str, dict]) -> None:
    SESSIONS_PATH.parent.mkdir(parents=True, exist_ok=True)
    SESSIONS_PATH.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")


def get_session_entry(session_key: str) -> dict | None:
    with _REGISTRY_LOCK:
        return _load_registry_unlocked().get(session_key)


def get_saved_session(session_key: str) -> str | None:
    entry = get_session_entry(session_key)
    return (entry or {}).get("native_session_id") or None


def get_latest_agent_session_id(agent: str) -> str | None:
    """返回指定 CLI 最近一次写入注册表的 native_session_id，用于判断单窗口外部桥接（如 claude-us）是否仍处于同一会话上下文。"""
    target = (agent or "").strip().lower()
    if not target:
        return None
    with _REGISTRY_LOCK:
        data = _load_registry_unlocked()
    latest_ts = ""
    latest_sid: str | None = None
    for entry in data.values():
        if not isinstance(entry, dict):
            continue
        if str(entry.get("agent") or "").strip().lower() != target:
            continue
        sid = str(entry.get("native_session_id") or "").strip()
        if not sid:
            continue
        ts = str(entry.get("updated_at") or entry.get("attached_at") or "")
        if latest_sid is None or ts >= latest_ts:
            latest_ts = ts
            latest_sid = sid
    return latest_sid


def save_session_entry(
    session_key: str,
    native_session_id: str | None,
    *,
    room: str = "",
    session_name: str = "",
    agent: str = "",
    unified_title: str = "",
    original_title: str = "",
    cwd: str = "",
) -> dict | None:
    if not native_session_id:
        return None
    now_iso = datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")
    with _REGISTRY_LOCK:
        data = _load_registry_unlocked()
        prev = data.get(session_key, {})
        entry = {
            "native_session_id": native_session_id,
            "room": room or prev.get("room", ""),
            "session": session_name or prev.get("session", ""),
            "agent": agent or prev.get("agent", ""),
            "unified_title": unified_title or prev.get("unified_title", ""),
            "original_title": original_title or prev.get("original_title", ""),
            "cwd": cwd or prev.get("cwd", ""),
            "attached_at": prev.get("attached_at") or now_iso,
            "updated_at": now_iso,
        }
        data[session_key] = entry
        _save_registry_unlocked(data)
        return entry


# ---------------------------------------------------------------------------
# Local CLI Session Scanners (Claude Code, Codex, Antigravity)
# ---------------------------------------------------------------------------

def _scan_claude_sessions(repo_dir: Path, limit: int = 20) -> list[dict]:
    root = Path.home() / ".claude" / "projects"
    if not root.is_dir():
        return []
    results: list[dict] = []
    files = sorted(
        (Path(p) for p in glob.glob(str(root / "*" / "*.jsonl"))),
        key=lambda p: p.stat().st_mtime,
        reverse=True,
    )
    for fpath in files:
        if len(results) >= limit:
            break
        sid = fpath.stem
        cwd = ""
        custom_title = ""
        ai_title = ""
        first_prompt = ""
        try:
            with fpath.open("r", encoding="utf-8", errors="ignore") as fp:
                for idx, line in enumerate(fp):
                    if not line.strip():
                        continue
                    try:
                        obj = json.loads(line)
                    except json.JSONDecodeError:
                        continue
                    if not cwd and isinstance(obj.get("cwd"), str):
                        cwd = obj["cwd"]
                    if not sid and isinstance(obj.get("sessionId"), str):
                        sid = obj["sessionId"]
                    t = obj.get("type")
                    if t == "custom-title" and isinstance(obj.get("customTitle"), str):
                        custom_title = obj["customTitle"].strip()
                    elif t == "ai-title" and isinstance(obj.get("aiTitle"), str):
                        ai_title = obj["aiTitle"].strip()
                    elif not first_prompt and t == "user":
                        msg = obj.get("message")
                        if isinstance(msg, dict):
                            content = msg.get("content")
                            if isinstance(content, str):
                                first_prompt = content.strip()[:120]
                            elif isinstance(content, list):
                                for part in content:
                                    if isinstance(part, dict) and part.get("type") == "text":
                                        first_prompt = str(part.get("text", "")).strip()[:120]
                                        break
                    # Stop scanning huge transcripts once we have cwd & first prompt,
                    # unless we still want trailing custom-title (checked from tail below).
                    if idx > 80 and cwd and first_prompt:
                        break
            # Check tail of file for the latest custom-title / ai-title record
            size = fpath.stat().st_size
            if size > 0:
                with fpath.open("rb") as bfp:
                    bfp.seek(max(0, size - 16384))
                    tail = bfp.read().decode("utf-8", errors="ignore")
                for line in tail.splitlines():
                    if '"custom-title"' in line or '"ai-title"' in line:
                        try:
                            obj = json.loads(line)
                            if obj.get("type") == "custom-title" and obj.get("customTitle"):
                                custom_title = str(obj["customTitle"]).strip()
                            elif obj.get("type") == "ai-title" and obj.get("aiTitle"):
                                ai_title = str(obj["aiTitle"]).strip()
                        except Exception:
                            pass
        except Exception:
            continue
        if not _cwd_matches_repo(cwd, repo_dir):
            continue
        title = custom_title or ai_title or first_prompt or "(untitled)"
        mtime = datetime.fromtimestamp(fpath.stat().st_mtime, tz=timezone.utc).isoformat().replace("+00:00", "Z")
        results.append({
            "agent": "claude",
            "id": sid,
            "title": title,
            "xy_tagged": bool(parse_xy_title(title)),
            "cwd": cwd,
            "updated_at": mtime,
            "snippet": first_prompt[:120],
        })
    return results


def _load_codex_index() -> dict[str, dict]:
    idx_path = Path.home() / ".codex" / "session_index.jsonl"
    out: dict[str, dict] = {}
    if not idx_path.is_file():
        return out
    try:
        with idx_path.open("r", encoding="utf-8", errors="ignore") as fp:
            for line in fp:
                line = line.strip()
                if not line:
                    continue
                try:
                    obj = json.loads(line)
                    sid = str(obj.get("id") or "").strip()
                    if sid:
                        out[sid] = {
                            "thread_name": str(obj.get("thread_name") or "").strip(),
                            "updated_at": str(obj.get("updated_at") or "").strip(),
                        }
                except json.JSONDecodeError:
                    continue
    except Exception:
        pass
    return out


def _scan_codex_sessions(repo_dir: Path, limit: int = 20) -> list[dict]:
    sdir = Path.home() / ".codex" / "sessions"
    if not sdir.is_dir():
        return []
    index = _load_codex_index()
    files = sorted(
        (Path(p) for p in glob.glob(str(sdir / "**" / "*.jsonl"), recursive=True)),
        key=lambda p: p.stat().st_mtime,
        reverse=True,
    )
    results: list[dict] = []
    seen_ids: set[str] = set()
    for fpath in files:
        if len(results) >= limit:
            break
        sid = ""
        cwd = ""
        snippet = ""
        try:
            with fpath.open("r", encoding="utf-8", errors="ignore") as fp:
                for idx in range(40):
                    line = fp.readline()
                    if not line:
                        break
                    try:
                        obj = json.loads(line)
                    except json.JSONDecodeError:
                        continue
                    t = obj.get("type")
                    payload = obj.get("payload") if isinstance(obj.get("payload"), dict) else {}
                    if t == "session_meta":
                        sid = str(payload.get("id") or payload.get("session_id") or sid).strip()
                        cwd = str(payload.get("cwd") or cwd).strip()
                    elif not snippet and t == "event_msg" and payload.get("type") == "user_message":
                        snippet = str(payload.get("message") or "").strip()[:120]
                    if sid and cwd and snippet:
                        break
        except Exception:
            continue
        if not sid or sid in seen_ids or not _cwd_matches_repo(cwd, repo_dir):
            continue
        seen_ids.add(sid)
        idx_entry = index.get(sid, {})
        title = idx_entry.get("thread_name") or snippet or "(untitled)"
        updated = idx_entry.get("updated_at") or datetime.fromtimestamp(
            fpath.stat().st_mtime, tz=timezone.utc
        ).isoformat().replace("+00:00", "Z")
        results.append({
            "agent": "codex",
            "id": sid,
            "title": title,
            "xy_tagged": bool(parse_xy_title(title)),
            "cwd": cwd,
            "updated_at": updated,
            "snippet": snippet,
        })
    return results


def _agy_api_call(method: str, body: dict) -> dict | None:
    addr = os.environ.get("ANTIGRAVITY_LS_ADDRESS", "").strip()
    csrf = os.environ.get("ANTIGRAVITY_CSRF_TOKEN", "").strip()
    if not addr or not csrf:
        return None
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
        with urllib.request.urlopen(req, timeout=5) as resp:
            return json.loads(resp.read().decode("utf-8", "replace"))
    except Exception:
        return None


def _extract_agy_user_text(content: str) -> str:
    raw = str(content or "")
    m = re.search(r"<USER_REQUEST>\s*([\s\S]*?)\s*</USER_REQUEST>", raw, flags=re.IGNORECASE)
    if m:
        return m.group(1).strip()
    if "<SYSTEM_MESSAGE>" in raw and "<USER_REQUEST>" not in raw:
        return ""
    cleaned = re.sub(r"<ADDITIONAL_METADATA>[\s\S]*?</ADDITIONAL_METADATA>", "", raw, flags=re.IGNORECASE)
    cleaned = re.sub(r"<[^>]+>", " ", cleaned)
    return re.sub(r"\s+", " ", cleaned).strip()


def _extract_agy_cwd(content: str) -> str:
    m = re.search(r"Active Workspaces:\s*[\r\n]+-\s*([^\r\n]+)", str(content or ""))
    if m:
        return m.group(1).strip()
    return ""


def _scan_agy_sessions(repo_dir: Path | None = None, limit: int = 30) -> list[dict]:
    req_body: dict = {"pageSize": limit, "includeArchived": False}
    proj_id = os.environ.get("ANTIGRAVITY_PROJECT_ID", "").strip()
    if proj_id:
        req_body["projectId"] = proj_id
    out: list[dict] = []
    seen_ids: set[str] = set()
    data = _agy_api_call("ListConversations", req_body)
    if data and isinstance(data.get("conversations"), list):
        for c in data["conversations"]:
            cid = str(c.get("id") or "").strip()
            if not cid or cid in seen_ids:
                continue
            seen_ids.add(cid)
            ann = c.get("annotations") or {}
            st = c.get("state") or {}
            title = str(ann.get("title") or st.get("summary") or "(untitled)").strip()
            out.append({
                "agent": "agy",
                "id": cid,
                "title": title,
                "xy_tagged": bool(parse_xy_title(title)),
                "cwd": "",
                "updated_at": str(st.get("updateTime") or ""),
                "snippet": str(st.get("summary") or "")[:120],
            })

    # Always merge disk transcripts (~/.gemini/antigravity/brain/<sid>/.system_generated/logs/transcript.jsonl)
    # so historical Antigravity sessions are visible even when the live API only returns 1 active session.
    brain_root = Path.home() / ".gemini" / "antigravity" / "brain"
    if not brain_root.is_dir():
        return out[:limit]
    candidates: list[tuple[float, Path, Path]] = []
    for d in brain_root.iterdir():
        if not d.is_dir() or d.name == "tempmediaStorage" or d.name in seen_ids:
            continue
        tf = d / ".system_generated" / "logs" / "transcript.jsonl"
        if tf.is_file():
            try:
                candidates.append((tf.stat().st_mtime, d, tf))
            except Exception:
                continue
    candidates.sort(key=lambda x: x[0], reverse=True)
    scan_all = repo_dir is None or _is_all_projects(repo_dir)
    for _mt, d, tf in candidates:
        if len(out) >= limit:
            break
        sid = d.name
        title = ""
        snippet = ""
        cwd = ""
        updated = _mtime_iso(tf)
        msg_count = 0
        try:
            with tf.open("r", encoding="utf-8", errors="ignore") as fp:
                for line in fp:
                    if not line.strip():
                        continue
                    try:
                        obj = json.loads(line)
                    except Exception:
                        continue
                    typ = obj.get("type")
                    if typ == "USER_INPUT":
                        raw = str(obj.get("content") or "")
                        if not cwd:
                            cwd = _extract_agy_cwd(raw)
                        txt = _extract_agy_user_text(raw)
                        if txt:
                            msg_count += 1
                            if not title:
                                first_ln = next((x.strip() for x in txt.splitlines() if x.strip()), "")
                                title = first_ln[:80]
                                snippet = re.sub(r"\s+", " ", txt).strip()[:160]
                        if obj.get("created_at"):
                            updated = str(obj["created_at"])
                    elif typ == "PLANNER_RESPONSE" and str(obj.get("source") or "").upper() == "MODEL":
                        if str(obj.get("content") or "").strip():
                            msg_count += 1
                            if obj.get("created_at"):
                                updated = str(obj["created_at"])
        except Exception:
            continue
        if not scan_all and cwd and not _cwd_matches_repo(cwd, repo_dir):
            continue
        if not scan_all and not cwd:
            continue
        if msg_count == 0 and not title:
            continue
        out.append({
            "agent": "agy",
            "id": sid,
            "title": title or f"Antigravity 会话 {sid[:8]}",
            "xy_tagged": bool(parse_xy_title(title)),
            "cwd": cwd,
            "updated_at": updated,
            "snippet": snippet,
            "message_count": msg_count,
        })
    return out


def _mtime_iso(path: Path) -> str:
    try:
        return datetime.fromtimestamp(path.stat().st_mtime, tz=timezone.utc).isoformat().replace("+00:00", "Z")
    except Exception:
        return datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")


def _clean_prompt_text(text: str) -> str:
    raw = re.sub(r"<system-reminder>.*?</system-reminder>", " ", text or "", flags=re.DOTALL | re.IGNORECASE)
    raw = re.sub(r"<[^>]+>", " ", raw)
    raw = re.sub(r"\s+", " ", raw).strip()
    return raw[:100]


def _scan_grok_sessions(repo_dir: Path, limit: int = 20) -> list[dict]:
    """Grok CLI stores sessions under $GROK_HOME/sessions/<urlencoded-cwd>/<sid>/."""
    grok_home = Path(os.environ.get("GROK_HOME") or (Path.home() / ".grok"))
    root = grok_home / "sessions"
    if not root.is_dir():
        return []
    matched_dirs: list[Path] = []
    scan_all = _is_all_projects(repo_dir)
    for pdir in root.iterdir():
        if not pdir.is_dir():
            continue
        if scan_all:
            matched_dirs.append(pdir)
            continue
        try:
            decoded = urllib.parse.unquote(pdir.name).replace("/", os.sep)
        except Exception:
            decoded = pdir.name
        if _cwd_matches_repo(decoded, repo_dir):
            matched_dirs.append(pdir)
    session_dirs: list[Path] = []
    for pdir in matched_dirs:
        for sdir in pdir.iterdir():
            if not sdir.is_dir():
                continue
            mtime = sdir.stat().st_mtime
            summary = sdir / "summary.json"
            if summary.is_file():
                try:
                    mtime = max(mtime, summary.stat().st_mtime)
                except Exception:
                    pass
            session_dirs.append((mtime, sdir))
    session_dirs.sort(key=lambda x: x[0], reverse=True)
    if scan_all:
        session_dirs = session_dirs[:120]
    results: list[dict] = []
    for _mtime, sdir in session_dirs:
        if len(results) >= limit:
            break
        summary: dict = {}
        sp = sdir / "summary.json"
        if sp.is_file():
            try:
                summary = json.loads(sp.read_text(encoding="utf-8", errors="ignore"))
            except Exception:
                summary = {}
        info = summary.get("info") if isinstance(summary.get("info"), dict) else {}
        cwd = str(info.get("cwd") or summary.get("git_root_dir") or "").strip()
        if not _cwd_matches_repo(cwd, repo_dir):
            continue
        title = str(summary.get("session_summary") or "").strip()
        snippet = ""
        if not title:
            chat = sdir / "chat_history.jsonl"
            if chat.is_file():
                try:
                    with chat.open("r", encoding="utf-8", errors="ignore") as fp:
                        for idx, line in enumerate(fp):
                            if idx > 80:
                                break
                            try:
                                obj = json.loads(line)
                            except json.JSONDecodeError:
                                continue
                            if obj.get("type") != "user":
                                continue
                            content = obj.get("content")
                            pieces: list[str] = []
                            if isinstance(content, str):
                                pieces.append(content)
                            elif isinstance(content, list):
                                for part in content:
                                    if isinstance(part, dict) and part.get("type") == "text":
                                        pieces.append(str(part.get("text") or ""))
                            text = _clean_prompt_text(" ".join(pieces))
                            if text:
                                snippet = text
                                break
                except Exception:
                    pass
        sid = str(info.get("id") or sdir.name).strip()
        title = title or snippet or f"Grok 会话 {sid.replace('-', '')[-8:]}"
        updated = str(summary.get("updated_at") or summary.get("last_active_at") or "").strip() or _mtime_iso(sp if sp.is_file() else sdir)
        results.append({
            "agent": "grok",
            "id": sid,
            "title": title,
            "xy_tagged": bool(parse_xy_title(title)),
            "cwd": cwd,
            "updated_at": updated,
            "snippet": snippet,
            "message_count": int(summary.get("num_messages") or 0),
        })
    return results


def _scan_dsh_sessions(repo_dir: Path, limit: int = 20) -> list[dict]:
    """DeepSeek Harness stores zstd-compressed session event streams under ~/.dsh/sessions."""
    root = Path.home() / ".dsh" / "sessions"
    if not root.is_dir():
        return []
    try:
        import zstandard as zstd  # type: ignore
    except Exception:
        return []
    dirs: list[tuple[float, Path]] = []
    for zpath in glob.glob(str(root / "*" / "*" / "session*.jsonl.zstd")):
        p = Path(zpath)
        try:
            dirs.append((p.stat().st_mtime, p))
        except Exception:
            continue
    dirs.sort(key=lambda x: x[0], reverse=True)
    results: list[dict] = []
    for mtime, zpath in dirs:
        if len(results) >= limit:
            break
        header: dict = {}
        title = ""
        snippet = ""
        last_ts = 0
        msg_count = 0
        try:
            with zpath.open("rb") as raw:
                reader = zstd.ZstdDecompressor().stream_reader(raw)
                buf = b""
                total = 0
                while total < 12_000_000:
                    chunk = reader.read(65536)
                    if not chunk:
                        break
                    total += len(chunk)
                    buf += chunk
                    while b"\n" in buf:
                        line, buf = buf.split(b"\n", 1)
                        if not line.strip():
                            continue
                        try:
                            obj = json.loads(line.decode("utf-8", "ignore"))
                        except Exception:
                            continue
                        if not header and obj.get("type") == "session":
                            header = obj
                            if not _cwd_matches_repo(str(obj.get("cwd") or ""), repo_dir):
                                buf = b""
                                break
                        if isinstance(obj.get("time"), (int, float)):
                            last_ts = max(last_ts, int(obj["time"]))
                        if obj.get("type") in ("user/message", "assistant/message"):
                            data = obj.get("data") if isinstance(obj.get("data"), dict) else {}
                            src = data.get("source") if isinstance(data.get("source"), dict) else {}
                            if src.get("kind") != "user-approval":
                                msg = data.get("message") if isinstance(data.get("message"), dict) else data
                                if _clean_for_display(_content_text(msg.get("content"))).strip():
                                    msg_count += 1
                        if obj.get("type") == "session/title":
                            data = obj.get("data") if isinstance(obj.get("data"), dict) else {}
                            if str(data.get("title") or "").strip():
                                title = str(data["title"]).strip()
                        elif not snippet and obj.get("type") == "user/message":
                            data = obj.get("data") if isinstance(obj.get("data"), dict) else {}
                            content = data.get("content")
                            pieces: list[str] = []
                            if isinstance(content, list):
                                for part in content:
                                    if isinstance(part, dict) and part.get("type") == "text":
                                        pieces.append(str(part.get("text") or ""))
                            elif isinstance(content, str):
                                pieces.append(content)
                            text = _clean_prompt_text(" ".join(pieces))
                            if text and not text.startswith("The user changed"):
                                snippet = text
                    if header and not _cwd_matches_repo(str(header.get("cwd") or ""), repo_dir):
                        break
        except Exception:
            continue
        if not header or not _cwd_matches_repo(str(header.get("cwd") or ""), repo_dir):
            continue
        sid = str(header.get("id") or zpath.parent.name).strip()
        if sid.startswith("session-"):
            sid = sid[len("session-"):]
        updated = _mtime_iso(zpath)
        if last_ts > 0:
            try:
                updated = datetime.fromtimestamp(last_ts / 1000.0, tz=timezone.utc).isoformat().replace("+00:00", "Z")
            except Exception:
                pass
        title = title or snippet or "(untitled)"
        results.append({
            "agent": "dsh",
            "id": sid,
            "title": title,
            "xy_tagged": bool(parse_xy_title(title)),
            "cwd": str(header.get("cwd") or ""),
            "updated_at": updated,
            "snippet": snippet,
            "message_count": msg_count,
        })
    return results


def _scan_opencode_sessions(repo_dir: Path, limit: int = 20) -> list[dict]:
    """OpenCode keeps sessions in SQLite at $XDG_DATA_HOME/opencode/opencode.db."""
    xdg = os.environ.get("XDG_DATA_HOME", "").strip()
    dbs = []
    if xdg:
        dbs.append(Path(xdg) / "opencode" / "opencode.db")
    dbs.append(Path.home() / ".local" / "share" / "opencode" / "opencode.db")
    db = next((p for p in dbs if p.is_file()), None)
    if db is None:
        return []
    results: list[dict] = []
    try:
        con = sqlite3.connect(f"file:{db.as_posix()}?mode=ro", uri=True, timeout=2)
        try:
            rows = con.execute(
                "select id, project_id, directory, title, time_updated from session order by time_updated desc"
            ).fetchall()
            pids: set[str] = set()
            try:
                for pid, directory in con.execute("select project_id, directory from project_directory"):
                    if _cwd_matches_repo(str(directory or ""), repo_dir):
                        pids.add(str(pid))
            except Exception:
                pass
            for sid, pid, directory, title, updated_ms in rows:
                if not _cwd_matches_repo(str(directory or ""), repo_dir) and str(pid) not in pids:
                    continue
                if len(results) >= limit:
                    break
                updated = ""
                try:
                    updated = datetime.fromtimestamp(int(updated_ms) / 1000.0, tz=timezone.utc).isoformat().replace("+00:00", "Z")
                except Exception:
                    updated = _mtime_iso(db)
                t = str(title or "").strip() or "(untitled)"
                try:
                    msg_count = int(con.execute("select count(*) from message where session_id = ?", (str(sid),)).fetchone()[0])
                except Exception:
                    msg_count = 0
                snippet = ""
                try:
                    row = con.execute(
                        "select p.data from part p join message m on p.message_id = m.id "
                        "where p.session_id = ? and json_extract(m.data, '$.role') = 'user' "
                        "and json_extract(p.data, '$.type') = 'text' order by p.time_created asc limit 1",
                        (str(sid),),
                    ).fetchone()
                    if row and isinstance(row[0], str):
                        try:
                            snippet = _clean_prompt_text(str(json.loads(row[0]).get("text") or ""))
                        except Exception:
                            snippet = _clean_prompt_text(str(row[0]))
                except Exception:
                    pass
                results.append({
                    "agent": "opencode",
                    "id": str(sid),
                    "title": t,
                    "xy_tagged": bool(parse_xy_title(t)),
                    "cwd": str(directory or ""),
                    "updated_at": updated,
                    "snippet": snippet,
                    "message_count": msg_count,
                })
        finally:
            con.close()
    except Exception:
        return []
    return results


CLAUDE_ZH_CACHE_DB = Path(os.environ.get("CLAUDE_ZH_CACHE_DB") or r"D:\dev\wsl\claude\mirror-ui\session-cache.db")


def _ms_to_iso_utc(val) -> str:
    try:
        ms = float(val)
        if ms <= 0:
            return ""
        if ms > 1e12:
            ms /= 1000.0
        return datetime.fromtimestamp(ms, tz=timezone.utc).isoformat().replace("+00:00", "Z")
    except Exception:
        return ""


def _extract_claude_zh_msg_text(m: dict) -> str:
    if not isinstance(m, dict):
        return ""
    zh = str(m.get("zhText") or "").strip()
    if zh:
        return _clean_for_display(zh)
    blks = m.get("blocks")
    if isinstance(blks, list) and blks:
        parts: list[str] = []
        for b in blks:
            if not isinstance(b, dict):
                continue
            txt = str(b.get("zhBody") or b.get("body") or "").strip()
            if txt:
                parts.append(txt)
        if parts:
            return _clean_for_display("\n\n".join(parts))
    en = str(m.get("enText") or m.get("rawEn") or "").strip()
    return _clean_for_display(en)


def _scan_claude_zh_sessions(repo_dir: Path, limit: int = 30) -> list[dict]:
    """Read local Claude ZH (:99 Desktop mirror) cached sessions without mutating the DB."""
    if not _is_all_projects(repo_dir):
        return []
    db = CLAUDE_ZH_CACHE_DB
    if not db.is_file():
        return []
    results: list[dict] = []
    con = None
    try:
        try:
            con = sqlite3.connect(f"file:{db.as_posix()}?mode=ro", uri=True, timeout=2)
        except sqlite3.Error:
            con = sqlite3.connect(str(db), timeout=2)
        title_map: dict[str, str] = {}
        try:
            for raw_t, zh_t in con.execute("SELECT raw_title, zh_title FROM session_title_translations"):
                if raw_t and zh_t:
                    title_map[str(raw_t).strip()] = str(zh_t).strip()
        except sqlite3.Error:
            pass
        rows = con.execute(
            "SELECT uuid, saved_at, data FROM session_history ORDER BY saved_at DESC LIMIT ?",
            (max(1, min(int(limit), 100)),),
        ).fetchall()
        for sid, saved_at, raw_json in rows:
            sid_s = str(sid or "").strip()
            if not sid_s:
                continue
            try:
                obj = json.loads(raw_json) if isinstance(raw_json, str) else {}
            except Exception:
                obj = {}
            if not isinstance(obj, dict):
                obj = {}
            raw_name = str(obj.get("name") or "").strip()
            title = str(obj.get("nameZh") or "").strip() or title_map.get(raw_name, "") or raw_name or f"Claude ZH 会话 {sid_s[-8:]}"
            msgs = obj.get("messages") if isinstance(obj.get("messages"), list) else []
            snippet = ""
            for m in msgs:
                if isinstance(m, dict) and str(m.get("role") or "").lower() == "user":
                    t = _extract_claude_zh_msg_text(m)
                    if t:
                        snippet = _clean_prompt_text(t)
                        break
            updated = _ms_to_iso_utc(saved_at) or str(obj.get("updated_at") or "") or _mtime_iso(db)
            results.append({
                "agent": "claude-zh",
                "id": sid_s,
                "title": title,
                "xy_tagged": bool(parse_xy_title(title)),
                "cwd": "",
                "storage_path": str(db),
                "updated_at": updated,
                "snippet": snippet,
                "message_count": int(obj.get("message_count") or len(msgs)),
            })
    except Exception:
        return []
    finally:
        if con is not None:
            con.close()
    return results


def _detail_claude_zh(sid: str, repo_dir: Path, full: bool = False) -> dict:
    db = CLAUDE_ZH_CACHE_DB
    if not db.is_file():
        return {"error": f"未找到 Claude ZH 会话库：{db}"}
    con = None
    try:
        try:
            con = sqlite3.connect(f"file:{db.as_posix()}?mode=ro", uri=True, timeout=2)
        except sqlite3.Error:
            con = sqlite3.connect(str(db), timeout=2)
        row = con.execute("SELECT saved_at, data FROM session_history WHERE uuid = ?", (sid,)).fetchone()
        if not row:
            return {"error": f"未找到 Claude ZH 会话：{sid}"}
        saved_at, raw_json = row
        obj = json.loads(raw_json) if isinstance(raw_json, str) else {}
        if not isinstance(obj, dict):
            obj = {}
        raw_name = str(obj.get("name") or "").strip()
        title = str(obj.get("nameZh") or "").strip()
        if not title and raw_name:
            try:
                trow = con.execute("SELECT zh_title FROM session_title_translations WHERE raw_title = ? LIMIT 1", (raw_name,)).fetchone()
                if trow and trow[0]:
                    title = str(trow[0]).strip()
            except sqlite3.Error:
                pass
        title = title or raw_name or f"Claude ZH 会话 {sid[-8:]}"
        messages: list[dict] = []
        for m in (obj.get("messages") or []):
            if not isinstance(m, dict):
                continue
            role = str(m.get("role") or "").lower()
            if role not in ("user", "assistant"):
                continue
            txt = _extract_claude_zh_msg_text(m)
            if txt:
                messages.append({"role": role, "text": txt, "time": _ms_to_iso_utc(m.get("ts"))})
        res = _detail_result("claude-zh", sid, title, "", str(db), messages, int(obj.get("message_count") or len(messages)), full=full)
        if not res.get("updated_at"):
            res["updated_at"] = _ms_to_iso_utc(saved_at)
        return res
    except Exception as e:
        return {"error": f"读取 Claude ZH 会话失败：{e}"}
    finally:
        if con is not None:
            con.close()


SESSION_SCAN_AGENTS = ["claude", "claude-zh", "codex", "grok", "agy", "dsh", "opencode"]


def summarize_project_sessions(repo_dir: Path, limit: int = 300) -> dict:
    """Return per-directory recognized session counts by agent + all recent sessions."""
    items = discover_sessions(repo_dir, agents=SESSION_SCAN_AGENTS, limit=limit)
    counts = Counter(str(s.get("agent") or "") for s in items)
    agents = [
        {"agent": a, "count": c}
        for a, c in sorted(counts.items(), key=lambda kv: (-kv[1], kv[0]))
        if a
    ]
    sessions = [
        {
            "agent": str(s.get("agent") or ""),
            "id": str(s.get("id") or ""),
            "title": str(s.get("title") or "(untitled)"),
            "updated_at": str(s.get("updated_at") or ""),
            "snippet": str(s.get("snippet") or ""),
            "message_count": int(s.get("message_count") or 0),
        }
        for s in items[:limit]
    ]
    return {"count": len(items), "agents": agents, "sessions": sessions}


# ---------------------------------------------------------------------------
# Session detail reader (for the session browser panel)
# ---------------------------------------------------------------------------

RESUME_COMMANDS = {
    "claude": "claude --resume {id}",
    "codex": "codex resume --no-daemon {id}",
    "grok": "grok --resume {id}",
    "opencode": "opencode --session {id}",
}


def _content_text(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        parts: list[str] = []
        for p in content:
            if isinstance(p, str):
                parts.append(p)
            elif isinstance(p, dict) and p.get("type") in ("text", "input_text", "output_text"):
                txt = p.get("text")
                if isinstance(txt, str) and txt:
                    parts.append(txt)
        return "\n".join(parts)
    return ""


def _clean_for_display(text: str) -> str:
    raw = re.sub(r"<system-reminder>.*?</system-reminder>", "", text or "", flags=re.DOTALL | re.IGNORECASE)
    raw = raw.strip()
    if len(raw) > 8000:
        raw = raw[:8000].rstrip() + "…"
    return raw


def _detail_result(agent: str, sid: str, title: str, cwd: str, storage_path: str, messages: list[dict], count: int | None = None, full: bool = False) -> dict:
    total = count if count is not None else len(messages)
    recent = messages if full else messages[-80:]
    first_user = next((m["text"] for m in messages if m.get("role") == "user" and m.get("text")), "")
    first_line = first_user.splitlines()[0][:90] if first_user else ""
    final_title = (title or "").strip() or first_line or f"{agent} 会话 {sid[-8:]}"
    updated = ""
    for m in reversed(messages):
        if m.get("time"):
            updated = str(m["time"])
            break
    created = str(messages[0].get("time") or "") if messages else ""
    pat = RESUME_COMMANDS.get(agent)
    return {
        "agent": agent,
        "id": sid,
        "title": final_title,
        "cwd": cwd,
        "created_at": created,
        "updated_at": updated,
        "message_count": total,
        "storage_path": storage_path,
        "messages": recent,
        "truncated": (not full) and total > len(recent),
        "resume_command": pat.format(id=sid) if pat else "",
    }


def _detail_claude(sid: str, repo_dir: Path, full: bool = False) -> dict:
    root = Path.home() / ".claude" / "projects"
    matches = list(root.glob(f"*/{sid}.jsonl")) if root.is_dir() else []
    if not matches:
        return {"error": f"未找到 Claude 会话文件：{sid}"}
    fpath = matches[0]
    messages: list[dict] = []
    title = ""
    cwd = str(repo_dir)
    for line in fpath.read_text(encoding="utf-8", errors="ignore").splitlines():
        if not line.strip():
            continue
        try:
            obj = json.loads(line)
        except Exception:
            continue
        if isinstance(obj.get("cwd"), str) and obj["cwd"]:
            cwd = obj["cwd"]
        t = obj.get("type")
        if t == "custom-title" and obj.get("customTitle"):
            title = str(obj["customTitle"]).strip()
        elif t == "ai-title" and obj.get("aiTitle"):
            title = str(obj["aiTitle"]).strip()
        elif t in ("user", "assistant"):
            msg = obj.get("message") if isinstance(obj.get("message"), dict) else {}
            text = _clean_for_display(_content_text(msg.get("content")))
            if text:
                messages.append({"role": t, "text": text, "time": str(obj.get("timestamp") or "")})
    return _detail_result("claude", sid, title, cwd, str(fpath), messages, full=full)


def _detail_codex(sid: str, repo_dir: Path, full: bool = False) -> dict:
    sdir = Path.home() / ".codex" / "sessions"
    target = None
    cwd = str(repo_dir)
    if sdir.is_dir():
        for p in sorted(sdir.glob("**/*.jsonl"), key=lambda x: x.stat().st_mtime, reverse=True):
            try:
                with p.open("r", encoding="utf-8", errors="ignore") as fp:
                    first = fp.readline()
                o = json.loads(first)
                payload = o.get("payload") if isinstance(o.get("payload"), dict) else {}
                if o.get("type") == "session_meta" and str(payload.get("id") or "") == sid:
                    target = p
                    cwd = str(payload.get("cwd") or cwd)
                    break
            except Exception:
                continue
    if target is None:
        return {"error": f"未找到 Codex 会话文件：{sid}"}
    messages: list[dict] = []
    for line in target.read_text(encoding="utf-8", errors="ignore").splitlines():
        if not line.strip():
            continue
        try:
            obj = json.loads(line)
        except Exception:
            continue
        if obj.get("type") != "response_item":
            continue
        payload = obj.get("payload") if isinstance(obj.get("payload"), dict) else {}
        if payload.get("type") != "message":
            continue
        role = str(payload.get("role") or "")
        if role not in ("user", "assistant"):
            continue
        text = _clean_for_display(_content_text(payload.get("content")))
        if text and role == "user" and (
            text.startswith("# AGENTS.md instructions")
            or text.startswith("<environment_context>")
            or text.startswith("<user_instructions>")
            or text.startswith("<permissions instructions>")
            or text.startswith("<turn_aborted>")
        ):
            continue
        if text:
            messages.append({"role": role, "text": text, "time": str(obj.get("timestamp") or "")})
    idx_entry = _load_codex_index().get(sid, {})
    return _detail_result("codex", sid, str(idx_entry.get("thread_name") or ""), cwd, str(target), messages, full=full)


def _detail_grok(sid: str, repo_dir: Path, full: bool = False) -> dict:
    grok_home = Path(os.environ.get("GROK_HOME") or (Path.home() / ".grok"))
    root = grok_home / "sessions"
    sdir = None
    cwd = str(repo_dir)
    title = ""
    if root.is_dir():
        for pdir in root.iterdir():
            if not pdir.is_dir():
                continue
            cand = pdir / sid
            if cand.is_dir():
                sdir = cand
                try:
                    cwd = urllib.parse.unquote(pdir.name).replace("/", os.sep)
                except Exception:
                    pass
                break
    if sdir is None:
        return {"error": f"未找到 Grok 会话目录：{sid}"}
    sp = sdir / "summary.json"
    summary: dict = {}
    if sp.is_file():
        try:
            summary = json.loads(sp.read_text(encoding="utf-8", errors="ignore"))
        except Exception:
            summary = {}
    info = summary.get("info") if isinstance(summary.get("info"), dict) else {}
    title = str(summary.get("session_summary") or "").strip()
    cwd = str(info.get("cwd") or cwd)
    messages: list[dict] = []
    chat = sdir / "chat_history.jsonl"
    if chat.is_file():
        for line in chat.read_text(encoding="utf-8", errors="ignore").splitlines():
            if not line.strip():
                continue
            try:
                obj = json.loads(line)
            except Exception:
                continue
            if obj.get("synthetic_reason") == "system_reminder":
                continue
            t = str(obj.get("type") or "")
            if t not in ("user", "assistant"):
                continue
            text = _clean_for_display(_content_text(obj.get("content")))
            if text:
                messages.append({"role": t, "text": text, "time": str(obj.get("timestamp") or "")})
    return _detail_result("grok", sid, title, cwd, str(sdir), messages, int(summary.get("num_messages") or len(messages)), full=full)


def _detail_dsh(sid: str, repo_dir: Path, full: bool = False) -> dict:
    try:
        import zstandard as zstd  # type: ignore
    except Exception:
        return {"error": "当前 Python 缺少 zstandard，无法读取 DSH 压缩会话"}
    root = Path.home() / ".dsh" / "sessions"
    zpath = None
    if root.is_dir():
        for cand in glob.glob(str(root / "*" / f"*{sid}*" / "*.jsonl.zstd")):
            zpath = Path(cand)
            break
    if zpath is None:
        return {"error": f"未找到 DSH 会话文件：{sid}"}
    header: dict = {}
    cwd = str(repo_dir)
    title = ""
    messages: list[dict] = []
    try:
        with zpath.open("rb") as raw:
            reader = zstd.ZstdDecompressor().stream_reader(raw)
            buf = b""
            while True:
                chunk = reader.read(131072)
                if not chunk:
                    break
                buf += chunk
                while b"\n" in buf:
                    line, buf = buf.split(b"\n", 1)
                    if not line.strip():
                        continue
                    try:
                        obj = json.loads(line.decode("utf-8", "ignore"))
                    except Exception:
                        continue
                    t = obj.get("type")
                    if t == "session" and not header:
                        header = obj
                        cwd = str(obj.get("cwd") or cwd)
                    elif t == "session/title":
                        data = obj.get("data") if isinstance(obj.get("data"), dict) else {}
                        if data.get("title"):
                            title = str(data["title"]).strip()
                    elif t in ("user/message", "assistant/message"):
                        data = obj.get("data") if isinstance(obj.get("data"), dict) else {}
                        src = data.get("source") if isinstance(data.get("source"), dict) else {}
                        if src.get("kind") == "user-approval":
                            continue
                        msg = data.get("message") if isinstance(data.get("message"), dict) else data
                        text = _clean_for_display(_content_text(msg.get("content")))
                        if text:
                            ts = ""
                            if isinstance(obj.get("time"), (int, float)):
                                try:
                                    ts = datetime.fromtimestamp(obj["time"] / 1000.0, tz=timezone.utc).isoformat().replace("+00:00", "Z")
                                except Exception:
                                    pass
                            role = "user" if t == "user/message" else "assistant"
                            messages.append({"role": role, "text": text, "time": ts})
    except Exception as e:
        return {"error": f"读取 DSH 会话失败：{e}"}
    return _detail_result("dsh", sid, title, cwd, str(zpath), messages, full=full)


def _detail_opencode(sid: str, repo_dir: Path, full: bool = False) -> dict:
    xdg = os.environ.get("XDG_DATA_HOME", "").strip()
    dbs = []
    if xdg:
        dbs.append(Path(xdg) / "opencode" / "opencode.db")
    dbs.append(Path.home() / ".local" / "share" / "opencode" / "opencode.db")
    db = next((p for p in dbs if p.is_file()), None)
    if db is None:
        return {"error": "未找到 OpenCode 本地数据库"}
    messages: list[dict] = []
    title = ""
    cwd = str(repo_dir)
    count = 0
    try:
        con = sqlite3.connect(f"file:{db.as_posix()}?mode=ro", uri=True, timeout=2)
        try:
            row = con.execute("select title, directory from session where id = ?", (sid,)).fetchone()
            if row:
                title = str(row[0] or "")
                cwd = str(row[1] or cwd)
            count = int(con.execute("select count(*) from message where session_id = ?", (sid,)).fetchone()[0])
            rows = con.execute(
                "select id, data, time_created from message where session_id = ? order by time_created asc, rowid asc",
                (sid,),
            ).fetchall()
            for mid, mdata, created_ms in rows:
                try:
                    mobj = json.loads(mdata) if isinstance(mdata, str) else {}
                except Exception:
                    mobj = {}
                role = str(mobj.get("role") or "")
                if role not in ("user", "assistant"):
                    continue
                parts = con.execute(
                    "select data from part where session_id = ? and message_id = ? order by time_created asc, rowid asc",
                    (sid, mid),
                ).fetchall()
                texts: list[str] = []
                for (pdata,) in parts:
                    try:
                        pobj = json.loads(pdata) if isinstance(pdata, str) else {}
                    except Exception:
                        pobj = {}
                    if pobj.get("type") == "text" and isinstance(pobj.get("text"), str):
                        texts.append(pobj["text"])
                text = _clean_for_display("\n".join(texts))
                if not text:
                    continue
                ts = ""
                try:
                    ts = datetime.fromtimestamp(int(created_ms) / 1000.0, tz=timezone.utc).isoformat().replace("+00:00", "Z")
                except Exception:
                    pass
                messages.append({"role": role, "text": text, "time": ts})
        finally:
            con.close()
    except Exception as e:
        return {"error": f"读取 OpenCode 会话失败：{e}"}
    return _detail_result("opencode", sid, title, cwd, str(db), messages, count, full=full)


def _detail_agy(sid: str, repo_dir: Path, full: bool = False) -> dict:
    tf = Path.home() / ".gemini" / "antigravity" / "brain" / sid / ".system_generated" / "logs" / "transcript.jsonl"
    if not tf.is_file():
        return {"error": f"未找到 Antigravity 会话记录：{sid}"}
    messages: list[dict] = []
    title = ""
    cwd = "" if _is_all_projects(repo_dir) else str(repo_dir)
    try:
        for line in tf.read_text(encoding="utf-8", errors="ignore").splitlines():
            if not line.strip():
                continue
            try:
                obj = json.loads(line)
            except Exception:
                continue
            typ = obj.get("type")
            ts = str(obj.get("created_at") or "")
            if typ == "USER_INPUT":
                raw = str(obj.get("content") or "")
                if not cwd:
                    cwd = _extract_agy_cwd(raw)
                txt = _clean_for_display(_extract_agy_user_text(raw))
                if txt:
                    if not title:
                        title = next((x.strip() for x in txt.splitlines() if x.strip()), "")[:80]
                    messages.append({"role": "user", "text": txt, "time": ts})
            elif typ == "PLANNER_RESPONSE" and str(obj.get("source") or "").upper() == "MODEL":
                txt = _clean_for_display(str(obj.get("content") or ""))
                if txt:
                    messages.append({"role": "assistant", "text": txt, "time": ts})
    except Exception as e:
        return {"error": f"读取 Antigravity 会话失败：{e}"}
    return _detail_result("agy", sid, title, cwd, str(tf), messages, full=full)


def read_session_detail(agent: str, sid: str, repo_dir: Path, full: bool = False) -> dict:
    a = (agent or "").strip().lower()
    sid = (sid or "").strip()
    if not sid:
        return {"error": "缺少会话 ID"}
    try:
        if a == "claude":
            return _detail_claude(sid, repo_dir, full=full)
        if a in ("claude-zh", "claude-us"):
            return _detail_claude_zh(sid, repo_dir, full=full)
        if a == "codex":
            return _detail_codex(sid, repo_dir, full=full)
        if a == "grok":
            return _detail_grok(sid, repo_dir, full=full)
        if a == "agy":
            return _detail_agy(sid, repo_dir, full=full)
        if a == "dsh":
            return _detail_dsh(sid, repo_dir, full=full)
        if a == "opencode":
            return _detail_opencode(sid, repo_dir, full=full)
    except Exception as e:
        return {"error": f"读取会话详情失败：{e}"}
    return {"error": f"暂不支持读取 {a} 会话详情"}


def discover_sessions(repo_dir: Path, agents: list[str] | None = None, limit: int = 15) -> list[dict]:
    """Discover existing local CLI sessions associated with repo_dir."""
    wanted = {a.strip().lower() for a in (agents or ["claude", "codex", "agy"]) if a.strip()}
    found: list[dict] = []
    if "claude" in wanted:
        found.extend(_scan_claude_sessions(repo_dir, limit=limit))
    if "claude-zh" in wanted or "claude-us" in wanted:
        found.extend(_scan_claude_zh_sessions(repo_dir, limit=min(limit, 40)))
    if "codex" in wanted:
        found.extend(_scan_codex_sessions(repo_dir, limit=limit))
    if "grok" in wanted:
        found.extend(_scan_grok_sessions(repo_dir, limit=limit))
    if "dsh" in wanted:
        found.extend(_scan_dsh_sessions(repo_dir, limit=limit))
    if "opencode" in wanted:
        found.extend(_scan_opencode_sessions(repo_dir, limit=limit))
    if "agy" in wanted:
        found.extend(_scan_agy_sessions(repo_dir, limit=min(limit, 40)))

    # Overlay any unified titles from ~/.xingyu/relay-sessions.json
    with _REGISTRY_LOCK:
        reg = _load_registry_unlocked()
    by_sid = {
        (v.get("agent", ""), v.get("native_session_id", "")): v
        for v in reg.values()
        if isinstance(v, dict)
    }
    for item in found:
        meta = by_sid.get((item["agent"], item["id"]))
        if meta and meta.get("unified_title") and not item["xy_tagged"]:
            item["title"] = meta["unified_title"]
            item["xy_tagged"] = True
            item["room"] = meta.get("room", "")
            item["session"] = meta.get("session", "")

    found.sort(key=lambda x: x.get("updated_at") or "", reverse=True)
    return found[:limit]


# ---------------------------------------------------------------------------
# Native Title Renaming (Safe, Append-Only / Official API)
# ---------------------------------------------------------------------------

def rename_native_session(agent: str, native_session_id: str, unified_title: str, room: str = "") -> tuple[bool, str]:
    """Rename a session in the native CLI's own store so the user sees the unified title everywhere."""
    a = agent.strip().lower()
    sid = (native_session_id or "").strip()
    if not sid or not unified_title.strip():
        return False, "missing session_id or title"

    if a == "claude":
        if re.search(r"[\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\u3000-\u303f\uff01-\uff5e]", unified_title):
            return False, "skipped Chinese custom-title for claude (english-only policy)"
        root = Path.home() / ".claude" / "projects"
        matches = glob.glob(str(root / "*" / f"{sid}.jsonl")) if root.is_dir() else []
        if not matches:
            return False, "claude jsonl not found yet (will apply via --name on next run)"
        record = json.dumps(
            {"type": "custom-title", "customTitle": unified_title, "sessionId": sid},
            ensure_ascii=False,
        )
        try:
            with open(matches[0], "a", encoding="utf-8") as fp:
                fp.write("\n" + record + "\n")
            return True, f"claude custom-title appended to {Path(matches[0]).name}"
        except Exception as exc:
            return False, f"claude rename error: {exc}"

    if a == "codex":
        idx_path = Path.home() / ".codex" / "session_index.jsonl"
        idx_path.parent.mkdir(parents=True, exist_ok=True)
        now_iso = datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")
        record = json.dumps(
            {"id": sid, "thread_name": unified_title, "updated_at": now_iso},
            ensure_ascii=False,
        )
        try:
            with idx_path.open("a", encoding="utf-8") as fp:
                fp.write(record + "\n")
            return True, "codex session_index.jsonl updated"
        except Exception as exc:
            return False, f"codex rename error: {exc}"

    if a == "agy":
        tags = ["xingyu"] + ([room] if room else [])
        res = _agy_api_call(
            "UpdateConversation",
            {"conversationId": sid, "annotations": {"title": unified_title, "tags": tags}},
        )
        if res is not None:
            return True, "agy ConversationService/UpdateConversation updated"
        return False, "agy ConversationService env not present (title stored in XINGYU registry)"

    return False, f"{a} has no local title store (title stored in XINGYU registry)"


# ---------------------------------------------------------------------------
# Auto-Matching & Attachment Workflow
# ---------------------------------------------------------------------------

def _tokenize(text: str) -> set[str]:
    low = (text or "").lower()
    tokens: set[str] = set(re.findall(r"[a-z0-9_]{2,}", low))
    # Chinese character bigrams + single Hanzi for CJK topic matching
    cjk_runs = re.findall(r"[\u4e00-\u9fff]+", low)
    for run in cjk_runs:
        if len(run) == 1:
            tokens.add(run)
        else:
            for i in range(len(run) - 1):
                tokens.add(run[i : i + 2])
    return tokens


def match_existing_session(
    repo_dir: Path,
    agent: str,
    room: str,
    session_name: str,
    query_text: str = "",
) -> tuple[dict | None, str]:
    """
    Find an existing local CLI session to attach to (room, session_name, agent):
      1. Exact [XY:<room>/<session>] tag match (highest confidence, automatic).
      2. Keyword/topic overlap match against existing session titles & snippets.
    """
    candidates = discover_sessions(repo_dir, agents=[agent], limit=30)
    if not candidates:
        return None, "no_local_sessions"

    # Priority 1: Exact [XY:<room>/<session>] unified tag match
    for c in candidates:
        parsed = parse_xy_title(c.get("title", ""))
        if parsed and parsed[0].lower() == room.lower() and parsed[1].lower() == session_name.lower():
            return c, "exact_xy_tag"

    # Priority 2: Topic/keyword overlap on untagged sessions
    q_tokens = _tokenize(f"{session_name} {query_text}")
    if not q_tokens:
        return None, "empty_query"

    scored: list[tuple[float, dict]] = []
    for c in candidates:
        # Don't steal a session already tagged for a DIFFERENT (room/session)
        parsed = parse_xy_title(c.get("title", ""))
        if parsed and (parsed[0].lower() != room.lower() or parsed[1].lower() != session_name.lower()):
            continue
        c_tokens = _tokenize(f"{c.get('title', '')} {c.get('snippet', '')}")
        if not c_tokens:
            continue
        overlap = len(q_tokens & c_tokens)
        if overlap == 0:
            continue
        score = overlap / max(1, min(len(q_tokens), len(c_tokens)))
        scored.append((score, c))

    if not scored:
        return None, "no_topic_match"

    scored.sort(key=lambda x: x[0], reverse=True)
    best_score, best = scored[0]
    second_score = scored[1][0] if len(scored) > 1 else 0.0
    if best_score >= 0.30 and (best_score >= second_score + 0.10 or best_score >= 0.60):
        return best, f"topic_match(score={best_score:.2f})"
    return None, f"ambiguous_or_low_score(best={best_score:.2f})"


def resolve_session_for_dispatch(
    *,
    room: str,
    session_name: str,
    agent: str,
    repo_dir: Path,
    explicit_native_id: str = "",
    session_title: str = "",
    auto_attach: bool = False,
    task_body: str = "",
) -> dict:
    """
    Resolve which native CLI session_id to use for a War Room dispatch,
    and normalize its title into [XY:<room>/<session>] <topic>.
    """
    skey = f"{room}:{session_name}:{agent}"
    unified_title = format_unified_title(room, session_name, session_title, task_body)

    # 1. Explicit native_session_id attach
    if explicit_native_id.strip():
        sid = explicit_native_id.strip()
        renamed, rename_note = rename_native_session(agent, sid, unified_title, room=room)
        save_session_entry(
            skey,
            sid,
            room=room,
            session_name=session_name,
            agent=agent,
            unified_title=unified_title,
            cwd=str(repo_dir),
        )
        return {
            "native_session_id": sid,
            "unified_title": unified_title,
            "resolution": "explicit_attach",
            "renamed": renamed,
            "rename_note": rename_note,
        }

    # 2. Existing binding in ~/.xingyu/relay-sessions.json
    existing = get_session_entry(skey)
    if existing and existing.get("native_session_id"):
        sid = existing["native_session_id"]
        final_title = unified_title if session_title.strip() else (existing.get("unified_title") or unified_title)
        renamed, rename_note = (False, "kept_existing_title")
        if session_title.strip() and final_title != existing.get("unified_title"):
            renamed, rename_note = rename_native_session(agent, sid, final_title, room=room)
            save_session_entry(skey, sid, room=room, session_name=session_name, agent=agent, unified_title=final_title, cwd=str(repo_dir))
        return {
            "native_session_id": sid,
            "unified_title": final_title,
            "resolution": "registry_reuse",
            "renamed": renamed,
            "rename_note": rename_note,
        }

    # 3. Auto-discover by exact [XY:<room>/<session>] tag (always) or topic match (when auto_attach=True)
    matched, reason = match_existing_session(
        repo_dir,
        agent,
        room,
        session_name,
        query_text=f"{session_title} {task_body[:200]}" if auto_attach else "",
    )
    if matched and (reason == "exact_xy_tag" or auto_attach):
        sid = matched["id"]
        orig_title = matched.get("title", "")
        renamed, rename_note = rename_native_session(agent, sid, unified_title, room=room)
        save_session_entry(
            skey,
            sid,
            room=room,
            session_name=session_name,
            agent=agent,
            unified_title=unified_title,
            original_title=orig_title,
            cwd=str(repo_dir),
        )
        return {
            "native_session_id": sid,
            "unified_title": unified_title,
            "original_title": orig_title,
            "resolution": f"auto_attach:{reason}",
            "renamed": renamed,
            "rename_note": rename_note,
        }

    # 4. Brand-new session (relay will capture the returned session_id and rename it immediately after turn 1)
    return {
        "native_session_id": None,
        "unified_title": unified_title,
        "resolution": "new_session",
        "renamed": False,
        "rename_note": "will_rename_after_first_turn",
    }


def compact_sessions_for_heartbeat(repo_dir: Path, agents: list[str], limit: int = 10) -> list[dict]:
    """Return a slim, token-friendly list of local CLI sessions for War Room heartbeat metadata."""
    sessions = discover_sessions(repo_dir, agents=agents, limit=limit)
    return [
        {
            "agent": s["agent"],
            "id": s["id"],
            "title": s["title"][:80],
            "xy_tagged": s["xy_tagged"],
            "updated_at": s["updated_at"],
        }
        for s in sessions
    ]


# ---------------------------------------------------------------------------
# Standalone CLI for manual inspection / attach / rename
# ---------------------------------------------------------------------------

def main() -> int:
    p = argparse.ArgumentParser(description="XINGYU Local CLI Session Discovery, Attach & Unified Renamer")
    sub = p.add_subparsers(dest="cmd", required=True)

    p_list = sub.add_parser("list", help="List existing local CLI sessions for a project directory")
    p_list.add_argument("--dir", default=".", help="Project directory")
    p_list.add_argument("--agents", default="claude,codex,agy", help="Comma-separated agents to scan")
    p_list.add_argument("--limit", type=int, default=20)

    p_att = sub.add_parser("attach", help="Attach a specific native session_id to a War Room & unify its title")
    p_att.add_argument("--room", required=True)
    p_att.add_argument("--session", default="default")
    p_att.add_argument("--agent", required=True, choices=["claude", "claude-us", "codex", "agy", "grok", "gemini"])
    p_att.add_argument("--id", required=True, dest="native_id")
    p_att.add_argument("--title", default="", help="Concise topic for [XY:<room>/<session>] <title>")
    p_att.add_argument("--dir", default=".")

    p_auto = sub.add_parser("auto-attach", help="Auto-find a matching local session, attach it & unify its title")
    p_auto.add_argument("--room", required=True)
    p_auto.add_argument("--session", required=True)
    p_auto.add_argument("--agent", required=True, choices=["claude", "codex", "agy"])
    p_auto.add_argument("--query", default="", help="Keywords to match against existing titles/snippets")
    p_auto.add_argument("--title", default="", help="Concise unified title after joining")
    p_auto.add_argument("--dir", default=".")

    args = p.parse_args()
    repo_dir = Path(args.dir).resolve()

    if args.cmd == "list":
        agents = [a.strip().lower() for a in args.agents.split(",") if a.strip()]
        items = discover_sessions(repo_dir, agents=agents, limit=args.limit)
        print(json.dumps({"dir": str(repo_dir), "count": len(items), "sessions": items}, ensure_ascii=False, indent=2))
        return 0

    if args.cmd == "attach":
        res = resolve_session_for_dispatch(
            room=args.room,
            session_name=args.session,
            agent=args.agent,
            repo_dir=repo_dir,
            explicit_native_id=args.native_id,
            session_title=args.title,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0

    if args.cmd == "auto-attach":
        res = resolve_session_for_dispatch(
            room=args.room,
            session_name=args.session,
            agent=args.agent,
            repo_dir=repo_dir,
            session_title=args.title or args.query,
            auto_attach=True,
            task_body=args.query,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
