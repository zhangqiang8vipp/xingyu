import subprocess
import sys
import tempfile
import unittest
from unittest import mock
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import xingyu_worktree as wt


def _git(cwd: Path, *args: str) -> None:
    subprocess.run(["git", *args], cwd=str(cwd), check=True, capture_output=True, text=True)


class TestXingyuWorktree(unittest.TestCase):
    def test_parse_yaml_and_reject_traversal(self):
        cfg = wt.parse_xingyu_yaml(
            """
            # shared deps
            shared_dirs:
              - site/node_modules
              - "../escape"
              - /abs/path
              - C:\\Windows\\System32
              - "desktop/node_modules" # trailing comment
            shared_files: [ .env.local, ../secret ]
            copy_files:
              - config.local.json
            unknown_key:
              - ignored
            """
        )
        self.assertEqual(cfg["shared_dirs"], ["site/node_modules", "desktop/node_modules"])
        self.assertEqual(cfg["shared_files"], [".env.local"])
        self.assertEqual(cfg["copy_files"], ["config.local.json"])

    def test_json_config_precedence_and_validation(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = Path(tmp)
            (repo / "xingyu.yaml").write_text(
                "shared_dirs:\n  - from_yaml\ncopy_files:\n  - yaml.env\n",
                encoding="utf-8",
            )
            (repo / "xingyu.json").write_text(
                '{\n'
                '  "shared_dirs": ["site/node_modules", "../escape", "/abs", "C:\\\\win", 123, "site/node_modules"],\n'
                '  "shared_files": [".env.local"],\n'
                '  "copy_files": "not-a-list",\n'
                '  "unknown": ["ignored"]\n'
                '}\n',
                encoding="utf-8",
            )
            cfg = wt.load_xingyu_config(repo)
            self.assertEqual(cfg["shared_dirs"], ["site/node_modules"])
            self.assertEqual(cfg["shared_files"], [".env.local"])
            self.assertEqual(cfg["copy_files"], [])

            # Fallback to xingyu.yaml when xingyu.json is absent.
            (repo / "xingyu.json").unlink()
            fallback = wt.load_xingyu_config(repo)
            self.assertEqual(fallback["shared_dirs"], ["from_yaml"])
            self.assertEqual(fallback["copy_files"], ["yaml.env"])

    def test_share_links_and_safe_cleanup_preserves_target(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            repo = root / "repo"
            repo.mkdir()
            _git(repo, "init", "-b", "main")
            _git(repo, "config", "user.email", "test@example.com")
            _git(repo, "config", "user.name", "Test")
            (repo / ".gitignore").write_text("node_modules/\n.env.local\nseed.txt\n.xingyu-worktrees/\n", encoding="utf-8")
            (repo / "xingyu.yaml").write_text(
                "shared_dirs:\n  - site/node_modules\ncopy_files:\n  - seed.txt\n", encoding="utf-8"
            )
            (repo / "README.md").write_text("hello\n", encoding="utf-8")
            nm = repo / "site" / "node_modules"
            nm.mkdir(parents=True)
            marker = nm / "pkg.txt"
            marker.write_text("precious-dep", encoding="utf-8")
            (repo / "seed.txt").write_text("seed-val", encoding="utf-8")
            _git(repo, "add", ".")
            _git(repo, "commit", "-m", "init")

            worktree = repo / ".xingyu-worktrees" / "task-a"
            _git(repo, "worktree", "add", "-b", "agent/task-a", str(worktree), "HEAD")

            r1 = wt.link_shared_paths(repo, worktree)
            self.assertEqual(r1["linked_dirs"], ["site/node_modules"])
            self.assertEqual(r1["copied_files"], ["seed.txt"])
            self.assertEqual((worktree / "site" / "node_modules" / "pkg.txt").read_text(encoding="utf-8"), "precious-dep")
            self.assertEqual((worktree / "seed.txt").read_text(encoding="utf-8"), "seed-val")

            # Idempotent re-run
            r2 = wt.link_shared_paths(repo, worktree)
            self.assertEqual(r2["linked_dirs"], [])
            self.assertEqual(r2["copied_files"], [])

            # Clean removal must NOT wipe real main repo node_modules
            clean_ok = wt.cleanup_worktree(repo, worktree, branch="agent/task-a")
            self.assertTrue(clean_ok["ok"], clean_ok)
            self.assertTrue(clean_ok["branch_deleted"])
            self.assertFalse(worktree.exists(), f"worktree still exists: {list(worktree.rglob('*'))}")
            self.assertTrue(marker.exists())
            self.assertEqual(marker.read_text(encoding="utf-8"), "precious-dep")

    def test_dirty_and_unmerged_guards(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            repo = root / "repo"
            repo.mkdir()
            _git(repo, "init", "-b", "main")
            _git(repo, "config", "user.email", "test@example.com")
            _git(repo, "config", "user.name", "Test")
            (repo / "README.md").write_text("base\n", encoding="utf-8")
            _git(repo, "add", ".")
            _git(repo, "commit", "-m", "init")

            worktree = root / "wt-dirty"
            _git(repo, "worktree", "add", "-b", "agent/dirty", str(worktree), "HEAD")
            (worktree / "dirty.txt").write_text("wip", encoding="utf-8")

            res_dirty = wt.cleanup_worktree(repo, worktree, branch="agent/dirty")
            self.assertFalse(res_dirty["ok"])
            self.assertEqual(res_dirty["reason"], "dirty_worktree")
            self.assertTrue(worktree.exists())

            _git(worktree, "add", "dirty.txt")
            _git(worktree, "commit", "-m", "unmerged work")
            res_unmerged = wt.cleanup_worktree(repo, worktree, branch="agent/dirty")
            self.assertFalse(res_unmerged["ok"])
            self.assertEqual(res_unmerged["reason"], "unmerged_commits")
            self.assertTrue(worktree.exists())

            res_force = wt.cleanup_worktree(repo, worktree, branch="agent/dirty", force=True)
            self.assertTrue(res_force["ok"], res_force)
            self.assertTrue(res_force["branch_deleted"])
            self.assertFalse(worktree.exists())

    def test_runtime_env_port_isolation_and_collision_avoidance(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            repo = root / "repo"
            wt1 = root / "wt-alpha"
            wt2 = root / "wt-beta"
            for d in (repo, wt1, wt2):
                d.mkdir()
            (repo / "xingyu.json").write_text(
                '{\n'
                '  "env_file": ".env.local",\n'
                '  "ports": {"APP_PORT": 3000, "API_PORT": 8080, "bad-key": 9000},\n'
                '  "env_template": {"APP_URL": "http://127.0.0.1:{APP_PORT}", "COMPOSE_PROJECT_NAME": "{repo_name}-s{slot}"}\n'
                '}\n',
                encoding="utf-8",
            )
            full = wt.load_xingyu_full_config(repo)
            self.assertEqual(full["ports"], {"APP_PORT": 3000, "API_PORT": 8080})

            s1 = wt.allocate_port_slot(wt1, full["ports"], port_free_fn=lambda p: True)
            self.assertEqual(s1, wt.allocate_port_slot(wt1, full["ports"], port_free_fn=lambda p: True))
            # Force collision on first slot's APP_PORT; allocator must pick next slot.
            busy_port = 3000 + s1
            s1_avoid = wt.allocate_port_slot(wt1, full["ports"], port_free_fn=lambda p: p != busy_port)
            self.assertNotEqual(s1_avoid, s1)

            r1 = wt.setup_worktree_env(repo, wt1, branch="agent/alpha", port_free_fn=lambda p: True)
            self.assertTrue(r1["ok"] and r1["written"])
            env_text = (wt1 / ".env.local").read_text(encoding="utf-8")
            self.assertIn(f"XINGYU_WORKTREE_SLOT={s1}", env_text)
            self.assertIn(f"XINGYU_DB_SCHEMA=wt_wt_alpha_s{s1}", env_text)
            self.assertIn(f"XINGYU_COMPOSE_PROJECT=repo-s{s1}", env_text)
            self.assertIn(f"APP_PORT={3000 + s1}", env_text)
            self.assertIn(f"API_PORT={8080 + s1}", env_text)
            self.assertIn(f"APP_URL=http://127.0.0.1:{3000 + s1}", env_text)
            self.assertIn(f"COMPOSE_PROJECT_NAME=repo-s{s1}", env_text)

            # Idempotent re-run preserves existing generated file.
            r1_again = wt.setup_worktree_env(repo, wt1, branch="agent/alpha", port_free_fn=lambda p: True)
            self.assertTrue(r1_again["ok"])
            self.assertFalse(r1_again["written"])

    def test_post_task_hooks_push_pr_ci_and_cleanup_sequence(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            repo = root / "repo"
            worktree = root / "wt"
            repo.mkdir()
            worktree.mkdir()
            (repo / "xingyu.json").write_text(
                '{\n'
                '  "post_task": {\n'
                '    "auto_push": true,\n'
                '    "auto_pr": true,\n'
                '    "wait_ci": true,\n'
                '    "auto_cleanup": true,\n'
                '    "base_branch": "main",\n'
                '    "pr_draft": true,\n'
                '    "ci_timeout_sec": 180\n'
                '  }\n'
                '}\n',
                encoding="utf-8",
            )
            dry = wt.run_post_task_hooks(repo, worktree, branch="agent/feat-x", dry_run=True)
            self.assertTrue(dry["ok"])
            self.assertEqual([s["step"] for s in dry["steps"]], ["push", "pr_create", "wait_ci", "cleanup"])

            seen_cmds = []

            def fake_run(cmd, cwd, timeout):
                seen_cmds.append(cmd)
                return subprocess.CompletedProcess(cmd, 0, stdout="https://github.com/org/repo/pull/7\n", stderr="")

            with unittest.mock.patch.object(wt, "cleanup_worktree", return_value={"ok": True, "branch_deleted": True}):
                ok_res = wt.run_post_task_hooks(
                    repo, worktree, branch="agent/feat-x", title="feat: x", run_fn=fake_run
                )
            self.assertTrue(ok_res["ok"], ok_res)
            self.assertEqual(ok_res["pr_url"], "https://github.com/org/repo/pull/7")
            self.assertEqual(seen_cmds[0], ["git", "push", "-u", "origin", "agent/feat-x"])
            self.assertIn("--draft", seen_cmds[1])
            self.assertEqual(seen_cmds[2][:4], ["gh", "pr", "checks", "agent/feat-x"])

            # Stop on push failure without creating PR or running cleanup.
            def fail_push(cmd, cwd, timeout):
                return subprocess.CompletedProcess(cmd, 1, stdout="", stderr="rejected")

            fail_res = wt.run_post_task_hooks(repo, worktree, branch="agent/feat-x", run_fn=fail_push)
            self.assertFalse(fail_res["ok"])
            self.assertEqual(fail_res["reason"], "push_failed")
            self.assertEqual(len(fail_res["steps"]), 1)


if __name__ == "__main__":
    unittest.main()
