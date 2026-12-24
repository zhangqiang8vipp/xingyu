import tempfile
import unittest
from pathlib import Path
from unittest import mock

import xingyu_adapters as xy_adapters
import xingyu_relay as relay


class TestRelayCircuitBreaker(unittest.TestCase):
    def test_classify_fatal_agent_error(self):
        self.assertEqual(relay.classify_fatal_agent_error("Your workspace is out of credits. Add credits to continue."), "out_of_credits")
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


if __name__ == "__main__":
    unittest.main()
