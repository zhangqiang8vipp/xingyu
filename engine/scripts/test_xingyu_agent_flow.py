#!/usr/bin/env python3
"""Tests for agent project bootstrap, dual-write journal, and dedicated Curator."""

from __future__ import annotations

import datetime as _dt
import json
import sys
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS_DIR))

import xingyu_agent_bootstrap as xy_boot  # noqa: E402
import xingyu_agent_journal as xy_journal  # noqa: E402
import xingyu_context_sync as xy_ctx  # noqa: E402
import xingyu_curator as xy_curator  # noqa: E402
import xingyu_knowledge as xy_kb  # noqa: E402


class FakeCloud:
    """In-memory XINGYU MCP subset for cloud bundles, raw docs and summaries."""

    def __init__(self) -> None:
        self.spaces: list[dict] = []
        self.docs: dict[str, dict] = {}
        self.calls: list[tuple[str, dict]] = []
        self._seq = 0
        self.bootstrap_effective: dict | None = None

    def add_space(self, space_id: str, name: str, slug: str, parent: str = "") -> None:
        self.spaces.append({
            "id": space_id, "space_id": space_id, "name": name, "slug": slug,
            "parent_space_id": parent,
        })

    def add_doc(self, space_id: str, slug: str, content: str, title: str = "") -> str:
        self._seq += 1
        did = f"doc-{self._seq}"
        self.docs[did] = {
            "id": did, "space_id": space_id, "slug": slug,
            "title": title or slug, "content_markdown": content, "head_version": 1,
        }
        return did

    def call(self, url: str, pat: str, tool: str, args: dict) -> dict:
        self.calls.append((tool, dict(args)))
        if tool == "agent_bootstrap_get":
            if self.bootstrap_effective is not None:
                return self.bootstrap_effective
            raise AssertionError("agent_bootstrap_get unavailable on fake cloud")
        if tool == "space_list":
            return {"spaces": list(self.spaces)}
        if tool == "space_create":
            self._seq += 1
            sid = f"space-{self._seq}"
            self.add_space(sid, args["name"], args["slug"], parent=args.get("parent_space_id", ""))
            return {"id": sid, "space_id": sid}
        if tool == "document_list":
            sid = args.get("space_id", "")
            return {
                "documents": [
                    {k: v for k, v in d.items() if k != "content_markdown"}
                    for d in self.docs.values() if d["space_id"] == sid
                ]
            }
        if tool == "document_get":
            did = args.get("document_id")
            if did not in self.docs:
                raise AssertionError(f"document_get unknown {did}")
            return dict(self.docs[did])
        if tool == "document_create":
            did = self.add_doc(args["space_id"], args["slug"], args.get("content_markdown", ""), args.get("title", ""))
            return {"document_id": did, "head_version": 1}
        if tool == "document_patch":
            d = self.docs[args["document_id"]]
            new_text = ""
            for op in args.get("ops") or []:
                new_text += str(op.get("new_text") or "")
            d["content_markdown"] = d["content_markdown"].rstrip() + "\n" + new_text
            d["head_version"] += 1
            return {"ok": True, "head_version": d["head_version"]}
        if tool == "document_update":
            d = self.docs[args["document_id"]]
            d["content_markdown"] = args.get("content_markdown", d["content_markdown"])
            d["title"] = args.get("title", d["title"])
            d["head_version"] += 1
            return {"ok": True, "head_version": d["head_version"]}
        raise AssertionError(f"unexpected MCP tool: {tool}")


class TestAgentProjectBootstrap(unittest.TestCase):
    def _org_bundle(self) -> dict:
        return {
            "schema": 1,
            "mcp": {
                "xingyu": {"version": "2.8", "config": {"type": "http", "url": "https://org.example/mcp"}},
            },
            "rules": {
                "shared-rules": {"version": "1", "content": "org shared rules"},
                "obsolete-rule": {"version": "1", "content": "org obsolete rule"},
                "dup-a": {"version": "1", "content": "same duplicated rule content"},
                "dup-b": {"version": "1", "content": "same duplicated rule content"},
            },
            "skills": {
                "xingyu-knowledge": {"version": "1", "content": "---\nname: xingyu-knowledge\norg skill\n"},
            },
        }

    def _project_bundle(self) -> dict:
        return {
            "schema": 1,
            "mcp": {
                "xingyu": {"version": "2.9", "config": {"type": "http", "url": "https://project.example/mcp"}},
            },
            "rules": {
                "shared-rules": {"version": "2", "content": "project override rules"},
                "project-only": {"version": "1", "content": "project only rules"},
                "obsolete-rule": {"enabled": False},
            },
            "skills": {
                "xingyu-knowledge": {"version": "2", "content": "---\nname: xingyu-knowledge\nproject override skill\n"},
            },
        }

    def test_merge_project_overrides_org_dedupes_and_masks(self) -> None:
        entries = xy_boot.merge_bundles(self._org_bundle(), self._project_bundle())
        by_pair = {(e["kind"], e["key"]): e for e in entries}
        self.assertEqual(by_pair[("rules", "shared-rules")]["content"].strip(), "project override rules")
        self.assertEqual(by_pair[("rules", "shared-rules")]["source"], "project")
        self.assertEqual(by_pair[("mcp", "xingyu")]["config"]["url"], "https://project.example/mcp")
        self.assertNotIn(("rules", "obsolete-rule"), by_pair)
        self.assertIn(("rules", "project-only"), by_pair)
        # Identical content under different keys is installed only once.
        dup_rules = [e for e in entries if e["kind"] == "rules" and e["content"] == "same duplicated rule content\n"]
        self.assertEqual(len(dup_rules), 1)
        self.assertEqual(sum(1 for e in entries if e["kind"] == "skills" and e["key"] == "xingyu-knowledge"), 1)

    def test_fetch_cloud_bundles_and_install_idempotently(self) -> None:
        cloud = FakeCloud()
        cloud.add_space("sp-org", "组织配置", "org-config")
        cloud.add_space("sp-proj", "demo-project", "demo-project", parent="sp-org")
        cloud.add_doc("sp-org", xy_boot.ORG_BUNDLE_SLUG, "```json\n" + json.dumps(self._org_bundle(), ensure_ascii=False) + "\n```")
        cloud.add_doc("sp-proj", xy_boot.PROJECT_BUNDLE_SLUG, json.dumps(self._project_bundle(), ensure_ascii=False))
        fetched = xy_boot.fetch_cloud_bundles(
            "http://cloud", "pat", room="demo-project", call_fn=cloud.call,
        )
        self.assertTrue(fetched["ok"])
        self.assertTrue(fetched["org_source"].endswith(xy_boot.ORG_BUNDLE_SLUG))
        self.assertTrue(fetched["project_source"].endswith(xy_boot.PROJECT_BUNDLE_SLUG))

        with tempfile.TemporaryDirectory() as td:
            project = Path(td)
            # Existing unmanaged MCP server must be preserved when merging.
            (project / ".mcp.json").write_text(
                json.dumps({"mcpServers": {"existing": {"command": "keep-me"}}}), encoding="utf-8",
            )
            self.assertTrue(xy_boot.needs_bootstrap(project, "claude", "demo-project"))
            res = xy_boot.bootstrap_project(
                project, "claude", "demo-project", org_bundle=fetched["org_bundle"],
                project_bundle=fetched["project_bundle"],
            )
            self.assertTrue(res["ok"])
            self.assertEqual(res["counts"]["skills"], 1)
            self.assertEqual(res["counts"]["rules"], 3)  # shared-rules + project-only + one deduped duplicate
            self.assertEqual(res["counts"]["mcp"], 1)
            skill = project / ".claude" / "skills" / "xingyu-knowledge" / "SKILL.md"
            self.assertIn("project override skill", skill.read_text(encoding="utf-8"))
            self.assertIn("project override rules", (project / ".claude" / "rules" / "shared-rules.md").read_text(encoding="utf-8"))
            self.assertFalse((project / ".claude" / "rules" / "obsolete-rule.md").exists())
            self.assertTrue((project / ".ai" / "README.md").is_file())
            mcp = json.loads((project / ".claude" / "xingyu" / "mcp.json").read_text(encoding="utf-8"))
            self.assertEqual(mcp["mcpServers"]["xingyu"]["url"], "https://project.example/mcp")
            root_mcp = json.loads((project / ".mcp.json").read_text(encoding="utf-8"))
            self.assertIn("existing", root_mcp["mcpServers"])
            self.assertIn("xingyu", root_mcp["mcpServers"])
            self.assertFalse(xy_boot.needs_bootstrap(project, "claude", "demo-project"))
            # Every manifest entry is unique by (kind,key) and has no duplicate content hash.
            manifest = json.loads(xy_boot.manifest_path(project, "claude").read_text(encoding="utf-8"))
            pairs = [(e["kind"], e["key"]) for e in manifest["entries"]]
            self.assertEqual(len(pairs), len(set(pairs)))
            hashes = [(e["kind"], e["hash"]) for e in manifest["entries"]]
            self.assertEqual(len(hashes), len(set(hashes)))

            # idempotent rerun: no file rewrites, no duplicates, manifest stable.
            res2 = xy_boot.install_bundle(project, "claude", "demo-project", self._org_bundle(), self._project_bundle())
            self.assertEqual(res2["changed"], [])
            self.assertEqual(res2["removed"], [])
            self.assertFalse(res2["manifest_changed"])
            manifest_after = json.loads(xy_boot.manifest_path(project, "claude").read_text(encoding="utf-8"))
            self.assertEqual(len(manifest["entries"]), len(manifest_after["entries"]))

            # Project later disables skill/rule: stale managed files are removed.
            project_bundle2 = self._project_bundle()
            project_bundle2["rules"]["project-only"] = {"enabled": False}
            res3 = xy_boot.install_bundle(project, "claude", "demo-project", self._org_bundle(), project_bundle2)
            self.assertIn(".claude/rules/project-only.md", res3["removed"])
            self.assertFalse((project / ".claude" / "rules" / "project-only.md").exists())

    def test_empty_effective_bundle_still_completes_bootstrap(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            project = Path(td)
            res = xy_boot.install_bundle(project, "codex", "empty-room", {}, {})
            self.assertTrue(res["ok"])
            self.assertEqual(res["counts"]["total"], 0)
            self.assertFalse(xy_boot.needs_bootstrap(project, "codex", "empty-room"))

    def test_publish_bundles_to_cloud_scopes_and_four_layer_merge(self) -> None:
        cloud = FakeCloud()
        cloud.add_space("sp-proj", "e2e-demo", "e2e-demo")
        xingyu_global_bundle = {
            "rules": {"shared": {"version": "1", "content": "xingyu global rule"}},
            "mcp": {"xingyu": {"version": "1", "config": {"url": "https://global.example/mcp"}}},
        }
        org_bundle = {
            "rules": {
                "shared": {"version": "2", "content": "org internal rule"},
                "org-only": {"version": "1", "content": "org only rule"},
            },
        }
        project_bundle = {
            "rules": {"shared": {"version": "3", "content": "project rule"}},
            "skills": {"project-skill": {"version": "1", "content": "project skill content"}},
        }
        personal_bundle = {
            "rules": {"shared": {"version": "4", "content": "personal rule"}},
            "skills": {"personal-skill": {"version": "1", "content": "personal skill content"}},
        }
        g = xy_boot.publish_bundle("http://cloud", "pat", scope="global", bundle=xingyu_global_bundle, call_fn=cloud.call)
        self.assertTrue(g["ok"])
        self.assertEqual(g["scope"], "xingyu")
        self.assertEqual(g["action"], "created")
        self.assertEqual(g["slug"], xy_boot.XINGYU_GLOBAL_BUNDLE_SLUG)
        self.assertEqual(g["space_slug"], xy_boot.CONFIG_SPACE_SLUG)
        root_space_id = g["space_id"]
        self.assertEqual(len(cloud.spaces), 2)  # root config space + project space
        g2 = xy_boot.publish_bundle("http://cloud", "pat", scope="global", bundle=xingyu_global_bundle, call_fn=cloud.call)
        self.assertEqual(g2["action"], "unchanged")
        self.assertEqual(g2["doc_id"], g["doc_id"])

        o = xy_boot.publish_bundle("http://cloud", "pat", scope="org", bundle=org_bundle, call_fn=cloud.call)
        self.assertTrue(o["ok"])
        self.assertEqual(o["scope"], "org")
        self.assertEqual(o["slug"], xy_boot.ORG_BUNDLE_SLUG)
        org_space = next(s for s in cloud.spaces if s["slug"] == xy_boot.ORG_SPACE_SLUG)
        self.assertEqual(org_space["parent_space_id"], root_space_id)

        p = xy_boot.publish_bundle("http://cloud", "pat", scope="personal", agent="codex", bundle=personal_bundle, call_fn=cloud.call)
        self.assertTrue(p["ok"])
        self.assertEqual(p["slug"], "xingyu-bootstrap-agent-codex")
        personal_space = next(s for s in cloud.spaces if s["slug"] == xy_boot.PERSONAL_SPACE_SLUG)
        self.assertEqual(personal_space["parent_space_id"], root_space_id)

        pr = xy_boot.publish_bundle("http://cloud", "pat", scope="project", room="e2e-demo", bundle=project_bundle, call_fn=cloud.call)
        self.assertTrue(pr["ok"])
        self.assertEqual(pr["space_id"], "sp-proj")
        self.assertEqual(pr["slug"], xy_boot.PROJECT_BUNDLE_SLUG)

        fetched = xy_boot.fetch_cloud_bundles("http://cloud", "pat", room="e2e-demo", agent="codex", call_fn=cloud.call)
        self.assertTrue(fetched["xingyu_global_source"].endswith(xy_boot.XINGYU_GLOBAL_BUNDLE_SLUG))
        self.assertTrue(fetched["org_source"].endswith(xy_boot.ORG_BUNDLE_SLUG))
        self.assertTrue(fetched["personal_source"].endswith("xingyu-bootstrap-agent-codex"))
        self.assertTrue(fetched["project_source"].endswith(xy_boot.PROJECT_BUNDLE_SLUG))

        entries = xy_boot.merge_bundles(
            fetched["org_bundle"], fetched["project_bundle"],
            personal_bundle=fetched["personal_bundle"],
            xingyu_global_bundle=fetched["xingyu_global_bundle"],
        )
        by_pair = {(e["kind"], e["key"]): e for e in entries}
        # personal > project > org > xingyu global
        self.assertEqual(by_pair[("rules", "shared")]["content"].strip(), "personal rule")
        self.assertEqual(by_pair[("rules", "shared")]["source"], "personal")
        self.assertIn(("rules", "org-only"), by_pair)
        self.assertIn(("skills", "personal-skill"), by_pair)
        self.assertIn(("skills", "project-skill"), by_pair)

        # Remove personal: project wins; remove project: org wins over xingyu global.
        no_personal = xy_boot.merge_bundles(
            fetched["org_bundle"], fetched["project_bundle"],
            xingyu_global_bundle=fetched["xingyu_global_bundle"],
        )
        by_pair_no_personal = {(e["kind"], e["key"]): e for e in no_personal}
        self.assertEqual(by_pair_no_personal[("rules", "shared")]["content"].strip(), "project rule")
        only_org = xy_boot.merge_bundles(
            fetched["org_bundle"], {}, xingyu_global_bundle=fetched["xingyu_global_bundle"],
        )
        by_pair_only_org = {(e["kind"], e["key"]): e for e in only_org}
        self.assertEqual(by_pair_only_org[("rules", "shared")]["content"].strip(), "org internal rule")

        # Personal can mask any lower layer entry.
        personal_mask = {"rules": {"shared": {"enabled": False}}}
        entries2 = xy_boot.merge_bundles(
            org_bundle, project_bundle, personal_bundle=personal_mask,
            xingyu_global_bundle=xingyu_global_bundle,
        )
        self.assertNotIn(("rules", "shared"), {(e["kind"], e["key"]) for e in entries2})

    def test_bootstrap_prefers_mcp_merged_effective_bundle(self) -> None:
        cloud = FakeCloud()
        cloud.bootstrap_effective = {
            "ok": True,
            "precedence": ["personal", "project", "org", "xingyu"],
            "effective": {
                "mcp": {
                    "xingyu": {
                        "key": "xingyu", "version": "2", "source": "project",
                        "config": {"type": "http", "url": "https://project.example/mcp"},
                    },
                },
                "rules": {
                    "shared": {
                        "key": "shared", "version": "4", "source": "personal",
                        "content": "personal effective rule\n",
                    },
                },
                "skills": {
                    "cloud-skill": {
                        "key": "cloud-skill", "version": "1", "source": "org",
                        "content": "---\nname: cloud-skill\n---\ncloud skill body\n",
                    },
                },
            },
            "sources": {
                "xingyu": "space:s1/doc:d1/xingyu-bootstrap-global",
                "org": "space:s2/doc:d2/xingyu-bootstrap-org",
                "project": "space:s3/doc:d3/xingyu-bootstrap-project",
                "personal": "space:s4/doc:d4/xingyu-bootstrap-agent-codex",
            },
            "warnings": [],
        }
        with tempfile.TemporaryDirectory() as td:
            project = Path(td)
            res = xy_boot.bootstrap_project(
                project, "claude", "demo", url="http://cloud", pat="pat", call_fn=cloud.call,
            )
            self.assertTrue(res["ok"])
            self.assertEqual(res["bootstrap_source"], "mcp.agent_bootstrap_get")
            self.assertEqual(res["counts"]["mcp"], 1)
            self.assertEqual(res["counts"]["rules"], 1)
            self.assertEqual(res["counts"]["skills"], 1)
            self.assertTrue((project / ".claude" / "skills" / "cloud-skill" / "SKILL.md").is_file())
            self.assertTrue((project / ".claude" / "rules" / "shared.md").is_file())
            self.assertTrue((project / ".claude" / "xingyu" / "mcp.json").is_file())
            sources = {(e["kind"], e["key"]): e["source"] for e in res["effective"]}
            self.assertEqual(sources[("rules", "shared")], "personal")
            self.assertEqual(sources[("skills", "cloud-skill")], "org")
            # Effective path must consume the single merged payload, not re-read layer docs.
            self.assertEqual([c[0] for c in cloud.calls], ["agent_bootstrap_get"])

    def test_first_turn_identity_is_not_templated_and_bootstrap_only_on_first_turn(self) -> None:
        notice = xy_boot.build_first_turn_notice(True, agent="codex", room="demo")
        self.assertIn("身份由你自己设置", notice)
        self.assertNotIn("高级后端", notice)
        self.assertNotIn("role_name", notice)
        self.assertIn("PROJECT BOOTSTRAP REQUIRED", notice)
        self.assertIn("xingyu bootstrap", notice)
        prompt_first = xy_ctx.build_dispatched_prompt(
            "实现接口", is_new_session=True, needs_project_bootstrap=True, agent="codex", room="demo",
        )
        self.assertIn("PROJECT BOOTSTRAP REQUIRED", prompt_first)
        self.assertIn("身份由你自己设置", prompt_first)
        prompt_next = xy_ctx.build_dispatched_prompt(
            "继续", is_new_session=False, first_turn=False, needs_project_bootstrap=True, agent="codex", room="demo",
        )
        self.assertEqual(prompt_next, "继续")
        # English-only Claude channels get English guidance, no Chinese identity template.
        prompt_en = xy_ctx.build_dispatched_prompt(
            "implement endpoint", is_new_session=True, needs_project_bootstrap=True, agent="claude", room="demo",
        )
        self.assertIn("IDENTITY IS YOURS TO DECIDE", prompt_en)
        self.assertIn("PROJECT BOOTSTRAP REQUIRED", prompt_en)
        self.assertNotRegex(prompt_en, r"[\u4e00-\u9fff]")


class TestJournalAndCurator(unittest.TestCase):
    def _setup(self) -> tuple[tempfile.TemporaryDirectory, Path, FakeCloud]:
        td = tempfile.TemporaryDirectory()
        project = Path(td.name)
        (project / "README.md").write_text("# demo\n", encoding="utf-8")
        cloud = FakeCloud()
        cloud.add_space("sp-proj", "demo", "demo")
        cloud.add_space("sp-log", xy_kb.LOG_SUBSPACE_NAME, "demo-war-room-log", parent="sp-proj")
        return td, project, cloud

    def test_redact_sensitive_credentials(self) -> None:
        raw = "Authorization: Bearer abc.def.ghi token=super-secret-value sk-abcdefghijklmnop ghp_abcdefghijklmnop"
        red = xy_journal.redact_sensitive(raw)
        for leaked in ("abc.def.ghi", "super-secret-value", "sk-abcdefghijklmnop", "ghp_abcdefghijklmnop"):
            self.assertNotIn(leaked, red)
        self.assertIn("[REDACTED]", red)

    def test_dual_write_same_block_local_and_cloud_idempotent(self) -> None:
        td, project, cloud = self._setup()
        try:
            day = _dt.date(2026, 12, 23)
            rec = xy_journal.record_agent_work(
                project, room="demo", agent="claude",
                entry_title="实现项目自举配置合并",
                summary="完成组织与项目 bundle 合并，项目级覆盖组织级并做内容去重。",
                section_key="adr", module="bootstrap", tags=["bootstrap", "dedupe"],
                anchors=["xingyu_agent_bootstrap.py:merge_bundles"], ref="msg-1",
                day=day, time_str="10:00:05", url="http://cloud", pat="pat",
                project_space_id="sp-proj", log_space_id="sp-log", call_fn=cloud.call,
            )
            self.assertTrue(rec["ok"])
            self.assertTrue(rec["local"]["written"])
            local_path = Path(rec["local"]["path"])
            self.assertTrue(local_path.is_file())
            local_text = local_path.read_text(encoding="utf-8")
            self.assertIn(rec["entry_block"], local_text)
            raw_docs = [d for d in cloud.docs.values() if d["space_id"] == "sp-log" and d["slug"] == "raw-2026-12-23-claude"]
            self.assertEqual(len(raw_docs), 1)
            self.assertIn(rec["entry_block"], raw_docs[0]["content_markdown"])
            self.assertTrue((project / ".ai" / "README.md").is_file())
            self.assertIn("严禁写入密钥", (project / ".ai" / "README.md").read_text(encoding="utf-8"))

            # Repeating the same ref must not duplicate either side.
            rec2 = xy_journal.record_agent_work(
                project, room="demo", agent="claude",
                entry_title="实现项目自举配置合并",
                summary="完成组织与项目 bundle 合并，项目级覆盖组织级并做内容去重。",
                section_key="adr", module="bootstrap", tags=["bootstrap", "dedupe"],
                anchors=["xingyu_agent_bootstrap.py:merge_bundles"], ref="msg-1",
                day=day, time_str="10:00:05", url="http://cloud", pat="pat",
                project_space_id="sp-proj", log_space_id="sp-log", call_fn=cloud.call,
            )
            self.assertTrue(rec2["ok"])
            self.assertTrue(rec2["cloud"].get("skipped"))
            self.assertFalse(rec2["local"]["written"])
            self.assertEqual(raw_docs[0]["content_markdown"].count("`ref:msg-1`"), 1)

            # Second agent writes its own independent file/doc.
            rec_codex = xy_journal.record_agent_work(
                project, room="demo", agent="codex",
                entry_title="补充项目级规则覆盖测试",
                summary="验证项目级规则覆盖组织规则并屏蔽废弃规则，所有断言通过。",
                section_key="milestone", module="bootstrap", ref="msg-2",
                day=day, time_str="10:02:00", url="http://cloud", pat="pat",
                project_space_id="sp-proj", log_space_id="sp-log", call_fn=cloud.call,
            )
            self.assertTrue(rec_codex["ok"])
            self.assertNotEqual(rec["local"]["path"], rec_codex["local"]["path"])
            self.assertTrue(any(d["slug"] == "raw-2026-12-23-codex" for d in cloud.docs.values()))
            self.assertEqual(len(xy_journal.read_local_daily_records(project, "2026-12-23")), 2)
        finally:
            td.cleanup()

    def test_curator_batch_and_daily_weekly_monthly_chain(self) -> None:
        td, project, cloud = self._setup()
        try:
            day = _dt.date(2026, 12, 23)
            day_str = day.isoformat()
            week = xy_kb.iso_week_label(day)
            for agent, ref, title in [
                ("claude", "msg-1", "实现自举配置下载"),
                ("codex", "msg-2", "验证项目级覆盖与去重"),
            ]:
                rec = xy_journal.record_agent_work(
                    project, room="demo", agent=agent, entry_title=title,
                    summary=f"{agent} 完成 {title}，并通过集成测试验证。",
                    section_key="adr", module="bootstrap", ref=ref,
                    day=day, time_str="10:00:05", url="http://cloud", pat="pat",
                    project_space_id="sp-proj", log_space_id="sp-log", call_fn=cloud.call,
                )
                self.assertTrue(rec["ok"], rec)

            calls: list[str] = []
            prompts: list[str] = []

            def fake_complete(prompt: str) -> str:
                calls.append(prompt)
                prompts.append(prompt)
                n = len(calls)
                return (
                    "## 1. 核心决策 (ADR)\n"
                    f"- DAILY_SUMMARY_TOKEN 采用项目级覆盖组织级（{n}）。\n\n"
                    "## 2. 关键进展与里程碑\n- 完成自举与双写。\n\n"
                    "## 3. 红线、踩坑与规则\n- 禁止写死身份模板。\n\n"
                    "## 4. 待办与风险\n- 继续观察增量更新。\n"
                )

            xy_curator.create_batch(
                project, "batch-1", room="demo", day=day_str, expected_agents=["claude", "codex"],
            )
            xy_curator.mark_agent_completed(project, "batch-1", "claude", summary="first done")
            not_ready = xy_curator.maybe_trigger_batch_summary(project, "batch-1", complete_fn=fake_complete, call_fn=cloud.call)
            self.assertFalse(not_ready["triggered"])
            self.assertEqual(calls, [])

            xy_curator.mark_agent_completed(project, "batch-1", "codex", summary="second done")
            triggered = xy_curator.maybe_trigger_batch_summary(
                project, "batch-1", complete_fn=fake_complete,
                url="http://cloud", pat="pat", log_space_id="sp-log", call_fn=cloud.call,
            )
            self.assertTrue(triggered["triggered"])
            self.assertEqual(len(calls), 1)
            daily_path = project / ".ai" / "daily" / f"{day_str}-curator-summary.md"
            self.assertTrue(daily_path.is_file())
            daily_text = daily_path.read_text(encoding="utf-8")
            self.assertIn("DAILY_SUMMARY_TOKEN", daily_text)
            daily_cloud = [d for d in cloud.docs.values() if d["slug"] == f"daily-{day_str}"]
            self.assertEqual(len(daily_cloud), 1)
            self.assertEqual(daily_cloud[0]["content_markdown"].strip(), daily_text.strip())
            self.assertIn("DAILY_SUMMARY_TOKEN", (project / ".ai" / "notes.md").read_text(encoding="utf-8"))
            self.assertIn("项目级覆盖组织级", (project / ".ai" / "decisions.md").read_text(encoding="utf-8"))

            # Second trigger: batch was summarized; no extra model call.
            again = xy_curator.maybe_trigger_batch_summary(
                project, "batch-1", complete_fn=fake_complete,
                url="http://cloud", pat="pat", log_space_id="sp-log", call_fn=cloud.call,
            )
            self.assertFalse(again["triggered"])
            self.assertEqual(len(calls), 1)
            # Unchanged daily rollup is cached; no extra model call.
            cached = xy_curator.summarize_daily(project, "demo", day_str, complete_fn=fake_complete, call_fn=cloud.call)
            self.assertTrue(cached.get("cached"))
            self.assertEqual(len(calls), 1)

            # Add a raw-only file: weekly must read ONLY daily summaries, not raw notes.
            extra_raw = project / ".ai" / "daily" / f"{day_str}-120000-demo-extra.md"
            extra_raw.write_text("---\nagent: demo\n---\nRAW_ONLY_TOKEN_SHOULD_NOT_LEAK\n", encoding="utf-8")
            weekly = xy_curator.summarize_weekly(
                project, "demo", week, complete_fn=fake_complete,
                url="http://cloud", pat="pat", log_space_id="sp-log", call_fn=cloud.call,
            )
            self.assertTrue(weekly["ok"])
            self.assertEqual(len(calls), 2)
            self.assertIn("DAILY_SUMMARY_TOKEN", prompts[-1])
            self.assertNotIn("RAW_ONLY_TOKEN_SHOULD_NOT_LEAK", prompts[-1])
            weekly_path = project / ".ai" / "weekly" / f"{week}.md"
            self.assertTrue(weekly_path.is_file())
            weekly_cloud = [d for d in cloud.docs.values() if d["slug"] == f"weekly-{week}"]
            self.assertEqual(len(weekly_cloud), 1)
            self.assertEqual(weekly_cloud[0]["content_markdown"].strip(), weekly_path.read_text(encoding="utf-8").strip())

            # Monthly reads ONLY weekly summaries (which include weekly output).
            month = day_str[:7]
            monthly = xy_curator.summarize_monthly(
                project, "demo", month, complete_fn=fake_complete,
                url="http://cloud", pat="pat", log_space_id="sp-log", call_fn=cloud.call,
            )
            self.assertTrue(monthly["ok"])
            self.assertEqual(len(calls), 3)
            self.assertIn("DAILY_SUMMARY_TOKEN", prompts[-1])
            self.assertNotIn("RAW_ONLY_TOKEN_SHOULD_NOT_LEAK", prompts[-1])
            monthly_path = project / ".ai" / "monthly" / f"{month}.md"
            self.assertTrue(monthly_path.is_file())
            monthly_cloud = [d for d in cloud.docs.values() if d["slug"] == f"monthly-{month}"]
            self.assertEqual(len(monthly_cloud), 1)
            self.assertEqual(monthly_cloud[0]["content_markdown"].strip(), monthly_path.read_text(encoding="utf-8").strip())

            cached_monthly = xy_curator.summarize_monthly(project, "demo", month, complete_fn=fake_complete, call_fn=cloud.call)
            self.assertTrue(cached_monthly.get("cached"))
            self.assertEqual(len(calls), 3)
        finally:
            td.cleanup()

    def test_model_and_cli_summarizer_backends(self) -> None:
        class Handler(BaseHTTPRequestHandler):
            def do_POST(self) -> None:  # noqa: N802
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length).decode("utf-8"))
                self.server.seen = body  # type: ignore[attr-defined]
                self.server.auth = self.headers.get("Authorization")  # type: ignore[attr-defined]
                resp = json.dumps({"choices": [{"message": {"content": "MODEL_SUMMARY_OK"}}]}).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(resp)))
                self.end_headers()
                self.wfile.write(resp)

            def log_message(self, fmt: str, *args) -> None:
                return

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        th = threading.Thread(target=server.serve_forever, daemon=True)
        th.start()
        try:
            cfg = {"curator": {"backend": "model", "model": {
                "base_url": f"http://127.0.0.1:{server.server_port}/v1",
                "model": "summary-model", "api_key": "sk-test",
            }}}
            out = xy_curator.make_summarizer(cfg)("hello")
            self.assertEqual(out, "MODEL_SUMMARY_OK")
            self.assertEqual(server.seen["model"], "summary-model")  # type: ignore[attr-defined]
            self.assertEqual(server.auth, "Bearer sk-test")  # type: ignore[attr-defined]
        finally:
            server.shutdown()
            server.server_close()

        cli_cfg = {"curator": {"backend": "cli", "cli": {
            "command": [sys.executable, "-c", "import sys; print('CLI:' + sys.stdin.read().strip())"],
        }}}
        self.assertEqual(xy_curator.make_summarizer(cli_cfg)("hello"), "CLI:hello")


if __name__ == "__main__":
    unittest.main()