#!/usr/bin/env python3
"""SQLite + FTS5 session index for XINGYU local CLI sessions.

Stores every discovered native session (Claude / Codex / Grok / DSH / OpenCode)
with its full message list, supports incremental sync, full-text search
(trigram FTS5, works for Chinese substrings) and page-based listing.
"""

from __future__ import annotations

import base64
import os
import json
import re
import shutil
import sqlite3
import time
from datetime import datetime, timezone
from pathlib import Path

import xingyu_sessions as xs

SCHEMA_VERSION = 1
MAX_SESSIONS_PER_PROJECT = 20000
MAX_BODY_CHARS = 4_000_000
DEFAULT_PAGE_SIZE = 25
MAX_PAGE_SIZE = 500
SEARCH_MARK_START = "⟦"
SEARCH_MARK_END = "⟧"
# List/detail queries must never pull the multi-megabyte `body` column unless a
# search fallback actually needs it; keeping this projection small is what makes
# deep session lists fast once a project has tens of thousands of sessions.
LIST_COLUMNS = "id, agent, sid, cwd, storage_path, title, updated_at, snippet, message_count"


def db_path() -> Path:
    env = os.environ.get("XINGYU_SESSION_DB", "").strip()
    if env:
        return Path(env).expanduser()
    return Path.home() / ".xingyu" / "session-index.db"


def _now_iso() -> str:
    return datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")


def project_key(repo_dir: Path | str) -> str:
    raw = str(repo_dir or "").strip()
    if raw in ("", "*", "__all__"):
        return "__all__"
    try:
        p = Path(repo_dir).resolve()
    except Exception:
        p = Path(repo_dir)
    s = os.path.normcase(os.path.normpath(str(p)))
    return s.replace("\\", "/").rstrip("/")


def _connect() -> sqlite3.Connection:
    path = db_path()
    path.parent.mkdir(parents=True, exist_ok=True)
    con = sqlite3.connect(str(path), timeout=8)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA journal_mode=WAL")
    con.execute("PRAGMA synchronous=NORMAL")
    con.execute("PRAGMA foreign_keys=ON")
    con.execute("PRAGMA busy_timeout=8000")
    _ensure_schema(con)
    return con


def _ensure_schema(con: sqlite3.Connection) -> None:
    # Hot path: every CLI invocation opens a connection. Avoid re-running DDL
    # scripts when the schema is already present and at the expected version.
    try:
        table_count = int(
            con.execute(
                "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('sessions','session_messages','sessions_fts','index_meta')"
            ).fetchone()[0]
        )
        if table_count >= 4:
            ver = con.execute("SELECT value FROM index_meta WHERE key='schema_version'").fetchone()
            if ver and str(ver[0]) == str(SCHEMA_VERSION):
                return
    except sqlite3.Error:
        pass
    con.executescript(
        """
        CREATE TABLE IF NOT EXISTS sessions (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            agent TEXT NOT NULL,
            sid TEXT NOT NULL,
            project_dir TEXT NOT NULL,
            cwd TEXT NOT NULL DEFAULT '',
            title TEXT NOT NULL DEFAULT '',
            snippet TEXT NOT NULL DEFAULT '',
            body TEXT NOT NULL DEFAULT '',
            updated_at TEXT NOT NULL DEFAULT '',
            created_at TEXT NOT NULL DEFAULT '',
            message_count INTEGER NOT NULL DEFAULT 0,
            storage_path TEXT NOT NULL DEFAULT '',
            source_updated_at TEXT NOT NULL DEFAULT '',
            indexed_at TEXT NOT NULL DEFAULT '',
            UNIQUE(agent, sid, project_dir)
        );
        CREATE INDEX IF NOT EXISTS idx_sessions_project_updated
            ON sessions(project_dir, updated_at DESC, id DESC);
        CREATE INDEX IF NOT EXISTS idx_sessions_project_agent_updated
            ON sessions(project_dir, agent, updated_at DESC, id DESC);
        CREATE TABLE IF NOT EXISTS session_messages (
            session_rowid INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
            seq INTEGER NOT NULL,
            role TEXT NOT NULL DEFAULT '',
            text TEXT NOT NULL DEFAULT '',
            time TEXT NOT NULL DEFAULT '',
            PRIMARY KEY(session_rowid, seq)
        );
        CREATE INDEX IF NOT EXISTS idx_session_messages_rowid
            ON session_messages(session_rowid, seq);
        CREATE VIRTUAL TABLE IF NOT EXISTS sessions_fts USING fts5(
            title, snippet, body,
            content='sessions', content_rowid='id',
            tokenize='trigram'
        );
        CREATE TABLE IF NOT EXISTS index_meta (
            key TEXT PRIMARY KEY,
            value TEXT NOT NULL DEFAULT ''
        );
        """
    )
    row = con.execute("SELECT value FROM index_meta WHERE key='schema_version'").fetchone()
    if not row:
        con.execute("INSERT INTO index_meta(key, value) VALUES('schema_version', ?)", (str(SCHEMA_VERSION),))
        con.commit()


def _fts_delete(con: sqlite3.Connection, row: sqlite3.Row | dict) -> None:
    try:
        con.execute(
            "INSERT INTO sessions_fts(sessions_fts, rowid, title, snippet, body) VALUES('delete', ?, ?, ?, ?)",
            (int(row["id"]), str(row["title"] or ""), str(row["snippet"] or ""), str(row["body"] or "")),
        )
    except Exception:
        # External-content FTS row may be out of sync (older db); best effort rebuild handling.
        pass


def _fts_insert(con: sqlite3.Connection, rowid: int, title: str, snippet: str, body: str) -> None:
    con.execute(
        "INSERT INTO sessions_fts(rowid, title, snippet, body) VALUES(?, ?, ?, ?)",
        (int(rowid), title or "", snippet or "", body or ""),
    )


def _clean_inline(text: str, limit: int = 200) -> str:
    text = re.sub(r"\s+", " ", str(text or "")).strip()
    if len(text) > limit:
        text = text[:limit].rstrip() + "…"
    return text


def _clip_body(text: str) -> str:
    if len(text) <= MAX_BODY_CHARS:
        return text
    half = MAX_BODY_CHARS // 2
    return text[:half] + "\n…\n" + text[-half:]


def _upsert_session(
    con: sqlite3.Connection,
    *,
    agent: str,
    sid: str,
    project_dir: str,
    cwd: str,
    title: str,
    snippet: str,
    messages: list[dict],
    updated_at: str,
    created_at: str,
    message_count: int,
    storage_path: str,
    source_updated_at: str,
) -> None:
    body = _clip_body("\n".join(str(m.get("text") or "") for m in messages))
    old = con.execute(
        "SELECT id, title, snippet, body FROM sessions WHERE agent=? AND sid=? AND project_dir=?",
        (agent, sid, project_dir),
    ).fetchone()
    indexed_at = _now_iso()
    if old:
        _fts_delete(con, old)
        rowid = int(old["id"])
        con.execute(
            """
            UPDATE sessions SET cwd=?, title=?, snippet=?, body=?, updated_at=?, created_at=?,
                message_count=?, storage_path=?, source_updated_at=?, indexed_at=?
            WHERE id=?
            """,
            (
                cwd, title, snippet, body, updated_at, created_at,
                int(message_count), storage_path, source_updated_at, indexed_at, rowid,
            ),
        )
        con.execute("DELETE FROM session_messages WHERE session_rowid=?", (rowid,))
    else:
        cur = con.execute(
            """
            INSERT INTO sessions(agent, sid, project_dir, cwd, title, snippet, body,
                updated_at, created_at, message_count, storage_path, source_updated_at, indexed_at)
            VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                agent, sid, project_dir, cwd, title, snippet, body,
                updated_at, created_at, int(message_count), storage_path, source_updated_at, indexed_at,
            ),
        )
        rowid = int(cur.lastrowid)
    if messages:
        con.executemany(
            "INSERT INTO session_messages(session_rowid, seq, role, text, time) VALUES(?, ?, ?, ?, ?)",
            [
                (rowid, idx, str(m.get("role") or ""), str(m.get("text") or ""), str(m.get("time") or ""))
                for idx, m in enumerate(messages)
            ],
        )
    _fts_insert(con, rowid, title, snippet, body)


def _full_fts_row(con: sqlite3.Connection, row: sqlite3.Row | dict) -> sqlite3.Row | dict:
    """Fetch title/snippet/body required by the external-content FTS delete protocol."""
    if "body" in row.keys():
        return row
    full = con.execute("SELECT id, title, snippet, body FROM sessions WHERE id=?", (int(row["id"]),)).fetchone()
    return full if full is not None else row


def _touch_session_meta(con: sqlite3.Connection, row: sqlite3.Row, title: str, snippet: str, source_updated_at: str) -> None:
    full = _full_fts_row(con, row)
    _fts_delete(con, full)
    con.execute(
        "UPDATE sessions SET title=?, snippet=?, source_updated_at=?, indexed_at=? WHERE id=?",
        (title, snippet or str(row["snippet"] or ""), source_updated_at, _now_iso(), int(row["id"])),
    )
    _fts_insert(con, int(row["id"]), title, snippet or str(row["snippet"] or ""), str(full["body"] or ""))


def _delete_session(con: sqlite3.Connection, row: sqlite3.Row) -> None:
    _fts_delete(con, _full_fts_row(con, row))
    con.execute("DELETE FROM sessions WHERE id=?", (int(row["id"]),))


def _brief_from_row(row: sqlite3.Row, snippet: str | None = None) -> dict:
    keys = row.keys()
    return {
        "agent": str(row["agent"] or ""),
        "id": str(row["sid"] or ""),
        "cwd": str(row["cwd"] or "") if "cwd" in keys else "",
        "storage_path": str(row["storage_path"] or "") if "storage_path" in keys else "",
        "title": str(row["title"] or "(untitled)"),
        "updated_at": str(row["updated_at"] or ""),
        "snippet": snippet if snippet is not None else str(row["snippet"] or ""),
        "message_count": int(row["message_count"] or 0),
    }


def _summary(con: sqlite3.Connection, project_dir: str) -> dict:
    agent_rows = con.execute(
        "SELECT agent, COUNT(*) AS c FROM sessions WHERE project_dir=? GROUP BY agent ORDER BY c DESC, agent ASC",
        (project_dir,),
    ).fetchall()
    total = sum(int(r["c"] or 0) for r in agent_rows)
    latest = con.execute(
        f"SELECT {LIST_COLUMNS} FROM sessions WHERE project_dir=? ORDER BY updated_at DESC, id DESC LIMIT 1",
        (project_dir,),
    ).fetchone()
    meta = con.execute("SELECT value FROM index_meta WHERE key=?", (f"project:{project_dir}",)).fetchone()
    return {
        "count": total,
        "agents": [{"agent": str(r["agent"]), "count": int(r["c"])} for r in agent_rows],
        "sessions": [_brief_from_row(latest)] if latest else [],
        "indexed_at": str(meta["value"]) if meta else "",
        "source": "sqlite-fts5",
    }


def cached_summary(repo_dir: Path | str) -> dict:
    """Return the last indexed project summary without scanning the filesystem."""
    key = project_key(repo_dir)
    con = _connect()
    try:
        return _summary(con, key)
    finally:
        con.close()


def cached_summaries(repo_dirs: list[str]) -> dict[str, dict]:
    """Batch-read cached summaries for many project dirs with one SQLite connection.

    Desktop refresh sends every matched project path at once; opening one SQLite
    connection per project (and repeating schema checks) becomes the bottleneck
    when an account has hundreds or thousands of rooms.
    """
    paths = [str(p) for p in (repo_dirs or []) if isinstance(p, str) and p.strip()]
    if not paths:
        return {}
    mapping: dict[str, str] = {}
    for p in paths:
        mapping.setdefault(project_key(p), p)
    agents_by_key: dict[str, list[dict]] = {k: [] for k in mapping}
    counts_by_key: dict[str, int] = {k: 0 for k in mapping}
    latest_by_key: dict[str, sqlite3.Row] = {}
    indexed_by_key: dict[str, str] = {}
    con = _connect()
    try:
        for r in con.execute(
            "SELECT project_dir, agent, COUNT(*) AS c FROM sessions GROUP BY project_dir, agent ORDER BY project_dir ASC, c DESC, agent ASC"
        ):
            key = str(r["project_dir"] or "")
            if key not in mapping:
                continue
            count = int(r["c"] or 0)
            agents_by_key[key].append({"agent": str(r["agent"] or ""), "count": count})
            counts_by_key[key] += count
        for key in mapping:
            if counts_by_key.get(key, 0) <= 0:
                continue
            row = con.execute(
                f"SELECT {LIST_COLUMNS} FROM sessions WHERE project_dir=? ORDER BY updated_at DESC, id DESC LIMIT 1",
                (key,),
            ).fetchone()
            if row is not None:
                latest_by_key[key] = row
        for r in con.execute("SELECT key, value FROM index_meta WHERE key LIKE 'project:%'"):
            meta_key = str(r["key"] or "")
            if meta_key.startswith("project:"):
                project_key_name = meta_key[len("project:"):]
                if project_key_name in mapping:
                    indexed_by_key[project_key_name] = str(r["value"] or "")
    finally:
        con.close()
    out: dict[str, dict] = {}
    for key, p in mapping.items():
        latest = latest_by_key.get(key)
        out[p] = {
            "count": counts_by_key.get(key, 0),
            "agents": agents_by_key.get(key, []),
            "sessions": [_brief_from_row(latest)] if latest is not None else [],
            "indexed_at": indexed_by_key.get(key, ""),
            "source": "sqlite-fts5",
        }
    return out


def sync_project(repo_dir: Path | str, force: bool = False) -> dict:
    """Incrementally index all native sessions for a project and return a compact summary."""
    import time
    key = project_key(repo_dir)
    is_all = key == "__all__"
    if is_all:
        rdir = Path("*")
    else:
        try:
            rdir = Path(repo_dir).resolve()
        except Exception:
            rdir = Path(repo_dir)
        if not rdir.is_dir():
            return {"count": 0, "agents": [], "sessions": [], "indexed_at": "", "source": "sqlite-fts5"}
    con = _connect()
    try:
        ts_key = f"project_sync_ts:{key}"
        if not force:
            ts_row = con.execute("SELECT value FROM index_meta WHERE key=?", (ts_key,)).fetchone()
            try:
                last = float(ts_row["value"]) if ts_row else 0.0
            except Exception:
                last = 0.0
            if last and (time.time() - last) < 20:
                return _summary(con, key)
        try:
            scan_limit = 300 if is_all else MAX_SESSIONS_PER_PROJECT
            items = xs.discover_sessions(rdir, agents=xs.SESSION_SCAN_AGENTS, limit=scan_limit)
        except Exception:
            items = []
        existing_rows = con.execute(
            "SELECT id, agent, sid, source_updated_at, message_count, title, snippet FROM sessions WHERE project_dir=?",
            (key,),
        ).fetchall()
        existing: dict[tuple[str, str], sqlite3.Row] = {
            (str(r["agent"] or ""), str(r["sid"] or "")): r for r in existing_rows
        }
        seen: set[tuple[str, str]] = set()
        for item in items:
            agent = str(item.get("agent") or "").strip().lower()
            sid = str(item.get("id") or "").strip()
            if not agent or not sid:
                continue
            seen.add((agent, sid))
            title = str(item.get("title") or "").strip() or "(untitled)"
            snippet = _clean_inline(str(item.get("snippet") or ""), 240)
            src_updated = str(item.get("updated_at") or "")
            item_count = int(item.get("message_count") or 0)
            row = existing.get((agent, sid))
            if row and str(row["source_updated_at"] or "") == src_updated and (
                int(row["message_count"] or 0) == item_count or item_count == 0
            ):
                if str(row["title"] or "") != title or (snippet and str(row["snippet"] or "") != snippet):
                    _touch_session_meta(con, row, title, snippet, src_updated)
                continue
            det = xs.read_session_detail(agent, sid, rdir, full=True)
            if not isinstance(det, dict) or det.get("error"):
                # Keep metadata searchable even when transcript parsing fails; retry next sync.
                _upsert_session(
                    con,
                    agent=agent,
                    sid=sid,
                    project_dir=key,
                    cwd=str(item.get("cwd") or ""),
                    title=title,
                    snippet=snippet,
                    messages=[],
                    updated_at=src_updated,
                    created_at="",
                    message_count=item_count,
                    storage_path="",
                    source_updated_at="",
                )
                continue
            messages = det.get("messages") if isinstance(det.get("messages"), list) else []
            full_title = str(det.get("title") or title).strip() or title
            first_user = next(
                (str(m.get("text") or "") for m in messages if m.get("role") == "user" and m.get("text")),
                "",
            )
            base_snippet = snippet or _clean_inline(first_user, 240)
            _upsert_session(
                con,
                agent=agent,
                sid=sid,
                project_dir=key,
                cwd=str(det.get("cwd") or item.get("cwd") or ""),
                title=full_title,
                snippet=base_snippet,
                messages=messages,
                updated_at=str(det.get("updated_at") or src_updated or ""),
                created_at=str(det.get("created_at") or ""),
                message_count=int(det.get("message_count") or len(messages)),
                storage_path=str(det.get("storage_path") or ""),
                source_updated_at=src_updated,
            )
        for ident, row in existing.items():
            if ident not in seen:
                _delete_session(con, row)
        con.execute(
            "INSERT INTO index_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
            (f"project:{key}", _now_iso()),
        )
        con.execute(
            "INSERT INTO index_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
            (f"project_sync_ts:{key}", str(time.time())),
        )
        con.commit()
        return _summary(con, key)
    finally:
        con.close()


def _make_excerpt(text: str, query: str, radius: int = 70) -> str:
    t = re.sub(r"\s+", " ", str(text or ""))
    low = t.lower()
    q = query.lower()
    pos = low.find(q)
    if pos < 0:
        return _clean_inline(t, 180)
    start = max(0, pos - radius)
    end = min(len(t), pos + len(query) + radius)
    pre = ("…" if start > 0 else "") + t[start:pos]
    hit = t[pos:pos + len(query)]
    post = t[pos + len(query):end] + ("…" if end < len(t) else "")
    return _clean_inline(pre + SEARCH_MARK_START + hit + SEARCH_MARK_END + post, 260)


def _agent_counts(con: sqlite3.Connection, project_dir: str) -> list[dict]:
    rows = con.execute(
        "SELECT agent, COUNT(*) AS c FROM sessions WHERE project_dir=? GROUP BY agent ORDER BY c DESC, agent ASC",
        (project_dir,),
    ).fetchall()
    return [{"agent": str(r["agent"]), "count": int(r["c"])} for r in rows]


def _encode_cursor(updated_at: str, rowid: int) -> str:
    raw = json.dumps([str(updated_at or ""), int(rowid)], separators=(",", ":")).encode("utf-8")
    return base64.urlsafe_b64encode(raw).decode("ascii").rstrip("=")


def _decode_cursor(cursor: str | None) -> tuple[str, int] | None:
    raw = str(cursor or "").strip()
    if not raw:
        return None
    try:
        pad = "=" * (-len(raw) % 4)
        obj = json.loads(base64.urlsafe_b64decode(raw + pad).decode("utf-8"))
        if isinstance(obj, list) and len(obj) == 2:
            return str(obj[0] or ""), int(obj[1])
    except Exception:
        pass
    return None


def _page_clause(alias: str, cursor_pair: tuple[str, int] | None) -> tuple[list[str], list]:
    """Keyset predicate for stable DESC (updated_at, id) pagination (no deep OFFSET)."""
    if not cursor_pair:
        return [], []
    col = f"{alias}." if alias else ""
    return [f"({col}updated_at < ? OR ({col}updated_at = ? AND {col}id < ?))"], [cursor_pair[0], cursor_pair[0], cursor_pair[1]]


def _query_with_fts(con: sqlite3.Connection, project_dir: str, q: str, agent: str, limit: int, offset: int, cursor_pair: tuple[str, int] | None = None) -> tuple[int, list[sqlite3.Row]]:
    match = '"' + q.replace('"', '""') + '"'
    from_sql = "FROM sessions_fts JOIN sessions s ON s.rowid = sessions_fts.rowid"
    where = ["sessions_fts MATCH ?", "s.project_dir = ?"]
    params: list = [match, project_dir]
    if agent:
        where.append("s.agent = ?")
        params.append(agent)
    where_sql = " AND ".join(where)
    total = int(con.execute(f"SELECT COUNT(*) {from_sql} WHERE {where_sql}", params).fetchone()[0])
    page_where, page_params = _page_clause("s", cursor_pair)
    row_where = " AND ".join([where_sql, *page_where])
    if cursor_pair:
        rows = con.execute(
            f"""
            SELECT s.id, s.agent, s.sid, s.cwd, s.storage_path, s.title, s.updated_at, s.snippet, s.message_count,
                   snippet(sessions_fts, -1, '{SEARCH_MARK_START}', '{SEARCH_MARK_END}', '…', 18) AS hit
            {from_sql}
            WHERE {row_where}
            ORDER BY s.updated_at DESC, s.id DESC
            LIMIT ?
            """,
            [*params, *page_params, limit + 1],
        ).fetchall()
    else:
        rows = con.execute(
            f"""
            SELECT s.id, s.agent, s.sid, s.cwd, s.storage_path, s.title, s.updated_at, s.snippet, s.message_count,
                   snippet(sessions_fts, -1, '{SEARCH_MARK_START}', '{SEARCH_MARK_END}', '…', 18) AS hit
            {from_sql}
            WHERE {where_sql}
            ORDER BY s.updated_at DESC, s.id DESC
            LIMIT ? OFFSET ?
            """,
            [*params, limit + 1, offset],
        ).fetchall()
    return total, rows


def _query_with_like(con: sqlite3.Connection, project_dir: str, q: str, agent: str, limit: int, offset: int, cursor_pair: tuple[str, int] | None = None) -> tuple[int, list[sqlite3.Row]]:
    lq = q.lower()
    where = [
        "project_dir = ?",
        "(instr(lower(sid), ?) > 0 OR instr(lower(title), ?) > 0 OR instr(lower(snippet), ?) > 0 OR instr(lower(body), ?) > 0)",
    ]
    params: list = [project_dir, lq, lq, lq, lq]
    if agent:
        where.append("agent = ?")
        params.append(agent)
    where_sql = " AND ".join(where)
    total = int(con.execute(f"SELECT COUNT(*) FROM sessions WHERE {where_sql}", params).fetchone()[0])
    page_where, page_params = _page_clause("", cursor_pair)
    row_where = " AND ".join([where_sql, *page_where])
    if cursor_pair:
        rows = con.execute(
            f"SELECT {LIST_COLUMNS} FROM sessions WHERE {row_where} ORDER BY updated_at DESC, id DESC LIMIT ?",
            [*params, *page_params, limit + 1],
        ).fetchall()
    else:
        rows = con.execute(
            f"SELECT {LIST_COLUMNS} FROM sessions WHERE {where_sql} ORDER BY updated_at DESC, id DESC LIMIT ? OFFSET ?",
            [*params, limit + 1, offset],
        ).fetchall()
    return total, rows


def query_sessions(
    project_dir: Path | str,
    query: str = "",
    agent: str = "",
    page: int = 1,
    page_size: int = DEFAULT_PAGE_SIZE,
    refresh: bool = False,
    cursor: str | None = None,
) -> dict:
    """Query indexed sessions with optional FTS search, agent filter and pagination.

    When `cursor` (the previous page's `next_cursor`) is supplied, paging uses a
    keyset predicate over (updated_at, id) instead of deep OFFSET scans. Callers
    that only send `page` keep the legacy OFFSET behavior for compatibility.
    """
    key = project_key(project_dir)
    if refresh:
        sync_project(project_dir, force=True)
    else:
        _c0 = _connect()
        try:
            _has_meta = _c0.execute("SELECT 1 FROM index_meta WHERE key=?", (f"project:{key}",)).fetchone() is not None
        finally:
            _c0.close()
        if not _has_meta:
            sync_project(project_dir, force=True)
    try:
        page = max(1, int(page))
    except Exception:
        page = 1
    try:
        page_size = max(1, min(MAX_PAGE_SIZE, int(page_size)))
    except Exception:
        page_size = DEFAULT_PAGE_SIZE
    q = str(query or "").strip()
    agent = str(agent or "").strip().lower()
    if agent == "all":
        agent = ""
    cursor_pair = _decode_cursor(cursor)
    offset = 0 if cursor_pair else (page - 1) * page_size
    con = _connect()
    try:
        total = 0
        raw_rows: list[sqlite3.Row] = []
        used_fts = False
        if q and len(q) >= 3:
            try:
                total, raw_rows = _query_with_fts(con, key, q, agent, page_size, offset, cursor_pair)
                used_fts = True
                if total == 0:
                    total, raw_rows = _query_with_like(con, key, q, agent, page_size, offset, cursor_pair)
                    used_fts = False
            except sqlite3.Error:
                total, raw_rows = _query_with_like(con, key, q, agent, page_size, offset, cursor_pair)
        elif q:
            total, raw_rows = _query_with_like(con, key, q, agent, page_size, offset, cursor_pair)
        else:
            where = ["project_dir = ?"]
            params: list = [key]
            if agent:
                where.append("agent = ?")
                params.append(agent)
            where_sql = " AND ".join(where)
            total = int(con.execute(f"SELECT COUNT(*) FROM sessions WHERE {where_sql}", params).fetchone()[0])
            page_where, page_params = _page_clause("", cursor_pair)
            row_where = " AND ".join([where_sql, *page_where])
            if cursor_pair:
                raw_rows = con.execute(
                    f"SELECT {LIST_COLUMNS} FROM sessions WHERE {row_where} ORDER BY updated_at DESC, id DESC LIMIT ?",
                    [*params, *page_params, page_size + 1],
                ).fetchall()
            else:
                raw_rows = con.execute(
                    f"SELECT {LIST_COLUMNS} FROM sessions WHERE {where_sql} ORDER BY updated_at DESC, id DESC LIMIT ? OFFSET ?",
                    [*params, page_size + 1, offset],
                ).fetchall()
        pages = max(1, (total + page_size - 1) // page_size)
        if page > pages and total > 0:
            return query_sessions(project_dir, query, agent, pages, page_size, refresh=False)
        has_more = len(raw_rows) > page_size
        rows = raw_rows[:page_size]
        next_cursor = _encode_cursor(str(rows[-1]["updated_at"] or ""), int(rows[-1]["id"])) if has_more and rows else ""
        sessions_out = []
        for r in rows:
            snippet_text = str(r["snippet"] or "")
            if q:
                hit = str(r["hit"] or "") if "hit" in r.keys() else ""
                if hit:
                    snippet_text = hit
                else:
                    # Only pull the large body text when a short/LIKE query did
                    # not produce an FTS snippet for this particular row.
                    body_row = con.execute("SELECT body FROM sessions WHERE id=?", (int(r["id"]),)).fetchone()
                    body = str(body_row["body"] or "") if body_row else ""
                    where_text = body if q.lower() in body.lower() else (snippet_text + "\n" + body)
                    snippet_text = _make_excerpt(where_text, q)
            sessions_out.append(_brief_from_row(r, snippet_text))
        return {
            "total": total,
            "page": page,
            "page_size": page_size,
            "pages": pages,
            "has_more": has_more,
            "has_prev": page > 1 and total > 0,
            "next_cursor": next_cursor,
            "agents": _agent_counts(con, key),
            "sessions": sessions_out,
            "query_mode": "fts5-trigram" if used_fts else ("like" if q else "recent"),
            "source": "sqlite-fts5",
        }
    finally:
        con.close()


def get_indexed_detail(
    agent: str,
    sid: str,
    repo_dir: Path | str,
    limit: int = 80,
    before_seq: int | None = None,
) -> dict | None:
    """Read a session transcript page from the SQLite index (newest `limit` messages)."""
    key = project_key(repo_dir)
    a = str(agent or "").strip().lower()
    sid = str(sid or "").strip()
    if not a or not sid:
        return None
    try:
        limit = max(1, min(500, int(limit)))
    except Exception:
        limit = 80
    con = _connect()
    try:
        row = con.execute(
            "SELECT * FROM sessions WHERE agent=? AND sid=? AND project_dir=?",
            (a, sid, key),
        ).fetchone()
        if not row:
            row = con.execute(
                "SELECT * FROM sessions WHERE agent=? AND sid=? ORDER BY updated_at DESC, id DESC LIMIT 1",
                (a, sid),
            ).fetchone()
        if not row:
            return None
        if not str(row["storage_path"] or "") and not str(row["source_updated_at"] or ""):
            return None
        rowid = int(row["id"])
        if before_seq is not None:
            rows = con.execute(
                """
                SELECT seq, role, text, time FROM session_messages
                WHERE session_rowid=? AND seq < ? ORDER BY seq DESC LIMIT ?
                """,
                (rowid, int(before_seq), limit),
            ).fetchall()
            rows = list(reversed(rows))
            first_seq = int(rows[0]["seq"]) if rows else int(before_seq)
            exists_older = con.execute(
                "SELECT 1 FROM session_messages WHERE session_rowid=? AND seq < ? LIMIT 1",
                (rowid, first_seq),
            ).fetchone() is not None
        else:
            rows = con.execute(
                """
                SELECT seq, role, text, time FROM session_messages
                WHERE session_rowid=? ORDER BY seq DESC LIMIT ?
                """,
                (rowid, limit),
            ).fetchall()
            rows = list(reversed(rows))
            first_seq = int(rows[0]["seq"]) if rows else 0
            exists_older = con.execute(
                "SELECT 1 FROM session_messages WHERE session_rowid=? AND seq < ? LIMIT 1",
                (rowid, first_seq),
            ).fetchone() is not None
        db_total = int(con.execute("SELECT COUNT(*) FROM session_messages WHERE session_rowid=?", (rowid,)).fetchone()[0])
        total = int(row["message_count"] or db_total)
        if db_total > 0:
            total = max(total, db_total) if total == 0 else total
        pat = xs.RESUME_COMMANDS.get(a)
        messages = [
            {
                "role": str(r["role"] or ""),
                "text": str(r["text"] or ""),
                "time": str(r["time"] or ""),
                "seq": int(r["seq"]),
            }
            for r in rows
        ]
        return {
            "agent": a,
            "id": sid,
            "title": str(row["title"] or "(untitled)"),
            "cwd": str(row["cwd"] or ""),
            "created_at": str(row["created_at"] or ""),
            "updated_at": str(row["updated_at"] or ""),
            "message_count": total,
            "storage_path": str(row["storage_path"] or ""),
            "messages": messages,
            "truncated": exists_older,
            "has_more_older": exists_older,
            "first_seq": first_seq,
            "resume_command": pat.format(id=sid) if pat else "",
            "indexed": True,
        }
    finally:
        con.close()


def _safe_under(root: Path, target: Path) -> bool:
    try:
        root_r = root.resolve()
        target_r = target.resolve()
        return target_r == root_r or root_r in target_r.parents
    except Exception:
        return False


def _delete_source_records(agent: str, sid: str) -> tuple[list[str], list[str]]:
    """Delete the native session record for one agent. Returns (removed_paths, warnings)."""
    a = (agent or "").strip().lower()
    sid = (sid or "").strip()
    removed: list[str] = []
    warnings: list[str] = []
    if not a or not sid:
        return removed, ["缺少 agent 或会话 ID"]

    def remove_file(p: Path, root: Path) -> None:
        try:
            if p.is_file() and _safe_under(root, p):
                p.unlink()
                removed.append(str(p))
        except Exception as e:
            warnings.append(f"删除文件失败 {p}: {e}")

    def remove_dir(p: Path, root: Path) -> None:
        try:
            if p.is_dir() and _safe_under(root, p):
                shutil.rmtree(p)
                removed.append(str(p))
        except Exception as e:
            warnings.append(f"删除目录失败 {p}: {e}")

    if a == "claude":
        root = (Path.home() / ".claude" / "projects").resolve() if (Path.home() / ".claude" / "projects").is_dir() else None
        if root:
            for p in root.glob(f"*/{sid}.jsonl"):
                remove_file(p, root)
            for p in root.glob(f"*/{sid}"):
                if p.is_dir():
                    remove_dir(p, root)
            for p in root.glob(f"*/{sid}/subagents"):
                if p.is_dir():
                    remove_dir(p, root)
            for p in root.glob(f"*/agent-{sid}.jsonl"):
                remove_file(p, root)
    elif a == "codex":
        base = Path.home() / ".codex"
        root = (base / "sessions").resolve() if (base / "sessions").is_dir() else None
        if root:
            for p in root.glob(f"**/*{sid}*.jsonl"):
                remove_file(p, root)
        index = base / "session_index.jsonl"
        if index.is_file():
            try:
                kept: list[str] = []
                for line in index.read_text(encoding="utf-8", errors="ignore").splitlines():
                    try:
                        obj = json.loads(line) if line.strip() else {}
                    except Exception:
                        obj = {}
                    if isinstance(obj, dict) and str(obj.get("id") or "").strip() == sid:
                        continue
                    kept.append(line)
                tmp = index.with_suffix(".jsonl.tmp")
                tmp.write_text("\n".join(kept) + ("\n" if kept else ""), encoding="utf-8")
                tmp.replace(index)
                removed.append(str(index))
            except Exception as e:
                warnings.append(f"更新 Codex 索引失败: {e}")
    elif a == "grok":
        home = os.environ.get("GROK_HOME", "").strip()
        roots = [Path(home) / "sessions"] if home else []
        roots.append(Path.home() / ".grok" / "sessions")
        for root0 in roots:
            if not root0.is_dir():
                continue
            root = root0.resolve()
            for p in root.glob(f"*/*{sid}*"):
                if p.is_dir():
                    remove_dir(p, root)
            for p in root.glob(f"*{sid}*"):
                if p.is_dir():
                    remove_dir(p, root)
    elif a == "dsh":
        root0 = Path.home() / ".dsh" / "sessions"
        if root0.is_dir():
            root = root0.resolve()
            for p in root.glob(f"*/*{sid}*"):
                if p.is_dir():
                    remove_dir(p, root)
            for p in root.glob(f"*{sid}*"):
                if p.is_dir():
                    remove_dir(p, root)
    elif a == "opencode":
        xdg = os.environ.get("XDG_DATA_HOME", "").strip()
        dbs = []
        if xdg:
            dbs.append(Path(xdg) / "opencode" / "opencode.db")
        dbs.append(Path.home() / ".local" / "share" / "opencode" / "opencode.db")
        db = next((p for p in dbs if p.is_file()), None)
        if db:
            try:
                con = sqlite3.connect(str(db), timeout=5)
                try:
                    for table, col in (("part", "session_id"), ("message", "session_id")):
                        try:
                            con.execute(f"DELETE FROM {table} WHERE {col} = ?", (sid,))
                        except sqlite3.Error:
                            pass
                    cur = con.execute("DELETE FROM session WHERE id = ?", (sid,))
                    con.commit()
                    if cur.rowcount > 0:
                        removed.append(f"{db}#session:{sid}")
                finally:
                    con.close()
            except Exception as e:
                warnings.append(f"删除 OpenCode 会话失败: {e}")
    else:
        warnings.append(f"暂不支持删除 {a} 类型的原始会话")
    return removed, warnings


def delete_session(agent: str, sid: str, repo_dir: Path | str) -> dict:
    """Remove one session from both the SQLite index and the native agent store."""
    a = str(agent or "").strip().lower()
    sid = str(sid or "").strip()
    if not a or not sid:
        return {"ok": False, "error": "缺少 agent 或会话 ID"}
    key = project_key(repo_dir)
    removed, warnings = _delete_source_records(a, sid)
    index_removed = False
    con = _connect()
    try:
        row = con.execute(
            "SELECT * FROM sessions WHERE agent=? AND sid=? AND project_dir=?",
            (a, sid, key),
        ).fetchone()
        if row:
            _delete_session(con, row)
            con.commit()
            index_removed = True
        # If the session was indexed under another path, clean that copy too.
        others = con.execute("SELECT * FROM sessions WHERE agent=? AND sid=?", (a, sid)).fetchall()
        for r in others:
            _delete_session(con, r)
            index_removed = True
        if others:
            con.commit()
    finally:
        con.close()
    if not removed and not index_removed:
        return {"ok": False, "error": "未找到该会话的本地记录，可能已被删除"}
    return {
        "ok": True,
        "agent": a,
        "id": sid,
        "removed": removed,
        "warnings": warnings,
        "index_removed": index_removed,
    }


def index_stats() -> dict:
    con = _connect()
    try:
        sessions = int(con.execute("SELECT COUNT(*) FROM sessions").fetchone()[0])
        messages = int(con.execute("SELECT COUNT(*) FROM session_messages").fetchone()[0])
        db_size = db_path().stat().st_size if db_path().is_file() else 0
        return {"db_path": str(db_path()), "sessions": sessions, "messages": messages, "db_bytes": db_size}
    finally:
        con.close()