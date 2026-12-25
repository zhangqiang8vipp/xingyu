#!/usr/bin/env python3
"""Unit tests for XINGYU Doctor diagnostic and safe --fix auto-configurator."""

from __future__ import annotations

import sys
import tempfile
import unittest
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS_DIR))

import xingyu_doctor as xy_doc  # noqa: E402


class TestXingyuDoctor(unittest.TestCase):
    def test_fix_codex_mcp_adds_section_and_backup_idempotently(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            home = Path(td)
            cfg_path = home / ".codex" / "config.toml"
            cfg_path.parent.mkdir(parents=True)
            cfg_path.write_text('model = "gpt-6.3-astra"\n', encoding="utf-8")

            st0 = xy_doc.check_codex_mcp(home)
            self.assertFalse(st0["has_xingyu"])
            self.assertFalse(st0["auto_approve"])

            r1 = xy_doc.fix_codex_mcp(home, "https://example.com/mcp", "xy_pat_test123")
            self.assertTrue(r1["ok"])
            self.assertEqual(r1["action"], "added_codex_xingyu_mcp")
            self.assertTrue((home / ".codex" / "config.toml.bak-xingyu-doctor").is_file())

            st1 = xy_doc.check_codex_mcp(home)
            self.assertTrue(st1["has_xingyu"])
            self.assertTrue(st1["auto_approve"])

            # Idempotent second call
            r2 = xy_doc.fix_codex_mcp(home, "https://example.com/mcp", "xy_pat_test123")
            self.assertEqual(r2["action"], "already_configured")

    def test_fix_codex_mcp_upgrades_missing_auto_approve(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            home = Path(td)
            cfg_path = home / ".codex" / "config.toml"
            cfg_path.parent.mkdir(parents=True)
            cfg_path.write_text('[mcp_servers.xingyu]\nurl = "https://example.com/mcp"\n', encoding="utf-8")

            st0 = xy_doc.check_codex_mcp(home)
            self.assertTrue(st0["has_xingyu"])
            self.assertFalse(st0["auto_approve"])

            r1 = xy_doc.fix_codex_mcp(home, "https://example.com/mcp", "xy_pat_test123")
            self.assertEqual(r1["action"], "added_codex_auto_approve")
            st1 = xy_doc.check_codex_mcp(home)
            self.assertTrue(st1["auto_approve"])

    def test_doctor_detects_missing_pat_and_sslkeylogfile(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            res = xy_doc.run_doctor(
                cfg={"url": "https://example.com/mcp", "pat": "", "projects": {}, "project_spaces": {}},
                home=Path(td),
                apply_fix=False,
                env={"SSLKEYLOGFILE": r"D:\ssl.log"},
            )
            self.assertFalse(res["ok"])
            codes = {i["code"] for i in res["issues"]}
            self.assertIn("PAT_MISSING", codes)
            if sys.platform.startswith("win"):
                self.assertIn("WIN_SSLKEYLOGFILE", codes)

    def test_sanitize_ssl_env_only_pops_on_windows(self) -> None:
        import xingyu as xy_cli

        env_win = {"SSLKEYLOGFILE": r"D:\ssl.log", "KEEP": "1"}
        self.assertTrue(xy_cli._sanitize_ssl_env(env_win, is_windows=True))
        self.assertNotIn("SSLKEYLOGFILE", env_win)
        self.assertEqual(env_win["KEEP"], "1")
        self.assertFalse(xy_cli._sanitize_ssl_env(env_win, is_windows=True))

        env_nix = {"SSLKEYLOGFILE": "/tmp/ssl.log"}
        self.assertFalse(xy_cli._sanitize_ssl_env(env_nix, is_windows=False))
        self.assertEqual(env_nix["SSLKEYLOGFILE"], "/tmp/ssl.log")


if __name__ == "__main__":
    unittest.main()
