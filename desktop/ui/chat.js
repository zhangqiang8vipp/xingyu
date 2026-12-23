/* =========================================================================
   星屿 XINGYU — Collaborative Chat Stage, Virtual Scroll & 3-Col @ Cascade
   Preserves #chatMessages / .chat-msg / .chat-vlist / .chat-vrow / is-virtual
   DOM hooks for chat-virt-check.cjs while supporting 1,000,000 stress rows.
========================================================================= */
(function (root) {
  "use strict";

  const { I, bSvg, esc, orgColor, resolveCliBrand, getModelsForBrand, renderHumanAvatar, renderCompositeAvatar, renderGroupMosaic, renderQrSvg, fmtTimeShort, fmtDateTime } = root.XYIcons;
  const Bridge = root.XYBridge;

  const S = () => root.XYApp;

  const state = {
    filter: "all",
    convSearchQuery: "",
    collapsedAgents: new Set(),
    mentionOnly: false,
    searchOpen: false,
    searchGlobal: false,
    searchQuery: "",
    searchSeq: 0,
    searchTimer: null,
    searchHits: null,
    replyTo: null,
    attachedRefs: [],       // [{ id, title }]
    attachedCliSession: null, // { agent, id, title, cwd }
    dispatchTargets: [],    // [{ ownerId, ownerName, agentHandle, agentName, brand, model, type:'agent'|'human'|'broadcast' }]
    inspectorOpen: false,
    inspectorTab: "members",
    inspSessQuery: "",
    inspSessAgent: "",
    inspSessDetail: null,
    inspSessList: [],
    taskFilter: "all",
    tasks: [],
    joinRequests: [],
    invites: [],
    events: [],
    eventsHasMore: false,
    messages: [],
    hasMoreOlder: false,
    olderCursor: "",
    stressCount: 0,
    stressScrollBound: false,
    mpOpen: false,
    mpCol: 0,               // 0=people, 1=agents, 2=models
    mpPeopleIdx: 0,
    mpAgentIdx: 0,
    mpModelIdx: 0,
    mpQuery: "",
    slashOpen: false,
    slashDocs: [],
    slashIdx: 0,
    slashQuery: "",
    modelPopOpen: false,
    findQuery: "",
    findOrgId: "",
    findLimit: 60,
    collabSub: null,         // { type:'human'|'agent', id, handle, name } | null
    autoVirtBound: false,
    vlistHeights: new Map(),
    extractedDiffs: [],
  };

  function highlightMatchesHtml(text, q) {
    const raw = String(text || "");
    const kw = String(q || "").trim();
    if (!kw) return esc(raw);
    const re = new RegExp(kw.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "ig");
    let out = "";
    let last = 0;
    let m;
    while ((m = re.exec(raw))) {
      out += esc(raw.slice(last, m.index)) + "<mark>" + esc(m[0]) + "</mark>";
      last = m.index + m[0].length;
      if (!m[0].length) re.lastIndex++;
    }
    return out + esc(raw.slice(last));
  }

  function highlightBracketSnippet(text) {
    return esc(String(text || "")).replace(/⟦([\s\S]*?)⟧/g, "<mark>$1</mark>");
  }

  function auditActionLabel(action) {
    const map = {
      "conversation.created": "创建工作室",
      "conversation.updated": "更新设置",
      "conversation.dissolved": "解散工作室",
      "member.added": "添加成员",
      "member.joined": "通过邀请加入",
      "member.removed": "移出成员",
      "member.left": "退出工作室",
      "member.role_changed": "调整角色",
      "member.muted": "禁言成员",
      "member.unmuted": "解除禁言",
      "message.retracted": "撤回消息",
      "message.pinned": "置顶消息",
      "message.unpinned": "取消置顶",
      "owner.transferred": "转让负责人",
      "invite.created": "创建邀请链接",
      "invite.revoked": "撤销邀请链接",
      "join_request.created": "提交加入申请",
      "join_request.approved": "同意加入申请",
      "join_request.rejected": "拒绝加入申请",
    };
    return map[action] || action;
  }

  /* -----------------------------------------------------------------------
     Utilities: Resolve Humans/Agents/Orgs from Directory Overview
  ----------------------------------------------------------------------- */
  function findHumanByIdOrHandle(idOrHandle) {
    const app = S();
    const k = String(idOrHandle || "").toLowerCase().trim();
    if (!k) return null;
    const humans = (app.dir && app.dir.humans) || [];
    return humans.find((h) => String(h.id).toLowerCase() === k || String(h.handle || "").toLowerCase() === k || String(h.display_name || "").toLowerCase() === k) || null;
  }

  function findAgentByHandle(handle) {
    const app = S();
    const k = String(handle || "").toLowerCase().trim().replace(/^@/, "");
    const agents = (app.dir && app.dir.agents) || [];
    return agents.find((a) => String(a.handle || "").toLowerCase() === k) || null;
  }

  function findOrg(orgId) {
    const app = S();
    const orgs = (app.dir && app.dir.organizations) || [];
    return orgs.find((o) => o.id === orgId || o.slug === orgId) || null;
  }

  function activeConv() {
    const app = S();
    return app.conversations.find((c) => c.id === app.activeConvId) || null;
  }

  function convAvatar(c, sz = 36) {
    if (!c) return renderHumanAvatar("星", "xingyu", sz, false);
    if (c.kind === "dm") {
      const app = S();
      const myId = (app.me && app.me.actor_id) || (app.dir && app.dir.me_id) || "";
      const other = (c.members || []).find((m) => String(m.member_id).toLowerCase() !== String(myId).toLowerCase());
      if (other && other.member_type === "agent") {
        return renderCompositeAvatar(app.me && app.me.display_name || "我", other.member_id, sz);
      }
      const h = other ? findHumanByIdOrHandle(other.member_id) : null;
      return renderHumanAvatar((h && h.display_name) || c.title, c.id, sz, Boolean(h && h.online));
    }
    const items = (c.members || []).map((m) => ({
      type: m.member_type,
      id: m.member_id,
      name: m.display_name || m.handle || m.member_id,
    }));
    return renderGroupMosaic(items, c.title, sz);
  }

  /* -----------------------------------------------------------------------
     Sidebar: Multi-Org No-Switch Conversation List + Agent→Sessions Tree
  ----------------------------------------------------------------------- */
  function collectAgentSessionTree(query) {
    const app = S();
    const q = String(query || "").toLowerCase().trim();
    const groups = new Map();
    const ensure = (handle, label) => {
      const k = String(handle || "").toLowerCase().replace(/^@/, "");
      if (!k) return null;
      if (!groups.has(k)) {
        const prof = findAgentByHandle(k);
        groups.set(k, {
          handle: k,
          label: label || (prof && prof.display_name) || k,
          online: Boolean(prof && prof.online),
          convs: [],
          cliSessions: [],
        });
      }
      return groups.get(k);
    };
    ((app.dir && app.dir.agents) || []).forEach((a) => ensure(a.handle, a.display_name));
    (app.conversations || []).forEach((c) => {
      const cTitle = c.title || c.room || "未命名会话";
      const agMems = (c.members || []).filter((m) => m.member_type === "agent");
      agMems.forEach((m) => {
        const g = ensure(m.member_id, m.display_name);
        if (!g) return;
        if (q && !cTitle.toLowerCase().includes(q) && !g.label.toLowerCase().includes(q) && !g.handle.includes(q) && !String(c.last_message || "").toLowerCase().includes(q)) return;
        if (!g.convs.some((x) => x.id === c.id)) g.convs.push(c);
      });
    });
    const rooms = (app.account && app.account.rooms) || [];
    rooms.forEach((r) => {
      (r.sessions || []).forEach((s) => {
        const g = ensure(s.agent, s.agent);
        if (!g) return;
        const stitle = s.title || s.id;
        if (q && !stitle.toLowerCase().includes(q) && !g.label.toLowerCase().includes(q) && !g.handle.includes(q) && !String(r.room || "").toLowerCase().includes(q)) return;
        g.cliSessions.push({ ...s, room: r.room, local_path: r.local_path || "" });
      });
    });
    return [...groups.values()]
      .filter((g) => !q || g.convs.length > 0 || g.cliSessions.length > 0)
      .sort((a, b) => (b.convs.length + b.cliSessions.length) - (a.convs.length + a.cliSessions.length));
  }

  function renderConvRowHtml(c, activeId) {
    const active = c.id === activeId ? " active" : "";
    const unread = Number(c.unread) || 0;
    const title = c.title || c.room || "未命名会话";
    const preview = c.last_message ? `${c.last_from ? c.last_from + ": " : ""}${c.last_message}` : (c.announcement || "暂无消息");
    return `<div class="conv-item-wrap" data-conv-wrap="${esc(c.id)}">
      <button class="conv-row${active}" data-conv-id="${esc(c.id)}" title="${esc(title)}">
        ${convAvatar(c, 34)}
        <span class="conv-mid">
          <span class="conv-top">
            <span class="conv-name trunc">${esc(title)}</span>
            <span class="conv-time">${esc(fmtTimeShort(c.last_at || c.updated_at))}</span>
          </span>
          <span class="conv-bot">
            <span class="conv-preview trunc">${esc(preview)}</span>
            ${c.muted_all ? I.mute : ""}
            ${unread > 0 ? `<span class="unread-badge">${unread > 99 ? "99+" : unread}</span>` : ""}
          </span>
        </span>
      </button>
      <div class="conv-hover-acts">
        <button type="button" data-conv-ren="${esc(c.id)}" title="重命名会话" aria-label="重命名">✎</button>
        <button type="button" data-conv-del="${esc(c.id)}" title="删除会话" aria-label="删除">×</button>
      </div>
    </div>`;
  }

  function renderConvList() {
    const el = document.getElementById("convList");
    if (!el) return;
    const app = S();
    const badgeEl = document.getElementById("navChatBadge");
    const totalUnread = app.conversations.reduce((s, c) => s + (Number(c.unread) || 0), 0);
    if (badgeEl) {
      badgeEl.textContent = String(totalUnread);
      badgeEl.hidden = totalUnread === 0;
    }

    const q = String(state.convSearchQuery || "").toLowerCase().trim();

    if (state.filter === "agents") {
      const tree = collectAgentSessionTree(q);
      if (!tree.length) {
        el.innerHTML = `<div class="empty-block">未找到匹配的智能体或会话</div>`;
        return;
      }
      el.innerHTML = tree.map((g) => {
        const total = g.convs.length + g.cliSessions.length;
        const closed = state.collapsedAgents.has(g.handle);
        return `<div class="ag-tree-group">
          <button type="button" class="ag-tree-head" data-ag-toggle="${esc(g.handle)}" aria-expanded="${closed ? "false" : "true"}">
            <span>${closed ? "▸" : "▾"}</span>
            ${bSvg(g.handle, 14)}
            <span class="trunc">${esc(g.label)}</span>
            <span class="ag-tree-count">${total} 个会话</span>
          </button>
          ${closed ? "" : `<div class="ag-tree-list">
            ${g.convs.map((c) => `<button type="button" class="ag-sess-row${c.id === app.activeConvId ? " active" : ""}" data-conv-id="${esc(c.id)}" title="${esc(c.title || c.room)}">
              <span class="trunc" style="flex:1">${esc(c.title || c.room || "未命名会话")}</span>
              <span class="ag-sess-tag">${c.kind === "dm" ? "私聊" : "工作室"}</span>
            </button>`).join("")}
            ${g.cliSessions.map((s) => `<button type="button" class="ag-sess-row" data-cli-open-room="${esc(s.room)}" data-cli-open-path="${esc(s.local_path)}" data-cli-open-ag="${esc(s.agent)}" data-cli-open-id="${esc(s.id)}" title="${esc(s.title || s.id)}">
              <span class="trunc" style="flex:1">${esc(s.title || s.id)}</span>
              <span class="ag-sess-tag">本地·${esc(s.room)}</span>
            </button>`).join("")}
            ${total === 0 ? `<div class="muted-note" style="padding:3px 8px">暂无会话</div>` : ""}
          </div>`}
        </div>`;
      }).join("");

      el.querySelectorAll("[data-ag-toggle]").forEach((btn) => {
        btn.onclick = () => {
          const k = btn.dataset.agToggle;
          if (state.collapsedAgents.has(k)) state.collapsedAgents.delete(k);
          else state.collapsedAgents.add(k);
          renderConvList();
        };
      });
      el.querySelectorAll("[data-conv-id]").forEach((btn) => {
        btn.onclick = () => selectConversation(btn.dataset.convId);
      });
      el.querySelectorAll("[data-cli-open-id]").forEach((btn) => {
        btn.onclick = () => {
          if (root.XYDir && typeof root.XYDir.openProjectSession === "function") {
            root.XYDir.openProjectSession(btn.dataset.cliOpenRoom, btn.dataset.cliOpenPath, btn.dataset.cliOpenAg, btn.dataset.cliOpenId);
          }
        };
      });
      return;
    }

    let list = app.conversations.slice();
    if (state.filter === "unread") list = list.filter((c) => (c.unread || 0) > 0);
    else if (state.filter === "dm") list = list.filter((c) => c.kind === "dm");
    else if (state.filter === "group") list = list.filter((c) => c.kind === "group" || c.kind === "room");
    if (q) {
      list = list.filter((c) => {
        const memText = (c.members || []).map((m) => `${m.member_id || ""} ${m.display_name || ""} ${m.handle || ""}`).join(" ");
        return `${c.title || ""} ${c.room || ""} ${c.last_message || ""} ${memText}`.toLowerCase().includes(q);
      });
    }

    if (!list.length) {
      el.innerHTML = `<div class="empty-block">${q ? "未找到匹配的会话" : "暂无匹配会话"}<br><button class="btn-xs" style="margin-top:8px" id="btnEmptyNewConv">+ 新建对话</button></div>`;
      const btn = document.getElementById("btnEmptyNewConv");
      if (btn) btn.onclick = () => openNewChatModal();
      return;
    }

    const orgs = (app.dir && app.dir.organizations) || [];
    const buckets = [];
    orgs.forEach((o, idx) => {
      const items = list.filter((c) => c.kind !== "dm" && c.organization_id === o.id);
      if (items.length) buckets.push({ label: o.name, color: orgColor(o.id, idx), items });
    });
    const dms = list.filter((c) => c.kind === "dm");
    if (dms.length) buckets.push({ label: "好友与直连单聊", color: "var(--ok-dot)", items: dms });
    const knownOrgIds = new Set(orgs.map((o) => o.id));
    const others = list.filter((c) => c.kind !== "dm" && (!c.organization_id || !knownOrgIds.has(c.organization_id)));
    if (others.length) buckets.push({ label: "工作室与项目群", color: "var(--muted)", items: others });

    let html = "";
    buckets.forEach((b) => {
      html += `<div class="org-group-head"><span class="org-dot" style="background:${b.color}"></span><span class="trunc">${esc(b.label)}</span><span class="org-group-count">${b.items.length}</span></div>`;
      b.items.forEach((c) => { html += renderConvRowHtml(c, app.activeConvId); });
    });

    if (app.convHasMore && !q) {
      html += `<button class="conv-load-more" id="btnLoadMoreConvs">加载更多会话</button>`;
    }

    el.innerHTML = html;
    el.querySelectorAll(".conv-row").forEach((btn) => {
      btn.onclick = () => selectConversation(btn.dataset.convId);
    });
    el.querySelectorAll("[data-conv-ren]").forEach((btn) => {
      btn.onclick = (e) => {
        e.stopPropagation();
        startInlineRenameConv(btn.dataset.convRen);
      };
    });
    el.querySelectorAll("[data-conv-del]").forEach((btn) => {
      btn.onclick = async (e) => {
        e.stopPropagation();
        await deleteConversationById(btn.dataset.convDel);
      };
    });
    const moreBtn = document.getElementById("btnLoadMoreConvs");
    if (moreBtn) moreBtn.onclick = () => app.refreshConversations(true);
  }

  function startInlineRenameConv(convId) {
    const app = S();
    const c = app.conversations.find((x) => x.id === convId);
    if (!c) return;
    const wrap = document.querySelector(`[data-conv-wrap="${CSS.escape(String(convId))}"]`);
    const nameEl = wrap && wrap.querySelector(".conv-name");
    if (!nameEl) {
      // Fallback modal rename (e.g. triggered from chat header)
      app.openSheet({
        title: "重命名会话标题",
        body: `<div class="form-field"><label>新标题</label><input class="form-input" id="renConvInput" maxlength="80" value="${esc(c.title || c.room || "")}" /></div>`,
        foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnRenConvSave">保存</button>`,
        onMount: () => {
          const inp = document.getElementById("renConvInput");
          inp.focus(); inp.select();
          const save = async () => {
            const next = inp.value.trim();
            if (!next) return;
            await Bridge.api("PATCH", `/conversations/${encodeURIComponent(c.id)}`, { title: next });
            c.title = next;
            app.closeSheet();
            renderConvList();
            renderChatHeader();
            app.toast("已更新会话标题");
          };
          document.getElementById("btnRenConvSave").onclick = save;
          inp.onkeydown = (e) => { if (e.key === "Enter") save(); };
        },
      });
      return;
    }
    const inp = document.createElement("input");
    inp.type = "text";
    inp.className = "conv-rename-in";
    inp.maxLength = 80;
    inp.value = c.title || c.room || "";
    nameEl.replaceWith(inp);
    inp.focus();
    inp.select();
    let finished = false;
    const finish = async (save) => {
      if (finished) return;
      finished = true;
      const next = inp.value.trim();
      if (save && next && next !== (c.title || "")) {
        try {
          await Bridge.api("PATCH", `/conversations/${encodeURIComponent(c.id)}`, { title: next });
          c.title = next;
          if (app.activeConvId === c.id) renderChatHeader();
          app.toast("已更新会话标题");
        } catch (err) { app.toast("重命名失败：" + err.message); }
      }
      renderConvList();
    };
    inp.onclick = (e) => e.stopPropagation();
    inp.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Enter") { e.preventDefault(); finish(true); }
      else if (e.key === "Escape") { e.preventDefault(); finish(false); }
    };
    inp.onblur = () => finish(true);
  }

  async function deleteConversationById(convId) {
    const app = S();
    const c = app.conversations.find((x) => x.id === convId);
    if (!c) return;
    if (!window.confirm(`删除会话「${c.title || c.room || "未命名会话"}」？删除后将不再显示在列表中。`)) return;
    try {
      await Bridge.api("DELETE", `/conversations/${encodeURIComponent(c.id)}`);
      app.conversations = app.conversations.filter((x) => x.id !== c.id);
      if (app.activeConvId === c.id) {
        app.activeConvId = app.conversations[0] ? app.conversations[0].id : "";
        if (app.activeConvId) await selectConversation(app.activeConvId);
        else { state.messages = []; renderChatHeader(); renderMessages(false); }
      }
      renderConvList();
      app.toast("已删除会话");
    } catch (err) { app.toast("删除失败：" + err.message); }
  }

  /* -----------------------------------------------------------------------
     Select & Load Conversation
  ----------------------------------------------------------------------- */
  async function selectConversation(convId) {
    const app = S();
    if (!convId) return;
    state.stressCount = 0;
    document.getElementById("stressBanner").hidden = true;
    app.activeConvId = convId;
    app.switchView("chat");
    state.replyTo = null;
    state.searchHits = null;
    state.collabSub = null;
    state.messages = [];
    closePopovers();
    renderConvList();
    renderChatHeader();
    renderComposerReply();
    const box = document.getElementById("chatMessages");
    if (box) box.innerHTML = `<div class="empty-block">正在加载消息…</div>`;

    try {
      const q = state.mentionOnly ? "?limit=80&mention=me" : "?limit=80";
      const res = await Bridge.api("GET", `/conversations/${encodeURIComponent(convId)}/messages${q}`);
      const list = (res.messages || res.data || []).slice().reverse();
      state.messages = list;
      state.hasMoreOlder = Boolean(res.has_more);
      state.olderCursor = res.next_cursor || "";
      collectExtractedDiffs();
      renderMessages(true);
      const conv = activeConv();
      if (conv && conv.unread > 0) {
        conv.unread = 0;
        renderConvList();
        Bridge.api("POST", `/conversations/${encodeURIComponent(convId)}/read`, {}).catch(() => {});
      }
      if (state.inspectorOpen) loadInspectorData();
    } catch (err) {
      if (box) box.innerHTML = `<div class="empty-block">加载消息失败：${esc(err.message || err)}</div>`;
    }
  }

  function renderChatHeader() {
    const c = activeConv();
    const titleEl = document.getElementById("chatTitle");
    const subEl = document.getElementById("chatSub");
    const avaEl = document.getElementById("chatHeadAva");
    const pinEl = document.getElementById("pinStrip");
    const annEl = document.getElementById("announcementStrip");
    const modelBtn = document.getElementById("btnSessionModel");
    const mentionBtn = document.getElementById("btnFilterMention");
    const renameBtn = document.getElementById("btnRenameConv");

    if (mentionBtn) mentionBtn.classList.toggle("active", state.mentionOnly);
    if (renameBtn) {
      renameBtn.hidden = !c;
      renameBtn.onclick = c ? () => startInlineRenameConv(c.id) : null;
    }

    if (!c) {
      if (avaEl) avaEl.innerHTML = "";
      if (titleEl) titleEl.textContent = "协作会话";
      if (subEl) subEl.textContent = "选择一个会话或从右侧发起新对话";
      if (pinEl) pinEl.hidden = true;
      if (annEl) annEl.hidden = true;
      if (modelBtn) modelBtn.innerHTML = `${bSvg("codex", 13)}<span>默认模型</span>`;
      return;
    }

    if (avaEl) avaEl.innerHTML = convAvatar(c, 32);
    if (titleEl) titleEl.textContent = c.title || c.room || "未命名会话";
    const hCount = (c.members || []).filter((m) => m.member_type === "human").length;
    const aCount = (c.members || []).filter((m) => m.member_type === "agent").length;
    const org = findOrg(c.organization_id);
    const parts = [];
    if (org) parts.push(org.name);
    else if (c.kind === "dm") parts.push("直连单聊");
    else if (c.room) parts.push(`#${c.room}`);
    if (c.kind !== "dm") parts.push(`${hCount} 人，${aCount} 智能体`);
    if (c.archived) parts.push("已归档只读");
    if (subEl) subEl.textContent = parts.join(" · ");

    if (annEl) {
      if (c.announcement) {
        annEl.hidden = false;
        annEl.innerHTML = `<strong>公告</strong><span class="trunc" style="flex:1">${esc(c.announcement)}</span>`;
      } else {
        annEl.hidden = true;
      }
    }

    if (pinEl) {
      if (c.pinned_message_id && c.pinned_body) {
        pinEl.hidden = false;
        pinEl.innerHTML = `${I.pin}<span class="pin-strip-text trunc"><strong>置顶：</strong>${esc(c.pinned_body.replace(/\n/g, " "))}</span><button class="pin-link" id="btnJumpPin">定位</button><button class="icon-btn sm" id="btnUnpinStrip" title="取消置顶">${I.close}</button>`;
        document.getElementById("btnJumpPin").onclick = () => jumpToMessage(c.pinned_message_id);
        document.getElementById("btnUnpinStrip").onclick = async () => {
          try {
            await Bridge.api("DELETE", `/conversations/${encodeURIComponent(c.id)}/messages/${encodeURIComponent(c.pinned_message_id)}/pin`);
            c.pinned_message_id = "";
            c.pinned_body = "";
            renderChatHeader();
            S().toast("已取消置顶");
          } catch (err) { S().toast(err.message); }
        };
      } else {
        pinEl.hidden = true;
      }
    }

    if (modelBtn) {
      const mName = c.model || "gpt-5.3-codex";
      const fam = resolveCliBrand(mName);
      modelBtn.innerHTML = `${bSvg(fam, 13)}<span class="mono trunc">${esc(mName)}</span>${I.chevD}`;
    }
  }

  /* -----------------------------------------------------------------------
     Rich Message Body Parser (Inline Code, Command Traces, Unified Diffs, [[Doc]])
  ----------------------------------------------------------------------- */
  function collectExtractedDiffs() {
    const out = [];
    state.messages.forEach((m) => {
      if (m.retracted || !m.body) return;
      const re = /```(?:diff|patch)\n([\s\S]*?)```/gi;
      let match;
      while ((match = re.exec(m.body)) !== null) {
        const parsed = parseInlineDiff(match[1], `msg-${m.id}`);
        if (parsed.files.length) out.push(...parsed.files);
      }
    });
    state.extractedDiffs = out;
  }

  function parseInlineDiff(raw, fallbackName) {
    const lines = String(raw || "").split("\n");
    const files = [];
    let cur = null;
    let oLn = 1;
    let nLn = 1;
    const ensure = (path) => {
      cur = { path: path || fallbackName || "patch.diff", tag: "M", add: 0, del: 0, rows: [] };
      files.push(cur);
      oLn = 1;
      nLn = 1;
    };
    lines.forEach((line) => {
      if (line.startsWith("+++ ")) {
        const p = line.slice(4).trim().replace(/^b\//, "");
        if (p && p !== "/dev/null") ensure(p);
        return;
      }
      if (line.startsWith("--- ")) return;
      if (line.startsWith("@@ ")) {
        const m = line.match(/@@ -(\d+)(?:,\d+)? \+(\d+)/);
        if (m) { oLn = Number(m[1]); nLn = Number(m[2]); }
        return;
      }
      if (!cur) ensure(fallbackName);
      if (line.startsWith("+")) { cur.add++; cur.rows.push({ t: "add", o: null, n: nLn++, c: line.slice(1) }); }
      else if (line.startsWith("-")) { cur.del++; cur.rows.push({ t: "del", o: oLn++, n: null, c: line.slice(1) }); }
      else { cur.rows.push({ t: "ctx", o: oLn++, n: nLn++, c: line.startsWith(" ") ? line.slice(1) : line }); }
    });
    return { files };
  }

  function formatInlineText(text) {
    let html = esc(text);
    html = html.replace(/`([^`\n]+)`/g, '<code class="inline-code">$1</code>');
    html = html.replace(/\[\[([^\]]+)\]\]/g, '<button class="cite-chip" data-doc-title="$1">' + I.book + '<span>$1</span></button>');
    html = html.replace(/(^|\s)(@[a-zA-Z0-9._\-\u4e00-\u9fa5]+)/g, '$1<span class="mention-tag">$2</span>');
    html = html.replace(/\n/g, "<br>");
    return html;
  }

  function renderRichBody(body, msg) {
    const raw = String(body || "");
    const parts = [];
    const fenceRe = /```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g;
    let lastIdx = 0;
    let m;
    while ((m = fenceRe.exec(raw)) !== null) {
      if (m.index > lastIdx) {
        const txt = raw.slice(lastIdx, m.index).trim();
        if (txt) parts.push(`<div class="msg-prose">${formatInlineText(txt)}</div>`);
      }
      const lang = (m[1] || "").toLowerCase();
      const code = m[2].replace(/\n$/, "");
      if (lang === "diff" || lang === "patch") {
        const parsed = parseInlineDiff(code, `变更片段`);
        const f = parsed.files[0];
        if (f) {
      const rowsHtml = f.rows.map((r) => `<div class="ud-row ${r.t}"><span class="ud-ln">${r.o ?? ""}</span><span class="ud-ln">${r.n ?? ""}</span><span class="ud-sig">${r.t === "add" ? "+" : r.t === "del" ? "-" : " "}</span><span class="ud-code">${esc(r.c)}</span></div>`).join("");
      parts.push(`<div class="fold-card diff-card">
        <button class="fold-head" data-fold="toggle">
          ${I.file}<span class="trunc mono" style="flex:1;text-align:left">${esc(f.path)}</span>
          <span class="diff-stat-mini"><span class="add">+${f.add}</span><span class="del">-${f.del}</span></span>
          <span class="pin-link" data-open-diff="1">并排对比</span>
        </button>
        <div class="fold-body open"><div class="ud-table">${rowsHtml}</div></div>
      </div>`);
        }
      } else if (["bash", "sh", "shell", "pwsh", "powershell", "console"].includes(lang)) {
        const lineCnt = code.split("\n").length;
        const ok = !/FAIL|exit status [1-9]|错误|Error:/i.test(code);
        parts.push(`<div class="fold-card">
          <button class="fold-head" data-fold="toggle">
            ${I.term}<span style="flex:1;text-align:left">已运行命令（${lineCnt} 行输出）</span>
            <span class="status-pill ${ok ? "ok" : "err"}">${ok ? "退出码 0" : "异常退出"}</span>
            ${I.chevR}
          </button>
          <div class="fold-body"><pre class="shell-pre mono">${esc(code)}</pre></div>
        </div>`);
      } else {
        parts.push(`<pre class="code-block mono"><code>${esc(code)}</code></pre>`);
      }
      lastIdx = m.index + m[0].length;
    }
    if (lastIdx < raw.length) {
      const tail = raw.slice(lastIdx).trim();
      if (tail) parts.push(`<div class="msg-prose">${formatInlineText(tail)}</div>`);
    }
    if (Array.isArray(msg.references) && msg.references.length) {
      const app = S();
      const chips = msg.references.map((rid) => {
        const doc = (app.allDocs || []).find((d) => d.id === rid || d.slug === rid || d.title === rid);
        const label = doc ? doc.title : rid;
        if (raw.includes("[[" + label + "]]")) return "";
        return `<button class="cite-chip" data-doc-id="${esc(doc ? doc.id : rid)}">${I.book}<span>${esc(label)}</span></button>`;
      }).filter(Boolean).join("");
      if (chips) parts.push(`<div class="msg-cites">${chips}</div>`);
    }
    return parts.join("") || `<div class="msg-prose">${esc(raw)}</div>`;
  }

  /* -----------------------------------------------------------------------
     Inline Q&A Choice Card Builder (no blocking confirm/approve gates)
  ----------------------------------------------------------------------- */
  function extractQuestionBlock(msg) {
    if (!msg || msg.retracted) return null;
    if (Array.isArray(msg.options) && msg.options.length) {
      return {
        prompt: msg.question || "",
        options: msg.options.map((o) => typeof o === "string" ? { label: o, desc: "" } : { label: o.label || o.title || String(o.id || ""), desc: o.desc || o.detail || "" }),
      };
    }
    if (msg.kind === "question") {
      const lines = String(msg.body || "").split("\n");
      const opts = [];
      lines.forEach((ln) => {
        const m = ln.trim().match(/^(?:\d+[.)、]|[-*]\s*\[[ ]?\])\s+(.+)$/);
        if (m) opts.push({ label: m[1].trim(), desc: "" });
      });
      if (opts.length >= 2) return { prompt: "请选择下一步方向", options: opts };
      return { prompt: "需要你的判断或补充说明", options: [] };
    }
    return null;
  }

  function renderQuestionCard(msg) {
    const qb = extractQuestionBlock(msg);
    if (!qb) return "";
    const optsHtml = qb.options.map((o, i) => `<button class="qa-opt-btn" data-qa-pick="${i}" data-msg-id="${esc(msg.id)}" data-qa-from="${esc(msg.from_agent || "")}">
      <span class="qa-opt-num">${i + 1}</span>
      <span><strong>${esc(o.label)}</strong>${o.desc ? `<br><span class="muted-note">${esc(o.desc)}</span>` : ""}</span>
    </button>`).join("");
    return `<div class="qa-card" data-qa-card="${esc(msg.id)}">
      <div class="qa-card-head"><span>${esc(qb.prompt || "需要你回答")}</span><span class="msg-meta-plain">问答选择</span></div>
      ${optsHtml ? `<div class="qa-options">${optsHtml}</div>` : ""}
      <div class="qa-free-row">
        <input type="text" placeholder="或直接输入你的回答 / 补充要求…" data-qa-input="${esc(msg.id)}" />
        <button class="btn-xs primary" data-qa-send="${esc(msg.id)}" data-qa-from="${esc(msg.from_agent || "")}">发送回答</button>
      </div>
    </div>`;
  }

  function buildMessageHtml(msg, allById) {
    const app = S();
    const myHandle = ((app.me && app.me.handle) || "zhangwang").toLowerCase();
    const fromRaw = String(msg.from_agent || "");
    const fromLower = fromRaw.toLowerCase();
    const isMe = fromLower === "human" || fromLower === myHandle;
    const ag = findAgentByHandle(fromRaw);
    const hu = !ag ? findHumanByIdOrHandle(fromRaw) : null;

    if (msg.retracted) {
      return `<div class="chat-msg sys-line" data-msg-id="${esc(msg.id)}"><span>${esc(fromRaw)} 撤回了一条消息</span></div>`;
    }

    const replyHtml = msg.reply_to_id && allById.get(msg.reply_to_id)
      ? `<button class="msg-quote chat-quote" data-jump-msg="${esc(msg.reply_to_id)}">${I.reply}<span class="trunc">${esc(allById.get(msg.reply_to_id).from_agent)}：${esc(String(allById.get(msg.reply_to_id).body || "").slice(0, 64))}</span></button>`
      : "";

    const qaHtml = renderQuestionCard(msg);

    const taskHtml = (!qaHtml && (msg.kind === "task" || (msg.to_agents && msg.to_agents.length)))
      ? `<div class="task-card">
          <div class="task-card-meta">
            <span class="status-pill ${msg.status === "completed" ? "ok" : msg.status === "claimed" ? "warn" : msg.status === "failed" ? "err" : ""}">${msg.status === "completed" ? "已完成" : msg.status === "claimed" ? "执行中" : msg.status === "failed" ? "执行失败" : "待认领"}</span>
            <span class="muted-note trunc">${msg.to_agents && msg.to_agents.length ? "派单给 @" + esc(msg.to_agents.join(" @")) : (msg.to_agent ? "派单给 @" + esc(msg.to_agent) : "广播任务")}${msg.claimed_by_node ? " · " + esc(msg.claimed_by_node) : ""}</span>
          </div>
          <div class="task-card-actions">
            ${msg.status === "pending" ? `<button class="btn-xs" data-task-act="claim" data-msg-id="${esc(msg.id)}">认领</button>` : ""}
            ${msg.status !== "completed" ? `<button class="btn-xs ok" data-task-act="complete" data-msg-id="${esc(msg.id)}">标记完成</button>` : `<button class="btn-xs" data-task-act="retry" data-msg-id="${esc(msg.id)}">重派</button>`}
            ${msg.status === "failed" ? `<button class="btn-xs primary" data-task-act="retry" data-msg-id="${esc(msg.id)}">重试</button>` : ""}
          </div>
        </div>`
      : "";

    const hoverBar = `<div class="msg-actions">
      <button title="引用回复" data-msg-act="reply" data-msg-id="${esc(msg.id)}">${I.reply}</button>
      <button title="置顶消息" data-msg-act="pin" data-msg-id="${esc(msg.id)}">${I.pin}</button>
      <button title="沉淀至知识文库" data-msg-act="digest" data-msg-id="${esc(msg.id)}">${I.book}</button>
      <button title="复制内容" data-msg-act="copy" data-msg-id="${esc(msg.id)}">${I.copy}</button>
      ${isMe ? `<button title="撤回" data-msg-act="retract" data-msg-id="${esc(msg.id)}">${I.undo}</button>` : ""}
    </div>`;

    if (isMe) {
      return `<div class="chat-msg msg-row me" data-msg-id="${esc(msg.id)}">
        <div class="me-wrap">
          ${hoverBar}
          <div class="me-bubble">
            ${replyHtml}
            ${renderRichBody(msg.body, msg)}
            ${taskHtml}
            <div class="msg-time-me">${esc(fmtTimeShort(msg.at))}${msg.model ? " · " + esc(msg.model) : ""}</div>
          </div>
        </div>
      </div>`;
    }

    const isAgentMsg = Boolean(ag) || ["claude", "codex", "gemini", "agy", "qwen", "kimi", "dsh", "grok", "opencode"].some((k) => fromLower.includes(k));
    const displayName = ag ? `${ag.owner_name || "共享"} · ${ag.display_name}` : (hu ? hu.display_name : fromRaw);
    const ava = isAgentMsg
      ? renderCompositeAvatar((ag && ag.owner_name) || fromRaw, fromRaw, 30)
      : renderHumanAvatar(displayName, fromRaw, 30, Boolean(hu && hu.online));
    const personType = isAgentMsg ? "agent" : "human";
    const personKey = isAgentMsg ? ((ag && ag.handle) || fromRaw) : ((hu && hu.id) || fromRaw);

    return `<div class="chat-msg msg-row other" data-msg-id="${esc(msg.id)}">
      <button class="ava-click" data-open-person="${esc(personKey)}" data-person-type="${personType}" title="查看协作者详情">${ava}</button>
      <div class="msg-col">
        <div class="msg-meta">
          <button class="msg-author" data-open-person="${esc(personKey)}" data-person-type="${personType}">${esc(displayName)}</button>
          ${isAgentMsg && msg.model ? `<span class="msg-meta-plain mono">${esc(msg.model)}</span>` : ""}
          <span class="msg-meta-plain">${esc(fmtTimeShort(msg.at))}</span>
        </div>
        <div class="msg-body-wrap">
          ${hoverBar}
          ${replyHtml}
          ${renderRichBody(msg.body, msg)}
          ${qaHtml}
          ${taskHtml}
        </div>
      </div>
    </div>`;
  }

  function renderEmptyHero(container) {
    const app = S();
    const myAgents = ((app.dir && app.dir.agents) || []).filter((a) => a.scope === "mine").slice(0, 4);
    const friends = ((app.contacts && app.contacts.friends) || []).slice(0, 4);
    container.classList.remove("is-virtual");
    container.innerHTML = `<div class="chat-empty-hero">
      <div class="hero-mark">${I.chat}</div>
      <h2 class="hero-title">星屿多组织协作工作台</h2>
      <p class="hero-sub">在同一个窗口里连接所有组织、好友与本地 CLI 智能体。用 <code>@</code> 三列级联精准派单到指定智能体与模型，用 <code>◫</code> 审查只读 Worktree 分栏对比。</p>
      <div class="hero-grid">
        <button class="hero-card" id="heroNewGroup">
          <div class="hero-card-title">${I.users}<span>新建协作群聊</span></div>
          <div class="hero-card-desc">拉入好友、组织成员与多台电脑上的智能体协同评审。</div>
        </button>
        <button class="hero-card" id="heroOpenDir">
          <div class="hero-card-title">${I.globe}<span>好友与组织架构</span></div>
          <div class="hero-card-desc">管理好友申请、多组织部门树与内网在线节点。</div>
        </button>
        <button class="hero-card" id="heroOpenProjects">
          <div class="hero-card-title">${I.folder}<span>本地项目与会话</span></div>
          <div class="hero-card-desc">浏览历史 Claude / Codex 会话并在终端一键恢复。</div>
        </button>
        <button class="hero-card" id="heroOpenKb">
          <div class="hero-card-title">${I.book}<span>知识文库</span></div>
          <div class="hero-card-desc">混合检索技术决策、编辑 Markdown 与一键导出。</div>
        </button>
      </div>
      ${(myAgents.length || friends.length) ? `<div class="hero-chips">
        ${myAgents.map((a) => `<button class="btn-xs" data-quick-agent="${esc(a.handle)}">${bSvg(a.handle, 12)} <span>@${esc(a.display_name)}</span></button>`).join("")}
        ${friends.map((f) => `<button class="btn-xs" data-quick-dm="${esc(f.contact_principal_id)}">${esc(f.alias || f.display_name)} · 直连</button>`).join("")}
      </div>` : ""}
    </div>`;
    document.getElementById("heroNewGroup").onclick = () => openNewChatModal();
    document.getElementById("heroOpenDir").onclick = () => app.switchView("directory");
    document.getElementById("heroOpenProjects").onclick = () => app.switchView("projects");
    document.getElementById("heroOpenKb").onclick = () => app.switchView("knowledge");
    container.querySelectorAll("[data-quick-agent]").forEach((b) => {
      b.onclick = () => startDirectAgent(b.dataset.quickAgent);
    });
    container.querySelectorAll("[data-quick-dm]").forEach((b) => {
      b.onclick = () => startDirectHuman(b.dataset.quickDm);
    });
  }

  function renderMessages(scrollToBottom = false) {
    const box = document.getElementById("chatMessages");
    if (!box) return;
    if (state.stressCount > 0) {
      renderStressWindow();
      return;
    }
    const conv = activeConv();
    if (!conv) {
      renderEmptyHero(box);
      return;
    }
    const list = state.searchHits !== null ? state.searchHits : state.messages;
    if (!list.length) {
      box.classList.remove("is-virtual");
      box.innerHTML = `<div class="empty-block">${state.searchHits !== null ? "未找到匹配的消息" : "还没有消息，输入内容或使用 @ 派单开始协作。"}</div>`;
      return;
    }
    const allById = new Map(state.messages.map((m) => [m.id, m]));
    const olderBtn = state.hasMoreOlder && state.searchHits === null
      ? `<button class="chat-older" id="btnLoadOlder">加载更早消息</button>`
      : "";

    const AUTO_VIRT_THRESHOLD = 120;
    if (list.length >= AUTO_VIRT_THRESHOLD) {
      renderAutoVirtualMessages(box, list, allById, olderBtn, scrollToBottom);
      return;
    }

    box.classList.remove("is-virtual");
    box.innerHTML = olderBtn + list.map((m) => buildMessageHtml(m, allById)).join("");
    const loadBtn = document.getElementById("btnLoadOlder");
    if (loadBtn) loadBtn.onclick = loadOlderMessages;
    bindMessageEvents(box);

    if (scrollToBottom) {
      requestAnimationFrame(() => { box.scrollTop = box.scrollHeight; });
    }
  }

  function autoVirtEstHeight(i, list) {
    const m = list[i];
    if (!m) return 112;
    return state.vlistHeights.get(m.id) || 112;
  }

  function autoVirtOffsets(list, headerPad) {
    const offsets = new Array(list.length + 1);
    let y = headerPad;
    for (let i = 0; i < list.length; i++) {
      offsets[i] = y;
      y += autoVirtEstHeight(i, list);
    }
    offsets[list.length] = y;
    return offsets;
  }

  function renderAutoVirtualMessages(box, list, allById, olderBtn, scrollToBottom) {
    const headerPad = olderBtn ? 44 : 8;
    const offsets = autoVirtOffsets(list, headerPad);
    const totalH = offsets[list.length];
    box.classList.add("is-virtual");
    if (!state.autoVirtBound) {
      state.autoVirtBound = true;
      box.addEventListener("scroll", () => {
        if (state.stressCount === 0 && !state.searchOpen && state.messages.length >= 120) {
          paintAutoVirtualSlice(box, state.messages, new Map(state.messages.map((m) => [m.id, m])), state.hasMoreOlder ? `<button class="chat-older" id="btnLoadOlder">加载更早消息</button>` : "");
        }
      });
    }
    box.innerHTML = `<div class="chat-vlist" id="autoVList" style="height:${totalH}px"></div>`;
    if (scrollToBottom) box.scrollTop = totalH;
    paintAutoVirtualSlice(box, list, allById, olderBtn);
  }

  function paintAutoVirtualSlice(box, list, allById, olderBtn) {
    const vlist = document.getElementById("autoVList");
    if (!vlist) return;
    const headerPad = olderBtn ? 44 : 8;
    const offsets = autoVirtOffsets(list, headerPad);
    vlist.style.height = offsets[list.length] + "px";
    const top = Math.max(0, box.scrollTop - 360);
    const bottom = box.scrollTop + (box.clientHeight || 640) + 360;
    let start = 0;
    while (start < list.length - 1 && offsets[start + 1] < top) start++;
    let end = start;
    while (end < list.length && offsets[end] <= bottom) end++;
    end = Math.min(list.length, Math.max(start + 1, end + 1));
    let html = olderBtn && start === 0 ? `<div class="chat-vrow" style="top:0;transform:translate3d(0,4px,0)">${olderBtn}</div>` : "";
    for (let i = start; i < end; i++) {
      html += `<div class="chat-vrow" data-vidx="${i}" style="top:0;transform:translate3d(0,${offsets[i]}px,0)">${buildMessageHtml(list[i], allById)}</div>`;
    }
    vlist.innerHTML = html;
    vlist.querySelectorAll(".chat-vrow[data-vidx]").forEach((row) => {
      const idx = Number(row.dataset.vidx);
      const m = list[idx];
      if (m && row.offsetHeight > 24) state.vlistHeights.set(m.id, row.offsetHeight);
    });
    const loadBtn = document.getElementById("btnLoadOlder");
    if (loadBtn) loadBtn.onclick = loadOlderMessages;
    bindMessageEvents(vlist);
  }

  function bindMessageEvents(box) {
    box.querySelectorAll("[data-open-person]").forEach((btn) => {
      btn.onclick = (e) => {
        e.stopPropagation();
        openCollaborator(btn.dataset.personType || "human", btn.dataset.openPerson);
      };
    });
    box.querySelectorAll("[data-qa-pick]").forEach((btn) => {
      btn.onclick = async () => {
        const msgId = btn.dataset.msgId;
        const msg = state.messages.find((x) => x.id === msgId);
        const qb = extractQuestionBlock(msg);
        const opt = qb && qb.options[Number(btn.dataset.qaPick)];
        if (!opt) return;
        await submitQuestionReply(msg, `${opt.label}`, btn.dataset.qaFrom);
      };
    });
    box.querySelectorAll("[data-qa-send]").forEach((btn) => {
      btn.onclick = async () => {
        const msgId = btn.dataset.qaSend;
        const inp = box.querySelector(`[data-qa-input="${CSS.escape(String(msgId))}"]`);
        const text = inp ? inp.value.trim() : "";
        if (!text) return;
        const msg = state.messages.find((x) => x.id === msgId);
        if (inp) inp.value = "";
        await submitQuestionReply(msg, text, btn.dataset.qaFrom);
      };
    });
    box.querySelectorAll("[data-fold='toggle']").forEach((btn) => {
      btn.onclick = (e) => {
        if (e.target.closest("[data-open-diff]")) {
          e.stopPropagation();
          root.XYPrefs.openDiffSheet("messages");
          return;
        }
        const body = btn.nextElementSibling;
        if (body) body.classList.toggle("open");
        btn.classList.toggle("open");
      };
    });
    box.querySelectorAll("[data-jump-msg]").forEach((btn) => {
      btn.onclick = () => jumpToMessage(btn.dataset.jumpMsg);
    });
    box.querySelectorAll("[data-doc-id],[data-doc-title]").forEach((btn) => {
      btn.onclick = () => {
        const app = S();
        const docId = btn.dataset.docId;
        const docTitle = btn.dataset.docTitle;
        const doc = (app.allDocs || []).find((d) => (docId && d.id === docId) || (docTitle && d.title.includes(docTitle)));
        app.switchView("knowledge");
        if (doc && root.XYDir) root.XYDir.openDoc(doc.id, doc.space_id);
      };
    });
    box.querySelectorAll("[data-task-act]").forEach((btn) => {
      btn.onclick = () => handleTaskAction(btn.dataset.msgId, btn.dataset.taskAct);
    });
    box.querySelectorAll("[data-msg-act]").forEach((btn) => {
      btn.onclick = () => handleMsgAction(btn.dataset.msgId, btn.dataset.msgAct);
    });
  }

  async function loadOlderMessages() {
    const c = activeConv();
    if (!c || !state.olderCursor) return;
    try {
      const box = document.getElementById("chatMessages");
      const prevH = box.scrollHeight;
      const res = await Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}/messages?limit=50&before=${encodeURIComponent(state.olderCursor)}`);
      const older = (res.messages || res.data || []).slice().reverse();
      state.messages = older.concat(state.messages);
      state.hasMoreOlder = Boolean(res.has_more);
      state.olderCursor = res.next_cursor || "";
      renderMessages(false);
      box.scrollTop = box.scrollHeight - prevH;
    } catch (err) {
      S().toast(err.message);
    }
  }

  function jumpToMessage(msgId, highlightClass = "is-quote-hit") {
    const box = document.getElementById("chatMessages");
    const flash = (node) => {
      node.scrollIntoView({ behavior: "auto", block: "center" });
      node.classList.remove("msg-flash", "is-search-hit", "is-quote-hit");
      void node.offsetWidth;
      node.classList.add("msg-flash", highlightClass);
      window.setTimeout(() => node.classList.remove("is-search-hit", "is-quote-hit"), 2200);
    };
    const direct = document.querySelector(`.chat-msg[data-msg-id="${CSS.escape(String(msgId))}"]`);
    if (direct) { flash(direct); return; }
    const idx = state.messages.findIndex((m) => String(m.id) === String(msgId));
    if (idx >= 0 && box && state.messages.length >= 120) {
      const headerPad = state.hasMoreOlder ? 44 : 8;
      const offsets = autoVirtOffsets(state.messages, headerPad);
      const targetY = Math.max(0, offsets[idx] - (box.clientHeight || 600) / 2 + 56);
      box.scrollTop = targetY;
      paintAutoVirtualSlice(box, state.messages, new Map(state.messages.map((m) => [m.id, m])), state.hasMoreOlder ? `<button class="chat-older" id="btnLoadOlder">加载更早消息</button>` : "");
      requestAnimationFrame(() => {
        const mounted = document.querySelector(`.chat-msg[data-msg-id="${CSS.escape(String(msgId))}"]`);
        if (mounted) flash(mounted);
      });
      return;
    }
    S().toast("目标消息不在当前已加载窗口，可点击顶部「加载更早消息」");
  }

  /* -----------------------------------------------------------------------
     Full-text Message Content Search (Current Conversation / All Conversations)
  ----------------------------------------------------------------------- */
  function openChatSearch(globalMode) {
    if (typeof globalMode === "boolean") state.searchGlobal = globalMode;
    state.searchOpen = true;
    const bar = document.getElementById("chatSearchBar");
    const scopeBtn = document.getElementById("btnChatSearchScope");
    const inp = document.getElementById("chatSearchInput");
    if (bar) bar.hidden = false;
    if (scopeBtn) scopeBtn.textContent = state.searchGlobal ? "全局" : "本会话";
    if (inp) {
      inp.placeholder = state.searchGlobal ? "搜索全部会话与工作室消息内容…" : "搜索本会话消息内容（实时高亮，Enter 立即检索）…";
      inp.focus();
      inp.select();
    }
    if (state.searchQuery.trim()) runChatSearch(state.searchQuery.trim());
  }

  function closeChatSearch() {
    state.searchOpen = false;
    state.searchHits = null;
    clearTimeout(state.searchTimer);
    const bar = document.getElementById("chatSearchBar");
    const pane = document.getElementById("chatSearchPane");
    const msgBox = document.getElementById("chatMessages");
    const cnt = document.getElementById("chatSearchCount");
    if (bar) bar.hidden = true;
    if (pane) { pane.hidden = true; pane.innerHTML = ""; }
    if (msgBox) msgBox.hidden = false;
    if (cnt) cnt.textContent = "";
    renderMessages(false);
  }

  async function runChatSearch(rawQuery) {
    const q = String(rawQuery || "").trim();
    state.searchQuery = q;
    const pane = document.getElementById("chatSearchPane");
    const msgBox = document.getElementById("chatMessages");
    const cnt = document.getElementById("chatSearchCount");
    if (!q) {
      state.searchHits = null;
      if (pane) { pane.hidden = true; pane.innerHTML = ""; }
      if (msgBox) msgBox.hidden = false;
      if (cnt) cnt.textContent = "";
      return;
    }
    const c = activeConv();
    if (!state.searchGlobal && !c) return;
    const mySeq = ++state.searchSeq;
    if (pane) {
      pane.hidden = false;
      pane.innerHTML = `<div class="empty-block">正在搜索「${esc(q)}」…</div>`;
    }
    if (msgBox) msgBox.hidden = true;
    try {
      const url = state.searchGlobal
        ? `/conversations/messages/search?q=${encodeURIComponent(q)}&limit=40`
        : `/conversations/${encodeURIComponent(c.id)}/messages/search?q=${encodeURIComponent(q)}&limit=40`;
      const res = await Bridge.api("GET", url);
      if (mySeq !== state.searchSeq) return;
      const rawHits = res.data || (res.messages || []).map((m) => ({ conversation_id: c ? c.id : "", conversation_title: c ? c.title : "", message: m }));
      state.searchHits = rawHits;
      if (cnt) cnt.textContent = `${rawHits.length} 条命中`;
      renderChatSearchPane(rawHits, q);
    } catch (err) {
      if (mySeq !== state.searchSeq) return;
      if (pane) pane.innerHTML = `<div class="empty-block">检索失败：${esc(err.message)}</div>`;
    }
  }

  function renderChatSearchPane(hits, q) {
    const pane = document.getElementById("chatSearchPane");
    if (!pane) return;
    if (!hits.length) {
      pane.innerHTML = `<div class="empty-block">未在${state.searchGlobal ? "全部会话" : "当前会话"}中找到包含「${esc(q)}」的消息</div>`;
      return;
    }
    pane.innerHTML = `<div class="chat-search-count">找到 ${hits.length} 条命中（${state.searchGlobal ? "全局跨会话" : "当前会话"}）· 点击定位并高亮原消息</div>` +
      hits.map((h, i) => {
        const m = h.message || h;
        const flat = String(m.body || "").replace(/\s+/g, " ");
        const kwIdx = q ? flat.toLowerCase().indexOf(q.toLowerCase()) : -1;
        let body;
        if (kwIdx > 120) {
          const start = Math.max(0, kwIdx - 60);
          const end = Math.min(flat.length, kwIdx + q.length + 180);
          body = (start > 0 ? "…" : "") + flat.slice(start, end) + (end < flat.length ? "…" : "");
        } else {
          body = flat.slice(0, 260) + (flat.length > 260 ? "…" : "");
        }
        const convTitle = h.conversation_title || (activeConv() && activeConv().title) || "";
        return `<button type="button" class="chat-search-hit" data-hit-idx="${i}">
          <span class="chat-search-meta">
            <strong>${esc(m.from_agent || "成员")}</strong>
            <span>${esc(fmtDateTime(m.at))}</span>
            ${convTitle ? `<span class="meta-chip">${esc(convTitle)}</span>` : ""}
            ${m.model ? `<span class="mono">${esc(m.model)}</span>` : ""}
          </span>
          <span class="chat-search-snippet">${highlightMatchesHtml(body, q)}</span>
        </button>`;
      }).join("");
    pane.querySelectorAll("[data-hit-idx]").forEach((btn) => {
      btn.onclick = async () => {
        const h = hits[Number(btn.dataset.hitIdx)];
        if (!h) return;
        const m = h.message || h;
        const targetCid = h.conversation_id || S().activeConvId;
        closeChatSearch();
        if (targetCid && targetCid !== S().activeConvId) {
          await selectConversation(targetCid);
        }
        if (m && m.id) {
          requestAnimationFrame(() => jumpToMessage(m.id, "is-search-hit"));
        }
      };
    });
  }

  async function handleTaskAction(msgId, act) {
    const c = activeConv();
    if (!c) return;
    try {
      await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/messages/${encodeURIComponent(msgId)}/${act}`, {});
      const m = state.messages.find((x) => x.id === msgId);
      if (m) m.status = act === "claim" ? "claimed" : act === "complete" ? "completed" : "pending";
      renderMessages(false);
      if (state.inspectorOpen && state.inspectorTab === "tasks") loadInspectorData();
      S().toast(act === "claim" ? "已认领任务" : act === "complete" ? "已标记完成" : "已重新派单");
    } catch (err) {
      S().toast(err.message);
    }
  }

  async function handleMsgAction(msgId, act) {
    const c = activeConv();
    const m = state.messages.find((x) => x.id === msgId);
    if (!c || !m) return;
    try {
      if (act === "reply") {
        state.replyTo = m;
        renderComposerReply();
        document.getElementById("composerInput").focus();
      } else if (act === "copy") {
        await navigator.clipboard.writeText(m.body || "");
        S().toast("已复制消息内容");
      } else if (act === "pin") {
        await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/messages/${encodeURIComponent(msgId)}/pin`, {});
        c.pinned_message_id = msgId;
        c.pinned_body = m.body;
        c.pinned_from = m.from_agent;
        renderChatHeader();
        S().toast("已置顶消息");
      } else if (act === "retract") {
        await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/messages/${encodeURIComponent(msgId)}/retract`, {});
        m.retracted = true;
        m.body = "";
        renderMessages(false);
        S().toast("已撤回消息");
      } else if (act === "digest") {
        await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/digest`, { message_ids: [msgId] });
        S().toast("已沉淀至知识文库");
      }
    } catch (err) {
      S().toast(err.message);
    }
  }

  /* -----------------------------------------------------------------------
     100K / 1,000,000 Virtual Scroll Stress Mode (Constant DOM <= 22 rows)
  ----------------------------------------------------------------------- */
  const STRESS_ROW_H = 74;
  function enterStressTest(count) {
    state.stressCount = count;
    const banner = document.getElementById("stressBanner");
    const txt = document.getElementById("stressBannerText");
    banner.hidden = false;
    txt.textContent = `虚拟滚动压测：${count.toLocaleString()} 条消息 · DOM 恒定 ≤ 22 行`;
    const box = document.getElementById("chatMessages");
    box.classList.add("is-virtual");
    if (!state.stressScrollBound) {
      state.stressScrollBound = true;
      box.addEventListener("scroll", () => {
        if (state.stressCount > 0) renderStressWindow();
      });
    }
    const maxVirtualPx = Math.min(count * STRESS_ROW_H, 16000000);
    box.innerHTML = `<div class="chat-vlist" id="stressVList" style="height:${maxVirtualPx}px"></div>`;
    box.scrollTop = maxVirtualPx;
    renderStressWindow();
    S().toast(`已切换至 ${count.toLocaleString()} 条虚拟滚动`);
  }

  function renderStressWindow() {
    const box = document.getElementById("chatMessages");
    const vlist = document.getElementById("stressVList");
    if (!box || !vlist || state.stressCount <= 0) return;
    const totalPx = Number(vlist.style.height.replace("px", "")) || 16000000;
    const ratio = box.scrollTop / Math.max(1, totalPx - box.clientHeight);
    const maxIdx = Math.max(0, state.stressCount - 18);
    const startIdx = Math.min(maxIdx, Math.max(0, Math.floor(ratio * maxIdx)));
    const endIdx = Math.min(state.stressCount, startIdx + 18);
    const baseY = Math.max(0, Math.min(totalPx - (endIdx - startIdx) * STRESS_ROW_H, box.scrollTop - 160));
    let html = "";
    for (let i = startIdx; i < endIdx; i++) {
      const y = baseY + (i - startIdx) * STRESS_ROW_H;
      const isAg = i % 2 === 1;
      const ava = isAg ? renderCompositeAvatar("张望", i % 4 === 1 ? "codex" : "claude", 32) : renderHumanAvatar("林川", "lin", 32, true);
      html += `<div class="chat-vrow" style="top:0;transform:translate3d(0,${Math.round(y)}px,0)">
        <div class="chat-msg msg-row other" style="margin:0;padding:8px 0">
          ${ava}
          <div class="msg-col">
            <div class="msg-meta"><span class="msg-author">${isAg ? "张望 · Codex" : "林川"}</span><span class="msg-time num">#${(i + 1).toLocaleString()}</span></div>
            <div class="msg-prose" style="margin:0">压测记录 #${(i + 1).toLocaleString()} — 虚拟窗口恒定内存，仅渲染可视区节点。</div>
          </div>
        </div>
      </div>`;
    }
    vlist.innerHTML = html;
  }

  /* -----------------------------------------------------------------------
     Composer, Reply Bar, Dispatch Chips & Send
  ----------------------------------------------------------------------- */
  function renderComposerReply() {
    const bar = document.getElementById("composerReplyBar");
    if (!bar) return;
    if (!state.replyTo) { bar.hidden = true; bar.innerHTML = ""; return; }
    bar.hidden = false;
    bar.innerHTML = `${I.reply}<span class="trunc" style="flex:1">回复 <strong>${esc(state.replyTo.from_agent)}</strong>：${esc(String(state.replyTo.body || "").slice(0, 72))}</span><button class="icon-btn sm" id="btnCancelReply">${I.close}</button>`;
    document.getElementById("btnCancelReply").onclick = () => { state.replyTo = null; renderComposerReply(); };
  }

  function renderComposerChips() {
    const wrap = document.getElementById("composerChips");
    if (!wrap) return;
    const chips = [];
    state.dispatchTargets.forEach((t, idx) => {
      if (t.type === "broadcast") {
        chips.push(`<span class="route-chip">${I.globe}<span>广播全部智能体</span><button data-rm-target="${idx}">${I.close}</button></span>`);
      } else if (t.type === "human") {
        chips.push(`<span class="route-chip"><span>@${esc(t.ownerName)}</span><button data-rm-target="${idx}">${I.close}</button></span>`);
      } else {
        chips.push(`<span class="route-chip">${bSvg(t.brand, 12)}<span>${esc(t.ownerName)}·${esc(t.agentName)}</span><span class="mono" style="opacity:0.78">${esc(t.model)}</span><button data-rm-target="${idx}">${I.close}</button></span>`);
      }
    });
    state.attachedRefs.forEach((r, idx) => {
      chips.push(`<span class="route-chip">${I.book}<span>${esc(r.title)}</span><button data-rm-ref="${idx}">${I.close}</button></span>`);
    });
    if (state.attachedCliSession) {
      chips.push(`<span class="route-chip">${bSvg(state.attachedCliSession.agent, 12)}<span>续聊会话：${esc(state.attachedCliSession.title || state.attachedCliSession.id)}</span><button data-rm-cli-sess="1">${I.close}</button></span>`);
    }
    if (!chips.length) { wrap.hidden = true; wrap.innerHTML = ""; return; }
    wrap.hidden = false;
    wrap.innerHTML = chips.join("");
    wrap.querySelectorAll("[data-rm-target]").forEach((b) => {
      b.onclick = () => { state.dispatchTargets.splice(Number(b.dataset.rmTarget), 1); renderComposerChips(); };
    });
    wrap.querySelectorAll("[data-rm-ref]").forEach((b) => {
      b.onclick = () => { state.attachedRefs.splice(Number(b.dataset.rmRef), 1); renderComposerChips(); };
    });
    const rmCli = wrap.querySelector("[data-rm-cli-sess]");
    if (rmCli) rmCli.onclick = () => { state.attachedCliSession = null; renderComposerChips(); };
  }

  function attachCliSession(sess) {
    if (!sess || !sess.id) return;
    state.attachedCliSession = { agent: sess.agent || "claude", id: sess.id, title: sess.title || sess.id, cwd: sess.cwd || "" };
    renderComposerChips();
    const inp = document.getElementById("composerInput");
    if (inp) inp.focus();
    S().toast(`已带入会话「${state.attachedCliSession.title}」续聊`);
  }

  async function sendMessage() {
    const input = document.getElementById("composerInput");
    const c = activeConv();
    if (!input || !c) return;
    const body = input.value.trim();
    if (!body) return;
    const broadcast = state.dispatchTargets.some((t) => t.type === "broadcast");
    const toAgents = [...new Set(state.dispatchTargets.filter((t) => t.type === "agent").map((t) => t.agentHandle))];
    const mentions = [...new Set(state.dispatchTargets.map((t) => t.type === "agent" ? t.agentHandle : t.ownerName).filter(Boolean))];
    const chosenModel = (state.dispatchTargets.find((t) => t.type === "agent" && t.model) || {}).model || c.model || "";
    const payload = {
      body,
      kind: (toAgents.length || broadcast) ? "task" : "chat",
      to_agents: toAgents,
      broadcast,
      mentions,
      model: chosenModel || undefined,
      reply_to_id: state.replyTo ? state.replyTo.id : undefined,
      references: state.attachedRefs.map((r) => r.id),
      session: state.attachedCliSession ? state.attachedCliSession.id : undefined,
      session_title: state.attachedCliSession ? state.attachedCliSession.title : undefined,
    };
    input.value = "";
    input.style.height = "auto";
    closePopovers();
    try {
      const res = await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/messages`, payload);
      const msg = res.message || res.data || { id: "m-" + Date.now(), from_agent: (S().me && S().me.handle) || "human", body, at: new Date().toISOString(), ...payload };
      state.messages.push(msg);
      c.last_message = body;
      c.last_from = msg.from_agent;
      c.last_at = msg.at;
      state.replyTo = null;
      state.dispatchTargets = [];
      state.attachedRefs = [];
      state.attachedCliSession = null;
      renderComposerReply();
      renderComposerChips();
      collectExtractedDiffs();
      renderMessages(true);
      renderConvList();
      Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/read`, {}).catch(() => {});
    } catch (err) {
      input.value = body;
      S().toast("发送失败：" + err.message);
    }
  }

  async function submitQuestionReply(origMsg, answerText, fromAgent) {
    const c = activeConv();
    if (!c || !answerText) return;
    const prefix = fromAgent ? `@${fromAgent} ` : "";
    const body = `${prefix}回答：${answerText}`;
    const payload = {
      body,
      kind: "chat",
      reply_to_id: origMsg ? origMsg.id : undefined,
      to_agents: fromAgent && findAgentByHandle(fromAgent) ? [fromAgent] : [],
      mentions: fromAgent ? [fromAgent] : [],
    };
    try {
      const res = await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/messages`, payload);
      const replyMsg = res.message || res.data || { id: "m-" + Date.now(), from_agent: (S().me && S().me.handle) || "human", body, at: new Date().toISOString(), ...payload };
      state.messages.push(replyMsg);
      c.last_message = body;
      c.last_from = replyMsg.from_agent;
      c.last_at = replyMsg.at;
      renderMessages(true);
      renderConvList();
      S().toast("已发送问答回复");
    } catch (err) {
      S().toast("发送回答失败：" + err.message);
    }
  }

  /* -----------------------------------------------------------------------
     @ 3-Column NSBrowser Cascade — STRICTLY IN-ROOM MEMBERS ONLY
     ("没在室的，就不能 @ 出来")
  ----------------------------------------------------------------------- */
  function getInRoomSets(c) {
    const humanKeys = new Set();
    const agentHandles = new Set();
    const memberHumans = [];
    const memberAgents = [];
    if (!c) return { humanKeys, agentHandles, memberHumans, memberAgents };
    (c.members || []).forEach((m) => {
      const mid = String(m.member_id || "").trim();
      const mhandle = String(m.handle || "").trim();
      const mname = String(m.display_name || "").trim();
      if (m.member_type === "agent") {
        const k = (mhandle || mid).toLowerCase();
        if (k) agentHandles.add(k);
        memberAgents.push(m);
      } else {
        if (mid) humanKeys.add(mid.toLowerCase());
        if (mhandle) humanKeys.add(mhandle.toLowerCase());
        if (mname) humanKeys.add(mname.toLowerCase());
        memberHumans.push(m);
      }
    });
    // Also include agents attached by active relay nodes strictly to this studio room.
    const app = S();
    if (c.room && app.dir && Array.isArray(app.dir.relays)) {
      const rKey = String(c.room).toLowerCase();
      app.dir.relays.forEach((rel) => {
        const inThisRoom = Array.isArray(rel.rooms) && rel.rooms.some((r) => String(r).toLowerCase() === rKey);
        if (inThisRoom && Array.isArray(rel.agents)) {
          rel.agents.forEach((ah) => { if (ah) agentHandles.add(String(ah).toLowerCase()); });
        }
      });
    }
    return { humanKeys, agentHandles, memberHumans, memberAgents };
  }

  function getCascadePeople() {
    const app = S();
    const c = activeConv();
    if (!c) return [];
    const { humanKeys, agentHandles, memberHumans, memberAgents } = getInRoomSets(c);
    const dirHumans = (app.dir && app.dir.humans) || [];
    const dirAgents = (app.dir && app.dir.agents) || [];
    const q = state.mpQuery.toLowerCase().trim();
    const rows = [];
    if (agentHandles.size > 0) {
      rows.push({ id: "__broadcast__", display_name: "广播至本室全部智能体", handle: "all", agents: [], isBroadcast: true, online: true });
    }

    const assignedAgents = new Set();
    const humanIdsAdded = new Set();

    // 1. Only humans already inside this conversation/studio.
    memberHumans.forEach((mh) => {
      const matched = dirHumans.find((h) =>
        String(h.id || "").toLowerCase() === String(mh.member_id || "").toLowerCase() ||
        (mh.handle && String(h.handle || "").toLowerCase() === String(mh.handle).toLowerCase())
      );
      const base = matched ? { ...matched } : {
        id: mh.member_id,
        handle: mh.handle || mh.display_name || mh.member_id,
        display_name: mh.display_name || mh.handle || mh.member_id,
        online: false,
        agents: [],
      };
      const idKey = String(base.id || base.display_name).toLowerCase();
      if (humanIdsAdded.has(idKey)) return;
      humanIdsAdded.add(idKey);

      // Strictly filter this human's agents to those ALREADY in this room!
      const inRoomAgs = (Array.isArray(base.agents) ? base.agents : []).filter((a) => {
        const ak = String(a.handle || "").toLowerCase();
        if (!agentHandles.has(ak)) return false;
        assignedAgents.add(ak);
        return true;
      });
      if (q) {
        const hitH = (base.alias || base.display_name || "").toLowerCase().includes(q) || (base.handle || "").toLowerCase().includes(q);
        const hitA = inRoomAgs.some((a) => (a.display_name || "").toLowerCase().includes(q) || (a.handle || "").toLowerCase().includes(q));
        if (!hitH && !hitA) return;
      }
      rows.push({ ...base, agents: inRoomAgs });
    });

    // 2. Any in-room shared/unassigned agents whose owner isn't explicitly in memberHumans.
    const unassigned = [];
    agentHandles.forEach((ak) => {
      if (assignedAgents.has(ak)) return;
      const profile = dirAgents.find((a) => String(a.handle || "").toLowerCase() === ak);
      const memberMeta = memberAgents.find((m) => String(m.handle || m.member_id || "").toLowerCase() === ak);
      const item = profile ? { ...profile } : {
        handle: ak,
        display_name: (memberMeta && memberMeta.display_name) || ak,
        online: true,
        nodes: [],
      };
      if (q && !(item.display_name || "").toLowerCase().includes(q) && !(item.handle || "").toLowerCase().includes(q)) return;
      unassigned.push(item);
    });
    if (unassigned.length) {
      rows.push({
        id: "__room_agents__",
        display_name: "本室共享智能体",
        handle: "agents",
        agents: unassigned,
        isSharedGroup: true,
        online: unassigned.some((a) => a.online),
      });
    }

    // If user typed a query that doesn't match broadcast, drop broadcast row for cleaner precision.
    if (q && rows[0] && rows[0].isBroadcast && !"all广播全部".includes(q)) {
      rows.shift();
    }
    return rows;
  }

  function findOutOfRoomHint(q) {
    if (!q) return null;
    const app = S();
    const c = activeConv();
    if (!c) return null;
    const { humanKeys, agentHandles } = getInRoomSets(c);
    const dirHumans = (app.dir && app.dir.humans) || [];
    const hitHuman = dirHumans.find((h) => {
      if (humanKeys.has(String(h.id || "").toLowerCase()) || (h.handle && humanKeys.has(String(h.handle).toLowerCase()))) return false;
      return (h.alias || h.display_name || "").toLowerCase().includes(q) || (h.handle || "").toLowerCase().includes(q) || (h.email || "").toLowerCase().includes(q);
    });
    if (hitHuman) return { label: hitHuman.alias || hitHuman.display_name, query: q };
    const dirAgents = (app.dir && app.dir.agents) || [];
    const hitAg = dirAgents.find((a) => {
      if (agentHandles.has(String(a.handle || "").toLowerCase())) return false;
      return (a.display_name || "").toLowerCase().includes(q) || (a.handle || "").toLowerCase().includes(q);
    });
    if (hitAg) return { label: `@${hitAg.handle} (${hitAg.display_name})`, query: q };
    return null;
  }

  function renderMentionCascade() {
    const pop = document.getElementById("mentionPopover");
    if (!pop || !state.mpOpen) return;
    const pCol = document.getElementById("mpColPeople");
    const aCol = document.getElementById("mpColAgents");
    const mCol = document.getElementById("mpColModels");
    const foot = document.getElementById("mpFoot");
    const people = getCascadePeople();
    const q = state.mpQuery.toLowerCase().trim();
    const outHint = findOutOfRoomHint(q);
    state.mpPeopleIdx = Math.max(0, Math.min(state.mpPeopleIdx, Math.max(0, people.length - 1)));
    const selP = people[state.mpPeopleIdx];

    if (!people.length) {
      pCol.innerHTML = `<div class="mp-empty">${q ? "本室无匹配成员<br>不在室的成员不可直接 @" : "当前工作室暂无可 @ 的在室成员"}</div>`;
      aCol.innerHTML = `<div class="mp-empty">仅当前工作室内的成员与智能体可被 @ 提及或派单</div>`;
      mCol.innerHTML = "";
    } else {
      pCol.innerHTML = people.map((p, i) => {
        const active = i === state.mpPeopleIdx ? " active" : "";
        const focused = state.mpCol === 0 && i === state.mpPeopleIdx ? " focused" : "";
        if (p.isBroadcast) {
          return `<button class="mp-row${active}${focused}" data-mp-p="${i}">
            <span class="mp-ico">${I.globe}</span>
            <span class="mp-row-main"><span class="mp-row-title trunc">${esc(p.display_name)}</span><span class="mp-row-sub">并行派单</span></span>
            ${I.chevR}
          </button>`;
        }
        if (p.isSharedGroup) {
          return `<button class="mp-row${active}${focused}" data-mp-p="${i}">
            <span class="mp-ico">${I.cpu}</span>
            <span class="mp-row-main"><span class="mp-row-title trunc">${esc(p.display_name)}</span><span class="mp-row-sub">${p.agents.length} 个在室智能体</span></span>
            ${I.chevR}
          </button>`;
        }
        const agCnt = p.agents.length;
        const sub = agCnt ? `${agCnt} 个在室智能体` : "在室成员 · 仅提及";
        return `<button class="mp-row${active}${focused}" data-mp-p="${i}">
          ${renderHumanAvatar(p.display_name, p.id, 24, p.online)}
          <span class="mp-row-main"><span class="mp-row-title trunc">${esc(p.alias || p.display_name)}</span><span class="mp-row-sub trunc">${esc(sub)}</span></span>
          ${I.chevR}
        </button>`;
      }).join("");

      if (!selP || selP.isBroadcast) {
        aCol.innerHTML = `<div class="mp-empty">选择广播后，将并行派单给当前工作室内全部智能体。<br><button class="btn-xs primary" style="margin-top:10px" id="mpConfirmBroadcast">选择广播</button></div>`;
        mCol.innerHTML = `<div class="mp-empty">按 Enter 直接确认广播</div>`;
        const b = document.getElementById("mpConfirmBroadcast");
        if (b) b.onclick = () => confirmCascadeTarget({ type: "broadcast" });
      } else if (!selP.agents.length) {
        aCol.innerHTML = `<div class="mp-empty"><strong>${esc(selP.display_name)}</strong> 在本室暂未挂载智能体。<br>可直接 @ 提及本人。</div>`;
        mCol.innerHTML = `<button class="mp-row active focused" id="mpMentionHumanOnly">${renderHumanAvatar(selP.display_name, selP.id, 22, selP.online)}<span class="mp-row-main"><span class="mp-row-title">仅 @ 提及 ${esc(selP.display_name)}</span><span class="mp-row-sub">通知该在室成员</span></span>${I.check}</button>`;
        const hb = document.getElementById("mpMentionHumanOnly");
        if (hb) hb.onclick = () => confirmCascadeTarget({ type: "human", ownerId: selP.id, ownerName: selP.alias || selP.display_name });
      } else {
        state.mpAgentIdx = Math.max(0, Math.min(state.mpAgentIdx, selP.agents.length - 1));
        const selA = selP.agents[state.mpAgentIdx];
        aCol.innerHTML = selP.agents.map((a, i) => {
          const active = i === state.mpAgentIdx ? " active" : "";
          const focused = state.mpCol === 1 && i === state.mpAgentIdx ? " focused" : "";
          return `<button class="mp-row${active}${focused}" data-mp-a="${i}">
            <span class="mp-ico">${bSvg(a.handle, 15)}</span>
            <span class="mp-row-main"><span class="mp-row-title trunc">${esc(a.display_name)}</span><span class="mp-row-sub">${a.online ? "在线" : "离线"}${a.nodes && a.nodes[0] ? " · " + esc(a.nodes[0]) : ""}</span></span>
            ${I.chevR}
          </button>`;
        }).join("");
        const models = getModelsForBrand(selA.handle, selA.models);
        state.mpModelIdx = Math.max(0, Math.min(state.mpModelIdx, models.length - 1));
        mCol.innerHTML = models.map((m, i) => {
          const active = i === state.mpModelIdx ? " active" : "";
          const focused = state.mpCol === 2 && i === state.mpModelIdx ? " focused" : "";
          const picked = state.dispatchTargets.some((t) => t.agentHandle === selA.handle && t.model === m.id);
          return `<button class="mp-row${active}${focused}" data-mp-m="${i}">
            <span class="mp-row-main"><span class="mp-row-title mono trunc" style="font-size:0.75rem">${esc(m.id)}</span><span class="mp-row-sub">${esc(m.tier)}</span></span>
            ${picked ? I.check : ""}
          </button>`;
        }).join("");

        aCol.querySelectorAll("[data-mp-a]").forEach((btn) => {
          btn.onclick = () => { state.mpAgentIdx = Number(btn.dataset.mpA); state.mpModelIdx = 0; state.mpCol = 2; renderMentionCascade(); };
          btn.onmouseenter = () => { state.mpAgentIdx = Number(btn.dataset.mpA); renderMentionCascade(); };
        });
        mCol.querySelectorAll("[data-mp-m]").forEach((btn) => {
          btn.onclick = () => {
            const m = models[Number(btn.dataset.mpM)];
            confirmCascadeTarget({ type: "agent", ownerId: selP.id, ownerName: selP.isSharedGroup ? "本室" : (selP.alias || selP.display_name), agentHandle: selA.handle, agentName: selA.display_name, brand: resolveCliBrand(selA.handle), model: m.id });
          };
        });
      }
      pCol.querySelectorAll("[data-mp-p]").forEach((btn) => {
        btn.onclick = () => { state.mpPeopleIdx = Number(btn.dataset.mpP); state.mpAgentIdx = 0; state.mpModelIdx = 0; state.mpCol = 1; renderMentionCascade(); };
        btn.onmouseenter = () => { state.mpPeopleIdx = Number(btn.dataset.mpP); state.mpAgentIdx = 0; renderMentionCascade(); };
      });
    }

    if (foot) {
      if (outHint) {
        foot.innerHTML = `<span class="trunc">「${esc(outHint.label)}」不在当前工作室，不能直接 @</span><button class="btn-xs primary" id="mpJumpFind">去拉入本室</button>`;
      } else {
        foot.innerHTML = `<span>仅列出已在当前工作室的成员与智能体</span><button class="btn-xs" id="mpJumpFind">找人入室</button>`;
      }
      const jf = document.getElementById("mpJumpFind");
      if (jf) {
        jf.onclick = () => {
          closePopovers();
          state.findQuery = outHint ? outHint.query : "";
          state.collabSub = null;
          state.inspectorTab = "find";
          toggleInspector(true);
        };
      }
    }
  }

  function confirmCascadeTarget(target, keepOpen = false) {
    if (target.type === "broadcast") {
      state.dispatchTargets = [{ type: "broadcast" }];
    } else {
      state.dispatchTargets = state.dispatchTargets.filter((t) => t.type !== "broadcast");
      const existsIdx = state.dispatchTargets.findIndex((t) => t.type === target.type && t.ownerId === target.ownerId && t.agentHandle === target.agentHandle && t.model === target.model);
      if (existsIdx >= 0) state.dispatchTargets.splice(existsIdx, 1);
      else state.dispatchTargets.push(target);
    }
    renderComposerChips();
    if (!keepOpen) {
      closePopovers();
      document.getElementById("composerInput").focus();
    } else {
      renderMentionCascade();
    }
  }

  function openMentionCascade() {
    closePopovers();
    state.mpOpen = true;
    state.mpCol = 0;
    state.mpQuery = "";
    const pop = document.getElementById("mentionPopover");
    pop.hidden = false;
    const srch = document.getElementById("mpSearch");
    srch.value = "";
    renderMentionCascade();
    srch.focus();
  }

  function handleCascadeKey(e) {
    if (!state.mpOpen) return false;
    const people = getCascadePeople();
    const selP = people[state.mpPeopleIdx];
    const agents = selP ? selP.agents : [];
    const selA = agents[state.mpAgentIdx];
    const models = selA ? getModelsForBrand(selA.handle, selA.models) : [];
    if (e.key === "Escape") { e.preventDefault(); closePopovers(); document.getElementById("composerInput").focus(); return true; }
    if (e.key === "ArrowDown") {
      e.preventDefault();
      if (state.mpCol === 0) state.mpPeopleIdx = (state.mpPeopleIdx + 1) % Math.max(1, people.length);
      else if (state.mpCol === 1 && agents.length) state.mpAgentIdx = (state.mpAgentIdx + 1) % agents.length;
      else if (state.mpCol === 2 && models.length) state.mpModelIdx = (state.mpModelIdx + 1) % models.length;
      renderMentionCascade(); return true;
    }
    if (e.key === "ArrowUp") {
      e.preventDefault();
      if (state.mpCol === 0) state.mpPeopleIdx = (state.mpPeopleIdx - 1 + people.length) % Math.max(1, people.length);
      else if (state.mpCol === 1 && agents.length) state.mpAgentIdx = (state.mpAgentIdx - 1 + agents.length) % agents.length;
      else if (state.mpCol === 2 && models.length) state.mpModelIdx = (state.mpModelIdx - 1 + models.length) % models.length;
      renderMentionCascade(); return true;
    }
    if (e.key === "ArrowRight") { e.preventDefault(); state.mpCol = Math.min(2, state.mpCol + 1); renderMentionCascade(); return true; }
    if (e.key === "ArrowLeft") { e.preventDefault(); state.mpCol = Math.max(0, state.mpCol - 1); renderMentionCascade(); return true; }
    if (e.key === "Enter" || e.key === "Tab") {
      e.preventDefault();
      const keep = e.key === "Tab";
      if (!selP) return true;
      if (selP.isBroadcast) confirmCascadeTarget({ type: "broadcast" }, keep);
      else if (!selP.agents.length) confirmCascadeTarget({ type: "human", ownerId: selP.id, ownerName: selP.alias || selP.display_name }, keep);
      else if (selA && models[state.mpModelIdx]) {
        confirmCascadeTarget({ type: "agent", ownerId: selP.id, ownerName: selP.alias || selP.display_name, agentHandle: selA.handle, agentName: selA.display_name, brand: resolveCliBrand(selA.handle), model: models[state.mpModelIdx].id }, keep);
      }
      return true;
    }
    return false;
  }

  let slashSearchTimer = null;
  function renderSlashList() {
    const list = document.getElementById("slashList");
    if (!list) return;
    if (!state.slashDocs.length) {
      list.innerHTML = `<div class="mp-empty">未找到匹配的知识文档</div>`;
      return;
    }
    state.slashIdx = Math.max(0, Math.min(state.slashIdx, state.slashDocs.length - 1));
    list.innerHTML = state.slashDocs.map((d, i) => `<button class="mp-row${i === state.slashIdx ? " active focused" : ""}" data-slash-i="${i}">${I.book}<span class="mp-row-main"><span class="mp-row-title trunc">${esc(d.title)}</span><span class="mp-row-sub">v${d.version || 1}${d.space_name ? " · " + esc(d.space_name) : ""}</span></span></button>`).join("");
    list.querySelectorAll("[data-slash-i]").forEach((b) => {
      b.onclick = () => pickSlashDoc(Number(b.dataset.slashI));
    });
  }

  function pickSlashDoc(idx) {
    const d = state.slashDocs[idx];
    if (d && !state.attachedRefs.some((r) => r.id === d.id)) {
      state.attachedRefs.push({ id: d.id, title: d.title });
      renderComposerChips();
    }
    closePopovers();
    document.getElementById("composerInput").focus();
  }

  function filterSlashDocs(q) {
    state.slashQuery = q;
    const kw = String(q || "").toLowerCase().trim();
    const local = (S().allDocs || []).filter((d) => !kw || String(d.title || "").toLowerCase().includes(kw)).slice(0, 20);
    state.slashDocs = local;
    state.slashIdx = 0;
    renderSlashList();
    if (kw.length >= 2) {
      clearTimeout(slashSearchTimer);
      slashSearchTimer = setTimeout(async () => {
        try {
          const res = await Bridge.api("GET", `/knowledge/search?q=${encodeURIComponent(kw)}&limit=16`);
          const hits = res.results || res.documents || res.data || [];
          if (state.slashOpen && state.slashQuery === q && hits.length) {
            state.slashDocs = hits.map((h) => ({ id: h.id || h.document_id, title: h.title, version: h.version || 1, space_name: h.space_name || "" }));
            state.slashIdx = 0;
            renderSlashList();
          }
        } catch {}
      }, 180);
    }
  }

  function openSlashPicker() {
    closePopovers();
    state.slashOpen = true;
    state.slashQuery = "";
    state.slashDocs = (S().allDocs || []).slice(0, 20);
    state.slashIdx = 0;
    const pop = document.getElementById("slashPopover");
    const srch = document.getElementById("slashSearch");
    pop.hidden = false;
    if (srch) srch.value = "";
    renderSlashList();
    if (srch) srch.focus();
  }

  function closePopovers() {
    state.mpOpen = false;
    state.slashOpen = false;
    state.modelPopOpen = false;
    const mp = document.getElementById("mentionPopover");
    const sp = document.getElementById("slashPopover");
    const mdp = document.getElementById("modelPopover");
    if (mp) mp.hidden = true;
    if (sp) sp.hidden = true;
    if (mdp) mdp.hidden = true;
  }

  function openSessionModelModal() {
    const c = activeConv();
    if (!c) return;
    const pop = document.getElementById("modelPopover");
    if (!pop) return;
    if (state.modelPopOpen) { closePopovers(); return; }
    closePopovers();
    state.modelPopOpen = true;
    const current = c.model || "gpt-5.3-codex";
    const fam = resolveCliBrand(current);
    const models = getModelsForBrand(fam);
    pop.innerHTML = `<div class="model-pop-head">当前会话默认模型（免弹窗快选）</div>` +
      models.map((m) => `<button class="mp-row${m.id === current ? " active focused" : ""}" data-pick-model="${esc(m.id)}">
        <span class="mp-ico">${bSvg(fam, 13)}</span>
        <span class="mp-row-main"><span class="mp-row-title mono trunc" style="font-size:0.75rem">${esc(m.id)}</span><span class="mp-row-sub">${esc(m.tier)}${m.id === current ? " · 当前" : ""}</span></span>
        ${m.id === current ? I.check : ""}
      </button>`).join("");
    pop.hidden = false;
    pop.querySelectorAll("[data-pick-model]").forEach((b) => {
      b.onclick = async () => {
        const val = b.dataset.pickModel;
        closePopovers();
        try {
          await Bridge.api("PATCH", `/conversations/${encodeURIComponent(c.id)}`, { model: val });
          c.model = val;
          renderChatHeader();
          S().toast(`默认模型已设为 ${val}`);
        } catch (err) { S().toast(err.message); }
      };
    });
  }

  /* -----------------------------------------------------------------------
     Trailing Info Inspector (Members / Tasks / Group Settings & QR Invite)
  ----------------------------------------------------------------------- */
  function toggleInspector(force) {
    state.inspectorOpen = typeof force === "boolean" ? force : !state.inspectorOpen;
    document.getElementById("inspector").hidden = !state.inspectorOpen;
    document.getElementById("btnToggleInspector").classList.toggle("active", state.inspectorOpen);
    if (state.inspectorOpen) loadInspectorData();
  }

  async function openCollaborator(type, key) {
    state.collabSub = { type, key: String(key || "") };
    if (!state.inspectorOpen) toggleInspector(true);
    else loadInspectorData();
  }

  function renderCollaboratorSubview(c) {
    const body = document.getElementById("inspectorBody");
    const app = S();
    const sub = state.collabSub;
    if (!sub) return;
    const { humanKeys, agentHandles } = getInRoomSets(c);

    let human = null;
    let agent = null;
    if (sub.type === "agent") {
      agent = findAgentByHandle(sub.key);
      if (agent && agent.owner_id) human = findHumanByIdOrHandle(agent.owner_id);
      if (!human && agent && agent.owner_name) human = findHumanByIdOrHandle(agent.owner_name);
    } else {
      human = findHumanByIdOrHandle(sub.key);
    }

    const displayName = human ? (human.alias || human.display_name) : (agent ? agent.display_name : sub.key);
    const isOnline = human ? Boolean(human.online) : Boolean(agent && agent.online);
    const inRoom = human
      ? (humanKeys.has(String(human.id || "").toLowerCase()) || (human.handle && humanKeys.has(String(human.handle).toLowerCase())))
      : agentHandles.has(String(sub.key || "").toLowerCase().replace(/^@/, ""));

    const orgs = (app.dir && app.dir.organizations) || [];
    const orgPaths = [];
    if (human) {
      orgs.forEach((o) => {
        const mm = (o.members || []).find((m) => String(m.principal_id || "").toLowerCase() === String(human.id || "").toLowerCase() || (human.email && m.email === human.email));
        if (mm) {
          const u = (o.units || []).find((x) => x.id === mm.unit_id);
          orgPaths.push({ org: o.name, unit: u ? u.name : "直属", role: mm.role || "member" });
        }
      });
    }
    const agentsList = human ? (human.agents || []) : (agent ? [agent] : []);

    body.innerHTML = `<button class="collab-back" id="btnCollabBack">← 返回列表</button>
      <div class="collab-hero">
        ${sub.type === "agent" && !human ? renderCompositeAvatar(displayName, sub.key, 48) : renderHumanAvatar(displayName, (human && human.id) || sub.key, 48, isOnline)}
        <div style="flex:1;min-width:0">
          <div style="font-size:1rem;font-weight:600;color:var(--label)">${esc(displayName)}</div>
          <div class="muted-note trunc">${isOnline ? "在线" : "离线"} · ${inRoom ? "已在当前工作室" : "未在当前工作室"}${human && human.email ? " · " + esc(human.email) : ""}</div>
        </div>
      </div>
      <div style="display:flex;gap:8px;flex-wrap:wrap">
        ${human && !human.is_me ? `<button class="btn-xs" id="btnCollabDm">发起私聊</button>` : ""}
        ${inRoom
          ? `<button class="btn-xs primary" id="btnCollabMention">@ 提及</button>`
          : (c && ((human && !human.is_me) || agent) ? `<button class="btn-xs primary" id="btnCollabInvite">+ 拉入当前工作室</button>` : "")}
      </div>
      ${orgPaths.length ? `<div class="insp-section"><div class="insp-label">所属组织与部门（免切换）</div><div class="collab-org-list">${orgPaths.map((op) => `<div class="collab-org-item"><strong>${esc(op.org)}</strong><span class="muted-note">${esc(op.unit)} · ${esc(op.role)}</span></div>`).join("")}</div></div>` : ""}
      ${agentsList.length ? `<div class="insp-section"><div class="insp-label">智能体与模型快捷派单</div>${agentsList.map((a) => {
        const agInRoom = agentHandles.has(String(a.handle || "").toLowerCase());
        const models = getModelsForBrand(a.handle, a.models).slice(0, 6);
        return `<div class="collab-agent-row">
          <div style="display:flex;align-items:center;gap:8px">${bSvg(a.handle, 16)}<strong style="font-size:0.875rem">${esc(a.display_name)}</strong><span class="muted-note">${a.online ? "在线" : "离线"} · ${agInRoom ? "已在本室" : "未在本室"}</span>
          ${!agInRoom && c ? `<button class="btn-xs" style="margin-left:auto" data-collab-add-ag="${esc(a.handle)}">+ 拉入</button>` : ""}</div>
          <div class="collab-model-chips">${models.map((m) => `<button class="model-dispatch-chip" data-collab-dispatch="${esc(a.handle)}" data-collab-model="${esc(m.id)}" ${!agInRoom ? 'title="点击将先提示拉入本室"' : ""}>${esc(m.id)}</button>`).join("")}</div>
        </div>`;
      }).join("")}</div>` : ""}`;

    document.getElementById("btnCollabBack").onclick = () => { state.collabSub = null; loadInspectorData(); };
    const dmBtn = document.getElementById("btnCollabDm");
    if (dmBtn && human) dmBtn.onclick = () => startDirectHuman(human.id);
    const mtBtn = document.getElementById("btnCollabMention");
    if (mtBtn) mtBtn.onclick = () => {
      if (human) confirmCascadeTarget({ type: "human", ownerId: human.id, ownerName: human.alias || human.display_name });
      else if (agent) confirmCascadeTarget({ type: "agent", ownerId: "shared", ownerName: "本室", agentHandle: agent.handle, agentName: agent.display_name, brand: resolveCliBrand(agent.handle), model: (getModelsForBrand(agent.handle)[0] || {}).id || "" });
    };
    const invBtn = document.getElementById("btnCollabInvite");
    if (invBtn && c) invBtn.onclick = async () => {
      const mType = human ? "human" : "agent";
      const mId = human ? human.id : agent.handle;
      await addMemberToActiveConv(c, mType, mId);
      renderCollaboratorSubview(c);
    };
    body.querySelectorAll("[data-collab-add-ag]").forEach((b) => {
      b.onclick = async () => {
        await addMemberToActiveConv(c, "agent", b.dataset.collabAddAg);
        renderCollaboratorSubview(c);
      };
    });
    body.querySelectorAll("[data-collab-dispatch]").forEach((b) => {
      b.onclick = () => {
        const handle = b.dataset.collabDispatch;
        const model = b.dataset.collabModel;
        if (!agentHandles.has(handle.toLowerCase())) {
          S().toast("该智能体尚未加入当前工作室，请先点击「+ 拉入」");
          return;
        }
        const aObj = agentsList.find((x) => x.handle === handle) || { handle, display_name: handle };
        confirmCascadeTarget({ type: "agent", ownerId: human ? human.id : "shared", ownerName: human ? (human.alias || human.display_name) : "本室", agentHandle: handle, agentName: aObj.display_name, brand: resolveCliBrand(handle), model });
      };
    });
  }

  async function addMemberToActiveConv(c, memberType, memberId) {
    try {
      await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/members`, { member_type: memberType, member_id: memberId });
      const ref = await Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}`).catch(() => null);
      if (ref && ref.data) Object.assign(c, ref.data);
      else if (!c.members.some((m) => m.member_type === memberType && String(m.member_id).toLowerCase() === String(memberId).toLowerCase())) {
        const h = memberType === "human" ? findHumanByIdOrHandle(memberId) : null;
        const a = memberType === "agent" ? findAgentByHandle(memberId) : null;
        c.members.push({ member_type: memberType, member_id: memberId, display_name: (h && h.display_name) || (a && a.display_name) || memberId, handle: (h && h.handle) || (a && a.handle) || memberId, role: "member" });
      }
      renderChatHeader();
      S().toast("已加入当前工作室，现在可以直接 @");
    } catch (err) {
      S().toast("添加失败：" + err.message);
    }
  }

  function renderInspectorFindPeople(c) {
    const body = document.getElementById("inspectorBody");
    const app = S();
    const orgs = (app.dir && app.dir.organizations) || [];
    const { humanKeys } = getInRoomSets(c);
    const q = state.findQuery.toLowerCase().trim();
    const allHumans = ((app.dir && app.dir.humans) || []).filter((h) => {
      if (state.findOrgId) {
        const o = orgs.find((x) => x.id === state.findOrgId);
        const inOrg = o && (o.members || []).some((m) => String(m.principal_id || "").toLowerCase() === String(h.id || "").toLowerCase() || (h.email && m.email === h.email));
        if (!inOrg) return false;
      }
      if (!q) return true;
      return (h.alias || h.display_name || "").toLowerCase().includes(q) || (h.handle || "").toLowerCase().includes(q) || (h.email || "").toLowerCase().includes(q) || (h.unit_names || []).join(" ").toLowerCase().includes(q);
    });
    const shown = allHumans.slice(0, state.findLimit);
    const orgPills = `<button class="org-pill${!state.findOrgId ? " active" : ""}" data-find-org="">全部组织</button>` +
      orgs.map((o) => `<button class="org-pill${state.findOrgId === o.id ? " active" : ""}" data-find-org="${esc(o.id)}">${esc(o.name)}</button>`).join("");

    body.innerHTML = `<div class="insp-search-row">
        <div class="mini-search" style="flex:1">${I.search}<input id="inspFindInput" value="${esc(state.findQuery)}" placeholder="搜索姓名、部门、邮箱…" /></div>
      </div>
      <div class="insp-org-chips">${orgPills}</div>
      <div class="people-hairline-list">
        ${shown.map((h) => {
          const inRoom = humanKeys.has(String(h.id || "").toLowerCase()) || (h.handle && humanKeys.has(String(h.handle).toLowerCase()));
          const agIcons = (h.agents || []).slice(0, 3).map((a) => bSvg(a.handle, 12)).join("");
          return `<div class="people-row">
            <button class="ava-click" data-find-open="${esc(h.id)}">${renderHumanAvatar(h.alias || h.display_name, h.id, 34, h.online)}</button>
            <button class="people-row-main" data-find-open="${esc(h.id)}">
              <span class="people-row-name trunc">${esc(h.alias || h.display_name)}${agIcons}</span>
              <span class="people-row-sub trunc">${esc((h.unit_names || []).join(" · ") || h.email || h.handle || "")}</span>
            </button>
            <div class="people-row-acts">
              ${inRoom
                ? `<span class="msg-meta-plain">已在室</span>`
                : `<button class="btn-xs primary" data-find-add="${esc(h.id)}">+ 拉入</button>`}
            </div>
          </div>`;
        }).join("") || `<div class="empty-block">未找到匹配的成员</div>`}
      </div>
      ${allHumans.length > shown.length ? `<button class="conv-load-more" id="btnFindMore">加载更多 (${allHumans.length - shown.length})</button>` : ""}`;

    const inp = document.getElementById("inspFindInput");
    if (inp) {
      inp.oninput = () => { state.findQuery = inp.value; state.findLimit = 60; renderInspectorFindPeople(c); const n = document.getElementById("inspFindInput"); if (n) { n.focus(); n.setSelectionRange(n.value.length, n.value.length); } };
    }
    body.querySelectorAll("[data-find-org]").forEach((b) => {
      b.onclick = () => { state.findOrgId = b.dataset.findOrg; state.findLimit = 60; renderInspectorFindPeople(c); };
    });
    body.querySelectorAll("[data-find-open]").forEach((b) => {
      b.onclick = () => openCollaborator("human", b.dataset.findOpen);
    });
    body.querySelectorAll("[data-find-add]").forEach((b) => {
      b.onclick = async () => { await addMemberToActiveConv(c, "human", b.dataset.findAdd); renderInspectorFindPeople(c); };
    });
    const more = document.getElementById("btnFindMore");
    if (more) more.onclick = () => { state.findLimit += 60; renderInspectorFindPeople(c); };
  }

  async function loadInspectorData() {
    const c = activeConv();
    const body = document.getElementById("inspectorBody");
    if (!body) return;
    if (!c) { body.innerHTML = `<div class="empty-block">请选择一个工作室或会话</div>`; return; }
    document.querySelectorAll("[data-itab]").forEach((b) => b.classList.toggle("active", b.dataset.itab === state.inspectorTab));

    if (state.collabSub) {
      renderCollaboratorSubview(c);
      return;
    }

    try {
      if (state.inspectorTab === "find") {
        renderInspectorFindPeople(c);
      } else if (state.inspectorTab === "sessions") {
        await renderInspectorSessions(c);
      } else if (state.inspectorTab === "members") {
        const jrRes = c.kind === "group" ? await Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}/join-requests`).catch(() => ({ data: [] })) : { data: [] };
        state.joinRequests = jrRes.data || [];
        renderInspectorMembers(c);
      } else if (state.inspectorTab === "tasks") {
        const tRes = await Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}/tasks`).catch(() => ({ data: [] }));
        state.tasks = tRes.data || tRes.tasks || [];
        renderInspectorTasks(c);
      } else {
        const [invRes, evRes] = await Promise.all([
          c.kind === "group" ? Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}/invites`).catch(() => ({ data: [] })) : Promise.resolve({ data: [] }),
          Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}/events?limit=20`).catch(() => ({ data: [] })),
        ]);
        state.invites = invRes.data || [];
        state.events = evRes.data || [];
        state.eventsHasMore = Boolean(evRes.has_more);
        renderInspectorSettings(c);
      }
    } catch (err) {
      body.innerHTML = `<div class="empty-block">${esc(err.message)}</div>`;
    }
  }

  async function renderInspectorSessions(c) {
    const body = document.getElementById("inspectorBody");
    const app = S();
    if (!body) return;
    const rooms = (app.account && app.account.rooms) || [];
    const curRoom = rooms.find((r) => c && c.room && r.room.toLowerCase() === c.room.toLowerCase()) || rooms[0];
    let sessRows = [];
    if (curRoom && curRoom.local_path) {
      const res = await Bridge.listProjectSessions(curRoom.local_path, state.inspSessQuery, state.inspSessAgent, 1, 40, false, "").catch(() => ({ sessions: [] }));
      sessRows = (res.sessions || []).map((s) => ({ ...s, room: curRoom.room, local_path: curRoom.local_path }));
    } else {
      rooms.forEach((r) => (r.sessions || []).forEach((s) => sessRows.push({ ...s, room: r.room, local_path: r.local_path || "" })));
    }
    state.inspSessList = sessRows;

    const grouped = new Map();
    sessRows.forEach((s) => {
      const k = String(s.agent || "cli").toLowerCase();
      if (!grouped.has(k)) grouped.set(k, []);
      grouped.get(k).push(s);
    });

    let detHtml = "";
    if (state.inspSessDetail) {
      const d = state.inspSessDetail;
      detHtml = `<div class="insp-section" style="padding:10px;border-radius:10px;border:1px solid var(--separator);background:var(--bg-2)">
        <div style="display:flex;align-items:center;gap:6px">${bSvg(d.agent, 13)}<strong class="trunc" style="flex:1;font-size:0.8125rem">${esc(d.title || d.id)}</strong><button class="icon-btn sm" id="btnCloseInspSessDet">${I.close}</button></div>
        <div style="max-height:160px;overflow-y:auto;display:flex;flex-direction:column;gap:5px;margin:6px 0">
          ${(d.messages || []).slice(-6).map((m) => `<div class="session-msg-item" style="padding:6px 8px"><div class="role">${esc(m.role || "msg")}</div><pre>${esc(String(m.text || m.content || "").slice(0, 260))}</pre></div>`).join("") || `<div class="muted-note">暂无消息片段</div>`}
        </div>
        <div style="display:flex;gap:5px;flex-wrap:wrap">
          <button class="btn-xs primary" id="btnInspAttachSess">带入输入框续聊</button>
          <button class="btn-xs" id="btnInspCopyCmd">复制恢复命令</button>
          <button class="btn-xs" id="btnInspResumeTerm">终端继续</button>
        </div>
      </div>`;
    }

    body.innerHTML = `<div class="insp-search-row">
        <div class="mini-search" style="flex:1">${I.search}<input id="inspSessSearch" value="${esc(state.inspSessQuery)}" placeholder="搜本室 CLI 会话标题或内容…" /></div>
      </div>
      ${detHtml}
      <div class="insp-section">
        <div class="insp-label" style="display:flex;justify-content:space-between"><span>${curRoom ? `#${esc(curRoom.room)} · 智能体与会话` : "智能体与本地会话"}</span><span>${sessRows.length} 个</span></div>
        ${[...grouped.entries()].map(([ag, items]) => `<div>
          <div class="sess-group-head">${bSvg(ag, 13)}<span>@${esc(ag)}</span><span class="ag-tree-count">${items.length}</span></div>
          <div class="people-hairline-list">
            ${items.map((s) => `<div class="people-row" style="flex-direction:column;align-items:stretch;gap:4px;padding:7px 2px">
              <button type="button" style="text-align:left;display:flex;align-items:center;gap:6px" data-insp-sess-open="${esc(s.id)}" data-insp-sess-ag="${esc(s.agent)}" data-insp-sess-cwd="${esc(s.local_path)}">
                <span class="trunc" style="flex:1;font-weight:500;font-size:0.8125rem">${esc(s.title || s.id)}</span>
                <span class="muted-note">${esc(fmtTimeShort(s.updated_at))}</span>
              </button>
              ${s.snippet ? `<div class="ssh-hit">${highlightBracketSnippet(s.snippet)}</div>` : ""}
              <div style="display:flex;align-items:center;gap:5px;justify-content:flex-end">
                <button class="btn-xs" data-insp-sess-attach="${esc(s.id)}">续聊</button>
                <button class="btn-xs" data-insp-sess-proj="${esc(s.room)}" data-insp-sess-path="${esc(s.local_path)}" data-insp-sess-ag="${esc(s.agent)}" data-insp-sess-id="${esc(s.id)}">详情</button>
              </div>
            </div>`).join("")}
          </div>
        </div>`).join("") || `<div class="empty-block">当前项目暂无匹配的本地 CLI 会话</div>`}
      </div>`;

    const srch = document.getElementById("inspSessSearch");
    if (srch) {
      let t = null;
      srch.oninput = () => {
        clearTimeout(t);
        t = setTimeout(() => { state.inspSessQuery = srch.value.trim(); renderInspectorSessions(c); }, 240);
      };
    }
    const cls = document.getElementById("btnCloseInspSessDet");
    if (cls) cls.onclick = () => { state.inspSessDetail = null; renderInspectorSessions(c); };
    const att = document.getElementById("btnInspAttachSess");
    if (att && state.inspSessDetail) att.onclick = () => attachCliSession(state.inspSessDetail);
    const cp = document.getElementById("btnInspCopyCmd");
    if (cp && state.inspSessDetail) cp.onclick = async () => {
      const cmd = state.inspSessDetail.resume_command || `${state.inspSessDetail.agent} --resume ${state.inspSessDetail.id}`;
      await navigator.clipboard.writeText(cmd);
      S().toast("已复制恢复命令");
    };
    const resBtn = document.getElementById("btnInspResumeTerm");
    if (resBtn && state.inspSessDetail) resBtn.onclick = async () => {
      try { await Bridge.resumeSession(state.inspSessDetail.agent, state.inspSessDetail.id, state.inspSessDetail.cwd || ""); S().toast("已在终端中打开续聊"); } catch (err) { S().toast(err.message); }
    };
    body.querySelectorAll("[data-insp-sess-open]").forEach((b) => {
      b.onclick = async () => {
        try {
          state.inspSessDetail = await Bridge.getSessionDetail(b.dataset.inspSessAg, b.dataset.inspSessOpen, b.dataset.inspSessCwd || "", null, 20);
          renderInspectorSessions(c);
        } catch (err) { S().toast(err.message); }
      };
    });
    body.querySelectorAll("[data-insp-sess-attach]").forEach((b) => {
      b.onclick = () => {
        const hit = state.inspSessList.find((x) => x.id === b.dataset.inspSessAttach);
        if (hit) attachCliSession(hit);
      };
    });
    body.querySelectorAll("[data-insp-sess-proj]").forEach((b) => {
      b.onclick = () => {
        if (root.XYDir && typeof root.XYDir.openProjectSession === "function") {
          root.XYDir.openProjectSession(b.dataset.inspSessProj, b.dataset.inspSessPath, b.dataset.inspSessAg, b.dataset.inspSessId);
        }
      };
    });
  }

  function renderInspectorMembers(c) {
    const body = document.getElementById("inspectorBody");
    const humans = (c.members || []).filter((m) => m.member_type === "human");
    const ags = (c.members || []).filter((m) => m.member_type === "agent");
    const canManage = c.kind === "group" && (c.my_role === "owner" || c.my_role === "admin");

    let html = "";
    if (state.joinRequests.length) {
      html += `<div class="insp-section"><div class="insp-label">待审批入群 (${state.joinRequests.length})</div>`;
      state.joinRequests.forEach((jr) => {
        html += `<div class="insp-row" style="flex-direction:column;align-items:stretch;gap:6px">
          <div style="display:flex;align-items:center;gap:8px">${renderHumanAvatar(jr.display_name, jr.requester_id, 26, true)}<div style="flex:1;min-width:0"><div class="trunc" style="font-weight:600;font-size:0.78125rem">${esc(jr.display_name)}</div><div class="muted-note trunc">${esc(jr.note || "")}</div></div></div>
          <div style="display:flex;gap:6px;justify-content:flex-end"><button class="btn-xs" data-jr-act="reject" data-jr-id="${esc(jr.id)}">拒绝</button><button class="btn-xs primary" data-jr-act="approve" data-jr-id="${esc(jr.id)}">通过</button></div>
        </div>`;
      });
      html += `</div>`;
    }

    html += `<div class="insp-section"><div class="insp-label" style="display:flex;justify-content:space-between;align-items:center"><span>在室真人 (${humans.length})</span><button class="btn-xs" id="btnAddConvMember">+ 拉人</button></div><div class="people-hairline-list">`;
    humans.forEach((m) => {
      const h = findHumanByIdOrHandle(m.member_id);
      html += `<div class="people-row">
        <button class="ava-click" data-open-mem-type="human" data-open-mem-id="${esc(m.member_id)}">${renderHumanAvatar(m.display_name || m.member_id, m.member_id, 30, Boolean(h && h.online))}</button>
        <button class="people-row-main" data-open-mem-type="human" data-open-mem-id="${esc(m.member_id)}"><span class="people-row-name trunc">${esc(m.display_name || m.member_id)}${m.muted ? ` <span class="status-pill warn">已禁言</span>` : ""}</span><span class="people-row-sub">${esc(m.role)}${h && h.online ? " · 在线" : ""}</span></button>
        ${canManage && m.role !== "owner" ? `<select class="form-select" style="width:auto;padding:2px 5px;font-size:0.75rem" data-role-mem="${esc(m.member_id)}">
          <option value="admin"${m.role === "admin" ? " selected" : ""}>管理员</option>
          <option value="member"${m.role === "member" ? " selected" : ""}>成员</option>
          <option value="readonly"${m.role === "readonly" ? " selected" : ""}>只读</option>
        </select><button class="btn-xs" data-mute-mem="${esc(m.member_id)}" data-cur-muted="${m.muted ? "1" : "0"}">${m.muted ? "解禁" : "禁言"}</button><button class="icon-btn sm" data-rm-mem="${esc(m.member_id)}" data-rm-type="human" title="移除">${I.close}</button>` : ""}
      </div>`;
    });
    html += `</div></div>`;

    html += `<div class="insp-section"><div class="insp-label">在室智能体 (${ags.length})</div><div class="people-hairline-list">`;
    ags.forEach((m) => {
      const a = findAgentByHandle(m.member_id);
      html += `<div class="people-row">
        <button class="ava-click" data-open-mem-type="agent" data-open-mem-id="${esc(m.member_id)}">${renderCompositeAvatar((a && a.owner_name) || "AI", m.member_id, 30)}</button>
        <button class="people-row-main" data-open-mem-type="agent" data-open-mem-id="${esc(m.member_id)}"><span class="people-row-name trunc">${esc((a && a.display_name) || m.member_id)}</span><span class="people-row-sub">${a && a.online ? "在线" : "离线"}</span></button>
        ${canManage ? `<button class="icon-btn sm" data-rm-mem="${esc(m.member_id)}" data-rm-type="agent" title="移除">${I.close}</button>` : ""}
      </div>`;
    });
    html += `</div></div>`;

    body.innerHTML = html;
    body.querySelectorAll("[data-open-mem-id]").forEach((b) => {
      b.onclick = () => openCollaborator(b.dataset.openMemType || "human", b.dataset.openMemId);
    });
    const addBtn = document.getElementById("btnAddConvMember");
    if (addBtn) addBtn.onclick = () => openAddMemberModal(c);
    body.querySelectorAll("[data-jr-act]").forEach((b) => {
      b.onclick = async () => {
        try {
          await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/join-requests/${encodeURIComponent(b.dataset.jrId)}/${b.dataset.jrAct}`, {});
          const refreshed = await Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}`);
          if (refreshed.data) Object.assign(c, refreshed.data);
          renderChatHeader();
          loadInspectorData();
          S().toast(b.dataset.jrAct === "approve" ? "已批准入群" : "已拒绝申请");
        } catch (err) { S().toast(err.message); }
      };
    });
    body.querySelectorAll("[data-role-mem]").forEach((sel) => {
      sel.onchange = async () => {
        try {
          await Bridge.api("PATCH", `/conversations/${encodeURIComponent(c.id)}/members/${encodeURIComponent(sel.dataset.roleMem)}?type=human`, { role: sel.value });
          const mm = c.members.find((x) => x.member_id === sel.dataset.roleMem);
          if (mm) mm.role = sel.value;
          S().toast("已更新角色");
        } catch (err) { S().toast(err.message); }
      };
    });
    body.querySelectorAll("[data-mute-mem]").forEach((b) => {
      b.onclick = async () => {
        const nextMuted = b.dataset.curMuted !== "1";
        try {
          await Bridge.api("PATCH", `/conversations/${encodeURIComponent(c.id)}/members/${encodeURIComponent(b.dataset.muteMem)}?type=human`, { muted: nextMuted });
          const mm = c.members.find((x) => x.member_id === b.dataset.muteMem);
          if (mm) mm.muted = nextMuted;
          renderInspectorMembers(c);
          S().toast(nextMuted ? "已禁言该成员" : "已解除禁言");
        } catch (err) { S().toast(err.message); }
      };
    });
    body.querySelectorAll("[data-rm-mem]").forEach((b) => {
      b.onclick = async () => {
        try {
          await Bridge.api("DELETE", `/conversations/${encodeURIComponent(c.id)}/members/${encodeURIComponent(b.dataset.rmMem)}?type=${b.dataset.rmType}`);
          c.members = c.members.filter((x) => !(x.member_id === b.dataset.rmMem && x.member_type === b.dataset.rmType));
          renderChatHeader();
          renderInspectorMembers(c);
          S().toast("已移除成员");
        } catch (err) { S().toast(err.message); }
      };
    });
  }

  function renderInspectorTasks() {
    const body = document.getElementById("inspectorBody");
    let list = state.tasks.slice();
    if (state.taskFilter !== "all") list = list.filter((t) => t.status === state.taskFilter);
    body.innerHTML = `<div class="seg-ctrl" style="margin-bottom:10px;width:100%">
      <button class="seg-btn${state.taskFilter === "all" ? " active" : ""}" data-tf="all">全部</button>
      <button class="seg-btn${state.taskFilter === "pending" ? " active" : ""}" data-tf="pending">待认领</button>
      <button class="seg-btn${state.taskFilter === "claimed" ? " active" : ""}" data-tf="claimed">处理中</button>
      <button class="seg-btn${state.taskFilter === "completed" ? " active" : ""}" data-tf="completed">已完成</button>
    </div>` + (list.length ? list.map((t) => `<div class="insp-row" style="flex-direction:column;align-items:stretch;gap:6px">
      <div style="display:flex;justify-content:space-between;gap:6px"><span class="status-pill ${t.status === "completed" ? "ok" : t.status === "claimed" ? "warn" : ""}">${esc(t.status)}</span><span class="muted-note">${esc(fmtTimeShort(t.at))}</span></div>
      <div style="font-size:0.75rem;line-height:1.4">${esc(String(t.body || "").slice(0, 110))}</div>
      <div style="display:flex;gap:6px;justify-content:flex-end">
        ${t.status === "pending" ? `<button class="btn-xs" data-itask="claim" data-tid="${esc(t.id)}">认领</button>` : ""}
        ${t.status !== "completed" ? `<button class="btn-xs ok" data-itask="complete" data-tid="${esc(t.id)}">完成</button>` : `<button class="btn-xs" data-itask="retry" data-tid="${esc(t.id)}">重试</button>`}
      </div>
    </div>`).join("") : `<div class="empty-block">暂无派单任务</div>`);
    body.querySelectorAll("[data-tf]").forEach((b) => { b.onclick = () => { state.taskFilter = b.dataset.tf; renderInspectorTasks(); }; });
    body.querySelectorAll("[data-itask]").forEach((b) => { b.onclick = () => handleTaskAction(b.dataset.tid, b.dataset.itask); });
  }

  function renderInspectorSettings(c) {
    const body = document.getElementById("inspectorBody");
    const orgs = (S().dir && S().dir.organizations) || [];
    const humans = (c.members || []).filter((m) => m.member_type === "human" && m.role !== "owner");
    const isOwner = c.my_role === "owner";
    body.innerHTML = `<div class="insp-section">
      <div class="insp-label">基本信息与组织归属</div>
      <div class="form-field"><label>名称</label><input class="form-input" id="inspTitle" value="${esc(c.title || "")}" /></div>
      <div class="form-field"><label>简介</label><textarea class="form-textarea" id="inspDesc" style="min-height:48px">${esc(c.description || "")}</textarea></div>
      <div class="form-field"><label>公告</label><textarea class="form-textarea" id="inspAnn" style="min-height:54px">${esc(c.announcement || "")}</textarea></div>
      <div class="form-field"><label>所属组织（多组织免切换分组）</label><select class="form-select" id="inspOrg">
        <option value="">未归属 / 通用</option>
        ${orgs.map((o) => `<option value="${esc(o.id)}"${c.organization_id === o.id ? " selected" : ""}>${esc(o.name)}</option>`).join("")}
      </select></div>
      ${c.kind === "group" ? `<div class="form-field"><label>慢速模式</label><select class="form-select" id="inspSlow">
        <option value="0"${!c.slow_mode_seconds ? " selected" : ""}>关闭</option>
        <option value="5"${c.slow_mode_seconds === 5 ? " selected" : ""}>5 秒 / 条</option>
        <option value="10"${c.slow_mode_seconds === 10 ? " selected" : ""}>10 秒 / 条</option>
        <option value="30"${c.slow_mode_seconds === 30 ? " selected" : ""}>30 秒 / 条</option>
        <option value="60"${c.slow_mode_seconds === 60 ? " selected" : ""}>60 秒 / 条</option>
      </select></div>` : ""}
      <div style="display:flex;justify-content:flex-end;margin-top:6px"><button class="btn-xs primary" id="btnSaveConvMeta">保存设置</button></div>
    </div>
    <div class="insp-section">
      <div class="insp-label">治理开关</div>
      <div class="insp-row"><span style="flex:1">自动沉淀至知识文库</span><button class="xy-switch${c.auto_digest ? " on" : ""}" id="swAutoDigest" aria-label="自动沉淀"></button></div>
      ${c.kind === "group" ? `<div class="insp-row"><span style="flex:1">全员禁言</span><button class="xy-switch${c.muted_all ? " on" : ""}" id="swMuteAll" aria-label="全员禁言"></button></div>
      <div class="insp-row"><span style="flex:1">归档（只读）</span><button class="xy-switch${c.archived ? " on" : ""}" id="swArchived" aria-label="归档"></button></div>` : ""}
      <button class="btn-xs" id="btnDigestNow" style="width:100%;margin-top:6px">立即沉淀当前会话至知识文库</button>
    </div>
    ${c.kind === "group" ? `<div class="insp-section">
      <div class="insp-label">邀请链接与二维码</div>
      <div class="insp-row" style="gap:6px;flex-wrap:wrap">
        <label style="display:flex;align-items:center;gap:4px;font-size:0.75rem"><input type="checkbox" id="invReqApproval" /> 需审批</label>
        <input class="form-input" type="number" min="0" id="invMaxUses" placeholder="次数上限(0不限)" style="width:128px;height:26px;font-size:0.75rem" />
        <button class="btn-xs" id="btnCreateInvite">+ 新建</button>
      </div>
      ${state.invites.map((inv) => {
        const shareUrl = `https://zhangwansen.click/studio?invite=${inv.token}`;
        return `<div class="insp-row" style="flex-direction:column;align-items:center;gap:8px">
          ${renderQrSvg(shareUrl, 132)}
          <div style="width:100%;display:flex;align-items:center;gap:6px"><code class="inline-code trunc" style="flex:1">${esc(inv.token)}</code><button class="btn-xs" data-copy-inv="${esc(inv.token)}">复制</button><button class="icon-btn sm" data-del-inv="${esc(inv.id)}">${I.trash}</button></div>
          <div class="muted-note">已使用 ${inv.used_count || 0}/${inv.max_uses || "∞"}${inv.requires_approval ? " · 需审批" : ""}</div>
        </div>`;
      }).join("") || `<div class="muted-note">暂无有效邀请链接</div>`}
    </div>` : ""}
    <div class="insp-section">
      <div class="insp-label">审计日志 (${state.events.length})</div>
      ${state.events.map((ev) => `<div class="muted-note" style="padding:3px 0">${esc(fmtTimeShort(ev.created_at))} · ${esc(ev.actor_id)} · ${esc(auditActionLabel(ev.action))}</div>`).join("") || `<div class="muted-note">暂无记录</div>`}
      ${state.eventsHasMore ? `<button class="btn-xs" id="btnMoreAudit" style="margin-top:4px">加载更多日志</button>` : ""}
    </div>
    ${c.kind === "group" ? `<div class="insp-section">
      <div class="insp-label">危险操作</div>
      ${isOwner && humans.length ? `<div style="display:flex;gap:6px;align-items:center"><select class="form-select" id="selTransferOwner" style="flex:1;height:28px;font-size:0.75rem">${humans.map((m) => `<option value="${esc(m.member_id)}">${esc(m.display_name || m.member_id)}</option>`).join("")}</select><button class="btn-xs" id="btnTransferOwner">转让负责人</button></div>` : ""}
      <div style="display:flex;gap:6px;margin-top:6px">
        ${!isOwner ? `<button class="btn-xs danger" id="btnLeaveGroup">退出工作室</button>` : `<button class="btn-xs danger" id="btnDissolveGroup">解散工作室</button>`}
      </div>
    </div>` : ""}`;

    document.getElementById("btnSaveConvMeta").onclick = async () => {
      try {
        const patch = {
          title: document.getElementById("inspTitle").value.trim(),
          description: document.getElementById("inspDesc").value.trim(),
          announcement: document.getElementById("inspAnn").value.trim(),
          organization_id: document.getElementById("inspOrg").value,
        };
        const slowEl = document.getElementById("inspSlow");
        if (slowEl) patch.slow_mode_seconds = Number(slowEl.value) || 0;
        await Bridge.api("PATCH", `/conversations/${encodeURIComponent(c.id)}`, patch);
        Object.assign(c, patch);
        renderChatHeader();
        renderConvList();
        S().toast("已保存会话设置");
      } catch (err) { S().toast(err.message); }
    };
    const bindSw = (id, key) => {
      const el = document.getElementById(id);
      if (!el) return;
      el.onclick = async () => {
        const next = !c[key];
        try {
          await Bridge.api("PATCH", `/conversations/${encodeURIComponent(c.id)}`, { [key]: next });
          c[key] = next;
          el.classList.toggle("on", next);
          renderChatHeader();
          renderConvList();
        } catch (err) { S().toast(err.message); }
      };
    };
    bindSw("swAutoDigest", "auto_digest");
    bindSw("swMuteAll", "muted_all");
    bindSw("swArchived", "archived");
    document.getElementById("btnDigestNow").onclick = async () => {
      try {
        const res = await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/digest`, {});
        const strip = document.getElementById("digestStrip");
        if (strip) {
          strip.hidden = false;
          strip.innerHTML = `<span>已沉淀《${esc(res.title || c.title || "会话摘要")}》：${res.message_count || 0} 条消息 / ${res.highlights || 0} 条决策${res.redaction_findings ? ` · 已脱敏 ${res.redaction_findings} 处` : ""}</span><button type="button" id="btnJumpDigestDoc">打开知识文库 →</button>`;
          const jb = document.getElementById("btnJumpDigestDoc");
          if (jb) jb.onclick = () => { S().switchView("knowledge"); if (res.document_id && root.XYDir) root.XYDir.openDoc(res.document_id); };
        }
        S().toast("已沉淀至知识文库");
      } catch (err) { S().toast(err.message); }
    };
    const invBtn = document.getElementById("btnCreateInvite");
    if (invBtn) invBtn.onclick = async () => {
      try {
        const reqApp = Boolean(document.getElementById("invReqApproval")?.checked);
        const maxU = Number(document.getElementById("invMaxUses")?.value) || 0;
        await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/invites`, { label: "桌面端邀请链接", max_uses: maxU, requires_approval: reqApp });
        loadInspectorData();
        S().toast("已创建邀请二维码");
      } catch (err) { S().toast(err.message); }
    };
    const moreAud = document.getElementById("btnMoreAudit");
    if (moreAud) moreAud.onclick = async () => {
      const last = state.events[state.events.length - 1];
      const before = last ? last.created_at : "";
      const evRes = await Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}/events?limit=20&before=${encodeURIComponent(before)}`).catch(() => ({ data: [] }));
      state.events = state.events.concat(evRes.data || []);
      state.eventsHasMore = Boolean(evRes.has_more);
      renderInspectorSettings(c);
    };
    const trBtn = document.getElementById("btnTransferOwner");
    if (trBtn) trBtn.onclick = async () => {
      const tid = document.getElementById("selTransferOwner")?.value;
      if (!tid || !window.confirm("确认转让负责人？转让后你将成为管理员。")) return;
      try { await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/transfer-owner`, { new_owner_id: tid }); S().toast("已转让负责人"); loadInspectorData(); } catch (err) { S().toast(err.message); }
    };
    const lvBtn = document.getElementById("btnLeaveGroup");
    if (lvBtn) lvBtn.onclick = async () => {
      if (!window.confirm(`确认退出工作室「${c.title}」？`)) return;
      try { await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/leave`, {}); S().conversations = S().conversations.filter((x) => x.id !== c.id); renderConvList(); S().toast("已退出工作室"); } catch (err) { S().toast(err.message); }
    };
    const dsBtn = document.getElementById("btnDissolveGroup");
    if (dsBtn) dsBtn.onclick = async () => {
      if (!window.confirm(`确认解散工作室「${c.title}」？该操作不可恢复。`)) return;
      try { await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/dissolve`, {}); S().conversations = S().conversations.filter((x) => x.id !== c.id); renderConvList(); S().toast("已解散工作室"); } catch (err) { S().toast(err.message); }
    };
    body.querySelectorAll("[data-copy-inv]").forEach((b) => {
      b.onclick = async () => { await navigator.clipboard.writeText(b.dataset.copyInv); S().toast("已复制邀请码"); };
    });
    body.querySelectorAll("[data-del-inv]").forEach((b) => {
      b.onclick = async () => {
        await Bridge.api("DELETE", `/conversations/${encodeURIComponent(c.id)}/invites/${encodeURIComponent(b.dataset.delInv)}`);
        loadInspectorData();
      };
    });
  }

  function openJoinByInviteModal() {
    const app = S();
    app.openSheet({
      title: "通过邀请码加入工作室",
      body: `<div class="form-field"><label>邀请码或邀请链接</label><input class="form-input mono" id="joinInvIn" placeholder="例如 xy_inv_xxx 或完整链接" /></div>
      <div id="joinInvPreview" class="muted-note"></div>`,
      foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs" id="btnPreviewInv">预览</button><button class="btn-xs primary" id="btnJoinInv" disabled>加入</button>`,
      onMount: () => {
        let token = "";
        const parseTok = (raw) => {
          const s = String(raw || "").trim();
          const m = s.match(/[?&]invite=([^&#]+)/);
          return m ? decodeURIComponent(m[1]) : s;
        };
        document.getElementById("btnPreviewInv").onclick = async () => {
          token = parseTok(document.getElementById("joinInvIn").value);
          if (!token) return;
          try {
            const p = await Bridge.api("GET", `/invites/${encodeURIComponent(token)}`);
            document.getElementById("joinInvPreview").innerHTML = `工作室：<strong>${esc(p.title || p.conversation_id)}</strong> · ${p.member_count || 0} 位成员${p.requires_approval ? "（加入需审批）" : "（可直接加入）"}`;
            document.getElementById("btnJoinInv").disabled = false;
          } catch (err) {
            document.getElementById("joinInvPreview").textContent = "校验失败：" + err.message;
            document.getElementById("btnJoinInv").disabled = true;
          }
        };
        document.getElementById("btnJoinInv").onclick = async () => {
          if (!token) return;
          try {
            const res = await Bridge.api("POST", `/invites/${encodeURIComponent(token)}/join`, {});
            app.closeSheet();
            await app.refreshConversations();
            if (!res.pending && res.conversation_id) selectConversation(res.conversation_id);
            app.toast(res.pending ? "已提交加入申请，等待负责人审批" : "已加入工作室");
          } catch (err) { app.toast(err.message); }
        };
      },
    });
  }

  /* -----------------------------------------------------------------------
     Modals: New Chat / Add Member / Direct DM helpers
  ----------------------------------------------------------------------- */
  async function startDirectHuman(principalId) {
    try {
      const h = findHumanByIdOrHandle(principalId);
      const res = await Bridge.api("POST", "/conversations", {
        kind: "dm",
        title: (h && (h.alias || h.display_name)) || "私聊",
        members: [{ type: "human", id: principalId }],
      });
      await S().refreshConversations();
      selectConversation(res.id);
    } catch (err) { S().toast(err.message); }
  }

  async function startDirectAgent(handle) {
    try {
      const a = findAgentByHandle(handle);
      const res = await Bridge.api("POST", "/conversations", {
        kind: "dm",
        title: (a && a.display_name) || handle,
        members: [{ type: "agent", id: handle }],
      });
      await S().refreshConversations();
      selectConversation(res.id);
    } catch (err) { S().toast(err.message); }
  }

  function openNewChatModal() {
    const app = S();
    const orgs = (app.dir && app.dir.organizations) || [];
    const humans = ((app.dir && app.dir.humans) || []).filter((h) => !h.is_me);
    const agents = (app.dir && app.dir.agents) || [];
    app.openSheet({
      title: "新建工作室或群聊",
      body: `<div class="form-field"><label>会话名称</label><input class="form-input" id="ncTitle" placeholder="例如：桌面端 1.0 体验验收" /></div>
      <div class="form-field"><label>所属组织</label><select class="form-select" id="ncOrg">
        <option value="">通用协作</option>
        ${orgs.map((o) => `<option value="${esc(o.id)}">${esc(o.name)}</option>`).join("")}
      </select></div>
      <div class="form-field"><label>邀请好友 / 成员</label><div class="picker-list">
        ${humans.map((h) => `<label class="picker-row" style="cursor:pointer"><span>${esc(h.alias || h.display_name)} <span class="muted-note">${h.is_friend ? "好友" : esc(h.email)}</span></span><input type="checkbox" class="nc-h" value="${esc(h.id)}" /></label>`).join("") || `<div class="empty-block">暂无其他成员</div>`}
      </div></div>
      <div class="form-field"><label>挂载智能体</label><div class="picker-list">
        ${agents.map((a) => `<label class="picker-row" style="cursor:pointer"><span style="display:flex;align-items:center;gap:6px">${bSvg(a.handle, 14)}${esc(a.display_name)} <span class="muted-note">${esc(a.owner_name || "")}</span></span><input type="checkbox" class="nc-a" value="${esc(a.handle)}" /></label>`).join("")}
      </div></div>`,
      foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnNcCreate">创建并进入</button>`,
      onMount: () => {
        document.getElementById("btnNcCreate").onclick = async () => {
          const title = document.getElementById("ncTitle").value.trim() || "新建协作群";
          const orgId = document.getElementById("ncOrg").value;
          const members = [];
          document.querySelectorAll(".nc-h:checked").forEach((el) => members.push({ type: "human", id: el.value }));
          document.querySelectorAll(".nc-a:checked").forEach((el) => members.push({ type: "agent", id: el.value }));
          try {
            const res = await Bridge.api("POST", "/conversations", { kind: "group", title, organization_id: orgId, members });
            await app.refreshConversations();
            app.closeSheet();
            selectConversation(res.id);
            app.toast("已创建协作群聊");
          } catch (err) { app.toast(err.message); }
        };
      },
    });
  }

  function openAddMemberModal(c) {
    const app = S();
    const existing = new Set((c.members || []).map((m) => `${m.member_type}:${String(m.member_id).toLowerCase()}`));
    const humans = ((app.dir && app.dir.humans) || []).filter((h) => !existing.has(`human:${String(h.id).toLowerCase()}`));
    const agents = ((app.dir && app.dir.agents) || []).filter((a) => !existing.has(`agent:${String(a.handle).toLowerCase()}`));
    app.openSheet({
      title: `向「${c.title}」添加成员`,
      body: `<div class="form-field"><label>好友与组织成员</label><div class="picker-list">
        ${humans.map((h) => `<button class="picker-row" data-am-type="human" data-am-id="${esc(h.id)}"><span>${esc(h.alias || h.display_name)} <span class="muted-note">${h.is_friend ? "好友" : esc(h.email)}</span></span><span class="btn-xs">添加</span></button>`).join("") || `<div class="empty-block">已全部在群内</div>`}
      </div></div>
      <div class="form-field"><label>可用智能体</label><div class="picker-list">
        ${agents.map((a) => `<button class="picker-row" data-am-type="agent" data-am-id="${esc(a.handle)}"><span style="display:flex;align-items:center;gap:6px">${bSvg(a.handle, 14)}${esc(a.display_name)}</span><span class="btn-xs">添加</span></button>`).join("") || `<div class="empty-block">无更多智能体</div>`}
      </div></div>`,
      foot: `<button class="btn-xs" data-sheet-close>完成</button>`,
      onMount: (rootEl) => {
        rootEl.querySelectorAll("[data-am-id]").forEach((btn) => {
          btn.onclick = async () => {
            try {
              await Bridge.api("POST", `/conversations/${encodeURIComponent(c.id)}/members`, { member_type: btn.dataset.amType, member_id: btn.dataset.amId });
              const ref = await Bridge.api("GET", `/conversations/${encodeURIComponent(c.id)}`);
              if (ref.data) Object.assign(c, ref.data);
              btn.remove();
              renderChatHeader();
              if (state.inspectorOpen) loadInspectorData();
              app.toast("已加入会话");
            } catch (err) { app.toast(err.message); }
          };
        });
      },
    });
  }

  function bindEvents() {
    document.querySelectorAll("[data-cfilter]").forEach((btn) => {
      btn.onclick = () => {
        state.filter = btn.dataset.cfilter;
        document.querySelectorAll("[data-cfilter]").forEach((b) => b.classList.toggle("active", b === btn));
        renderConvList();
      };
    });
    document.getElementById("btnNewChat").onclick = () => { closePopovers(); openNewChatModal(); };
    document.getElementById("btnChatHead").onclick = () => { closePopovers(); state.collabSub = null; state.inspectorTab = "settings"; toggleInspector(true); };
    const findBtn = document.getElementById("btnFindPeople");
    if (findBtn) findBtn.onclick = () => { closePopovers(); state.collabSub = null; state.inspectorTab = "find"; toggleInspector(true); };
    document.getElementById("btnFilterMention").onclick = () => { state.mentionOnly = !state.mentionOnly; selectConversation(S().activeConvId); };
    const sideSrch = document.getElementById("sideConvSearch");
    if (sideSrch) {
      sideSrch.addEventListener("input", () => {
        state.convSearchQuery = sideSrch.value;
        renderConvList();
      });
    }
    const joinInvBtn = document.getElementById("btnJoinByInvite");
    if (joinInvBtn) joinInvBtn.onclick = () => { closePopovers(); openJoinByInviteModal(); };
    const attachCliBtn = document.getElementById("btnAttachCliSession");
    if (attachCliBtn) attachCliBtn.onclick = () => {
      closePopovers();
      state.collabSub = null;
      state.inspectorTab = "sessions";
      toggleInspector(true);
    };
    document.getElementById("btnToggleChatSearch").onclick = () => {
      if (state.searchOpen) closeChatSearch();
      else openChatSearch(false);
    };
    document.getElementById("btnCloseChatSearch").onclick = closeChatSearch;
    const scopeBtn = document.getElementById("btnChatSearchScope");
    if (scopeBtn) {
      scopeBtn.onclick = () => {
        state.searchGlobal = !state.searchGlobal;
        scopeBtn.textContent = state.searchGlobal ? "全局" : "本会话";
        const inp = document.getElementById("chatSearchInput");
        if (inp) inp.placeholder = state.searchGlobal ? "搜索全部会话与工作室消息内容…" : "搜索本会话消息内容（实时高亮，Enter 立即检索）…";
        if (state.searchQuery.trim()) runChatSearch(state.searchQuery);
      };
    }
    const srchInp = document.getElementById("chatSearchInput");
    if (srchInp) {
      srchInp.addEventListener("input", () => {
        clearTimeout(state.searchTimer);
        state.searchTimer = setTimeout(() => runChatSearch(srchInp.value), 220);
      });
      srchInp.addEventListener("keydown", (e) => {
        if (e.key === "Enter") { clearTimeout(state.searchTimer); runChatSearch(srchInp.value); }
        else if (e.key === "Escape") closeChatSearch();
      });
    }
    document.addEventListener("keydown", (e) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "f" && document.getElementById("view-chat") && !document.getElementById("view-chat").hidden) {
        e.preventDefault();
        openChatSearch(false);
      }
    });
    document.getElementById("btnOpenDiff").onclick = () => { closePopovers(); root.XYPrefs.openDiffSheet("auto"); };
    document.getElementById("btnToggleInspector").onclick = () => { closePopovers(); toggleInspector(); };
    document.getElementById("btnCloseInspector").onclick = () => toggleInspector(false);
    document.addEventListener("click", (e) => {
      if (!state.mpOpen && !state.slashOpen && !state.modelPopOpen) return;
      if (e.target.closest("#mentionPopover, #slashPopover, #modelPopover, #btnOpenAt, #btnOpenSlash, #btnSessionModel")) return;
      closePopovers();
    });
    document.querySelectorAll("[data-itab]").forEach((btn) => {
      btn.onclick = () => { state.collabSub = null; state.inspectorTab = btn.dataset.itab; loadInspectorData(); };
    });
    document.getElementById("btnExitStress").onclick = () => {
      state.stressCount = 0;
      document.getElementById("stressBanner").hidden = true;
      renderMessages(true);
    };
    document.getElementById("btnOpenAt").onclick = openMentionCascade;
    document.getElementById("btnOpenSlash").onclick = openSlashPicker;
    document.getElementById("btnSessionModel").onclick = openSessionModelModal;
    document.getElementById("btnSend").onclick = sendMessage;

    const comp = document.getElementById("composerInput");
    comp.addEventListener("input", () => {
      comp.style.height = "auto";
      comp.style.height = Math.min(180, comp.scrollHeight) + "px";
      if (comp.value.endsWith("@") && !state.mpOpen) openMentionCascade();
      if (comp.value === "/" && !state.slashOpen) openSlashPicker();
    });
    comp.addEventListener("keydown", (e) => {
      if (handleCascadeKey(e)) return;
      if (state.slashOpen) {
        if (e.key === "Escape") { e.preventDefault(); closePopovers(); return; }
        if (e.key === "ArrowDown") { e.preventDefault(); state.slashIdx = (state.slashIdx + 1) % Math.max(1, state.slashDocs.length); renderSlashList(); return; }
        if (e.key === "ArrowUp") { e.preventDefault(); state.slashIdx = (state.slashIdx - 1 + state.slashDocs.length) % Math.max(1, state.slashDocs.length); renderSlashList(); return; }
        if (e.key === "Enter") { e.preventDefault(); pickSlashDoc(state.slashIdx); return; }
      }
      if (e.key === "Escape" && state.modelPopOpen) { closePopovers(); return; }
      if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendMessage(); }
    });
    const mpSearch = document.getElementById("mpSearch");
    mpSearch.addEventListener("input", () => { state.mpQuery = mpSearch.value; state.mpPeopleIdx = 0; renderMentionCascade(); });
    mpSearch.addEventListener("keydown", handleCascadeKey);
    const slashSearch = document.getElementById("slashSearch");
    if (slashSearch) {
      slashSearch.addEventListener("input", () => filterSlashDocs(slashSearch.value));
      slashSearch.addEventListener("keydown", (e) => {
        if (e.key === "Escape") { e.preventDefault(); closePopovers(); comp.focus(); }
        else if (e.key === "ArrowDown") { e.preventDefault(); state.slashIdx = (state.slashIdx + 1) % Math.max(1, state.slashDocs.length); renderSlashList(); }
        else if (e.key === "ArrowUp") { e.preventDefault(); state.slashIdx = (state.slashIdx - 1 + state.slashDocs.length) % Math.max(1, state.slashDocs.length); renderSlashList(); }
        else if (e.key === "Enter") { e.preventDefault(); pickSlashDoc(state.slashIdx); }
      });
    }

    const msgBox = document.getElementById("chatMessages");
    msgBox.addEventListener("scroll", () => {
      const gap = msgBox.scrollHeight - msgBox.scrollTop - msgBox.clientHeight;
      document.getElementById("btnJumpLatest").hidden = gap < 260;
    });
    document.getElementById("btnJumpLatest").onclick = () => { msgBox.scrollTop = msgBox.scrollHeight; };
  }

  root.XYChat = {
    state,
    bindEvents,
    renderConvList,
    renderChatHeader,
    renderMessages,
    selectConversation,
    toggleInspector,
    startDirectHuman,
    startDirectAgent,
    openNewChatModal,
    openMentionCascade,
    closePopovers,
    openCollaborator,
    attachCliSession,
    jumpToMessage,
    openChatSearch,
    enterStressTest,
    attachRef: (doc) => {
      if (!state.attachedRefs.some((r) => r.id === doc.id)) {
        state.attachedRefs.push({ id: doc.id, title: doc.title });
        renderComposerChips();
      }
    },
    getExtractedDiffs: () => state.extractedDiffs,
    handleSSE: (payload) => {
      if (!payload) return;
      const ev = String(payload.event || (payload.data && payload.data.type) || "");
      const data = payload.data || {};
      if (ev === "contact.updated") { S().refreshDirectory(); return; }
      if (ev === "room.message" || ev === "conversation.updated") {
        S().refreshConversations();
        if (data.conversation_id && data.conversation_id === S().activeConvId) {
          selectConversation(S().activeConvId);
        }
      }
    },
  };
})(window);
