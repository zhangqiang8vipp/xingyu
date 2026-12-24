#!/usr/bin/env python3
"""
Stdio ACP (Agent Client Protocol) JSON-RPC 2.0 client adapter for XINGYU.

Complements the engine's server-side ACP HTTP endpoint (POST /api/v1/acp) by
driving local stdio ACP-compatible agents and bridging inbound
`session/request_permission` requests to XINGYU Web & Desktop Approval Cards
(`xingyu_approval.request_approval_gate`, zero Feishu dependency).
"""

from __future__ import annotations

import argparse
from dataclasses import dataclass
import json
import subprocess
import sys
from typing import Any, Callable

ACP_PROTOCOL_VERSION = 1


@dataclass
class ApprovalGateConfig:
    mcp_url: str
    pat: str
    conversation_id: str
    task_id: str
    timeout_sec: int = 300
    poll_interval: float = 2.0


def _match_permission_option(options: list[dict[str, Any]], resolution: str) -> str | None:
    """Map a human approval decision string to an ACP permission optionId."""
    res_norm = str(resolution or "").strip().lower()
    if not res_norm:
        return None
    for opt in options:
        opt_id = str(opt.get("optionId") or "").strip()
        name = str(opt.get("name") or "").strip().lower()
        if opt_id and (res_norm == opt_id.lower() or res_norm == name):
            return opt_id
    # Semantic fallback based on ACP option kind when UI label is localized.
    reject_exact = {"no", "n", "deny", "reject", "cancel"}
    allow_exact = {"yes", "y", "ok", "allow", "approve"}
    reject_substr = ("拒绝", "reject", "deny", "cancel", "取消")
    allow_substr = ("允许", "approve", "allow", "同意")
    if res_norm in reject_exact or any(h in res_norm for h in reject_substr):
        for kind in ("reject_once", "reject_always"):
            for opt in options:
                if str(opt.get("kind") or "") == kind and opt.get("optionId"):
                    return str(opt["optionId"])
        return None
    if res_norm in allow_exact or any(h in res_norm for h in allow_substr):
        for kind in ("allow_once", "allow_always"):
            for opt in options:
                if str(opt.get("kind") or "") == kind and opt.get("optionId"):
                    return str(opt["optionId"])
    return None


def resolve_permission_via_gate(
    params: dict[str, Any],
    approval_cfg: ApprovalGateConfig | None = None,
    approval_fn: Callable[..., dict[str, Any]] | None = None,
) -> dict[str, Any]:
    """Bridge an ACP `session/request_permission` request to XINGYU Web/Desktop approval cards."""
    raw_opts = params.get("options") if isinstance(params.get("options"), list) else []
    options = [o for o in raw_opts if isinstance(o, dict) and o.get("optionId")]
    if approval_cfg is None or not options:
        return {"outcome": {"outcome": "cancelled"}}

    tool_call = params.get("toolCall") if isinstance(params.get("toolCall"), dict) else {}
    title = str(tool_call.get("title") or tool_call.get("kind") or "Tool execution").strip()
    question = f"[ACP 权限请求] {title}"
    labels = [str(o.get("name") or o.get("optionId")).strip() for o in options]

    gate_fn = approval_fn
    if gate_fn is None:
        from xingyu_approval import request_approval_gate

        gate_fn = request_approval_gate

    res = gate_fn(
        approval_cfg.mcp_url,
        approval_cfg.pat,
        approval_cfg.conversation_id,
        approval_cfg.task_id,
        question,
        options=labels,
        timeout_sec=approval_cfg.timeout_sec,
        poll_interval=approval_cfg.poll_interval,
    )
    if not isinstance(res, dict) or not res.get("ok"):
        return {"outcome": {"outcome": "cancelled"}}

    selected = _match_permission_option(options, str(res.get("resolution") or ""))
    if not selected:
        return {"outcome": {"outcome": "cancelled"}}
    return {"outcome": {"outcome": "selected", "optionId": selected}}


class ACPClient:
    """Minimal pure-stdlib JSON-RPC 2.0 client over stdio for ACP agents."""

    def __init__(
        self,
        cmd: list[str],
        *,
        cwd: str | None = None,
        env: dict[str, str] | None = None,
        approval_cfg: ApprovalGateConfig | None = None,
        permission_handler: Callable[[dict[str, Any]], dict[str, Any]] | None = None,
        approval_fn: Callable[..., dict[str, Any]] | None = None,
    ) -> None:
        self.cmd = list(cmd)
        self.cwd = cwd
        self.env = env
        self.approval_cfg = approval_cfg
        self.permission_handler = permission_handler
        self.approval_fn = approval_fn
        self._proc: subprocess.Popen[str] | None = None
        self._next_id = 1
        self.updates: list[dict[str, Any]] = []

    def __enter__(self) -> "ACPClient":
        self.start()
        return self

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        self.close()

    def start(self) -> None:
        if self._proc is not None:
            return
        self._proc = subprocess.Popen(
            self.cmd,
            cwd=self.cwd,
            env=self.env,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            encoding="utf-8",
            errors="replace",
            bufsize=1,
        )

    def close(self) -> None:
        if self._proc is None:
            return
        proc = self._proc
        self._proc = None
        for stream in (proc.stdin,):
            if stream:
                try:
                    stream.close()
                except OSError:
                    pass
        try:
            proc.terminate()
            proc.wait(timeout=3)
        except Exception:
            try:
                proc.kill()
                proc.wait(timeout=3)
            except Exception:
                pass
        for stream in (proc.stdout, proc.stderr):
            if stream:
                try:
                    stream.close()
                except OSError:
                    pass

    def _send(self, msg: dict[str, Any]) -> None:
        if self._proc is None or self._proc.stdin is None:
            raise RuntimeError("ACP process is not started")
        self._proc.stdin.write(json.dumps(msg, ensure_ascii=False) + "\n")
        self._proc.stdin.flush()

    def _handle_inbound_request(self, msg: dict[str, Any]) -> None:
        req_id = msg.get("id")
        method = str(msg.get("method") or "")
        params = msg.get("params") if isinstance(msg.get("params"), dict) else {}
        if method == "session/request_permission":
            if self.permission_handler is not None:
                result = self.permission_handler(params)
            else:
                result = resolve_permission_via_gate(
                    params,
                    approval_cfg=self.approval_cfg,
                    approval_fn=self.approval_fn,
                )
            self._send({"jsonrpc": "2.0", "id": req_id, "result": result})
            return
        self._send(
            {
                "jsonrpc": "2.0",
                "id": req_id,
                "error": {"code": -32601, "message": f"unsupported client method: {method}"},
            }
        )

    def _read_until_response(self, target_id: int) -> dict[str, Any]:
        if self._proc is None or self._proc.stdout is None:
            raise RuntimeError("ACP process is not started")
        while True:
            raw = self._proc.stdout.readline()
            if raw == "":
                raise RuntimeError("ACP agent closed stdout unexpectedly")
            line = raw.strip()
            if not line:
                continue
            msg = json.loads(line)
            if not isinstance(msg, dict):
                continue
            # Inbound request from agent (has both id and method).
            if "method" in msg and "id" in msg:
                self._handle_inbound_request(msg)
                continue
            # Notification from agent (has method, no id).
            if "method" in msg:
                if msg.get("method") == "session/update":
                    self.updates.append(msg.get("params") if isinstance(msg.get("params"), dict) else {})
                continue
            if msg.get("id") == target_id:
                if "error" in msg and msg["error"] is not None:
                    raise RuntimeError(f"ACP error: {msg['error']}")
                res = msg.get("result")
                return res if isinstance(res, dict) else {}

    def request(self, method: str, params: dict[str, Any] | None = None) -> dict[str, Any]:
        req_id = self._next_id
        self._next_id += 1
        self._send({"jsonrpc": "2.0", "id": req_id, "method": method, "params": params or {}})
        return self._read_until_response(req_id)

    def notify(self, method: str, params: dict[str, Any] | None = None) -> None:
        self._send({"jsonrpc": "2.0", "method": method, "params": params or {}})

    def initialize(
        self,
        *,
        client_name: str = "xingyu-relay",
        client_version: str = "1.0.0",
        elicitation: bool = True,
    ) -> dict[str, Any]:
        caps: dict[str, Any] = {}
        if elicitation:
            caps["elicitation"] = {"form": {}, "url": {}}
        return self.request(
            "initialize",
            {
                "protocolVersion": ACP_PROTOCOL_VERSION,
                "clientCapabilities": caps,
                "clientInfo": {"name": client_name, "version": client_version},
            },
        )

    def session_new(self, cwd: str, mcp_servers: list[dict[str, Any]] | None = None) -> dict[str, Any]:
        return self.request("session/new", {"cwd": cwd, "mcpServers": mcp_servers or []})

    def session_load(self, session_id: str, cwd: str, mcp_servers: list[dict[str, Any]] | None = None) -> dict[str, Any]:
        return self.request("session/load", {"sessionId": session_id, "cwd": cwd, "mcpServers": mcp_servers or []})

    def session_prompt(self, session_id: str, prompt_text: str) -> dict[str, Any]:
        self.updates = []
        result = self.request(
            "session/prompt",
            {"sessionId": session_id, "prompt": [{"type": "text", "text": prompt_text}]},
        )
        return {"result": result, "updates": list(self.updates)}

    def session_cancel(self, session_id: str) -> None:
        self.notify("session/cancel", {"sessionId": session_id})


def extract_acp_text(updates: list[dict[str, Any]], result: dict[str, Any] | None = None) -> str:
    """Extract concatenated assistant text from ACP session/update notifications or final result."""
    chunks: list[str] = []
    for item in updates or []:
        if not isinstance(item, dict):
            continue
        upd = item.get("update") if isinstance(item.get("update"), dict) else item
        kind = str(upd.get("sessionUpdate") or upd.get("type") or "")
        if kind and kind not in ("agent_message_chunk", "agent_message", "message"):
            continue
        content = upd.get("content")
        if isinstance(content, dict) and content.get("type") in (None, "text") and isinstance(content.get("text"), str):
            chunks.append(content["text"])
        elif isinstance(content, list):
            for blk in content:
                if isinstance(blk, dict) and blk.get("type") in (None, "text") and isinstance(blk.get("text"), str):
                    chunks.append(blk["text"])
        elif isinstance(upd.get("text"), str):
            chunks.append(upd["text"])
    text = "".join(chunks).strip()
    if text:
        return text
    if isinstance(result, dict):
        for k in ("text", "response", "result", "message"):
            v = result.get(k)
            if isinstance(v, str) and v.strip():
                return v.strip()
    return ""


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description="Run a single ACP prompt over stdio with XINGYU Approval Gate bridging")
    p.add_argument("--cwd", required=True)
    p.add_argument("--prompt", required=True)
    p.add_argument("--mcp-url", default="")
    p.add_argument("--pat", default="")
    p.add_argument("--conversation-id", default="")
    p.add_argument("--task-id", default="")
    p.add_argument("agent_cmd", nargs=argparse.REMAINDER, help="Agent command after '--'")
    args = p.parse_args(argv)
    cmd = list(args.agent_cmd)
    if cmd and cmd[0] == "--":
        cmd = cmd[1:]
    if not cmd:
        print("Error: agent command is required after '--'", file=sys.stderr)
        return 2

    cfg = None
    if args.mcp_url and args.pat and args.conversation_id and args.task_id:
        cfg = ApprovalGateConfig(
            mcp_url=args.mcp_url,
            pat=args.pat,
            conversation_id=args.conversation_id,
            task_id=args.task_id,
        )

    with ACPClient(cmd, cwd=args.cwd, approval_cfg=cfg) as client:
        init_res = client.initialize()
        sess_res = client.session_new(args.cwd)
        sid = str(sess_res.get("sessionId") or "")
        prompt_res = client.session_prompt(sid, args.prompt)
        print(json.dumps({"initialize": init_res, "session": sess_res, **prompt_res}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
