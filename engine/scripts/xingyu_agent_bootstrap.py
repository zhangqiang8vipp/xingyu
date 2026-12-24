#!/usr/bin/env python3
"""
XINGYU Agent Project Bootstrap (xingyu_agent_bootstrap.py)

Zero-to-one project bootstrap for an agent working inside a local project:
  - Cloud source: two reserved XINGYU documents (JSON bundles):
      * `xingyu-bootstrap-org`      (organization-wide defaults)
      * `xingyu-bootstrap-project`  (per-project overrides, in the project space)
    Bundle documents live in normal XINGYU knowledge spaces, so no extra backend
    schema is required and the bundle is editable like any other document.
  - Merge rules: project overrides organization by (kind, key); project can
    disable an org entry with `enabled: false`; identical content is installed
    only once (content-hash dedupe); different keys are merged.
  - Install targets: the current project's per-agent directory (`.claude`,
    `.codex`, `.cursor`, ... plus a generic `.<agent>` fallback).
  - Local manifest: `.xingyu/bootstrap/<agent>.json`. The client only checks this
    manifest/files locally; it does NOT hit the cloud on every message.
  - First-turn notice: tells the agent that it may set its own identity (no
    role template, no hardcoded persona) and whether project bootstrap is due.

All writes are deterministic and idempotent. No external dependencies.
"""

from __future__ import annotations

import argparse
import datetime as _dt
import hashlib
import json
import os
import re
import time
import urllib.request
from pathlib import Path
from typing import Any, Callable

UA = "XingyuAgentBootstrap/1.0"
SCHEMA_VERSION = 1
XINGYU_GLOBAL_BUNDLE_SLUG = "xingyu-bootstrap-global"
GLOBAL_BUNDLE_SLUG = XINGYU_GLOBAL_BUNDLE_SLUG
ORG_BUNDLE_SLUG = "xingyu-bootstrap-org"
PERSONAL_BUNDLE_SLUG = "xingyu-bootstrap-personal"
AGENT_PERSONAL_BUNDLE_PREFIX = "xingyu-bootstrap-agent-"
PROJECT_BUNDLE_SLUG = "xingyu-bootstrap-project"
CONFIG_SPACE_SLUG = "xingyu-config"
CONFIG_SPACE_NAME = "星屿配置"
ORG_SPACE_SLUG = "xingyu-config-org"
ORG_SPACE_NAME = "组织配置"
PERSONAL_SPACE_SLUG = "xingyu-config-personal"
PERSONAL_SPACE_NAME = "个人配置"
KINDS = ("mcp", "rules", "skills")
AGENT_DIR_NAMES = {
    "claude": ".claude",
    "claude-us": ".claude",
    "claude-zh": ".claude",
    "codex": ".codex",
    "cursor": ".cursor",
    "gemini": ".gemini",
    "doubao": ".doubao",
}
MANIFEST_DIR = Path(".xingyu") / "bootstrap"
AI_DIR = Path(".ai")
AI_README = AI_DIR / "README.md"

AI_README_CONTENT = """# 项目留痕（.ai/）

本项目已启用 XINGYU 自动留痕：

- `daily/`：各 Agent 完成工作后写入自己的记录文件（不复用/覆盖其他 Agent 的文件），Curator 的每日总结另存为 `*-curator-summary.md`。
- `weekly/`：Curator 只读取每日总结生成周度总结。
- `monthly/`：Curator 只读取周度总结生成月度总结。
- `notes.md`：项目级持续笔记（按日期追加/更新）。
- `decisions.md`：从总结中自动提炼的决策清单（去重追加）。

规则：只写对后续有用的信息；只追加或明确标记旧结论失效；严禁写入密钥、Token、密码或隐私数据；未获得明确授权不要提交 `.ai/` 留痕文件。
"""

# Identity is deliberately NOT templated or prescribed here. Each agent decides
# whether it needs an identity for the current task and defines it itself.
FIRST_TURN_IDENTITY_NOTICE = (
    "[FIRST TURN · 身份由你自行决定]\n"
    "这是你首次接入当前项目/会话。请先自行判断是否需要为自己设定一个适合当前任务的身份、"
    "职责边界与协作方式；身份由你自己设置，若当前任务不需要特别身份可以跳过。"
)

FIRST_TURN_IDENTITY_NOTICE_EN = (
    "[FIRST TURN · IDENTITY IS YOURS TO DECIDE]\n"
    "This is your first interaction in the current project/session. Decide for yourself whether you need to "
    "adopt an identity, responsibility boundary, and working style suited to the current task; define it yourself, "
    "and skip it if no special identity is needed."
)

BOOTSTRAP_NOTICE = (
    "[PROJECT BOOTSTRAP REQUIRED]\n"
    "当前项目尚未完成 XINGYU 自举（本地缺少 manifest，或已登记文件不完整）。"
    "请由你统一调度：从云端读取当前组织与项目生效的规则、技能和 MCP 配置"
    "（项目级覆盖组织级，相同内容只安装一次），安装到当前项目下你对应的 agent 目录并写入 manifest，"
    "再继续执行当前任务。\n"
    "可用本地入口：`xingyu bootstrap --dir <项目根目录> --agent {agent} --room {room} --apply`"
    "（项目根目录优先取环境变量 `XINGYU_REPO_ROOT`，未设置时为当前目录）。"
)


BOOTSTRAP_NOTICE_EN = (
    "[PROJECT BOOTSTRAP REQUIRED]\n"
    "This project does not have a complete local XINGYU bootstrap yet (missing manifest or files). "
    "As the orchestrator, read the active organization and project rules, skills, and MCP configuration from the cloud "
    "(project-level overrides organization-level; install identical content only once), install them into your "
    "project-level agent directory, write the manifest, then continue the current task.\n"
    "Local entry: `xingyu bootstrap --dir <project-root> --agent {agent} --room {room} --apply`"
    " (project root is `XINGYU_REPO_ROOT` when set, otherwise the current directory)."
)


def mcp_call(url: str, pat: str, tool_name: str, arguments: dict[str, Any]) -> dict[str, Any]:
    payload = {
        "jsonrpc": "2.0",
        "id": int(time.time() * 1000) % 1_000_000,
        "method": "tools/call",
        "params": {"name": tool_name, "arguments": arguments},
    }
    req = urllib.request.Request(
        url,
        data=json.dumps(payload).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {pat}",
            "Content-Type": "application/json",
            "User-Agent": UA,
        },
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=20) as resp:
        data = json.loads(resp.read().decode("utf-8", "replace"))
    if "error" in data:
        raise RuntimeError(str(data["error"]))
    return json.loads(data["result"]["content"][0]["text"])


def slug_part(text: str, fallback: str = "item") -> str:
    s = re.sub(r"[^a-zA-Z0-9\u4e00-\u9fff_-]+", "-", str(text or "").strip().lower()).strip("-")
    return s[:64] or fallback


def agent_slug(agent: str) -> str:
    return slug_part(agent, "agent")


def agent_project_dir(project_dir: Path, agent: str, override: str = "") -> Path:
    if override.strip():
        return (project_dir / override.strip()).resolve()
    mapped = AGENT_DIR_NAMES.get(agent.strip().lower())
    if mapped:
        return (project_dir / mapped).resolve()
    return (project_dir / f".{agent_slug(agent)}").resolve()


def manifest_path(project_dir: Path, agent: str) -> Path:
    return project_dir / MANIFEST_DIR / f"{agent_slug(agent)}.json"


def sha256_text(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def _json_for_hash(value: Any) -> str:
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def _parse_json_bundle(text: str) -> dict[str, Any]:
    raw = (text or "").strip()
    if not raw:
        return {}
    # Documents often wrap JSON in a fenced code block.
    fence = re.search(r"```(?:json)?\s*(\{.*?\})\s*```", raw, re.S | re.I)
    if fence:
        raw = fence.group(1)
    try:
        data = json.loads(raw)
        return data if isinstance(data, dict) else {}
    except Exception:
        start = raw.find("{")
        end = raw.rfind("}")
        if start >= 0 and end > start:
            try:
                data = json.loads(raw[start : end + 1])
                return data if isinstance(data, dict) else {}
            except Exception:
                return {}
        return {}


def _normalize_kind_items(bundle: dict[str, Any], kind: str) -> list[dict[str, Any]]:
    raw = bundle.get(kind)
    items: list[dict[str, Any]] = []
    if isinstance(raw, dict):
        for key, spec in raw.items():
            if not str(key).strip():
                continue
            if isinstance(spec, dict):
                entry = dict(spec)
            else:
                entry = {"content": str(spec)}
            entry["key"] = str(key)
            items.append(entry)
    elif isinstance(raw, list):
        for spec in raw:
            if isinstance(spec, dict) and str(spec.get("key") or spec.get("id") or "").strip():
                entry = dict(spec)
                entry["key"] = str(entry.get("key") or entry.get("id") or "")
                items.append(entry)
    return items


def _normalize_entry(kind: str, spec: dict[str, Any], source: str, preserve_source: bool = False) -> dict[str, Any] | None:
    if kind not in KINDS:
        return None
    key = slug_part(str(spec.get("key") or ""), "")
    if not key:
        return None
    enabled = spec.get("enabled", True)
    if isinstance(enabled, str):
        enabled = enabled.strip().lower() not in ("false", "0", "no", "off")
    actual_source = source
    if preserve_source:
        candidate = str(spec.get("source") or "").strip()
        if candidate in ("xingyu", "org", "project", "personal"):
            actual_source = candidate
    entry: dict[str, Any] = {
        "kind": kind,
        "key": key,
        "source": actual_source,
        "enabled": bool(enabled),
        "version": str(spec.get("version") or "0").strip() or "0",
        "description": str(spec.get("description") or "").strip(),
    }
    if not entry["enabled"]:
        return entry
    if kind == "mcp":
        cfg = spec.get("config")
        if not isinstance(cfg, dict):
            cfg = {k: v for k, v in spec.items() if k not in ("key", "id", "version", "enabled", "description")}
        if not cfg:
            return None
        entry["config"] = cfg
        entry["hash"] = sha256_text(_json_for_hash(cfg))
    else:
        content = spec.get("content")
        if not isinstance(content, str) or not content.strip():
            return None
        # Normalize newlines so the same document always hashes identically.
        content = content.replace("\r\n", "\n").replace("\r", "\n").rstrip() + "\n"
        entry["content"] = content
        entry["hash"] = sha256_text(content)
    return entry


def normalize_bundle(bundle: dict[str, Any] | None, source: str, *, preserve_source: bool = False) -> list[dict[str, Any]]:
    if not isinstance(bundle, dict):
        return []
    out: list[dict[str, Any]] = []
    for kind in KINDS:
        for spec in _normalize_kind_items(bundle, kind):
            entry = _normalize_entry(kind, spec, source, preserve_source=preserve_source)
            if entry:
                out.append(entry)
    return out


def merge_bundles(
    org_bundle: dict[str, Any] | None,
    project_bundle: dict[str, Any] | None,
    personal_bundle: dict[str, Any] | None = None,
    *,
    xingyu_global_bundle: dict[str, Any] | None = None,
) -> list[dict[str, Any]]:
    """Merge four layers: XINGYU global < org internal < project < personal.

    Higher layers override lower layers by `kind + key`; any higher layer can
    write `enabled: false` to mask the lower entries. Identical content hashes
    are installed only once, preferring the higher-priority layer.
    """
    effective: dict[tuple[str, str], dict[str, Any]] = {}
    layers = (
        ("xingyu", xingyu_global_bundle),
        ("org", org_bundle),
        ("project", project_bundle),
        ("personal", personal_bundle),
    )
    for source, bundle in layers:
        if not bundle:
            continue
        for entry in normalize_bundle(bundle, source):
            pair = (entry["kind"], entry["key"])
            if not entry["enabled"]:
                effective.pop(pair, None)  # higher layer mask
            else:
                effective[pair] = entry  # higher layer full override

    # Content dedupe: identical content is installed once.
    priority = {"personal": 0, "project": 1, "org": 2, "xingyu": 3}
    ordered = sorted(
        effective.values(),
        key=lambda e: (priority.get(e["source"], 9), e["kind"], e["key"]),
    )
    seen_hashes: set[tuple[str, str]] = set()
    deduped: list[dict[str, Any]] = []
    for entry in ordered:
        hkey = (entry["kind"], entry.get("hash", ""))
        if hkey in seen_hashes:
            continue
        seen_hashes.add(hkey)
        deduped.append(entry)
    return deduped


def effective_bundle_hash(entries: list[dict[str, Any]]) -> str:
    payload = [
        {
            "kind": e["kind"],
            "key": e["key"],
            "source": e["source"],
            "version": e["version"],
            "hash": e.get("hash", ""),
        }
        for e in sorted(entries, key=lambda x: (x["kind"], x["key"]))
    ]
    return sha256_text(_json_for_hash(payload))


def _doc_content(doc: dict[str, Any]) -> str:
    return str(doc.get("content_markdown") or doc.get("content") or "")


def fetch_cloud_bundles(
    url: str,
    pat: str,
    *,
    room: str = "",
    agent: str = "",
    project_space_id: str = "",
    xingyu_global_doc_slug: str = XINGYU_GLOBAL_BUNDLE_SLUG,
    org_doc_slug: str = ORG_BUNDLE_SLUG,
    personal_doc_slug: str = "",
    project_doc_slug: str = PROJECT_BUNDLE_SLUG,
    call_fn: Callable[..., dict[str, Any]] = mcp_call,
) -> dict[str, Any]:
    """Fetch XINGYU-global + org + personal + project bootstrap JSON documents."""
    result: dict[str, Any] = {
        "ok": True,
        "xingyu_global_bundle": {},
        "org_bundle": {},
        "personal_bundle": {},
        "project_bundle": {},
        "xingyu_global_source": "",
        "org_source": "",
        "personal_source": "",
        "project_source": "",
        "warnings": [],
    }
    if not url or not pat:
        result["ok"] = False
        result["warnings"].append("missing XINGYU url or pat")
        return result
    try:
        spaces = (call_fn(url, pat, "space_list", {"limit": 50}) or {}).get("spaces") or []
    except Exception as exc:
        result["ok"] = False
        result["warnings"].append(f"space_list failed: {exc}")
        return result

    docs_cache: dict[str, list[dict[str, Any]]] = {}

    def list_docs(space_id: str) -> list[dict[str, Any]]:
        if space_id not in docs_cache:
            try:
                docs_cache[space_id] = (
                    call_fn(url, pat, "document_list", {"space_id": space_id, "limit": 50}) or {}
                ).get("documents") or []
            except Exception as exc:
                docs_cache[space_id] = []
                result["warnings"].append(f"document_list({space_id}) failed: {exc}")
        return docs_cache[space_id]

    def read_slug(space_id: str, slug: str) -> tuple[dict[str, Any], str]:
        for d in list_docs(space_id):
            if str(d.get("slug") or "").strip() != slug:
                continue
            doc_id = str(d.get("id") or d.get("document_id") or "")
            if not doc_id:
                continue
            try:
                doc = call_fn(url, pat, "document_get", {"document_id": doc_id, "mode": "full"}) or {}
                return _parse_json_bundle(_doc_content(doc)), doc_id
            except Exception as exc:
                result["warnings"].append(f"document_get({doc_id}) failed: {exc}")
        return {}, ""

    def find_first(slugs: list[str]) -> tuple[dict[str, Any], str, str]:
        for sp in spaces:
            sid = str(sp.get("id") or sp.get("space_id") or "")
            if not sid:
                continue
            for slug in slugs:
                bundle, doc_id = read_slug(sid, slug)
                if doc_id:
                    return bundle, f"space:{sid}/doc:{doc_id}/{slug}", slug
        return {}, "", ""

    # 1) XINGYU global baseline (lowest priority).
    bundle, source, _ = find_first([xingyu_global_doc_slug])
    if source:
        result["xingyu_global_bundle"] = bundle
        result["xingyu_global_source"] = source

    # 2) Organization internal layer (overrides XINGYU global).
    bundle, source, _ = find_first([org_doc_slug])
    if source:
        result["org_bundle"] = bundle
        result["org_source"] = source

    # 3) Personal bundle: per-agent document takes priority over the generic
    #    personal document; explicit `personal_doc_slug` overrides both.
    if personal_doc_slug.strip():
        personal_slugs = [personal_doc_slug.strip()]
    else:
        personal_slugs = []
        if agent.strip():
            personal_slugs.append(f"{AGENT_PERSONAL_BUNDLE_PREFIX}{agent_slug(agent)}")
        personal_slugs.append(PERSONAL_BUNDLE_SLUG)
    bundle, source, _ = find_first(personal_slugs)
    if source:
        result["personal_bundle"] = bundle
        result["personal_source"] = source

    # 4) Project bundle: prefer explicit project space, then matching slug/name.
    target_space = ""
    if project_space_id.strip():
        target_space = project_space_id.strip()
    elif room.strip():
        room_slug = slug_part(room)
        for sp in spaces:
            sid = str(sp.get("id") or sp.get("space_id") or "")
            if not sid:
                continue
            if str(sp.get("slug") or "").strip() == room_slug or str(sp.get("name") or "").strip() == room.strip():
                target_space = sid
                break
    if target_space:
        bundle, doc_id = read_slug(target_space, project_doc_slug)
        if doc_id:
            result["project_bundle"] = bundle
            result["project_source"] = f"space:{target_space}/doc:{doc_id}/{project_doc_slug}"
    if not result["project_source"] and room.strip():
        # Fallback: a per-room project bundle stored in any readable space.
        per_room_slug = f"{project_doc_slug}-{slug_part(room)}"
        for sp in spaces:
            sid = str(sp.get("id") or sp.get("space_id") or "")
            if not sid:
                continue
            bundle, doc_id = read_slug(sid, per_room_slug)
            if doc_id:
                result["project_bundle"] = bundle
                result["project_source"] = f"space:{sid}/doc:{doc_id}/{per_room_slug}"
                break
    return result


def _find_space(spaces: list[dict[str, Any]], *, slug: str = "", name: str = "") -> dict[str, Any] | None:
    for sp in spaces:
        if slug and str(sp.get("slug") or "").strip() == slug:
            return sp
        if name and str(sp.get("name") or "").strip() == name:
            return sp
    return None


def _ensure_config_space(
    url: str,
    pat: str,
    *,
    slug: str,
    name: str,
    description: str,
    parent_space_id: str = "",
    call_fn: Callable[..., dict[str, Any]] = mcp_call,
) -> tuple[str, str]:
    spaces = (call_fn(url, pat, "space_list", {"limit": 50}) or {}).get("spaces") or []
    found = _find_space(spaces, slug=slug, name=name)
    if found:
        return str(found.get("id") or found.get("space_id") or ""), str(found.get("slug") or slug)
    args: dict[str, Any] = {"name": name, "slug": slug, "description": description}
    if parent_space_id.strip():
        args["parent_space_id"] = parent_space_id.strip()
    created = call_fn(url, pat, "space_create", args) or {}
    return str(created.get("id") or created.get("space_id") or ""), slug


def publish_bundle(
    url: str,
    pat: str,
    *,
    scope: str,
    bundle: dict[str, Any],
    room: str = "",
    agent: str = "",
    space_id: str = "",
    project_space_id: str = "",
    call_fn: Callable[..., dict[str, Any]] = mcp_call,
) -> dict[str, Any]:
    """Publish a JSON bundle into the cloud document for one of four scopes.

    Precedence (low → high): XINGYU global (`xingyu`) < organization internal
    (`org`) < project < personal. `global`, `xingyu-global` are aliases of
    `xingyu`; `organization` is an alias of `org`.
    """
    raw_scope = (scope or "").strip().lower()
    if raw_scope in ("global", "xingyu", "xingyu-global", "xingyu_global"):
        scope_norm = "xingyu"
    elif raw_scope in ("org", "organization", "org-internal", "org_internal"):
        scope_norm = "org"
    elif raw_scope in ("project", "personal"):
        scope_norm = raw_scope
    else:
        return {"ok": False, "error": f"invalid scope {scope!r}; expected xingyu/org/project/personal"}
    if not isinstance(bundle, dict):
        return {"ok": False, "error": "bundle must be a JSON object"}
    if not url or not pat:
        return {"ok": False, "error": "missing XINGYU url or pat"}

    if scope_norm == "xingyu":
        slug = XINGYU_GLOBAL_BUNDLE_SLUG
        title = "XINGYU 全局 Agent 配置（平台基线）"
    elif scope_norm == "org":
        slug = ORG_BUNDLE_SLUG
        title = "XINGYU Agent 组织内部配置"
    elif scope_norm == "personal":
        slug = f"{AGENT_PERSONAL_BUNDLE_PREFIX}{agent_slug(agent)}" if agent.strip() else PERSONAL_BUNDLE_SLUG
        title = f"XINGYU Agent 个人配置（{agent.strip()}）" if agent.strip() else "XINGYU Agent 个人配置"
    else:
        slug = PROJECT_BUNDLE_SLUG
        title = f"XINGYU Agent 项目配置（{room.strip() or 'project'}）"

    # Resolve target space.
    spaces = (call_fn(url, pat, "space_list", {"limit": 50}) or {}).get("spaces") or []
    target_space_id = space_id.strip()
    target_space_slug = ""
    if not target_space_id:
        if scope_norm in ("xingyu", "org", "personal"):
            root_id, _ = _ensure_config_space(
                url, pat, slug=CONFIG_SPACE_SLUG, name=CONFIG_SPACE_NAME,
                description="XINGYU 平台/组织/个人 Agent 规则、技能与 MCP 配置中心",
                call_fn=call_fn,
            )
            if scope_norm == "xingyu":
                target_space_id, target_space_slug = root_id, CONFIG_SPACE_SLUG
            elif scope_norm == "org":
                target_space_id, target_space_slug = _ensure_config_space(
                    url, pat, slug=ORG_SPACE_SLUG, name=ORG_SPACE_NAME,
                    description="XINGYU 组织内部 Agent 配置（覆盖平台全局）",
                    parent_space_id=root_id, call_fn=call_fn,
                )
            else:
                target_space_id, target_space_slug = _ensure_config_space(
                    url, pat, slug=PERSONAL_SPACE_SLUG, name=PERSONAL_SPACE_NAME,
                    description="XINGYU 个人 Agent 配置（跨项目，最高优先级）",
                    parent_space_id=root_id, call_fn=call_fn,
                )
        else:
            if project_space_id.strip():
                target_space_id = project_space_id.strip()
            elif room.strip():
                found = _find_space(spaces, slug=slug_part(room), name=room.strip())
                if found:
                    target_space_id = str(found.get("id") or found.get("space_id") or "")
                    target_space_slug = str(found.get("slug") or "")
            if not target_space_id:
                return {
                    "ok": False,
                    "error": f"project space not found for room={room!r}; pass project_space_id/--project-space-id",
                }

    content = json.dumps(bundle, ensure_ascii=False, indent=2, sort_keys=True) + "\n"
    docs = (call_fn(url, pat, "document_list", {"space_id": target_space_id, "limit": 50}) or {}).get("documents") or []
    existing = next((d for d in docs if str(d.get("slug") or "").strip() == slug), None)
    if existing:
        doc_id = str(existing.get("id") or existing.get("document_id") or "")
        cur = call_fn(url, pat, "document_get", {"document_id": doc_id, "mode": "full"}) or {}
        if _doc_content(cur).strip() == content.strip():
            return {
                "ok": True, "scope": scope_norm, "slug": slug, "space_id": target_space_id,
                "space_slug": target_space_slug, "doc_id": doc_id, "changed": False, "action": "unchanged",
            }
        upd = call_fn(url, pat, "document_update", {
            "document_id": doc_id,
            "base_version": int(cur.get("head_version") or 1),
            "title": title,
            "content_markdown": content,
            "change_summary": f"更新 XINGYU Agent {scope_norm} 配置",
        }) or {}
        return {
            "ok": True, "scope": scope_norm, "slug": slug, "space_id": target_space_id,
            "space_slug": target_space_slug, "doc_id": doc_id, "changed": True, "action": "updated",
            "head_version": upd.get("head_version"),
        }
    created = call_fn(url, pat, "document_create", {
        "space_id": target_space_id,
        "title": title,
        "slug": slug,
        "ownership_type": "personal",
        "idempotency_key": f"xingyu-bootstrap:{scope_norm}:{slug}",
        "content_markdown": content,
    }) or {}
    return {
        "ok": True, "scope": scope_norm, "slug": slug, "space_id": target_space_id,
        "space_slug": target_space_slug,
        "doc_id": str(created.get("document_id") or created.get("id") or ""),
        "changed": True, "action": "created", "head_version": created.get("head_version", 1),
    }


def _safe_join(project_dir: Path, rel_path: str) -> Path:
    root = project_dir.resolve()
    p = (root / rel_path).resolve()
    try:
        p.relative_to(root)
    except ValueError as exc:
        raise ValueError(f"unsafe path outside project: {rel_path}") from exc
    return p


def _write_if_changed(path: Path, content: str) -> bool:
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


def ensure_ai_standard(project_dir: Path) -> bool:
    """Create `.ai/README.md` once so agents have a shared local journal contract."""
    p = project_dir / AI_README
    if p.is_file():
        return False
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(AI_README_CONTENT, encoding="utf-8")
    return True


def _read_manifest(project_dir: Path, agent: str) -> dict[str, Any]:
    mp = manifest_path(project_dir, agent)
    if not mp.is_file():
        return {}
    try:
        data = json.loads(mp.read_text(encoding="utf-8"))
        return data if isinstance(data, dict) else {}
    except Exception:
        return {}


def needs_bootstrap(project_dir: Path, agent: str, room: str = "") -> bool:
    """Fast local-only check used before each dispatch (no network)."""
    project_dir = Path(project_dir).resolve()
    manifest = _read_manifest(project_dir, agent)
    if not manifest or int(manifest.get("schema") or 0) < SCHEMA_VERSION:
        return True
    if room.strip() and str(manifest.get("room") or "").strip() != room.strip():
        return True
    files = manifest.get("files")
    if not isinstance(files, list):
        # `files` is always present (possibly empty when the effective bundle
        # intentionally has zero entries). A missing list means an incomplete
        # manifest, so bootstrap is still required.
        return True
    for rel in files:
        try:
            p = _safe_join(project_dir, str(rel))
        except Exception:
            return True
        if not p.is_file():
            return True
    return False


def _skill_path(agent_dir_name: str, key: str) -> str:
    return f"{agent_dir_name}/skills/{key}/SKILL.md"


def _rule_path(agent_dir_name: str, key: str) -> str:
    return f"{agent_dir_name}/rules/{key}.md"


def _mcp_path(agent_dir_name: str) -> str:
    return f"{agent_dir_name}/xingyu/mcp.json"


def _merge_claude_mcp_file(
    project_dir: Path,
    current_entries: list[dict[str, Any]],
    previous_managed: list[str],
) -> dict[str, Any]:
    """Merge XINGYU-managed MCP servers into project-root `.mcp.json` for Claude."""
    root_file = project_dir / ".mcp.json"
    data: dict[str, Any] = {}
    if root_file.is_file():
        try:
            loaded = json.loads(root_file.read_text(encoding="utf-8"))
            if isinstance(loaded, dict):
                data = loaded
        except Exception:
            data = {}
    servers = data.get("mcpServers")
    if not isinstance(servers, dict):
        servers = {}
    for old_key in previous_managed:
        if old_key not in {e["key"] for e in current_entries}:
            servers.pop(old_key, None)
    for e in current_entries:
        servers[e["key"]] = e["config"]
    data["mcpServers"] = servers
    content = json.dumps(data, ensure_ascii=False, indent=2, sort_keys=True) + "\n"
    changed = _write_if_changed(root_file, content)
    return {"path": ".mcp.json", "managed_keys": sorted(e["key"] for e in current_entries), "changed": changed}


def install_bundle(
    project_dir: Path,
    agent: str,
    room: str,
    org_bundle: dict[str, Any] | None,
    project_bundle: dict[str, Any] | None,
    *,
    personal_bundle: dict[str, Any] | None = None,
    xingyu_global_bundle: dict[str, Any] | None = None,
    effective_bundle: dict[str, Any] | None = None,
    agent_dir_override: str = "",
    enable_ai_journal: bool = True,
) -> dict[str, Any]:
    """Merge + dedupe + install the effective bundle into the project agent directory.

    If `effective_bundle` is supplied (e.g. from MCP `agent_bootstrap_get`), it is
    already merged server-side and its entry `source` metadata is preserved.
    """
    project_dir = Path(project_dir).resolve()
    project_dir.mkdir(parents=True, exist_ok=True)
    if effective_bundle is not None:
        entries = normalize_bundle(effective_bundle, "effective", preserve_source=True)
    else:
        entries = merge_bundles(
            org_bundle, project_bundle,
            personal_bundle=personal_bundle,
            xingyu_global_bundle=xingyu_global_bundle,
        )
    bundle_hash = effective_bundle_hash(entries)
    agent_slug_name = agent_slug(agent)
    agent_dir = agent_project_dir(project_dir, agent, override=agent_dir_override)
    try:
        agent_dir_rel = agent_dir.relative_to(project_dir).as_posix()
    except ValueError as exc:
        raise ValueError(f"agent dir must be inside project: {agent_dir}") from exc

    previous = _read_manifest(project_dir, agent)
    prev_files = {str(x) for x in (previous.get("files") or [])}
    prev_root_mcp = previous.get("root_mcp") if isinstance(previous.get("root_mcp"), dict) else {}
    prev_managed_keys = [str(x) for x in (prev_root_mcp.get("managed_keys") or [])]

    desired: dict[str, str] = {}
    manifest_entries: list[dict[str, Any]] = []
    mcp_entries: list[dict[str, Any]] = []
    skill_entries: list[dict[str, Any]] = []
    rule_entries: list[dict[str, Any]] = []

    for e in entries:
        kind, key = e["kind"], e["key"]
        rel = ""
        if kind == "skills":
            rel = _skill_path(agent_dir_rel, key)
            desired[rel] = e["content"]
            skill_entries.append(e)
        elif kind == "rules":
            rel = _rule_path(agent_dir_rel, key)
            desired[rel] = e["content"]
            rule_entries.append(e)
        elif kind == "mcp":
            rel = _mcp_path(agent_dir_rel)
            mcp_entries.append(e)
        manifest_entries.append({
            "kind": kind,
            "key": key,
            "source": e["source"],
            "version": e["version"],
            "hash": e["hash"],
            "path": rel,
        })

    # One managed MCP file per agent project dir (no duplicate servers).
    mcp_doc = {"mcpServers": {e["key"]: e["config"] for e in mcp_entries}}
    desired[_mcp_path(agent_dir_rel)] = json.dumps(mcp_doc, ensure_ascii=False, indent=2, sort_keys=True) + "\n"

    changed: list[str] = []
    skipped: list[str] = []
    for rel, content in sorted(desired.items()):
        p = _safe_join(project_dir, rel)
        if _write_if_changed(p, content):
            changed.append(rel)
        else:
            skipped.append(rel)

    removed: list[str] = []
    for rel in sorted(prev_files - set(desired.keys())):
        # Never remove the shared local journal standard/history.
        if rel.startswith(".ai/"):
            continue
        try:
            p = _safe_join(project_dir, rel)
        except Exception:
            continue
        if p.is_file():
            try:
                p.unlink()
                removed.append(rel)
            except Exception:
                pass

    root_mcp_info: dict[str, Any] = {}
    if agent.strip().lower().startswith("claude"):
        root_mcp_info = _merge_claude_mcp_file(project_dir, mcp_entries, prev_managed_keys)
        if root_mcp_info.get("changed"):
            changed.append(".mcp.json")

    ai_created = ensure_ai_standard(project_dir) if enable_ai_journal else False
    if ai_created:
        changed.append(".ai/README.md")

    files = sorted(set(desired.keys()) | set(prev_files & set(desired.keys())))
    manifest_obj: dict[str, Any] = {
        "schema": SCHEMA_VERSION,
        "room": room.strip(),
        "agent": agent.strip(),
        "agent_dir": agent_dir_rel,
        "bundle_hash": bundle_hash,
        "installed_at": _dt.datetime.now(_dt.timezone.utc).isoformat(),
        "entries": manifest_entries,
        "files": files,
        "root_mcp": {
            "path": root_mcp_info.get("path", ""),
            "managed_keys": root_mcp_info.get("managed_keys", []),
        } if root_mcp_info else {},
        "ai_standard": ".ai/README.md" if enable_ai_journal else "",
    }
    # Do not rewrite manifest unless something changed or it is missing; keeps
    # repeated bootstrap idempotent and avoids needless mtime churn.
    manifest_changed = False
    mp = manifest_path(project_dir, agent)
    if (
        not mp.is_file()
        or changed
        or removed
        or str(previous.get("bundle_hash") or "") != bundle_hash
        or str(previous.get("room") or "").strip() != room.strip()
        or set(previous.get("files") or []) != set(files)
    ):
        _write_if_changed(mp, json.dumps(manifest_obj, ensure_ascii=False, indent=2, sort_keys=True) + "\n")
        manifest_changed = True

    return {
        "ok": True,
        "room": room,
        "agent": agent,
        "manifest": str(mp),
        "manifest_changed": manifest_changed,
        "bundle_hash": bundle_hash,
        "effective": manifest_entries,
        "counts": {
            "mcp": len(mcp_entries),
            "rules": len(rule_entries),
            "skills": len(skill_entries),
            "total": len(manifest_entries),
        },
        "changed": sorted(set(changed)),
        "skipped": sorted(set(skipped)),
        "removed": removed,
    }


def fetch_bootstrap_effective(
    url: str,
    pat: str,
    *,
    room: str = "",
    agent: str = "",
    project_space_id: str = "",
    call_fn: Callable[..., dict[str, Any]] = mcp_call,
) -> dict[str, Any] | None:
    """Preferred path: ask XINGYU MCP to resolve + merge all four layers server-side.

    Returns None when the connected server is older and lacks `agent_bootstrap_get`,
    so callers can transparently fall back to the four-document fetch.
    """
    if not url or not pat:
        return None
    args: dict[str, Any] = {"include_content": True}
    if room.strip():
        args["room"] = room.strip()
    if agent.strip():
        args["agent"] = agent.strip()
    if project_space_id.strip():
        args["project_space_id"] = project_space_id.strip()
    try:
        res = call_fn(url, pat, "agent_bootstrap_get", args) or {}
    except Exception:
        return None
    if not isinstance(res, dict) or not res.get("ok"):
        return None
    effective = res.get("effective")
    if not isinstance(effective, dict):
        return None
    return res


def bootstrap_project(
    project_dir: Path,
    agent: str,
    room: str,
    *,
    url: str = "",
    pat: str = "",
    org_bundle: dict[str, Any] | None = None,
    personal_bundle: dict[str, Any] | None = None,
    project_bundle: dict[str, Any] | None = None,
    xingyu_global_bundle: dict[str, Any] | None = None,
    project_space_id: str = "",
    agent_dir_override: str = "",
    enable_ai_journal: bool = True,
    call_fn: Callable[..., dict[str, Any]] = mcp_call,
) -> dict[str, Any]:
    """Fetch (unless bundles supplied), merge and install a project bootstrap.

    When no explicit bundles are supplied and URL/PAT are available, prefer the
    MCP `agent_bootstrap_get` merged payload (single round-trip, four layers,
    fixed precedence). Fall back to direct document reads on older servers.
    """
    if (
        xingyu_global_bundle is None
        and org_bundle is None
        and personal_bundle is None
        and project_bundle is None
    ):
        effective_info = fetch_bootstrap_effective(
            url, pat, room=room, agent=agent,
            project_space_id=project_space_id, call_fn=call_fn,
        )
        if effective_info is not None:
            install_res = install_bundle(
                Path(project_dir), agent, room, {}, {},
                effective_bundle=effective_info.get("effective") or {},
                agent_dir_override=agent_dir_override,
                enable_ai_journal=enable_ai_journal,
            )
            sources = effective_info.get("sources")
            install_res["sources"] = sources if isinstance(sources, dict) else {
                "xingyu": "", "org": "", "personal": "", "project": "",
            }
            install_res["warnings"] = effective_info.get("warnings") or []
            install_res["bootstrap_source"] = "mcp.agent_bootstrap_get"
            return install_res

    fetch_info: dict[str, Any] = {}
    if (
        xingyu_global_bundle is None
        or org_bundle is None
        or personal_bundle is None
        or project_bundle is None
    ):
        fetch_info = fetch_cloud_bundles(
            url, pat, room=room, agent=agent,
            project_space_id=project_space_id, call_fn=call_fn,
        )
        if xingyu_global_bundle is None:
            xingyu_global_bundle = fetch_info.get("xingyu_global_bundle") or {}
        if org_bundle is None:
            org_bundle = fetch_info.get("org_bundle") or {}
        if personal_bundle is None:
            personal_bundle = fetch_info.get("personal_bundle") or {}
        if project_bundle is None:
            project_bundle = fetch_info.get("project_bundle") or {}
    install_res = install_bundle(
        Path(project_dir),
        agent,
        room,
        org_bundle or {},
        project_bundle or {},
        personal_bundle=personal_bundle or {},
        xingyu_global_bundle=xingyu_global_bundle or {},
        agent_dir_override=agent_dir_override,
        enable_ai_journal=enable_ai_journal,
    )
    if fetch_info:
        install_res["sources"] = {
            "xingyu": fetch_info.get("xingyu_global_source", ""),
            "org": fetch_info.get("org_source", ""),
            "personal": fetch_info.get("personal_source", ""),
            "project": fetch_info.get("project_source", ""),
        }
        install_res["warnings"] = fetch_info.get("warnings", [])
        install_res["bootstrap_source"] = "documents"
    return install_res


def build_first_turn_notice(
    needs_project_bootstrap: bool,
    agent: str = "",
    room: str = "",
    *,
    english: bool = False,
) -> str:
    """First-turn guidance. Only tells the agent identity is its own choice; no template."""
    parts = [FIRST_TURN_IDENTITY_NOTICE_EN if english else FIRST_TURN_IDENTITY_NOTICE]
    if needs_project_bootstrap:
        template = BOOTSTRAP_NOTICE_EN if english else BOOTSTRAP_NOTICE
        parts.append(
            template.format(
                agent=agent.strip() or "<agent>",
                room=room.strip() or "<room>",
            )
        )
    return "\n\n".join(parts)


def main() -> int:
    p = argparse.ArgumentParser(description="XINGYU project-level agent bootstrap")
    p.add_argument("--dir", default=".", help="Project root directory")
    p.add_argument("--agent", required=True, help="Agent name, e.g. claude / codex / cursor")
    p.add_argument("--room", required=True, help="XINGYU room / project key")
    p.add_argument("--url", default=os.environ.get("XINGYU_MCP_URL", "https://zhangwansen.click/mcp"))
    p.add_argument("--pat", default=os.environ.get("XINGYU_PAT", ""))
    p.add_argument("--project-space-id", default="")
    p.add_argument("--agent-dir", default="", help="Override agent project directory relative to project")
    p.add_argument("--org-bundle-file", default="", help="Offline org bundle JSON file")
    p.add_argument("--project-bundle-file", default="", help="Offline project bundle JSON file")
    p.add_argument("--check", action="store_true", help="Only check local manifest (no network)")
    p.add_argument("--apply", action="store_true", help="Install/merge bundle (default: check/print)")
    args = p.parse_args()

    project_dir = Path(args.dir).resolve()
    if args.check:
        need = needs_bootstrap(project_dir, args.agent, args.room)
        print(json.dumps({"needs_bootstrap": need, "agent": args.agent, "room": args.room}, ensure_ascii=False))
        return 1 if need else 0

    org_bundle = None
    if args.org_bundle_file:
        org_bundle = json.loads(Path(args.org_bundle_file).read_text(encoding="utf-8"))
    project_bundle = None
    if args.project_bundle_file:
        project_bundle = json.loads(Path(args.project_bundle_file).read_text(encoding="utf-8"))

    if not args.apply:
        res = bootstrap_project(
            project_dir, args.agent, args.room,
            url=args.url, pat=args.pat,
            org_bundle=org_bundle, project_bundle=project_bundle,
            project_space_id=args.project_space_id,
            agent_dir_override=args.agent_dir,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0

    res = bootstrap_project(
        project_dir, args.agent, args.room,
        url=args.url, pat=args.pat,
        org_bundle=org_bundle, project_bundle=project_bundle,
        project_space_id=args.project_space_id,
        agent_dir_override=args.agent_dir,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())