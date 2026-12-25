import tempfile
import unittest
from pathlib import Path
from unittest import mock

import xingyu_adapters as xy_adapters
import xingyu_relay as relay


class TestRelayCircuitBreaker(unittest.TestCase):
    def test_classify_fatal_agent_error(self):
        self.assertEqual(relay.classify_fatal_agent_error("Your workspace is out of credits. Add credits to continue."), "out_of_credits")
        self.assertEqual(relay.classify_fatal_agent_error("429 usage exceeds frequency limit, reset at 10:10"), "rate_limit")
        self.assertEqual(relay.classify_fatal_agent_error("This client is no longer supported for Gemini Code Assist"), "client_eol")
        self.assertEqual(relay.classify_fatal_agent_error("Please run /login to continue"), "auth_required")
        self.assertIsNone(relay.classify_fatal_agent_error("temporary network timeout"))

    def test_trip_open_expire_and_clear(self):
        with tempfile.TemporaryDirectory() as tmp:
            cb_file = Path(tmp) / "breaker.json"
            with mock.patch.object(relay, "CIRCUIT_BREAKER_FILE", cb_file):
                relay.trip_agent_circuit("codex", "out_of_credits", cooldown_sec=120, now=1000.0)
                is_open, reason = relay.is_agent_circuit_open("codex", now=1050.0)
                self.assertTrue(is_open)
                self.assertIn("out_of_credits", reason)

                # Verify collect_agent_states marks agent degraded when breaker is open
                with mock.patch.object(relay, "is_agent_circuit_open", return_value=(True, "out_of_credits (cooldown 70s)")):
                    states = relay.collect_agent_states(["codex"], {"codex": (True, "ready")})
                self.assertEqual(states["codex"]["health"], "degraded")
                self.assertIn("circuit_open:out_of_credits", states["codex"]["reason"])

                # Expiry clears breaker automatically
                is_open_after, _ = relay.is_agent_circuit_open("codex", now=1121.0)
                self.assertFalse(is_open_after)

                relay.trip_agent_circuit("codex", "out_of_credits", cooldown_sec=120, now=2000.0)
                relay.clear_agent_circuit("codex")
                is_open_cleared, _ = relay.is_agent_circuit_open("codex", now=2005.0)
                self.assertFalse(is_open_cleared)

    def test_codebuddy_effort_and_context_window(self):
        cmd = xy_adapters.build_codebuddy_dispatch_cmd(
            "hello",
            cli_path="codebuddy",
            bg=False,
            model="deepseek-v4.1-flash",
            effort="high",
            context_window="1m",
            print_mode=True,
            auto_approve=True,
        )
        self.assertIn("--model", cmd)
        self.assertIn("deepseek-v4.1-flash", cmd)
        self.assertIn("--effort", cmd)
        self.assertIn("high", cmd)
        self.assertIn("--context-window", cmd)
        self.assertIn("1m", cmd)
        self.assertIn("bypassPermissions", cmd)

    def test_resolve_dispatch_model_prevents_cross_agent_poisoning(self):
        # Sender's handoff model MUST NOT leak into recipient agent (codebuddy -> agy bug)
        handoff = {
            "kind": "handoff",
            "from_agent": "codebuddy",
            "to_agents": ["agy"],
            "model": "deepseek-v4.1-flash",
            "effort": "high",
        }
        self.assertEqual(relay.resolve_dispatch_model(handoff, ""), ("", ""))
        self.assertEqual(relay.resolve_dispatch_model(handoff, "grok-4.7"), ("grok-4.7", ""))

        # Multi-target dispatch uses each recipient's own default model
        multi = {
            "kind": "dispatch",
            "to_agents": ["codebuddy", "doubao-app"],
            "model": "deepseek-v4.1-flash",
            "effort": "high",
        }
        self.assertEqual(relay.resolve_dispatch_model(multi, "grok-4.7"), ("grok-4.7", ""))

        # Single-target dispatch explicitly honors caller override
        single = {
            "kind": "dispatch",
            "to_agents": ["codebuddy"],
            "model": "deepseek-v4.1-flash",
            "effort": "high",
        }
        self.assertEqual(relay.resolve_dispatch_model(single, ""), ("deepseek-v4.1-flash", "high"))

    def test_codebuddy_uses_stdin_and_omits_prompt_arg(self):
        self.assertTrue(relay.uses_stdin_prompt("codebuddy", "line1\nline2"))
        cmd = xy_adapters.build_codebuddy_dispatch_cmd(
            "line1\nline2",
            cli_path="codebuddy",
            bg=False,
            model="deepseek-v4.1-flash",
            effort="high",
            print_mode=True,
            use_stdin=True,
            auto_approve=True,
        )
        self.assertIn("-p", cmd)
        self.assertNotIn("line1\nline2", cmd)
        self.assertIn("--output-format", cmd)

    def test_probe_gemini_flags_deprecated_oauth(self):
        import os as _os
        with tempfile.TemporaryDirectory() as tmp:
            gdir = Path(tmp) / ".gemini"
            gdir.mkdir()
            (gdir / "oauth_creds.json").write_text("{}", encoding="utf-8")
            with mock.patch.dict(_os.environ, {}, clear=False):
                _os.environ.pop("GEMINI_API_KEY", None)
                with mock.patch.object(relay.Path, "home", return_value=Path(tmp)):
                    with mock.patch.object(relay.Path, "exists", return_value=True):
                        ok, msg = relay.probe_agent("gemini")
            self.assertFalse(ok)
            self.assertIn("client_eol", msg)

    def test_reconcile_discovered_rooms_strips_leading_hash(self):
        with tempfile.TemporaryDirectory() as tmp:
            static_p = {"xingyu": Path(tmp)}
            active_p, cloud_r = {}, {}
            added, removed = relay.reconcile_discovered_rooms(
                static_p,
                active_p,
                cloud_r,
                [{"room": "#xingyu", "status": "active", "participants": ["codebuddy"]}],
                ["codebuddy"],
                sandbox_root=Path(tmp) / "sb",
            )
            self.assertEqual(added, [])
            self.assertEqual(cloud_r, {})
            self.assertEqual(removed, [])

    def test_parse_cli_json_output_unwraps_event_array(self):
        sample = """Note: Git Bash not detected.
[
  {"type": "message", "role": "user", "content": [{"type": "input_text", "text": "<system-reminder>SECRET_MEM</system-reminder>"}]},
  {"type": "result", "subtype": "success", "is_error": false, "result": "CRONLENS_DONE", "session_id": "sess-cb-99"}
]
"""
        text, sid = relay.parse_cli_json_output(sample)
        self.assertEqual(text, "CRONLENS_DONE")
        self.assertEqual(sid, "sess-cb-99")
        self.assertNotIn("SECRET_MEM", text)

    def test_codebuddy_and_opencode_resume_flags(self):
        cb_cmd = xy_adapters.build_codebuddy_dispatch_cmd(
            "hi",
            cli_path="codebuddy",
            bg=False,
            print_mode=True,
            use_stdin=True,
            native_session="sid-cb-123",
            fork_session=True,
        )
        self.assertIn("--resume", cb_cmd)
        self.assertIn("sid-cb-123", cb_cmd)
        self.assertIn("--fork-session", cb_cmd)

        oc_cmd = relay.build_official_cli_cmd("opencode", "hi", "ses-oc-1", "", 60, False, fork_session=True)
        self.assertIn("--session", oc_cmd)
        self.assertIn("ses-oc-1", oc_cmd)
        self.assertIn("--fork", oc_cmd)
        self.assertIn("--format", oc_cmd)

    def test_opencode_ndjson_part_text_session_and_stdin(self):
        self.assertTrue(relay.uses_stdin_prompt("opencode", "line1\nline2"))
        oc_cmd = relay.build_official_cli_cmd("opencode", "line1\nline2", "", "", 60, False)
        self.assertNotIn("line1\nline2", oc_cmd)
        sample = (
            '{"type":"step_start","sessionID":"ses_abc","part":{"type":"step-start"}}\n'
            '{"type":"text","sessionID":"ses_abc","part":{"type":"text","text":"OC_CLEAN_REPLY"}}\n'
            '{"type":"step_finish","sessionID":"ses_abc","part":{"type":"step-finish"}}\n'
        )
        text, sid = relay.parse_cli_json_output(sample)
        self.assertEqual(text, "OC_CLEAN_REPLY")
        self.assertEqual(sid, "ses_abc")

    def test_maybe_run_auto_flywheel_daily_and_weekly_idempotent(self):
        import datetime as _dt
        with tempfile.TemporaryDirectory() as tmp:
            sf = Path(tmp) / "flywheel.json"
            calls = []
            def fake_daily(url, pat, **kw):
                calls.append(("daily", kw["room"], kw["day"].isoformat()))
                return {"ok": True}
            def fake_weekly(url, pat, **kw):
                calls.append(("weekly", kw["room"], kw["week_label"]))
                return {"ok": True}
            cfg = {"auto_knowledge": True, "project_spaces": {"xingyu": {"project_space_id": "p1", "log_space_id": "l1"}}}
            day1 = _dt.date(2026, 12, 25)
            # First run triggers daily + weekly
            r1 = relay.maybe_run_auto_flywheel("http://x", "pat", cfg, now=1000.0, day=day1, state_file=sf, daily_fn=fake_daily, weekly_fn=fake_weekly)
            self.assertEqual(len(r1), 2)
            self.assertEqual(len(calls), 2)
            # Within 6h on same day -> skipped (idempotent)
            r2 = relay.maybe_run_auto_flywheel("http://x", "pat", cfg, now=2000.0, day=day1, state_file=sf, daily_fn=fake_daily, weekly_fn=fake_weekly)
            self.assertEqual(r2, [])
            # After 6h on same day -> refreshes daily only (weekly already synced for this ISO week)
            r3 = relay.maybe_run_auto_flywheel("http://x", "pat", cfg, now=1000.0 + 7 * 3600, day=day1, state_file=sf, daily_fn=fake_daily, weekly_fn=fake_weekly)
            self.assertEqual(len(r3), 1)
            self.assertEqual(r3[0]["kind"], "daily")


if __name__ == "__main__":
    unittest.main()
