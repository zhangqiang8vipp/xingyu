#!/usr/bin/env python3
"""
XINGYU Unified Local CLI (engine/scripts/xingyu.py)

One single entrypoint unifying all XINGYU local War Room capabilities:
  - init      : One-time setup (~/.xingyu/config.json: PAT, PC name, project map, CLI probe)
  - up        : Start the local multi-agent Relay daemon with zero repeated flags
  - status    : Check local CLI probe + live cloud War Room overview (online PCs, pending decisions, leases, drifted docs)
  - sessions  : List, attach, or auto-attach existing local CLI sessions with [XY:<room>/<session>] unified titles
  - open      : cd into an agent session's exact worktree folder and resume its interactive CLI conversation
  - brief     : Preview or force-refresh the token-budgeted per-project brief (.xingyu-context.md)
  - worktrees : List active .xingyu-worktrees/ agent branches
  - review    : Run cross-model read-only diff review + optional tests on an agent branch
  - merge     : Squash-merge an approved agent branch into target and optionally prune worktree
  - raw       : Record an agent's own isolated daily raw note (raw-YYYY-MM-DD-<agent>, vectorize=false)
  - daily     : Consolidate all per-agent raw notes for a day into daily-YYYY-MM-DD with O(1) relation links
  - curate    : Dispatch a dedicated Knowledge Curator in an isolated `curator` session to verify code & polish daily/weekly docs
  - distill   : Record a single anchored entry (ADR/rule/milestone) directly into Tier-2 daily log
  - weekly    : Distill this week's Tier-2 daily logs into a clean weekly summary document
  - monthly   : Distill a completed month's (default: last month) Tier-2 daily logs into a clean monthly summary
  - pipeline  : Run a bounded multi-round impl -> review -> fix -> merge pipeline with 4 anti-loop hard guards
  - parallel  : Launch declarative multi-agent parallel streams from a JSON spec (with file-overlap check, merge & curate)
  - discuss   : Run a repo-optional multi-agent roundtable with kickoff-first + per-agent streaming War Room reporting
  - rewind    : Checkpoint rewind across War Room messages/decisions, knowledge docs, git worktrees, and CLI sessions
  - promote   : Promote a vetted Tier-2 entry (e.g. ADR-20261216-01) into Tier-1 canonical project docs
  - doctor    : Diagnose environment, cloud PAT, and multi-CLI MCP readiness (pass --fix to auto-configure)
"""

from __future__ import annotations

import argparse
import json
import os
import sys

# Windows OpenSSL builds without OPENSSL_Applink crash with
# "OPENSSL_Uplink: no OPENSSL_Applink" if SSLKEYLOGFILE is set globally.
def _sanitize_ssl_env(env: dict[str, str] | None = None, *, is_windows: bool | None = None) -> bool:
    target = os.environ if env is None else env
    win = (os.name == "nt") if is_windows is None else is_windows
    if win and target.get("SSLKEYLOGFILE"):
        target.pop("SSLKEYLOGFILE", None)
        return True
    return False


_sanitize_ssl_env()

import urllib.request
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS_DIR))

import xingyu_agent_bootstrap as xy_boot  # noqa: E402
import xingyu_agent_journal as xy_journal  # noqa: E402
import xingyu_context_sync as xy_ctx  # noqa: E402
import xingyu_curator as xy_curator  # noqa: E402
import xingyu_doctor as xy_doc  # noqa: E402
import xingyu_knowledge as xy_kb  # noqa: E402
import xingyu_merge_gate as xy_mg  # noqa: E402
import xingyu_orchestrator as xy_orch  # noqa: E402
import xingyu_relay as xy_relay  # noqa: E402
import xingyu_rewind as xy_rewind  # noqa: E402
import xingyu_session_index as xy_sidx  # noqa: E402
import xingyu_sessions as xy_sess  # noqa: E402
import xingyu_stream as xy_stream  # noqa: E402

CONFIG_PATH = Path.home() / ".xingyu" / "config.json"


def load_config() -> dict:
    cfg: dict = {
        "url": os.environ.get("XINGYU_MCP_URL", xy_relay.DEFAULT_MCP_URL),
        "pat": os.environ.get("XINGYU_PAT", ""),
        "node_id": os.environ.get("XINGYU_NODE_ID", ""),
        "projects": {},
        "project_spaces": {},
        "auto_knowledge": True,
        "agents": "auto",
        "worktree": True,
        "enforce_lease_hook": True,
        "safe": False,
        "default_models": {},
    }
    if CONFIG_PATH.exists():
        try:
            saved = json.loads(CONFIG_PATH.read_text(encoding="utf-8"))
            if isinstance(saved, dict):
                cfg.update({k: v for k, v in saved.items() if v is not None})
        except Exception:
            pass
    if not cfg.get("node_id") and xy_relay.NODE_CONFIG_PATH.exists():
        try:
            cfg["node_id"] = json.loads(xy_relay.NODE_CONFIG_PATH.read_text(encoding="utf-8")).get("node_id", "")
        except Exception:
            pass
    # Env overrides win when explicitly set
    if os.environ.get("XINGYU_PAT"):
        cfg["pat"] = os.environ["XINGYU_PAT"]
    if os.environ.get("XINGYU_MCP_URL"):
        cfg["url"] = os.environ["XINGYU_MCP_URL"]
    return cfg


def save_config(cfg: dict) -> None:
    CONFIG_PATH.parent.mkdir(parents=True, exist_ok=True)
    CONFIG_PATH.write_text(json.dumps(cfg, ensure_ascii=False, indent=2), encoding="utf-8")
    if cfg.get("node_id"):
        xy_relay.NODE_CONFIG_PATH.parent.mkdir(parents=True, exist_ok=True)
        xy_relay.NODE_CONFIG_PATH.write_text(
            json.dumps({"node_id": cfg["node_id"]}, ensure_ascii=False, indent=2),
            encoding="utf-8",
        )


def infer_room_for_dir(cfg: dict, target_dir: Path) -> str:
    norm_target = os.path.normcase(os.path.normpath(str(target_dir.resolve())))
    for room, path_str in (cfg.get("projects") or {}).items():
        if os.path.normcase(os.path.normpath(str(Path(path_str).resolve()))) == norm_target:
            return room
    return target_dir.resolve().name.lower()


def cmd_init(args: argparse.Namespace) -> int:
    cfg = load_config()
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    node_id = args.node_id or cfg["node_id"]
    projects = dict(cfg.get("projects") or {})

    if sys.stdin.isatty():
        if not pat:
            pat = input("XINGYU PAT (xy_pat_...): ").strip()
        if not node_id:
            node_id = input("给这台电脑起个名字 (例如 家里台式机 / 公司笔记本): ").strip()
        if not args.map and not projects:
            cwd = Path.cwd().resolve()
            default_room = cwd.name.lower()
            entered = input(f"绑定当前目录 {cwd} 为项目房间名 [默认 {default_room}]: ").strip() or default_room
            projects[entered] = str(cwd)

    for item in args.map or []:
        if "=" not in item:
            print(f"Error: invalid --map {item!r}, expected room=path", file=sys.stderr)
            return 2
        k, v = item.split("=", 1)
        projects[k.strip()] = str(Path(v).resolve())

    if not node_id:
        print("Error: --node-id is required", file=sys.stderr)
        return 2

    cfg["url"] = url
    cfg["pat"] = pat
    cfg["node_id"] = node_id
    cfg["projects"] = projects
    if args.agents:
        cfg["agents"] = args.agents
    if getattr(args, "no_knowledge", False):
        cfg["auto_knowledge"] = False

    project_spaces = dict(cfg.get("project_spaces") or {})
    kb_reports: dict[str, dict] = {}
    if pat and cfg.get("auto_knowledge", True) and not getattr(args, "no_knowledge", False):
        for room, _path_str in projects.items():
            existing = project_spaces.get(room) or {}
            try:
                res = xy_kb.ensure_project_knowledge(
                    url,
                    pat,
                    room,
                    project_space_id=str(existing.get("project_space_id") or existing.get("space_id") or ""),
                    log_space_id=str(existing.get("log_space_id") or ""),
                    auto_create=True,
                )
                if res.get("ok"):
                    project_spaces[room] = {
                        "project_space_id": res["project_space_id"],
                        "log_space_id": res["log_space_id"],
                    }
                kb_reports[room] = res
            except Exception as exc:
                kb_reports[room] = {"ok": False, "error": str(exc)}
    cfg["project_spaces"] = project_spaces
    save_config(cfg)

    active, report = xy_relay.probe_available_agents(None)
    print(f"Saved config -> {CONFIG_PATH}")
    print(f"  node_id  : {node_id}")
    print(f"  url      : {url}")
    print(f"  projects : {projects}")
    if kb_reports:
        print(f"  knowledge: {json.dumps(kb_reports, ensure_ascii=False)}")
    print(f"  CLIs     : active={active} | probe={report}")
    print("\nReady! Run `python engine/scripts/xingyu.py up` anytime to start the War Room relay.")
    return 0


def cmd_up(args: argparse.Namespace) -> int:
    cfg = load_config()
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    node_id = args.node_id or cfg["node_id"]
    projects = dict(cfg.get("projects") or {})
    for item in args.map or []:
        if "=" in item:
            k, v = item.split("=", 1)
            projects[k.strip()] = str(Path(v).resolve())
    if not projects:
        cwd = Path.cwd().resolve()
        projects[cwd.name.lower()] = str(cwd)

    if not pat:
        print("Error: PAT not configured. Run `python engine/scripts/xingyu.py init` or set XINGYU_PAT.", file=sys.stderr)
        return 2

    argv = [
        "xingyu_relay.py",
        "--url", url,
        "--pat", pat,
        "--agents", args.agents or cfg.get("agents", "auto"),
    ]
    if node_id:
        argv += ["--node-id", node_id]
    for room, path_str in projects.items():
        argv += ["--map", f"{room}={path_str}"]
    for ag, mdl in (cfg.get("default_models") or {}).items():
        argv += ["--default-model", f"{ag}={mdl}"]
    if not args.no_worktree and cfg.get("worktree", True):
        argv.append("--worktree")
    if cfg.get("enforce_lease_hook", True):
        argv.append("--enforce-lease-hook")
    if args.safe or cfg.get("safe", False):
        argv.append("--safe")
    if args.once:
        argv.append("--once")

    old_argv = sys.argv
    try:
        sys.argv = argv
        return xy_relay.main()
    finally:
        sys.argv = old_argv


def _add_unique_model(out: list[str], seen: set[str], value: object) -> None:
    s = str(value or "").strip()
    if not s or len(s) > 120:
        return
    # Guard against accidentally picking up URLs or credential strings
    if "://" in s or "sk-" in s or "bearer " in s.lower():
        return
    key = s.lower()
    if key in seen:
        return
    seen.add(key)
    out.append(s)


def detect_local_models(cfg: dict | None = None) -> dict[str, list[str]]:
    """探测本机各 CLI 实际配置的模型 ID 列表（严禁读取或返回任何 API Key/Token/auth.json）。"""
    cfg = cfg if isinstance(cfg, dict) else {}
    defaults = cfg.get("default_models") if isinstance(cfg.get("default_models"), dict) else {}
    home = Path.home()
    result: dict[str, list[str]] = {}

    def bucket(name: str) -> tuple[list[str], set[str]]:
        if name not in result:
            result[name] = []
        arr = result[name]
        return arr, {x.lower() for x in arr}

    def add(name: str, val: object) -> None:
        arr, seen = bucket(name)
        _add_unique_model(arr, seen, val)

    # 1. Seed configured defaults from ~/.xingyu/config.json first
    for ag, mdl in defaults.items():
        ak = str(ag or "").strip().lower()
        if ak and mdl:
            add(ak, mdl)

    # 2. Codex: ~/.codex/config.toml (model = "...") + ~/.codex/models_cache.json
    codex_dir = home / ".codex"
    codex_toml = codex_dir / "config.toml"
    if codex_toml.is_file():
        try:
            for ln in codex_toml.read_text(encoding="utf-8", errors="ignore").splitlines():
                m = re.match(r'^\s*model\s*=\s*["\']([^"\']+)["\']', ln)
                if m:
                    add("codex", m.group(1))
                    break
        except Exception:
            pass
    codex_cache = codex_dir / "models_cache.json"
    if codex_cache.is_file():
        try:
            obj = json.loads(codex_cache.read_text(encoding="utf-8", errors="ignore"))
            models = obj.get("models") if isinstance(obj, dict) else []
            if isinstance(models, list):
                for item in models:
                    if isinstance(item, dict):
                        add("codex", item.get("slug") or item.get("id") or item.get("name"))
        except Exception:
            pass

    # 3. Claude / claude-us / claude-zh: ~/.claude/settings.json (models only, never tokens)
    claude_settings = home / ".claude" / "settings.json"
    claude_models: list[str] = []
    if claude_settings.is_file():
        try:
            obj = json.loads(claude_settings.read_text(encoding="utf-8", errors="ignore"))
            seen_c: set[str] = set()
            if isinstance(obj, dict):
                _add_unique_model(claude_models, seen_c, obj.get("model"))
                env_map = obj.get("env") if isinstance(obj.get("env"), dict) else {}
                for k in (
                    "ANTHROPIC_MODEL",
                    "ANTHROPIC_DEFAULT_SONNET_MODEL",
                    "ANTHROPIC_DEFAULT_OPUS_MODEL",
                    "ANTHROPIC_DEFAULT_HAIKU_MODEL",
                    "ANTHROPIC_SMALL_FAST_MODEL",
                ):
                    _add_unique_model(claude_models, seen_c, env_map.get(k))
                caps = str(env_map.get("CLAUDE_CODE_MODEL_CAPABILITIES") or "")
                for part in caps.split(";"):
                    mid = part.split("=", 1)[0].strip()
                    if mid:
                        _add_unique_model(claude_models, seen_c, mid)
        except Exception:
            pass
    for alias in ("claude", "claude-us", "claude-zh"):
        for mid in claude_models:
            add(alias, mid)

    # 4. Grok: ~/.grok/config.toml (model / default_model)
    grok_toml = home / ".grok" / "config.toml"
    if grok_toml.is_file():
        try:
            for ln in grok_toml.read_text(encoding="utf-8", errors="ignore").splitlines():
                m = re.match(r'^\s*(?:default_model|model)\s*=\s*["\']([^"\']+)["\']', ln)
                if m:
                    add("grok", m.group(1))
        except Exception:
            pass

    # 5. Antigravity: extract real model IDs from recent brain transcript.jsonl headers
    agy_brain = home / ".gemini" / "antigravity" / "brain"
    if agy_brain.is_dir():
        try:
            dirs = sorted(
                (d for d in agy_brain.iterdir() if d.is_dir() and d.name != "tempmediaStorage"),
                key=lambda p: p.stat().st_mtime,
                reverse=True,
            )[:15]
            for d in dirs:
                tf = d / ".system_generated" / "logs" / "transcript.jsonl"
                if not tf.is_file():
                    continue
                try:
                    with tf.open("r", encoding="utf-8", errors="ignore") as fp:
                        for i in range(40):
                            ln = fp.readline()
                            if not ln:
                                break
                            if '"model"' not in ln:
                                continue
                            try:
                                row = json.loads(ln)
                                add("agy", row.get("model"))
                            except Exception:
                                pass
                except Exception:
                    pass
        except Exception:
            pass

    # 6. Gemini CLI & OpenCode config model fields
    gemini_settings = home / ".gemini" / "settings.json"
    if gemini_settings.is_file():
        try:
            obj = json.loads(gemini_settings.read_text(encoding="utf-8", errors="ignore"))
            if isinstance(obj, dict):
                if isinstance(obj.get("model"), str):
                    add("gemini", obj.get("model"))
                elif isinstance(obj.get("model"), dict):
                    add("gemini", obj["model"].get("name"))
                if isinstance(obj.get("selectedModel"), str):
                    add("gemini", obj.get("selectedModel"))
        except Exception:
            pass
    oc_cfg = home / ".config" / "opencode" / "opencode.json"
    if oc_cfg.is_file():
        try:
            obj = json.loads(oc_cfg.read_text(encoding="utf-8", errors="ignore"))
            if isinstance(obj, dict):
                add("opencode", obj.get("model"))
                add("opencode", obj.get("small_model"))
        except Exception:
            pass

    return result


def cmd_agents(args: argparse.Namespace) -> int:
    cfg = load_config()
    active, report = xy_relay.probe_available_agents(None, skip_wsl=bool(getattr(args, "no_wsl", False)))
    custom = xy_relay.load_custom_agents()
    print(json.dumps({
        "custom_registry_path": str(xy_relay.CUSTOM_AGENTS_PATH),
        "custom_adapters": list(custom.keys()),
        "active_agents": active,
        "probe_report": report,
        "local_models": detect_local_models(cfg),
        "default_models": cfg.get("default_models") or {},
    }, ensure_ascii=False, indent=2))
    return 0


def cmd_status(args: argparse.Namespace) -> int:
    cfg = load_config()
    active, report = xy_relay.probe_available_agents(None)
    out: dict = {
        "config_path": str(CONFIG_PATH),
        "configured": CONFIG_PATH.exists(),
        "node_id": cfg.get("node_id") or "(unset)",
        "projects": cfg.get("projects") or {},
        "local_clis": {"active": active, "probe": report},
    }
    pat = args.pat or cfg.get("pat", "")
    url = (args.url or cfg.get("url", xy_relay.DEFAULT_MCP_URL)).rstrip("/")
    if pat:
        base = url[:-4] if url.endswith("/mcp") else url
        room_q = f"?room={args.room}" if args.room else ""
        ov_url = f"{base}/api/engine/api/v1/war-room/overview{room_q}"
        try:
            req = urllib.request.Request(
                ov_url,
                headers={"Authorization": f"Bearer {pat}", "User-Agent": "XingyuCLI/2.6"},
            )
            with urllib.request.urlopen(req, timeout=12) as resp:
                ov = json.loads(resp.read().decode("utf-8", "replace"))
            out["cloud_war_room"] = {
                "active_rooms": ov.get("active_rooms", []),
                "online_relays": [
                    {"node_id": n.get("node_id"), "rooms": n.get("rooms"), "agents": n.get("agents")}
                    for n in ov.get("online_relays", [])
                ],
                "pending_decisions": len(ov.get("pending_decisions", [])),
                "active_leases": len(ov.get("active_leases", [])),
                "recent_decisions": len(ov.get("recent_decisions", [])),
                "health_summary": (ov.get("knowledge_health") or {}).get("summary", {}),
            }
        except Exception as exc:
            out["cloud_war_room_error"] = str(exc)
    print(json.dumps(out, ensure_ascii=False, indent=2))
    return 0


def cmd_sessions(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    if args.action == "list":
        agents = [a.strip().lower() for a in args.agents.split(",") if a.strip()]
        items = xy_sess.discover_sessions(repo_dir, agents=agents, limit=args.limit)
        print(json.dumps({"dir": str(repo_dir), "count": len(items), "sessions": items}, ensure_ascii=False, indent=2))
        return 0
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    if args.action == "attach":
        if not args.id or not args.agent:
            print("Error: --id and --agent are required for attach", file=sys.stderr)
            return 2
        res = xy_sess.resolve_session_for_dispatch(
            room=room, session_name=args.session, agent=args.agent, repo_dir=repo_dir,
            explicit_native_id=args.id, session_title=args.title,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0
    if args.action == "auto-attach":
        if not args.agent:
            print("Error: --agent is required for auto-attach", file=sys.stderr)
            return 2
        res = xy_sess.resolve_session_for_dispatch(
            room=room, session_name=args.session, agent=args.agent, repo_dir=repo_dir,
            session_title=args.title or args.query, auto_attach=True, task_body=args.query,
        )
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0
    return 0


def cmd_local_sessions(args: argparse.Namespace) -> int:
    """Batch scan local CLI sessions for project directories (stdin: {"paths": [...]})."""
    raw = sys.stdin.read() if not sys.stdin.isatty() else ""
    try:
        req = json.loads(raw) if raw.strip() else {}
    except Exception:
        req = {}
    paths = req.get("paths") if isinstance(req, dict) else []
    out: dict = {}
    # One SQLite connection for all cached project summaries; only missing/stale
    # projects fall through to a filesystem sync below.
    try:
        cached_batch = xy_sidx.cached_summaries([p for p in (paths or []) if isinstance(p, str)])
    except Exception:
        cached_batch = {}
    for p in (paths or []):
        if not isinstance(p, str) or not p.strip():
            continue
        try:
            pp = Path(p).resolve()
        except Exception:
            pp = Path(p)
        if not pp.is_dir():
            out[p] = {"count": 0, "agents": [], "sessions": []}
            continue
        try:
            cached = cached_batch.get(p) or {}
            if not cached.get("indexed_at"):
                cached = xy_sidx.cached_summary(pp)
            if cached.get("indexed_at"):
                out[p] = cached
            else:
                out[p] = xy_sidx.sync_project(pp, force=True)
        except Exception:
            try:
                out[p] = xy_sidx.sync_project(pp)
            except Exception:
                try:
                    out[p] = xy_sess.summarize_project_sessions(pp)
                except Exception:
                    out[p] = {"count": 0, "agents": [], "sessions": []}
    print(json.dumps(out, ensure_ascii=False))
    return 0


def cmd_session_query(args: argparse.Namespace) -> int:
    """Query indexed local sessions (stdin: {project_dir, query, agent, page, page_size, refresh})."""
    raw = sys.stdin.read() if not sys.stdin.isatty() else ""
    try:
        req = json.loads(raw) if raw.strip() else {}
    except Exception:
        req = {}
    project_dir = str(req.get("project_dir") or req.get("cwd") or "").strip()
    if not project_dir or project_dir == "__all__":
        project_dir = "*"
    try:
        page = int(req.get("page") or 1)
    except Exception:
        page = 1
    try:
        page_size = int(req.get("page_size") or 25)
    except Exception:
        page_size = 25
    out = xy_sidx.query_sessions(
        project_dir,
        query=str(req.get("query") or ""),
        agent=str(req.get("agent") or ""),
        page=page,
        page_size=page_size,
        refresh=bool(req.get("refresh")),
        cursor=str(req.get("cursor") or ""),
    )
    print(json.dumps(out, ensure_ascii=False))
    return 0


def cmd_session_detail(args: argparse.Namespace) -> int:
    """Read one local CLI session transcript (stdin: {"agent","id","cwd","before_seq","limit"})."""
    raw = sys.stdin.read() if not sys.stdin.isatty() else ""
    try:
        req = json.loads(raw) if raw.strip() else {}
    except Exception:
        req = {}
    agent = str(req.get("agent") or "").strip().lower()
    sid = str(req.get("id") or "").strip()
    cwd = str(req.get("cwd") or "").strip()
    try:
        repo = Path(cwd).resolve() if cwd else Path.cwd()
    except Exception:
        repo = Path(cwd or ".")
    before_seq = req.get("before_seq")
    if before_seq is not None:
        try:
            before_seq = int(before_seq)
        except Exception:
            before_seq = None
    try:
        limit = int(req.get("limit") or 80)
    except Exception:
        limit = 80
    out = None
    if not req.get("no_index"):
        try:
            out = xy_sidx.get_indexed_detail(agent, sid, repo, limit=limit, before_seq=before_seq)
        except Exception:
            out = None
    if out is None:
        out = xy_sess.read_session_detail(agent, sid, repo)
    print(json.dumps(out, ensure_ascii=False))
    return 0


def cmd_session_delete(args: argparse.Namespace) -> int:
    """Delete one local CLI session from the native store and SQLite index (stdin JSON)."""
    raw = sys.stdin.read() if not sys.stdin.isatty() else ""
    try:
        req = json.loads(raw) if raw.strip() else {}
    except Exception:
        req = {}
    agent = str(req.get("agent") or "").strip().lower()
    sid = str(req.get("id") or "").strip()
    cwd = str(req.get("cwd") or "").strip()
    try:
        repo = Path(cwd).resolve() if cwd else Path.cwd()
    except Exception:
        repo = Path(cwd or ".")
    out = xy_sidx.delete_session(agent, sid, repo)
    print(json.dumps(out, ensure_ascii=False))
    return 0


def cmd_brief(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    space_info = (cfg.get("project_spaces") or {}).get(room) or {}
    brief = xy_ctx.sync_project_brief(
        args.url or cfg["url"],
        args.pat or cfg["pat"],
        room,
        repo_dir,
        space_id=str(space_info.get("project_space_id") or space_info.get("space_id") or ""),
        max_chars=args.max_chars,
        force=args.force,
    )
    print(brief)
    return 0


def cmd_worktrees(args: argparse.Namespace) -> int:
    repo_dir = Path(args.dir).resolve()
    print(json.dumps({"repo": str(repo_dir), "worktrees": xy_mg.list_worktrees(repo_dir, args.base)}, ensure_ascii=False, indent=2))
    return 0


def cmd_review(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.post_room or (infer_room_for_dir(cfg, repo_dir) if args.post else "")
    res = xy_mg.run_cross_review(
        repo_dir,
        args.branch,
        base_ref=args.base,
        reviewer=args.reviewer,
        test_cmd=args.test_cmd,
        url=args.url or cfg["url"],
        pat=args.pat or cfg["pat"],
        post_room=room,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res["approved"] else 1


def cmd_merge(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    res = xy_mg.squash_merge_branch(
        repo_dir, args.branch, target=args.target, commit_msg=args.message, prune=args.prune
    )
    if res.get("ok") and cfg.get("auto_knowledge", True) and not getattr(args, "no_knowledge", False):
        url = cfg.get("url", "")
        pat = cfg.get("pat", "")
        room = infer_room_for_dir(cfg, repo_dir)
        space_info = (cfg.get("project_spaces") or {}).get(room) or {}
        proj_sp = str(space_info.get("project_space_id") or space_info.get("space_id") or "")
        log_sp = str(space_info.get("log_space_id") or "")
        if url and pat and proj_sp and log_sp:
            try:
                summary = res.get("commit_msg") or f"合流分支 {args.branch}"
                if res.get("diff_stat"):
                    first_stat = res["diff_stat"].splitlines()[-1].strip()
                    summary = f"{summary}（{first_stat}）"
                kb_res = xy_kb.record_daily_entry(
                    url,
                    pat,
                    room=room,
                    project_space_id=proj_sp,
                    log_space_id=log_sp,
                    section_key="milestones",
                    entry_title=f"合流 {args.branch} -> {args.target}",
                    summary=summary,
                    ref=str(res.get("commit_sha") or args.branch),
                    check_contradictions=True,
                )
                res["knowledge_sync"] = kb_res
            except Exception as exc:
                res["knowledge_sync"] = {"ok": False, "error": str(exc)}
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res["ok"] else 1


def cmd_distill(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` first.", file=sys.stderr)
        return 2
    project_spaces = dict(cfg.get("project_spaces") or {})
    existing = project_spaces.get(room) or {}
    ensured = xy_kb.ensure_project_knowledge(
        url,
        pat,
        room,
        project_space_id=str(existing.get("project_space_id") or existing.get("space_id") or ""),
        log_space_id=str(existing.get("log_space_id") or ""),
        auto_create=True,
    )
    if not ensured.get("ok"):
        print(json.dumps(ensured, ensure_ascii=False, indent=2))
        return 1
    project_spaces[room] = {
        "project_space_id": ensured["project_space_id"],
        "log_space_id": ensured["log_space_id"],
    }
    cfg["project_spaces"] = project_spaces
    save_config(cfg)

    remember_key = f"{room}:{xy_kb.slugify_room(args.title)}" if args.remember else ""
    res = xy_kb.record_daily_entry(
        url,
        pat,
        room=room,
        project_space_id=ensured["project_space_id"],
        log_space_id=ensured["log_space_id"],
        section_key=args.section,
        entry_title=args.title,
        summary=args.summary,
        agent=args.agent,
        module=args.module,
        tags=args.tags,
        anchors=args.anchors,
        reason=args.reason,
        ref=args.ref,
        check_contradictions=not args.skip_contradiction_check,
        remember_key=remember_key,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_raw(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` first.", file=sys.stderr)
        return 2
    project_spaces = dict(cfg.get("project_spaces") or {})
    existing = project_spaces.get(room) or {}
    ensured = xy_kb.ensure_project_knowledge(
        url,
        pat,
        room,
        project_space_id=str(existing.get("project_space_id") or existing.get("space_id") or ""),
        log_space_id=str(existing.get("log_space_id") or ""),
        auto_create=True,
    )
    if not ensured.get("ok"):
        print(json.dumps(ensured, ensure_ascii=False, indent=2))
        return 1
    project_spaces[room] = {
        "project_space_id": ensured["project_space_id"],
        "log_space_id": ensured["log_space_id"],
    }
    cfg["project_spaces"] = project_spaces
    save_config(cfg)

    res = xy_kb.record_raw_note(
        url,
        pat,
        room=room,
        project_space_id=ensured["project_space_id"],
        log_space_id=ensured["log_space_id"],
        agent=args.agent,
        section_key=args.section,
        entry_title=args.title,
        summary=args.summary,
        module=args.module,
        tags=args.tags,
        anchors=args.anchors,
        reason=args.reason,
        ref=args.ref,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_daily(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` first.", file=sys.stderr)
        return 2
    project_spaces = dict(cfg.get("project_spaces") or {})
    existing = project_spaces.get(room) or {}
    ensured = xy_kb.ensure_project_knowledge(
        url,
        pat,
        room,
        project_space_id=str(existing.get("project_space_id") or existing.get("space_id") or ""),
        log_space_id=str(existing.get("log_space_id") or ""),
        auto_create=False,
    )
    if not ensured.get("ok"):
        print(json.dumps(ensured, ensure_ascii=False, indent=2))
        return 1
    day_obj = None
    if args.date:
        import datetime as _dt
        day_obj = _dt.date.fromisoformat(args.date)
    res = xy_kb.consolidate_daily_from_raw(
        url,
        pat,
        room=room,
        project_space_id=ensured["project_space_id"],
        log_space_id=ensured["log_space_id"],
        day=day_obj,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_curate(args: argparse.Namespace) -> int:
    import datetime as _dt

    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    node_id = args.node_id or cfg.get("node_id", "")
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` first.", file=sys.stderr)
        return 2
    project_spaces = dict(cfg.get("project_spaces") or {})
    existing = project_spaces.get(room) or {}
    ensured = xy_kb.ensure_project_knowledge(
        url,
        pat,
        room,
        project_space_id=str(existing.get("project_space_id") or existing.get("space_id") or ""),
        log_space_id=str(existing.get("log_space_id") or ""),
        auto_create=False,
    )
    if not ensured.get("ok"):
        print(json.dumps(ensured, ensure_ascii=False, indent=2))
        return 1
    day_str = args.date.strip() or _dt.date.today().isoformat()
    prompt = xy_kb.build_curator_dispatch_prompt(
        room=room,
        log_space_id=ensured["log_space_id"],
        day_str=day_str,
        repo_dir=str(repo_dir),
    )
    curator_agent = (args.agent or "auto").strip().lower()
    if curator_agent == "auto":
        avail, _ = xy_relay.probe_available_agents(None)
        curator_agent = avail[0] if avail else "codex"
    curator_model = (args.model or (cfg.get("default_models") or {}).get(curator_agent, "")).strip()
    dispatch_args: dict = {
        "room": room,
        "from_agent": "commander",
        "to_agent": curator_agent,
        "kind": "dispatch",
        "session": "curator",
        "session_title": f"{room} 知识整理员",
        "body": prompt,
    }
    if curator_model:
        dispatch_args["model"] = curator_model
    if node_id:
        dispatch_args["target_node"] = node_id
    res = xy_kb.mcp_call(url, pat, "room_post", dispatch_args)
    print(json.dumps({"ok": True, "session": "curator", "agent": curator_agent, "model": curator_model or "(default)", "dispatch": res}, ensure_ascii=False, indent=2))
    return 0


def cmd_weekly(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` first.", file=sys.stderr)
        return 2
    project_spaces = dict(cfg.get("project_spaces") or {})
    existing = project_spaces.get(room) or {}
    ensured = xy_kb.ensure_project_knowledge(
        url,
        pat,
        room,
        project_space_id=str(existing.get("project_space_id") or existing.get("space_id") or ""),
        log_space_id=str(existing.get("log_space_id") or ""),
        auto_create=False,
    )
    if not ensured.get("ok"):
        print(json.dumps(ensured, ensure_ascii=False, indent=2))
        return 1
    res = xy_kb.sync_weekly_summary(
        url,
        pat,
        room=room,
        log_space_id=ensured["log_space_id"],
        week_label=args.week,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_monthly(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` first.", file=sys.stderr)
        return 2
    project_spaces = dict(cfg.get("project_spaces") or {})
    existing = project_spaces.get(room) or {}
    ensured = xy_kb.ensure_project_knowledge(
        url,
        pat,
        room,
        project_space_id=str(existing.get("project_space_id") or existing.get("space_id") or ""),
        log_space_id=str(existing.get("log_space_id") or ""),
        auto_create=False,
    )
    if not ensured.get("ok"):
        print(json.dumps(ensured, ensure_ascii=False, indent=2))
        return 1
    res = xy_kb.sync_monthly_summary(
        url,
        pat,
        room=room,
        log_space_id=ensured["log_space_id"],
        month_label=args.month,
        force=args.force,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_bootstrap(args: argparse.Namespace) -> int:
    cfg = load_config()
    url = args.url or cfg.get("url", "")
    pat = args.pat or cfg.get("pat", "")
    room = args.room or infer_room_for_dir(cfg, Path(args.dir))
    project_dir = Path(args.dir).resolve()
    if args.check:
        need = xy_boot.needs_bootstrap(project_dir, args.agent, room)
        print(json.dumps({
            "needs_bootstrap": need,
            "agent": args.agent,
            "room": room,
            "manifest": str(xy_boot.manifest_path(project_dir, args.agent)),
        }, ensure_ascii=False, indent=2))
        return 1 if need else 0
    sp = (cfg.get("project_spaces") or {}).get(room) or {}
    project_space_id = args.project_space_id or str(sp.get("project_space_id") or sp.get("space_id") or "")
    res = xy_boot.bootstrap_project(
        project_dir,
        args.agent,
        room,
        url=url,
        pat=pat,
        project_space_id=project_space_id,
        agent_dir_override=args.agent_dir,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0


def cmd_bootstrap_publish(args: argparse.Namespace) -> int:
    cfg = load_config()
    url = args.url or cfg.get("url", "")
    pat = args.pat or cfg.get("pat", "")
    try:
        bundle = json.loads(Path(args.file).read_text(encoding="utf-8"))
    except Exception as exc:
        print(json.dumps({"ok": False, "error": f"failed to read bundle JSON: {exc}"}, ensure_ascii=False))
        return 1
    room = args.room or infer_room_for_dir(cfg, Path("."))
    sp = (cfg.get("project_spaces") or {}).get(room) or {}
    project_space_id = args.project_space_id or str(sp.get("project_space_id") or sp.get("space_id") or "")
    res = xy_boot.publish_bundle(
        url, pat, scope=args.scope, bundle=bundle, room=room, agent=args.agent,
        space_id=args.space_id, project_space_id=project_space_id,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def _curator_config_from_args(args: argparse.Namespace) -> dict:
    cfg = load_config()
    ccfg = dict(cfg.get("curator") or {})
    if getattr(args, "backend", ""):
        ccfg["backend"] = args.backend
    if getattr(args, "base_url", ""):
        ccfg.setdefault("model", {})["base_url"] = args.base_url
    if getattr(args, "model_name", ""):
        ccfg.setdefault("model", {})["model"] = args.model_name
    if getattr(args, "api_key_env", ""):
        ccfg.setdefault("model", {})["api_key_env"] = args.api_key_env
    if getattr(args, "cli_command", None):
        ccfg["backend"] = "cli"
        ccfg.setdefault("cli", {})["command"] = list(args.cli_command)
    cfg["curator"] = ccfg
    return cfg


def cmd_curator_summary(args: argparse.Namespace) -> int:
    cfg = _curator_config_from_args(args)
    room = args.room or infer_room_for_dir(cfg, Path(args.dir))
    sp = (cfg.get("project_spaces") or {}).get(room) or {}
    project_space_id = getattr(args, "project_space_id", "") or str(sp.get("project_space_id") or sp.get("space_id") or "")
    log_space_id = getattr(args, "log_space_id", "") or str(sp.get("log_space_id") or "")
    url = args.url or cfg.get("url", "")
    pat = args.pat or cfg.get("pat", "")
    project_dir = Path(args.dir).resolve()
    if args.layer == "daily":
        res = xy_curator.summarize_daily(
            project_dir, room, args.date or None, config=cfg, url=url, pat=pat,
            project_space_id=project_space_id, log_space_id=log_space_id, force=args.force,
        )
    elif args.layer == "weekly":
        res = xy_curator.summarize_weekly(
            project_dir, room, args.week or "", config=cfg, url=url, pat=pat,
            project_space_id=project_space_id, log_space_id=log_space_id, force=args.force,
        )
    else:
        res = xy_curator.summarize_monthly(
            project_dir, room, args.month or "", config=cfg, url=url, pat=pat,
            project_space_id=project_space_id, log_space_id=log_space_id, force=args.force,
        )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_curator_watch(args: argparse.Namespace) -> int:
    cfg = _curator_config_from_args(args)
    room = args.room or infer_room_for_dir(cfg, Path(args.dir))
    sp = (cfg.get("project_spaces") or {}).get(room) or {}
    project_space_id = getattr(args, "project_space_id", "") or str(sp.get("project_space_id") or sp.get("space_id") or "")
    log_space_id = getattr(args, "log_space_id", "") or str(sp.get("log_space_id") or "")
    url = args.url or cfg.get("url", "")
    pat = args.pat or cfg.get("pat", "")
    project_dir = Path(args.dir).resolve()
    iterations = 1 if args.once else int(args.max_iterations or 0)
    count = 0
    while True:
        results = xy_curator.process_ready_batches(
            project_dir, config=cfg, url=url, pat=pat,
            project_space_id=project_space_id, log_space_id=log_space_id,
        )
        if args.once or results:
            print(json.dumps(results, ensure_ascii=False, indent=2))
        count += 1
        if iterations and count >= iterations:
            break
        import time as _time
        _time.sleep(max(1.0, float(args.interval)))
    return 0


def cmd_pipeline(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    node_id = cfg.get("node_id", "")
    author_model = args.model or (cfg.get("default_models") or {}).get(args.author, "")
    guards = xy_orch.GuardConfig(
        max_rounds=args.max_rounds,
        max_duration_sec=args.max_duration,
        stagnation_limit=args.stagnation_limit,
    )
    res = xy_orch.run_bounded_pipeline(
        url=url,
        pat=pat,
        room=room,
        repo_dir=repo_dir,
        author_agent=args.author,
        task_body=args.task,
        session_name=args.session,
        base_ref=args.base,
        reviewer_agent=args.reviewer,
        author_model=author_model,
        test_cmd=args.test_cmd,
        guards=guards,
        auto_merge=args.auto_merge,
        auto_curate=args.auto_curate,
        curator_agent=args.curator,
        node_id=node_id,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_parallel(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    node_id = cfg.get("node_id", "")
    spec = json.loads(Path(args.spec).read_text(encoding="utf-8"))
    res = xy_orch.run_parallel_workstreams(
        url=url,
        pat=pat,
        room=room,
        repo_dir=repo_dir,
        spec=spec,
        base_ref=args.base,
        test_cmd=args.test_cmd,
        auto_merge=args.auto_merge,
        auto_curate=args.auto_curate,
        curator_agent=args.curator,
        node_id=node_id,
        default_models=cfg.get("default_models") or {},
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_discuss(args: argparse.Namespace) -> int:
    cfg = load_config()
    raw_dir = (args.dir or "").strip()
    work_dir = Path(raw_dir).resolve() if raw_dir else None
    room = (args.room or "").strip()
    if not room:
        if work_dir is not None:
            room = infer_room_for_dir(cfg, work_dir)
        else:
            print("Error: --room is required when --dir is not specified.", file=sys.stderr)
            return 2

    topic = (args.topic or "").strip()
    if args.prompt_file:
        pf = Path(args.prompt_file).resolve()
        if not pf.is_file():
            print(f"Error: prompt file not found: {pf}", file=sys.stderr)
            return 2
        file_topic = pf.read_text(encoding="utf-8").strip()
        topic = f"{topic}\n\n{file_topic}".strip() if topic else file_topic
    if not topic:
        print("Error: provide --topic or --prompt-file.", file=sys.stderr)
        return 2

    prior_ctx = ""
    if args.context_file:
        cf = Path(args.context_file).resolve()
        if not cf.is_file():
            print(f"Error: context file not found: {cf}", file=sys.stderr)
            return 2
        prior_ctx = cf.read_text(encoding="utf-8")

    participants = list(args.participant or [])
    if not participants:
        avail, _ = xy_relay.probe_available_agents(None)
        participants = avail
    if not participants:
        print("Error: no participants specified (-p) and no local CLIs detected.", file=sys.stderr)
        return 2

    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` or set XINGYU_PAT.", file=sys.stderr)
        return 2

    timeout_sec = max(0, int(args.timeout or 0))

    existing_sp = (cfg.get("project_spaces") or {}).get(room) or {}
    ensure_spaces = bool(cfg.get("auto_knowledge", True)) and not args.no_knowledge
    res = xy_orch.run_roundtable_discussion(
        url=url,
        pat=pat,
        room=room,
        topic=topic,
        participants=participants,
        work_dir=work_dir,
        session_name=args.session,
        session_title=args.title,
        round_label=args.round_label,
        prior_context=prior_ctx,
        timeout_sec=timeout_sec,
        default_models=cfg.get("default_models") or {},
        ensure_spaces=ensure_spaces,
        record_raw=ensure_spaces and not args.no_raw,
        project_space_id=str(existing_sp.get("project_space_id") or existing_sp.get("space_id") or ""),
        log_space_id=str(existing_sp.get("log_space_id") or ""),
        node_id=str(cfg.get("node_id") or ""),
    )
    sp_info = res.get("spaces") or {}
    if sp_info.get("ok") and sp_info.get("project_space_id") and sp_info.get("log_space_id"):
        ps_map = dict(cfg.get("project_spaces") or {})
        if ps_map.get(room) != {
            "project_space_id": sp_info["project_space_id"],
            "log_space_id": sp_info["log_space_id"],
        }:
            ps_map[room] = {
                "project_space_id": sp_info["project_space_id"],
                "log_space_id": sp_info["log_space_id"],
            }
            cfg["project_spaces"] = ps_map
            save_config(cfg)

    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if (res.get("ok") or res.get("partial_ok")) else 1


def cmd_rewind(args: argparse.Namespace) -> int:
    cfg = load_config()
    raw_dir = (args.dir or ".").strip()
    repo_dir = Path(raw_dir).resolve()
    room = (args.room or "").strip() or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` or set XINGYU_PAT.", file=sys.stderr)
        return 2

    if args.restore:
        res = xy_relay.mcp_call(url, pat, "room_rewind", {
            "room": room,
            "action": "restore",
            "batch_id": args.restore.strip(),
        })
        print(json.dumps(res, ensure_ascii=False, indent=2))
        return 0 if res.get("ok") else 1

    action = "retract_one" if args.retract else "rewind_to"
    anchor = (args.retract or args.to or "").strip()
    if not anchor:
        print("Error: provide --to <message_id>, --retract <message_id>, or --restore <batch_id>.", file=sys.stderr)
        return 2

    payload = {
        "room": room,
        "session": (args.session or "").strip(),
        "action": action,
        "mode": args.mode,
        "reason": (args.reason or "").strip(),
    }
    if action == "retract_one":
        payload["retract_id"] = anchor
    else:
        payload["to_message_id"] = anchor

    res = xy_relay.mcp_call(url, pat, "room_rewind", payload)
    local_res: dict = {}
    if res.get("ok") and args.mode == "full":
        local_res = xy_rewind.apply_pending_rewind_locally(
            url=url,
            pat=pat,
            room=room,
            repo_dir=repo_dir,
            rewind_item=res,
            use_worktree=bool(cfg.get("worktree", True)) and not args.no_worktree,
            mcp_call_fn=xy_relay.mcp_call,
            resolve_work_dir_fn=lambda rd, rm, ss, ag: xy_relay.ensure_worktree(rd, rm, ss, ag)[0],
        )
    print(json.dumps({"cloud": res, "local": local_res}, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_watch(args: argparse.Namespace) -> int:
    return xy_stream.watch_local_streams(
        room=(args.room or "").strip(),
        interval=float(args.interval or 0.6),
        once=bool(args.once),
    )


def cmd_doctor(args: argparse.Namespace) -> int:
    cfg = load_config()
    if args.url:
        cfg["url"] = args.url
    if args.pat:
        cfg["pat"] = args.pat
    res = xy_doc.run_doctor(cfg=cfg, apply_fix=args.fix)
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def cmd_promote(args: argparse.Namespace) -> int:
    cfg = load_config()
    repo_dir = Path(args.dir).resolve()
    room = args.room or infer_room_for_dir(cfg, repo_dir)
    url = args.url or cfg["url"]
    pat = args.pat or cfg["pat"]
    if not pat:
        print("Error: PAT not configured. Run `xingyu.py init` first.", file=sys.stderr)
        return 2
    existing = (cfg.get("project_spaces") or {}).get(room) or {}
    ensured = xy_kb.ensure_project_knowledge(
        url,
        pat,
        room,
        project_space_id=str(existing.get("project_space_id") or existing.get("space_id") or ""),
        log_space_id=str(existing.get("log_space_id") or ""),
        auto_create=False,
    )
    if not ensured.get("ok"):
        print(json.dumps(ensured, ensure_ascii=False, indent=2))
        return 1
    res = xy_kb.promote_entry_to_tier1(
        url,
        pat,
        room=room,
        project_space_id=ensured["project_space_id"],
        log_space_id=ensured["log_space_id"],
        entry_id=args.entry_id,
        force=args.force,
    )
    print(json.dumps(res, ensure_ascii=False, indent=2))
    return 0 if res.get("ok") else 1


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(
        prog="xingyu",
        description="XINGYU Unified Local CLI — init | up | status | sessions | brief | worktrees | review | merge",
    )
    sub = p.add_subparsers(dest="cmd", required=True)

    p_init = sub.add_parser("init", help="One-time setup (~/.xingyu/config.json)")
    p_init.add_argument("--url", default="")
    p_init.add_argument("--pat", default="")
    p_init.add_argument("--node-id", default="")
    p_init.add_argument("--map", action="append", default=[], help="room=path (repeatable)")
    p_init.add_argument("--agents", default="auto")
    p_init.add_argument("--no-knowledge", action="store_true", help="Disable auto project Space & ADR Hub creation")
    p_init.set_defaults(func=cmd_init)

    p_up = sub.add_parser("up", help="Start the local multi-agent Relay daemon")
    p_up.add_argument("--url", default="")
    p_up.add_argument("--pat", default="")
    p_up.add_argument("--node-id", default="")
    p_up.add_argument("--map", action="append", default=[])
    p_up.add_argument("--agents", default="")
    p_up.add_argument("--no-worktree", action="store_true")
    p_up.add_argument("--safe", action="store_true")
    p_up.add_argument("--once", action="store_true")
    p_up.set_defaults(func=cmd_up)

    p_ag = sub.add_parser("agents", help="List all built-in + ~/.xingyu/agents.json pluggable CLI adapters and their live probe status")
    p_ag.add_argument("--no-wsl", action="store_true", help="Skip wsl.exe probes so Windows UI polling does not wake the WSL VM")
    p_ag.set_defaults(func=cmd_agents)

    p_st = sub.add_parser("status", help="Show local CLI probe + cloud War Room overview")
    p_st.add_argument("--room", default="")
    p_st.add_argument("--url", default="")
    p_st.add_argument("--pat", default="")
    p_st.set_defaults(func=cmd_status)

    p_se = sub.add_parser("sessions", help="Discover, attach & unify existing local CLI sessions")
    p_se.add_argument("action", choices=["list", "attach", "auto-attach"])
    p_se.add_argument("--dir", default=".")
    p_se.add_argument("--room", default="")
    p_se.add_argument("--session", default="default")
    p_se.add_argument("--agent", default="")
    p_se.add_argument("--agents", default="claude,codex,agy")
    p_se.add_argument("--id", default="")
    p_se.add_argument("--query", default="")
    p_se.add_argument("--title", default="")
    p_se.add_argument("--limit", type=int, default=15)
    p_se.set_defaults(func=cmd_sessions)

    p_ls = sub.add_parser("local-sessions", help="Batch scan local CLI sessions by project directory (stdin JSON)")
    p_ls.set_defaults(func=cmd_local_sessions)

    p_sd = sub.add_parser("session-detail", help="Read one local CLI session transcript (stdin JSON)")
    p_sd.set_defaults(func=cmd_session_detail)

    p_sq = sub.add_parser("session-query", help="Query SQLite+FTS5 session index with pagination (stdin JSON)")
    p_sq.set_defaults(func=cmd_session_query)

    p_sdel = sub.add_parser("session-delete", help="Delete a local CLI session from native storage and index (stdin JSON)")
    p_sdel.set_defaults(func=cmd_session_delete)

    p_br = sub.add_parser("brief", help="Sync & display compact per-project brief (.xingyu-context.md)")
    p_br.add_argument("--dir", default=".")
    p_br.add_argument("--room", default="")
    p_br.add_argument("--url", default="")
    p_br.add_argument("--pat", default="")
    p_br.add_argument("--max-chars", type=int, default=xy_ctx.DEFAULT_MAX_CHARS)
    p_br.add_argument("--force", action="store_true")
    p_br.set_defaults(func=cmd_brief)

    p_wt = sub.add_parser("worktrees", help="List active .xingyu-worktrees/ agent branches")
    p_wt.add_argument("--dir", default=".")
    p_wt.add_argument("--base", default="main")
    p_wt.set_defaults(func=cmd_worktrees)

    p_rv = sub.add_parser("review", help="Run cross-model read-only review + optional tests")
    p_rv.add_argument("branch")
    p_rv.add_argument("--dir", default=".")
    p_rv.add_argument("--base", default="main")
    p_rv.add_argument("--reviewer", default="")
    p_rv.add_argument("--test-cmd", default="")
    p_rv.add_argument("--post", action="store_true", help="Post review card to inferred War Room")
    p_rv.add_argument("--post-room", default="")
    p_rv.add_argument("--url", default="")
    p_rv.add_argument("--pat", default="")
    p_rv.set_defaults(func=cmd_review)

    p_mg = sub.add_parser("merge", help="Squash-merge an approved agent branch into target")
    p_mg.add_argument("branch")
    p_mg.add_argument("--dir", default=".")
    p_mg.add_argument("--target", default="main")
    p_mg.add_argument("--message", default="")
    p_mg.add_argument("--prune", action="store_true")
    p_mg.add_argument("--no-knowledge", action="store_true", help="Skip auto milestone writeback to project ADR Hub")
    p_mg.set_defaults(func=cmd_merge)

    p_raw = sub.add_parser("raw", help="Write an agent's own isolated daily raw note (raw-YYYY-MM-DD-<agent>)")
    p_raw.add_argument("--dir", default=".")
    p_raw.add_argument("--room", default="")
    p_raw.add_argument("--agent", required=True, help="Writer agent handle (codex / grok / agy / claude)")
    p_raw.add_argument("--section", choices=["rules", "adr", "milestones"], default="adr")
    p_raw.add_argument("--title", required=True)
    p_raw.add_argument("--summary", required=True)
    p_raw.add_argument("--module", default="")
    p_raw.add_argument("--tags", default="", help="Comma-separated tags, e.g. idempotency,concurrency")
    p_raw.add_argument("--anchors", default="", help="Comma-separated code/error anchors, e.g. src/Foo.java#L10,ERR_CODE")
    p_raw.add_argument("--reason", default="")
    p_raw.add_argument("--ref", default="")
    p_raw.add_argument("--url", default="")
    p_raw.add_argument("--pat", default="")
    p_raw.set_defaults(func=cmd_raw)

    p_dy = sub.add_parser("daily", help="Consolidate all per-agent raw-YYYY-MM-DD-* notes into daily-YYYY-MM-DD")
    p_dy.add_argument("--dir", default=".")
    p_dy.add_argument("--room", default="")
    p_dy.add_argument("--date", default="", help="Date YYYY-MM-DD (default: today)")
    p_dy.add_argument("--url", default="")
    p_dy.add_argument("--pat", default="")
    p_dy.set_defaults(func=cmd_daily)

    p_cu = sub.add_parser("curate", help="Dispatch a dedicated Knowledge Curator in isolated session=curator")
    p_cu.add_argument("--dir", default=".")
    p_cu.add_argument("--room", default="")
    p_cu.add_argument("--agent", default="auto", help="Designated curator CLI (default: auto-detect available CLI)")
    p_cu.add_argument("--model", default="", help="Optional curator model chosen by the user")
    p_cu.add_argument("--date", default="", help="Date YYYY-MM-DD (default: today)")
    p_cu.add_argument("--node-id", default="")
    p_cu.add_argument("--url", default="")
    p_cu.add_argument("--pat", default="")
    p_cu.set_defaults(func=cmd_curate)

    p_ds = sub.add_parser("distill", help="Record a clean daily entry (ADR/rule/milestone) into Tier-2 War Room log space")
    p_ds.add_argument("--dir", default=".")
    p_ds.add_argument("--room", default="")
    p_ds.add_argument("--agent", default="")
    p_ds.add_argument("--section", choices=["rules", "adr", "milestones"], default="adr")
    p_ds.add_argument("--title", required=True)
    p_ds.add_argument("--summary", required=True)
    p_ds.add_argument("--module", default="")
    p_ds.add_argument("--tags", default="")
    p_ds.add_argument("--anchors", default="")
    p_ds.add_argument("--reason", default="")
    p_ds.add_argument("--ref", default="")
    p_ds.add_argument("--remember", action="store_true", help="Also record as structured project memory via memory_remember")
    p_ds.add_argument("--skip-contradiction-check", action="store_true")
    p_ds.add_argument("--url", default="")
    p_ds.add_argument("--pat", default="")
    p_ds.set_defaults(func=cmd_distill)

    p_wk = sub.add_parser("weekly", help="Distill Tier-2 daily logs into a clean weekly summary document")
    p_wk.add_argument("--dir", default=".")
    p_wk.add_argument("--room", default="")
    p_wk.add_argument("--week", default="", help="ISO week label, e.g. 2026-W51 (default: current week)")
    p_wk.add_argument("--url", default="")
    p_wk.add_argument("--pat", default="")
    p_wk.set_defaults(func=cmd_weekly)

    p_mo = sub.add_parser("monthly", help="Distill a completed month's Tier-2 daily logs into a clean monthly summary")
    p_mo.add_argument("--dir", default=".")
    p_mo.add_argument("--room", default="")
    p_mo.add_argument("--month", default="", help="Month label YYYY-MM (default: last completed month)")
    p_mo.add_argument("--force", action="store_true", help="Allow summarizing an in-progress month")
    p_mo.add_argument("--url", default="")
    p_mo.add_argument("--pat", default="")
    p_mo.set_defaults(func=cmd_monthly)

    p_bs = sub.add_parser("bootstrap", help="Project-level agent bootstrap (cloud org+project rules/skills/MCP)")
    p_bs.add_argument("--dir", default=".")
    p_bs.add_argument("--agent", required=True)
    p_bs.add_argument("--room", default="")
    p_bs.add_argument("--check", action="store_true", help="Only check local manifest (no network)")
    p_bs.add_argument("--apply", action="store_true", help="Apply install (default behavior; kept for explicit use)")
    p_bs.add_argument("--project-space-id", default="")
    p_bs.add_argument("--agent-dir", default="")
    p_bs.add_argument("--url", default="")
    p_bs.add_argument("--pat", default="")
    p_bs.set_defaults(func=cmd_bootstrap)

    p_bp = sub.add_parser("bootstrap-publish", help="Publish XINGYU-global/org/project/personal Agent config bundle to cloud")
    p_bp.add_argument("--scope", choices=["xingyu", "global", "org", "organization", "project", "personal"], required=True,
                      help="Precedence: personal > project > org > xingyu (global)")
    p_bp.add_argument("--file", required=True, help="JSON bundle file ({mcp, rules, skills})")
    p_bp.add_argument("--room", default="")
    p_bp.add_argument("--agent", default="", help="For personal scope: write agent-specific doc")
    p_bp.add_argument("--space-id", default="")
    p_bp.add_argument("--project-space-id", default="")
    p_bp.add_argument("--url", default="")
    p_bp.add_argument("--pat", default="")
    p_bp.set_defaults(func=cmd_bootstrap_publish)

    p_cs = sub.add_parser("curator-summary", help="Run dedicated Curator model/CLI for daily/weekly/monthly summaries")
    p_cs.add_argument("layer", choices=["daily", "weekly", "monthly"])
    p_cs.add_argument("--dir", default=".")
    p_cs.add_argument("--room", default="")
    p_cs.add_argument("--date", default="")
    p_cs.add_argument("--week", default="")
    p_cs.add_argument("--month", default="")
    p_cs.add_argument("--backend", choices=["model", "cli"], default="")
    p_cs.add_argument("--base-url", default="")
    p_cs.add_argument("--model-name", default="")
    p_cs.add_argument("--api-key-env", default="")
    p_cs.add_argument("--cli-command", nargs="+", default=None)
    p_cs.add_argument("--force", action="store_true")
    p_cs.add_argument("--project-space-id", default="")
    p_cs.add_argument("--log-space-id", default="")
    p_cs.add_argument("--url", default="")
    p_cs.add_argument("--pat", default="")
    p_cs.set_defaults(func=cmd_curator_summary)

    p_cw = sub.add_parser("curator-watch", help="Watch local agent batches and trigger Curator when all agents finish")
    p_cw.add_argument("--dir", default=".")
    p_cw.add_argument("--room", default="")
    p_cw.add_argument("--once", action="store_true")
    p_cw.add_argument("--interval", type=float, default=15.0)
    p_cw.add_argument("--max-iterations", type=int, default=0)
    p_cw.add_argument("--backend", choices=["model", "cli"], default="")
    p_cw.add_argument("--base-url", default="")
    p_cw.add_argument("--model-name", default="")
    p_cw.add_argument("--api-key-env", default="")
    p_cw.add_argument("--cli-command", nargs="+", default=None)
    p_cw.add_argument("--project-space-id", default="")
    p_cw.add_argument("--log-space-id", default="")
    p_cw.add_argument("--url", default="")
    p_cw.add_argument("--pat", default="")
    p_cw.set_defaults(func=cmd_curator_watch)

    p_pl = sub.add_parser("pipeline", help="Run a bounded multi-round impl -> cross-review -> fix pipeline with anti-loop guards")
    p_pl.add_argument("--dir", default=".")
    p_pl.add_argument("--room", default="")
    p_pl.add_argument("--author", default="codex", help="Authoring CLI (default: codex)")
    p_pl.add_argument("--reviewer", default="", help="Override cross-model reviewer CLI")
    p_pl.add_argument("--model", default="", help="Override author model")
    p_pl.add_argument("--session", default="pipeline", help="Isolated session name (default: pipeline)")
    p_pl.add_argument("--base", default="main")
    p_pl.add_argument("--task", required=True, help="Task specification for the pipeline")
    p_pl.add_argument("--test-cmd", default="", help="Test command executed before each review")
    p_pl.add_argument("--max-rounds", type=int, default=3, help="Hard max rounds before escalating [NEED_DECISION]")
    p_pl.add_argument("--max-duration", type=int, default=600, help="Hard total duration budget in seconds")
    p_pl.add_argument("--stagnation-limit", type=int, default=2, help="Consecutive identical diff/error rounds before halting")
    p_pl.add_argument("--auto-merge", action="store_true", help="Squash-merge into base when approved")
    p_pl.add_argument("--auto-curate", action="store_true", help="Dispatch isolated session=curator after merge")
    p_pl.add_argument("--curator", default="codex")
    p_pl.add_argument("--url", default="")
    p_pl.add_argument("--pat", default="")
    p_pl.set_defaults(func=cmd_pipeline)

    p_pa = sub.add_parser("parallel", help="Launch declarative multi-agent parallel workstreams from a JSON spec")
    p_pa.add_argument("--dir", default=".")
    p_pa.add_argument("--room", default="")
    p_pa.add_argument("--spec", required=True, help="Path to JSON spec with `contract` and `streams[]`")
    p_pa.add_argument("--base", default="main")
    p_pa.add_argument("--test-cmd", default="", help="Unified integration test command after merging all streams")
    p_pa.add_argument("--auto-merge", action="store_true", help="Squash-merge all succeeded streams into base")
    p_pa.add_argument("--auto-curate", action="store_true", help="Dispatch isolated session=curator after merge & tests pass")
    p_pa.add_argument("--curator", default="codex")
    p_pa.add_argument("--url", default="")
    p_pa.add_argument("--pat", default="")
    p_pa.set_defaults(func=cmd_parallel)

    p_dc = sub.add_parser("discuss", help="Run a repo-optional multi-agent roundtable with real-time per-agent War Room streaming")
    p_dc.add_argument("-r", "--room", default="", help="War Room / project slug (e.g. cf-2291a)")
    p_dc.add_argument("-t", "--topic", default="", help="Discussion prompt or question")
    p_dc.add_argument("--prompt-file", default="", help="Read full discussion topic from a UTF-8 file")
    p_dc.add_argument("-p", "--participant", action="append", default=[], help="Repeatable seat spec: <agent>[:<model>[@<effort>]] or <alias>=<agent>:<model>@<effort>")
    p_dc.add_argument("-s", "--session", default="discuss", help="War Room session thread name (default: discuss)")
    p_dc.add_argument("--title", default="", help="Human-readable session title shown in Studio Collaboration UI")
    p_dc.add_argument("--round", dest="round_label", default="Round 1", help="Round label (e.g. 'Round 1', 'Round 2 Cross-Check')")
    p_dc.add_argument("--context-file", default="", help="Optional UTF-8 file with prior round conclusions or shared context")
    p_dc.add_argument("--dir", default="", help="Optional existing working directory (omit for pre-repo discussions)")
    p_dc.add_argument("--timeout", type=int, default=0, help="Optional per-agent timeout in seconds (0 = wait until agent finishes; event-driven)")
    p_dc.add_argument("--no-knowledge", action="store_true", help="Skip auto-creating Tier-1/Tier-2 project knowledge spaces")
    p_dc.add_argument("--no-raw", action="store_true", help="Skip recording per-agent Tier-2 raw discussion notes")
    p_dc.add_argument("--url", default="")
    p_dc.add_argument("--pat", default="")
    p_dc.set_defaults(func=cmd_discuss)

    p_rw = sub.add_parser("rewind", help="Checkpoint rewind across War Room messages/docs/worktree/CLI sessions")
    p_rw.add_argument("-r", "--room", default="", help="War Room name (default: inferred from --dir)")
    p_rw.add_argument("-s", "--session", default="", help="Optional session lane scope")
    p_rw.add_argument("--to", default="", help="Keep this message_id and retract all later steps")
    p_rw.add_argument("--retract", default="", help="Retract only this single message_id and its direct child replies")
    p_rw.add_argument("--restore", default="", help="Undo a previous rewind by batch_id (e.g. rw-1a2b3c4d)")
    p_rw.add_argument("--mode", choices=["full", "messages_and_docs", "messages"], default="full")
    p_rw.add_argument("--reason", default="", help="Optional reason recorded on the checkpoint audit event")
    p_rw.add_argument("--dir", default=".", help="Project working directory")
    p_rw.add_argument("--no-worktree", action="store_true")
    p_rw.add_argument("--url", default="")
    p_rw.add_argument("--pat", default="")
    p_rw.set_defaults(func=cmd_rewind)

    p_dr = sub.add_parser("doctor", help="Diagnose environment, cloud PAT, and multi-CLI MCP readiness")
    p_dr.add_argument("--fix", action="store_true", help="Safely auto-configure missing Codex/Grok XINGYU MCP entries (with .bak backup)")
    p_dr.add_argument("--url", default="")
    p_dr.add_argument("--pat", default="")
    p_dr.set_defaults(func=cmd_doctor)

    p_pr = sub.add_parser("promote", help="Promote a vetted Tier-2 entry (e.g. ADR-20261216-01) to Tier-1 canonical docs")
    p_pr.add_argument("entry_id", help="Entry ID to promote, e.g. ADR-20261216-1907")
    p_pr.add_argument("--dir", default=".")
    p_pr.add_argument("--room", default="")
    p_pr.add_argument("--force", action="store_true", help="Promote even if Contradiction Guard flags a conflict")
    p_pr.add_argument("--url", default="")
    p_pr.add_argument("--pat", default="")
    p_pr.set_defaults(func=cmd_promote)

    p_op = sub.add_parser("open", help="Enter an agent's exact worktree folder and resume its interactive CLI conversation")
    p_op.add_argument("target", nargs="?", default="", help="Agent name (codex/grok/claude) or full key (room:session:agent)")
    p_op.add_argument("-r", "--room", default="", help="Project room name (default: inferred from --dir)")
    p_op.add_argument("-s", "--session", default="default", help="Session lane name (default: default)")
    p_op.add_argument("--dir", default=".")
    p_op.add_argument("--print-only", action="store_true", help="Print the one-liner cd + resume command without launching")
    p_op.set_defaults(func=cmd_open)

    p_wa = sub.add_parser("watch", help="Stream live actions, commands, files & thoughts of running local agents")
    p_wa.add_argument("-r", "--room", default="", help="Optional room filter (default: all active rooms)")
    p_wa.add_argument("--interval", type=float, default=0.6, help="Refresh interval in seconds (default: 0.6)")
    p_wa.add_argument("--once", action="store_true", help="Print JSON snapshot of currently running agents once and exit")
    p_wa.set_defaults(func=cmd_watch)

    return p


def resolve_effective_session_cwd(entry: dict, cfg: dict) -> Path:
    room = str(entry.get("room") or "").strip()
    sess = str(entry.get("session") or "default").strip()
    agent = str(entry.get("agent") or "").strip()
    raw_cwd = str(entry.get("cwd") or "").strip()
    base = Path(raw_cwd) if raw_cwd else Path(str((cfg.get("projects") or {}).get(room) or ".")).resolve()
    wt_candidate = base / ".xingyu-worktrees" / f"{room}-{sess}-{agent}"
    if wt_candidate.is_dir():
        return wt_candidate
    return base


def build_interactive_resume_cmd(agent: str, sid: str, work_dir: Path) -> list[str]:
    a = agent.lower().strip()
    if a == "codex":
        return ["codex", "-C", str(work_dir), "resume", sid]
    if a == "grok":
        return ["grok", "-r", sid]
    if a == "claude":
        return ["claude", "-r", sid]
    if a == "gemini":
        return ["gemini", "--resume", sid]
    return [a, sid]


def cmd_open(args: argparse.Namespace) -> int:
    import subprocess

    cfg = load_config()
    reg = xy_sess._load_registry_unlocked()
    if not reg:
        print("No recorded Relay sessions in ~/.xingyu/relay-sessions.json")
        return 1

    target = (args.target or "").strip()
    matched_key = ""
    entry: dict = {}

    if ":" in target and target in reg:
        matched_key = target
        entry = reg[target]
    else:
        room = args.room.strip() or infer_room_for_dir(cfg, Path(args.dir))
        sess = (args.session or "default").strip()
        if target:
            cand = f"{room}:{sess}:{target.lower()}"
            if cand in reg:
                matched_key, entry = cand, reg[cand]
            else:
                for k, v in reg.items():
                    if v.get("room") == room and v.get("agent", "").lower() == target.lower():
                        matched_key, entry = k, v
                        break
        else:
            for k, v in reg.items():
                if v.get("room") == room:
                    matched_key, entry = k, v
                    break

    if not entry:
        print("未匹配到会话。当前已记录的会话：")
        for k, v in reg.items():
            wd = resolve_effective_session_cwd(v, cfg)
            print(f"  - {k:34s} | id={v.get('native_session_id')} | dir={wd}")
        return 1

    agent = str(entry.get("agent") or "").lower()
    sid = str(entry.get("native_session_id") or "")
    work_dir = resolve_effective_session_cwd(entry, cfg)
    if str(work_dir) != str(entry.get("cwd") or ""):
        xy_sess.save_session_entry(
            matched_key,
            sid,
            room=str(entry.get("room") or ""),
            session_name=str(entry.get("session") or "default"),
            agent=agent,
            unified_title=str(entry.get("unified_title") or ""),
            cwd=str(work_dir),
        )

    cmd = build_interactive_resume_cmd(agent, sid, work_dir)
    one_liner = f'Set-Location "{work_dir}"; {" ".join(cmd)}'
    if args.print_only or agent in ("agy", "claude-us"):
        print(f"[{matched_key}]")
        print(f"  工作目录 : {work_dir}")
        print(f"  会话 ID  : {sid}")
        if agent == "agy":
            brain_dir = Path.home() / ".gemini" / "antigravity" / "brain" / sid
            print(f"  AGY 记录 : {brain_dir}")
            print(f'  一键进入 : Set-Location "{work_dir}"; agy .')
        elif agent == "claude-us":
            mirror_url = (os.environ.get("CLAUDE_US_URL") or xy_relay.CLAUDE_US_DEFAULT_URL).strip()
            cli_path = os.environ.get("CLAUDE_US_CLI", "").strip() or xy_relay.CLAUDE_US_DEFAULT_CLI
            print(f"  镜像面板 : {mirror_url}")
            print(f'  CLI 调用 : node "{cli_path}" "你的问题"')
        else:
            print(f"  一键打开 : {one_liner}")
        return 0

    print(f"→ 进入目录 {work_dir} 并恢复 @{agent} 会话 ({sid})…")
    return subprocess.call(cmd, cwd=str(work_dir))


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    if getattr(args, "cmd", "") != "doctor":
        os.environ.pop("SSLKEYLOGFILE", None)
    return int(args.func(args) or 0)


if __name__ == "__main__":
    raise SystemExit(main())
