import sys
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import xingyu_relay as xr


class ProbeSkipWslTests(unittest.TestCase):
    def test_hermes_and_openclaw_skip_wsl_without_spawning(self):
        with mock.patch.object(xr, "load_custom_agents", return_value={}), \
                mock.patch.object(xr.shutil, "which", return_value=None), \
                mock.patch.object(xr, "_detect_wsl_cli", side_effect=AssertionError("wsl probe must be skipped")):
            for agent in ("hermes", "openclaw"):
                ok, reason = xr.probe_agent(agent, skip_wsl=True)
                self.assertFalse(ok)
                self.assertIn("WSL probe skipped", reason)

    def test_default_still_probes_wsl_for_hermes(self):
        with mock.patch.object(xr, "load_custom_agents", return_value={}), \
                mock.patch.object(xr.shutil, "which", return_value=None), \
                mock.patch.object(xr, "_detect_wsl_hermes", return_value="ai-agent") as wsl:
            ok, reason = xr.probe_agent("hermes")
            self.assertTrue(ok)
            self.assertIn("wsl:ai-agent", reason)
            wsl.assert_called_once()

    def test_probe_available_agents_forwards_skip_wsl(self):
        calls = []

        def fake_probe(agent, *, skip_wsl=False):
            calls.append((agent, skip_wsl))
            return True, "ready"

        with mock.patch.object(xr, "load_custom_agents", return_value={}), \
                mock.patch.object(xr, "probe_agent", side_effect=fake_probe):
            active, report = xr.probe_available_agents(["hermes", "codex"], skip_wsl=True)
        self.assertEqual(active, ["hermes", "codex"])
        self.assertEqual(set(report), {"hermes", "codex"})
        self.assertEqual(calls, [("hermes", True), ("codex", True)])

    def test_desktop_probe_is_lightweight_and_not_periodic(self):
        root = Path(__file__).resolve().parents[2]
        main_rs = (root / "desktop" / "src-tauri" / "src" / "main.rs").read_text(encoding="utf-8")
        app_js = (root / "desktop" / "ui" / "app.js").read_text(encoding="utf-8")
        self.assertIn('args.push("--no-wsl".into());', main_rs)
        self.assertNotIn("elapsed().as_secs() > 45", main_rs)
        self.assertNotIn("await Bridge.refreshClis().catch", app_js)


if __name__ == "__main__":
    unittest.main()