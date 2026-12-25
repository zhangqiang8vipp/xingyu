#!/usr/bin/env python3
"""
XINGYU Active CLI Relay Daemon v2.5 (xingyu_relay.py)

Bridges cloud XINGYU MCP War Rooms (https://zhangwansen.click/mcp) with your local
official native AI CLIs (agy, claude, codex, gemini, grok):

Features:
  1. Explicit Computer Naming (--node-id 家里台式机 / 公司笔记本, persisted in ~/.xingyu/relay-node.json)
     + Live Git Freshness & Local Session Heartbeat for anti-confusion & existing-session discovery.
  2. Logical Project Registry (--projects JSON or --map room=path): cloud never sees local paths.
  3. Multi-Session Isolation + Existing Session Attach + Unified Naming:
     supports attaching existing local CLI sessions by explicit `native_session_id` OR
     auto-matching by `[XY:<room>/<session>]` tag / topic; normalizes session titles to
     `[XY:<room>/<session>] <topic>` in both ~/.xingyu/relay-sessions.json and native CLI stores.
  4. Per-Dispatch Official CLI Model Selection: honors msg.model (or --default-model agent=model)
     using each CLI's verified official --model flag.
  5. Hard PreToolUse Lease Guard + Compact War Room Cards + Local Full Logs (.xingyu-relay-logs/).
"""

from __future__ import annotations

import argparse
import concurrent.futures
from datetime import datetime, timezone
import json
import hashlib
import os
import re
import secrets
import shutil
import socket
import subprocess
import sys
import threading
import time
import uuid
from typing import Any
import urllib.error
import urllib.request
from urllib.parse import urlsplit
from pathlib import Path

DEFAULT_MCP_URL = "https://zhangwansen.click/mcp"
CONFIG_PATH = Path.home() / ".xingyu" / "config.json"
NODE_CONFIG_PATH = Path.home() / ".xingyu" / "relay-node.json"
SESSIONS_PATH = Path.home() / ".xingyu" / "relay-sessions.json"
NODE_INSTALL_ROOT = Path(r"D:\dev\mise\data\installs\node")
UA = "XingyuRelay/2.6"
AGENT_STATES_META_KEY = "_agent_states"

# 永久仅限纯英文通道的 Agent（提示词、日志、代码、Diff、注释、审计上下文与标题均严禁中文）
ENGLISH_ONLY_AGENTS = frozenset({"claude", "claude-us"})
# 低 Token 保护期内默认仅限只读问答/思路咨询（safe=True）的 Agent；可通过环境变量或 config.json 解除
DEFAULT_QA_ONLY_AGENTS = frozenset({"claude", "claude-us"})
_CHINESE_CHAR_RE = re.compile(r"[\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\u3000-\u303f\uff01-\uff5e]")

sys.path.insert(0, str(Path(__file__).resolve().parent))
import xingyu_sessions as xy_sess  # noqa: E402
import xingyu_context_sync as xy_ctx  # noqa: E402
import xingyu_adapters as xy_adapters  # noqa: E402
import xingyu_rewind as xy_rewind  # noqa: E402
import xingyu_stream as xy_stream  # noqa: E402

CUSTOM_AGENTS_PATH = Path.home() / ".xingyu" / "agents.json"
CLAUDE_US_DEFAULT_CLI = r"D:\dev\wsl\claude\mirror-ui\cli\claude-us.js"
CLAUDE_US_DEFAULT_URL = "http://127.0.0.1:18765"

OFFICIAL_AGENTS = {
    "agy": [r"D:\dev\scoop\shims\agy.exe"],
    "claude": [r"D:\dev\npm\node_modules\@anthropic-ai\claude-code\bin\claude.exe"],
    "claude-us": ["node", CLAUDE_US_DEFAULT_CLI],
    "codex": ["node", r"D:\dev\npm\node_modules\@openai\codex\bin\codex.js"],
    "grok": ["node", r"D:\dev\npm\node_modules\@xai-official\grok\bin\grok"],
    "gemini": ["node", r"D:\dev\npm\node_modules\@google\gemini-cli\bundle\gemini.js"],
    "dsh": [r"D:\dev\npm\dsh.cmd"],
    "opencode": [r"D:\dev\npm\opencode.cmd"],
    "qwen": ["qwen"],
    "kimi": ["kimi"],
    "codebuddy": ["codebuddy"],
    "hermes": ["hermes"],
    "openclaw": ["openclaw"],
}

_WSL_CLI_CACHE: dict[str, str | None] = {}
_NO_WINDOW_KWARGS: dict[str, Any] = (
    {"creationflags": getattr(subprocess, "CREATE_NO_WINDOW", 0x08000000)}
    if os.name == "nt"
    else {}
)


def load_custom_agents() -> dict[str, dict]:
    """Load user-defined pluggable CLI adapters from ~/.xingyu/agents.json."""
    if not CUSTOM_AGENTS_PATH.is_file():
        return {}
    try:
        raw = json.loads(CUSTOM_AGENTS_PATH.read_text(encoding="utf-8"))
        if isinstance(raw, dict):
            return {str(k).strip().lower(): v for k, v in raw.items() if isinstance(v, dict)}
    except Exception:
        pass
    return {}


def _detect_wsl_cli(command: str) -> str | None:
    """Detect whether a CLI (e.g. hermes / openclaw) is installed in a local WSL distro."""
    cache_key = command.strip().lower()
    if cache_key in _WSL_CLI_CACHE:
        return _WSL_CLI_CACHE[cache_key]
    if not shutil.which("wsl"):
        _WSL_CLI_CACHE[cache_key] = None
        return None
    for distro in ("ai-agent", "Ubuntu", "Debian"):
        try:
            p = subprocess.run(
                ["wsl", "-d", distro, "--", "bash", "-lc", f"command -v {cache_key} >/dev/null 2>&1 && echo OK"],
                stdin=subprocess.DEVNULL,
                capture_output=True,
                text=True,
                encoding="utf-8",
                errors="replace",
                timeout=4,
                **_NO_WINDOW_KWARGS,
            )
            if p.returncode == 0 and "OK" in (p.stdout or ""):
                _WSL_CLI_CACHE[cache_key] = distro
                return distro
        except Exception:
            continue
    _WSL_CLI_CACHE[cache_key] = None
    return None


def _detect_wsl_hermes() -> str | None:
    return _detect_wsl_cli("hermes")


def _detect_wsl_openclaw() -> str | None:
    return _detect_wsl_cli("openclaw")


def resolve_node_exe() -> str:
    found = sorted(NODE_INSTALL_ROOT.glob("*/node.exe")) if NODE_INSTALL_ROOT.exists() else []
    return str(found[-1]) if found else (shutil.which("node") or "node")


def resolve_agent_argv0(agent: str) -> list[str]:
    if agent == "codebuddy":
        cb_bin = xy_adapters.find_codebuddy_cli()
        if cb_bin:
            return xy_adapters.codebuddy_argv0(cb_bin)
    argv = list(OFFICIAL_AGENTS.get(agent, [agent]))
    if agent == "claude-us" and len(argv) >= 2:
        override = os.environ.get("CLAUDE_US_CLI", "").strip()
        if override:
            argv[1] = override
    if argv[0] == "node":
        argv[0] = resolve_node_exe()
    elif not Path(argv[0]).exists():
        found = shutil.which(agent)
        if found:
            argv[0] = found
    return argv


def probe_claude_us_bridge(base_url: str | None = None, timeout: float = 1.5) -> tuple[bool, str]:
    """探测本机 Claude ZH (:99) HTTP 桥接与 VNC 桌面就绪状态。"""
    target = (base_url or os.environ.get("CLAUDE_US_URL") or CLAUDE_US_DEFAULT_URL).strip().rstrip("/")
    req = urllib.request.Request(f"{target}/api/vnc-ready", headers={"User-Agent": UA}, method="GET")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            if resp.status != 200:
                return False, "installed but mirror-ui offline (start Launch-Claude-Mirror.vbs first)"
            data = json.loads(resp.read().decode("utf-8", "replace"))
            if isinstance(data, dict) and data.get("vncOk") is True:
                return True, "ready (:99 pure-US Claude Desktop)"
            return False, "mirror-ui online but :99 Claude Desktop not ready (vncOk=false)"
    except Exception:
        return False, "installed but mirror-ui offline (start Launch-Claude-Mirror.vbs first)"


def _claude_config_dir() -> Path:
    raw = os.environ.get("CLAUDE_CONFIG_DIR", "").strip()
    return Path(os.path.expanduser(raw)) if raw else Path.home() / ".claude"


def _read_claude_settings(config_dir: Path) -> tuple[dict[str, str], str, str]:
    """合并读取 settings.json 与 settings.local.json（local 覆盖 shared），返回 (env, source_name, apiKeyHelper)。"""
    env: dict[str, str] = {}
    source = "settings env"
    api_key_helper = ""
    for filename, label in (("settings.json", "settings env"), ("settings.local.json", "settings.local env")):
        try:
            data = json.loads((config_dir / filename).read_text(encoding="utf-8"))
        except Exception:
            continue
        if not isinstance(data, dict):
            continue
        part = data.get("env")
        if isinstance(part, dict):
            for k, v in part.items():
                if isinstance(v, (str, int, float, bool)):
                    env[str(k)] = str(v)
                    if str(k) in ("ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"):
                        source = label
        helper = data.get("apiKeyHelper")
        if isinstance(helper, str) and helper.strip():
            api_key_helper = helper.strip()
    return env, source, api_key_helper


def _claude_oauth_state(config_dir: Path) -> tuple[str, str]:
    """检查 Claude Code OAuth 凭据与过期时间：valid / refreshable / expired / none。"""
    cred_path = config_dir / ".credentials.json"
    if not cred_path.exists():
        return "none", ""
    try:
        data = json.loads(cred_path.read_text(encoding="utf-8"))
    except Exception:
        return "none", ""
    oauth = data.get("claudeAiOauth") if isinstance(data, dict) else None
    if not isinstance(oauth, dict):
        oauth = data if isinstance(data, dict) and ("accessToken" in data or "refreshToken" in data) else {}
    access = oauth.get("accessToken") or oauth.get("access_token")
    refresh = oauth.get("refreshToken") or oauth.get("refresh_token")
    if not access and not refresh:
        return "none", ""
    exp = oauth.get("expiresAt") or oauth.get("expires_at")
    expired = False
    if exp is not None:
        try:
            if isinstance(exp, (int, float)):
                ts = float(exp)
                if ts > 1e12:
                    ts /= 1000.0
                expired = ts <= time.time()
            elif isinstance(exp, str):
                norm = exp.strip().replace("Z", "+00:00")
                dt = datetime.fromisoformat(norm)
                if dt.tzinfo is None:
                    dt = dt.replace(tzinfo=timezone.utc)
                expired = dt.timestamp() <= time.time()
        except Exception:
            expired = False
    if expired:
        return ("refreshable", "oauth refreshable") if refresh else ("expired", "oauth expired")
    return "valid", "oauth"


def _is_local_url(url: str) -> bool:
    try:
        parsed = urlsplit(url)
        host = (parsed.hostname or "").strip().lower()
        return host in ("127.0.0.1", "localhost", "::1", "0.0.0.0")
    except Exception:
        return False


def _local_endpoint_reachable(url: str, timeout: float = 0.5) -> bool:
    try:
        parsed = urlsplit(url)
        host = (parsed.hostname or "").strip().lower()
        if parsed.scheme not in ("http", "https") or not host:
            return False
        if host not in ("127.0.0.1", "localhost", "::1", "0.0.0.0"):
            return True
        port = parsed.port or (443 if parsed.scheme == "https" else 80)
        with socket.create_connection((host, port), timeout=timeout):
            return True
    except Exception:
        return False


_CLAUDE_PROBE_CACHE: dict[str, tuple[float, float, str, tuple[bool, str]]] = {}
_CLAUDE_PROBE_TTL_OK = 15.0
_CLAUDE_PROBE_TTL_FAIL = 2.0


def _claude_probe_signature(config_dir: Path) -> str:
    raw: list[str] = [
        os.environ.get("CLAUDE_CONFIG_DIR", ""),
        os.environ.get("ANTHROPIC_API_KEY", ""),
        os.environ.get("ANTHROPIC_AUTH_TOKEN", ""),
        os.environ.get("ANTHROPIC_BASE_URL", ""),
    ]
    for p in (
        config_dir / "settings.json",
        config_dir / "settings.local.json",
        config_dir / ".credentials.json",
        Path.home() / ".claude.json",
    ):
        try:
            st = p.stat()
            raw.append(f"{p}|{st.st_mtime_ns}|{st.st_size}")
        except Exception:
            raw.append(f"{p}|missing")
    return hashlib.sha256("\0".join(raw).encode("utf-8", "ignore")).hexdigest()


def _probe_claude(config_dir: Path) -> tuple[bool, str]:
    sig = _claude_probe_signature(config_dir)
    now = time.monotonic()
    cached = _CLAUDE_PROBE_CACHE.get("claude")
    if cached:
        ts, ttl, old_sig, old_result = cached
        if old_sig == sig and now - ts < ttl:
            return old_result

    settings_env, source, api_key_helper = _read_claude_settings(config_dir)
    process_api_key = os.environ.get("ANTHROPIC_API_KEY", "").strip()
    process_token = os.environ.get("ANTHROPIC_AUTH_TOKEN", "").strip()
    process_base_url = os.environ.get("ANTHROPIC_BASE_URL", "").strip()

    api_key = process_api_key or settings_env.get("ANTHROPIC_API_KEY", "").strip()
    auth_token = process_token or settings_env.get("ANTHROPIC_AUTH_TOKEN", "").strip()
    base_url = (process_base_url or settings_env.get("ANTHROPIC_BASE_URL", "").strip()).strip()
    if process_api_key or process_token:
        source = "env"
    token_kind = ""
    if api_key:
        token_kind = "api key"
    elif auth_token:
        token_kind = "auth token"

    def finish(ok: bool, reason: str) -> tuple[bool, str]:
        _CLAUDE_PROBE_CACHE["claude"] = (
            time.monotonic(),
            _CLAUDE_PROBE_TTL_OK if ok else _CLAUDE_PROBE_TTL_FAIL,
            sig,
            (ok, reason),
        )
        return ok, reason

    suffix = ""
    if base_url:
        parsed = urlsplit(base_url)
        if parsed.scheme not in ("http", "https") or not parsed.hostname:
            return finish(False, "invalid ANTHROPIC_BASE_URL")
        suffix = f" → {base_url}"

    def endpoint_ok() -> bool:
        return not (base_url and _is_local_url(base_url) and not _local_endpoint_reachable(base_url))

    if token_kind:
        if not endpoint_ok():
            return finish(False, f"configured but gateway unreachable ({base_url})")
        return finish(True, f"ready ({source} {token_kind}{suffix})")
    if api_key_helper:
        if not endpoint_ok():
            return finish(False, f"configured but gateway unreachable ({base_url})")
        return finish(True, f"ready (apiKeyHelper{suffix})")

    oauth_state, oauth_label = _claude_oauth_state(config_dir)
    if oauth_state in ("valid", "refreshable"):
        if not endpoint_ok():
            return finish(False, f"configured but gateway unreachable ({base_url})")
        return finish(True, f"ready ({oauth_label}{suffix})")
    if oauth_state == "expired":
        return finish(False, "token expired (~/.claude/.credentials.json)")
    return finish(False, "installed but not signed in (~/.claude)")


def is_acp_agent(agent: str) -> bool:
    """Return True when a custom agent in ~/.xingyu/agents.json uses the standard ACP stdio protocol."""
    spec = load_custom_agents().get((agent or "").strip().lower())
    if not isinstance(spec, dict):
        return False
    proto = str(spec.get("protocol") or spec.get("transport") or "").strip().lower()
    return proto == "acp"


def probe_agent(agent: str, *, skip_wsl: bool = False) -> tuple[bool, str]:
    """Dynamically check whether a native or custom pluggable CLI is actually installed and ready.

    When ``skip_wsl`` is true, Windows-side lightweight probes never spawn ``wsl.exe``;
    WSL-only agents are reported as skipped so frequent UI polls cannot wake the WSL VM.
    """
    a = agent.strip().lower()
    custom = load_custom_agents()
    if a in custom:
        spec = custom[a]
        probe_bin = str(spec.get("probe_bin") or (spec.get("cmd") or [""])[0]).strip()
        if probe_bin and not (Path(probe_bin).exists() or shutil.which(probe_bin)):
            return False, f"custom CLI not installed ({probe_bin})"
        req_env = spec.get("probe_env") or []
        if req_env and not any(os.environ.get(k) or (spec.get("env") or {}).get(k) for k in req_env):
            return False, f"custom CLI missing env ({', '.join(req_env)})"
        if is_acp_agent(a):
            return True, "ready (acp adapter)"
        return True, "ready (custom adapter)"

    if a not in OFFICIAL_AGENTS:
        return (bool(shutil.which(a)), "on PATH" if shutil.which(a) else "binary not found")

    home = Path.home()
    if a == "hermes":
        if shutil.which("hermes"):
            return True, "ready"
        if skip_wsl:
            return False, "CLI not installed (WSL probe skipped)"
        wsl_distro = _detect_wsl_hermes()
        if wsl_distro:
            return True, f"ready (wsl:{wsl_distro})"
        return False, "CLI not installed"
    if a == "openclaw":
        if shutil.which("openclaw"):
            return True, "ready"
        if skip_wsl:
            return False, "CLI not installed (WSL probe skipped)"
        wsl_distro = _detect_wsl_openclaw()
        if wsl_distro:
            return True, f"ready (wsl:{wsl_distro})"
        return False, "CLI not installed"

    if a == "codebuddy":
        cb_bin = xy_adapters.find_codebuddy_cli()
        if not cb_bin:
            return False, "codebuddy CLI not found (install WorkBuddy or set WORKBUDDY_CODEBUDDY_CLI)"
        wb_cfg = xy_adapters.workbuddy_mcp_config_path()
        if wb_cfg.is_file():
            return True, f"ready ({wb_cfg.name} aligned)"
        if (Path.home() / ".codebuddy").is_dir():
            return True, "ready (~/.codebuddy; desktop mcp.json not found)"
        return True, "ready (CLI found)"
    if a == "claude-us":
        cli_path = Path(os.environ.get("CLAUDE_US_CLI", "").strip() or CLAUDE_US_DEFAULT_CLI)
        if not cli_path.exists():
            return False, "CLI not installed"
        return probe_claude_us_bridge()

    spec = OFFICIAL_AGENTS[a]
    if spec[0] == "node":
        bin_ok = Path(spec[1]).exists() or bool(shutil.which(a))
    else:
        bin_ok = Path(spec[0]).exists() or bool(shutil.which(a))
    if not bin_ok:
        return False, "CLI not installed"

    if a == "claude":
        return _probe_claude(_claude_config_dir())
    if a == "codex":
        authed = bool(os.environ.get("OPENAI_API_KEY")) or (home / ".codex" / "auth.json").exists() or (home / ".codex" / "sessions").is_dir() or (home / ".codex" / ".codex-global-state.json").exists()
        return (True, "ready") if authed else (False, "installed but not signed in (~/.codex)")
    if a == "agy":
        authed = bool(os.environ.get("ANTIGRAVITY_LS_ADDRESS")) or (home / ".gemini" / "antigravity").is_dir()
        return (True, "ready") if authed else (False, "installed but not initialized (~/.gemini/antigravity)")
    if a == "grok":
        # Grok CLI 支持用 GROK_HOME 指定数据目录（本机指向独立的 CLI 目录），登录凭据与 sessions 都在该目录下。
        grok_dirs = [home / ".grok"]
        grok_home = os.environ.get("GROK_HOME", "").strip()
        if grok_home:
            gh = Path(os.path.expanduser(grok_home))
            if gh not in grok_dirs:
                grok_dirs.insert(0, gh)
        has_creds = any(
            (d / fname).exists()
            for d in grok_dirs
            for fname in ("auth.json", "credentials.json", "oauth.json", "token.json", "sessions")
        )
        authed = bool(os.environ.get("XAI_API_KEY")) or has_creds
        return (True, "ready") if authed else (False, "installed but not signed in (~/.grok or $GROK_HOME)")
    if a == "gemini":
        if os.environ.get("GEMINI_API_KEY"):
            return True, "ready"
        has_oauth = (home / ".gemini" / "oauth_creds.json").exists() or (home / ".gemini" / "google_accounts.json").exists()
        if has_oauth:
            return False, "client_eol: individual Gemini CLI OAuth is deprecated (set GEMINI_API_KEY or use agy)"
        return False, "installed but not signed in (~/.gemini)"
    if a == "dsh":
        dsh_home = Path(os.environ.get("DSH_HOME") or (home / ".dsh"))
        authed = bool(os.environ.get("DEEPSEEK_API_KEY")) or (dsh_home / "profiles").is_dir() or (home / ".config" / "dsh").is_dir()
        return (True, "ready") if authed else (False, "installed; set DEEPSEEK_API_KEY or run `dsh web` to initialize")
    if a == "opencode":
        has_cfg = (home / ".local" / "share" / "opencode").is_dir() or (home / ".config" / "opencode").is_dir() or bool(os.environ.get("OPENAI_API_KEY") or os.environ.get("DEEPSEEK_API_KEY") or os.environ.get("ANTHROPIC_API_KEY"))
        return (True, "ready") if has_cfg else (False, "installed; configure provider in opencode first")
    if a == "qwen":
        authed = bool(os.environ.get("OPENAI_API_KEY") or os.environ.get("DASHSCOPE_API_KEY")) or (home / ".qwen").is_dir()
        return (True, "ready") if authed else (False, "installed but not signed in (~/.qwen)")
    if a == "kimi":
        authed = bool(os.environ.get("MOONSHOT_API_KEY") or os.environ.get("KIMI_API_KEY")) or (home / ".kimi").is_dir()
        return (True, "ready") if authed else (False, "installed but not signed in (~/.kimi)")
    return True, "ready"


def probe_available_agents(
    requested: list[str] | None = None,
    *,
    skip_probe: bool = False,
    skip_wsl: bool = False,
) -> tuple[list[str], dict[str, str]]:
    """Return (active_agents, status_map) dynamically across built-in + ~/.xingyu/agents.json adapters."""
    all_known = list(OFFICIAL_AGENTS.keys())
    for k in load_custom_agents().keys():
        if k not in all_known:
            all_known.append(k)
    candidates = [a.strip().lower() for a in (requested or all_known) if a.strip()]
    if skip_probe:
        return candidates, {a: "forced (--no-probe)" for a in candidates}
    active: list[str] = []
    report: dict[str, str] = {}
    for a in candidates:
        ok, reason = probe_agent(a, skip_wsl=True) if skip_wsl else probe_agent(a)
        report[a] = reason
        if ok:
            active.append(a)
    return active, report


def resolve_node_id(explicit: str) -> str:
    """Require an explicit human-readable computer name (e.g. '家里台式机' / '公司笔记本') and remember it locally."""
    name = explicit.strip()
    if name:
        NODE_CONFIG_PATH.parent.mkdir(parents=True, exist_ok=True)
        NODE_CONFIG_PATH.write_text(json.dumps({"node_id": name}, ensure_ascii=False, indent=2), encoding="utf-8")
        return name
    if NODE_CONFIG_PATH.exists():
        try:
            saved = (json.loads(NODE_CONFIG_PATH.read_text(encoding="utf-8")).get("node_id") or "").strip()
            if saved:
                return saved
        except Exception:
            pass
    if sys.stdin.isatty():
        entered = input("首次加入星屿工作室，请给这台电脑起个名字（例如：家里台式机 / 公司笔记本）: ").strip()
        if entered:
            NODE_CONFIG_PATH.parent.mkdir(parents=True, exist_ok=True)
            NODE_CONFIG_PATH.write_text(json.dumps({"node_id": entered}, ensure_ascii=False, indent=2), encoding="utf-8")
            return entered
    raise SystemExit("Error: 必须先给这台电脑命名（传入 --node-id，例如 --node-id 家里台式机 或 --node-id 公司笔记本）")


def get_saved_session(session_key: str) -> str | None:
    return xy_sess.get_saved_session(session_key)


def save_session(session_key: str, native_session_id: str | None) -> None:
    xy_sess.save_session_entry(session_key, native_session_id)


KNOWN_EFFORT_LEVELS = frozenset({"none", "minimal", "low", "medium", "high", "xhigh", "max"})
CODEX_STDIN_PROMPT_THRESHOLD = 6000


def is_human_only_agent(agent: str) -> bool:
    """判断目标通道是否为面向人类 UI 的拟人桌面代理（严禁注入系统前缀与机器指令）。"""
    return (agent or "").strip().lower() == "claude-us"


def is_english_only_agent(agent: str) -> bool:
    """判断目标 Agent 是否受永久纯英文边界约束（任何出站内容严禁含中文）。"""
    return (agent or "").strip().lower() in ENGLISH_ONLY_AGENTS


def contains_chinese_text(text: str) -> bool:
    """检测文本中是否包含汉字、CJK 扩展汉字或全角中文标点。"""
    return bool(_CHINESE_CHAR_RE.search(text or ""))


def find_chinese_snippet(text: str, max_len: int = 32) -> str:
    """提取首个命中中文的片段，便于阻断报错定位（不包含敏感环境变量，仅短片段）。"""
    m = _CHINESE_CHAR_RE.search(text or "")
    if not m:
        return ""
    start = max(0, m.start() - 6)
    end = min(len(text or ""), start + max_len)
    return (text or "")[start:end].replace("\n", " ").strip()


def validate_english_only_outbound(agent: str, *texts: str) -> tuple[bool, str]:
    """对永久纯英文通道执行出站零中文硬拦截，发现中文即拒绝调度。"""
    a = (agent or "").strip().lower()
    if a not in ENGLISH_ONLY_AGENTS:
        return True, ""
    for chunk in texts:
        if chunk and contains_chinese_text(chunk):
            snippet = find_chinese_snippet(chunk)
            return False, (
                f"BLOCKED ({a}): strict English-only policy forbids any Chinese in prompts, "
                f"logs, code, comments, diffs, titles, or audit context (detected: {snippet!r}). "
                f"Translate all content to pure English before retrying."
            )
    return True, ""


def get_qa_only_agents() -> set[str]:
    """读取当前仅限问答（禁止写代码/重度执行）的 Agent 列表，默认锁定 claude 与 claude-us。"""
    env_val = os.environ.get("XINGYU_QA_ONLY_AGENTS")
    if env_val is not None:
        raw = env_val.strip().lower()
        if raw in ("", "none", "off", "false", "0"):
            return set()
        return {item.strip().lower() for item in raw.split(",") if item.strip()}
    try:
        if CONFIG_PATH.is_file():
            cfg = json.loads(CONFIG_PATH.read_text(encoding="utf-8"))
            if isinstance(cfg, dict) and "qa_only_agents" in cfg and isinstance(cfg["qa_only_agents"], list):
                return {str(item).strip().lower() for item in cfg["qa_only_agents"] if str(item).strip()}
    except Exception:
        pass
    return set(DEFAULT_QA_ONLY_AGENTS)


def is_qa_only_agent(agent: str) -> bool:
    """判断目标 Agent 当前是否处于低 Token 仅限问答保护状态。"""
    return (agent or "").strip().lower() in get_qa_only_agents()


def sanitize_english_session_title(title: str, room: str = "", session_name: str = "") -> str:
    """确保传给纯英文通道的会话标题不含中文；含中文时降级为纯 ASCII slug 或空串。"""
    clean = (title or "").strip()
    if clean and not contains_chinese_text(clean):
        return clean
    if room or session_name:
        return f"{sanitize_slug(room or 'default')}-{sanitize_slug(session_name or 'default')}"
    return ""


def sanitize_human_prompt_for_claude_us(prompt: str) -> str:
    """作为 claude-us 出站最终防火墙，剥离任何星屿编排前缀、席位标签与输出契约，仅保留真人自然提问正文。"""
    raw = (prompt or "").strip()
    if not raw:
        return ""
    text = raw

    if "[XINGYU MULTI-AGENT ROUNDTABLE" in text and "[DISCUSSION TOPIC]\n" in text:
        before, after = text.split("[DISCUSSION TOPIC]\n", 1)
        prior = ""
        if "[PRIOR ROUND / SHARED CONTEXT]\n" in before:
            prior = before.split("[PRIOR ROUND / SHARED CONTEXT]\n", 1)[1].strip()
        topic_part = after.split("[OUTPUT CONTRACT]", 1)[0].strip() if "[OUTPUT CONTRACT]" in after else after.strip()
        text = "\n\n".join(part for part in (prior, topic_part) if part) or text

    if "\n\n[TASK]\n" in text:
        prefix, task_tail = text.rsplit("\n\n[TASK]\n", 1)
        if any(
            marker in prefix
            for marker in ("[XINGYU ", "# Project Brief:", "[SHARED CONTRACT]", "[OWNED FILES:")
        ):
            text = task_tail.strip()

    if text.startswith("[CHECKPOINT REWIND CONTEXT]"):
        m_rewind = re.match(r"^\[CHECKPOINT REWIND CONTEXT\]\s*\r?\n.*?\r?\n\r?\n(.*)$", text, flags=re.DOTALL)
        if m_rewind and m_rewind.group(1).strip():
            text = m_rewind.group(1).strip()

    text = re.sub(
        r"^(?:\[(?:XINGYU [^\]]+|Auto-Curate Triggered by [^\]]+|Parallel Contract \| [^\]]+)\]\s*(?:\r?\n)?)+",
        "",
        text,
    ).strip()
    return text or raw


def uses_stdin_prompt(agent: str, prompt: str) -> bool:
    """判断指定 CLI 在超长提示词下是否改用 stdin 管道传入正文，避免命令行长度或转义受限。"""
    key = (agent or "").strip().lower()
    if key == "openclaw":
        return True
    if key in ("codebuddy", "opencode") and (os.name == "nt" or "\n" in (prompt or "") or len(prompt or "") > 300):
        return True
    return key in ("codex", "claude-us") and len(prompt or "") > CODEX_STDIN_PROMPT_THRESHOLD


def should_claude_us_return_zh(prompt: str, model: str = "") -> bool:
    """全链路零中文红线下永久禁用 `--zh` 中文回译。"""
    return False


def parse_model_and_effort(model_spec: str, explicit_effort: str = "") -> tuple[str, str]:
    """
    拆分模型名称与推理强度参数。
    仅当 `@` 后缀命中已知推理强度档位（如 `gpt-6.3-astra@high`）时才剥离后缀，避免误伤 Vertex `@YYYYMMDD` 模型 ID；
    显式传入的 `explicit_effort` 优先级高于模型简写后缀。
    """
    raw_model = (model_spec or "").strip()
    inferred_effort = ""
    if "@" in raw_model:
        base_model, suffix = raw_model.rsplit("@", 1)
        cand = suffix.strip().lower()
        if cand in KNOWN_EFFORT_LEVELS:
            raw_model = base_model.strip()
            inferred_effort = cand
    eff = (explicit_effort or "").strip().lower() or inferred_effort
    return raw_model, eff


def format_model_with_effort(model: str, effort: str = "") -> str:
    """格式化模型与推理强度组合标识，用于协作房间消息头与会话审计展示。"""
    m, eff = parse_model_and_effort(model, effort)
    if m and eff:
        return f"{m}@{eff}"
    if m:
        return m
    if eff:
        return f"(default)@{eff}"
    return "(default)"


def build_official_cli_cmd(
    agent: str,
    prompt: str,
    native_session: str | None,
    model: str,
    timeout: int,
    safe: bool,
    unified_title: str = "",
    auto_approve: bool = True,
    effort: str = "",
    fork_session: bool = False,
    stream: bool = True,
) -> list[str]:
    base = resolve_agent_argv0(agent)
    m, eff = parse_model_and_effort(model, effort)
    if agent == "agy":
        cmd = [*base]
        if native_session:
            cmd += ["--conversation", native_session]
        if m:
            cmd += ["--model", m]
        if eff:
            cmd += ["--effort", eff]
        cmd += ["--print", prompt, "--output-format", "stream-json" if stream else "json"]
        if int(timeout or 0) > 0:
            cmd += ["--print-timeout", f"{int(timeout)}s"]
        if safe:
            cmd += ["--sandbox", "--mode", "auto", "--dangerously-skip-permissions"]
        elif auto_approve:
            cmd += ["--mode", "accept-edits", "--dangerously-skip-permissions"]
        return cmd
    if agent == "claude":
        cmd = [*base, "-p", prompt, "--output-format", "stream-json" if stream else "json"]
        if stream:
            cmd += ["--verbose", "--include-partial-messages"]
        if m:
            cmd += ["--model", m]
        if eff:
            cmd += ["--effort", eff]
        safe_title = sanitize_english_session_title(unified_title)
        if safe_title:
            cmd += ["--name", safe_title]
        if native_session:
            cmd += ["--resume", native_session]
            if fork_session:
                cmd += ["--fork-session"]
        if safe:
            cmd += ["--permission-mode", "plan"]
        elif auto_approve:
            cmd += ["--permission-mode", "bypassPermissions"]
        return cmd
    if agent == "claude-us":
        clean_prompt = sanitize_human_prompt_for_claude_us(prompt)
        clamped_timeout = 1800 if int(timeout or 0) <= 0 else max(15, min(int(timeout), 300))
        cmd = [*base, "--json", "--timeout", str(clamped_timeout)]
        if not native_session or fork_session:
            cmd.append("-n")
        if not uses_stdin_prompt("claude-us", clean_prompt):
            cmd.append(clean_prompt)
        return cmd
    if agent == "codex":
        tail = ["--json", "--skip-git-repo-check", "--color", "never", "--trust"]
        if m:
            tail += ["--model", m]
        if eff:
            tail += ["-c", f"model_reasoning_effort={eff}"]
        if safe:
            tail += ["--sandbox", "read-only"]
        elif auto_approve:
            tail += ["--dangerously-bypass-approvals-and-sandbox"]
        prompt_arg = "-" if len(prompt) > CODEX_STDIN_PROMPT_THRESHOLD else prompt
        if native_session:
            return [*base, "exec", *tail, "resume", native_session, prompt_arg]
        return [*base, "exec", *tail, prompt_arg]
    if agent == "grok":
        cmd = [*base]
        if m:
            cmd += ["--model", m]
        if eff:
            cmd += ["--reasoning-effort", eff]
        if native_session:
            cmd += ["--resume", native_session]
            if fork_session:
                cmd += ["--fork-session"]
        if safe:
            cmd += ["--permission-mode", "plan", "--always-approve", "--disallowed-tools", "use_tool,ask_user_question"]
        elif auto_approve:
            cmd += ["--permission-mode", "bypassPermissions", "--always-approve"]
        if stream:
            cmd += ["--single", prompt, "--output-format", "streaming-messages-json", "--include-partial-messages"]
        else:
            cmd += ["--single", prompt, "--output-format", "json"]
        return cmd
    if agent == "gemini":
        cmd = [*base, "-p", prompt, "--output-format", "stream-json" if stream else "json", "--skip-trust"]
        if m:
            cmd += ["--model", m]
        if native_session:
            cmd += ["--resume", native_session]
            if fork_session:
                cmd += ["--fork-session"]
        if safe:
            cmd += ["--approval-mode", "plan"]
        elif auto_approve:
            cmd += ["--approval-mode", "yolo"]
        return cmd
    if agent == "dsh":
        cmd = [*base, "--profile", "headless", "--json"]
        if safe:
            cmd += ["--permission-mode", "read-only", "--approval-policy", "never"]
        elif auto_approve:
            cmd += ["--permission-mode", "workspace-write", "--approval-policy", "never"]
        if native_session:
            cmd += ["--session-id", native_session]
        cmd.append(prompt)
        return cmd
    if agent == "opencode":
        cmd = [*base, "run", "--format", "json"]
        if m:
            cmd += ["--model", m]
        if native_session:
            cmd += ["--session", native_session]
            if fork_session:
                cmd += ["--fork"]
        if auto_approve and not safe:
            cmd += ["--auto"]
        if not uses_stdin_prompt("opencode", prompt):
            cmd.append(prompt)
        return cmd
    if agent == "qwen":
        cmd = [*base, "-p", prompt, "--output-format", "json"]
        if m:
            cmd += ["--model", m]
        if native_session:
            cmd += ["--resume", native_session]
            if fork_session:
                cmd += ["--fork-session"]
        return cmd
    if agent == "kimi":
        cmd = [*base, "--print", "-p", prompt, "--output-format", "stream-json"]
        if m:
            cmd += ["--model", m]
        if native_session:
            cmd += ["--resume", native_session]
            if fork_session:
                cmd += ["--fork-session"]
        return cmd
    if agent == "codebuddy":
        return xy_adapters.build_codebuddy_dispatch_cmd(
            prompt,
            cli_path=base[-1],
            bg=False,
            model=m,
            effort=eff,
            context_window=os.environ.get("CODEBUDDY_CONTEXT_WINDOW", "").strip(),
            channels=["server:xingyu"] if os.environ.get("CODEBUDDY_ENABLE_CHANNELS") == "1" else None,
            print_mode=True,
            use_stdin=uses_stdin_prompt(agent, prompt),
            native_session=native_session or "",
            fork_session=fork_session,
            safe=safe,
            auto_approve=auto_approve,
        )
    if agent == "hermes":
        if shutil.which("hermes"):
            return ["hermes", "chat", "-q", prompt, "--format", "stream-json"]
        wsl_distro = _detect_wsl_hermes()
        if wsl_distro:
            return ["wsl", "-d", wsl_distro, "--", "hermes", "chat", "-q", prompt, "--format", "stream-json"]
        return ["hermes", "chat", "-q", prompt, "--format", "stream-json"]
    if agent == "openclaw":
        # 无头单轮执行（不依赖常驻 Gateway），提示词经 stdin 的 --message-file - 传入，避免命令行长度限制。
        cmd = ["openclaw", "agent", "exec", "--json", "--message-file", "-"]
        if m:
            cmd += ["--model", m]
        if eff:
            cmd += ["--thinking", eff]
        if int(timeout or 0) > 0:
            cmd += ["--timeout", str(min(int(timeout), 3600))]
        if shutil.which("openclaw"):
            return cmd
        wsl_distro = _detect_wsl_openclaw()
        if wsl_distro:
            return ["wsl", "-d", wsl_distro, "--", *cmd]
        return cmd

    # Pluggable user-defined adapter in ~/.xingyu/agents.json
    custom = load_custom_agents()
    if agent in custom:
        spec = custom[agent]
        tpl_vars = {"prompt": prompt, "model": m, "effort": eff, "session_id": native_session or "", "title": unified_title}
        cmd = [str(tok).format(**tpl_vars) for tok in (spec.get("cmd") or [])]
        if m and spec.get("model_args"):
            cmd += [str(tok).format(**tpl_vars) for tok in spec["model_args"]]
        if eff and spec.get("effort_args"):
            cmd += [str(tok).format(**tpl_vars) for tok in spec["effort_args"]]
        if native_session and spec.get("resume_args"):
            cmd += [str(tok).format(**tpl_vars) for tok in spec["resume_args"]]
        if safe and spec.get("safe_args"):
            cmd += [str(tok).format(**tpl_vars) for tok in spec["safe_args"]]
        elif auto_approve and spec.get("auto_args"):
            cmd += [str(tok).format(**tpl_vars) for tok in spec["auto_args"]]
        if cmd:
            return cmd
    raise ValueError(f"unsupported agent: {agent}")


def parse_cli_json_output(stdout: str) -> tuple[str, str | None]:
    text = ""
    session_id = None
    stream_deltas: list[str] = []
    assistant_chunks: list[str] = []
    payload_chunks: list[str] = []
    objects = _parse_cli_json_objects(stdout)
    for obj in objects:
        nested_res = obj.get("result") if isinstance(obj.get("result"), dict) else None
        candidates = [obj, nested_res] if nested_res else [obj]
        for cand in candidates:
            session_id = (
                cand.get("conversation_id")
                or cand.get("session_id")
                or cand.get("sessionId")
                or cand.get("sessionID")
                or cand.get("session_key")
                or cand.get("thread_id")
                or (cand.get("thread") or {}).get("id")
                or session_id
            )
            for key in ("result", "response", "reply", "text", "message", "final_message", "final"):
                v = cand.get(key)
                if isinstance(v, str) and v.strip():
                    text = v
            payloads = cand.get("payloads")
            if isinstance(payloads, list):
                for pl in payloads:
                    if isinstance(pl, dict) and isinstance(pl.get("text"), str) and pl["text"].strip():
                        payload_chunks.append(pl["text"])
                    elif isinstance(pl, str) and pl.strip():
                        payload_chunks.append(pl)
        item = obj.get("item")
        if isinstance(item, dict) and item.get("type") == "agent_message":
            inner = item.get("text") or item.get("content")
            if isinstance(inner, str) and inner.strip():
                text = inner
        # opencode run --format json: {"type":"text","sessionID":"...","part":{"type":"text","text":"..."}}
        part = obj.get("part")
        if isinstance(part, dict) and part.get("type") == "text" and isinstance(part.get("text"), str) and part["text"].strip():
            assistant_chunks.append(part["text"])
        # 采集流式增量正文作为兜底（如 stream-json 尾包尚未返回汇总 result）
        su = obj.get("step_update")
        if isinstance(su, dict) and su.get("step_type") == "agent_response" and isinstance(su.get("text_delta"), str):
            stream_deltas.append(su["text_delta"])
        ev = obj.get("event")
        if isinstance(ev, dict):
            delta = ev.get("delta")
            if isinstance(delta, dict) and delta.get("type") == "text_delta" and isinstance(delta.get("text"), str):
                stream_deltas.append(delta["text"])
        msg = obj.get("message")
        if obj.get("type") == "assistant" and isinstance(msg, dict) and isinstance(msg.get("content"), list):
            for blk in msg["content"]:
                if isinstance(blk, dict) and blk.get("type") == "text" and isinstance(blk.get("text"), str) and blk["text"].strip():
                    assistant_chunks.append(blk["text"])
    if not text:
        joined_delta = "".join(stream_deltas).strip()
        payload_text = "\n".join(payload_chunks).strip()
        text = joined_delta or payload_text or (assistant_chunks[-1].strip() if assistant_chunks else "") or stdout.strip()
    return text, session_id


def _parse_cli_json_objects(stdout: str) -> list[dict]:
    objects: list[dict] = []
    # 1) Whole-stdout JSON array (e.g. codebuddy --output-format json emits an event array).
    if stdout:
        a_s, a_e = stdout.find("["), stdout.rfind("]")
        if a_s >= 0 and a_e > a_s:
            try:
                arr = json.loads(stdout[a_s : a_e + 1])
                if isinstance(arr, list):
                    dict_items = [x for x in arr if isinstance(x, dict)]
                    if dict_items:
                        return dict_items
            except json.JSONDecodeError:
                pass
    # 2) Line-delimited JSON objects (NDJSON / stream-json).
    for line in (stdout or "").splitlines():
        line = line.strip()
        if line.startswith("{") and line.endswith("}"):
            try:
                obj = json.loads(line)
                if isinstance(obj, dict):
                    objects.append(obj)
            except json.JSONDecodeError:
                pass
    if not objects and stdout:
        s, e = stdout.find("{"), stdout.rfind("}")
        if s >= 0 and e > s:
            try:
                obj = json.loads(stdout[s : e + 1])
                if isinstance(obj, dict):
                    objects.append(obj)
            except json.JSONDecodeError:
                pass
    return objects


def extract_cli_json_error(stdout: str) -> str:
    """
    识别 CLI 退出码为 0 但实际空输出/被无头权限拦截/返回 ERROR 状态的静默失败，
    避免把整段错误 JSON 误当成模型正文回传到作战室。
    """
    objects = _parse_cli_json_objects(stdout)
    if not objects:
        return ""
    for obj in objects:
        if obj.get("ok") is False:
            err_obj = obj.get("error")
            if isinstance(err_obj, dict):
                err_msg = err_obj.get("message") or err_obj.get("type") or err_obj.get("kind")
            else:
                err_msg = err_obj
            return str(err_msg or "cli returned ok=false").strip()
        if obj.get("is_error") is True:
            err_msg = (
                obj.get("result")
                if isinstance(obj.get("result"), str) and obj.get("result").strip()
                else obj.get("error")
            )
            if not err_msg and isinstance(obj.get("errors"), list):
                err_msg = "; ".join(str(x).strip() for x in obj["errors"] if str(x).strip())
            if not err_msg:
                sub = str(obj.get("subtype") or "").strip()
                stop_r = str(obj.get("stop_reason") or "").strip()
                if sub or stop_r:
                    err_msg = f"{sub} (stop_reason={stop_r})" if (sub and stop_r) else (sub or f"stop_reason={stop_r}")
            return str(err_msg or "cli returned is_error=true").strip()
        nested_res = obj.get("result") if isinstance(obj.get("result"), dict) else None
        candidates = [obj, nested_res] if nested_res else [obj]
        for cand in candidates:
            for key in ("result", "response", "reply", "text", "message", "final_message"):
                v = cand.get(key)
                if isinstance(v, str) and v.strip():
                    return ""
        item = obj.get("item")
        if isinstance(item, dict) and item.get("type") == "agent_message":
            inner = item.get("text") or item.get("content")
            if isinstance(inner, str) and inner.strip():
                return ""
    for obj in objects:
        nested_res = obj.get("result") if isinstance(obj.get("result"), dict) else None
        for cand in ([obj, nested_res] if nested_res else [obj]):
            denied = cand.get("denied_actions")
            if isinstance(denied, list) and denied:
                names: list[str] = []
                for d in denied:
                    if isinstance(d, dict):
                        names.append(str(d.get("display_name") or d.get("action") or "tool"))
                    else:
                        names.append(str(d))
                return f"cli auto-denied actions: {','.join(names)}"
    for obj in objects:
        nested_res = obj.get("result") if isinstance(obj.get("result"), dict) else None
        for cand in ([obj, nested_res] if nested_res else [obj]):
            status = str(cand.get("status") or "").strip().upper()
            err = str(cand.get("error") or "").strip()
            if status == "ERROR" or err or cand.get("ok") is False:
                return err or ("cli returned ok=false" if cand.get("ok") is False else "cli returned ERROR status")
    return ""


def collect_rooms_meta(projects: dict[str, Path], agents: list[str] | None = None) -> dict[str, dict]:
    meta: dict[str, dict] = {}
    for room, repo_dir in projects.items():
        info: dict[str, object] = {"branch": "", "head_sha": "", "head_ts": 0, "dirty_files": 0, "sessions": []}
        if (repo_dir / ".git").exists():
            try:
                br = subprocess.run(["git", "rev-parse", "--abbrev-ref", "HEAD"], cwd=str(repo_dir), capture_output=True, text=True, timeout=5, **_NO_WINDOW_KWARGS)
                if br.returncode == 0:
                    info["branch"] = br.stdout.strip()
                lg = subprocess.run(["git", "log", "-1", "--format=%h %ct"], cwd=str(repo_dir), capture_output=True, text=True, timeout=5, **_NO_WINDOW_KWARGS)
                if lg.returncode == 0 and lg.stdout.strip():
                    parts = lg.stdout.strip().split()
                    if len(parts) >= 2:
                        info["head_sha"] = parts[0]
                        info["head_ts"] = int(parts[1])
                st = subprocess.run(["git", "status", "--porcelain"], cwd=str(repo_dir), capture_output=True, text=True, timeout=5, **_NO_WINDOW_KWARGS)
                changed: list[str] = []
                if st.returncode == 0:
                    dirty_lines = [ln for ln in st.stdout.splitlines() if ln.strip()]
                    info["dirty_files"] = len(dirty_lines)
                    for ln in dirty_lines:
                        fp = ln[3:].strip().replace("\\", "/")
                        if fp and fp not in changed:
                            changed.append(fp)
                df = subprocess.run(["git", "diff", "--name-only", "HEAD~5..HEAD"], cwd=str(repo_dir), capture_output=True, text=True, timeout=5, **_NO_WINDOW_KWARGS)
                if df.returncode == 0:
                    for ln in df.stdout.splitlines():
                        fp = ln.strip().replace("\\", "/")
                        if fp and fp not in changed:
                            changed.append(fp)
                info["recent_changed_files"] = changed[:25]
            except Exception:
                pass
        try:
            info["sessions"] = xy_sess.compact_sessions_for_heartbeat(repo_dir, agents or ["claude", "codex", "agy"], limit=10)
        except Exception:
            info["sessions"] = []
        meta[room] = info
    return meta


def collect_agent_states(
    agents: list[str],
    probe_cache: dict[str, tuple[bool, str]],
    *,
    checked_at: str | None = None,
) -> dict[str, dict[str, Any]]:
    """Aggregate real-time per-agent health, active local tasks, and qa_only mode."""
    active_by_agent: dict[str, list[dict[str, str]]] = {}
    for item in xy_rewind.list_active_procs():
        ag = str(item.get("agent") or "").strip().lower()
        if ag:
            active_by_agent.setdefault(ag, []).append(item)

    qa_only_set = get_qa_only_agents()
    ts = checked_at or datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")
    states: dict[str, dict[str, Any]] = {}
    for raw_a in agents:
        a = (raw_a or "").strip().lower()
        if not a:
            continue
        ok, raw_reason = probe_cache.get(a, (True, "ready"))
        breaker_open, breaker_reason = is_agent_circuit_open(a)
        active_list = active_by_agent.get(a, [])
        busy = len(active_list) > 0
        if breaker_open and not busy:
            ok = False
            raw_reason = f"circuit_open:{breaker_reason}"
        health = "ready" if (ok or busy) else "degraded"
        mode = "qa_only" if a in qa_only_set else "full"
        reason = str(raw_reason or ("ready" if ok else "probe failed")).strip() or ("ready" if ok else "probe failed")
        active_rooms = sorted({str(it.get("room") or "") for it in active_list if it.get("room")})
        states[a] = {
            "health": health,
            "busy": busy,
            "active_tasks": len(active_list),
            "active_rooms": active_rooms,
            "mode": mode,
            "reason": reason,
            "checked_at": ts,
        }
    return states


def refresh_probe_cache(
    agents: list[str],
    probe_cache: dict[str, tuple[bool, str]],
    *,
    skip_probe: bool = False,
) -> dict[str, tuple[bool, str]]:
    """Refresh lightweight agent readiness checks while skipping currently busy agents."""
    if skip_probe:
        for raw_a in agents:
            a = (raw_a or "").strip().lower()
            if a:
                probe_cache[a] = (True, "forced (--no-probe)")
        return probe_cache

    busy_agents = {
        str(item.get("agent") or "").strip().lower()
        for item in xy_rewind.list_active_procs()
        if item.get("agent")
    }
    for raw_a in agents:
        a = (raw_a or "").strip().lower()
        if not a:
            continue
        if a in busy_agents:
            if a not in probe_cache:
                probe_cache[a] = (True, "ready")
            continue
        try:
            ok, reason = probe_agent(a)
        except Exception as exc:
            ok, reason = False, f"probe error: {exc}"
        probe_cache[a] = (bool(ok), str(reason or ("ready" if ok else "probe failed")))
    return probe_cache


def new_traceparent() -> str:
    """Generate a W3C Trace Context traceparent header (version 00, sampled flag 01)."""
    return f"00-{secrets.token_hex(16)}-{secrets.token_hex(8)}-01"


def send_heartbeat(
    mcp_url: str,
    pat: str,
    node_id: str,
    rooms: list[str],
    rooms_meta: dict[str, dict],
    agents: list[str],
    worktree_mode: bool,
    safe_mode: bool,
    status: str = "online",
    agent_states: dict[str, dict[str, Any]] | None = None,
) -> None:
    hb_url = derive_engine_api_url(mcp_url, "rooms/heartbeat")
    meta_payload: dict[str, Any] = dict(rooms_meta or {})
    if agent_states:
        meta_payload[AGENT_STATES_META_KEY] = agent_states
    payload: dict[str, Any] = {
        "node_id": node_id,
        "rooms": rooms,
        "rooms_meta": meta_payload,
        "agents": agents,
        "worktree_mode": worktree_mode,
        "safe_mode": safe_mode,
        "status": status,
    }
    if agent_states:
        payload["agent_states"] = agent_states
    req = urllib.request.Request(
        hb_url,
        data=json.dumps(payload).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {pat}",
            "Content-Type": "application/json",
            "User-Agent": UA,
            "traceparent": new_traceparent(),
        },
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=10) as resp:
        resp.read()


def _is_retryable_mcp_error(exc: Exception) -> bool:
    """判断 MCP 调用异常是否属于可退避重试的瞬态连接/后端抖动。"""
    if isinstance(exc, urllib.error.HTTPError):
        return exc.code in (429, 502, 503, 504)
    if isinstance(exc, (urllib.error.URLError, TimeoutError, OSError)):
        return True
    msg = str(exc).upper()
    return any(tok in msg for tok in ("HELPER_UNAVAILABLE", "DB UNAVAILABLE", "TEMPORARILY UNAVAILABLE", "BAD GATEWAY", "GATEWAY TIMEOUT"))


def mcp_call(url: str, pat: str, tool_name: str, arguments: dict, max_attempts: int = 3) -> dict:
    # 写操作（room_post / conversation_send）仅在携带幂等键 client_msg_id 时才对瞬态异常自动重试，防止重复发帖。
    can_retry = tool_name not in ("room_post", "conversation_send") or bool(str(arguments.get("client_msg_id") or "").strip())
    attempts = max(1, max_attempts) if can_retry else 1
    payload = {
        "jsonrpc": "2.0",
        "id": int(time.time() * 1000) % 1_000_000,
        "method": "tools/call",
        "params": {"name": tool_name, "arguments": arguments},
    }
    body = json.dumps(payload).encode("utf-8")
    last_exc: Exception | None = None
    for attempt in range(attempts):
        req = urllib.request.Request(
            url,
            data=body,
            headers={
                "Authorization": f"Bearer {pat}",
                "Content-Type": "application/json",
                "User-Agent": UA,
                "traceparent": new_traceparent(),
            },
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=20) as resp:
                data = json.loads(resp.read().decode("utf-8", "replace"))
            if "error" in data:
                err = RuntimeError(f"MCP error: {data['error']}")
                if attempt + 1 < attempts and _is_retryable_mcp_error(err):
                    last_exc = err
                    time.sleep(min(2.0 * (2 ** attempt), 8.0))
                    continue
                raise err
            return json.loads(data["result"]["content"][0]["text"])
        except Exception as exc:
            last_exc = exc
            if attempt + 1 < attempts and _is_retryable_mcp_error(exc):
                time.sleep(min(2.0 * (2 ** attempt), 8.0))
                continue
            raise
    assert last_exc is not None
    raise last_exc


def sanitize_slug(s: str) -> str:
    return re.sub(r"[^a-zA-Z0-9_-]+", "-", s).strip("-").lower() or "default"


def ensure_worktree(repo_dir: Path, room: str, session_name: str, agent: str) -> tuple[Path, str]:
    """Create or reuse an isolated git worktree per (room, session, agent) for multi-session concurrency."""
    if not (repo_dir / ".git").exists():
        return repo_dir, "(non-git)"
    wt_root = repo_dir / ".xingyu-worktrees"
    wt_root.mkdir(parents=True, exist_ok=True)
    r_s, s_s, a_s = sanitize_slug(room), sanitize_slug(session_name), sanitize_slug(agent)
    wt_dir = wt_root / f"{r_s}-{s_s}-{a_s}"
    branch = f"agent/{r_s}/{s_s}/{a_s}"
    if not wt_dir.exists():
        res = subprocess.run(["git", "worktree", "add", "-b", branch, str(wt_dir), "HEAD"], cwd=str(repo_dir), capture_output=True, text=True, **_NO_WINDOW_KWARGS)
        if res.returncode != 0:
            res2 = subprocess.run(["git", "worktree", "add", str(wt_dir), branch], cwd=str(repo_dir), capture_output=True, text=True, **_NO_WINDOW_KWARGS)
            if res2.returncode != 0:
                return repo_dir, f"(worktree-fallback: {res2.stderr.strip()[:80]})"
    try:
        import xingyu_worktree as xy_wt
        xy_wt.link_shared_paths(repo_dir, wt_dir)
        xy_wt.setup_worktree_env(repo_dir, wt_dir, branch=branch)
    except Exception:
        pass
    return wt_dir, branch


def ensure_claude_lease_hook(work_dir: Path) -> None:
    """Install Claude Code PreToolUse hard lease guard into <work_dir>/.claude/settings.local.json."""
    guard_script = Path(__file__).resolve().parent / "xingyu_lease_guard.py"
    if not guard_script.exists():
        return
    claude_dir = work_dir / ".claude"
    claude_dir.mkdir(parents=True, exist_ok=True)
    cfg_path = claude_dir / "settings.local.json"
    cfg: dict = {}
    if cfg_path.exists():
        try:
            cfg = json.loads(cfg_path.read_text(encoding="utf-8"))
        except Exception:
            cfg = {}
    cmd_str = f'"{sys.executable}" "{guard_script}"'
    hooks = cfg.setdefault("hooks", {})
    pre = hooks.setdefault("PreToolUse", [])
    already = any(
        isinstance(entry, dict)
        and any(isinstance(h, dict) and "xingyu_lease_guard.py" in str(h.get("command", "")) for h in entry.get("hooks", []))
        for entry in pre
    )
    if not already:
        pre.append({
            "matcher": "Write|Edit|MultiEdit|NotebookEdit",
            "hooks": [{"type": "command", "command": cmd_str}],
        })
        cfg_path.write_text(json.dumps(cfg, ensure_ascii=False, indent=2), encoding="utf-8")


def invoke_acp_agent(
    *,
    url: str,
    pat: str,
    agent: str,
    custom_spec: dict[str, Any],
    room: str,
    session_name: str,
    display_model: str,
    clean_model: str,
    clean_effort: str,
    prompt: str,
    cwd: Path,
    repo_root: Path,
    prev_sid: str | None,
    unified_title: str,
    session_resolution: str,
    task_id: str,
    conversation_id: str = "",
    timeout_sec: int = 300,
    approval_fn: Any = None,
) -> dict[str, Any]:
    """Drive any ACP-compatible stdio agent via xingyu_acp.ACPClient and bridge permission gates."""
    import xingyu_acp as xy_acp

    tpl_vars = {
        "prompt": prompt,
        "model": clean_model,
        "effort": clean_effort,
        "session_id": prev_sid or "",
        "title": unified_title,
        "cwd": str(cwd),
    }
    cmd = [str(tok).format(**tpl_vars) for tok in (custom_spec.get("cmd") or [])]
    if clean_model and custom_spec.get("model_args"):
        cmd += [str(tok).format(**tpl_vars) for tok in custom_spec["model_args"]]
    if not cmd:
        return {
            "ok": False,
            "agent": agent,
            "model": display_model,
            "effort": clean_effort,
            "session": session_name,
            "session_id": prev_sid,
            "unified_title": unified_title,
            "session_resolution": session_resolution,
            "error": f"ACP agent {agent!r} has empty cmd in agents.json",
            "elapsed_s": 0.0,
        }

    env = os.environ.copy()
    env.pop("SSLKEYLOGFILE", None)
    if isinstance(custom_spec.get("env"), dict):
        for ek, ev in custom_spec["env"].items():
            env[str(ek)] = str(ev)
    env["NO_COLOR"] = "1"
    env["PYTHONIOENCODING"] = "utf-8"
    env["XINGYU_MCP_URL"] = url
    env["XINGYU_PAT"] = pat
    env["XINGYU_ROOM"] = room
    env["XINGYU_AGENT"] = agent
    env["XINGYU_REPO_ROOT"] = str(repo_root)
    if agent.strip().lower() == "codebuddy":
        env.setdefault("CODEBUDDY_FORCE_LITE_WB_BUNDLE", "1")
        env.setdefault("CODEBUDDY_SKIP_GIT_BASH_CHECK", "1")

    approval_cfg = None
    if url and pat and conversation_id and task_id:
        approval_cfg = xy_acp.ApprovalGateConfig(
            mcp_url=url,
            pat=pat,
            conversation_id=conversation_id,
            task_id=task_id,
            timeout_sec=max(30, int(timeout_sec or 300)),
        )

    started = time.time()
    try:
        with xy_acp.ACPClient(cmd, cwd=str(cwd), env=env, approval_cfg=approval_cfg, approval_fn=approval_fn) as client:
            if client._proc is not None and task_id:
                xy_rewind.register_active_proc(task_id, room=room, session=session_name, agent=agent, proc=client._proc)
            init_res = client.initialize()
            caps = init_res.get("agentCapabilities") if isinstance(init_res.get("agentCapabilities"), dict) else {}
            final_sid = prev_sid or ""
            if final_sid and caps.get("loadSession"):
                try:
                    client.session_load(final_sid, str(cwd))
                except Exception:
                    sess_res = client.session_new(str(cwd))
                    final_sid = str(sess_res.get("sessionId") or "")
            else:
                sess_res = client.session_new(str(cwd))
                final_sid = str(sess_res.get("sessionId") or prev_sid or "")

            prompt_out = client.session_prompt(final_sid, prompt)
            updates = prompt_out.get("updates") or []
            result_obj = prompt_out.get("result") if isinstance(prompt_out.get("result"), dict) else {}
            text = xy_acp.extract_acp_text(updates, result_obj)
            stop_reason = str(result_obj.get("stopReason") or "").strip()
            ok = bool(text) and stop_reason != "cancelled"
            if final_sid:
                xy_sess.save_session_entry(
                    f"{room}:{session_name}:{agent}",
                    final_sid,
                    room=room,
                    session_name=session_name,
                    agent=agent,
                    unified_title=unified_title,
                    cwd=str(cwd),
                )
            res_dict: dict[str, Any] = {
                "ok": ok,
                "protocol": "acp",
                "agent": agent,
                "model": display_model,
                "effort": clean_effort,
                "session": session_name,
                "session_id": final_sid or None,
                "unified_title": unified_title,
                "session_resolution": session_resolution,
                "exit_code": 0 if ok else 1,
                "stop_reason": stop_reason,
                "text": text,
                "stderr_tail": "",
                "elapsed_s": round(time.time() - started, 1),
            }
            if not ok and not text:
                res_dict["error"] = f"ACP agent returned empty output (stopReason={stop_reason or 'unknown'})"
            return res_dict
    except Exception as exc:
        return {
            "ok": False,
            "protocol": "acp",
            "agent": agent,
            "model": display_model,
            "effort": clean_effort,
            "session": session_name,
            "session_id": prev_sid,
            "unified_title": unified_title,
            "session_resolution": session_resolution,
            "exit_code": 1,
            "text": "",
            "error": f"ACP error: {exc}",
            "stderr_tail": "",
            "elapsed_s": round(time.time() - started, 1),
        }
    finally:
        if task_id:
            xy_rewind.unregister_active_proc(task_id)


def invoke_native_agent(
    url: str,
    pat: str,
    agent: str,
    room: str,
    session_name: str,
    model: str,
    prompt: str,
    cwd: Path,
    repo_root: Path,
    timeout_sec: int,
    safe: bool,
    enforce_lease_hook: bool,
    explicit_native_id: str = "",
    session_title: str = "",
    auto_attach: bool = False,
    effort: str = "",
    task_id: str = "",
    fork_session: bool = False,
    stream_target_id: str = "",
    display_sender: str = "",
    node_id: str = "",
    conversation_id: str = "",
) -> dict:
    clean_model, clean_effort = parse_model_and_effort(model, effort)
    display_model = format_model_with_effort(clean_model, clean_effort)
    skey = f"{room}:{session_name}:{agent}"

    # 守卫 A：低 Token 保护期内，qa_only Agent 仅允许 safe=True 的只读问答/思路咨询
    if is_qa_only_agent(agent) and not safe:
        return {
            "ok": False,
            "blocked": True,
            "blocked_reason": "qa_only_low_token",
            "agent": agent,
            "model": display_model,
            "effort": clean_effort,
            "session": session_name,
            "session_id": None,
            "unified_title": "",
            "session_resolution": "blocked",
            "error": (
                f"BLOCKED ({agent}): currently restricted to Q&A / architecture guidance only "
                f"(low token protection; safe=True required, coding/write dispatches are disabled)."
            ),
            "elapsed_s": 0.0,
        }

    rewind_note = xy_rewind.consume_rewind_context_note(room, session_name, agent)
    resolved = xy_sess.resolve_session_for_dispatch(
        room=room,
        session_name=session_name,
        agent=agent,
        repo_dir=cwd,
        explicit_native_id=explicit_native_id,
        session_title=session_title,
        auto_attach=auto_attach,
        task_body=prompt,
    )
    prev_sid = resolved.get("native_session_id")
    if agent.strip().lower() == "claude-us" and prev_sid:
        latest_x99_sid = xy_sess.get_latest_agent_session_id("claude-us")
        if prev_sid != latest_x99_sid:
            prev_sid = None
    unified_title = resolved.get("unified_title", "")
    english_only = is_english_only_agent(agent)
    if english_only:
        unified_title = sanitize_english_session_title(unified_title, room, session_name)
    is_new_session = not bool(prev_sid)
    human_only = is_human_only_agent(agent)
    project_brief = ""
    needs_project_bootstrap = False
    if is_new_session and not human_only and not safe and not is_qa_only_agent(agent):
        try:
            import xingyu_agent_bootstrap as xy_bootstrap

            needs_project_bootstrap = xy_bootstrap.needs_bootstrap(repo_root, agent, room)
        except Exception:
            needs_project_bootstrap = False
    if is_new_session and not human_only and not english_only:
        try:
            space_id = ""
            if CONFIG_PATH.exists():
                saved_cfg = json.loads(CONFIG_PATH.read_text(encoding="utf-8"))
                sp_entry = (saved_cfg.get("project_spaces") or {}).get(room) or {}
                space_id = str(sp_entry.get("project_space_id") or sp_entry.get("space_id") or "")
            project_brief = xy_ctx.sync_project_brief(url, pat, room, repo_root, space_id=space_id)
        except Exception:
            project_brief = ""
    if human_only:
        wrapped_prompt = sanitize_human_prompt_for_claude_us(prompt)
    else:
        effective_rewind = "" if (english_only and rewind_note and contains_chinese_text(rewind_note)) else rewind_note
        prompt_with_rewind = (
            f"[CHECKPOINT REWIND CONTEXT]\n{effective_rewind}\n\n{prompt}"
            if effective_rewind
            else prompt
        )
        wrapped_prompt = xy_ctx.build_dispatched_prompt(
            prompt_with_rewind,
            is_new_session=is_new_session,
            project_brief=project_brief,
            first_turn=is_new_session,
            needs_project_bootstrap=needs_project_bootstrap,
            agent=agent,
            room=room,
        )

    # 守卫 B：永久出站零中文防火墙（提示词、日志、代码、Diff、注释、审计上下文与标题一律严禁中文）
    ok_en, en_err = validate_english_only_outbound(agent, wrapped_prompt, unified_title)
    if not ok_en:
        return {
            "ok": False,
            "blocked": True,
            "blocked_reason": "english_only_violation",
            "agent": agent,
            "model": display_model,
            "effort": clean_effort,
            "session": session_name,
            "session_id": prev_sid,
            "unified_title": unified_title,
            "session_resolution": "blocked",
            "error": en_err,
            "elapsed_s": 0.0,
        }

    if is_acp_agent(agent):
        acp_spec = load_custom_agents().get(agent.strip().lower()) or {}
        acp_res = invoke_acp_agent(
            url=url,
            pat=pat,
            agent=agent,
            custom_spec=acp_spec,
            room=room,
            session_name=session_name,
            display_model=display_model,
            clean_model=clean_model,
            clean_effort=clean_effort,
            prompt=wrapped_prompt,
            cwd=cwd,
            repo_root=repo_root,
            prev_sid=prev_sid,
            unified_title=unified_title,
            session_resolution=resolved.get("resolution", ""),
            task_id=task_id,
            conversation_id=conversation_id,
            timeout_sec=timeout_sec,
        )
        if acp_res.get("ok") and rewind_note:
            xy_rewind.clear_rewind_context_note(room, session_name, agent)
        return acp_res

    cmd = build_official_cli_cmd(
        agent, wrapped_prompt, prev_sid, clean_model, timeout_sec, safe,
        unified_title=unified_title, auto_approve=True, effort=clean_effort,
        fork_session=fork_session,
    )
    if enforce_lease_hook and agent == "claude" and not safe:
        ensure_claude_lease_hook(cwd)
    env = os.environ.copy()
    env.pop("SSLKEYLOGFILE", None)
    custom_spec = load_custom_agents().get(agent)
    if custom_spec and isinstance(custom_spec.get("env"), dict):
        for ek, ev in custom_spec["env"].items():
            env[str(ek)] = str(ev)
    env["NO_COLOR"] = "1"
    env["PYTHONIOENCODING"] = "utf-8"
    env["XINGYU_MCP_URL"] = url
    env["XINGYU_PAT"] = pat
    env["XINGYU_ROOM"] = room
    env["XINGYU_AGENT"] = agent
    env["XINGYU_REPO_ROOT"] = str(repo_root)
    if agent.strip().lower() == "codebuddy":
        env.setdefault("CODEBUDDY_FORCE_LITE_WB_BUNDLE", "1")
        env.setdefault("CODEBUDDY_SKIP_GIT_BASH_CHECK", "1")
    use_stdin_prompt = uses_stdin_prompt(agent, wrapped_prompt)
    started = time.time()
    proc: subprocess.Popen[str] | None = None
    try:
        proc = subprocess.Popen(
            cmd,
            cwd=str(cwd),
            env=env,
            stdin=subprocess.PIPE if use_stdin_prompt else subprocess.DEVNULL,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            encoding="utf-8",
            errors="replace",
            **_NO_WINDOW_KWARGS,
        )
        xy_rewind.register_active_proc(
            task_id, room=room, session=session_name, agent=agent, proc=proc
        )
        stdout_txt, stderr_txt = xy_stream.run_streaming_subprocess(
            proc,
            agent=agent,
            room=room,
            session_name=session_name,
            display_sender=display_sender or agent,
            model=display_model,
            effort=clean_effort,
            node_id=node_id,
            task_id=task_id,
            reply_to_id=stream_target_id or task_id,
            work_dir=cwd,
            repo_root=repo_root,
            stdin_text=wrapped_prompt if use_stdin_prompt else None,
            timeout_sec=(int(timeout_sec) + 30 if int(timeout_sec or 0) > 0 else 0),
            abort_check_fn=(lambda: xy_rewind.is_task_aborted(task_id)) if task_id else None,
            mcp_url=url,
            pat=pat,
            claude_us_url=(os.environ.get("CLAUDE_US_URL") or CLAUDE_US_DEFAULT_URL).strip(),
        )
        if xy_rewind.is_task_aborted(task_id):
            return {
                "ok": False,
                "aborted": True,
                "agent": agent,
                "model": display_model,
                "effort": clean_effort,
                "session": session_name,
                "session_id": prev_sid,
                "unified_title": unified_title,
                "session_resolution": resolved.get("resolution", ""),
                "error": "aborted by checkpoint rewind",
                "elapsed_s": round(time.time() - started, 1),
            }
        cli_err = extract_cli_json_error(stdout_txt or "")
        clean_terminal = xy_stream.has_clean_terminal_result(stdout_txt or "")
        proc_ok = proc.returncode == 0 or clean_terminal
        if not proc_ok and not cli_err and (stderr_txt or "").strip():
            cli_err = extract_cli_json_error(stderr_txt or "")
        text, new_sid = parse_cli_json_output(stdout_txt or "")
        if cli_err:
            text = ""
        if agent.strip().lower() == "claude-us" and not new_sid and proc_ok and not cli_err and bool(text):
            new_sid = prev_sid if (prev_sid and not fork_session) else f"x99-{sanitize_slug(room)}-{sanitize_slug(session_name)}-{int(started)}"
        final_sid = new_sid or prev_sid
        if final_sid:
            if not prev_sid or final_sid != prev_sid:
                xy_sess.rename_native_session(agent, final_sid, unified_title, room=room)
            xy_sess.save_session_entry(
                skey,
                final_sid,
                room=room,
                session_name=session_name,
                agent=agent,
                unified_title=unified_title,
                cwd=str(cwd),
            )
            if proc_ok and not cli_err and rewind_note:
                xy_rewind.clear_rewind_context_note(room, session_name, agent)
        turn_wm = xy_rewind.get_session_turn_watermark(agent, final_sid) if final_sid else 0
        is_ok = proc_ok and not cli_err and bool(text)
        res_dict = {
            "ok": is_ok,
            "agent": agent,
            "model": display_model,
            "effort": clean_effort,
            "session": session_name,
            "session_id": final_sid,
            "turn_watermark": turn_wm,
            "unified_title": unified_title,
            "session_resolution": resolved.get("resolution", ""),
            "exit_code": proc.returncode,
            "text": text,
            "stderr_tail": (stderr_txt or "")[-1200:],
            "elapsed_s": round(time.time() - started, 1),
        }
        if cli_err:
            res_dict["error"] = cli_err
        elif not is_ok:
            err_lines = [ln.strip() for ln in (stderr_txt or "").splitlines() if ln.strip()]
            tail_hint = " | ".join(err_lines[-3:])[:400] if err_lines else "no output"
            res_dict["error"] = f"exit_code={proc.returncode}: {tail_hint}"
        return res_dict
    except subprocess.TimeoutExpired as exc:
        if proc is not None:
            xy_rewind._kill_proc_tree(proc)
            try:
                proc.communicate(timeout=3)
            except Exception:
                pass
        p_out = str(getattr(exc, "partial_stdout", "") or "")
        p_err = str(getattr(exc, "partial_stderr", "") or "")
        snap = getattr(exc, "snapshot", None) or {}
        reason = str(getattr(exc, "reason", "") or "timeout")
        # 若超时前其实已经收齐完整终包结果且无错误，直接收口返回成功不丢答案
        if p_out and xy_stream.has_clean_terminal_result(p_out) and not extract_cli_json_error(p_out):
            rec_text, rec_sid = parse_cli_json_output(p_out)
            if rec_text:
                final_sid = rec_sid or prev_sid
                if final_sid:
                    xy_sess.save_session_entry(
                        skey,
                        final_sid,
                        room=room,
                        session_name=session_name,
                        agent=agent,
                        unified_title=unified_title,
                        cwd=str(cwd),
                    )
                return {
                    "ok": True,
                    "recovered_from_post_result": True,
                    "agent": agent,
                    "model": display_model,
                    "effort": clean_effort,
                    "session": session_name,
                    "session_id": final_sid,
                    "unified_title": unified_title,
                    "session_resolution": resolved.get("resolution", ""),
                    "exit_code": proc.returncode if proc is not None else 0,
                    "text": rec_text,
                    "stderr_tail": p_err[-1200:],
                    "elapsed_s": round(time.time() - started, 1),
                }
        last_action = str(snap.get("last_action") or snap.get("current_action") or "").strip()
        files_touched = snap.get("files_touched") or []
        out_tail = str(snap.get("output_tail") or "").strip()
        summary_parts: list[str] = []
        if last_action:
            summary_parts.append(f"last_action={last_action}")
        if files_touched:
            summary_parts.append(f"files={','.join(str(x) for x in files_touched[:8])}")
        if out_tail:
            summary_parts.append(f"partial_output:\n{out_tail[-600:]}")
        partial_summary = " | ".join(summary_parts[:2]) + (f"\n{summary_parts[2]}" if len(summary_parts) > 2 else "")
        err_desc = f"{reason} after {round(time.time() - started, 1)}s"
        if partial_summary:
            err_desc = f"{err_desc}\n[保留中断现场]\n{partial_summary}"
        out_timeout: dict[str, Any] = {
            "ok": False,
            "aborted": xy_rewind.is_task_aborted(task_id),
            "timeout_reason": reason,
            "agent": agent,
            "model": display_model,
            "effort": clean_effort,
            "session": session_name,
            "session_id": prev_sid,
            "unified_title": unified_title,
            "session_resolution": resolved.get("resolution", ""),
            "error": err_desc,
            "elapsed_s": round(time.time() - started, 1),
        }
        if partial_summary:
            out_timeout["partial_summary"] = partial_summary
        if files_touched:
            out_timeout["files_touched"] = list(files_touched)
        return out_timeout
    finally:
        xy_rewind.unregister_active_proc(task_id)


def _auto_record_dispatch(
    url: str,
    pat: str,
    room: str,
    repo_dir: Path,
    agent: str,
    session_name: str,
    task_body: str,
    result: dict,
    msg: dict,
    task_id: str,
    posted: dict | None = None,
) -> None:
    """After a successful dispatch, dual-write the agent's own raw record and
    advance the batch barrier (if this dispatch belongs to a batch). The
    dedicated curator is triggered only when all expected agents finished."""
    try:
        cfg: dict = {}
        if CONFIG_PATH.exists():
            try:
                cfg = json.loads(CONFIG_PATH.read_text(encoding="utf-8"))
            except Exception:
                cfg = {}
        if not cfg.get("auto_knowledge", True):
            return
        import xingyu_agent_journal as xy_journal
        import xingyu_curator as xy_curator

        sp_entry = (cfg.get("project_spaces") or {}).get(room) or {}
        project_space_id = str(sp_entry.get("project_space_id") or sp_entry.get("space_id") or "")
        log_space_id = str(sp_entry.get("log_space_id") or "")
        raw_text = str(result.get("text") or "")
        lines = [ln.strip() for ln in raw_text.splitlines() if ln.strip()]
        summary = next(
            (ln.lstrip("#*- ").strip() for ln in lines if not ln.startswith("[ok=") and ln.strip()),
            (raw_text or "dispatch completed").strip(),
        )[:220]
        task_line = next((ln.strip() for ln in (task_body or "").splitlines() if ln.strip()), session_name)
        entry_title = f"{session_name} · {task_line[:50]}"
        rec = xy_journal.record_agent_work(
            repo_dir,
            room=room,
            agent=agent,
            entry_title=entry_title,
            summary=summary,
            section_key="adr" if xy_ctx.needs_decision(raw_text) else "milestone",
            module=session_name,
            tags=[agent, room],
            anchors=[session_name],
            ref=task_id,
            url=url,
            pat=pat,
            project_space_id=project_space_id,
            log_space_id=log_space_id,
            write_local=True,
            write_cloud=bool(url and pat and project_space_id and log_space_id),
            call_fn=mcp_call,
        )
        if not rec.get("ok"):
            c_err = str((rec.get("cloud") or {}).get("error") or "")
            l_err = str((rec.get("local") or {}).get("error") or "")
            reason = " | ".join(x for x in (f"local_err={l_err}" if l_err else "", f"cloud_err={c_err}" if c_err else "") if x)
            print(
                f"[xingyu-relay] JOURNAL WARN room={room} @{agent} local={rec.get('local_ok')} cloud={rec.get('cloud_ok')}"
                + (f" ({reason[:240]})" if reason else ""),
                flush=True,
            )

        meta = msg.get("metadata") if isinstance(msg.get("metadata"), dict) else {}
        batch_id = str(msg.get("batch_id") or meta.get("batch_id") or "").strip()
        if not batch_id:
            return
        expected = (
            msg.get("batch_agents")
            or meta.get("batch_agents")
            or msg.get("expected_agents")
            or meta.get("expected_agents")
            or []
        )
        if isinstance(expected, str):
            expected = [x for x in expected.split(",") if x.strip()]
        day_str = datetime.now().strftime("%Y-%m-%d")
        bfile = repo_dir / ".ai" / ".curator-batches" / xy_curator.slug_part(batch_id, "batch") / "batch.json"
        if not bfile.is_file() and expected:
            xy_curator.create_batch(repo_dir, batch_id, room=room, day=day_str, expected_agents=list(expected))
        xy_curator.mark_agent_completed(repo_dir, batch_id, agent, status="done", summary=summary)
        trig = xy_curator.maybe_trigger_batch_summary(
            repo_dir,
            batch_id,
            config=cfg,
            url=url,
            pat=pat,
            project_space_id=project_space_id,
            log_space_id=log_space_id,
            call_fn=mcp_call,
        )
        if trig.get("triggered"):
            print(f"[xingyu-relay] CURATOR room={room} batch={batch_id} summarized day={trig.get('day')}", flush=True)
    except Exception as exc:
        print(f"[xingyu-relay] JOURNAL/CURATOR WARN room={room} @{agent}: {exc}", flush=True)


CIRCUIT_BREAKER_FILE = Path.home() / ".xingyu" / "relay-circuit-breaker.json"
CIRCUIT_DEFAULT_COOLDOWN_SEC = 1800
_circuit_lock = threading.Lock()
FLYWHEEL_STATE_FILE = Path.home() / ".xingyu" / "flywheel-state.json"
FLYWHEEL_INTERVAL_SEC = 6 * 3600
_flywheel_lock = threading.Lock()


def maybe_run_auto_flywheel(
    url: str,
    pat: str,
    cfg: dict[str, Any],
    *,
    now: float | None = None,
    day: Any = None,
    state_file: Path | None = None,
    daily_fn: Any = None,
    weekly_fn: Any = None,
) -> list[dict[str, Any]]:
    """Automatically roll up raw -> daily (every 6h / day change) and daily -> weekly (new ISO week)."""
    if not cfg.get("auto_knowledge", True) or not url or not pat:
        return []
    project_spaces = cfg.get("project_spaces") or {}
    if not isinstance(project_spaces, dict) or not project_spaces:
        return []
    import datetime as _dt
    import xingyu_knowledge as xy_kb

    cur_ts = float(now if now is not None else time.time())
    cur_day = day if day is not None else _dt.date.today()
    cur_day_str = cur_day.isoformat()
    cur_week = xy_kb.iso_week_label(cur_day)
    sf = state_file or FLYWHEEL_STATE_FILE
    d_fn = daily_fn or xy_kb.consolidate_daily_from_raw
    w_fn = weekly_fn or xy_kb.sync_weekly_summary
    results: list[dict[str, Any]] = []

    with _flywheel_lock:
        try:
            state = json.loads(sf.read_text(encoding="utf-8")) if sf.is_file() else {}
        except Exception:
            state = {}
        if not isinstance(state, dict):
            state = {}
        rooms_state = state.setdefault("rooms", {})
        dirty = False
        for room, sp in project_spaces.items():
            if not isinstance(sp, dict):
                continue
            proj_id = str(sp.get("project_space_id") or sp.get("space_id") or "").strip()
            log_id = str(sp.get("log_space_id") or "").strip()
            if not proj_id or not log_id:
                continue
            rs = rooms_state.setdefault(room, {})
            last_ts = float(rs.get("last_daily_ts") or 0.0)
            last_day = str(rs.get("last_day") or "")
            if last_day != cur_day_str or (cur_ts - last_ts) >= FLYWHEEL_INTERVAL_SEC:
                try:
                    res = d_fn(url, pat, room=room, project_space_id=proj_id, log_space_id=log_id, day=cur_day)
                    rs["last_daily_ts"] = cur_ts
                    rs["last_day"] = cur_day_str
                    dirty = True
                    results.append({"room": room, "kind": "daily", "ok": bool(res.get("ok"))})
                except Exception as exc:
                    results.append({"room": room, "kind": "daily", "ok": False, "error": str(exc)})
            if str(rs.get("last_weekly_week") or "") != cur_week:
                try:
                    wres = w_fn(url, pat, room=room, log_space_id=log_id, week_label=cur_week)
                    rs["last_weekly_week"] = cur_week
                    dirty = True
                    results.append({"room": room, "kind": "weekly", "ok": bool(wres.get("ok"))})
                except Exception as exc:
                    results.append({"room": room, "kind": "weekly", "ok": False, "error": str(exc)})
        if dirty:
            try:
                sf.parent.mkdir(parents=True, exist_ok=True)
                sf.write_text(json.dumps(state, ensure_ascii=False, indent=2), encoding="utf-8")
            except Exception:
                pass
    return results


def classify_fatal_agent_error(text: str) -> str | None:
    """Classify non-retryable quota/auth/EOL CLI errors so Relay avoids dispatch storms."""
    low = (text or "").lower()
    if not low:
        return None
    if any(k in low for k in ("out of credits", "add credits", "insufficient_quota", "credit balance", "quota exceeded")):
        return "out_of_credits"
    if any(k in low for k in ("usage exceeds frequency limit", "rate limit exceeded", "too many requests")):
        return "rate_limit"
    if any(k in low for k in ("no longer supported", "deprecated client", "please migrate to the antigravity")):
        return "client_eol"
    if any(k in low for k in ("not logged in", "please run /login", "authentication required")):
        return "auth_required"
    return None


def _load_circuit_state() -> dict[str, dict[str, Any]]:
    try:
        if CIRCUIT_BREAKER_FILE.is_file():
            raw = json.loads(CIRCUIT_BREAKER_FILE.read_text(encoding="utf-8"))
            if isinstance(raw, dict):
                return raw
    except Exception:
        pass
    return {}


def _save_circuit_state(state: dict[str, dict[str, Any]]) -> None:
    try:
        CIRCUIT_BREAKER_FILE.parent.mkdir(parents=True, exist_ok=True)
        CIRCUIT_BREAKER_FILE.write_text(json.dumps(state, ensure_ascii=False, indent=2), encoding="utf-8")
    except Exception:
        pass


def is_agent_circuit_open(agent: str, *, now: float | None = None) -> tuple[bool, str]:
    a = (agent or "").strip().lower()
    if not a:
        return False, ""
    ts = time.time() if now is None else now
    with _circuit_lock:
        state = _load_circuit_state()
        entry = state.get(a)
        if not isinstance(entry, dict):
            return False, ""
        until = float(entry.get("until") or 0)
        if ts < until:
            remain = max(1, int(until - ts))
            return True, f"{entry.get('reason') or 'fatal_error'} (cooldown {remain}s)"
        state.pop(a, None)
        _save_circuit_state(state)
    return False, ""



def classify_fatal_agent_error(text: str) -> str | None:
    """Classify non-retryable quota/auth/EOL CLI errors so Relay avoids dispatch storms."""
    low = (text or "").lower()
    if not low:
        return None
    if any(k in low for k in ("out of credits", "add credits", "insufficient_quota", "credit balance", "quota exceeded")):
        return "out_of_credits"
    if any(k in low for k in ("usage exceeds frequency limit", "rate limit exceeded", "too many requests")):
        return "rate_limit"
    if any(k in low for k in ("no longer supported", "deprecated client", "please migrate to the antigravity")):
        return "client_eol"
    if any(k in low for k in ("not logged in", "please run /login", "authentication required")):
        return "auth_required"
    return None


def _load_circuit_state() -> dict[str, dict[str, Any]]:
    try:
        if CIRCUIT_BREAKER_FILE.is_file():
            raw = json.loads(CIRCUIT_BREAKER_FILE.read_text(encoding="utf-8"))
            if isinstance(raw, dict):
                return raw
    except Exception:
        pass
    return {}


def _save_circuit_state(state: dict[str, dict[str, Any]]) -> None:
    try:
        CIRCUIT_BREAKER_FILE.parent.mkdir(parents=True, exist_ok=True)
        CIRCUIT_BREAKER_FILE.write_text(json.dumps(state, ensure_ascii=False, indent=2), encoding="utf-8")
    except Exception:
        pass


def is_agent_circuit_open(agent: str, *, now: float | None = None) -> tuple[bool, str]:
    a = (agent or "").strip().lower()
    if not a:
        return False, ""
    ts = time.time() if now is None else now
    with _circuit_lock:
        state = _load_circuit_state()
        entry = state.get(a)
        if not isinstance(entry, dict):
            return False, ""
        until = float(entry.get("until") or 0)
        if ts < until:
            remain = max(1, int(until - ts))
            return True, f"{entry.get('reason') or 'fatal_error'} (cooldown {remain}s)"
        state.pop(a, None)
        _save_circuit_state(state)
    return False, ""


def trip_agent_circuit(agent: str, reason: str, *, cooldown_sec: int = CIRCUIT_DEFAULT_COOLDOWN_SEC, now: float | None = None) -> None:
    a = (agent or "").strip().lower()
    if not a:
        return
    ts = time.time() if now is None else now
    with _circuit_lock:
        state = _load_circuit_state()
        state[a] = {
            "reason": str(reason or "fatal_error"),
            "tripped_at": ts,
            "until": ts + max(60, int(cooldown_sec)),
        }
        _save_circuit_state(state)


def clear_agent_circuit(agent: str) -> None:
    a = (agent or "").strip().lower()
    if not a:
        return
    with _circuit_lock:
        state = _load_circuit_state()
        if a in state:
            state.pop(a, None)
            _save_circuit_state(state)


def resolve_dispatch_model(msg: dict, default_model: str) -> tuple[str, str]:
    """Use sender msg.model/effort ONLY for single-target dispatches; otherwise use recipient default."""
    kind = str(msg.get("kind") or "").strip().lower()
    to_agents = msg.get("to_agents")
    multi_target = isinstance(to_agents, list) and len([x for x in to_agents if str(x).strip()]) > 1
    single_explicit_dispatch = kind == "dispatch" and not multi_target
    if single_explicit_dispatch:
        raw_model = str(msg.get("model") or default_model or "").strip()
        raw_effort = str(msg.get("effort") or "").strip() if msg.get("model") else ""
    else:
        raw_model = str(default_model or "").strip()
        raw_effort = ""
    return parse_model_and_effort(raw_model, raw_effort)


def execute_dispatch(
    url: str,
    pat: str,
    room: str,
    repo_dir: Path,
    agent: str,
    default_model: str,
    msg: dict,
    use_worktree: bool,
    safe: bool,
    enforce_lease_hook: bool,
    timeout_sec: int,
    node_id: str = "",
) -> None:
    mid = msg["id"]
    if xy_rewind.is_task_aborted(mid):
        return
    breaker_open, breaker_reason = is_agent_circuit_open(agent)
    if breaker_open:
        print(f"[xingyu-relay] SKIP  room={room} @{agent} id={mid} reason=circuit_open:{breaker_reason}", flush=True)
        return
    sender = msg.get("from_agent", "unknown")
    session_name = (msg.get("session") or "default").strip() or "default"
    clean_model, clean_effort = resolve_dispatch_model(msg, default_model)
    model = format_model_with_effort(clean_model, clean_effort) if (clean_model or clean_effort) else ""
    explicit_native_id = (msg.get("native_session_id") or "").strip()
    session_title = (msg.get("session_title") or "").strip()
    auto_attach = bool(msg.get("auto_attach"))
    task_body = msg.get("body", "")
    is_external_x99 = agent.strip().lower() == "claude-us"
    skip_worktree = is_external_x99 or is_qa_only_agent(agent)
    work_dir, branch = (
        ensure_worktree(repo_dir, room, session_name, agent)
        if (use_worktree and not skip_worktree)
        else (repo_dir, "(external-x99)" if is_external_x99 else "(shared-cwd)")
    )
    print(
        f"[xingyu-relay] START room={room} session={session_name} {sender} -> @{agent} "
        f"model={model or 'default'} id={mid} attach={explicit_native_id or ('auto' if auto_attach else 'registry')} branch={branch}",
        flush=True,
    )

    meta = msg.get("metadata") if isinstance(msg.get("metadata"), dict) else {}
    conversation_id = str(msg.get("conversation_id") or meta.get("conversation_id") or "").strip()
    msg_kind = str(msg.get("kind") or "").strip().lower()
    # Read-only Q&A messages should run safely even for qa_only agents when global Relay safe=False.
    effective_safe = True if (is_qa_only_agent(agent) and msg_kind == "question") else safe
    result = invoke_native_agent(
        url, pat, agent, room, session_name, clean_model, task_body, work_dir, repo_dir,
        timeout_sec, effective_safe, enforce_lease_hook,
        explicit_native_id=explicit_native_id,
        session_title=session_title,
        auto_attach=auto_attach,
        effort=clean_effort,
        task_id=mid,
        stream_target_id=mid,
        node_id=node_id,
        conversation_id=conversation_id,
    )
    if result.get("aborted") or xy_rewind.is_task_aborted(mid):
        print(f"[xingyu-relay] ABORTED room={room} session={session_name} @{agent} id={mid}", flush=True)
        return

    log_dir = repo_dir / ".xingyu-relay-logs"
    log_dir.mkdir(parents=True, exist_ok=True)
    log_file = log_dir / f"{mid}_{sanitize_slug(session_name)}_{agent}.json"
    log_file.write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")

    diff_summary = ""
    if use_worktree and not is_external_x99 and (work_dir / ".git").exists():
        try:
            ds = subprocess.run(["git", "diff", "--stat"], cwd=str(work_dir), capture_output=True, text=True, timeout=5, **_NO_WINDOW_KWARGS)
            if ds.returncode == 0 and ds.stdout.strip():
                diff_summary = "\n[worktree diff]\n" + ds.stdout.strip()[-400:]
        except Exception:
            pass

    snapshot_sha = ""
    try:
        snapshot_sha = xy_rewind.capture_worktree_snapshot(work_dir, label=f"{room}/{session_name}/{agent}")
    except Exception:
        snapshot_sha = ""

    post_task_summary = ""
    if result.get("ok") and use_worktree and not is_external_x99 and branch and not branch.startswith("("):
        try:
            import xingyu_worktree as xy_wt
            full_cfg = xy_wt.load_xingyu_full_config(repo_dir)
            pt_cfg = full_cfg.get("post_task") or {}
            if any(pt_cfg.get(k) for k in ("auto_push", "auto_pr", "wait_ci", "auto_cleanup")):
                pt_res = xy_wt.run_post_task_hooks(
                    repo_dir,
                    work_dir,
                    branch=branch,
                    title=f"feat({room}): {session_name} by @{agent}",
                    cfg=full_cfg,
                )
                step_tags = [f"{s.get('step')}:{'ok' if s.get('ok') else 'fail'}" for s in (pt_res.get("steps") or [])]
                pr_part = f" pr={pt_res.get('pr_url')}" if pt_res.get("pr_url") else ""
                post_task_summary = f"\n[post_task ok={pt_res.get('ok')}{pr_part}] {' '.join(step_tags)}"
        except Exception as exc:
            post_task_summary = f"\n[post_task warn] {exc}"

    raw_text = (result.get("text") or result.get("error") or "").strip()
    if not raw_text:
        err_lines = [ln.strip() for ln in str(result.get("stderr_tail") or "").splitlines() if ln.strip()]
        tail_hint = " | ".join(err_lines[-3:])[:300] if err_lines else "no output"
        raw_text = f"(empty; exit_code={result.get('exit_code', '?')}: {tail_hint})"
    text = raw_text
    if result.get("ok"):
        clear_agent_circuit(agent)
    else:
        fatal_reason = classify_fatal_agent_error(text)
        if fatal_reason:
            trip_agent_circuit(agent, fatal_reason)
            print(f"[xingyu-relay] BREAKER TRIPPED @{agent} reason={fatal_reason} cooldown={CIRCUIT_DEFAULT_COOLDOWN_SEC}s", flush=True)
    if len(text) > 1300:
        text = text[:1260] + f"\n...[truncated; full log: {log_file.name}]"

    is_decision_gate = xy_ctx.needs_decision(text)
    reply_kind = "question" if is_decision_gate else "result"
    resolved_model = str(result.get("model") or model or "").strip()
    if resolved_model == "(default)":
        resolved_model = str(model or default_model or "(default)").strip() or "(default)"
    card = (
        f"[ok={result.get('ok')} | agent={agent} | model={resolved_model} | session={session_name} | "
        f"title={result.get('unified_title') or '-'} | mode={result.get('session_resolution') or '-'} | "
        f"branch={branch} | sid={result.get('session_id') or '-'} | {result.get('elapsed_s', '?')}s]\n{text}{diff_summary}{post_task_summary}"
    )
    post_payload: dict[str, object] = {
        "room": room,
        "session": session_name,
        "model": "" if resolved_model == "(default)" else resolved_model,
        "from_agent": agent,
        "to_agent": sender,
        "kind": reply_kind,
        "reply_to_id": mid,
        "body": card,
    }
    if clean_effort:
        post_payload["effort"] = clean_effort
    if snapshot_sha:
        post_payload["snapshot_sha"] = snapshot_sha
    turn_wm = int(result.get("turn_watermark") or 0)
    if turn_wm > 0:
        post_payload["turn_watermark"] = turn_wm
    if result.get("session_id"):
        post_payload["native_session_id"] = result["session_id"]
    post_payload["client_msg_id"] = f"relay-{mid}-{uuid.uuid4().hex[:12]}"

    posted = mcp_call(url, pat, "room_post", post_payload)
    _auto_record_dispatch(
        url, pat, room, repo_dir, agent, session_name, task_body, result, msg, mid, posted
    )
    if result.get("session_id") and posted.get("message_id"):
        xy_rewind.record_step_checkpoint_in_registry(
            room=room,
            session_name=session_name,
            agent=agent,
            native_session_id=str(result["session_id"]),
            message_id=str(posted["message_id"]),
            turn_watermark=turn_wm,
            snapshot_sha=snapshot_sha,
        )
    print(f"[xingyu-relay] DONE  room={room} session={session_name} @{agent} ok={result.get('ok')}", flush=True)


def load_projects(projects_file: str | None, map_args: list[str]) -> dict[str, Path]:
    projects: dict[str, Path] = {}
    if projects_file:
        raw = json.loads(Path(projects_file).read_text(encoding="utf-8"))
        for k, v in raw.items():
            projects[k.strip()] = Path(v).resolve()
    for item in map_args:
        if "=" not in item:
            raise ValueError(f"Invalid --map {item!r}; expected room=path")
        k, v = item.split("=", 1)
        projects[k.strip()] = Path(v).resolve()
    return projects


def load_default_models(model_args: list[str]) -> dict[str, str]:
    out: dict[str, str] = {}
    for item in model_args:
        if "=" in item:
            k, v = item.split("=", 1)
            out[k.strip().lower()] = v.strip()
    return out


def derive_engine_api_url(mcp_url: str, path: str) -> str:
    """Derive an authenticated engine REST URL from the MCP URL.

    Direct engine hosts (mcp.* / loopback) expose /api/v1/* directly, whereas the
    Cloudflare Worker site host (e.g. zhangwansen.click) proxies engine traffic under
    /api/engine/api/v1/*.
    """
    base = mcp_url.rstrip("/")
    if base.endswith("/mcp"):
        base = base[:-4]
    parsed = urlsplit(base)
    host = (parsed.hostname or "").lower()
    clean_path = path.lstrip("/")
    if host.startswith("mcp.") or host in ("127.0.0.1", "localhost"):
        return f"{base}/api/v1/{clean_path}"
    return f"{base}/api/engine/api/v1/{clean_path}"


def fetch_active_rooms(mcp_url: str, pat: str, limit: int = 50) -> list[dict]:
    """Fetch active War Room summaries for automatic room discovery."""
    endpoint = derive_engine_api_url(mcp_url, f"war-room/rooms?status=active&limit={limit}")
    req = urllib.request.Request(
        endpoint,
        headers={
            "Authorization": f"Bearer {pat}",
            "Accept": "application/json",
            "User-Agent": UA,
            "traceparent": new_traceparent(),
        },
        method="GET",
    )
    with urllib.request.urlopen(req, timeout=15) as resp:
        data = json.loads(resp.read().decode("utf-8", "replace"))
    rooms = data.get("rooms")
    return rooms if isinstance(rooms, list) else []


def _safe_room_slug(room: str) -> str:
    cleaned = re.sub(r"[^a-zA-Z0-9._-]+", "-", str(room or "").strip()).strip("-.")
    return (cleaned or "room")[:64]


def _is_safe_sibling_room_name(room: str) -> bool:
    if not room or room in (".", ".."):
        return False
    if "/" in room or "\\" in room or ":" in room or ".." in room:
        return False
    return True


def reconcile_discovered_rooms(
    static_projects: dict[str, Path],
    active_projects: dict[str, Path],
    cloud_rooms: dict[str, Path],
    api_rooms: list[dict],
    agents: list[str],
    sandbox_root: Path | None = None,
) -> tuple[list[tuple[str, str, Path]], list[str]]:
    """Reconcile active API rooms with local repo bindings and safe cloud-room sandboxes.

    Returns (added_events, removed_rooms) where added_events holds (room, mode, path).
    Never mutates or removes entries in static_projects.
    """
    agent_set = {a.strip().lower() for a in agents if a and a.strip()}
    parent_roots: list[Path] = []
    seen_roots: set[str] = set()
    for p in static_projects.values():
        parent = p.parent
        key = str(parent).lower()
        if key not in seen_roots and parent.exists() and parent.is_dir():
            seen_roots.add(key)
            parent_roots.append(parent)

    sb_root = sandbox_root or (Path.home() / ".xingyu" / "auto-rooms")
    active_names: set[str] = set()
    added: list[tuple[str, str, Path]] = []

    for item in api_rooms or []:
        if not isinstance(item, dict):
            continue
        room = str(item.get("room") or "").strip().lstrip("#").strip()
        if not room:
            continue
        status = str(item.get("status") or "active").strip().lower()
        if status != "active":
            continue
        active_names.add(room)
        if room in static_projects or room in active_projects or room in cloud_rooms:
            continue

        # 1) Try exact sibling folder under existing mapped project root parents.
        matched_dir: Path | None = None
        if _is_safe_sibling_room_name(room):
            for root in parent_roots:
                try:
                    cand = (root / room).resolve()
                    cand.relative_to(root.resolve())
                except Exception:
                    continue
                if cand.is_dir() and ((cand / ".git").exists() or cand.name.lower() == room.lower()):
                    if cand.is_dir() and (cand / ".git").exists():
                        matched_dir = cand
                        break
        if matched_dir is not None:
            active_projects[room] = matched_dir
            added.append((room, "local", matched_dir))
            continue

        # 2) Otherwise only join unmapped cloud rooms that actually involve our agents or have open blockers.
        participants = {
            str(p).strip().lstrip("@").lower()
            for p in (item.get("participants") or [])
            if str(p).strip()
        }
        open_blockers = int(item.get("open_blockers") or 0)
        if (participants & agent_set) or open_blockers > 0:
            sb_dir = sb_root / _safe_room_slug(room)
            cloud_rooms[room] = sb_dir
            added.append((room, "cloud", sb_dir))

    removed: list[str] = []
    for target_map in (active_projects, cloud_rooms):
        for r in list(target_map.keys()):
            if r not in static_projects and r not in active_names:
                del target_map[r]
                removed.append(r)

    return added, removed


def derive_sse_stream_url(mcp_url: str) -> str:
    """Derive authenticated SSE live event stream URL (/api/engine/api/v1/events/stream) from MCP URL."""
    return derive_engine_api_url(mcp_url, "events/stream")


def relay_poll(url: str, pat: str, node_id: str, rooms: list[str], agents: list[str], limit: int = 5) -> dict:
    """Single-call batch relay poll: claim all ready agents/rooms + pending rewinds in one REST request."""
    endpoint = derive_engine_api_url(url, "rooms/relay_poll")
    payload = {
        "node_id": node_id,
        "rooms": rooms,
        "agents": agents,
        "limit": limit,
    }
    req = urllib.request.Request(
        endpoint,
        data=json.dumps(payload).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {pat}",
            "Content-Type": "application/json",
            "User-Agent": UA,
            "traceparent": new_traceparent(),
        },
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=20) as resp:
        return json.loads(resp.read().decode("utf-8", "replace"))


def start_sse_wakeup_listener(
    mcp_url: str,
    pat: str,
    wake_event: threading.Event,
    stop_event: threading.Event,
    status_box: dict[str, bool],
) -> threading.Thread:
    """
    Background SSE event subscriber for instant War Room dispatch wake-up.
    Falls back gracefully to polling with exponential backoff if SSE drops or is unavailable.
    """
    sse_url = derive_sse_stream_url(mcp_url)

    def _run() -> None:
        backoff = 2.0
        last_event_id = ""
        while not stop_event.is_set():
            try:
                headers = {
                    "Authorization": f"Bearer {pat}",
                    "Accept": "text/event-stream",
                    "Cache-Control": "no-cache",
                    "User-Agent": UA,
                    "traceparent": new_traceparent(),
                }
                if last_event_id:
                    headers["Last-Event-ID"] = last_event_id
                req = urllib.request.Request(sse_url, headers=headers)
                with urllib.request.urlopen(req, timeout=65) as resp:
                    status_box["sse_connected"] = True
                    backoff = 2.0
                    pending_id: str | None = None
                    for raw_line in resp:
                        if stop_event.is_set():
                            break
                        line = raw_line.decode("utf-8", "replace").rstrip("\r\n")
                        if line == "":
                            if pending_id is not None:
                                last_event_id = pending_id
                                pending_id = None
                            continue
                        stripped = line.strip()
                        if stripped.startswith("id:"):
                            cand = stripped[3:].strip()
                            if "\x00" not in cand:
                                pending_id = cand
                        elif stripped.startswith("data:") or stripped.startswith("event:"):
                            wake_event.set()
            except Exception:
                status_box["sse_connected"] = False
                if stop_event.is_set():
                    break
                stop_event.wait(backoff)
                backoff = min(backoff * 2.0, 30.0)

    t = threading.Thread(target=_run, name="xingyu-sse-wakeup", daemon=True)
    t.start()
    return t


def main() -> int:
    p = argparse.ArgumentParser(description="XINGYU Active CLI Relay v2.4 (Multi-Session + Model Selection + Git Worktree)")
    p.add_argument("--url", default=os.environ.get("XINGYU_MCP_URL", DEFAULT_MCP_URL))
    p.add_argument("--pat", default=os.environ.get("XINGYU_PAT", ""))
    p.add_argument("--node-id", default=os.environ.get("XINGYU_NODE_ID", ""), help="Explicit human-readable computer name (e.g. '家里台式机' / '公司笔记本')")
    p.add_argument("--projects", help="Path to JSON file mapping room_name -> local directory")
    p.add_argument("--map", action="append", default=[], help="Inline mapping room=path (repeatable)")
    p.add_argument("--agents", default="auto", help="Comma-separated native CLI handles, or 'auto' (default) to dynamically detect installed & signed-in CLIs")
    p.add_argument("--no-probe", action="store_true", help="Skip dynamic CLI install/auth probing when explicit --agents are passed")
    p.add_argument("--default-model", action="append", default=[], help="Optional default model per agent, e.g. --default-model claude=sonnet")
    p.add_argument("--worktree", action="store_true", help="Isolate each (room, session, agent) in its own git worktree & branch")
    p.add_argument("--enforce-lease-hook", action="store_true", help="Install hard PreToolUse lease guard hook (.claude/settings.local.json) to prevent file collisions")
    p.add_argument("--safe", action="store_true", help="Use read-only/sandbox/plan CLI flags")
    p.add_argument("--workers", type=int, default=3, help="Max concurrent native CLI workers")
    p.add_argument("--interval", type=float, default=3.0, help="Polling interval in seconds")
    p.add_argument("--timeout", type=int, default=0, help="Optional CLI idle timeout in seconds (0 = event-driven, wait until task completes)")
    p.add_argument("--once", action="store_true", help="Poll once, wait for claimed tasks, then exit")
    p.add_argument("--no-auto-discover", action="store_true", help="Disable automatic discovery/joining of new active War Rooms")
    p.add_argument("--discover-interval", type=float, default=15.0, help="Seconds between automatic active room scans (default 15)")
    args = p.parse_args()

    if not args.pat:
        print("Error: --pat or XINGYU_PAT is required", file=sys.stderr)
        return 2
    static_projects = load_projects(args.projects, args.map)
    if not static_projects and args.no_auto_discover:
        print("Error: provide at least one --map room=path or --projects file (or leave auto-discover enabled)", file=sys.stderr)
        return 2
    active_projects: dict[str, Path] = dict(static_projects)
    cloud_rooms: dict[str, Path] = {}
    auto_discover = not args.no_auto_discover

    raw_agents = args.agents.strip().lower()
    requested_agents = None if raw_agents in ("", "auto") else [a.strip().lower() for a in raw_agents.split(",") if a.strip()]
    agents, probe_report = probe_available_agents(requested_agents, skip_probe=args.no_probe)
    skipped = {k: v for k, v in probe_report.items() if k not in agents}
    if not agents:
        print(f"Error: no usable local CLI detected ({probe_report}). Sign in to at least one CLI or pass --agents <name> --no-probe.", file=sys.stderr)
        return 2
    default_models = load_default_models(args.default_model)
    rooms = sorted(set(active_projects.keys()) | set(cloud_rooms.keys()))
    node_id = resolve_node_id(args.node_id)
    print(
        f"[xingyu-relay v2.6] node={node_id} url={args.url} rooms={rooms} auto_discover={auto_discover} "
        f"active_agents={agents} skipped={skipped or 'none'} default_models={default_models} worktree={args.worktree} safe={args.safe}",
        flush=True,
    )

    probe_cache: dict[str, tuple[bool, str]] = {
        a: (True, probe_report.get(a, "ready"))
        for a in agents
    }
    last_probe = time.time()
    last_hb = 0.0
    last_discover = 0.0
    use_legacy = False
    batch_mode_logged = False
    wake_event = threading.Event()
    stop_event = threading.Event()
    sse_status = {"sse_connected": False}
    if not args.once:
        start_sse_wakeup_listener(args.url, args.pat, wake_event, stop_event, sse_status)
    try:
        with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers) as pool:
            futures: list[concurrent.futures.Future] = []
            last_flywheel_check = 0.0
            while True:
                sse_woke = wake_event.is_set()
                wake_event.clear()
                now = time.time()
                if not args.once and (last_flywheel_check == 0.0 or now - last_flywheel_check >= 1800.0):
                    last_flywheel_check = now
                    try:
                        saved_cfg = json.loads(CONFIG_PATH.read_text(encoding="utf-8")) if CONFIG_PATH.is_file() else {}
                        if isinstance(saved_cfg, dict) and saved_cfg.get("auto_knowledge", True):
                            futures.append(pool.submit(maybe_run_auto_flywheel, args.url, args.pat, saved_cfg))
                    except Exception:
                        pass
                if auto_discover and (last_discover == 0.0 or sse_woke or now - last_discover >= max(5.0, args.discover_interval)):
                    try:
                        api_rooms = fetch_active_rooms(args.url, args.pat, limit=50)
                        added_rooms, removed_rooms = reconcile_discovered_rooms(
                            static_projects, active_projects, cloud_rooms, api_rooms, agents
                        )
                        for r_name, r_mode, r_path in added_rooms:
                            print(f"[xingyu-relay] AUTO_DISCOVERED room={r_name} mode={r_mode} path={r_path}", flush=True)
                        for r_name in removed_rooms:
                            print(f"[xingyu-relay] AUTO_REMOVED room={r_name} reason=inactive", flush=True)
                        rooms = sorted(set(active_projects.keys()) | set(cloud_rooms.keys()))
                        if added_rooms or removed_rooms:
                            last_hb = 0.0
                        last_discover = now
                    except Exception as exc:
                        print(f"[xingyu-relay] auto-discover warn: {exc}", file=sys.stderr, flush=True)
                        last_discover = now
                if now - last_probe >= 60.0:
                    try:
                        refresh_probe_cache(agents, probe_cache, skip_probe=args.no_probe)
                    except Exception as exc:
                        print(f"[xingyu-relay] probe refresh warn: {exc}", file=sys.stderr, flush=True)
                    last_probe = now
                if now - last_hb >= 25.0:
                    try:
                        rmeta = collect_rooms_meta(active_projects, agents=agents)
                        agent_states = collect_agent_states(agents, probe_cache)
                        send_heartbeat(
                            args.url,
                            args.pat,
                            node_id,
                            rooms,
                            rmeta,
                            agents,
                            args.worktree,
                            args.safe,
                            "online",
                            agent_states=agent_states,
                        )
                        last_hb = now
                    except Exception as exc:
                        print(f"[xingyu-relay] heartbeat warn: {exc}", file=sys.stderr, flush=True)
                    try:
                        synced = xy_rewind.detect_and_sync_local_cli_rewinds(
                            args.url, args.pat, mcp_call_fn=mcp_call, rooms_filter=set(active_projects.keys())
                        )
                        for s_item in synced:
                            print(f"[xingyu-relay] LOCAL_REWIND_SYNCED {s_item}", flush=True)
                    except Exception as exc:
                        print(f"[xingyu-relay] local rewind scan warn: {exc}", file=sys.stderr, flush=True)

                ready_agents = [a for a in agents if probe_cache.get(a, (True, "ready"))[0]]
                batch = None
                poll_failed = False
                if not rooms:
                    poll_failed = False
                elif not use_legacy:
                    try:
                        batch = relay_poll(args.url, args.pat, node_id, rooms, ready_agents, limit=5)
                        if not isinstance(batch, dict) or not isinstance(batch.get("rooms"), dict):
                            raise RuntimeError("invalid relay_poll response")
                        if not batch_mode_logged:
                            print(f"[xingyu-relay] poll mode=batch rooms={len(rooms)} agents={len(ready_agents)}", flush=True)
                            batch_mode_logged = True
                    except urllib.error.HTTPError as exc:
                        if exc.code in (404, 405, 501):
                            use_legacy = True
                            print("[xingyu-relay] batch poll unavailable; falling back to legacy room_read polling", file=sys.stderr, flush=True)
                        else:
                            poll_failed = True
                            print(f"[xingyu-relay] batch poll error: {exc}", file=sys.stderr, flush=True)
                    except Exception as exc:
                        poll_failed = True
                        print(f"[xingyu-relay] batch poll error: {exc}", file=sys.stderr, flush=True)

                if batch is not None:
                    room_targets: list[tuple[str, Path, bool]] = [(r, d, False) for r, d in active_projects.items()]
                    room_targets.extend((r, d, True) for r, d in cloud_rooms.items())
                    for room, repo_dir, is_cloud in room_targets:
                        rr = batch.get("rooms", {}).get(room) or {}
                        # 先消费待执行的代码/CLI 会话回退指令，再领取新 dispatch，避免先跑了旧派单
                        if not is_cloud:
                            try:
                                for rw_item in rr.get("pending_rewinds") or []:
                                    applied = xy_rewind.apply_pending_rewind_locally(
                                        url=args.url,
                                        pat=args.pat,
                                        room=room,
                                        repo_dir=repo_dir,
                                        rewind_item=rw_item,
                                        use_worktree=args.worktree,
                                        mcp_call_fn=mcp_call,
                                        resolve_work_dir_fn=lambda rd, rm, ss, ag: ensure_worktree(rd, rm, ss, ag)[0],
                                    )
                                    print(f"[xingyu-relay] REWIND_APPLIED room={room} batch={applied.get('batch_id')} killed={applied.get('killed_tasks')}", flush=True)
                            except Exception as exc:
                                print(f"[xingyu-relay] rewind check warn ({room}): {exc}", file=sys.stderr, flush=True)

                        for claim in rr.get("claims") or []:
                            agent = str(claim.get("agent") or "").lower()
                            if not agent:
                                continue
                            for msg in claim.get("messages") or []:
                                if msg.get("claimed_by_node") != node_id:
                                    continue
                                if is_cloud:
                                    repo_dir.mkdir(parents=True, exist_ok=True)
                                futures.append(pool.submit(
                                    execute_dispatch,
                                    args.url, args.pat, room, repo_dir,
                                    agent, default_models.get(agent, ""),
                                    msg, False if is_cloud else args.worktree, True if is_cloud else args.safe,
                                    False if is_cloud else (args.enforce_lease_hook or (not args.worktree)),
                                    args.timeout,
                                    node_id,
                                ))

                elif use_legacy:
                    legacy_targets: list[tuple[str, Path, bool]] = [(r, d, False) for r, d in active_projects.items()]
                    legacy_targets.extend((r, d, True) for r, d in cloud_rooms.items())
                    for room, repo_dir, is_cloud in legacy_targets:
                        # Legacy path for older engines: per-room room_read + per-agent claim.
                        if not is_cloud:
                            try:
                                rw_res = mcp_call(args.url, args.pat, "room_read", {"room": room, "limit": 5})
                                for rw_item in rw_res.get("pending_rewinds") or []:
                                    applied = xy_rewind.apply_pending_rewind_locally(
                                        url=args.url,
                                        pat=args.pat,
                                        room=room,
                                        repo_dir=repo_dir,
                                        rewind_item=rw_item,
                                        use_worktree=args.worktree,
                                        mcp_call_fn=mcp_call,
                                        resolve_work_dir_fn=lambda rd, rm, ss, ag: ensure_worktree(rd, rm, ss, ag)[0],
                                    )
                                    print(f"[xingyu-relay] REWIND_APPLIED room={room} batch={applied.get('batch_id')} killed={applied.get('killed_tasks')}", flush=True)
                            except Exception as exc:
                                print(f"[xingyu-relay] rewind check warn ({room}): {exc}", file=sys.stderr, flush=True)

                        for agent in ready_agents:
                            try:
                                res = mcp_call(args.url, args.pat, "room_read", {
                                    "room": room,
                                    "for_agent": agent,
                                    "only_open": True,
                                    "claim_for": agent,
                                    "node_id": node_id,
                                    "limit": 5,
                                })
                                for msg in res.get("messages", []):
                                    if msg.get("to_agent", "").lower() != agent or msg.get("claimed_by_node") != node_id:
                                        continue
                                    if is_cloud:
                                        repo_dir.mkdir(parents=True, exist_ok=True)
                                    futures.append(pool.submit(
                                        execute_dispatch,
                                        args.url, args.pat, room, repo_dir,
                                        agent, default_models.get(agent, ""),
                                        msg, False if is_cloud else args.worktree, True if is_cloud else args.safe,
                                        False if is_cloud else (args.enforce_lease_hook or (not args.worktree)),
                                        args.timeout,
                                        node_id,
                                    ))
                            except Exception as exc:
                                print(f"[xingyu-relay] poll error ({room}/@{agent}): {exc}", file=sys.stderr, flush=True)
                if args.once:
                    for f in futures:
                        f.result()
                    break
                # SSE 连通时放宽兜底轮询间隔并依赖事件瞬间唤醒；断线时自动回退到 args.interval
                wait_sec = max(args.interval, 30.0) if sse_status.get("sse_connected") else args.interval
                if poll_failed:
                    wait_sec = min(wait_sec, args.interval)
                wake_event.wait(timeout=wait_sec)
    finally:
        stop_event.set()
        if not args.once:
            try:
                send_heartbeat(args.url, args.pat, node_id, rooms, {}, agents, args.worktree, args.safe, "offline", agent_states={})
            except Exception:
                pass
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
