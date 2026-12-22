#!/usr/bin/env python3
"""
XINGYU Event-Driven Multi-Round Orchestrator with Anti-Loop Hard Guards (xingyu_orchestrator.py)

Runs a bounded multi-round War Room pipeline:
  impl/fix (@author) -> cross-model review (@reviewer) -> [fix loop if needed] -> optional merge & curator rollup

4 Hard Anti-Loop Circuit Breakers (never relies on LLM self-restraint):
  1. Max Rounds Guard (`max_rounds`, default 3): hard ceiling before escalating `[NEED_DECISION]` to human.
  2. Stagnation Guard: halts immediately if two consecutive rounds produce the same `diff_sha`
     or repeat the same failing test/error signature (`stagnation_limit`, default 2).
  3. Severity Lock (`round >= 2`): follow-up reviews are strictly locked to verifying prior P0/P1 blockers
     and forbidden from rejecting on new style/naming nitpicks.
  4. Total Duration Budget (`max_duration_sec`, default 600s): hard time circuit breaker.
"""

from __future__ import annotations

import hashlib
import json
import subprocess
import sys
import time
import uuid
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Callable

SCRIPTS_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPTS_DIR))

import xingyu_knowledge as xy_kb  # noqa: E402
import xingyu_merge_gate as xy_mg  # noqa: E402
import xingyu_relay as xy_relay  # noqa: E402


@dataclass
class GuardConfig:
    max_rounds: int = 3
    max_duration_sec: int = 600
    stagnation_limit: int = 2


@dataclass
class ChainState:
    chain_id: str
    room: str
    session: str
    author_agent: str
    reviewer_agent: str
    branch: str
    started_at: float
    round_num: int = 0
    last_diff_sha: str = ""
    same_diff_streak: int = 0
    last_error_sig: str = ""
    same_error_streak: int = 0
    prior_blockers: str = ""
    status: str = "RUNNING"  # RUNNING | APPROVED | ESCALATED | FAILED
    escalation_reason: str = ""
    history: list[dict[str, Any]] = field(default_factory=list)


def compute_diff_sha(repo_dir: Path, base_ref: str, branch: str) -> str:
    """Return stable SHA-256 of git diff between base_ref and branch for stagnation detection."""
    proc = subprocess.run(
        ["git", "diff", f"{base_ref}...{branch}"],
        cwd=str(repo_dir),
        stdin=subprocess.DEVNULL,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=15,
    )
    return hashlib.sha256((proc.stdout or "").encode("utf-8", "replace")).hexdigest()[:16]


def compute_error_signature(text: str) -> str:
    """Normalize an error/review failure tail into a compact fingerprint to detect repeating errors."""
    lines = [ln.strip() for ln in (text or "").splitlines() if ln.strip()]
    if not lines:
        return ""
    sample = "\n".join(lines[-8:]).lower()
    return hashlib.sha256(sample.encode("utf-8", "replace")).hexdigest()[:16]


def evaluate_loop_guards(
    state: ChainState,
    guards: GuardConfig,
    *,
    current_diff_sha: str,
    current_error_sig: str,
    now_ts: float,
) -> tuple[bool, str]:
    """
    Evaluate all 4 anti-loop guards after a rejected review or failed round.
    Returns (should_escalate, reason).
    """
    elapsed = now_ts - state.started_at
    if elapsed >= guards.max_duration_sec:
        return True, f"总耗时达到预算上限 ({int(elapsed)}s >= {guards.max_duration_sec}s)"

    if state.round_num >= guards.max_rounds:
        return True, f"已达到最大自动协商轮次上限 (round {state.round_num}/{guards.max_rounds})"

    if current_diff_sha and current_diff_sha == state.last_diff_sha:
        state.same_diff_streak += 1
    else:
        state.same_diff_streak = 0
    state.last_diff_sha = current_diff_sha

    if state.same_diff_streak >= max(1, guards.stagnation_limit - 1):
        return True, f"连续两轮代码 Diff 未发生实质变化 (diff_sha={current_diff_sha})，疑似原地打转"

    if current_error_sig and current_error_sig == state.last_error_sig:
        state.same_error_streak += 1
    else:
        state.same_error_streak = 0
    state.last_error_sig = current_error_sig

    if state.same_error_streak >= max(1, guards.stagnation_limit - 1):
        return True, f"相同测试/审查失败签名连续复现 (err_sig={current_error_sig})，需人工定位"

    return False, ""


def build_review_prompt_with_severity_lock(
    *,
    branch: str,
    base_ref: str,
    round_num: int,
    test_result: dict[str, Any],
    diff_stat: str,
    diff_body: str,
    prior_blockers: str = "",
) -> str:
    """
    Build cross-model review prompt with Severity Lock:
      - Round 1: report only concrete P0/P1 blockers (bugs, race/security issues, failing tests).
      - Round 2+: STRICTLY verify whether prior P0/P1 blockers are resolved; forbidden from adding new nitpicks.
    """
    lock_clause = (
        f"SEVERITY LOCK (Round {round_num} Re-Review):\n"
        f"- You MUST ONLY verify whether the previous P0/P1 blockers below are fixed and tests pass.\n"
        f"- You are FORBIDDEN from rejecting on new style, naming, or non-blocking nitpicks.\n"
        f"- Previous blockers:\n{prior_blockers.strip()[:1200]}\n"
        if round_num >= 2 and prior_blockers.strip()
        else (
            "SEVERITY POLICY (Round 1):\n"
            "- Only reject for concrete P0/P1 blockers: broken builds/tests, data corruption, race/security bugs, or contract violations.\n"
            "- Do NOT reject for style preferences or minor refactors.\n"
        )
    )
    return (
        f"[XINGYU CROSS-MODEL CODE REVIEW — READ-ONLY | Round {round_num}]\n"
        f"Branch: {branch} (against {base_ref})\n"
        f"Test status: {json.dumps(test_result, ensure_ascii=False)}\n"
        f"Diff stat:\n{diff_stat or '(empty)'}\n\n"
        f"Diff:\n```diff\n{diff_body or '(no diff)'}\n```\n\n"
        f"{lock_clause}\n"
        f"Output format:\n"
        f"1. Line 1 MUST be `VERDICT: APPROVE` or `VERDICT: REQUEST_CHANGES`.\n"
        f"2. If REQUEST_CHANGES, list <= 5 concrete P0/P1 blockers with file:line references."
    )


def build_fix_prompt(original_task: str, round_num: int, review_feedback: str, test_tail: str = "") -> str:
    extra_test = f"\n\n[Failing Test Output]\n{test_tail.strip()[-900:]}" if test_tail.strip() else ""
    return (
        f"[XINGYU AUTO-FIX — Round {round_num}]\n"
        f"Original task: {original_task.strip()}\n\n"
        f"[Reviewer P0/P1 Blockers to Fix]\n{review_feedback.strip()[:1500]}{extra_test}\n\n"
        f"Instructions:\n"
        f"- Fix ONLY the listed P0/P1 blockers and ensure tests pass.\n"
        f"- Commit your fix on the current worktree branch.\n"
        f"- If a blocker requires an ambiguous business decision, stop and output `[NEED_DECISION]`."
    )


def run_bounded_pipeline(
    *,
    url: str,
    pat: str,
    room: str,
    repo_dir: Path,
    author_agent: str,
    task_body: str,
    session_name: str = "pipeline",
    base_ref: str = "main",
    reviewer_agent: str = "",
    author_model: str = "",
    test_cmd: str = "",
    guards: GuardConfig | None = None,
    auto_merge: bool = False,
    auto_curate: bool = False,
    curator_agent: str = "codex",
    node_id: str = "",
    timeout_sec: int = 0,
    # Injectable hooks for deterministic unit testing
    invoke_author_fn: Callable[..., dict[str, Any]] | None = None,
    review_fn: Callable[..., dict[str, Any]] | None = None,
    diff_sha_fn: Callable[[Path, str, str], str] = compute_diff_sha,
    merge_fn: Callable[..., dict[str, Any]] = xy_mg.squash_merge_branch,
    post_fn: Callable[[str, str, str, dict[str, Any]], dict[str, Any]] = xy_kb.mcp_call,
    now_fn: Callable[[], float] = time.time,
) -> dict[str, Any]:
    """
    Execute a bounded, anti-loop multi-round pipeline:
      Round 1..max_rounds: author implements/fixes -> cross-model review (+ optional tests)
      On APPROVE -> optional squash-merge + optional isolated curator dispatch
      On Guard Trip -> escalate `[NEED_DECISION]` card to War Room and halt cleanly
    """
    cfg_guards = guards or GuardConfig()
    chosen_reviewer, same_family = xy_mg.pick_cross_reviewer(
        f"agent/{room}/{session_name}/{author_agent}", reviewer_agent
    )
    work_dir, branch = xy_relay.ensure_worktree(repo_dir, room, session_name, author_agent)
    chain = ChainState(
        chain_id=f"chain-{uuid.uuid4().hex[:8]}",
        room=room,
        session=session_name,
        author_agent=author_agent,
        reviewer_agent=chosen_reviewer,
        branch=branch,
        started_at=now_fn(),
    )

    def _default_invoke(prompt: str) -> dict[str, Any]:
        return xy_relay.invoke_native_agent(
            url, pat, author_agent, room, session_name, author_model, prompt,
            work_dir, repo_dir, timeout_sec, safe=False, enforce_lease_hook=True,
        )

    def _default_review(round_num: int, prior_blockers: str) -> dict[str, Any]:
        # Run tests if provided + cross-model read-only diff review with Severity Lock
        diff_stat = xy_mg._git(repo_dir, "diff", "--stat", f"{base_ref}...{branch}").stdout.strip()
        diff_full = xy_mg._git(repo_dir, "diff", f"{base_ref}...{branch}").stdout
        test_res: dict[str, Any] = {"ran": False, "ok": True, "tail": ""}
        if test_cmd.strip():
            tp = subprocess.run(
                test_cmd, cwd=str(work_dir), shell=True, stdin=subprocess.DEVNULL,
                capture_output=True, text=True, encoding="utf-8", errors="replace",
                timeout=(timeout_sec if timeout_sec > 0 else None),
            )
            comb = ((tp.stdout or "") + "\n" + (tp.stderr or "")).strip()
            test_res = {"ran": True, "ok": tp.returncode == 0, "exit_code": tp.returncode, "tail": comb[-1200:]}
        if xy_relay.is_human_only_agent(chosen_reviewer):
            rv_prompt = xy_mg.build_human_code_review_prompt(base_ref, diff_full[:12000])
        else:
            rv_prompt = build_review_prompt_with_severity_lock(
                branch=branch, base_ref=base_ref, round_num=round_num,
                test_result=test_res, diff_stat=diff_stat, diff_body=diff_full[:12000],
                prior_blockers=prior_blockers,
            )
        cmd = xy_relay.build_official_cli_cmd(chosen_reviewer, rv_prompt, None, "", timeout_sec, safe=True, auto_approve=False)
        env = os.environ.copy()
        env.pop("SSLKEYLOGFILE", None)
        use_stdin = xy_relay.uses_stdin_prompt(chosen_reviewer, rv_prompt)
        proc = subprocess.run(
            cmd,
            cwd=str(repo_dir),
            env=env,
            input=rv_prompt if use_stdin else None,
            stdin=None if use_stdin else subprocess.DEVNULL,
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=(timeout_sec + 20 if timeout_sec > 0 else None),
        )
        rv_text, _ = xy_relay.parse_cli_json_output(proc.stdout or "")
        if xy_relay.is_human_only_agent(chosen_reviewer):
            approved = proc.returncode == 0 and xy_mg.is_human_review_approved(rv_text) and test_res["ok"]
        else:
            approved = "VERDICT: APPROVE" in rv_text.upper() and test_res["ok"]
        return {
            "approved": approved,
            "reviewer": chosen_reviewer,
            "same_family_fallback": same_family,
            "test_result": test_res,
            "review": rv_text.strip(),
        }

    author_runner = invoke_author_fn or (lambda prompt, round_num: _default_invoke(prompt))
    review_runner = review_fn or (lambda round_num, prior_blockers: _default_review(round_num, prior_blockers))

    next_prompt = task_body
    while True:
        chain.round_num += 1
        author_res = author_runner(next_prompt, chain.round_num)
        author_text = str(author_res.get("text") or author_res.get("error") or "")

        # Author itself requested human decision
        if "[NEED_DECISION]" in author_text:
            chain.status = "ESCALATED"
            chain.escalation_reason = "author requested [NEED_DECISION]"
            if url and pat:
                post_fn(url, pat, "room_post", {
                    "room": room,
                    "session": session_name,
                    "from_agent": author_agent,
                    "to_agent": "human",
                    "kind": "question",
                    "body": f"[{chain.chain_id} | round={chain.round_num}] {author_text[:1300]}",
                })
            break

        rev = review_runner(chain.round_num, chain.prior_blockers)
        test_res = rev.get("test_result") or {"ok": True, "tail": ""}
        approved = bool(rev.get("approved")) and bool(test_res.get("ok", True))
        diff_sha = diff_sha_fn(repo_dir, base_ref, branch)
        err_sig = "" if approved else compute_error_signature(
            (test_res.get("tail") or "") + "\n" + (rev.get("review") or "")
        )

        chain.history.append({
            "round": chain.round_num,
            "author_ok": bool(author_res.get("ok", True)),
            "approved": approved,
            "diff_sha": diff_sha,
            "error_sig": err_sig,
            "review_excerpt": str(rev.get("review") or "")[:300],
        })

        if approved:
            chain.status = "APPROVED"
            break

        should_escalate, reason = evaluate_loop_guards(
            chain, cfg_guards,
            current_diff_sha=diff_sha,
            current_error_sig=err_sig,
            now_ts=now_fn(),
        )
        if should_escalate:
            chain.status = "ESCALATED"
            chain.escalation_reason = reason
            if url and pat:
                post_fn(url, pat, "room_post", {
                    "room": room,
                    "session": session_name,
                    "from_agent": "orchestrator",
                    "to_agent": "human",
                    "kind": "question",
                    "body": (
                        f"[NEED_DECISION] 多轮调度触发防死循环熔断 ({chain.chain_id})\n"
                        f"原因：{reason}\n"
                        f"分支：`{branch}` | 作者：`@{author_agent}` | 评审：`@{chosen_reviewer}`\n"
                        f"最近评审意见：\n{str(rev.get('review') or '')[:800]}\n"
                        f"Options:\n1. 人工介入修改或直接合流\n2. 放宽要求并人工确认通过"
                    ),
                })
            break

        chain.prior_blockers = str(rev.get("review") or "")
        next_prompt = build_fix_prompt(task_body, chain.round_num + 1, chain.prior_blockers, str(test_res.get("tail") or ""))

    out: dict[str, Any] = {
        "ok": chain.status == "APPROVED",
        "chain_id": chain.chain_id,
        "status": chain.status,
        "rounds_executed": chain.round_num,
        "branch": branch,
        "author": author_agent,
        "reviewer": chosen_reviewer,
        "escalation_reason": chain.escalation_reason,
        "history": chain.history,
    }

    if chain.status == "APPROVED" and auto_merge:
        out["merge"] = merge_fn(repo_dir, branch, target=base_ref, commit_msg=f"feat(pipeline): {chain.chain_id} ({author_agent} reviewed by {chosen_reviewer})", prune=True)
        if out["merge"].get("ok") and auto_curate and url and pat:
            try:
                post_fn(url, pat, "room_post", {
                    "room": room,
                    "from_agent": "orchestrator",
                    "to_agent": curator_agent,
                    "kind": "dispatch",
                    "session": "curator",
                    "session_title": f"{room} 知识整理员",
                    "target_node": node_id,
                    "body": f"[Auto-Curate Triggered by {chain.chain_id}] Branch `{branch}` merged into `{base_ref}`. Please run `xingyu.py daily` and `xingyu.py weekly` for `{room}`.",
                })
                out["curator_dispatched"] = True
            except Exception as exc:
                out["curator_dispatch_error"] = str(exc)

    return out


def detect_file_ownership_overlaps(streams: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Static pre-flight collision check: ensure parallel streams do not claim overlapping file paths."""
    owner_map: dict[str, str] = {}
    overlaps: list[dict[str, Any]] = []
    for st in streams:
        sname = str(st.get("name") or st.get("session") or st.get("agent") or "stream")
        for f in st.get("files") or []:
            norm = str(f).strip().replace("\\", "/").lstrip("./").lower()
            if not norm:
                continue
            if norm in owner_map and owner_map[norm] != sname:
                overlaps.append({"file": norm, "streams": [owner_map[norm], sname]})
            else:
                owner_map[norm] = sname
    return overlaps


def run_parallel_workstreams(
    *,
    url: str,
    pat: str,
    room: str,
    repo_dir: Path,
    spec: dict[str, Any],
    base_ref: str = "main",
    test_cmd: str = "",
    auto_merge: bool = False,
    auto_curate: bool = False,
    curator_agent: str = "codex",
    node_id: str = "",
    default_models: dict[str, str] | None = None,
    timeout_sec: int = 0,
    # Injectable hooks for deterministic unit testing
    invoke_stream_fn: Callable[[dict[str, Any], Path, str], dict[str, Any]] | None = None,
    merge_fn: Callable[..., dict[str, Any]] = xy_mg.squash_merge_branch,
    post_fn: Callable[[str, str, str, dict[str, Any]], dict[str, Any]] = xy_kb.mcp_call,
    test_runner_fn: Callable[[str, Path], dict[str, Any]] | None = None,
) -> dict[str, Any]:
    """
    Declarative multi-agent parallel orchestrator (`xingyu.py parallel`):
      1. Static pre-flight check rejects overlapping `files[]` ownership across streams.
      2. Posts shared `contract` as a War Room `decision` (if configured).
      3. Launches all streams concurrently in isolated git worktrees.
      4. Optionally squash-merges all succeeded branches into `base_ref`, runs unified `test_cmd`,
         and dispatches an isolated `session="curator"` rollup.
    """
    import concurrent.futures

    streams = spec.get("streams") or []
    if not isinstance(streams, list) or not streams:
        return {"ok": False, "error": "spec must contain a non-empty `streams` array"}

    overlaps = detect_file_ownership_overlaps(streams)
    if overlaps:
        return {
            "ok": False,
            "error": "overlapping file ownership detected across parallel streams; split files or run sequentially",
            "overlaps": overlaps,
        }

    run_id = f"par-{uuid.uuid4().hex[:8]}"
    contract = str(spec.get("contract") or "").strip()
    if contract and url and pat:
        try:
            post_fn(url, pat, "room_post", {
                "room": room,
                "from_agent": "orchestrator",
                "kind": "decision",
                "body": f"[Parallel Contract | {run_id}]\n{contract[:1400]}",
            })
        except Exception:
            pass

    models_map = default_models or {}

    def _run_one(st: dict[str, Any]) -> dict[str, Any]:
        agent = str(st.get("agent") or "").strip().lower()
        session = str(st.get("session") or st.get("name") or agent or "stream").strip()
        model = str(st.get("model") or models_map.get(agent) or "").strip()
        task = str(st.get("task") or "").strip()
        files = [str(f) for f in (st.get("files") or [])]
        work_dir, branch = xy_relay.ensure_worktree(repo_dir, room, session, agent)
        full_prompt = task
        if contract:
            full_prompt = f"[SHARED CONTRACT]\n{contract}\n\n[OWNED FILES: {', '.join(files) or '(specified in task)'}]\n\n[TASK]\n{task}"
        if invoke_stream_fn is not None:
            res = invoke_stream_fn({**st, "prompt": full_prompt, "agent": agent, "session": session, "model": model}, work_dir, branch)
        else:
            handoff_id = ""
            if url and pat:
                try:
                    hres = post_fn(url, pat, "room_post", {
                        "room": room,
                        "session": session,
                        "from_agent": "orchestrator",
                        "to_agent": agent,
                        "kind": "handoff",
                        "model": model,
                        "target_node": node_id,
                        "body": f"[Parallel Stream | {run_id}] @{agent} 正在隔离工作区实施：{', '.join(files) or session}",
                    })
                    handoff_id = str((hres or {}).get("message_id") or "")
                except Exception:
                    handoff_id = ""
            res = xy_relay.invoke_native_agent(
                url, pat, agent, room, session, model, full_prompt,
                work_dir, repo_dir, timeout_sec, safe=False, enforce_lease_hook=True,
                stream_target_id=handoff_id, node_id=node_id,
            )
        return {
            "name": str(st.get("name") or session),
            "agent": agent,
            "session": session,
            "branch": branch,
            "ok": bool(res.get("ok")),
            "text": str(res.get("text") or res.get("error") or "")[:400],
        }

    results: list[dict[str, Any]] = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=max(1, min(len(streams), 6))) as pool:
        futs = [pool.submit(_run_one, st) for st in streams]
        for f in futs:
            results.append(f.result())

    all_ok = all(r["ok"] for r in results)
    merges: list[dict[str, Any]] = []
    merge_ok = True
    if all_ok and auto_merge:
        for r in results:
            mr = merge_fn(
                repo_dir,
                r["branch"],
                target=base_ref,
                commit_msg=f"feat({r['name']}): parallel stream {run_id} (@{r['agent']})",
                prune=True,
            )
            merges.append({"stream": r["name"], "branch": r["branch"], **mr})
            if not mr.get("ok"):
                merge_ok = False
                break

    test_res: dict[str, Any] = {"ran": False, "ok": True, "tail": ""}
    if all_ok and merge_ok and test_cmd.strip():
        if test_runner_fn is not None:
            test_res = test_runner_fn(test_cmd, repo_dir)
        else:
            tp = subprocess.run(
                test_cmd, cwd=str(repo_dir), shell=True, stdin=subprocess.DEVNULL,
                capture_output=True, text=True, encoding="utf-8", errors="replace",
                timeout=(timeout_sec if timeout_sec > 0 else None),
            )
            comb = ((tp.stdout or "") + "\n" + (tp.stderr or "")).strip()
            test_res = {"ran": True, "ok": tp.returncode == 0, "exit_code": tp.returncode, "tail": comb[-1200:]}

    curator_dispatched = False
    if all_ok and merge_ok and test_res.get("ok", True) and auto_curate and url and pat:
        try:
            agents_str = ", ".join(r["agent"] for r in results)
            post_fn(url, pat, "room_post", {
                "room": room,
                "from_agent": "orchestrator",
                "to_agent": curator_agent,
                "kind": "dispatch",
                "session": "curator",
                "session_title": f"{room} 知识整理员",
                "target_node": node_id,
                "body": f"[Auto-Curate Triggered by {run_id}] Parallel streams ({agents_str}) merged & tested. Run `xingyu.py daily` and `xingyu.py weekly` for `{room}`.",
            })
            curator_dispatched = True
        except Exception:
            pass

    return {
        "ok": all_ok and merge_ok and bool(test_res.get("ok", True)),
        "run_id": run_id,
        "streams": results,
        "merges": merges,
        "test_result": test_res,
        "curator_dispatched": curator_dispatched,
    }


def parse_participant_spec(
    raw: str | dict[str, Any],
    *,
    default_models: dict[str, str] | None = None,
) -> dict[str, str]:
    """
    解析圆桌讨论参与者规格，支持字典或紧凑字符串语法：
      - `codex`
      - `codex:gpt-6.3-astra@high`
      - `agy:gemini-4-carbon-high`
      - `agy-pro=agy:gemini-pro-orchestrator@high`（显式指定房间内发送者别名）
    """
    models_map = default_models or {}
    if isinstance(raw, dict):
        agent = str(raw.get("agent") or "").strip().lower()
        if not agent:
            raise ValueError("participant dict requires non-empty `agent`")
        custom_label = str(raw.get("label") or "").strip()
        raw_model = str(raw.get("model") or models_map.get(agent) or "").strip()
        raw_effort = str(raw.get("effort") or "").strip()
    else:
        token = str(raw or "").strip()
        if not token:
            raise ValueError("participant spec cannot be empty")
        custom_label = ""
        if "=" in token and (":" not in token or token.index("=") < token.index(":")):
            custom_label, token = token.split("=", 1)
            custom_label = custom_label.strip()
            token = token.strip()
        if ":" in token:
            agent_part, model_part = token.split(":", 1)
            agent = agent_part.strip().lower()
            raw_model = model_part.strip()
        else:
            agent = token.strip().lower()
            raw_model = str(models_map.get(agent) or "").strip()
        if not agent:
            raise ValueError(f"invalid participant spec: {raw!r}")
        raw_effort = ""

    clean_model, clean_effort = xy_relay.parse_model_and_effort(raw_model, raw_effort)
    display_model = xy_relay.format_model_with_effort(clean_model, clean_effort)
    return {
        "agent": agent,
        "label": custom_label,
        "model": clean_model,
        "effort": clean_effort,
        "display_model": display_model,
        "model_field": display_model if (clean_model or clean_effort) else "",
    }


def normalize_roundtable_participants(
    participants: list[str | dict[str, Any]],
    *,
    session_name: str,
    default_models: dict[str, str] | None = None,
) -> list[dict[str, Any]]:
    """
    规范化参与者清单；当同一本地 CLI 承载多个不同模型（如两个 `agy` 模型同台讨论）时，
    自动拆分独立本地会话槽位与房间发送者标识，防止会话互相覆盖或串线。
    """
    parsed = [parse_participant_spec(item, default_models=default_models) for item in participants]
    agent_counts: dict[str, int] = {}
    for p in parsed:
        agent_counts[p["agent"]] = agent_counts.get(p["agent"], 0) + 1

    roster: list[dict[str, Any]] = []
    seen_senders: set[str] = set()
    for idx, p in enumerate(parsed):
        agent = p["agent"]
        multi_same_cli = agent_counts[agent] > 1
        if p["label"]:
            sender = p["label"]
        elif multi_same_cli:
            suffix = xy_relay.sanitize_slug(p["model"] or p["effort"] or str(idx + 1))[:24]
            sender = f"{agent}-{suffix}"
        else:
            sender = agent

        base_sender = sender
        dup_idx = 2
        while sender.lower() in seen_senders:
            sender = f"{base_sender}-{dup_idx}"
            dup_idx += 1
        seen_senders.add(sender.lower())

        cli_session = (
            f"{session_name}-{xy_relay.sanitize_slug(sender)}"
            if (multi_same_cli or p["label"])
            else session_name
        )
        roster.append({
            **p,
            "index": idx,
            "sender": sender,
            "cli_session": cli_session,
        })
    return roster


def build_roundtable_prompt(
    *,
    room: str,
    topic: str,
    round_label: str,
    participant: dict[str, Any],
    roster_summary: str,
    prior_context: str = "",
) -> str:
    """构造只读圆桌讨论提示词；对 claude-us 仅返回真人自然提问原文，不注入任何系统前缀或契约。"""
    clean_topic = topic.strip()
    clean_prior = prior_context.strip()
    agent_name = str(participant.get("agent") or "")
    if xy_relay.is_human_only_agent(agent_name):
        return f"{clean_prior}\n\n{clean_topic}" if clean_prior else clean_topic
    summary_heading = "# Summary" if xy_relay.is_english_only_agent(agent_name) else "# 结论摘要"
    ctx_block = (
        f"\n[PRIOR ROUND / SHARED CONTEXT]\n{clean_prior}\n"
        if clean_prior
        else ""
    )
    tool_contract = (
        f"3. Prioritize local read-only file/search tools and web search whenever verification or prior context helps; "
        f"do NOT call MCP `use_tool` or `room_post` (the orchestrator already posts kickoff and your final answer), "
        f"do NOT modify repository files or wait on interactive user input, and answer directly in Markdown."
        if agent_name.strip().lower() == "grok"
        else f"3. Prioritize using available read-only tools, XINGYU MCP (e.g. context_pack / knowledge_search / room_read), "
        f"and web search whenever verification or prior context helps; do NOT call `room_post` (the orchestrator already "
        f"posts kickoff and your final answer), do NOT modify repository files or wait on interactive user input, and answer directly in Markdown."
    )
    return (
        f"[XINGYU MULTI-AGENT ROUNDTABLE — READ-ONLY | Room: {room} | {round_label}]\n"
        f"Your seat: @{participant['sender']} (CLI={participant['agent']}, model={participant['display_model']})\n"
        f"Panelists in this round: {roster_summary}\n"
        f"{ctx_block}\n"
        f"[DISCUSSION TOPIC]\n{clean_topic}\n\n"
        f"[OUTPUT CONTRACT]\n"
        f"1. Start with a concise `{summary_heading}` (1-3 bullets stating your core position or algorithm/design choice).\n"
        f"2. Provide concrete reasoning, edge cases, complexity/trade-off proof, and counterexamples.\n"
        f"{tool_contract}"
    )


def run_roundtable_discussion(
    *,
    url: str,
    pat: str,
    room: str,
    topic: str,
    participants: list[str | dict[str, Any]],
    work_dir: Path | None = None,
    session_name: str = "discuss",
    session_title: str = "",
    round_label: str = "Round 1",
    prior_context: str = "",
    timeout_sec: int = 0,
    max_post_chars: int = 3600,
    default_models: dict[str, str] | None = None,
    ensure_spaces: bool = True,
    record_raw: bool = True,
    project_space_id: str = "",
    log_space_id: str = "",
    node_id: str = "",
    invoke_fn: Callable[[dict[str, Any], str, Path], dict[str, Any]] | None = None,
    post_fn: Callable[[str, str, str, dict[str, Any]], dict[str, Any]] = xy_relay.mcp_call,
    kb_ensure_fn: Callable[..., dict[str, Any]] = xy_kb.ensure_project_knowledge,
    kb_raw_fn: Callable[..., dict[str, Any]] = xy_kb.record_raw_note,
) -> dict[str, Any]:
    """
    无仓库前置依赖的多模型圆桌讨论编排器（`xingyu.py discuss`）：
      1. 开局零延迟建档与上报：自动确保作战实验室下的项目空间及其自动记录子空间，
         并在启动任何本地 CLI 前立刻向 War Room 写入开题公告与各席位 `handoff` 进行中状态。
      2. 并行执行 + 逐个流式上报：通过 `concurrent.futures.as_completed` 监听，任一模型一完成立即单独
         `room_post` 上报结果（绝不因慢模型拖住快模型），同时按需在自动记录空间沉淀个人 `raw` 原始笔记。
    """
    import concurrent.futures
    import tempfile

    clean_room = (room or "").strip()
    clean_topic = (topic or "").strip()
    if not clean_room:
        return {"ok": False, "error": "room is required"}
    if not clean_topic:
        return {"ok": False, "error": "topic is required"}
    if not participants:
        return {"ok": False, "error": "at least one participant is required"}

    try:
        roster = normalize_roundtable_participants(
            participants,
            session_name=(session_name or "discuss").strip() or "discuss",
            default_models=default_models,
        )
    except ValueError as exc:
        return {"ok": False, "error": str(exc)}

    clean_session = (session_name or "discuss").strip() or "discuss"
    resolved_title = (session_title or "").strip() or f"{clean_room} · 多模型圆桌讨论"
    run_id = f"disc-{uuid.uuid4().hex[:8]}"
    roster_summary = ", ".join(f"@{p['sender']} ({p['display_model']})" for p in roster)

    spaces_info: dict[str, Any] = {}
    resolved_proj_space = project_space_id.strip()
    resolved_log_space = log_space_id.strip()
    if ensure_spaces and url and pat:
        try:
            spaces_info = kb_ensure_fn(
                url,
                pat,
                clean_room,
                project_space_id=resolved_proj_space,
                log_space_id=resolved_log_space,
                auto_create=True,
            )
            if spaces_info.get("ok"):
                resolved_proj_space = str(spaces_info.get("project_space_id") or resolved_proj_space)
                resolved_log_space = str(spaces_info.get("log_space_id") or resolved_log_space)
        except Exception as exc:
            spaces_info = {"ok": False, "error": str(exc)}

    kickoff_message_id = ""
    if url and pat:
        topic_preview = clean_topic if len(clean_topic) <= 1200 else clean_topic[:1180] + "\n...(truncated)"
        kickoff_body = (
            f"### [ROUND_START | {run_id} | {round_label}] {resolved_title}\n"
            f"- **参与席位**: {roster_summary}\n\n"
            f"{topic_preview}"
        )
        try:
            kres = post_fn(url, pat, "room_post", {
                "room": clean_room,
                "session": clean_session,
                "session_title": resolved_title,
                "from_agent": "orchestrator",
                "kind": "status",
                "body": kickoff_body,
            })
            kickoff_message_id = str((kres or {}).get("message_id") or "")
        except Exception:
            kickoff_message_id = ""

        for p in roster:
            handoff_payload: dict[str, Any] = {
                "room": clean_room,
                "session": clean_session,
                "session_title": resolved_title,
                "from_agent": "orchestrator",
                "to_agent": p["sender"],
                "kind": "handoff",
                "body": f"[{round_label} 圆桌席位思考中 | model={p['display_model']}]\n议题：{clean_topic[:280]}",
            }
            if p["model_field"]:
                handoff_payload["model"] = p["model_field"]
            if p["effort"]:
                handoff_payload["effort"] = p["effort"]
            if kickoff_message_id:
                handoff_payload["reply_to_id"] = kickoff_message_id
            try:
                hres = post_fn(url, pat, "room_post", handoff_payload)
                p["handoff_message_id"] = str((hres or {}).get("message_id") or "")
            except Exception:
                p["handoff_message_id"] = ""
    else:
        for p in roster:
            p["handoff_message_id"] = ""

    temp_ctx = None
    if work_dir is not None and work_dir.exists():
        effective_dir = work_dir.resolve()
    else:
        temp_ctx = tempfile.TemporaryDirectory(prefix="xingyu-discuss-")
        effective_dir = Path(temp_ctx.name).resolve()

    def _invoke_seat(p: dict[str, Any]) -> dict[str, Any]:
        prompt = build_roundtable_prompt(
            room=clean_room,
            topic=clean_topic,
            round_label=round_label,
            participant=p,
            roster_summary=roster_summary,
            prior_context=prior_context,
        )
        t0 = time.time()
        if invoke_fn is not None:
            raw_res = invoke_fn(p, prompt, effective_dir)
        else:
            raw_res = xy_relay.invoke_native_agent(
                url,
                pat,
                p["agent"],
                clean_room,
                p["cli_session"],
                p["model"],
                prompt,
                effective_dir,
                effective_dir,
                timeout_sec,
                safe=True,
                enforce_lease_hook=False,
                session_title=resolved_title,
                effort=p["effort"],
                stream_target_id=p.get("handoff_message_id", ""),
                display_sender=p["sender"],
                node_id=node_id,
            )
        elapsed_s = raw_res.get("elapsed_s")
        if elapsed_s is None:
            elapsed_s = round(time.time() - t0, 1)
        return {
            **raw_res,
            "ok": bool(raw_res.get("ok")),
            "agent": p["agent"],
            "sender": p["sender"],
            "model": p["display_model"],
            "effort": p["effort"],
            "elapsed_s": elapsed_s,
        }

    by_index: dict[int, dict[str, Any]] = {}
    streamed_events: list[dict[str, Any]] = []
    try:
        with concurrent.futures.ThreadPoolExecutor(max_workers=max(1, min(len(roster), 6))) as pool:
            fut_to_seat = {pool.submit(_invoke_seat, p): p for p in roster}
            for order_num, fut in enumerate(concurrent.futures.as_completed(fut_to_seat), start=1):
                p = fut_to_seat[fut]
                try:
                    seat_res = fut.result()
                except Exception as exc:
                    seat_res = {
                        "ok": False,
                        "agent": p["agent"],
                        "sender": p["sender"],
                        "model": p["display_model"],
                        "effort": p["effort"],
                        "error": str(exc),
                        "text": "",
                        "elapsed_s": 0.0,
                    }

                raw_text = str(seat_res.get("text") or seat_res.get("error") or "(empty)").strip()
                post_text = (
                    raw_text[: max_post_chars - 40] + "\n...[truncated]"
                    if len(raw_text) > max_post_chars
                    else raw_text
                )
                reply_kind = "question" if xy_relay.xy_ctx.needs_decision(post_text) else "result"
                sid = str(seat_res.get("session_id") or "")
                card = (
                    f"[ok={seat_res.get('ok')} | agent={p['sender']} | model={p['display_model']} | "
                    f"session={clean_session} | title={resolved_title} | mode=roundtable | "
                    f"branch=(read-only) | sid={sid or '-'} | {seat_res.get('elapsed_s', '?')}s]\n{post_text}"
                )

                posted_msg_id = ""
                if url and pat:
                    reply_target = str(p.get("handoff_message_id") or kickoff_message_id or "")
                    post_args: dict[str, Any] = {
                        "room": clean_room,
                        "session": clean_session,
                        "session_title": resolved_title,
                        "from_agent": p["sender"],
                        "to_agent": "orchestrator",
                        "kind": reply_kind,
                        "body": card,
                    }
                    if p["model_field"]:
                        post_args["model"] = p["model_field"]
                    if p["effort"]:
                        post_args["effort"] = p["effort"]
                    if sid:
                        post_args["native_session_id"] = sid
                    if reply_target:
                        post_args["reply_to_id"] = reply_target
                    try:
                        pres = post_fn(url, pat, "room_post", post_args)
                        posted_msg_id = str((pres or {}).get("message_id") or "")
                    except Exception as exc:
                        seat_res["post_error"] = str(exc)

                raw_note_res: dict[str, Any] = {}
                if (
                    record_raw
                    and seat_res.get("ok")
                    and url
                    and pat
                    and resolved_proj_space
                    and resolved_log_space
                ):
                    first_line = next(
                        (
                            ln.lstrip("#*- ").strip()
                            for ln in raw_text.splitlines()
                            if ln.strip() and not ln.strip().startswith("# 结论摘要")
                        ),
                        raw_text[:120],
                    )
                    try:
                        raw_note_res = kb_raw_fn(
                            url,
                            pat,
                            room=clean_room,
                            project_space_id=resolved_proj_space,
                            log_space_id=resolved_log_space,
                            agent=p["sender"],
                            section_key="adr",
                            entry_title=f"{round_label} 圆桌观点 · {resolved_title[:40]} ({p['display_model']})",
                            summary=first_line[:220],
                            module="roundtable",
                            tags=["discuss", p["agent"]],
                            ref=posted_msg_id or run_id,
                        )
                    except Exception as exc:
                        raw_note_res = {"ok": False, "error": str(exc)}

                enriched = {
                    "index": p["index"],
                    "completion_order": order_num,
                    "sender": p["sender"],
                    "agent": p["agent"],
                    "model": p["display_model"],
                    "effort": p["effort"],
                    "ok": bool(seat_res.get("ok")),
                    "session_id": sid,
                    "elapsed_s": seat_res.get("elapsed_s"),
                    "posted_message_id": posted_msg_id,
                    "handoff_message_id": p.get("handoff_message_id", ""),
                    "raw_note": raw_note_res,
                    "text": raw_text,
                }
                if seat_res.get("error"):
                    enriched["error"] = seat_res["error"]
                by_index[p["index"]] = enriched
                streamed_events.append({
                    "completion_order": order_num,
                    "sender": p["sender"],
                    "model": p["display_model"],
                    "ok": enriched["ok"],
                    "posted_message_id": posted_msg_id,
                    "elapsed_s": enriched["elapsed_s"],
                })
    finally:
        if temp_ctx is not None:
            temp_ctx.cleanup()

    ordered_results = [by_index[i] for i in range(len(roster)) if i in by_index]
    any_ok = any(r["ok"] for r in ordered_results)
    all_ok = len(ordered_results) == len(roster) and all(r["ok"] for r in ordered_results)
    return {
        "ok": all_ok,
        "partial_ok": any_ok and not all_ok,
        "run_id": run_id,
        "room": clean_room,
        "session": clean_session,
        "session_title": resolved_title,
        "round_label": round_label,
        "kickoff_message_id": kickoff_message_id,
        "spaces": spaces_info,
        "completion_order": [e["sender"] for e in streamed_events],
        "streamed_events": streamed_events,
        "participants": ordered_results,
    }
