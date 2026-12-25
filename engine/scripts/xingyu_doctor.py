#!/usr/bin/env python3
"""
XINGYU Local Environment & Multi-CLI Doctor (xingyu_doctor.py)

One-command diagnostic and safe auto-fixer (`xingyu.py doctor [--fix]`):
  1. Environment checks: Windows `SSLKEYLOGFILE` OpenSSL Applink hazard, `git` availability,
     and `~/.xingyu/config.json` completeness.
  2. Cloud connectivity: live `identity_whoami` verification via PAT (never prints raw PAT).
  3. Per-CLI MCP & headless-approval readiness:
     - Codex (`~/.codex/config.toml`): `[mcp_servers.xingyu]` + `default_tools_approval_mode = "approve"`
     - Grok (`~/.grok/config.toml`): `xingyu` HTTP MCP server
     - Antigravity (`~/.gemini/antigravity/mcp_config.json`) & Gemini (`~/.gemini/settings.json`)
     - Claude Code (`~/.claude.json` / `~/.claude/settings.json`)
  4. Safe `--fix`: always creates a `.bak-xingyu-doctor` backup before mutating any config file
     and only appends/patches missing XINGYU entries without clobbering existing user settings.
"""

from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path
from typing import Any

SCRIPTS_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS_DIR))

import xingyu_knowledge as xy_kb  # noqa: E402
import xingyu_relay as xy_relay  # noqa: E402


def _read_text_safe(path: Path) -> str:
    try:
        return path.read_text(encoding="utf-8", errors="ignore")
    except Exception:
        return ""


def _backup_file(path: Path) -> Path | None:
    if not path.is_file():
        return None
    bak = path.with_name(path.name + ".bak-xingyu-doctor")
    if not bak.exists():
        bak.write_bytes(path.read_bytes())
    return bak


def check_codex_mcp(home: Path) -> dict[str, Any]:
    cfg = home / ".codex" / "config.toml"
    if not cfg.is_file():
        return {"cli": "codex", "config": str(cfg), "exists": False, "has_xingyu": False, "auto_approve": False}
    text = _read_text_safe(cfg)
    has_xy = bool(re.search(r"^\s*\[mcp_servers\.xingyu\]", text, re.MULTILINE | re.IGNORECASE))
    auto_ok = False
    if has_xy:
        # Extract section block for [mcp_servers.xingyu]
        m = re.search(r"^\s*\[mcp_servers\.xingyu\]\s*\r?\n(.*?)(?=^\s*\[|\Z)", text, re.MULTILINE | re.DOTALL | re.IGNORECASE)
        sec = m.group(1) if m else ""
        auto_ok = bool(re.search(r'default_tools_approval_mode\s*=\s*"approve"', sec))
    return {"cli": "codex", "config": str(cfg), "exists": True, "has_xingyu": has_xy, "auto_approve": auto_ok}


def fix_codex_mcp(home: Path, url: str, pat: str) -> dict[str, Any]:
    """Idempotently add or upgrade [mcp_servers.xingyu] in ~/.codex/config.toml with backup."""
    if not url or not pat:
        return {"ok": False, "error": "missing XINGYU url or pat"}
    cfg = home / ".codex" / "config.toml"
    cfg.parent.mkdir(parents=True, exist_ok=True)
    _backup_file(cfg)
    text = _read_text_safe(cfg)
    auth_val = pat if pat.lower().startswith("bearer ") else f"Bearer {pat}"

    if not re.search(r"^\s*\[mcp_servers\.xingyu\]", text, re.MULTILINE | re.IGNORECASE):
        block = (
            "\n[mcp_servers.xingyu]\n"
            f'url = "{url}"\n'
            'default_tools_approval_mode = "approve"\n'
            "startup_timeout_sec = 30\n"
            f'http_headers = {{ Authorization = "{auth_val}" }}\n'
        )
        cfg.write_text(text.rstrip() + "\n" + block, encoding="utf-8")
        return {"ok": True, "action": "added_codex_xingyu_mcp", "config": str(cfg)}

    m = re.search(r"(^\s*\[mcp_servers\.xingyu\]\s*\r?\n)(.*?)(?=^\s*\[|\Z)", text, re.MULTILINE | re.DOTALL | re.IGNORECASE)
    if m and 'default_tools_approval_mode' not in m.group(2):
        injected = 'default_tools_approval_mode = "approve"\nstartup_timeout_sec = 30\n'
        new_text = text[: m.start(2)] + injected + text[m.start(2) :]
        cfg.write_text(new_text, encoding="utf-8")
        return {"ok": True, "action": "added_codex_auto_approve", "config": str(cfg)}

    return {"ok": True, "action": "already_configured", "config": str(cfg)}


def check_grok_mcp(home: Path) -> dict[str, Any]:
    cfg = home / ".grok" / "config.toml"
    if not cfg.is_file():
        return {"cli": "grok", "config": str(cfg), "exists": False, "has_xingyu": False}
    text = _read_text_safe(cfg)
    has_xy = bool(re.search(r"xingyu", text, re.IGNORECASE))
    return {"cli": "grok", "config": str(cfg), "exists": True, "has_xingyu": has_xy}


def fix_grok_mcp(url: str, pat: str) -> dict[str, Any]:
    if not url or not pat:
        return {"ok": False, "error": "missing XINGYU url or pat"}
    grok_bin = shutil.which("grok")
    if not grok_bin:
        return {"ok": False, "error": "grok CLI not on PATH"}
    auth_val = pat if pat.lower().startswith("bearer ") else f"Bearer {pat}"
    proc = subprocess.run(
        [grok_bin, "mcp", "add", "--transport", "http", "--scope", "user", "xingyu", url, "--header", f"Authorization: {auth_val}"],
        stdin=subprocess.DEVNULL,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=20,
        **(getattr(xy_relay, "_NO_WINDOW_KWARGS", {})),
    )
    return {"ok": proc.returncode == 0, "action": "grok_mcp_add", "exit_code": proc.returncode}


def check_generic_mcp(cli: str, path: Path) -> dict[str, Any]:
    if not path.is_file():
        return {"cli": cli, "config": str(path), "exists": False, "has_xingyu": False}
    text = _read_text_safe(path)
    return {"cli": cli, "config": str(path), "exists": True, "has_xingyu": bool(re.search(r"xingyu", text, re.IGNORECASE))}


def run_doctor(
    *,
    cfg: dict[str, Any],
    home: Path | None = None,
    apply_fix: bool = False,
    call_fn=xy_kb.mcp_call,
    env: dict[str, str] | None = None,
) -> dict[str, Any]:
    """Run full environment, cloud, and multi-CLI diagnostics (optionally applying safe fixes)."""
    h = home or Path.home()
    env_map = env if env is not None else dict(os.environ)
    url = str(cfg.get("url") or "").strip()
    pat = str(cfg.get("pat") or "").strip()

    issues: list[dict[str, str]] = []
    fixes_applied: list[dict[str, Any]] = []

    # 1. Environment checks
    ssl_keylog = env_map.get("SSLKEYLOGFILE", "").strip()
    if os.name == "nt" and ssl_keylog:
        issues.append({
            "severity": "warn",
            "code": "WIN_SSLKEYLOGFILE",
            "message": f"检测到 Windows 环境变量 SSLKEYLOGFILE={ssl_keylog}，会触发 standalone Python 的 OPENSSL_Applink 崩溃；启动 xingyu.py 前建议在当前会话移除该变量。",
        })

    git_bin = shutil.which("git")
    if not git_bin:
        issues.append({"severity": "error", "code": "GIT_MISSING", "message": "未检测到 git 可执行文件"})

    if not pat:
        issues.append({"severity": "error", "code": "PAT_MISSING", "message": "未配置 XINGYU PAT，请运行 `xingyu.py init`"})

    # 2. Cloud connectivity check (identity_whoami)
    cloud: dict[str, Any] = {"ok": False, "skipped": not bool(pat)}
    if url and pat:
        try:
            who = call_fn(url, pat, "identity_whoami", {})
            cloud = {
                "ok": True,
                "actor_type": who.get("actor_type"),
                "tool_profiles": who.get("tool_profiles") or [],
                "auth_method": who.get("auth_method"),
            }
        except Exception as exc:
            cloud = {"ok": False, "error": str(exc)}
            issues.append({"severity": "error", "code": "CLOUD_UNREACHABLE", "message": f"云端 MCP 连通失败: {exc}"})

    # 3. CLI probe + MCP readiness checks
    active_clis, probe_report = xy_relay.probe_available_agents(None)
    codex_st = check_codex_mcp(h)
    grok_st = check_grok_mcp(h)
    agy_st = check_generic_mcp("agy", h / ".gemini" / "antigravity" / "mcp_config.json")
    gemini_st = check_generic_mcp("gemini", h / ".gemini" / "settings.json")
    claude_st = check_generic_mcp("claude", h / ".claude.json")
    codebuddy_st = check_generic_mcp("codebuddy", h / ".workbuddy-ai" / "mcp.json")
    if not codebuddy_st["has_xingyu"]:
        alt_cb = check_generic_mcp("codebuddy", h / ".codebuddy" / "mcp.json")
        if alt_cb["has_xingyu"] or alt_cb["exists"]:
            codebuddy_st = alt_cb
    opencode_st = check_generic_mcp("opencode", h / ".config" / "opencode" / "opencode.json")
    acp_bin = shutil.which("codebuddy-acp-server") or ""

    # Active Relay circuit breakers
    open_breakers: dict[str, str] = {}
    for ag in active_clis:
        try:
            is_open, reason = xy_relay.is_agent_circuit_open(ag)
            if is_open:
                open_breakers[ag] = reason
                issues.append({
                    "severity": "warn",
                    "code": "CIRCUIT_BREAKER_OPEN",
                    "message": f"Agent @{ag} 处于熔断冷却中: {reason}",
                })
        except Exception:
            pass

    if "codebuddy" in active_clis and not codebuddy_st["has_xingyu"]:
        issues.append({
            "severity": "info",
            "code": "CODEBUDDY_MCP_MISSING",
            "message": "未在 ~/.workbuddy-ai/mcp.json 或 ~/.codebuddy/mcp.json 检测到 XINGYU MCP（Relay 派单仍可用，独立 CLI 工具需补配置）。",
        })

    if "gemini" in probe_report and "client_eol" in str(probe_report.get("gemini") or ""):
        issues.append({
            "severity": "info",
            "code": "GEMINI_CLIENT_EOL",
            "message": "Gemini CLI 个人版 OAuth 已弃用；如需启用请设置 GEMINI_API_KEY 或改用 agy。",
        })

    if "codex" in active_clis and (not codex_st["has_xingyu"] or not codex_st["auto_approve"]):
        if apply_fix and url and pat:
            fx = fix_codex_mcp(h, url, pat)
            fixes_applied.append(fx)
            codex_st = check_codex_mcp(h)
        else:
            issues.append({
                "severity": "warn",
                "code": "CODEX_MCP_INCOMPLETE",
                "message": "Codex 未配置 [mcp_servers.xingyu] 或缺少 default_tools_approval_mode=\"approve\"（非交互 exec 将被审批拦截），可运行 `xingyu.py doctor --fix` 自动修复。",
            })

    if "grok" in active_clis and not grok_st["has_xingyu"]:
        if apply_fix and url and pat:
            fx = fix_grok_mcp(url, pat)
            fixes_applied.append(fx)
            grok_st = check_grok_mcp(h)
        else:
            issues.append({
                "severity": "warn",
                "code": "GROK_MCP_MISSING",
                "message": "Grok 未接入 XINGYU MCP，可运行 `xingyu.py doctor --fix` 自动配置。",
            })

    # 4. Two-tier project knowledge bindings check
    projects = cfg.get("projects") or {}
    project_spaces = cfg.get("project_spaces") or {}
    unbound_projects = [rm for rm in projects if not (project_spaces.get(rm) or {}).get("log_space_id")]
    if unbound_projects:
        issues.append({
            "severity": "info",
            "code": "UNBOUND_PROJECT_SPACES",
            "message": f"以下项目尚未绑定两层知识空间: {unbound_projects}，可运行 `xingyu.py init` 补齐。",
        })

    # 5. Optional VPS SSH port-22 check (only when user explicitly configures vps_host)
    ssh_check: dict[str, Any] = {"skipped": True}
    vps_host = str(cfg.get("vps_host") or "").strip()
    if vps_host:
        import socket
        vps_port = int(cfg.get("vps_ssh_port") or 22)
        try:
            with socket.create_connection((vps_host, vps_port), timeout=4) as sock:
                sock.settimeout(4)
                banner = sock.recv(64).decode("utf-8", "ignore").strip()
            ssh_ok = banner.startswith("SSH-")
            ssh_check = {"ok": ssh_ok, "host": vps_host, "port": vps_port, "banner": banner[:64]}
            if not ssh_ok:
                issues.append({
                    "severity": "warn",
                    "code": "SSH_BANNER_TIMEOUT",
                    "message": f"TCP {vps_host}:{vps_port} 可达但未返回 SSH banner（常见于 TUN/代理接管 22 端口），建议给该 IP 加直连规则。",
                })
        except Exception as exc:
            ssh_check = {"ok": False, "host": vps_host, "port": vps_port, "error": str(exc)}
            issues.append({
                "severity": "warn",
                "code": "SSH_BANNER_TIMEOUT",
                "message": f"无法完成 {vps_host}:{vps_port} SSH 握手: {exc}（若使用 TUN/代理，请给该 IP 加 DIRECT 规则）。",
            })

    ok = not any(i["severity"] == "error" for i in issues)
    return {
        "ok": ok,
        "node_id": cfg.get("node_id") or "(unset)",
        "cloud": cloud,
        "local_clis": {"active": active_clis, "probe": probe_report, "acp_server": acp_bin or None},
        "open_breakers": open_breakers,
        "ssh": ssh_check,
        "mcp_configs": {
            "codex": codex_st,
            "grok": grok_st,
            "agy": agy_st,
            "gemini": gemini_st,
            "claude": claude_st,
            "codebuddy": codebuddy_st,
            "opencode": opencode_st,
        },
        "fixes_applied": fixes_applied,
        "issues": issues,
    }
