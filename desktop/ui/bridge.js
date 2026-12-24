/* =========================================================================
   星屿 XINGYU — Dual-Runtime Bridge (Tauri v2 Native + Engine REST + Demo)
   Routes real calls via window.__TAURI__.core.invoke & studio_api.
   Falls back seamlessly to an in-memory multi-org store when running outside
   Tauri (browser preview / Playwright E2E) or when user picks Demo mode.
========================================================================= */
(function (root) {
  "use strict";

  const hasTauri = () => Boolean(root.__TAURI__ && root.__TAURI__.core && typeof root.__TAURI__.core.invoke === "function");
  let demoMode = false;

  const tauriInvoke = (cmd, args) => {
    if (!hasTauri()) return Promise.reject(new Error("非桌面运行环境"));
    return root.__TAURI__.core.invoke(cmd, args || {});
  };

  /* -----------------------------------------------------------------------
     In-Memory Demo / Browser-Preview Store (Matches Exact Backend Contracts)
  ----------------------------------------------------------------------- */
  const nowIso = (offsetMin = 0) => new Date(Date.now() + offsetMin * 60000).toISOString();

  function createDemoStore() {
    const meId = "01950000-0000-7000-8000-000000000001";
    const orgs = [
      { id: "org-xy", name: "星屿核心研发", slug: "xingyu-core", description: "桌面节点、Go 引擎与检索架构", units: [
        { id: "u-eng", name: "引擎架构部", description: "Go API、安全与同步" },
        { id: "u-ui", name: "终端体验部", description: "macOS / Windows Tauri 桌面端" },
      ], teams: [
        { id: "t-auth", unit_id: "u-eng", name: "安全认证组", description: "OAuth 2.1 / PKCE / E2EE" },
        { id: "t-rag", unit_id: "u-eng", name: "存储检索组", description: "pgvector HNSW & 混合召回" },
        { id: "t-rev", unit_id: "u-ui", name: "产品评审组", description: "交互设计与体验验收" },
      ], members: [
        { id: "om-1", principal_id: meId, unit_id: "u-eng", team_id: "t-auth", email: "zhangwang@xingyu.local", display_name: "张望", handle: "zhangwang", role: "owner", status: "active" },
        { id: "om-2", principal_id: "01950000-0000-7000-8000-000000000002", unit_id: "u-eng", team_id: "t-auth", email: "linchuan@xingyu.local", display_name: "林川", handle: "linchuan", role: "admin", status: "active" },
        { id: "om-3", principal_id: "01950000-0000-7000-8000-000000000003", unit_id: "u-eng", team_id: "t-rag", email: "suming@xingyu.local", display_name: "苏明", handle: "suming", role: "member", status: "active" },
        { id: "om-4", principal_id: "01950000-0000-7000-8000-000000000004", unit_id: "u-ui", team_id: "t-rev", email: "qian@xingyu.local", display_name: "钱小屿", handle: "qian", role: "member", status: "active" },
        { id: "om-5", principal_id: "01950000-0000-7000-8000-000000000007", unit_id: "u-ui", team_id: "t-rev", email: "zhaoting@xingyu.local", display_name: "赵婷", handle: "zhaoting", role: "member", status: "active" },
      ] },
      { id: "org-wjw", name: "卫健委交付专班", slug: "wjw-delivery", description: "多院区现场运维与平台交付", units: [
        { id: "u-ops", name: "现场运维组", description: "内网节点与告警治理" },
        { id: "u-dev", name: "平台研发组", description: "接口联调与升级包" },
      ], teams: [], members: [
        { id: "om-6", principal_id: "01950000-0000-7000-8000-000000000005", unit_id: "u-ops", email: "zhoutao@wjw.local", display_name: "周涛", handle: "zhoutao", role: "admin", status: "active" },
        { id: "om-7", principal_id: "01950000-0000-7000-8000-000000000006", unit_id: "u-dev", email: "hemin@wjw.local", display_name: "何敏", handle: "hemin", role: "member", status: "active" },
        { id: "om-8", principal_id: meId, unit_id: "u-dev", email: "zhangwang@xingyu.local", display_name: "张望", handle: "zhangwang", role: "admin", status: "active" },
      ] },
    ];

    const humans = [
      { id: meId, display_name: "张望", handle: "zhangwang", email: "zhangwang@xingyu.local", org_ids: ["org-xy", "org-wjw"], unit_names: ["引擎架构部", "平台研发组"], team_names: ["安全认证组"], roles: ["owner"], is_me: true, online: true, last_room: "xingyu", last_seen_at: nowIso(-1) },
      { id: "01950000-0000-7000-8000-000000000002", display_name: "林川", handle: "linchuan", email: "linchuan@xingyu.local", org_ids: ["org-xy"], unit_names: ["引擎架构部"], team_names: ["安全认证组"], is_me: false, online: true, last_room: "xingyu", last_seen_at: nowIso(-2) },
      { id: "01950000-0000-7000-8000-000000000003", display_name: "苏明", handle: "suming", email: "suming@xingyu.local", org_ids: ["org-xy"], unit_names: ["引擎架构部"], team_names: ["存储检索组"], is_me: false, online: true, last_room: "xingyu", last_seen_at: nowIso(-3) },
      { id: "01950000-0000-7000-8000-000000000004", display_name: "钱小屿", handle: "qian", email: "qian@xingyu.local", org_ids: ["org-xy"], unit_names: ["终端体验部"], team_names: ["产品评审组"], is_me: false, online: false, last_room: "", last_seen_at: nowIso(-95) },
      { id: "01950000-0000-7000-8000-000000000005", display_name: "周涛", handle: "zhoutao", email: "zhoutao@wjw.local", org_ids: ["org-wjw"], unit_names: ["现场运维组"], team_names: [], is_me: false, online: true, last_room: "wjw-ops", last_seen_at: nowIso(-1) },
      { id: "01950000-0000-7000-8000-000000000006", display_name: "何敏", handle: "hemin", email: "hemin@wjw.local", org_ids: ["org-wjw"], unit_names: ["平台研发组"], team_names: [], is_me: false, online: true, last_room: "wjw-ops", last_seen_at: nowIso(-4) },
      { id: "01950000-0000-7000-8000-000000000007", display_name: "赵婷", handle: "zhaoting", email: "zhaoting@xingyu.local", org_ids: ["org-xy"], unit_names: ["终端体验部"], team_names: ["产品评审组"], is_me: false, online: true, last_room: "xingyu", last_seen_at: nowIso(-6) },
    ];

    const agents = [
      { id: "ag-1", handle: "codex", display_name: "Codex", runtime_kind: "cli", capabilities: { models: ["gpt-5.3-codex", "gpt-5.3-codex-high", "gpt-5.2-mini"] }, visibility: "workspace", status: "active", owner_principal_id: meId, owner_name: "张望", scope: "mine", online: true, nodes: ["公司电脑"], rooms: ["xingyu", "cf-2291a"], last_seen_at: nowIso(-1) },
      { id: "ag-2", handle: "claude", display_name: "Claude", runtime_kind: "cli", capabilities: { models: ["claude-opus-4-6", "claude-sonnet-4-6", "claude-haiku-4-5"] }, visibility: "workspace", status: "active", owner_principal_id: meId, owner_name: "张望", scope: "mine", online: true, nodes: ["公司电脑"], rooms: ["xingyu"], last_seen_at: nowIso(-1) },
      { id: "ag-3", handle: "agy", display_name: "Antigravity", runtime_kind: "cli", capabilities: { models: ["gemini-3-pro-high", "orchestrator-neon", "orchestrator-carbon"] }, visibility: "workspace", status: "active", owner_principal_id: meId, owner_name: "张望", scope: "mine", online: true, nodes: ["公司电脑"], rooms: ["xingyu"], last_seen_at: nowIso(-1) },
      { id: "ag-4", handle: "dsh", display_name: "DeepSeek", runtime_kind: "cli", capabilities: { models: ["deepseek-r1-0528", "deepseek-v3.2-exp"] }, visibility: "workspace", status: "active", owner_principal_id: meId, owner_name: "张望", scope: "mine", online: false, nodes: ["家里工作站"], rooms: ["xingyu"], last_seen_at: nowIso(-40) },
      { id: "ag-5", handle: "gemini", display_name: "Gemini", runtime_kind: "relay", capabilities: { models: ["gemini-2.5-pro", "gemini-2.5-flash"] }, visibility: "workspace", status: "active", owner_principal_id: "01950000-0000-7000-8000-000000000002", owner_name: "林川", scope: "org", online: true, nodes: ["lin-macbook"], rooms: ["xingyu"], last_seen_at: nowIso(-2) },
      { id: "ag-6", handle: "grok", display_name: "Grok", runtime_kind: "relay", capabilities: { models: ["grok-4.1-reasoning", "grok-4.1-fast"] }, visibility: "workspace", status: "active", owner_principal_id: "01950000-0000-7000-8000-000000000002", owner_name: "林川", scope: "org", online: true, nodes: ["lin-macbook"], rooms: ["xingyu"], last_seen_at: nowIso(-2) },
      { id: "ag-7", handle: "qwen", display_name: "Qwen", runtime_kind: "relay", capabilities: { models: ["qwen3-coder-480b", "qwen3-max"] }, visibility: "workspace", status: "active", owner_principal_id: "01950000-0000-7000-8000-000000000003", owner_name: "苏明", scope: "org", online: true, nodes: ["su-linux-box"], rooms: ["xingyu"], last_seen_at: nowIso(-3) },
      { id: "ag-8", handle: "kimi", display_name: "Kimi", runtime_kind: "relay", capabilities: { models: ["kimi-k2-thinking", "kimi-k2-turbo"] }, visibility: "workspace", status: "active", owner_principal_id: "01950000-0000-7000-8000-000000000005", owner_name: "周涛", scope: "org", online: true, nodes: ["wjw-bastion"], rooms: ["wjw-ops"], last_seen_at: nowIso(-1) },
    ];

    const relays = [
      { node_id: "公司电脑", agents: ["codex", "claude", "agy"], rooms: ["xingyu", "cf-2291a"], status: "online", online: true, worktree_mode: true, last_seen_at: nowIso(-0.5) },
      { node_id: "lin-macbook", agents: ["gemini", "grok"], rooms: ["xingyu"], status: "online", online: true, worktree_mode: true, last_seen_at: nowIso(-1.5) },
      { node_id: "su-linux-box", agents: ["qwen"], rooms: ["xingyu"], status: "online", online: true, worktree_mode: false, last_seen_at: nowIso(-2.2) },
      { node_id: "wjw-bastion", agents: ["kimi"], rooms: ["wjw-ops"], status: "online", online: true, worktree_mode: false, last_seen_at: nowIso(-0.8) },
    ];

    const contacts = [
      { id: "ct-1", kind: "human", status: "accepted", contact_principal_id: "01950000-0000-7000-8000-000000000002", alias: "林哥 · 安全", note: "负责 OAuth 与 RLS 评审", starred: true, tags: ["核心", "安全"], created_at: nowIso(-4000), updated_at: nowIso(-30) },
      { id: "ct-2", kind: "human", status: "accepted", contact_principal_id: "01950000-0000-7000-8000-000000000003", alias: "", note: "pgvector HNSW 调优", starred: true, tags: ["检索"], created_at: nowIso(-3000), updated_at: nowIso(-60) },
      { id: "ct-3", kind: "human", status: "accepted", contact_principal_id: "01950000-0000-7000-8000-000000000005", alias: "周涛（卫健委）", note: "现场运维值班", starred: false, tags: ["运维"], created_at: nowIso(-2000), updated_at: nowIso(-200) },
      { id: "ct-4", kind: "human", status: "pending_incoming", contact_principal_id: "01950000-0000-7000-8000-000000000007", alias: "", note: "你好，我是产品评审组的赵婷，想加你好友同步桌面版验收清单。", starred: false, tags: [], created_at: nowIso(-45), updated_at: nowIso(-45) },
      { id: "ct-5", kind: "device", status: "accepted", contact_principal_id: "", peer_node_id: "lin-macbook", peer_address: "192.168.10.42:17890", alias: "林川 MacBook Pro", note: "内网直连节点", starred: true, tags: ["内网"], created_at: nowIso(-1500), updated_at: nowIso(-10) },
    ];

    const conversations = [
      {
        id: "conv-1", kind: "group", room: "xingyu", organization_id: "org-xy", title: "OAuth 2.1 加固冲刺",
        created_at: nowIso(-2400), updated_at: nowIso(-2), unread: 2, auto_digest: true,
        announcement: "本周五前完成 PKCE S256 与 Refresh Token 族吊销回归测试，所有改动走 Worktree 审查。",
        description: "星屿引擎安全认证专项群", model: "gpt-5.3-codex", muted_all: false, slow_mode_seconds: 0, archived: false, my_role: "owner", my_member_id: meId,
        pinned_message_id: "m-2", pinned_by: "林川", pinned_at: nowIso(-30), pinned_body: "已核对 RFC 9728：必须拒绝 plain challenge，且 refresh_token 重放要触发整族 revoke。", pinned_from: "linchuan",
        members: [
          { member_type: "human", member_id: meId, role: "owner", display_name: "张望", handle: "zhangwang" },
          { member_type: "human", member_id: "01950000-0000-7000-8000-000000000002", role: "admin", display_name: "林川", handle: "linchuan" },
          { member_type: "human", member_id: "01950000-0000-7000-8000-000000000003", role: "member", display_name: "苏明", handle: "suming" },
          { member_type: "human", member_id: "01950000-0000-7000-8000-000000000004", role: "member", display_name: "钱小屿", handle: "qian" },
          { member_type: "agent", member_id: "codex", role: "member" },
          { member_type: "agent", member_id: "claude", role: "member" },
          { member_type: "agent", member_id: "agy", role: "member" },
          { member_type: "agent", member_id: "gemini", role: "member" },
        ],
      },
      {
        id: "conv-2", kind: "group", room: "wjw-ops", organization_id: "org-wjw", title: "卫健委多院区值班联调",
        created_at: nowIso(-3600), updated_at: nowIso(-18), unread: 1, auto_digest: false,
        announcement: "告警治理窗口期：先按医院分段查询，拿到 total=0 再切换下一家。",
        description: "卫健委交付专班运维群", model: "kimi-k2-thinking", muted_all: false, slow_mode_seconds: 0, archived: false, my_role: "admin", my_member_id: meId,
        members: [
          { member_type: "human", member_id: meId, role: "admin", display_name: "张望", handle: "zhangwang" },
          { member_type: "human", member_id: "01950000-0000-7000-8000-000000000005", role: "owner", display_name: "周涛", handle: "zhoutao" },
          { member_type: "human", member_id: "01950000-0000-7000-8000-000000000006", role: "member", display_name: "何敏", handle: "hemin" },
          { member_type: "agent", member_id: "kimi", role: "member" },
        ],
      },
      {
        id: "conv-3", kind: "dm", room: "conv-3", organization_id: "", title: "林川",
        created_at: nowIso(-1800), updated_at: nowIso(-35), unread: 0, auto_digest: false, model: "claude-opus-4-6",
        my_role: "member", my_member_id: meId,
        members: [
          { member_type: "human", member_id: meId, role: "owner", display_name: "张望", handle: "zhangwang" },
          { member_type: "human", member_id: "01950000-0000-7000-8000-000000000002", role: "member", display_name: "林川", handle: "linchuan" },
        ],
      },
      {
        id: "conv-4", kind: "room", room: "cf-2291a", organization_id: "org-xy", title: "cf-2291a",
        created_at: nowIso(-4800), updated_at: nowIso(-120), unread: 0, auto_digest: true, model: "gemini-3-pro-high",
        my_role: "owner", my_member_id: meId,
        members: [
          { member_type: "human", member_id: meId, role: "owner", display_name: "张望", handle: "zhangwang" },
          { member_type: "agent", member_id: "codex", role: "member" },
          { member_type: "agent", member_id: "agy", role: "member" },
        ],
      },
    ];

    const messagesByConv = {
      "conv-1": [
        { id: "m-1", conversation_id: "conv-1", room: "xingyu", kind: "chat", status: "completed", from_agent: "zhangwang", body: "今天把桌面端与 Go 后端彻底合并，好友/通讯录/多组织架构一次性接上。", at: nowIso(-46) },
        { id: "m-2", conversation_id: "conv-1", room: "xingyu", kind: "chat", status: "completed", from_agent: "linchuan", body: "已核对 RFC 9728：必须拒绝 plain challenge，且 refresh_token 重放要触发整族 revoke。", at: nowIso(-38), references: ["doc-1"] },
        { id: "m-3", conversation_id: "conv-1", room: "xingyu", kind: "task", status: "claimed", from_agent: "human", to_agent: "codex", to_agents: ["codex", "claude"], mentions: ["codex", "claude"], model: "gpt-5.3-codex", target_node: "公司电脑", claimed_by_node: "公司电脑", body: "@codex @claude 把 `contacts.go` 和 `user_contacts` RLS 迁移一起落完，跑通 `go test ./internal/httpapi/...`。", at: nowIso(-26) },
        { id: "m-4", conversation_id: "conv-1", room: "xingyu", kind: "chat", status: "completed", from_agent: "codex", model: "gpt-5.3-codex", reply_to_id: "m-3", body: "已完成 Go 联系人与统一通讯录接口，测试全部通过。\n\n```bash\n$ go test -v ./internal/httpapi/...\n=== RUN   TestContactRequestTransition\n--- PASS: TestContactRequestTransition (0.00s)\n=== RUN   TestExtractAgentModels\n--- PASS: TestExtractAgentModels (0.00s)\nPASS\nok  \tgithub.com/xingyu/engine/internal/httpapi\t0.153s\n```\n\n```diff\n--- a/engine/internal/auth/pkce.go\n+++ b/engine/internal/auth/pkce.go\n@@ -41,6 +41,10 @@ func VerifyPKCE(verifier, challenge, method string) error {\n-    if method == \"plain\" { return verifyPlain(verifier, challenge) }\n+    if method != \"S256\" {\n+        return ErrUnsupportedChallengeMethod\n+    }\n     sum := sha256.Sum256([]byte(verifier))\n+    if subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) != 1 {\n+        return ErrInvalidCodeVerifier\n+    }\n```\n\n结论建议同步沉淀至 [[OAuth 2.1 加固与多租户 RLS 规范]]。", at: nowIso(-14), references: ["doc-1"] },
        { id: "m-5", conversation_id: "conv-1", room: "xingyu", kind: "chat", status: "completed", from_agent: "claude", model: "claude-opus-4-6", body: "审查通过：`user_contacts` 已启用 `FORCE ROW LEVEL SECURITY`，且 `42P01` 未迁移表场景下优雅降级为空列表，不阻塞滚动升级。", at: nowIso(-8) },
        { id: "m-6", conversation_id: "conv-1", room: "xingyu", kind: "chat", status: "pending", from_agent: "human", to_agent: "agy", to_agents: ["agy"], mentions: ["agy"], model: "gemini-3-pro-high", target_node: "公司电脑", body: "@agy 顺手检查一下桌面端深色模式对比度和 Worktree 分栏对比对齐情况。", at: nowIso(-2) },
      ],
      "conv-2": [
        { id: "m-20", conversation_id: "conv-2", room: "wjw-ops", kind: "chat", status: "completed", from_agent: "zhoutao", body: "新起点中西医结合医院 08:40-09:00 窗口已清理 92 条失败告警，复查剩余 0 条。", at: nowIso(-35) },
        { id: "m-21", conversation_id: "conv-2", room: "wjw-ops", kind: "chat", status: "completed", from_agent: "kimi", model: "kimi-k2-thinking", body: "已生成分段清理巡检摘要，建议按 10 分钟窗口继续推进。", at: nowIso(-18) },
      ],
      "conv-3": [
        { id: "m-30", conversation_id: "conv-3", room: "conv-3", kind: "chat", status: "completed", from_agent: "linchuan", body: "我的 MacBook 内网节点已经挂好 Gemini 和 Grok，你在 `@` 里选我就能看到。", at: nowIso(-35) },
      ],
      "conv-4": [
        { id: "m-40", conversation_id: "conv-4", room: "cf-2291a", kind: "chat", status: "completed", from_agent: "agy", model: "gemini-3-pro-high", body: "cf-2291a 项目目录绑定正常，Worktree 处于干净状态。", at: nowIso(-120) },
      ],
    };

    const joinRequests = {
      "conv-1": [{ id: "jr-1", requester_id: "01950000-0000-7000-8000-000000000007", display_name: "赵婷", handle: "zhaoting", note: "需要进群评审桌面版 1.0 体验", status: "pending", created_at: nowIso(-25) }],
    };
    const invites = {
      "conv-1": [{ id: "inv-1", token: "xy_inv_oauth_8f2a9c", label: "产品评审临时链接", max_uses: 5, used_count: 1, expires_at: nowIso(72 * 60), created_at: nowIso(-180) }],
    };
    const convEvents = {
      "conv-1": [
        { id: "ev-1", action: "conversation.created", actor_id: "张望", target_id: "OAuth 2.1 加固冲刺", created_at: nowIso(-2400) },
        { id: "ev-2", action: "member.added", actor_id: "张望", target_id: "林川 / 苏明 / 钱小屿", created_at: nowIso(-2380) },
        { id: "ev-3", action: "message.pinned", actor_id: "林川", target_id: "m-2", created_at: nowIso(-30) },
      ],
    };

    const spaces = [
      { id: "sp-1", name: "架构与安全规范", slug: "arch-sec", description: "核心引擎、认证与多租户安全设计", document_count: 2 },
      { id: "sp-2", name: "运维与交付手册", slug: "ops-runbook", description: "现场排查 SOP 与升级检查单", document_count: 1 },
    ];
    const documents = [
      {
        id: "doc-1", space_id: "sp-1", slug: "oauth-pkce-rls", title: "OAuth 2.1 加固与多租户 RLS 规范",
        version: 4, updated_at: nowIso(-12), author: "林川",
        content_markdown: "# OAuth 2.1 加固与多租户 RLS 规范\n\n## 1. PKCE 强校验\n- 仅允许 `S256` 方法，拒绝 `plain`。\n- 使用 `subtle.ConstantTimeCompare` 防止时序侧信道。\n- `verifier` 长度必须在 `[43, 128]` 字节区间。\n\n## 2. Refresh Token 族吊销\n每次刷新执行原子消费与轮转；若检测到已消费 token 重放，立即吊销整条 `family_id`。\n\n## 3. PostgreSQL FORCE RLS\n所有新建租户业务表（含 `0027_contacts_and_directory.sql` 的 `user_contacts`）必须启用 `ENABLE` 与 `FORCE ROW LEVEL SECURITY`。",
        versions: [
          { version: 4, summary: "补充 user_contacts RLS 规范", created_at: nowIso(-12), author: "张望" },
          { version: 3, summary: "增加 Refresh Token 重放吊销章节", created_at: nowIso(-160), author: "林川" },
          { version: 2, summary: "细化 verifier 长度边界", created_at: nowIso(-900), author: "林川" },
        ],
      },
      {
        id: "doc-2", space_id: "sp-1", slug: "desktop-v11-hig", title: "桌面端 Apple HIG 交互规范 (v11)",
        version: 2, updated_at: nowIso(-95), author: "钱小屿",
        content_markdown: "# 桌面端 Apple HIG 交互规范\n\n- 采用 `NavigationSplitView` 与半透明侧栏，保持 4 图标极简工具栏。\n- `@` 派单使用 3 列 `NSBrowser` 级联：唯一成员 → 挂载智能体 → 10-12 个模型。\n- Worktree Diff 严格只读：提供行对齐的分栏对比与统一视图，不放置接受/回滚按钮。\n- 所有偏好设置收敛至居中的 `⌘,` 窗口。",
        versions: [
          { version: 2, summary: "定稿 v11 对比度与 3 列级联规范", created_at: nowIso(-95), author: "钱小屿" },
        ],
      },
      {
        id: "doc-3", space_id: "sp-2", slug: "release-runbook", title: "发布脱敏与回滚 Runbook",
        version: 5, updated_at: nowIso(-300), author: "周涛",
        content_markdown: "# 发布脱敏与回滚 Runbook\n\n1. 升级前导出快照并核验 `GET /readyz` 健康状态。\n2. 严禁在日志、脚本或截图里输出 PAT / Cookie。\n3. 遇到 `42P01` 新表未迁移时确认前端接口具备降级返回。",
        versions: [
          { version: 5, summary: "新增未迁移表降级核对步骤", created_at: nowIso(-300), author: "周涛" },
        ],
      },
    ];

    const features = [
      { name: "conv_sse", enabled: true, description: "会话实时 SSE 推送流" },
      { name: "conv_search", enabled: true, description: "会话消息云端全文搜索" },
      { name: "conv_mention_guard", enabled: true, description: "严格校验 @ 成员作用域" },
      { name: "conv_auto_digest", enabled: true, description: "会话结论自动沉淀至知识库" },
    ];
    const pats = [
      { id: "pat-1", label: "公司电脑 · 桌面节点", scopes: ["knowledge:read", "knowledge:write", "mcp"], created_at: nowIso(-14400), last_used_at: nowIso(-1) },
    ];
    const logs = [
      `${new Date().toTimeString().slice(0, 8)} [node] 已连接至演示环境（离线预览模式）`,
      `${new Date().toTimeString().slice(0, 8)} [relay] 监听房间: xingyu, cf-2291a`,
      `${new Date().toTimeString().slice(0, 8)} [relay] 本地探测完成: codex, claude, agy, dsh 就绪`,
    ];

    const enrichAgentsForHuman = (hid) => agents.filter((a) => a.owner_principal_id === hid).map((a) => ({
      handle: a.handle, display_name: a.display_name, runtime_kind: a.runtime_kind,
      models: (a.capabilities && a.capabilities.models) || [], online: a.online,
      nodes: a.nodes, rooms: a.rooms, scope: a.scope, last_seen_at: a.last_seen_at,
    }));

    const buildContactsResp = () => {
      const friends = [];
      const incoming = [];
      const outgoing = [];
      const devices = [];
      let starred = 0;
      contacts.forEach((c) => {
        if (c.kind === "device") {
          const rel = relays.find((r) => r.node_id.toLowerCase() === String(c.peer_node_id || "").toLowerCase());
          devices.push({
            ...c, display_name: c.alias || c.peer_node_id, online: rel ? rel.online : false,
            last_room: rel && rel.rooms[0] || "", last_seen_at: rel ? rel.last_seen_at : nowIso(-300),
            agents: rel ? rel.agents.map((h) => ({ handle: h, display_name: h, runtime_kind: "relay", online: rel.online })) : [],
          });
          return;
        }
        const h = humans.find((x) => x.id === c.contact_principal_id);
        if (!h) return;
        const row = {
          ...c, display_name: h.display_name, handle: h.handle, email: h.email,
          online: h.online, last_room: h.last_room, last_seen_at: h.last_seen_at,
          agents: enrichAgentsForHuman(h.id),
        };
        if (c.status === "pending_incoming") incoming.push(row);
        else if (c.status === "pending_outgoing") outgoing.push(row);
        else if (c.status === "accepted") { if (c.starred) starred++; friends.push(row); }
      });
      return {
        friends, incoming_requests: incoming, outgoing_requests: outgoing, devices,
        counts: { friends: friends.length, starred, incoming: incoming.length, outgoing: outgoing.length, devices: devices.length },
      };
    };

    const buildDirectoryOverview = () => {
      const enrichedHumans = humans.map((h) => {
        const c = contacts.find((x) => x.kind === "human" && x.contact_principal_id === h.id);
        return {
          ...h, is_friend: Boolean(c && c.status === "accepted"),
          contact_id: c ? c.id : "", contact_status: c ? c.status : "",
          alias: c ? c.alias : "", starred: Boolean(c && c.starred),
          agents: enrichAgentsForHuman(h.id),
        };
      });
      const enrichedOrgs = orgs.map((o) => ({
        ...o,
        members: o.members.map((m) => {
          const h = enrichedHumans.find((x) => x.id === m.principal_id || x.email === m.email);
          return { ...m, online: h ? h.online : false, is_friend: h ? h.is_friend : false, agents: h ? h.agents : [] };
        }),
      }));
      return {
        me_id: meId, organizations: enrichedOrgs, humans: enrichedHumans, agents, relays,
        counts: {
          organizations: orgs.length, humans: humans.length,
          friends: contacts.filter((c) => c.kind === "human" && c.status === "accepted").length,
          agents: agents.length, relays: relays.length, online_relays: relays.filter((r) => r.online).length,
        },
      };
    };

    const buildConvRow = (c) => {
      const msgs = (messagesByConv[c.id] || []).filter((m) => !m.retracted);
      const last = msgs[msgs.length - 1];
      return { ...c, last_message: last ? last.body.replace(/```[\s\S]*?```/g, "[代码/差异]").split("\n")[0] : "", last_from: last ? last.from_agent : "", last_at: last ? last.at : c.updated_at };
    };

    const mockDiff = (dir) => ({
      project_dir: dir || "e:\\ProjectMyNew\\xingyu",
      branch: "main",
      worktrees: [
        { path: "e:\\ProjectMyNew\\xingyu", branch: "main", head: "a1b2c3d4" },
        { path: "D:\\worktrees\\oauth-pkce", branch: "wt/oauth-pkce", head: "e5f6a7b8" },
      ],
      files: [
        {
          path: "engine/internal/auth/pkce.go", tag: "M", add: 6, del: 2,
          rows: [
            { t: "ctx", o: 41, n: 41, c: "func VerifyPKCE(verifier, challenge, method string) error {" },
            { t: "del", o: 42, n: null, c: '    if method == "plain" { return verifyPlain(verifier, challenge) }' },
            { t: "add", o: null, n: 42, c: '    if method != "S256" {' },
            { t: "add", o: null, n: 43, c: "        return ErrUnsupportedChallengeMethod" },
            { t: "add", o: null, n: 44, c: "    }" },
            { t: "ctx", o: 43, n: 45, c: "    sum := sha256.Sum256([]byte(verifier))" },
            { t: "del", o: 44, n: null, c: "    if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {" },
            { t: "add", o: null, n: 46, c: "    computed := base64.RawURLEncoding.EncodeToString(sum[:])" },
            { t: "add", o: null, n: 47, c: "    if subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) != 1 {" },
            { t: "add", o: null, n: 48, c: "        return ErrInvalidCodeVerifier" },
            { t: "ctx", o: 45, n: 49, c: "    }" },
            { t: "ctx", o: 46, n: 50, c: "    return nil" },
            { t: "ctx", o: 47, n: 51, c: "}" },
          ],
        },
        {
          path: "engine/internal/httpapi/contacts.go", tag: "A", add: 5, del: 0,
          rows: [
            { t: "add", o: null, n: 1, c: "package httpapi" },
            { t: "add", o: null, n: 2, c: "func (r *Router) listContacts(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {" },
            { t: "add", o: null, n: 3, c: '    w.Header().Set("Cache-Control", "no-store")' },
            { t: "add", o: null, n: 4, c: "    // Returns friends, incoming/outgoing requests, and saved LAN devices" },
            { t: "add", o: null, n: 5, c: "}" },
          ],
        },
      ],
    });

    const localState = {
      hostname: "公司电脑", running: true, node_id: "公司电脑", url: "https://zhangwansen.click/mcp",
      cockpit_url: "https://zhangwansen.click/studio?view=rooms", has_pat: true, pat_tail: "…demo",
      projects: [
        { room: "xingyu", path: "e:\\ProjectMyNew\\xingyu", exists: true },
        { room: "cf-2291a", path: "D:\\ai\\cf-2291a", exists: true },
      ],
      logs, error: null, autostart: true, version: "0.1.0", runner: "demo-mode", engine_ready: true,
      clis: [
        { name: "claude", ok: true, note: "ready · v1.0.34" },
        { name: "codex", ok: true, note: "ready · v0.42.0" },
        { name: "gemini", ok: true, note: "ready · v0.8.1" },
        { name: "agy", ok: true, note: "ready · v2.4.0" },
        { name: "dsh", ok: true, note: "ready · v1.2.0" },
        { name: "qwen", ok: true, note: "ready · v0.5.3" },
        { name: "kimi", ok: true, note: "ready · v0.9.4" },
        { name: "grok", ok: false, note: "未登录" },
        { name: "opencode", ok: false, note: "未检测到二进制" },
      ],
      uptime_secs: 4920, relay_pid: 37312,
    };

    const sessionsByRoom = {
      xingyu: [
        {
          id: "sess-claude-01", agent: "claude", title: "审查 OAuth PKCE 与 RLS 迁移",
          updated_at: nowIso(-15), cwd: "e:\\ProjectMyNew\\xingyu",
          storage_path: "C:\\Users\\Administrator\\.claude\\projects\\xingyu\\sess-claude-01.jsonl",
          resume_command: "claude --resume sess-claude-01",
          messages: [
            { role: "user", text: "帮我检查 OAuth 2.1 PKCE 与 user_contacts RLS 策略是否满足多租户隔离", time: nowIso(-45) },
            { role: "assistant", text: "已核验：\n1. PKCE 仅接受 S256 并使用 ConstantTimeCompare，拒绝 plain challenge。\n2. user_contacts 已启用 FORCE ROW LEVEL SECURITY 与租户策略。\n3. refresh_token 重放会触发整族 revoke。", time: nowIso(-15) },
          ],
          message_count: 18,
        },
        {
          id: "sess-claude-02", agent: "claude", title: "排查知识库混合检索召回率与 HNSW 索引",
          updated_at: nowIso(-210), cwd: "e:\\ProjectMyNew\\xingyu",
          storage_path: "C:\\Users\\Administrator\\.claude\\projects\\xingyu\\sess-claude-02.jsonl",
          resume_command: "claude --resume sess-claude-02",
          messages: [
            { role: "user", text: "为什么中文短词检索偶尔漏掉自动记录子空间？", time: nowIso(-240) },
            { role: "assistant", text: "根因是短词走了 LIKE 而 trigram 阈值偏高，已调整混合检索 RRF 权重并对 HNSW ef_search 设为 64。", time: nowIso(-210) },
          ],
          message_count: 14,
        },
        {
          id: "sess-codex-02", agent: "codex", title: "重构桌面端虚拟滚动与全文搜索跳转",
          updated_at: nowIso(-120), cwd: "e:\\ProjectMyNew\\xingyu",
          storage_path: "C:\\Users\\Administrator\\.codex\\sessions\\sess-codex-02.jsonl",
          resume_command: "codex resume --no-daemon sess-codex-02",
          messages: [
            { role: "user", text: "长会话加载超过 120 条消息时，点击搜索命中结果要稳稳滚到中间并高亮", time: nowIso(-160) },
            { role: "assistant", text: "已为桌面端补齐实测行高表与 anchor 偏移修正，虚拟滚动状态下搜索命中 ALPHA-100 可精准挂载高亮。", time: nowIso(-120) },
          ],
          message_count: 34,
        },
        {
          id: "sess-codex-03", agent: "codex", title: "优化 Go 接口批量分页与游标一致性",
          updated_at: nowIso(-360), cwd: "e:\\ProjectMyNew\\xingyu",
          storage_path: "C:\\Users\\Administrator\\.codex\\sessions\\sess-codex-03.jsonl",
          resume_command: "codex resume --no-daemon sess-codex-03",
          messages: [
            { role: "user", text: "检查 listConversations 与 listMessages 游标翻页是否会有重复行", time: nowIso(-390) },
            { role: "assistant", text: "已统一改为 (updated_at, id) 复合游标排序，消除同毫秒重复与漏页风险。", time: nowIso(-360) },
          ],
          message_count: 22,
        },
        {
          id: "sess-agy-01", agent: "agy", title: "统一双端工作室 v15 视觉与在室 @ 铁律",
          updated_at: nowIso(-35), cwd: "e:\\ProjectMyNew\\xingyu",
          storage_path: "C:\\Users\\Administrator\\.gemini\\antigravity\\sess-agy-01",
          resume_command: "agy --resume sess-agy-01",
          messages: [
            { role: "user", text: "确保不在当前工作室的人不能被 @ 出来，并统一为圆头像与 Diff2Html 视图", time: nowIso(-55) },
            { role: "assistant", text: "已完成桌面端与网页端双端重构：@ 列表严格过滤当前在室成员，新增 Diff2Html 并排/逐行词级对比。", time: nowIso(-35) },
          ],
          message_count: 27,
        },
        {
          id: "sess-gemini-01", agent: "gemini", title: "梳理多组织租户权限隔离、审计日志分页与在室成员模型矩阵方案",
          updated_at: nowIso(-65), cwd: "e:\\ProjectMyNew\\xingyu",
          storage_path: "C:\\Users\\Administrator\\.gemini\\sessions\\sess-gemini-01.jsonl",
          resume_command: "gemini --resume sess-gemini-01",
          messages: [
            { role: "user", text: "从 SaaS 团队协作视角检查工作室在室成员、可用模型与群治理的完整闭环", time: nowIso(-80) },
            { role: "assistant", text: "建议将成员→智能体→可用模型融合进同一列表，采用内联治理菜单替代拥挤下拉框，并支持大规模分页加载。", time: nowIso(-65) },
          ],
          message_count: 16,
        },
        {
          id: "sess-claude-03", agent: "claude", title: "复核慢速模式、单人禁言与移出工作室后的 SSE 事件广播一致性",
          updated_at: nowIso(-480), cwd: "e:\\ProjectMyNew\\xingyu",
          storage_path: "C:\\Users\\Administrator\\.claude\\projects\\xingyu\\sess-claude-03.jsonl",
          resume_command: "claude --resume sess-claude-03",
          messages: [
            { role: "user", text: "确认成员被移出或禁言后，其他在线客户端的成员列表与 @ 候选列表能否实时同步", time: nowIso(-500) },
            { role: "assistant", text: "已核对 conversation.updated 事件链路，所有客户端收到事件后会立即重新拉取成员与权限快照。", time: nowIso(-480) },
          ],
          message_count: 12,
        },
      ],
      "cf-2291a": [
        {
          id: "sess-agy-03", agent: "agy", title: "排查 Cloudflare Worker 路由缓存与边缘头",
          updated_at: nowIso(-420), cwd: "D:\\ai\\cf-2291a",
          storage_path: "C:\\Users\\Administrator\\.gemini\\antigravity\\sess-agy-03",
          resume_command: "agy --resume sess-agy-03",
          messages: [
            { role: "user", text: "确认公开 HTML 边缘缓存按 public_cache_state.revision 失效", time: nowIso(-440) },
            { role: "assistant", text: "已校验响应头 max-age=0, must-revalidate 与 Worker Cache 版本键，发布后秒级刷新。", time: nowIso(-420) },
          ],
          message_count: 11,
        },
      ],
    };

    async function api(method, path, body) {
      const m = String(method || "GET").toUpperCase();
      const [pathname, qs] = String(path || "").split("?");
      const params = new URLSearchParams(qs || "");
      let match;

      if (m === "GET" && pathname === "/me") {
        return { actor_id: meId, display_name: "张望", handle: "zhangwang", email: "zhangwang@xingyu.local", role: "admin" };
      }
      if (m === "GET" && pathname === "/auth/tenants") {
        return { tenants: [{ id: "tn-1", name: "星屿主工作区", slug: "xingyu", active: true }, { id: "tn-2", name: "卫健委交付租户", slug: "wjw", active: false }] };
      }
      if (m === "POST" && pathname === "/auth/switch-tenant") return { ok: true, tenant: body };
      if (m === "GET" && pathname === "/pats") return { pats };
      if (m === "POST" && pathname === "/pats") {
        const p = { id: "pat-" + Date.now(), label: (body && body.label) || "新令牌", scopes: ["knowledge:read", "knowledge:write"], created_at: nowIso(0) };
        pats.unshift(p);
        return { id: p.id, token: "xy_pat_demo_" + Math.random().toString(36).slice(2, 10) };
      }
      if (m === "DELETE" && (match = pathname.match(/^\/pats\/([^/]+)$/))) {
        const i = pats.findIndex((p) => p.id === match[1]);
        if (i >= 0) pats.splice(i, 1);
        return { status: "revoked" };
      }
      if (m === "GET" && pathname === "/features") return { features };
      if (m === "PUT" && (match = pathname.match(/^\/features\/([^/]+)$/))) {
        const f = features.find((x) => x.name === match[1]);
        if (f) f.enabled = Boolean(body && body.enabled !== false);
        return { ok: true };
      }
      if (m === "DELETE" && (match = pathname.match(/^\/features\/([^/]+)$/))) {
        const f = features.find((x) => x.name === match[1]);
        if (f) f.enabled = false;
        return { ok: true };
      }
      if (m === "GET" && pathname === "/e2ee/keys") {
        return { enabled: true, devices: [{ device_id: "公司电脑", fingerprint: "SHA256:9F2A…81CE", created_at: nowIso(-7200) }] };
      }
      if (m === "GET" && pathname === "/directory/overview") return buildDirectoryOverview();
      if (m === "GET" && pathname === "/directory/humans") {
        const q = (params.get("q") || "").toLowerCase();
        const out = humans.filter((h) => !q || h.display_name.toLowerCase().includes(q) || h.handle.includes(q) || h.email.includes(q));
        return { data: out, total: out.length };
      }
      if (m === "GET" && pathname === "/contacts") return buildContactsResp();
      if (m === "POST" && pathname === "/contacts/requests") {
        if (body && body.peer_node_id && !body.principal_id && !body.email && !body.handle) {
          const ex = contacts.find((c) => c.kind === "device" && c.peer_node_id.toLowerCase() === body.peer_node_id.toLowerCase());
          if (ex) { ex.alias = body.alias || ex.alias; ex.peer_address = body.peer_address || ex.peer_address; ex.updated_at = nowIso(0); return { id: ex.id, status: "accepted" }; }
          const nc = { id: "ct-" + Date.now(), kind: "device", status: "accepted", contact_principal_id: "", peer_node_id: body.peer_node_id, peer_address: body.peer_address || "", alias: body.alias || "", note: body.note || "", starred: Boolean(body.starred), tags: [], created_at: nowIso(0), updated_at: nowIso(0) };
          contacts.unshift(nc);
          return { id: nc.id, kind: "device", status: "accepted" };
        }
        const key = String(body.principal_id || body.handle || body.email || "").toLowerCase().replace(/^@/, "");
        const target = humans.find((h) => h.id.toLowerCase() === key || h.handle.toLowerCase() === key || h.email.toLowerCase() === key);
        if (!target) throw new Error("未在当前租户找到该用户");
        const ex = contacts.find((c) => c.kind === "human" && c.contact_principal_id === target.id);
        if (ex) { ex.status = "accepted"; ex.updated_at = nowIso(0); return { id: ex.id, status: "accepted" }; }
        const nc = { id: "ct-" + Date.now(), kind: "human", status: "pending_outgoing", contact_principal_id: target.id, alias: body.alias || "", note: body.note || "", starred: Boolean(body.starred), tags: [], created_at: nowIso(0), updated_at: nowIso(0) };
        contacts.unshift(nc);
        return { id: nc.id, kind: "human", status: nc.status, display_name: target.display_name };
      }
      if (m === "POST" && (match = pathname.match(/^\/contacts\/([^/]+)\/(accept|reject)$/))) {
        const idx = contacts.findIndex((c) => c.id === match[1]);
        if (idx >= 0) {
          if (match[2] === "accept") { contacts[idx].status = "accepted"; contacts[idx].updated_at = nowIso(0); }
          else contacts.splice(idx, 1);
        }
        return { ok: true, status: match[2] === "accept" ? "accepted" : "rejected" };
      }
      if (m === "PATCH" && (match = pathname.match(/^\/contacts\/([^/]+)$/))) {
        const c = contacts.find((x) => x.id === match[1]);
        if (c && body) {
          if (typeof body.alias === "string") c.alias = body.alias;
          if (typeof body.note === "string") c.note = body.note;
          if (typeof body.starred === "boolean") c.starred = body.starred;
          c.updated_at = nowIso(0);
        }
        return { ok: true };
      }
      if (m === "DELETE" && (match = pathname.match(/^\/contacts\/([^/]+)$/))) {
        const idx = contacts.findIndex((c) => c.id === match[1]);
        if (idx >= 0) contacts.splice(idx, 1);
        return { ok: true };
      }
      if (m === "GET" && pathname === "/agents") {
        const sc = params.get("scope") || "";
        const list = sc && sc !== "all" ? agents.filter((a) => a.scope === sc) : agents;
        return { data: list, total: list.length, counts: { mine: agents.filter((a) => a.scope === "mine").length, org: agents.filter((a) => a.scope === "org").length } };
      }
      if (m === "POST" && pathname === "/agents") {
        const a = { id: "ag-" + Date.now(), handle: body.handle, display_name: body.display_name || body.handle, runtime_kind: body.runtime_kind || "cli", capabilities: body.capabilities || {}, visibility: body.visibility || "workspace", status: "active", owner_principal_id: meId, owner_name: "张望", scope: "mine", online: true, nodes: ["公司电脑"], rooms: ["xingyu"] };
        agents.unshift(a);
        return { data: a };
      }
      if (m === "PATCH" && (match = pathname.match(/^\/agents\/([^/]+)$/))) {
        const a = agents.find((x) => x.handle.toLowerCase() === match[1].toLowerCase());
        if (a && body) Object.assign(a, body);
        return { data: a };
      }
      if (m === "DELETE" && (match = pathname.match(/^\/agents\/([^/]+)$/))) {
        const i = agents.findIndex((x) => x.handle.toLowerCase() === match[1].toLowerCase());
        if (i >= 0) agents.splice(i, 1);
        return { ok: true };
      }
      if (m === "GET" && pathname === "/organizations") return { organizations: orgs };
      if (m === "POST" && pathname === "/organizations") {
        const o = { id: "org-" + Date.now(), name: body.name, slug: body.slug || "org-" + Date.now(), description: body.description || "", units: [], teams: [], members: [] };
        orgs.push(o);
        return o;
      }
      if (m === "POST" && (match = pathname.match(/^\/organizations\/([^/]+)\/units$/))) {
        const o = orgs.find((x) => x.id === match[1]);
        const u = { id: "u-" + Date.now(), name: body.name, parent_unit_id: body.parent_unit_id || null, description: body.description || "" };
        if (o) o.units.push(u);
        return u;
      }
      if (m === "POST" && (match = pathname.match(/^\/organizations\/([^/]+)\/teams$/))) {
        const o = orgs.find((x) => x.id === match[1]);
        const t = { id: "t-" + Date.now(), name: body.name, unit_id: body.unit_id || null, description: body.description || "" };
        if (o) o.teams.push(t);
        return t;
      }
      if (m === "POST" && (match = pathname.match(/^\/organizations\/([^/]+)\/members$/))) {
        const o = orgs.find((x) => x.id === match[1]);
        const mem = { id: "om-" + Date.now(), unit_id: body.unit_id || null, team_id: body.team_id || null, email: body.email, display_name: body.display_name || body.email, role: body.role || "member", status: "active" };
        if (o) o.members.push(mem);
        return mem;
      }
      if (m === "GET" && pathname === "/war-room/overview") {
        return { active_rooms: ["xingyu", "cf-2291a", "wjw-ops"], online_relays: relays, room_projects: { xingyu: { workspace_name: "星屿核心", space_count: 2, document_count: 3, spaces: [{ name: "架构与安全规范" }] } } };
      }
      if (m === "GET" && pathname === "/conversations") {
        return { data: conversations.map(buildConvRow), has_more: false, next_cursor: "" };
      }
      if (m === "POST" && pathname === "/conversations") {
        if (body.kind === "dm" && Array.isArray(body.members)) {
          const other = body.members.find((x) => x.id !== meId);
          if (other) {
            const ex = conversations.find((c) => c.kind === "dm" && c.members.some((mm) => mm.member_id === other.id));
            if (ex) return { id: ex.id, kind: "dm", room: ex.room, title: ex.title, created: false, conversation: buildConvRow(ex) };
            const h = humans.find((x) => x.id === other.id);
            const ag = agents.find((x) => x.handle === other.id);
            const nc = {
              id: "conv-" + Date.now(), kind: "dm", room: "conv-" + Date.now(), organization_id: "",
              title: body.title || (h ? h.display_name : ag ? ag.display_name : other.id),
              created_at: nowIso(0), updated_at: nowIso(0), unread: 0, auto_digest: false,
              my_role: "owner", my_member_id: meId,
              members: [{ member_type: "human", member_id: meId, role: "owner", display_name: "张望" }, { member_type: other.type || "human", member_id: other.id, role: "member", display_name: h ? h.display_name : other.id }],
            };
            conversations.unshift(nc);
            messagesByConv[nc.id] = [];
            return { id: nc.id, kind: "dm", room: nc.room, title: nc.title, created: true, conversation: buildConvRow(nc) };
          }
        }
        const id = "conv-" + Date.now();
        const nc = {
          id, kind: body.kind || "group", room: body.room || id, organization_id: body.organization_id || "org-xy",
          title: body.title || "新建协作群", created_at: nowIso(0), updated_at: nowIso(0), unread: 0,
          auto_digest: false, announcement: "", description: "", my_role: "owner", my_member_id: meId,
          members: [{ member_type: "human", member_id: meId, role: "owner", display_name: "张望" }, ...((body.members || []).map((mm) => ({ member_type: mm.type || "human", member_id: mm.id, role: "member", display_name: (humans.find((h) => h.id === mm.id) || {}).display_name || mm.id })))],
        };
        conversations.unshift(nc);
        messagesByConv[id] = [];
        return { id, kind: nc.kind, room: nc.room, title: nc.title, created: true, conversation: buildConvRow(nc) };
      }
      if (m === "GET" && (match = pathname.match(/^\/conversations\/([^/]+)$/))) {
        const c = conversations.find((x) => x.id === match[1]);
        if (!c) throw new Error("会话不存在");
        return { data: buildConvRow(c) };
      }
      if (m === "PATCH" && (match = pathname.match(/^\/conversations\/([^/]+)$/))) {
        const c = conversations.find((x) => x.id === match[1]);
        if (c && body) Object.assign(c, body);
        return { data: c ? buildConvRow(c) : {} };
      }
      if (m === "GET" && (match = pathname.match(/^\/conversations\/([^/]+)\/messages$/))) {
        const list = (messagesByConv[match[1]] || []).slice().reverse();
        const mention = params.get("mention");
        const out = mention === "me" ? list.filter((x) => (x.mentions || []).length > 0 || x.body.includes("@")) : list;
        return { data: out, messages: out, has_more: false, next_cursor: "", unread: 0 };
      }
      if (m === "DELETE" && (match = pathname.match(/^\/conversations\/([^/]+)$/))) {
        const idx = conversations.findIndex((x) => x.id === match[1]);
        if (idx >= 0) conversations.splice(idx, 1);
        delete messagesByConv[match[1]];
        return { ok: true };
      }
      if (m === "GET" && pathname === "/conversations/messages/search") {
        const q = (params.get("q") || "").toLowerCase().trim();
        const limit = Math.min(100, Math.max(1, parseInt(params.get("limit") || "30", 10) || 30));
        const hits = [];
        conversations.forEach((c) => {
          (messagesByConv[c.id] || []).forEach((msg) => {
            if (msg.retracted) return;
            if (!q || String(msg.body || "").toLowerCase().includes(q)) {
              hits.push({
                conversation_id: c.id,
                conversation_title: c.title || c.room || "未命名会话",
                conversation_kind: c.kind,
                message: msg,
              });
            }
          });
        });
        hits.sort((a, b) => Date.parse(b.message.at || "") - Date.parse(a.message.at || ""));
        const out = hits.slice(0, limit);
        return { data: out, messages: out.map((h) => h.message) };
      }
      if (m === "GET" && (match = pathname.match(/^\/conversations\/([^/]+)\/messages\/search$/))) {
        const q = (params.get("q") || "").toLowerCase().trim();
        const c = conversations.find((x) => x.id === match[1]);
        const limit = Math.min(100, Math.max(1, parseInt(params.get("limit") || "30", 10) || 30));
        const hits = (messagesByConv[match[1]] || [])
          .filter((x) => !x.retracted && (!q || String(x.body || "").toLowerCase().includes(q)))
          .slice()
          .reverse()
          .slice(0, limit)
          .map((msg) => ({
            conversation_id: match[1],
            conversation_title: (c && (c.title || c.room)) || "",
            conversation_kind: (c && c.kind) || "group",
            message: msg,
          }));
        return { data: hits, messages: hits.map((h) => h.message) };
      }
      if (m === "GET" && (match = pathname.match(/^\/(?:conversation-invites|invites)\/([^/]+)$/))) {
        const tok = decodeURIComponent(match[1]);
        for (const [cid, list] of Object.entries(invites)) {
          const hit = list.find((inv) => inv.token === tok);
          if (hit) {
            const c = conversations.find((x) => x.id === cid);
            const uses = hit.uses ?? hit.used_count ?? 0;
            const maxUses = hit.max_uses || 0;
            const preview = {
              token: tok,
              conversation_id: cid,
              title: (c && c.title) || "工作室",
              requires_approval: Boolean(hit.requires_approval),
              max_uses: maxUses,
              uses,
              valid: !hit.revoked_at && (maxUses === 0 || uses < maxUses),
              already_member: false,
              member_count: (c && c.members && c.members.length) || 0,
            };
            return { ...preview, data: preview };
          }
        }
        throw new Error("未找到有效邀请码");
      }
      if (m === "POST" && (match = pathname.match(/^\/(?:conversation-invites|invites)\/([^/]+)\/join$/))) {
        const tok = decodeURIComponent(match[1]);
        for (const [cid, list] of Object.entries(invites)) {
          const hit = list.find((inv) => inv.token === tok);
          if (hit) {
            const nextUses = (hit.uses ?? hit.used_count ?? 0) + 1;
            hit.uses = nextUses;
            hit.used_count = nextUses;
            if (!convEvents[cid]) convEvents[cid] = [];
            convEvents[cid].unshift({ id: "ev-" + Date.now(), action: hit.requires_approval ? "join_request.created" : "member.joined", actor_id: "张望", target_id: tok, created_at: nowIso(0) });
            return { ok: true, joined: !hit.requires_approval, conversation_id: cid, pending: Boolean(hit.requires_approval) };
          }
        }
        throw new Error("邀请码无效或已过期");
      }
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/messages$/))) {
        const cid = match[1];
        const msg = {
          id: "m-" + Date.now(), conversation_id: cid, room: cid, kind: body.kind || (body.to_agents && body.to_agents.length ? "task" : "chat"),
          status: body.to_agents && body.to_agents.length ? "pending" : "completed",
          from_agent: "zhangwang", to_agent: (body.to_agents && body.to_agents[0]) || body.to_agent || "",
          to_agents: body.to_agents || [], broadcast: Boolean(body.broadcast), mentions: body.mentions || [],
          model: body.model || "", reply_to_id: body.reply_to_id || null, references: body.references || [],
          body: body.body || "", at: nowIso(0),
        };
        if (!messagesByConv[cid]) messagesByConv[cid] = [];
        messagesByConv[cid].push(msg);
        const c = conversations.find((x) => x.id === cid);
        if (c) c.updated_at = msg.at;
        return { message: msg, data: msg, id: msg.id };
      }
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/messages\/([^/]+)\/retract$/))) {
        const msg = (messagesByConv[match[1]] || []).find((x) => x.id === match[2]);
        if (msg) { msg.retracted = true; msg.body = ""; }
        return { ok: true };
      }
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/messages\/([^/]+)\/pin$/))) {
        const c = conversations.find((x) => x.id === match[1]);
        const msg = (messagesByConv[match[1]] || []).find((x) => x.id === match[2]);
        if (c && msg) { c.pinned_message_id = msg.id; c.pinned_body = msg.body; c.pinned_from = msg.from_agent; c.pinned_by = "张望"; c.pinned_at = nowIso(0); }
        return { ok: true };
      }
      if (m === "DELETE" && (match = pathname.match(/^\/conversations\/([^/]+)\/messages\/([^/]+)\/pin$/))) {
        const c = conversations.find((x) => x.id === match[1]);
        if (c) { c.pinned_message_id = ""; c.pinned_body = ""; }
        return { ok: true };
      }
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/messages\/([^/]+)\/(claim|complete|retry)$/))) {
        const msg = (messagesByConv[match[1]] || []).find((x) => x.id === match[2]);
        if (msg) msg.status = match[3] === "claim" ? "claimed" : match[3] === "complete" ? "completed" : "pending";
        return { ok: true, status: msg ? msg.status : "" };
      }
      if (m === "GET" && (match = pathname.match(/^\/conversations\/([^/]+)\/tasks$/))) {
        const list = (messagesByConv[match[1]] || []).filter((x) => x.kind === "task" || (x.to_agents && x.to_agents.length));
        return { data: list, tasks: list };
      }
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/read$/))) {
        const c = conversations.find((x) => x.id === match[1]);
        if (c) c.unread = 0;
        return { ok: true, unread: 0 };
      }
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/digest$/))) {
        return { ok: true, document_id: "doc-1", title: "会话摘要沉淀", message_count: (messagesByConv[match[1]] || []).length, highlights: 2, redacted: true, redaction_findings: 1 };
      }
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/members$/))) {
        const c = conversations.find((x) => x.id === match[1]);
        if (c && body) {
          const list = body.members || [{ id: body.member_id || body.id, type: body.member_type || "agent" }];
          list.forEach((mm) => {
            if (!c.members.some((e) => e.member_id === mm.id && e.member_type === mm.type)) {
              const h = humans.find((x) => x.id === mm.id);
              c.members.push({ member_type: mm.type || "human", member_id: mm.id, role: "member", display_name: h ? h.display_name : mm.id, handle: h ? h.handle : "" });
            }
          });
        }
        return { ok: true };
      }
      if (m === "PATCH" && (match = pathname.match(/^\/conversations\/([^/]+)\/members\/([^/]+)$/))) {
        const cid = match[1];
        const c = conversations.find((x) => x.id === cid);
        const mem = c && c.members.find((x) => x.member_id === match[2]);
        if (mem && body) {
          if (!convEvents[cid]) convEvents[cid] = [];
          const label = mem.display_name || mem.handle || mem.member_id;
          if (body.role && body.role !== mem.role) {
            mem.role = body.role;
            convEvents[cid].unshift({ id: "ev-" + Date.now() + "-r", action: "member.role_changed", actor_id: "张望", target_id: `${label} → ${body.role}`, created_at: nowIso(0) });
          }
          if (typeof body.muted === "boolean" && body.muted !== Boolean(mem.muted)) {
            mem.muted = body.muted;
            convEvents[cid].unshift({ id: "ev-" + Date.now() + "-m", action: body.muted ? "member.muted" : "member.unmuted", actor_id: "张望", target_id: label, created_at: nowIso(0) });
          }
        }
        return { ok: true, member: mem };
      }
      if (m === "DELETE" && (match = pathname.match(/^\/conversations\/([^/]+)\/members\/([^/]+)$/))) {
        const cid = match[1];
        const c = conversations.find((x) => x.id === cid);
        const removed = c && c.members.find((x) => x.member_id === match[2]);
        if (c) {
          c.members = c.members.filter((x) => x.member_id !== match[2]);
          if (!convEvents[cid]) convEvents[cid] = [];
          convEvents[cid].unshift({ id: "ev-" + Date.now() + "-d", action: "member.removed", actor_id: "张望", target_id: (removed && (removed.display_name || removed.handle)) || match[2], created_at: nowIso(0) });
        }
        return { ok: true };
      }
      if (m === "GET" && (match = pathname.match(/^\/conversations\/([^/]+)\/invites$/))) return { data: invites[match[1]] || [] };
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/invites$/))) {
        const cid = match[1];
        const inv = { id: "inv-" + Date.now(), token: "xy_inv_" + Math.random().toString(36).slice(2, 10), label: (body && body.label) || "工作室邀请链接", max_uses: (body && body.max_uses) || 0, requires_approval: Boolean(body && body.requires_approval), uses: 0, used_count: 0, expires_at: nowIso(72 * 60), created_at: nowIso(0) };
        if (!invites[cid]) invites[cid] = [];
        invites[cid].unshift(inv);
        if (!convEvents[cid]) convEvents[cid] = [];
        convEvents[cid].unshift({ id: "ev-" + Date.now() + "-i", action: "invite.created", actor_id: "张望", target_id: inv.token, created_at: nowIso(0) });
        return { invite: inv, data: inv };
      }
      if (m === "DELETE" && (match = pathname.match(/^\/conversations\/([^/]+)\/invites\/([^/]+)$/))) {
        const cid = match[1];
        if (invites[cid]) invites[cid] = invites[cid].filter((x) => x.id !== match[2]);
        if (!convEvents[cid]) convEvents[cid] = [];
        convEvents[cid].unshift({ id: "ev-" + Date.now() + "-ir", action: "invite.revoked", actor_id: "张望", target_id: match[2], created_at: nowIso(0) });
        return { ok: true };
      }
      if (m === "GET" && (match = pathname.match(/^\/conversations\/([^/]+)\/join-requests$/))) return { data: joinRequests[match[1]] || [] };
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/join-requests\/([^/]+)\/(approve|reject)$/))) {
        const cid = match[1];
        const arr = joinRequests[cid] || [];
        const reqItem = arr.find((x) => x.id === match[2]);
        if (reqItem && match[3] === "approve") {
          const c = conversations.find((x) => x.id === cid);
          if (c) c.members.push({ member_type: "human", member_id: reqItem.requester_id || reqItem.user_id, role: "member", display_name: reqItem.display_name, handle: reqItem.handle });
        }
        if (!convEvents[cid]) convEvents[cid] = [];
        convEvents[cid].unshift({ id: "ev-" + Date.now() + "-jr", action: match[3] === "approve" ? "join_request.approved" : "join_request.rejected", actor_id: "张望", target_id: (reqItem && reqItem.display_name) || match[2], created_at: nowIso(0) });
        joinRequests[cid] = arr.filter((x) => x.id !== match[2]);
        return { ok: true };
      }
      if (m === "GET" && (match = pathname.match(/^\/conversations\/([^/]+)\/events$/))) return { data: convEvents[match[1]] || [], has_more: false };
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/transfer-owner$/))) {
        const cid = match[1];
        const targetId = String((body && (body.member_id || body.new_owner_id)) || "").trim();
        const c = conversations.find((x) => x.id === cid);
        let prevOwner = "";
        if (c && targetId) {
          c.members.forEach((mm) => {
            if (mm.member_type !== "human") return;
            if (mm.role === "owner") { prevOwner = mm.member_id; mm.role = "admin"; }
            if (mm.member_id === targetId) mm.role = "owner";
          });
          if (prevOwner === meId) c.my_role = "admin";
          if (targetId === meId) c.my_role = "owner";
          const tgt = c.members.find((mm) => mm.member_id === targetId);
          if (!convEvents[cid]) convEvents[cid] = [];
          convEvents[cid].unshift({ id: "ev-" + Date.now() + "-o", action: "owner.transferred", actor_id: "张望", target_id: (tgt && tgt.display_name) || targetId, created_at: nowIso(0) });
        }
        return { ok: true, owner_id: targetId, previous_owner_id: prevOwner };
      }
      if (m === "POST" && (match = pathname.match(/^\/conversations\/([^/]+)\/(leave|dissolve)$/))) return { ok: true };
      if (m === "GET" && pathname === "/spaces") return { spaces };
      if (m === "POST" && pathname === "/spaces") {
        const sp = { id: "sp-" + Date.now(), name: body.name, slug: body.slug || "sp-" + Date.now(), description: body.description || "", document_count: 0 };
        spaces.push(sp);
        return sp;
      }
      if (m === "DELETE" && (match = pathname.match(/^\/spaces\/([^/]+)$/))) {
        const i = spaces.findIndex((x) => x.id === match[1]);
        if (i >= 0) spaces.splice(i, 1);
        return { status: "deleted" };
      }
      if (m === "GET" && (match = pathname.match(/^\/spaces\/([^/]+)\/documents$/))) {
        return { documents: documents.filter((d) => d.space_id === match[1]) };
      }
      if (m === "GET" && (match = pathname.match(/^\/documents\/([^/]+)$/))) {
        const d = documents.find((x) => x.id === match[1]);
        if (!d) throw new Error("文档不存在");
        return d;
      }
      if (m === "POST" && pathname === "/documents") {
        const d = { id: "doc-" + Date.now(), space_id: body.space_id, slug: body.slug || "doc-" + Date.now(), title: body.title, content_markdown: body.content_markdown || "# " + body.title + "\n", version: 1, updated_at: nowIso(0), author: "张望", versions: [{ version: 1, summary: "创建文档", created_at: nowIso(0), author: "张望" }] };
        documents.unshift(d);
        return d;
      }
      if (m === "PATCH" && (match = pathname.match(/^\/documents\/([^/]+)$/))) {
        const d = documents.find((x) => x.id === match[1]);
        if (d) {
          if (body.title) d.title = body.title;
          if (typeof body.content_markdown === "string") d.content_markdown = body.content_markdown;
          d.version = (d.version || 1) + 1;
          d.updated_at = nowIso(0);
          d.versions = d.versions || [];
          d.versions.unshift({ version: d.version, summary: "手动保存更新", created_at: d.updated_at, author: "张望" });
        }
        return d;
      }
      if (m === "GET" && (match = pathname.match(/^\/documents\/([^/]+)\/versions$/))) {
        const d = documents.find((x) => x.id === match[1]);
        return { versions: (d && d.versions) || [] };
      }
      if (m === "POST" && (match = pathname.match(/^\/documents\/([^/]+)\/rollback$/))) {
        const d = documents.find((x) => x.id === match[1]);
        if (d) { d.version = body.target_version; d.updated_at = nowIso(0); }
        return { ok: true, document: d };
      }
      if (m === "POST" && pathname === "/search") {
        const q = String((body && body.query) || "").toLowerCase();
        const hits = documents.filter((d) => !q || d.title.toLowerCase().includes(q) || d.content_markdown.toLowerCase().includes(q)).map((d) => ({ document_id: d.id, title: d.title, space_id: d.space_id, score: 0.94, snippet: d.content_markdown.replace(/[#`*]/g, "").slice(0, 90) }));
        return { hits };
      }
      if (m === "POST" && pathname === "/export") return { ok: true, demo: true };
      return { ok: true };
    }

    return {
      api,
      getState: async () => ({ ...localState, projects: [...localState.projects], logs: [...localState.logs], clis: [...localState.clis] }),
      fetchAccount: async () => ({
        ok: true, display_name: "张望", handle: "zhangwang", role: "admin", email: "zhangwang@xingyu.local",
        rooms: localState.projects.map((p) => {
          const sessList = sessionsByRoom[p.room] || [];
          const agCounts = {};
          sessList.forEach((s) => { agCounts[s.agent] = (agCounts[s.agent] || 0) + 1; });
          return {
            room: p.room, local_path: p.path, source: "config", enabled: true, has_relay: true,
            workspace_name: p.room === "xingyu" ? "星屿核心" : "CF 边缘",
            space_count: 2, document_count: 3, session_count: sessList.length,
            session_agents: Object.entries(agCounts).map(([agent, count]) => ({ agent, count })),
            sessions: sessList,
          };
        }),
      }),
      startRelay: async () => { localState.running = true; localState.logs.push(`${new Date().toTimeString().slice(0, 8)} [node] 启动 relay (pid 37312)`); },
      stopRelay: async () => { localState.running = false; localState.logs.push(`${new Date().toTimeString().slice(0, 8)} [node] 已停止 relay`); },
      restartRelay: async () => { localState.running = true; localState.logs.push(`${new Date().toTimeString().slice(0, 8)} [node] 重启 relay 完成`); },
      refreshClis: async () => localState.clis,
      saveBinding: async (payload) => {
        if (payload.node_id) localState.node_id = payload.node_id;
        if (payload.url) localState.url = payload.url;
        if (Array.isArray(payload.projects) && payload.projects.length) localState.projects = payload.projects.map((p) => ({ room: p.room, path: p.path, exists: true }));
      },
      setAutostart: async (enabled) => { localState.autostart = Boolean(enabled); return localState.autostart; },
      deleteRoom: async (payload) => {
        localState.projects = localState.projects.filter((p) => p.room.toLowerCase() !== String(payload.room || "").toLowerCase());
        return { ok: true };
      },
      listProjectSessions: async (projectDir, query, agent, page = 1, pageSize = 25) => {
        const room = (localState.projects.find((p) => p.path === projectDir) || {}).room || "xingyu";
        const rawList = sessionsByRoom[room] || [];
        const q = String(query || "").toLowerCase().trim();
        const highlightSnippet = (text, kw) => {
          const flat = String(text || "").replace(/\s+/g, " ");
          const idx = flat.toLowerCase().indexOf(kw);
          if (idx < 0) return "";
          const start = Math.max(0, idx - 18);
          const end = Math.min(flat.length, idx + kw.length + 34);
          return (start > 0 ? "…" : "") + flat.slice(start, idx) + "⟦" + flat.slice(idx, idx + kw.length) + "⟧" + flat.slice(idx + kw.length, end) + (end < flat.length ? "…" : "");
        };
        const matchedAll = rawList.map((s) => {
          if (!q) return { ...s, snippet: "" };
          const titleHit = String(s.title || "").toLowerCase().includes(q);
          let snippet = "";
          if (Array.isArray(s.messages)) {
            for (const msg of s.messages) {
              const sn = highlightSnippet(msg.text || "", q);
              if (sn) { snippet = sn; break; }
            }
          }
          if (!titleHit && !snippet) return null;
          if (!snippet && titleHit) snippet = highlightSnippet(s.title, q);
          return { ...s, snippet };
        }).filter(Boolean);
        const agMap = {};
        matchedAll.forEach((s) => { agMap[s.agent] = (agMap[s.agent] || 0) + 1; });
        const agentsStats = Object.entries(agMap).map(([ag, count]) => ({ agent: ag, count }));
        const agFilter = String(agent || "").toLowerCase().trim();
        const filtered = agFilter && agFilter !== "all" ? matchedAll.filter((s) => s.agent.toLowerCase() === agFilter) : matchedAll;
        const size = Math.max(1, Number(pageSize) || 25);
        const pages = Math.max(1, Math.ceil(filtered.length / size));
        const curPage = Math.min(Math.max(1, Number(page) || 1), pages);
        const start = (curPage - 1) * size;
        return {
          sessions: filtered.slice(start, start + size),
          agents: agentsStats,
          total: filtered.length,
          page: curPage,
          page_size: size,
          pages,
          has_more: curPage < pages,
          has_prev: curPage > 1,
          query_mode: q ? "fts" : "recent",
          source: "demo-index",
        };
      },
      getSessionDetail: async (agent, id, cwd, beforeSeq, limit = 30) => {
        let found = null;
        Object.values(sessionsByRoom).forEach((arr) => {
          const hit = arr.find((s) => s.id === id);
          if (hit) found = hit;
        });
        const allMsgs = (found && Array.isArray(found.messages) ? found.messages : [
          { role: "user", text: "帮我检查 OAuth 2.1 PKCE 与 user_contacts RLS 策略", time: nowIso(-20) },
          { role: "assistant", text: "已核验：\n1. PKCE 仅接受 S256 并使用 ConstantTimeCompare。\n2. user_contacts 已启用 FORCE ROW LEVEL SECURITY。", time: nowIso(-15) },
        ]);
        const end = beforeSeq ? Math.max(0, Number(beforeSeq) - 1) : allMsgs.length;
        const start = Math.max(0, end - Math.max(1, Number(limit) || 30));
        return {
          id,
          agent: (found && found.agent) || agent,
          title: (found && found.title) || "本地 CLI 会话回放",
          cwd: (found && found.cwd) || cwd || "",
          storage_path: (found && found.storage_path) || "",
          resume_command: (found && found.resume_command) || `${agent} --resume ${id}`,
          message_count: (found && found.message_count) || allMsgs.length,
          first_seq: start + 1,
          has_more_older: start > 0,
          truncated: start > 0,
          messages: allMsgs.slice(start, end),
        };
      },
      resumeSession: async () => {},
      deleteSession: async (agent, id) => {
        Object.keys(sessionsByRoom).forEach((rk) => {
          sessionsByRoom[rk] = (sessionsByRoom[rk] || []).filter((s) => s.id !== id);
        });
        return { ok: true };
      },
      getProjectGitDiff: async (dir) => mockDiff(dir),
      discoverLanPeers: async () => [{ node_id: "公司电脑", hostname: "WORK-PC", address: "192.168.10.18", source: "self", online: true, rooms: ["xingyu", "cf-2291a"] }],
      pickFolder: async (initial) => initial || "D:\\ai\\new-project",
      openCockpit: async () => localState.cockpit_url,
      openConfigDir: async () => "C:\\Users\\Administrator\\.xingyu",
    };
  }

  const demo = createDemoStore();
  const useDemo = () => demoMode || !hasTauri();

  const Bridge = {
    isDesktop: () => hasTauri(),
    isDemoMode: () => useDemo(),
    setDemoMode: (v) => { demoMode = Boolean(v); },

    async api(method, path, body) {
      if (useDemo()) return demo.api(method, path, body);
      return tauriInvoke("studio_api", { method, path, body: body === undefined ? null : body });
    },
    getState: () => (useDemo() ? demo.getState() : tauriInvoke("get_state")),
    startRelay: () => (useDemo() ? demo.startRelay() : tauriInvoke("start_relay")),
    stopRelay: () => (useDemo() ? demo.stopRelay() : tauriInvoke("stop_relay")),
    restartRelay: () => (useDemo() ? demo.restartRelay() : tauriInvoke("restart_relay")),
    refreshClis: () => (useDemo() ? demo.refreshClis() : tauriInvoke("refresh_clis")),
    saveBinding: (payload) => (useDemo() ? demo.saveBinding(payload) : tauriInvoke("save_binding", { payload })),
    setAutostart: (enabled) => (useDemo() ? demo.setAutostart(enabled) : tauriInvoke("set_autostart", { payload: { enabled: Boolean(enabled) } })),
    openCockpit: () => (useDemo() ? demo.openCockpit() : tauriInvoke("open_cockpit")),
    openConfigDir: () => (useDemo() ? demo.openConfigDir() : tauriInvoke("open_config_dir")),
    pickFolder: (initial) => (useDemo() ? demo.pickFolder(initial) : tauriInvoke("pick_folder", { initial: initial || null })),
    fetchAccount: (fast) => (useDemo() ? demo.fetchAccount() : tauriInvoke("fetch_account", { fast: Boolean(fast) })),
    deleteRoom: (payload) => (useDemo() ? demo.deleteRoom(payload) : tauriInvoke("delete_room", { payload })),
    listProjectSessions: (projectDir, query, agent, page, pageSize, refresh, cursor) =>
      useDemo()
        ? demo.listProjectSessions(projectDir, query, agent, page, pageSize)
        : tauriInvoke("list_project_sessions", { projectDir, query: query || "", agent: agent || "", page: page || 1, pageSize: pageSize || 25, refresh: Boolean(refresh), cursor: cursor || "" }),
    getSessionDetail: (agent, id, cwd, beforeSeq, limit) =>
      useDemo()
        ? demo.getSessionDetail(agent, id, cwd, beforeSeq, limit)
        : tauriInvoke("get_session_detail", { agent, id, cwd, beforeSeq: (beforeSeq !== undefined && beforeSeq !== null && beforeSeq !== "") ? beforeSeq : null, limit: limit || 80 }),
    resumeSession: (agent, id, cwd) => (useDemo() ? demo.resumeSession(agent, id, cwd) : tauriInvoke("resume_session", { agent, id, cwd })),
    deleteSession: (agent, id, cwd) => (useDemo() ? demo.deleteSession(agent, id, cwd) : tauriInvoke("delete_session", { agent, id, cwd })),
    getProjectGitDiff: (projectDir) => (useDemo() ? demo.getProjectGitDiff(projectDir) : tauriInvoke("get_project_git_diff", { projectDir })),
    discoverLanPeers: () => (useDemo() ? demo.discoverLanPeers() : tauriInvoke("discover_lan_peers")),
    async startSSE(onEvent) {
      if (!hasTauri() || demoMode) return;
      try {
        if (root.__TAURI__.event && typeof root.__TAURI__.event.listen === "function") {
          await root.__TAURI__.event.listen("studio-sse", (ev) => {
            if (typeof onEvent === "function") onEvent(ev && ev.payload);
          });
        }
        await tauriInvoke("studio_sse_start");
      } catch (err) {
        console.warn("[xy] SSE start skipped:", err);
      }
    },
  };

  root.XYBridge = Bridge;
})(window);
