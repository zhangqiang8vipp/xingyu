#!/usr/bin/env python3
"""Unit tests for XINGYU Two-Tier Scale-Ready Knowledge Flywheel (raw/daily/weekly/monthly)."""

from __future__ import annotations

import datetime as _dt
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

SCRIPTS_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS_DIR))

import xingyu_context_sync as xy_ctx  # noqa: E402
import xingyu_knowledge as xy_kb  # noqa: E402
import xingyu_merge_gate as xy_mg  # noqa: E402


class TestTwoTierKnowledgeFlywheel(unittest.TestCase):
    def test_noise_filtering_and_anchored_format(self) -> None:
        self.assertTrue(xy_kb.is_noise_entry("test", "ok"))
        self.assertTrue(xy_kb.is_noise_entry("[Smoke Test 1/2]", "测试锁是否正常"))
        self.assertFalse(xy_kb.is_noise_entry("幂等键作用域", "按租户隔离幂等键，防止跨租户冲突"))

        block = xy_kb.format_structured_entry(
            "## 幂等键作用域\n换行",
            "- 按租户隔离幂等键\n防止跨租户碰撞",
            section_heading=xy_kb.SECTION_ADR,
            entry_id="ADR-20261216-01",
            agent="codex",
            module="quota-ledger",
            tags="idempotency,concurrency",
            anchors="src/QuotaLedger.java#L78-L94,IDEMPOTENCY_CONFLICT",
            reason="多租户安全边界",
            ref="1f913fd",
            raw_slug="raw-2026-12-16-codex",
            day_str="2026-12-16",
            time_str="18:30",
        )
        self.assertIn("### [ADR-20261216-01] 幂等键作用域 换行", block)
        self.assertIn("`#idempotency` `#concurrency`", block)
        self.assertIn("`src/QuotaLedger.java#L78-L94` · `IDEMPOTENCY_CONFLICT`", block)
        self.assertIn("`raw:raw-2026-12-16-codex`", block)

    def test_ensure_two_tier_spaces_never_writes_doc_to_tier1(self) -> None:
        created_spaces: list[dict] = []

        def fake_call(url: str, pat: str, tool: str, args: dict) -> dict:
            if tool == "space_list":
                return {"spaces": [{"id": "sp-tier1", "name": "xingyu", "slug": "xingyu"}]}
            if tool == "space_create":
                created_spaces.append(args)
                return {"id": "sp-tier2"}
            raise AssertionError(f"Tier 1 should never create docs during ensure; unexpected tool={tool}")

        res = xy_kb.ensure_project_knowledge("http://x", "pat", "xingyu", call_fn=fake_call)
        self.assertTrue(res["ok"])
        self.assertEqual(res["project_space_id"], "sp-tier1")
        self.assertEqual(res["log_space_id"], "sp-tier2")
        self.assertEqual(created_spaces[0]["parent_space_id"], "sp-tier1")

    def test_lab_projects_reuse_hierarchy_and_ignore_unrelated_spaces(self) -> None:
        spaces = []

        def call(url, pat, tool, args):
            if tool == "space_list":
                return {"spaces": list(spaces)}
            self.assertEqual(tool, "space_create")
            item = dict(args, id=str(len(spaces) + 1))
            spaces.append(item)
            return item

        def ensure(room, create=True):
            return xy_kb.ensure_project_knowledge("http://x", "pat", room, auto_create=create, call_fn=call)

        self.assertFalse(ensure("alpha", False)["ok"])
        self.assertEqual(spaces, [])
        self.assertTrue(ensure("alpha")["ok"])
        self.assertEqual([s["name"] for s in spaces], ["作战实验室", "alpha", "作战实验室 · 自动记录"])
        self.assertEqual([s.get("parent_space_id") for s in spaces], [None, "1", "2"])
        spaces.extend([{"id": "private", "name": "beta", "slug": "personal"},
                       {"id": "other", "parent_space_id": "private", "slug": "beta-war-room-log"}])
        self.assertEqual(ensure("beta")["log_space_id"], "7")
        self.assertEqual(spaces[5]["parent_space_id"], "1")
        self.assertEqual(spaces[6]["parent_space_id"], "6")
        self.assertEqual(ensure("alpha")["log_space_id"], "3")
        self.assertEqual(ensure("beta")["log_space_id"], "7")
        self.assertEqual(len(spaces), 7)

    def test_missing_lab_id_never_creates_top_level_project(self) -> None:
        call = mock.Mock(side_effect=[{"spaces": []}, {}])
        self.assertFalse(xy_kb.ensure_project_knowledge("http://x", "pat", "alpha", call_fn=call)["ok"])
        self.assertEqual(call.call_count, 2)

    def test_refuse_writing_to_tier1_directly(self) -> None:
        res = xy_kb.record_daily_entry(
            "http://x", "pat",
            room="xingyu", project_space_id="sp-tier1", log_space_id="sp-tier1",
            section_key="adr", entry_title="违规写入测试", summary="试图直接写入第一层主空间必须被拒绝",
        )
        self.assertFalse(res["ok"])
        self.assertIn("Tier 2", res["error"])

    def test_per_agent_raw_note_and_curator_daily_consolidation_with_relations(self) -> None:
        created_docs: list[dict] = []
        relations: list[dict] = []
        codex_md = xy_kb.build_raw_note_markdown("xingyu", "2026-12-16", "codex")
        self.assertIn("vectorize: false", codex_md)

        codex_entry = xy_kb.format_structured_entry(
            "幂等键按租户隔离",
            "同租户同 key 同金额幂等返回，不同金额抛冲突",
            section_heading=xy_kb.SECTION_ADR,
            agent="codex",
            module="quota-ledger",
            anchors="src/QuotaLedger.java#L78",
            ref="1f913fd",
            raw_slug="raw-2026-12-16-codex",
            day_str="2026-12-16",
            time_str="18:10",
        )
        grok_entry = xy_kb.format_structured_entry(
            "先扣款后写审计存在 OOM 缺口",
            "auditLog.add 抛异常会导致余额已扣但无审计记录",
            section_heading=xy_kb.SECTION_RULES,
            agent="grok",
            module="quota-ledger",
            anchors="src/QuotaLedger.java#L89-L92",
            ref="ae861bf",
            raw_slug="raw-2026-12-16-grok",
            day_str="2026-12-16",
            time_str="18:12",
        )

        def fake_call(url: str, pat: str, tool: str, args: dict) -> dict:
            if tool == "document_list":
                self.assertEqual(args["space_id"], "sp-tier2")
                return {
                    "documents": [
                        {"id": "raw-c", "slug": "raw-2026-12-16-codex"},
                        {"id": "raw-g", "slug": "raw-2026-12-16-grok"},
                    ]
                }
            if tool == "document_get":
                if args["document_id"] == "raw-c":
                    return {"content_markdown": f"## {xy_kb.SECTION_ADR}\n\n{codex_entry}\n"}
                if args["document_id"] == "raw-g":
                    return {"content_markdown": f"## {xy_kb.SECTION_RULES}\n\n{grok_entry}\n"}
            if tool == "document_create":
                self.assertEqual(args["space_id"], "sp-tier2")
                created_docs.append(args)
                return {"document_id": "doc-daily-16"}
            if tool == "relation_create":
                relations.append(args)
                return {"ok": True}
            raise AssertionError(f"unexpected tool: {tool}")

        res = xy_kb.consolidate_daily_from_raw(
            "http://x", "pat",
            room="xingyu", project_space_id="sp-tier1", log_space_id="sp-tier2",
            day=_dt.date(2026, 12, 16), call_fn=fake_call,
        )
        self.assertTrue(res["ok"])
        self.assertEqual(res["agents_consolidated"], ["codex", "grok"])
        self.assertEqual(res["counts"][xy_kb.SECTION_ADR], 1)
        self.assertEqual(res["counts"][xy_kb.SECTION_RULES], 1)
        self.assertEqual(len(relations), 2)
        self.assertEqual(relations[0]["relation_type"], "derived")
        self.assertEqual(relations[0]["source_document_id"], "doc-daily-16")
        self.assertTrue(relations[0]["target_uri"].startswith("xingyu://documents/"))
        daily_md = created_docs[0]["content_markdown"]
        self.assertIn("vectorize: true", daily_md)
        self.assertIn("`raw:raw-2026-12-16-codex`", daily_md)
        self.assertIn("`raw:raw-2026-12-16-grok`", daily_md)

    def test_daily_write_dedup_and_tier1_contradiction_check(self) -> None:
        patched_docs: list[dict] = []
        checked_spaces: list[str] = []
        remembered: list[dict] = []

        def fake_call(url: str, pat: str, tool: str, args: dict) -> dict:
            if tool == "document_list":
                return {"documents": []}
            if tool == "document_create":
                self.assertEqual(args["space_id"], "sp-tier2")
                return {"document_id": "doc-daily-1"}
            if tool == "document_get":
                return {
                    "head_version": 2,
                    "content_markdown": "# 2026-12-16\n## 1. 今日决策 (ADR)\n- **10:00 | 旧条目**：内容（`ref:sha-old`）\n",
                }
            if tool == "knowledge_check_contradictions":
                checked_spaces.append(args["space_id"])
                return {
                    "consistent": False,
                    "contradictions": [{"conflict_reason": "与第一层正式架构规范冲突"}],
                }
            if tool == "document_patch":
                patched_docs.append(args)
                return {"head_version": 3}
            if tool == "memory_remember":
                remembered.append(args)
                return {"ok": True}
            raise AssertionError(f"unexpected tool: {tool}")

        day = _dt.date(2026, 12, 16)
        dup = xy_kb.record_daily_entry(
            "http://x", "pat",
            room="xingyu", project_space_id="sp-tier1", log_space_id="sp-tier2",
            section_key="adr", entry_title="重复条目", summary="重复内容测试文本", ref="sha-old",
            day=day, call_fn=fake_call,
        )
        self.assertTrue(dup["skipped"])

        res = xy_kb.record_daily_entry(
            "http://x", "pat",
            room="xingyu", project_space_id="sp-tier1", log_space_id="sp-tier2",
            section_key="adr", entry_title="新方案", summary="改为直接修改生成产物文件", ref="sha-new",
            day=day, remember_key="xingyu:rule-1", call_fn=fake_call,
        )
        self.assertTrue(res["ok"])
        self.assertEqual(checked_spaces, ["sp-tier1"])
        self.assertIn("⚠️ 与第一层既有规范存在潜在冲突", res["entry"])
        self.assertFalse(res["memory_recorded"])
        self.assertEqual(len(patched_docs), 1)
        self.assertEqual(len(remembered), 0)

    def test_weekly_and_closed_monthly_preserve_anchored_blocks(self) -> None:
        created_weekly: list[dict] = []
        created_monthly: list[dict] = []
        anchored = xy_kb.format_structured_entry(
            "采用 PG18 分区",
            "按项目与时间分区并保持 raw 不向量化",
            section_heading=xy_kb.SECTION_ADR,
            agent="agy",
            module="storage",
            anchors="engine/migrations/0007.sql",
            ref="aa11bb2",
            raw_slug="raw-2026-11-28-agy",
            day_str="2026-11-28",
            time_str="15:00",
        )

        def fake_call(url: str, pat: str, tool: str, args: dict) -> dict:
            if tool == "document_list":
                return {
                    "documents": [
                        {"id": "n1", "slug": "daily-2026-11-28"},
                        {"id": "d1", "slug": "daily-2026-12-16"},
                    ]
                }
            if tool == "document_get":
                if args["document_id"] == "n1":
                    return {"content_markdown": f"## {xy_kb.SECTION_ADR}\n\n{anchored}\n"}
                if args["document_id"] == "d1":
                    return {"content_markdown": f"## {xy_kb.SECTION_MILESTONES}\n- （当日无合流里程碑）\n- **18:00 | 合流**：完成测试\n"}
            if tool == "document_create":
                if args["slug"].startswith("weekly-"):
                    created_weekly.append(args)
                    return {"document_id": "doc-w"}
                created_monthly.append(args)
                return {"document_id": "doc-m"}
            raise AssertionError(f"unexpected tool: {tool}")

        today = _dt.date(2026, 12, 16)
        w = xy_kb.sync_weekly_summary("http://x", "pat", room="xingyu", log_space_id="sp-tier2", week_label="2026-W51", call_fn=fake_call)
        self.assertTrue(w["ok"])
        self.assertIn("tier: weekly", created_weekly[0]["content_markdown"])
        self.assertNotIn("当日无合流里程碑", created_weekly[0]["content_markdown"])

        skip = xy_kb.sync_monthly_summary("http://x", "pat", room="xingyu", log_space_id="sp-tier2", month_label="2026-12", today=today, call_fn=fake_call)
        self.assertTrue(skip["skipped"])

        m = xy_kb.sync_monthly_summary("http://x", "pat", room="xingyu", log_space_id="sp-tier2", today=today, call_fn=fake_call)
        self.assertTrue(m["ok"])
        self.assertEqual(m["month"], "2026-11")
        self.assertIn("`engine/migrations/0007.sql`", created_monthly[0]["content_markdown"])
        self.assertIn("`raw:raw-2026-11-28-agy`", created_monthly[0]["content_markdown"])

    def test_brief_prevents_cross_project_leak_without_space_id(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            repo = Path(td)
            (repo / "README.md").write_text("# warroom-lab\nIsolated test repo.\n", encoding="utf-8")

            def fake_mcp(url: str, pat: str, tool: str, args: dict) -> dict:
                if tool == "memory_recall":
                    return {"memories": []}
                if tool == "context_pack":
                    return {
                        "chunks": [
                            {"title": "TrustMore 网关指南", "snippet": "完全不相关的项目内容"},
                            {"title": "warroom-lab 架构", "snippet": "本项目的有效规则"},
                        ],
                        "recent_decisions": [],
                    }
                return {}

            with mock.patch.object(xy_ctx, "_mcp_call", side_effect=fake_mcp):
                brief = xy_ctx.sync_project_brief("http://x", "pat", "warroom-lab", repo, force=True)
            self.assertNotIn("TrustMore", brief)
            self.assertIn("warroom-lab 架构", brief)

    def test_squash_merge_conflict_leaves_clean_worktree(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            repo = Path(td)
            def git(*args: str) -> None:
                subprocess.run(["git", *args], cwd=str(repo), check=True, capture_output=True)

            git("init", "-b", "main")
            git("config", "user.name", "test")
            git("config", "user.email", "test@local")
            (repo / "a.txt").write_text("base\n", encoding="utf-8")
            git("add", "a.txt")
            git("commit", "-m", "base")

            git("checkout", "-b", "feat-a")
            (repo / "a.txt").write_text("from-a\n", encoding="utf-8")
            git("commit", "-am", "a")

            git("checkout", "main")
            (repo / "a.txt").write_text("from-main\n", encoding="utf-8")
            git("commit", "-am", "main-change")

            res = xy_mg.squash_merge_branch(repo, "feat-a", target="main")
            self.assertFalse(res["ok"])
            self.assertIn("squash merge conflict", res["error"])
            status = subprocess.run(["git", "status", "--porcelain"], cwd=str(repo), capture_output=True, text=True).stdout.strip()
            self.assertEqual(status, "")

    def test_promote_entry_from_tier2_to_tier1_with_contradiction_gate(self) -> None:
        patched: list[dict] = []
        rels: list[dict] = []
        entry_block = xy_kb.format_structured_entry(
            "单兵 vs 作战室边界",
            "小改动单兵直出，多模块强契约并行",
            section_heading=xy_kb.SECTION_RULES,
            entry_id="RULE-20261216-2126",
            agent="agy",
            module="war-room",
            day_str="2026-12-16",
            time_str="21:26",
        )
        contradict = [True]

        def fake_call(url: str, pat: str, tool: str, args: dict) -> dict:
            if tool == "document_list" and args["space_id"] == "sp-tier2":
                return {"documents": [{"id": "d-daily", "slug": "daily-2026-12-16"}]}
            if tool == "document_list" and args["space_id"] == "sp-tier1":
                return {"documents": [{"id": "d-canon", "slug": xy_kb.CANONICAL_ADR_SLUG}]}
            if tool == "document_get" and args["document_id"] == "d-daily":
                return {"content_markdown": f"## {xy_kb.SECTION_RULES}\n\n{entry_block}\n"}
            if tool == "document_get" and args["document_id"] == "d-canon":
                return {"head_version": 1, "content_markdown": f"# canonical\n## {xy_kb.CANONICAL_SECTION}\n"}
            if tool == "knowledge_check_contradictions":
                if contradict[0]:
                    return {"consistent": False, "contradictions": [{"conflict_reason": "与既有规范冲突"}]}
                return {"consistent": True, "contradictions": []}
            if tool == "document_patch":
                patched.append(args)
                return {"head_version": 2}
            if tool == "relation_create":
                rels.append(args)
                return {"ok": True}
            raise AssertionError(f"unexpected tool: {tool}")

        # 1) Blocked when contradiction exists without --force
        blocked = xy_kb.promote_entry_to_tier1(
            "http://x", "pat", room="xingyu", project_space_id="sp-tier1", log_space_id="sp-tier2",
            entry_id="RULE-20261216-2126", force=False, call_fn=fake_call,
        )
        self.assertFalse(blocked["ok"])
        self.assertTrue(blocked["blocked_by_contradiction"])
        self.assertEqual(len(patched), 0)

        # 2) Succeeds when consistent, patches Tier-1 canonical doc and creates derived link
        contradict[0] = False
        ok = xy_kb.promote_entry_to_tier1(
            "http://x", "pat", room="xingyu", project_space_id="sp-tier1", log_space_id="sp-tier2",
            entry_id="RULE-20261216-2126", force=False, call_fn=fake_call,
        )
        self.assertTrue(ok["ok"])
        self.assertEqual(ok["canonical_doc_id"], "d-canon")
        self.assertTrue(ok["relation_linked"])
        self.assertEqual(len(patched), 1)
        self.assertEqual(rels[0]["relation_type"], "derived")


class TestDailyEntryMemoryRememberPayload(unittest.TestCase):
    """record_daily_entry must send memory_remember arguments that pass the engine's closed-enum
    validation (memory_type / scope_type / source_type) instead of silently degrading on a
    database CHECK violation."""

    def _run(self, section_key: str) -> dict:
        remembered: list[dict] = []

        def fake_call(url: str, pat: str, tool: str, args: dict) -> dict:
            if tool == "document_list":
                return {"documents": []}
            if tool == "document_create":
                return {"document_id": "doc-daily-1"}
            if tool == "document_get":
                return {"head_version": 2, "content_markdown": "# 2026-12-16\n"}
            if tool == "knowledge_check_contradictions":
                return {"consistent": True, "contradictions": []}
            if tool == "document_patch":
                return {"head_version": 3}
            if tool == "memory_remember":
                remembered.append(args)
                return {"ok": True}
            raise AssertionError(f"unexpected tool: {tool}")

        res = xy_kb.record_daily_entry(
            "http://x", "pat",
            room="xingyu", project_space_id="sp-tier1", log_space_id="sp-tier2",
            section_key=section_key, entry_title="新方案", summary="改为直接修改生成产物文件",
            ref="sha-new", day=_dt.date(2026, 12, 16), remember_key="xingyu:rule-1", call_fn=fake_call,
        )
        self.assertTrue(res["ok"])
        self.assertTrue(res["memory_recorded"])
        self.assertEqual(len(remembered), 1)
        return remembered[0]

    def test_adr_payload_uses_valid_enums(self) -> None:
        args = self._run("adr")
        self.assertEqual(args["memory_type"], "semantic")
        self.assertEqual(args["scope_type"], "space")
        self.assertEqual(args["scope_id"], "sp-tier2")
        self.assertEqual(args["source_type"], "document_extract")
        self.assertEqual(args["canonical_key"], "xingyu:rule-1")

    def test_rule_payload_uses_valid_enums(self) -> None:
        args = self._run("rule")
        self.assertEqual(args["memory_type"], "procedural")
        self.assertEqual(args["scope_type"], "space")
        self.assertEqual(args["scope_id"], "sp-tier2")
        self.assertEqual(args["source_type"], "document_extract")


if __name__ == "__main__":
    unittest.main()
