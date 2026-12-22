import type { Language } from "../publication";
import type { Message, Snapshot } from "./api";

export function demoRoomSnapshot(lang: Language, room: string): Snapshot {
  const zh = lang === "zh";
  const now = Date.now();
  const ago = (mins: number) => new Date(now - mins * 60000).toISOString();
  const inMins = (mins: number) => new Date(now + mins * 60000).toISOString();

  const allMessages: Message[] = [
    {
      id: "rm-msg-1",
      room: "xingyu",
      kind: "question",
      status: "open",
      from_agent: "codex",
      to_agent: "human",
      claimed_by_node: "win-dev-01",
      model: "gpt-5.3-codex",
      body: zh
        ? `[ok=True | agent=codex | model=gpt-5.3-codex | session=adr-idempotency | title=[XY:xingyu/adr-idempotency] 多租户幂等键作用域确认 | mode=attached | branch=feat/idempotency-guard | sid=019c8a4f-72b1 | 28.4s]
## 多租户幂等键（idempotency_key）作用域设计

在并发写入 \`POST /api/v1/documents\` 与 MCP \`document_patch\` 时，弱网重试需要确定性去重。请确认唯一约束粒度：

| 维度 | 方案 A：按 \`tenant_id\` 隔离（推荐） | 方案 B：按 \`space_id\` 隔离 |
| --- | --- | --- |
| 唯一索引 | \`(tenant_id, idempotency_key)\` | \`(tenant_id, space_id, idempotency_key)\` |
| 跨空间误重试防护 | 彻底杜绝同一请求被误投递到两个空间 | 切换空间重放会创建重复文档 |
| 索引与清理开销 | 单表复合索引，24h TTL 清理极快 | 需额外维护 \`space_id\` 组合索引 |

**影响文件**：\`engine/migrations/0042_idempotency_keys.sql\` · \`engine/internal/httpapi/middleware.go\`

**建议**：选择 **方案 A（按 tenant 隔离）**，与现有租户边界完全一致。`
        : `[ok=True | agent=codex | model=gpt-5.3-codex | session=adr-idempotency | title=[XY:xingyu/adr-idempotency] Multi-tenant idempotency key scope | mode=attached | branch=feat/idempotency-guard | sid=019c8a4f-72b1 | 28.4s]
## Multi-Tenant Idempotency Key Scope

Under flaky networks, retrying \`POST /api/v1/documents\` or MCP \`document_patch\` requires deterministic deduplication:

| Criterion | Option A: Per \`tenant_id\` (Recommended) | Option B: Per \`space_id\` |
| --- | --- | --- |
| Unique Index | \`(tenant_id, idempotency_key)\` | \`(tenant_id, space_id, idempotency_key)\` |
| Cross-space replay guard | Prevents duplicate creation across spaces | Allows duplicates if space changes |
| Index & TTL cost | Single composite index, fast 24h purge | Extra composite index overhead |

**Recommendation**: Choose **Option A** to align with tenant isolation.`,
      at: ago(5),
      session: "adr-idempotency",
      session_title: zh ? "多租户幂等键作用域确认" : "Multi-tenant idempotency key scope",
    },
    {
      id: "rm-msg-2",
      room: "xingyu",
      kind: "dispatch",
      status: "claimed",
      from_agent: "human",
      to_agent: "claude",
      target_node: "win-dev-01",
      claimed_by_node: "win-dev-01",
      model: "claude-opus-4-6",
      body: zh
        ? "完成四端单屏编队工作台重构：顶栏可折叠流光拓扑、左栏按端折叠与迷你窄轨、底部原位键盘拍板卡及右栏三 Tab 检视器。"
        : "Complete single-screen 4-endpoint command studio with collapsible flow topology, foldable device groups, and tabbed inspector.",
      at: ago(14),
      session: "studio-3087",
      session_title: zh ? "单屏多端编队工作台" : "Single-screen collaboration studio",
    },
    {
      id: "rm-msg-6",
      room: "xingyu",
      kind: "result",
      status: "done",
      from_agent: "grok",
      to_agent: "codex",
      claimed_by_node: "linux-gpu-home",
      model: "grok-4.7",
      body: zh
        ? `[ok=True | agent=grok | model=grok-4.7 | session=adr-idempotency | title=[XY:xingyu/adr-idempotency] 高并发幂等键冲突压测与基准校核 | mode=attached | branch=feat/hybrid-index | sid=grk-77b2e19c | 19.6s]
已在家里 Linux 工作站完成 10 万并发写入压测（模拟 8% 弱网超时重放）：

- **方案 A（租户级索引）** P99 写入延迟 \`2.1ms\`，零跨空间脏写，24h 过期分区清理耗时 \`14ms\`
- 已将压测脚本与基准数据移交 \`@codex\` 作为迁移依据
[worktree diff]
 engine/internal/httpapi/idempotency_bench_test.go | 158 ++++++++++++++++++++++
 engine/scripts/bench_replay.py                    |  55 ++++++--
 2 files changed, 184 insertions(+), 29 deletions(-)`
        : `[ok=True | agent=grok | model=grok-4.7 | session=adr-idempotency | title=[XY:xingyu/adr-idempotency] High-concurrency idempotency replay benchmark | mode=attached | branch=feat/hybrid-index | sid=grk-77b2e19c | 19.6s]
Completed 100k concurrent write replay benchmark on Linux workstation:

- **Option A (tenant index)** P99 latency \`2.1ms\`, zero cross-space duplicates
- Handed benchmark suite to \`@codex\`
[worktree diff]
 engine/internal/httpapi/idempotency_bench_test.go | 158 ++++++++++++++++++++++
 engine/scripts/bench_replay.py                    |  55 ++++++--
 2 files changed, 184 insertions(+), 29 deletions(-)`,
      at: ago(21),
      session: "adr-idempotency",
      session_title: zh ? "多租户幂等键作用域确认" : "Multi-tenant idempotency key scope",
      git_commit: "c48e19a",
    },
    {
      id: "rm-msg-3",
      room: "xingyu",
      kind: "result",
      status: "done",
      from_agent: "gemini",
      to_agent: "claude",
      claimed_by_node: "linux-gpu-home",
      model: "gemini-2.5-pro",
      body: zh
        ? `[ok=True | agent=gemini | model=gemini-2.5-pro | session=studio-3087 | title=[XY:xingyu/studio-3087] 协作总览与活动流契约对齐 | mode=resumed | branch=feat/studio-3087 | sid=gem-94f1c20a | 36.8s]
已完成 \`/api/v1/war-room/overview\` 与 \`/api/v1/war-room/activity\` 字段对齐核验：

- 全量补齐未截断提问正文、\`rejected_alternatives\` 已排除方案及 \`git_commit\` 关联哈希
- 确认 SSE 实时事件流在确认方案后可 0ms 唤醒对应主机上的守护进程续接执行
[worktree diff]
 site/features/islands/rooms/api.ts      | 68 ++++++++++++++++++++++-------
 site/features/islands/rooms/protocol.ts | 94 +++++++++++++++++++++++++++++++++
 2 files changed, 146 insertions(+), 16 deletions(-)`
        : `[ok=True | agent=gemini | model=gemini-2.5-pro | session=studio-3087 | title=[XY:xingyu/studio-3087] Overview & activity contract alignment | mode=resumed | branch=feat/studio-3087 | sid=gem-94f1c20a | 36.8s]
Aligned \`/api/v1/war-room/overview\` and \`/api/v1/war-room/activity\` payloads with 0ms SSE wakeup verification.
[worktree diff]
 site/features/islands/rooms/api.ts      | 68 ++++++++++++++++++++++-------
 site/features/islands/rooms/protocol.ts | 94 +++++++++++++++++++++++++++++++++
 2 files changed, 146 insertions(+), 16 deletions(-)`,
      at: ago(29),
      session: "studio-3087",
      session_title: zh ? "单屏多端编队工作台" : "Single-screen collaboration studio",
      git_commit: "6a3167d",
    },
    {
      id: "rm-msg-7",
      room: "xingyu",
      kind: "dispatch",
      status: "claimed",
      from_agent: "human",
      to_agent: "cursor",
      target_node: "macbook-pro",
      claimed_by_node: "macbook-pro",
      model: "claude-sonnet-4-5",
      body: zh
        ? "在随身 MacBook 上同步联调 MCP 多机 target_node 路由提示与防滞后确认文案。"
        : "Verify MCP multi-host target_node routing hints and stale-branch guard copy on MacBook Pro.",
      at: ago(18),
      session: "mcp-routing",
      session_title: zh ? "多端路由联调" : "Multi-endpoint routing verification",
    },
    {
      id: "rm-msg-4",
      room: "xingyu",
      kind: "decision",
      status: "closed",
      from_agent: "human",
      to_agent: "claude",
      body: zh
        ? "## 并行隔离工作区与文件锁防冲突规范\n\n所有接入终端的 CLI 智能体均在 `.xingyu-worktrees/<room>-<session>-<agent>` 独立工作区执行改码，跨端共享文件通过文件锁声明归属，验证通过后再合流主分支。"
        : "## Isolated Worktree & File Lock Policy\n\nRun all local CLI agents inside `.xingyu-worktrees/<room>-<session>-<agent>` worktrees and guard shared files via file locks before merging.",
      at: ago(58),
      session: "collab-policy",
      session_title: zh ? "并行写入防冲突规范" : "Parallel write safety policy",
      git_commit: "9282f55",
      rejected_alternatives: zh
        ? ["多个 Agent 直接在同一主工作区并发改写源码", "仅靠事后人工解决 Git 合并冲突"]
        : ["Concurrent direct writes in shared main checkout", "Post-hoc manual merge conflict resolution only"],
    },
    {
      id: "rm-msg-5",
      room: "docs-site",
      kind: "result",
      status: "done",
      from_agent: "antigravity",
      to_agent: "human",
      claimed_by_node: "win-dev-01",
      model: "gemini-3.1-pro",
      body: zh
        ? `[ok=True | agent=antigravity | model=gemini-3.1-pro | session=visual-refresh | title=[XY:docs-site/visual-refresh] 阅读器与知识空间视觉升级 | mode=attached | branch=main | sid=da8d23e0-2af6 | 44.1s]
已完成公开博客阅读器、审阅预览页与知识空间双栏浏览器的视觉升级，并通过全套深浅色视觉巡检与 E2E 回归。
[worktree diff]
 site/features/islands/reader.tsx          | 146 +++++++++++++++++++++----
 site/features/islands/writing/library.tsx | 334 +++++++++++++++++++++++++-----
 2 files changed, 412 insertions(+), 68 deletions(-)`
        : `[ok=True | agent=antigravity | model=gemini-3.1-pro | session=visual-refresh | title=[XY:docs-site/visual-refresh] Reader & Knowledge Space visual upgrade | mode=attached | branch=main | sid=da8d23e0-2af6 | 44.1s]
Completed magazine reader, draft preview, and master-detail knowledge explorer upgrades.
[worktree diff]
 site/features/islands/reader.tsx          | 146 +++++++++++++++++++++----
 site/features/islands/writing/library.tsx | 334 +++++++++++++++++++++++++-----
 2 files changed, 412 insertions(+), 68 deletions(-)`,
      at: ago(12),
      session: "visual-refresh",
      session_title: zh ? "阅读器与知识空间视觉升级" : "Reader & Knowledge Space upgrade",
      git_commit: "db32e1f",
    },
  ];

  const messages = room ? allMessages.filter(m => m.room === room) : allMessages;
  const pending_decisions = messages
    .filter(m => m.kind === "question" && m.status === "open")
    .map(({ id, room: r, from_agent, to_agent, body, at, session, session_title }) => ({
      id,
      room: r,
      from_agent,
      to_agent,
      body,
      at,
      session,
      session_title,
    }));
  const recent_decisions = messages
    .filter(m => m.kind === "decision")
    .map(({ id, room: r, from_agent, body, at, session, session_title, git_commit, rejected_alternatives }) => ({
      id,
      room: r,
      from_agent,
      body,
      at,
      session,
      session_title,
      git_commit,
      rejected_alternatives,
    }));

  return {
    room,
    rooms: ["xingyu", "docs-site"],
    can_post: true,
    updated: new Date(),
    // 同一项目里的同事账号：项目成员 + 当前在线的人（人 + 智能体混合调度）
    online_humans: [
      { id: "usr-linyu", display_name: zh ? "林屿" : "Lin Yu", handle: "linyu", email: "linyu@xingyu.space", role: "owner", room, status: "online", online: true, last_seen_at: ago(0.2) },
      { id: "usr-shen", display_name: zh ? "沈知远" : "Shen Zhiyuan", handle: "shenzy", email: "shenzy@xingyu.space", role: "editor", room, status: "online", online: true, last_seen_at: ago(0.6) },
    ],
    room_project: { id: "ws-xingyu", name: zh ? "星屿 · 主站点" : "Xingyu · Web", slug: room || "xingyu", owner_id: "usr-linyu", owner_name: zh ? "林屿" : "Lin Yu" },
    room_members: [
      { id: "usr-linyu", display_name: zh ? "林屿" : "Lin Yu", handle: "linyu", email: "linyu@xingyu.space", role: "owner", room, status: "online", online: true, last_seen_at: ago(0.2) },
      { id: "usr-shen", display_name: zh ? "沈知远" : "Shen Zhiyuan", handle: "shenzy", email: "shenzy@xingyu.space", role: "editor", room, status: "online", online: true, last_seen_at: ago(0.6) },
      { id: "usr-zhou", display_name: zh ? "周岚" : "Zhou Lan", handle: "zhoulan", email: "zhoulan@xingyu.space", role: "viewer", online: false },
    ],
    pending_human_dispatches: [],
    // Four connected endpoints ("四端在线协同": 公司主力机 + 随身 MacBook + 家里 Linux 工作站 + 云端沙箱)
    online_relays: [
      {
        node_id: "win-dev-01",
        agents: ["codex", "claude", "antigravity"],
        rooms: ["xingyu", "docs-site"],
        last_seen_at: ago(0.3),
        safe_mode: true,
        worktree_mode: true,
        rooms_meta: {
          xingyu: {
            branch: "feat/studio-3087",
            head_sha: "6a3167d",
            dirty_files: 3,
            head_ts: Math.floor(now / 1000),
            sessions: [
              { agent: "codex", id: "019c8a4f-72b1", title: zh ? "多租户幂等键作用域确认" : "Idempotency key scope", xy_tagged: true, updated_at: ago(5) },
              { agent: "claude", id: "sess-claude-01", title: zh ? "单屏多端编队工作台" : "Single-screen studio", xy_tagged: true, updated_at: ago(3) },
            ],
          },
          "docs-site": {
            branch: "main",
            head_sha: "db32e1f",
            dirty_files: 0,
            head_ts: Math.floor(now / 1000),
            sessions: [
              { agent: "antigravity", id: "da8d23e0-2af6", title: zh ? "阅读器与知识空间视觉升级" : "Reader & Space upgrade", xy_tagged: true, updated_at: ago(12) },
            ],
          },
        },
      },
      {
        node_id: "macbook-pro",
        agents: ["cursor", "claude"],
        rooms: ["xingyu"],
        last_seen_at: ago(0.8),
        safe_mode: true,
        worktree_mode: true,
        rooms_meta: {
          xingyu: {
            branch: "feat/mcp-routing",
            head_sha: "6a3167d",
            dirty_files: 1,
            head_ts: Math.floor(now / 1000) - 20,
            sessions: [
              { agent: "cursor", id: "cur-8821a0", title: zh ? "多端路由联调" : "Multi-host routing", xy_tagged: true, updated_at: ago(7) },
            ],
          },
        },
      },
      {
        node_id: "linux-gpu-home",
        agents: ["grok", "gemini"],
        rooms: ["xingyu"],
        last_seen_at: ago(1.1),
        safe_mode: true,
        worktree_mode: true,
        rooms_meta: {
          xingyu: {
            branch: "feat/hybrid-index",
            head_sha: "c48e19a",
            dirty_files: 0,
            head_ts: Math.floor(now / 1000) - 10,
            sessions: [
              { agent: "grok", id: "grk-77b2e19c", title: zh ? "高并发幂等键冲突压测" : "Concurrency replay bench", xy_tagged: true, updated_at: ago(21) },
              { agent: "gemini", id: "gem-94f1c20a", title: zh ? "协作总览与活动流契约对齐" : "Contract alignment", xy_tagged: true, updated_at: ago(29) },
            ],
          },
        },
      },
      {
        node_id: "cloud-devbox",
        agents: ["codex", "gemini"],
        rooms: ["xingyu", "docs-site"],
        last_seen_at: ago(2.4),
        safe_mode: true,
        worktree_mode: true,
        rooms_meta: {
          xingyu: {
            branch: "main",
            head_sha: "bb91d0b",
            dirty_files: 0,
            head_ts: Math.floor(now / 1000) - 900,
            sessions: [],
          },
        },
      },
    ],
    pending_decisions,
    recent_decisions,
    active_leases: [
      {
        resource_key: "site/features/islands/rooms/*",
        holder_agent: "claude",
        room: "xingyu",
        expires_at: inMins(24),
        note: zh ? "单屏多端编队工作台与折叠体系重构" : "Single-screen studio & folding refactor",
      },
      {
        resource_key: "engine/internal/httpapi/middleware.go",
        holder_agent: "codex",
        room: "xingyu",
        expires_at: inMins(18),
        note: zh ? "等待幂等键作用域确认后落盘中间件" : "Awaiting idempotency scope confirmation",
      },
    ],
    knowledge_health: {
      summary: { drifted_docs: 2, stale_documents: 3, open_proposals: 1, open_conflicts: 0 },
      drifted_docs: [
        { document_id: "sea", title: zh ? "退潮以后，去捡一片海" : "After Low Tide", changed_files: ["site/features/islands/studio.tsx"] },
        { document_id: "boat", title: zh ? "等最后一班渡船" : "Waiting for the Last Ferry", changed_files: ["engine/internal/httpapi/rooms.go"] },
      ],
    },
    messages,
  };
}
