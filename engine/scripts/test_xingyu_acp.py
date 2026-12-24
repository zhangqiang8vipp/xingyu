import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import xingyu_acp as acp


FAKE_AGENT_SCRIPT = r"""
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
        caps = msg.get("params", {}).get("clientCapabilities") or {}
        send({"jsonrpc": "2.0", "id": mid, "result": {"protocolVersion": 1, "agentInfo": {"name": "fake-acp"}, "seenCaps": caps}})
    elif method == "session/new":
        send({"jsonrpc": "2.0", "id": mid, "result": {"sessionId": "sess-123"}})
    elif method == "session/prompt":
        sid = msg["params"]["sessionId"]
        send({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": sid, "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "checking..."}}}})
        send({
            "jsonrpc": "2.0",
            "id": 99,
            "method": "session/request_permission",
            "params": {
                "sessionId": sid,
                "toolCall": {"title": "Run rm -rf dist"},
                "options": [
                    {"optionId": "allow_1", "name": "允许一次", "kind": "allow_once"},
                    {"optionId": "reject_1", "name": "拒绝", "kind": "reject_once"},
                ],
            },
        })
        reply_raw = sys.stdin.readline()
        reply = json.loads(reply_raw)
        send({"jsonrpc": "2.0", "id": mid, "result": {"stopReason": "end_turn", "permissionReply": reply.get("result")}})
    elif method == "session/cancel":
        send({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": msg["params"]["sessionId"], "update": {"sessionUpdate": "cancelled"}}})
"""


class TestXingyuACP(unittest.TestCase):
    def _write_fake_agent(self, tmp: Path) -> Path:
        p = tmp / "fake_acp_agent.py"
        p.write_text(FAKE_AGENT_SCRIPT, encoding="utf-8")
        return p

    def test_handshake_prompt_and_permission_gate_bridge(self):
        calls = []

        def fake_gate(url, pat, conv_id, task_id, question, options=None, timeout_sec=300, poll_interval=2.0):
            calls.append({"url": url, "conv_id": conv_id, "task_id": task_id, "question": question, "options": options})
            return {"ok": True, "gate_id": "g1", "status": "resolved", "resolution": "允许一次"}

        with tempfile.TemporaryDirectory() as tmp:
            agent_py = self._write_fake_agent(Path(tmp))
            cfg = acp.ApprovalGateConfig(
                mcp_url="https://mcp.zhangwansen.click/mcp",
                pat="test-pat",
                conversation_id="conv-1",
                task_id="task-1",
            )
            with acp.ACPClient([sys.executable, str(agent_py)], cwd=tmp, approval_cfg=cfg, approval_fn=fake_gate) as client:
                init_res = client.initialize()
                self.assertEqual(init_res["protocolVersion"], 1)
                self.assertIn("elicitation", init_res["seenCaps"])
                sess = client.session_new(tmp)
                self.assertEqual(sess["sessionId"], "sess-123")
                out = client.session_prompt("sess-123", "clean dist")
                self.assertEqual(len(out["updates"]), 1)
                self.assertEqual(out["result"]["stopReason"], "end_turn")
                self.assertEqual(out["result"]["permissionReply"], {"outcome": {"outcome": "selected", "optionId": "allow_1"}})

        self.assertEqual(len(calls), 1)
        self.assertIn("Run rm -rf dist", calls[0]["question"])
        self.assertEqual(calls[0]["options"], ["允许一次", "拒绝"])

    def test_permission_cancelled_without_gate_config(self):
        with tempfile.TemporaryDirectory() as tmp:
            agent_py = self._write_fake_agent(Path(tmp))
            with acp.ACPClient([sys.executable, str(agent_py)], cwd=tmp) as client:
                client.initialize()
                client.session_new(tmp)
                out = client.session_prompt("sess-123", "clean dist")
                self.assertEqual(out["result"]["permissionReply"], {"outcome": {"outcome": "cancelled"}})

    def test_match_permission_option_localized_reject_and_allow(self):
        opts = [
            {"optionId": "a_once", "name": "Allow once", "kind": "allow_once"},
            {"optionId": "r_once", "name": "Reject once", "kind": "reject_once"},
        ]
        self.assertEqual(acp._match_permission_option(opts, "允许一次"), "a_once")
        self.assertEqual(acp._match_permission_option(opts, "拒绝"), "r_once")
        self.assertIsNone(acp._match_permission_option(opts, "unknown"))


if __name__ == "__main__":
    unittest.main()
