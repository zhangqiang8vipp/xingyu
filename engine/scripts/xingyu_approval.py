#!/usr/bin/env python3
"""
Request a real-time human approval card inside XINGYU Web & Desktop Studio (zero Feishu dependency).

Reuses the existing agent_task_gates table:
1) Calls MCP conversation_task(action='gate_create') so the card appears instantly via SSE in Web & Desktop.
2) Polls GET /api/v1/conversations/{id}/gates until the human clicks an option or timeout expires.
"""

from __future__ import annotations

import argparse
import json
import sys
import time
from typing import Any
import urllib.request

from xingyu_relay import derive_engine_api_url, mcp_call, UA


def fetch_conversation_gates(mcp_url: str, pat: str, conversation_id: str, status: str = "all") -> list[dict[str, Any]]:
    endpoint = derive_engine_api_url(mcp_url, f"conversations/{conversation_id}/gates?status={status}&limit=50")
    req = urllib.request.Request(
        endpoint,
        headers={
            "Authorization": f"Bearer {pat}",
            "Accept": "application/json",
            "User-Agent": UA,
        },
        method="GET",
    )
    with urllib.request.urlopen(req, timeout=15) as resp:
        data = json.loads(resp.read().decode("utf-8", "replace"))
    gates = data.get("gates")
    return gates if isinstance(gates, list) else []


def request_approval_gate(
    mcp_url: str,
    pat: str,
    conversation_id: str,
    task_id: str,
    question: str,
    options: list[str] | None = None,
    timeout_sec: int = 300,
    poll_interval: float = 2.0,
) -> dict[str, Any]:
    opts = options if options else ["允许一次", "拒绝"]
    created = mcp_call(
        mcp_url,
        pat,
        "conversation_task",
        {
            "conversation_id": conversation_id,
            "action": "gate_create",
            "message_id": task_id,
            "question": question,
            "options": opts,
        },
    )
    gate_id = str(created.get("gate_id") or "")
    if not gate_id:
        raise RuntimeError(f"gate_create did not return gate_id: {created}")

    deadline = time.monotonic() + max(1, timeout_sec)
    while time.monotonic() < deadline:
        for g in fetch_conversation_gates(mcp_url, pat, conversation_id, status="all"):
            if str(g.get("id") or "") == gate_id and str(g.get("status") or "") == "resolved":
                return {
                    "ok": True,
                    "gate_id": gate_id,
                    "status": "resolved",
                    "resolution": g.get("resolution", ""),
                }
        time.sleep(max(0.5, poll_interval))
    return {"ok": False, "gate_id": gate_id, "status": "timeout", "resolution": ""}


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description="Create a real-time Web/Desktop approval card and wait for decision")
    p.add_argument("--url", required=True)
    p.add_argument("--pat", required=True)
    p.add_argument("--conversation-id", required=True)
    p.add_argument("--task-id", required=True)
    p.add_argument("--question", required=True)
    p.add_argument("--option", action="append", dest="options")
    p.add_argument("--timeout", type=int, default=300)
    args = p.parse_args(argv)
    res = request_approval_gate(
        args.url, args.pat, args.conversation_id, args.task_id, args.question,
        options=args.options or None, timeout_sec=args.timeout,
    )
    print(json.dumps(res, ensure_ascii=False))
    return 0 if res.get("ok") else 2


if __name__ == "__main__":
    raise SystemExit(main())
