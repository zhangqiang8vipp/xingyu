import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import xingyu_acp as acp
import xingyu_relay as relay


FAKE_ACP_SERVER = r"""
import json, sys

def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    msg = json.loads(line)
    method = msg.get("method")
    mid = msg.get("id")
    if method == "initialize":
        send({"jsonrpc": "2.0", "id": mid, "result": {"protocolVersion": 1, "agentCapabilities": {"loadSession": True}}})
    elif method == "session/new":
        send({"jsonrpc": "2.0", "id": mid, "result": {"sessionId": "acp-new-1"}})
    elif method == "session/load":
        send({"jsonrpc": "2.0", "id": mid, "result": {"sessionId": msg["params"]["sessionId"]}})
    elif method == "session/prompt":
        sid = msg["params"]["sessionId"]
        send({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": sid, "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "Hello "}}}})
        send({
            "jsonrpc": "2.0",
            "id": 42,
            "method": "session/request_permission",
            "params": {
                "sessionId": sid,
                "toolCall": {"title": "Edit app.ts"},
                "options": [
                    {"optionId": "allow_once", "name": "允许一次", "kind": "allow_once"},
                    {"optionId": "reject_once", "name": "拒绝", "kind": "reject_once"},
                ],
            },
        })
        reply = json.loads(sys.stdin.readline())
        choice = ((reply.get("result") or {}).get("outcome") or {}).get("optionId", "none")
        send({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": sid, "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": f"from {sid} ({choice})"}}}})
        send({"jsonrpc": "2.0", "id": mid, "result": {"stopReason": "end_turn"}})
"""


class TestACPRelayIntegration(unittest.TestCase):
    def test_extract_acp_text_prefers_updates_and_falls_back_to_result(self):
        updates = [
            {"update": {"sessionUpdate": "agent_thought_chunk", "content": {"type": "text", "text": "ignored"}}},
            {"update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "part1-"}}},
            {"update": {"sessionUpdate": "agent_message_chunk", "content": [{"type": "text", "text": "part2"}]}},
        ]
        self.assertEqual(acp.extract_acp_text(updates, {"text": "fallback"}), "part1-part2")
        self.assertEqual(acp.extract_acp_text([], {"text": "fallback"}), "fallback")

    def test_probe_and_invoke_acp_agent_end_to_end(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            srv_py = root / "fake_acp.py"
            srv_py.write_text(FAKE_ACP_SERVER, encoding="utf-8")
            agents_cfg = {
                "demo-acp": {
                    "protocol": "acp",
                    "cmd": [sys.executable, str(srv_py)],
                    "probe_bin": sys.executable,
                }
            }
            gate_calls = []

            def fake_gate(url, pat, conv_id, task_id, question, options=None, timeout_sec=300, poll_interval=2.0):
                gate_calls.append((conv_id, task_id, question))
                return {"ok": True, "gate_id": "g-1", "status": "resolved", "resolution": "允许一次"}

            with mock.patch.object(relay, "load_custom_agents", return_value=agents_cfg), \
                 mock.patch.object(relay.xy_sess, "save_session_entry"):
                self.assertTrue(relay.is_acp_agent("demo-acp"))
                ok, reason = relay.probe_agent("demo-acp")
                self.assertTrue(ok)
                self.assertEqual(reason, "ready (acp adapter)")

                res = relay.invoke_acp_agent(
                    url="https://mcp.zhangwansen.click/mcp",
                    pat="test-pat",
                    agent="demo-acp",
                    custom_spec=agents_cfg["demo-acp"],
                    room="xingyu",
                    session_name="s1",
                    display_model="(default)",
                    clean_model="",
                    clean_effort="",
                    prompt="say hi",
                    cwd=root,
                    repo_root=root,
                    prev_sid="acp-prev-9",
                    unified_title="test",
                    session_resolution="registry",
                    task_id="task-7",
                    conversation_id="conv-9",
                    timeout_sec=30,
                    approval_fn=fake_gate,
                )

            self.assertTrue(res["ok"], res)
            self.assertEqual(res["protocol"], "acp")
            self.assertEqual(res["session_id"], "acp-prev-9")
            self.assertEqual(res["text"], "Hello from acp-prev-9 (allow_once)")
            self.assertEqual(len(gate_calls), 1)
            self.assertEqual(gate_calls[0][0], "conv-9")
            self.assertEqual(gate_calls[0][1], "task-7")


if __name__ == "__main__":
    unittest.main()
