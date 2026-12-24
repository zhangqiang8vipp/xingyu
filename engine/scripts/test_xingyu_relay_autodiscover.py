import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import xingyu_relay as relay


class TestRelayAutoDiscover(unittest.TestCase):
    def test_derive_engine_api_url_direct_and_cf(self):
        self.assertEqual(
            relay.derive_engine_api_url("https://mcp.zhangwansen.click/mcp", "rooms/relay_poll"),
            "https://mcp.zhangwansen.click/api/v1/rooms/relay_poll",
        )
        self.assertEqual(
            relay.derive_engine_api_url("https://mcp.zhangwansen.click/mcp", "war-room/rooms?status=active"),
            "https://mcp.zhangwansen.click/api/v1/war-room/rooms?status=active",
        )
        self.assertEqual(
            relay.derive_engine_api_url("http://127.0.0.1:8080/mcp", "events/stream"),
            "http://127.0.0.1:8080/api/v1/events/stream",
        )
        self.assertEqual(
            relay.derive_engine_api_url("https://zhangwansen.click/mcp", "rooms/relay_poll"),
            "https://zhangwansen.click/api/engine/api/v1/rooms/relay_poll",
        )

    def test_reconcile_discovered_rooms_local_cloud_prune_and_safety(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            proj_a = root / "xingyu"
            proj_a.mkdir()
            (proj_a / ".git").mkdir()

            proj_b = root / "new-repo"
            proj_b.mkdir()
            (proj_b / ".git").mkdir()

            sb_root = root / "sandboxes"
            static_projects = {"xingyu": proj_a}
            active_projects = {"xingyu": proj_a}
            cloud_rooms = {}

            api_rooms = [
                {"room": "xingyu", "status": "active", "participants": ["codex"], "open_blockers": 0},
                {"room": "new-repo", "status": "active", "participants": [], "open_blockers": 0},
                {"room": "cloud-task", "status": "active", "participants": ["@Codex"], "open_blockers": 0},
                {"room": "cloud-blocked", "status": "active", "participants": [], "open_blockers": 2},
                {"room": "unrelated-idle", "status": "active", "participants": ["doubao-app"], "open_blockers": 0},
                {"room": "../escape", "status": "active", "participants": ["codex"], "open_blockers": 1},
                {"room": "closed-room", "status": "closed", "participants": ["codex"], "open_blockers": 1},
            ]

            added, removed = relay.reconcile_discovered_rooms(
                static_projects, active_projects, cloud_rooms, api_rooms, ["codex"], sandbox_root=sb_root
            )
            self.assertEqual(removed, [])
            added_modes = {r: m for r, m, _ in added}
            self.assertEqual(added_modes.get("new-repo"), "local")
            self.assertEqual(active_projects["new-repo"], proj_b.resolve())
            self.assertEqual(added_modes.get("cloud-task"), "cloud")
            self.assertEqual(added_modes.get("cloud-blocked"), "cloud")
            self.assertNotIn("unrelated-idle", cloud_rooms)
            self.assertNotIn("../escape", active_projects)
            self.assertIn("../escape", cloud_rooms)
            self.assertNotIn("..", str(cloud_rooms["../escape"].name))
            self.assertNotIn("closed-room", cloud_rooms)

            # Next scan: xingyu goes closed (static must remain!), new-repo & cloud-task disappear -> pruned.
            added2, removed2 = relay.reconcile_discovered_rooms(
                static_projects,
                active_projects,
                cloud_rooms,
                [{"room": "cloud-blocked", "status": "active", "open_blockers": 1}],
                ["codex"],
                sandbox_root=sb_root,
            )
            self.assertEqual(added2, [])
            self.assertIn("xingyu", active_projects)
            self.assertNotIn("new-repo", active_projects)
            self.assertNotIn("cloud-task", cloud_rooms)
            self.assertIn("cloud-blocked", cloud_rooms)
            self.assertCountEqual(removed2, ["new-repo", "cloud-task", "../escape"])


if __name__ == "__main__":
    unittest.main()
