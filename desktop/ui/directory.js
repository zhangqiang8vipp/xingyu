/* =========================================================================
   星屿 XINGYU — Unified Directory (Friends / Multi-Org Tree / Agents / LAN),
   Local Projects & CLI Sessions, and 3-Pane Knowledge Library.
========================================================================= */
(function (root) {
  "use strict";

  const { I, bSvg, esc, orgColor, renderHumanAvatar, renderCompositeAvatar, fmtTimeShort, fmtDateTime } = root.XYIcons;
  const Bridge = root.XYBridge;
  const S = () => root.XYApp;

  const state = {
    dirTab: "friends",
    dirSearch: "",
    dirLimit: 80,
    projQuery: "",
    activeRoomPath: "",
    activeRoomName: "",
    sessions: [],
    sessionAgents: [],
    sessionQuery: "",
    sessionAgent: "",
    sessionGroupMode: "agent",
    sessionPage: 1,
    sessionTotal: 0,
    sessionPages: 1,
    sessionHasMore: false,
    sessionHasPrev: false,
    sessionModeLabel: "",
    activeSession: null,
    activeSessionDetail: null,
    activeSessionMessages: [],
    activeSessionFirstSeq: 1,
    activeSessionHasOlder: false,
    activeSpaceId: "",
    activeDocId: "",
    activeDoc: null,
    docs: [],
    docEditing: false,
    docVersions: [],
    kbSearchHits: null,
  };

  function highlightBracketSnippet(text) {
    return esc(String(text || "")).replace(/⟦([\s\S]*?)⟧/g, "<mark>$1</mark>");
  }

  /* -----------------------------------------------------------------------
     VIEW 2: Unified Directory & Multi-Org Architecture
  ----------------------------------------------------------------------- */
  async function renderDirectory() {
    const app = S();
    document.querySelectorAll("[data-dtab]").forEach((b) => b.classList.toggle("active", b.dataset.dtab === state.dirTab));
    const actions = document.getElementById("dirToolbarActions");
    const body = document.getElementById("directoryBody");
    if (!body) return;

    const incomingCnt = ((app.contacts && app.contacts.counts && app.contacts.counts.incoming) || 0);
    const dirBadge = document.getElementById("navDirBadge");
    if (dirBadge) {
      dirBadge.textContent = String(incomingCnt);
      dirBadge.hidden = incomingCnt === 0;
    }

    if (state.dirTab === "friends") {
      if (actions) actions.innerHTML = `<div class="mini-search dir-toolbar-search">${I.search}<input id="dirFriendSearch" value="${esc(state.dirSearch)}" placeholder="搜姓名/备注/邮箱/标签…"/></div><button class="btn-xs primary" id="btnAddFriend">+ 添加联系人</button>`;
      const fs = document.getElementById("dirFriendSearch");
      if (fs) fs.oninput = (e) => { state.dirSearch = e.target.value; state.dirLimit = 60; renderFriendsTab(body); const n = document.getElementById("dirFriendSearch"); if (n) { n.focus(); n.setSelectionRange(n.value.length, n.value.length); } };
      const btn = document.getElementById("btnAddFriend");
      if (btn) btn.onclick = openAddFriendModal;
      renderFriendsTab(body);
    } else if (state.dirTab === "orgs") {
      if (actions) actions.innerHTML = `<button class="btn-xs primary" id="btnNewOrg">+ 新建组织</button>`;
      const btn = document.getElementById("btnNewOrg");
      if (btn) btn.onclick = openNewOrgModal;
      renderOrgsTab(body);
    } else if (state.dirTab === "agents") {
      if (actions) actions.innerHTML = `<div class="mini-search dir-toolbar-search">${I.search}<input id="dirAgentSearch" value="${esc(state.dirSearch)}" placeholder="搜智能体、归属或模型…"/></div><button class="btn-xs primary" id="btnNewAgent">+ 注册智能体</button>`;
      const as = document.getElementById("dirAgentSearch");
      if (as) as.oninput = (e) => { state.dirSearch = e.target.value; renderAgentsTab(body); const n = document.getElementById("dirAgentSearch"); if (n) { n.focus(); n.setSelectionRange(n.value.length, n.value.length); } };
      const btn = document.getElementById("btnNewAgent");
      if (btn) btn.onclick = () => openAgentModal(null);
      renderAgentsTab(body);
    } else if (state.dirTab === "lan") {
      if (actions) actions.innerHTML = `<button class="btn-xs" id="btnRefreshLan">${I.refresh} 扫描刷新</button>`;
      const btn = document.getElementById("btnRefreshLan");
      if (btn) btn.onclick = () => renderLanTab(body, true);
      renderLanTab(body, false);
    } else {
      if (actions) actions.innerHTML = `<div class="mini-search" style="width:200px">${I.search}<input id="dirTblSearch" value="${esc(state.dirSearch)}" placeholder="筛选姓名/部门/邮箱…"/></div>`;
      const srch = document.getElementById("dirTblSearch");
      if (srch) srch.oninput = (e) => { state.dirSearch = e.target.value; state.dirLimit = 80; renderDirectoryTable(body); };
      renderDirectoryTable(body);
    }
  }

  function renderFriendsTab(body) {
    const app = S();
    const ct = app.contacts || { friends: [], incoming_requests: [], outgoing_requests: [], devices: [] };
    const fq = String(state.dirSearch || "").toLowerCase().trim();
    const matchF = (f) => !fq || `${f.alias || ""} ${f.display_name || ""} ${f.email || ""} ${f.handle || ""} ${f.note || ""} ${(f.tags || []).join(" ")}`.toLowerCase().includes(fq);
    const filteredFriends = (ct.friends || []).filter(matchF);
    const limit = state.dirLimit || 60;
    const shownFriends = filteredFriends.slice(0, limit);
    const starred = shownFriends.filter((f) => f.starred);
    const regular = shownFriends.filter((f) => !f.starred);

    let html = "";
    if ((ct.incoming_requests || []).length) {
      html += `<div class="req-banner">
        <div class="dir-section-title">待处理的协作申请 (${ct.incoming_requests.length})</div>
        ${ct.incoming_requests.map((r) => `<div class="req-row">
          <div style="display:flex;align-items:center;gap:10px;min-width:0;flex:1">
            ${renderHumanAvatar(r.display_name, r.contact_principal_id, 32, r.online)}
            <div style="min-width:0"><div style="font-weight:600;font-size:0.84375rem">${esc(r.display_name)} <span class="muted-note">@${esc(r.handle || "")}</span></div><div class="muted-note clamp-2">${esc(r.note || "请求建立协作联系")}</div></div>
          </div>
          <div style="display:flex;gap:6px;flex:none">
            <button class="btn-xs" data-ct-act="reject" data-ct-id="${esc(r.id)}">忽略</button>
            <button class="btn-xs primary" data-ct-act="accept" data-ct-id="${esc(r.id)}">同意添加</button>
          </div>
        </div>`).join("")}
      </div>`;
    }

    const renderCard = (f) => `<div class="contact-card">
      <div class="contact-card-top">
        ${renderHumanAvatar(f.alias || f.display_name, f.contact_principal_id, 38, f.online)}
        <div class="contact-card-info">
          <div class="contact-card-name trunc">${esc(f.alias || f.display_name)}${f.alias ? ` <span class="muted-note" style="font-weight:400">(${esc(f.display_name)})</span>` : ""}</div>
          <div class="contact-card-sub trunc">${esc(f.email || f.handle || "")}${f.online ? " · 在线" : " · 离线"}</div>
        </div>
        <button class="icon-btn sm" data-ct-star="${esc(f.id)}" data-cur="${f.starred ? "1" : "0"}" title="${f.starred ? "取消星标" : "设为星标"}" style="${f.starred ? "color:var(--warn-text)" : ""}">${f.starred ? I.starFill : I.star}</button>
      </div>
      ${(f.agents || []).length ? `<div class="contact-card-agents">${f.agents.map((a) => {
        const mCnt = root.XYIcons.getModelsForBrand(a.handle, a.models).length;
        return `<span class="meta-chip" style="display:inline-flex;align-items:center;gap:4px" title="${esc(a.display_name)} · 可用 ${mCnt} 个模型">${bSvg(a.handle, 11)}${esc(a.display_name)}<span style="opacity:.7">(${mCnt})</span></span>`;
      }).join("")}</div>` : `<div class="muted-note">${esc(f.note || "未挂载智能体 · 可直接发起对话")}</div>`}
      <div class="contact-card-foot">
        <span class="muted-note trunc">${esc(f.last_room ? "工作室 #" + f.last_room : (f.tags || []).join(" · "))}</span>
        <div class="contact-card-btns">
          <button class="btn-xs" data-ct-edit="${esc(f.id)}">备注</button>
          <button class="btn-xs danger" data-ct-del="${esc(f.id)}">移除</button>
          <button class="btn-xs primary" data-ct-dm="${esc(f.contact_principal_id)}">直连对话</button>
        </div>
      </div>
    </div>`;

    if (starred.length) {
      html += `<div class="dir-section-head"><div class="dir-section-title">星标联系人 (${starred.length})</div></div><div class="dir-grid">${starred.map(renderCard).join("")}</div>`;
    }
    html += `<div class="dir-section-head"><div class="dir-section-title">全部联系人 (${filteredFriends.length}${fq ? ` / 共 ${(ct.friends || []).length}` : ""})</div></div>`;
    html += (regular.length || starred.length)
      ? `<div class="dir-grid">${(starred.length ? regular : shownFriends).map(renderCard).join("") || `<div class="muted-note">其余联系人均已星标</div>`}</div>`
      : `<div class="empty-block">${fq ? "未找到匹配的联系人" : "还没有添加联系人，点击右上角「+ 添加联系人」搜索组织成员。"}</div>`;
    if (filteredFriends.length > shownFriends.length) {
      html += `<button class="conv-load-more" id="btnDirFriendsMore">加载更多联系人 (剩余 ${filteredFriends.length - shownFriends.length} 人)</button>`;
    }

    if (!fq && !(ct.friends || []).length) {
      const relays = (app.dir && Array.isArray(app.dir.relays)) ? app.dir.relays : [];
      if (relays.length) {
        html += `<div class="dir-section-head" style="margin-top:16px"><div class="dir-section-title">已接入在线协作节点 (${relays.length})</div></div><div class="dir-grid">
          ${relays.map((rl) => `<div class="contact-card">
            <div class="contact-card-top">
              ${renderHumanAvatar(rl.node_id || "节点", rl.node_id || "node", 36, Boolean(rl.online !== false))}
              <div class="contact-card-info">
                <div class="contact-card-name trunc">${esc(rl.node_id || "未知节点")}</div>
                <div class="contact-card-sub trunc">${rl.online !== false ? "在线" : "离线"}${(rl.rooms || []).length ? ` · 工作室 ${(rl.rooms || []).join(", ")}` : ""}</div>
              </div>
            </div>
            ${(rl.agents || []).length ? `<div class="contact-card-agents">${(rl.agents || []).map((ag) => `<span class="meta-chip" style="display:inline-flex;align-items:center;gap:4px">${bSvg(ag, 11)}${esc(ag)}</span>`).join("")}</div>` : `<div class="muted-note">暂未挂载智能体</div>`}
          </div>`).join("")}
        </div>`;
      }
    }

    if ((ct.outgoing_requests || []).length) {
      html += `<div class="dir-section-head"><div class="dir-section-title">已发出的申请 (${ct.outgoing_requests.length})</div></div><div class="dir-grid">
        ${ct.outgoing_requests.map((o) => `<div class="contact-card"><div class="contact-card-top">${renderHumanAvatar(o.display_name, o.contact_principal_id, 32, false)}<div class="contact-card-info"><div class="contact-card-name">${esc(o.display_name)}</div><div class="contact-card-sub">等待对方通过</div></div><button class="btn-xs" data-ct-del="${esc(o.id)}">撤回</button></div></div>`).join("")}
      </div>`;
    }

    body.innerHTML = html;
    const moreFriendsBtn = document.getElementById("btnDirFriendsMore");
    if (moreFriendsBtn) moreFriendsBtn.onclick = () => { state.dirLimit = (state.dirLimit || 60) + 60; renderFriendsTab(body); };
    body.querySelectorAll("[data-ct-act]").forEach((b) => {
      b.onclick = async () => {
        try {
          await Bridge.api("POST", `/contacts/${encodeURIComponent(b.dataset.ctId)}/${b.dataset.ctAct}`, {});
          await app.refreshDirectory();
          renderDirectory();
          app.toast(b.dataset.ctAct === "accept" ? "已添加为好友" : "已忽略申请");
        } catch (err) { app.toast(err.message); }
      };
    });
    body.querySelectorAll("[data-ct-star]").forEach((b) => {
      b.onclick = async () => {
        try {
          const next = b.dataset.cur !== "1";
          await Bridge.api("PATCH", `/contacts/${encodeURIComponent(b.dataset.ctStar)}`, { starred: next });
          await app.refreshDirectory();
          renderDirectory();
        } catch (err) { app.toast(err.message); }
      };
    });
    body.querySelectorAll("[data-ct-dm]").forEach((b) => { b.onclick = () => root.XYChat.startDirectHuman(b.dataset.ctDm); });
    body.querySelectorAll("[data-ct-del]").forEach((b) => {
      b.onclick = async () => {
        try {
          await Bridge.api("DELETE", `/contacts/${encodeURIComponent(b.dataset.ctDel)}`);
          await app.refreshDirectory();
          renderDirectory();
          app.toast("已移除联系人");
        } catch (err) { app.toast(err.message); }
      };
    });
    body.querySelectorAll("[data-ct-edit]").forEach((b) => {
      b.onclick = () => {
        const f = (ct.friends || []).find((x) => x.id === b.dataset.ctEdit);
        if (!f) return;
        app.openSheet({
          title: `编辑备注 · ${f.display_name}`,
          body: `<div class="form-field"><label>备注名</label><input class="form-input" id="ctAliasIn" value="${esc(f.alias || "")}" /></div>
          <div class="form-field"><label>备忘说明</label><textarea class="form-textarea" id="ctNoteIn">${esc(f.note || "")}</textarea></div>`,
          foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnSaveCt">保存</button>`,
          onMount: () => {
            document.getElementById("btnSaveCt").onclick = async () => {
              try {
                await Bridge.api("PATCH", `/contacts/${encodeURIComponent(f.id)}`, { alias: document.getElementById("ctAliasIn").value.trim(), note: document.getElementById("ctNoteIn").value.trim() });
                app.closeSheet();
                await app.refreshDirectory();
                renderDirectory();
                app.toast("已保存备注");
              } catch (err) { app.toast(err.message); }
            };
          },
        });
      };
    });
  }

  function renderOrgsTab(body) {
    const app = S();
    const orgs = (app.dir && app.dir.organizations) || [];
    if (!orgs.length) {
      body.innerHTML = `<div class="empty-block">暂无组织架构，点击右上角「+ 新建组织」开始构建。</div>`;
      return;
    }
    body.innerHTML = `<div class="org-tree-grid">${orgs.map((o, idx) => {
      const col = orgColor(o.id, idx);
      const units = o.units || [];
      const teams = o.teams || [];
      const members = o.members || [];
      const unitCards = units.map((u) => {
        const uTeams = teams.filter((t) => t.unit_id === u.id);
        const uMems = members.filter((m) => m.unit_id === u.id);
        return `<div class="org-unit-box">
          <div class="org-unit-head"><span class="trunc">${esc(u.name)}</span><span class="muted-note num">${uMems.length} 人</span></div>
          ${uTeams.length ? `<div style="display:flex;flex-wrap:wrap;gap:4px">${uTeams.map((t) => `<span class="meta-chip">${esc(t.name)}</span>`).join("")}</div>` : ""}
          ${uMems.map((m) => `<div class="org-member-row">
            ${renderHumanAvatar(m.display_name, m.principal_id || m.email, 22, m.online)}
            <div class="org-member-row-info">
              <div class="trunc" style="font-weight:500">${esc(m.display_name)} <span class="muted-note">${esc(m.role)}</span></div>
              ${(m.agents || []).length ? `<div style="display:flex;gap:3px;margin-top:2px">${m.agents.map((a) => bSvg(a.handle, 11)).join("")}</div>` : ""}
            </div>
            <div class="org-member-row-actions">
              ${m.principal_id ? `<button class="btn-xs" data-org-dm="${esc(m.principal_id)}">私聊</button>` : ""}
            </div>
          </div>`).join("") || `<div class="muted-note">暂无成员</div>`}
        </div>`;
      }).join("");

      const unassigned = members.filter((m) => !m.unit_id);
      return `<div class="org-tree-card">
        <div class="org-tree-card-head">
          <div style="display:flex;align-items:center;gap:10px;min-width:0">
            <span style="width:10px;height:10px;border-radius:50%;background:${col};flex:none"></span>
            <div style="min-width:0">
              <div style="font-weight:600;font-size:0.9375rem">${esc(o.name)}</div>
              <div class="muted-note trunc">${esc(o.description || o.slug)} · ${units.length} 部门 · ${members.length} 成员</div>
            </div>
          </div>
          <div style="display:flex;gap:6px;flex:none">
            <button class="btn-xs" data-org-add-unit="${esc(o.id)}">+ 部门</button>
            <button class="btn-xs" data-org-add-mem="${esc(o.id)}">+ 成员</button>
          </div>
        </div>
        <div class="org-branch-list">${unitCards}
          ${unassigned.length ? `<div class="org-unit-box"><div class="org-unit-head"><span>直属成员</span><span class="muted-note num">${unassigned.length} 人</span></div>${unassigned.map((m) => `<div class="org-member-row">${renderHumanAvatar(m.display_name, m.email, 22, m.online)}<div class="org-member-row-info trunc">${esc(m.display_name)}</div></div>`).join("")}</div>` : ""}
        </div>
      </div>`;
    }).join("")}</div>`;

    body.querySelectorAll("[data-org-dm]").forEach((b) => { b.onclick = () => root.XYChat.startDirectHuman(b.dataset.orgDm); });
    body.querySelectorAll("[data-org-add-unit]").forEach((b) => {
      b.onclick = () => {
        app.openSheet({
          title: "新建部门",
          body: `<div class="form-field"><label>部门名称</label><input class="form-input" id="uName" placeholder="例如：基础平台部" /></div>
          <div class="form-field"><label>职责说明</label><input class="form-input" id="uDesc" /></div>`,
          foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnSaveUnit">创建</button>`,
          onMount: () => {
            document.getElementById("btnSaveUnit").onclick = async () => {
              const name = document.getElementById("uName").value.trim();
              if (!name) return;
              await Bridge.api("POST", `/organizations/${encodeURIComponent(b.dataset.orgAddUnit)}/units`, { name, description: document.getElementById("uDesc").value.trim() });
              app.closeSheet();
              await app.refreshDirectory();
              renderDirectory();
              app.toast("已新建部门");
            };
          },
        });
      };
    });
    body.querySelectorAll("[data-org-add-mem]").forEach((b) => {
      b.onclick = () => {
        const o = orgs.find((x) => x.id === b.dataset.orgAddMem);
        app.openSheet({
          title: `添加成员 · ${o ? o.name : ""}`,
          body: `<div class="form-field"><label>邮箱</label><input class="form-input" id="omEmail" placeholder="name@company.com" /></div>
          <div class="form-field"><label>姓名</label><input class="form-input" id="omName" /></div>
          <div class="form-field"><label>所属部门</label><select class="form-select" id="omUnit"><option value="">直属</option>${((o && o.units) || []).map((u) => `<option value="${esc(u.id)}">${esc(u.name)}</option>`).join("")}</select></div>`,
          foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnSaveOm">添加</button>`,
          onMount: () => {
            document.getElementById("btnSaveOm").onclick = async () => {
              const email = document.getElementById("omEmail").value.trim();
              if (!email) return;
              await Bridge.api("POST", `/organizations/${encodeURIComponent(b.dataset.orgAddMem)}/members`, {
                email, display_name: document.getElementById("omName").value.trim() || email,
                unit_id: document.getElementById("omUnit").value || null, role: "member",
              });
              app.closeSheet();
              await app.refreshDirectory();
              renderDirectory();
              app.toast("已添加组织成员");
            };
          },
        });
      };
    });
  }

  function renderAgentsTab(body) {
    const app = S();
    const aq = String(state.dirSearch || "").toLowerCase().trim();
    const allAgents = (app.dir && app.dir.agents) || [];
    const agents = allAgents.filter((a) => {
      if (!aq) return true;
      const models = root.XYIcons.getModelsForBrand(a.handle, a.capabilities && a.capabilities.models);
      return `${a.handle} ${a.display_name} ${a.owner_name || ""} ${(a.rooms || []).join(" ")}`.toLowerCase().includes(aq) ||
        models.some((m) => m.id.toLowerCase().includes(aq));
    });
    const mine = agents.filter((a) => a.scope === "mine");
    const org = agents.filter((a) => a.scope !== "mine");
    const card = (a) => {
      const models = root.XYIcons.getModelsForBrand(a.handle, a.capabilities && a.capabilities.models);
      const previewModels = models.slice(0, 4);
      const extraCount = Math.max(0, models.length - previewModels.length);
      return `<div class="contact-card">
      <div class="contact-card-top">
        ${renderCompositeAvatar(a.owner_name || "共享", a.handle, 38)}
        <div class="contact-card-info">
          <div class="contact-card-name trunc">${esc(a.display_name)} <span class="muted-note mono">@${esc(a.handle)}</span></div>
          <div class="contact-card-sub">${esc(a.owner_name || "组织共享")} · ${esc(a.runtime_kind || "cli")}</div>
        </div>
        <span class="status-pill ${a.online ? "ok" : ""}">${a.online ? "在线" : "离线"}</span>
      </div>
      <div class="muted-note trunc">节点：${esc((a.nodes || []).join(", ") || "未绑定")} · 工作室：${esc((a.rooms || []).join(", ") || "无")}</div>
      <div class="mem-model-grid">
        ${previewModels.map((m) => `<button type="button" class="mem-model-chip" data-ag-dm="${esc(a.handle)}" data-ag-model="${esc(m.id)}" title="以模型 ${esc(m.id)} 发起对话">${esc(m.id)}</button>`).join("")}
        ${extraCount ? `<span class="meta-chip" title="${esc(models.map((m) => m.id).join("\n"))}">+${extraCount} 模型</span>` : ""}
      </div>
      <div class="contact-card-foot">
        <span class="muted-note">共 ${models.length} 个可用模型</span>
        <div class="contact-card-btns">
          ${a.scope === "mine" ? `<button class="btn-xs" data-ag-edit="${esc(a.handle)}">编辑</button>` : ""}
          <button class="btn-xs primary" data-ag-dm="${esc(a.handle)}">派单对话</button>
        </div>
      </div>
    </div>`;
    };
    body.innerHTML = `<div class="dir-section-head"><div class="dir-section-title">我的智能体 (${mine.length})</div></div><div class="dir-grid">${mine.map(card).join("") || `<div class="muted-note">${aq ? "无匹配结果" : "暂无"}</div>`}</div>
    <div class="dir-section-head"><div class="dir-section-title">组织共享智能体 (${org.length})</div></div><div class="dir-grid">${org.map(card).join("") || `<div class="muted-note">${aq ? "无匹配结果" : "暂无"}</div>`}</div>`;
    body.querySelectorAll("[data-ag-dm]").forEach((b) => { b.onclick = () => root.XYChat.startDirectAgent(b.dataset.agDm, b.dataset.agModel || ""); });
    body.querySelectorAll("[data-ag-edit]").forEach((b) => { b.onclick = () => openAgentModal(allAgents.find((x) => x.handle === b.dataset.agEdit)); });
  }

  async function renderLanTab(body, notify) {
    const app = S();
    const relays = (app.dir && app.dir.relays) || [];
    const saved = (app.contacts && app.contacts.devices) || [];
    let lanPeers = [];
    try { lanPeers = await Bridge.discoverLanPeers(); } catch {}
    if (notify) app.toast("已刷新内网与在线节点");

    body.innerHTML = `<div class="dir-section-head"><div class="dir-section-title">本机与局域网接口 (${lanPeers.length})</div></div>
    <div class="dir-grid">${lanPeers.map((p) => `<div class="contact-card">
      <div class="contact-card-top">
        <span class="hero-mark" style="width:36px;height:36px;border-radius:9px">${I.wifi}</span>
        <div class="contact-card-info"><div class="contact-card-name">${esc(p.node_id)}</div><div class="contact-card-sub mono">${esc(p.address)} · ${esc(p.hostname || "")}</div></div>
        <span class="status-pill ok">本机</span>
      </div>
      <div class="muted-note">绑定房间：${esc((p.rooms || []).join(", ") || "无")}</div>
    </div>`).join("")}</div>
    <div class="dir-section-head"><div class="dir-section-title">云端在线中继节点 (${relays.length})</div></div>
    <div class="dir-grid">${relays.map((r) => {
      const isSaved = saved.some((d) => String(d.peer_node_id || "").toLowerCase() === String(r.node_id).toLowerCase());
      return `<div class="contact-card">
        <div class="contact-card-top">
          <span class="hero-mark" style="width:36px;height:36px;border-radius:9px">${I.cpu}</span>
          <div class="contact-card-info"><div class="contact-card-name">${esc(r.node_id)}</div><div class="contact-card-sub">${r.worktree_mode ? "Worktree 已启用" : "单工作区"} · ${esc(fmtTimeShort(r.last_seen_at))}</div></div>
          <span class="status-pill ${r.online ? "ok" : ""}">${r.online ? "在线" : "离线"}</span>
        </div>
        <div class="contact-card-agents">${(r.agents || []).map((h) => `<span class="meta-chip" style="display:inline-flex;align-items:center;gap:4px">${bSvg(h, 11)}${esc(h)}</span>`).join("")}</div>
        <div class="contact-card-foot"><span class="muted-note trunc">房间：${esc((r.rooms || []).join(", ") || "无")}</span>
          <button class="btn-xs${isSaved ? "" : " primary"}" data-save-node="${esc(r.node_id)}">${isSaved ? "已收藏设备" : "存为联系人"}</button>
        </div>
      </div>`;
    }).join("") || `<div class="empty-block">暂无在线中继节点</div>`}</div>`;

    body.querySelectorAll("[data-save-node]").forEach((b) => {
      b.onclick = async () => {
        try {
          await Bridge.api("POST", "/contacts/requests", { peer_node_id: b.dataset.saveNode, alias: b.dataset.saveNode, starred: true });
          await app.refreshDirectory();
          renderLanTab(body, false);
          app.toast("已收藏为设备联系人");
        } catch (err) { app.toast(err.message); }
      };
    });
  }

  function renderDirectoryTable(body) {
    const app = S();
    const q = state.dirSearch.toLowerCase().trim();
    const humans = ((app.dir && app.dir.humans) || []).filter((h) => !q || (h.display_name || "").toLowerCase().includes(q) || (h.email || "").toLowerCase().includes(q) || (h.unit_names || []).join(" ").toLowerCase().includes(q));
    const shown = humans.slice(0, state.dirLimit || 80);
    body.innerHTML = `<div class="dir-table-wrap"><table class="dir-table">
      <thead><tr><th>姓名</th><th>账号 / 邮箱</th><th>所属部门</th><th>好友</th><th>挂载智能体</th><th>状态</th><th>操作</th></tr></thead>
      <tbody>${shown.map((h) => `<tr>
        <td><div style="display:flex;align-items:center;gap:8px">${renderHumanAvatar(h.display_name, h.id, 24, h.online)}<span>${esc(h.alias || h.display_name)}</span></div></td>
        <td class="mono muted-note">${esc(h.email || h.handle)}</td>
        <td>${esc((h.unit_names || []).join(" · ") || "—")}</td>
        <td>${h.is_me ? "我" : h.is_friend ? `<span class="status-pill ok">好友</span>` : `<span class="muted-note">未加好友</span>`}</td>
        <td><div style="display:flex;gap:4px;flex-wrap:wrap">${(h.agents || []).map((a) => `<span class="meta-chip" style="display:inline-flex;align-items:center;gap:3px">${bSvg(a.handle, 11)}${esc(a.display_name)}</span>`).join("") || `<span class="muted-note">—</span>`}</div></td>
        <td><span class="status-pill ${h.online ? "ok" : ""}">${h.online ? "在线" : "离线"}</span></td>
        <td>${h.is_me ? "—" : `<button class="btn-xs" data-tbl-dm="${esc(h.id)}">私聊</button>${!h.is_friend ? ` <button class="btn-xs" data-tbl-add="${esc(h.id)}">加好友</button>` : ""}`}</td>
      </tr>`).join("")}</tbody>
    </table></div>${humans.length > shown.length ? `<button class="conv-load-more" id="btnDirTblMore">加载更多成员 (剩余 ${humans.length - shown.length} 人)</button>` : ""}`;
    const moreBtn = document.getElementById("btnDirTblMore");
    if (moreBtn) moreBtn.onclick = () => { state.dirLimit = (state.dirLimit || 80) + 80; renderDirectoryTable(body); };
    body.querySelectorAll("[data-tbl-dm]").forEach((b) => { b.onclick = () => root.XYChat.startDirectHuman(b.dataset.tblDm); });
    body.querySelectorAll("[data-tbl-add]").forEach((b) => {
      b.onclick = async () => {
        try {
          await Bridge.api("POST", "/contacts/requests", { principal_id: b.dataset.tblAdd });
          await app.refreshDirectory();
          renderDirectoryTable(body);
          app.toast("已发送好友申请");
        } catch (err) { app.toast(err.message); }
      };
    });
  }

  function openAddFriendModal() {
    const app = S();
    app.openSheet({
      title: "添加好友 / 设备联系人",
      body: `<div class="form-field"><label>搜索租户内同事（姓名 / handle / 邮箱）</label><input class="form-input" id="afSearch" placeholder="输入关键词搜索…" /></div>
      <div class="picker-list" id="afResults"><div class="empty-block">输入关键词或从下方直接发起</div></div>
      <div class="form-field"><label>备注（可选）</label><input class="form-input" id="afAlias" placeholder="例如：安全评审" /></div>`,
      foot: `<button class="btn-xs" data-sheet-close>关闭</button>`,
      onMount: () => {
        const srch = document.getElementById("afSearch");
        const box = document.getElementById("afResults");
        const load = async (q) => {
          const res = await Bridge.api("GET", `/directory/humans?q=${encodeURIComponent(q)}&limit=15`).catch(() => ({ data: [] }));
          const list = (res.data || []).filter((h) => h.id !== (app.dir && app.dir.me_id));
          box.innerHTML = list.map((h) => `<div class="picker-row"><div><div style="font-weight:500">${esc(h.display_name)}</div><div class="muted-note">${esc(h.email || h.handle)}</div></div><button class="btn-xs primary" data-af-id="${esc(h.id)}">加好友</button></div>`).join("") || `<div class="empty-block">未找到匹配成员</div>`;
          box.querySelectorAll("[data-af-id]").forEach((b) => {
            b.onclick = async () => {
              try {
                await Bridge.api("POST", "/contacts/requests", { principal_id: b.dataset.afId, alias: document.getElementById("afAlias").value.trim() });
                app.closeSheet();
                await app.refreshDirectory();
                renderDirectory();
                app.toast("已发送好友申请");
              } catch (err) { app.toast(err.message); }
            };
          });
        };
        srch.oninput = () => load(srch.value.trim());
        load("");
      },
    });
  }

  function openNewOrgModal() {
    const app = S();
    app.openSheet({
      title: "新建组织",
      body: `<div class="form-field"><label>组织名称</label><input class="form-input" id="orgName" placeholder="例如：华东交付专班" /></div>
      <div class="form-field"><label>标识 slug</label><input class="form-input mono" id="orgSlug" placeholder="east-delivery" /></div>
      <div class="form-field"><label>简介</label><input class="form-input" id="orgDesc" /></div>`,
      foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnSaveOrg">创建组织</button>`,
      onMount: () => {
        document.getElementById("btnSaveOrg").onclick = async () => {
          const name = document.getElementById("orgName").value.trim();
          if (!name) return;
          try {
            await Bridge.api("POST", "/organizations", { name, slug: document.getElementById("orgSlug").value.trim() || `org-${Date.now()}`, description: document.getElementById("orgDesc").value.trim() });
            app.closeSheet();
            await app.refreshDirectory();
            renderDirectory();
            app.toast("已新建组织");
          } catch (err) { app.toast(err.message); }
        };
      },
    });
  }

  function openAgentModal(existing) {
    const app = S();
    app.openSheet({
      title: existing ? `编辑智能体 · ${existing.display_name}` : "注册智能体",
      body: `<div class="form-field"><label>Handle（小写字母/数字）</label><input class="form-input mono" id="agHandle" value="${esc(existing ? existing.handle : "")}" ${existing ? "disabled" : ""} placeholder="例如 my-codex" /></div>
      <div class="form-field"><label>显示名称</label><input class="form-input" id="agName" value="${esc(existing ? existing.display_name : "")}" placeholder="Codex 审查员" /></div>
      <div class="form-field"><label>运行类型</label><select class="form-select" id="agKind"><option value="cli">本机 CLI</option><option value="relay">远程 Relay</option><option value="remote">云端 API</option></select></div>
      <div class="form-field"><label>可见性</label><select class="form-select" id="agVis"><option value="workspace">组织共享</option><option value="private">仅自己可见</option></select></div>`,
      foot: `${existing ? `<button class="btn-xs danger" id="btnDisableAg" style="margin-right:auto">停用</button>` : ""}<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnSaveAg">保存</button>`,
      onMount: () => {
        if (existing) {
          document.getElementById("agKind").value = existing.runtime_kind || "cli";
          document.getElementById("agVis").value = existing.visibility || "workspace";
          document.getElementById("btnDisableAg").onclick = async () => {
            await Bridge.api("DELETE", `/agents/${encodeURIComponent(existing.handle)}`);
            app.closeSheet(); await app.refreshDirectory(); renderDirectory(); app.toast("已停用智能体");
          };
        }
        document.getElementById("btnSaveAg").onclick = async () => {
          const payload = {
            handle: document.getElementById("agHandle").value.trim(),
            display_name: document.getElementById("agName").value.trim(),
            runtime_kind: document.getElementById("agKind").value,
            visibility: document.getElementById("agVis").value,
          };
          try {
            if (existing) await Bridge.api("PATCH", `/agents/${encodeURIComponent(existing.handle)}`, payload);
            else await Bridge.api("POST", "/agents", payload);
            app.closeSheet(); await app.refreshDirectory(); renderDirectory(); app.toast("已保存智能体");
          } catch (err) { app.toast(err.message); }
        };
      },
    });
  }

  /* -----------------------------------------------------------------------
     VIEW 3: Local Projects & CLI Sessions (from desktop/ui v0)
  ----------------------------------------------------------------------- */
  async function renderProjects() {
    const app = S();
    const wrap = document.getElementById("projectsBody");
    if (!wrap) return;
    const realRooms = (app.account && app.account.rooms) || (app.localState && app.localState.projects || []).map((p) => ({ room: p.room, local_path: p.path, enabled: p.exists !== false, has_relay: true, session_count: 0, session_agents: [], document_count: 0 }));
    const allEntry = {
      room: "全部本机会话",
      local_path: "*",
      enabled: true,
      has_relay: Boolean(app.localState && app.localState.running),
      session_count: Number(app.localSessionTotal || (app.localSessions || []).length || 0),
      session_agents: app.localSessionAgents || [],
      document_count: (app.allDocs || []).length,
      is_all: true,
    };
    const allRooms = [allEntry, ...realRooms];
    const pq = String(state.projQuery || "").toLowerCase().trim();
    const rooms = pq ? allRooms.filter((r) => `${r.room} ${r.local_path || ""}`.toLowerCase().includes(pq)) : allRooms;
    if (!state.activeRoomName && rooms.length) {
      state.activeRoomName = rooms[0].room;
      state.activeRoomPath = rooms[0].local_path || "";
    }
    const sumEl = document.getElementById("projectsSummary");
    if (sumEl) sumEl.textContent = `${realRooms.length} 个项目工作室 · 全盘 ${allEntry.session_count} 条本地 CLI 会话（FTS5 全文检索与终端恢复）`;

    wrap.innerHTML = `<div class="projects-list-pane">
      <div style="padding:10px 10px 4px">
        <div class="mini-search" style="height:30px">${I.search}<input id="projListSearch" value="${esc(state.projQuery)}" placeholder="过滤项目或目录…" /></div>
      </div>
      <div class="projects-list-scroll">${rooms.map((r) => {
        const agChips = (Array.isArray(r.session_agents) ? r.session_agents : []).map((a) => {
          const ag = typeof a === "string" ? a : a.agent;
          const cnt = typeof a === "string" ? "" : a.count;
          return `<span class="meta-chip" style="display:inline-flex;align-items:center;gap:3px">${bSvg(ag, 10)}${esc(ag)}${cnt ? ` ${cnt}` : ""}</span>`;
        }).join("");
        return `<div class="project-row${r.room === state.activeRoomName ? " active" : ""}" data-proj-room="${esc(r.room)}" data-proj-path="${esc(r.local_path || "")}" role="button" tabindex="0">
          <div class="project-row-head">
            <span class="project-row-name trunc">${esc(r.room)}</span>
            <button type="button" class="proj-switch${r.enabled !== false ? " on" : ""}" data-proj-toggle="${esc(r.room)}" title="${r.enabled !== false ? "点击停用本机映射" : "点击启用本机映射"}" aria-label="启停项目"></button>
          </div>
          <div class="project-row-path trunc">${esc(r.local_path || "未绑定本地目录")}</div>
          ${agChips ? `<div class="proj-ag-chips">${agChips}</div>` : ""}
          <div class="project-row-meta">
            <span>${r.has_relay ? "节点在线" : "节点离线"} · ${r.session_count || 0} 本地会话</span>
            <span>${r.document_count || 0} 文档</span>
          </div>
        </div>`;
      }).join("") || `<div class="empty-block">${pq ? "无匹配项目" : "暂无项目工作室，点击右上角「+ 绑定本地目录」。"}</div>`}</div>
    </div>
    <div class="projects-detail-pane" id="projectDetailPane"></div>`;

    const ps = document.getElementById("projListSearch");
    if (ps) {
      ps.oninput = () => {
        state.projQuery = ps.value;
        renderProjects();
        const next = document.getElementById("projListSearch");
        if (next) { next.focus(); next.setSelectionRange(next.value.length, next.value.length); }
      };
    }
    wrap.querySelectorAll("[data-proj-toggle]").forEach((btn) => {
      btn.onclick = async (e) => {
        e.stopPropagation();
        const rName = btn.dataset.projToggle;
        const projList = ((app.localState && app.localState.projects) || []).map((p) =>
          p.room === rName ? { room: p.room, path: p.path, enabled: p.enabled === false } : { room: p.room, path: p.path, enabled: p.enabled !== false }
        );
        try {
          await Bridge.saveBinding({ url: (app.localState && app.localState.url) || "", node_id: (app.localState && app.localState.node_id) || "", pat: "", projects: projList });
          const target = allRooms.find((x) => x.room === rName);
          if (target) target.enabled = target.enabled === false;
          renderProjects();
          app.toast("已切换项目启用状态");
        } catch (err) { app.toast(err.message); }
      };
    });
    wrap.querySelectorAll("[data-proj-room]").forEach((b) => {
      b.onclick = () => {
        state.activeRoomName = b.dataset.projRoom;
        state.activeRoomPath = b.dataset.projPath;
        state.sessionPage = 1;
        state.activeSession = null;
        state.activeSessionDetail = null;
        renderProjects();
      };
    });

    if (state.activeRoomName) await loadProjectSessionsPane(allRooms.find((r) => r.room === state.activeRoomName));
  }

  let sessSearchTimer = null;
  async function loadProjectSessionsPane(roomObj, forceRefresh = false) {
    const pane = document.getElementById("projectDetailPane");
    if (!pane || !roomObj) return;
    const app = S();
    let sessions = roomObj.sessions || [];
    let agentsStats = roomObj.session_agents || [];
    let total = sessions.length;
    let pages = 1;
    let hasMore = false;
    let hasPrev = false;
    let qMode = "";
    if (roomObj.local_path) {
      try {
        const res = await Bridge.listProjectSessions(roomObj.local_path, state.sessionQuery, state.sessionAgent, state.sessionPage, 25, forceRefresh, "");
        sessions = res.sessions || sessions;
        agentsStats = res.agents || agentsStats;
        total = Number(res.total ?? sessions.length);
        pages = Math.max(1, Number(res.pages || 1));
        state.sessionPage = Math.min(state.sessionPage, pages);
        hasMore = Boolean(res.has_more);
        hasPrev = Boolean(res.has_prev);
        qMode = res.query_mode || "";
      } catch (err) {
        app.toast("检索会话失败：" + err.message);
      }
    }
    state.sessions = sessions;
    state.sessionAgents = agentsStats;
    state.sessionTotal = total;
    state.sessionPages = pages;
    state.sessionHasMore = hasMore;
    state.sessionHasPrev = hasPrev;
    state.sessionModeLabel = qMode;

    const totalAllAgents = agentsStats.reduce((sum, a) => sum + (Number(a.count) || 0), 0) || total;
    const chipsHtml = `<button class="org-pill${!state.sessionAgent ? " active" : ""}" data-sess-ag-chip="">全部 (${totalAllAgents})</button>` +
      agentsStats.map((a) => `<button class="org-pill${state.sessionAgent === a.agent ? " active" : ""}" data-sess-ag-chip="${esc(a.agent)}">${bSvg(a.agent, 11)} ${esc(a.agent)} (${a.count || 0})</button>`).join("");

    const renderRow = (s) => `<button class="project-row${state.activeSession === s.id ? " active" : ""}" style="margin-bottom:5px" data-sess-id="${esc(s.id)}" data-sess-ag="${esc(s.agent)}" title="${esc(s.title || s.id)}">
      <div class="project-row-head" style="align-items:flex-start">
        <span style="display:flex;align-items:flex-start;gap:6px;font-weight:500;min-width:0;flex:1">${bSvg(s.agent, 13)}<span class="clamp-2">${esc(s.title || s.id)}</span></span>
        <span class="muted-note" style="flex:none">${esc(fmtTimeShort(s.updated_at))}</span>
      </div>
      ${s.snippet ? `<div class="ssh-hit">${highlightBracketSnippet(s.snippet)}</div>` : ""}
      <div class="project-row-meta"><span class="mono">${esc(String(s.id).slice(0, 14))}</span><span>${s.message_count || 0} 条轮次</span></div>
    </button>`;

    let listHtml = "";
    if (!sessions.length) {
      listHtml = `<div class="empty-block">${state.sessionQuery ? `未找到包含「${esc(state.sessionQuery)}」的会话` : "该目录下暂无可恢复的本地 CLI 会话"}</div>`;
    } else if (state.sessionGroupMode === "agent") {
      const grp = new Map();
      sessions.forEach((s) => {
        const k = String(s.agent || "cli").toLowerCase();
        if (!grp.has(k)) grp.set(k, []);
        grp.get(k).push(s);
      });
      listHtml = [...grp.entries()].map(([ag, items]) => `<div class="sess-group-head">${bSvg(ag, 13)}<span>@${esc(ag)}</span><span class="ag-tree-count">${items.length} 个会话</span></div>${items.map(renderRow).join("")}`).join("");
    } else {
      listHtml = sessions.map(renderRow).join("");
    }

    pane.innerHTML = `<div style="padding:12px 18px;border-bottom:1px solid var(--separator);display:flex;align-items:center;justify-content:space-between;gap:10px;flex:none">
      <div style="min-width:0"><div style="font-weight:600;font-size:0.9375rem">${esc(roomObj.room)}</div><div class="mono muted-note trunc">${esc(roomObj.local_path || "未绑定本地目录")}</div></div>
      <div style="display:flex;gap:6px;flex:none">
        <button class="btn-xs" id="btnProjRebuild">重建索引</button>
        <button class="btn-xs" id="btnProjPickDir">更换目录…</button>
        <button class="btn-xs" id="btnProjOpenDiff">查看 Git Diff</button>
        <button class="btn-xs danger" id="btnProjDelete">删除项目</button>
      </div>
    </div>
    <div class="sessions-split">
      <div class="sessions-table-pane">
        <div style="display:flex;gap:6px;margin-bottom:8px;align-items:center">
          <div class="mini-search" style="flex:1">${I.search}<input id="sessSearch" value="${esc(state.sessionQuery)}" placeholder="全文搜索会话标题与消息内容…"/></div>
          <div class="seg-ctrl" style="flex:none">
            <button class="seg-btn${state.sessionGroupMode === "agent" ? " active" : ""}" data-sess-gmode="agent">按智能体</button>
            <button class="seg-btn${state.sessionGroupMode === "time" ? " active" : ""}" data-sess-gmode="time">按时间</button>
          </div>
        </div>
        <div class="sess-agent-chips">${chipsHtml}</div>
        ${listHtml}
        <div class="sess-pager">
          <span>共 ${total} 条${qMode === "fts" ? " · FTS5 全文命中" : ""} · 第 ${state.sessionPage}/${pages} 页</span>
          <div style="display:flex;gap:5px">
            <button class="btn-xs" id="btnSessPrev"${hasPrev ? "" : " disabled"}>上一页</button>
            <button class="btn-xs" id="btnSessNext"${hasMore ? "" : " disabled"}>下一页</button>
          </div>
        </div>
      </div>
      <div class="session-detail-pane" id="sessDetailPane">
        <div class="empty-block" style="margin:auto">选择左侧任意会话预览历史、复制恢复命令或带入工作室续聊</div>
      </div>
    </div>`;

    document.getElementById("sessSearch").oninput = (e) => {
      clearTimeout(sessSearchTimer);
      const val = e.target.value;
      sessSearchTimer = setTimeout(() => { state.sessionQuery = val.trim(); state.sessionPage = 1; loadProjectSessionsPane(roomObj); }, 240);
    };
    document.getElementById("sessSearch").onkeydown = (e) => {
      if (e.key === "Enter") { clearTimeout(sessSearchTimer); state.sessionQuery = e.target.value.trim(); state.sessionPage = 1; loadProjectSessionsPane(roomObj); }
    };
    pane.querySelectorAll("[data-sess-gmode]").forEach((b) => {
      b.onclick = () => { state.sessionGroupMode = b.dataset.sessGmode; loadProjectSessionsPane(roomObj); };
    });
    pane.querySelectorAll("[data-sess-ag-chip]").forEach((b) => {
      b.onclick = () => { state.sessionAgent = b.dataset.sessAgChip; state.sessionPage = 1; loadProjectSessionsPane(roomObj); };
    });
    document.getElementById("btnSessPrev").onclick = () => { if (state.sessionPage > 1) { state.sessionPage--; loadProjectSessionsPane(roomObj); } };
    document.getElementById("btnSessNext").onclick = () => { if (state.sessionHasMore) { state.sessionPage++; loadProjectSessionsPane(roomObj); } };
    document.getElementById("btnProjRebuild").onclick = async () => { await loadProjectSessionsPane(roomObj, true); app.toast("已重建本地会话全文索引"); };
    document.getElementById("btnProjPickDir").onclick = async () => {
      const picked = await Bridge.pickFolder(roomObj.local_path || "");
      if (!picked) return;
      const projList = ((app.localState && app.localState.projects) || []).filter((p) => p.room !== roomObj.room);
      projList.push({ room: roomObj.room, path: picked });
      await Bridge.saveBinding({ url: (app.localState && app.localState.url) || "", node_id: (app.localState && app.localState.node_id) || "", pat: "", projects: projList });
      await app.refreshNative();
      renderProjects();
      app.toast("已更新本地目录映射");
    };
    document.getElementById("btnProjOpenDiff").onclick = () => {
      if (!roomObj.local_path) { app.toast("请先绑定本地目录"); return; }
      root.XYPrefs.openDiffSheet(roomObj.local_path);
    };
    document.getElementById("btnProjDelete").onclick = () => openDeleteRoomModal(roomObj);
    pane.querySelectorAll("[data-sess-id]").forEach((b) => {
      b.onclick = () => openSessionDetail(b.dataset.sessAg, b.dataset.sessId, roomObj.local_path);
    });
    if (state.activeSession && sessions.some((s) => s.id === state.activeSession)) {
      const cur = sessions.find((s) => s.id === state.activeSession);
      await openSessionDetail(cur.agent, cur.id, roomObj.local_path);
    }
  }

  async function openSessionDetail(agent, id, cwd, beforeSeq = null, appendOlder = false) {
    const box = document.getElementById("sessDetailPane");
    if (!box) return;
    if (!appendOlder) {
      state.activeSession = id;
      box.innerHTML = `<div class="empty-block">加载会话记录…</div>`;
    }
    try {
      const det = await Bridge.getSessionDetail(agent, id, cwd, beforeSeq, 30);
      const batch = det.messages || [];
      if (appendOlder) {
        state.activeSessionMessages = batch.concat(state.activeSessionMessages);
      } else {
        state.activeSessionMessages = batch;
      }
      state.activeSessionDetail = det;
      state.activeSessionFirstSeq = det.first_seq || 1;
      state.activeSessionHasOlder = Boolean(det.has_more_older || det.truncated);
      const msgs = state.activeSessionMessages;
      const resumeCmd = det.resume_command || `${agent} --resume ${id}`;
      const scrollElPrev = box.querySelector(".session-detail-scroll");
      const prevH = scrollElPrev ? scrollElPrev.scrollHeight : 0;

      box.innerHTML = `<div style="padding:12px 14px;border-bottom:1px solid var(--separator);display:flex;flex-direction:column;gap:8px">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:8px">
          <div class="trunc" style="font-weight:600;font-size:0.875rem;display:flex;align-items:center;gap:6px">${bSvg(agent, 14)} ${esc(det.title || id)}</div>
          <span class="muted-note num">${det.message_count || msgs.length} 条</span>
        </div>
        <div style="display:flex;gap:5px;flex-wrap:wrap">
          <button class="btn-xs primary" id="btnResumeSess">终端继续</button>
          <button class="btn-xs" id="btnAttachToStudio">带入工作室续聊</button>
          <button class="btn-xs" id="btnCopySessId">复制会话 ID</button>
          <button class="btn-xs" id="btnCopyResumeCmd">复制恢复命令</button>
          <button class="btn-xs danger" id="btnDelSess">删除</button>
        </div>
        <div class="sess-meta-grid">
          <div>会话 ID：<code class="mono">${esc(det.id || id)}</code></div>
          <div>目录：<code class="mono">${esc(det.cwd || cwd || "—")}</code></div>
          ${det.storage_path ? `<div>存储路径：<code class="mono">${esc(det.storage_path)}</code></div>` : ""}
          <div>恢复命令：<code class="mono">${esc(resumeCmd)}</code></div>
        </div>
      </div>
      <div class="session-detail-scroll">
        ${state.activeSessionHasOlder ? `<button class="chat-older" id="btnSessLoadOlder" style="width:100%;margin-bottom:8px">↑ 加载更早的 30 条消息</button>` : ""}
        ${msgs.map((m) => `<div class="session-msg-item"><div class="role">${esc(m.role || "msg")}${m.time ? ` · ${esc(fmtTimeShort(m.time))}` : ""}</div>${root.XYMarkdown ? root.XYMarkdown.render(m.text || m.content || "") : `<pre>${esc(m.text || m.content || "")}</pre>`}</div>`).join("") || `<div class="empty-block">无消息记录</div>`}
      </div>`;

      const sc = box.querySelector(".session-detail-scroll");
      if (appendOlder && sc) sc.scrollTop = sc.scrollHeight - prevH;
      if (root.XYMarkdown) root.XYMarkdown.bindCodeCopy(box);

      const olderBtn = document.getElementById("btnSessLoadOlder");
      if (olderBtn) olderBtn.onclick = () => openSessionDetail(agent, id, cwd, state.activeSessionFirstSeq, true);
      document.getElementById("btnResumeSess").onclick = async () => {
        try { await Bridge.resumeSession(agent, id, cwd); S().toast("已在新终端中恢复会话"); } catch (err) { S().toast(err.message); }
      };
      document.getElementById("btnCopyResumeCmd").onclick = async () => {
        try { await navigator.clipboard.writeText(resumeCmd); S().toast("已复制恢复命令"); } catch { S().toast(resumeCmd); }
      };
      const cpIdBtn = document.getElementById("btnCopySessId");
      if (cpIdBtn) cpIdBtn.onclick = async () => {
        const sid = det.id || id;
        try { await navigator.clipboard.writeText(sid); S().toast("已复制会话 ID：" + sid); } catch { S().toast(sid); }
      };
      document.getElementById("btnAttachToStudio").onclick = () => {
        S().switchView("chat");
        if (root.XYChat && typeof root.XYChat.attachCliSession === "function") {
          root.XYChat.attachCliSession({ agent: det.agent || agent, id: det.id || id, title: det.title || id, cwd: det.cwd || cwd || "" });
        }
      };
      document.getElementById("btnDelSess").onclick = () => {
        const app = S();
        app.openSheet({
          title: "不可逆删除本地会话",
          body: `<p style="margin:0;color:var(--label-2)">确认永久删除本地 CLI 会话「<strong>${esc(det.title || id)}</strong>」？删除后将无法在终端通过该会话 ID 恢复。</p>`,
          foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs danger" id="btnConfirmDelSess">永久删除</button>`,
          onMount: () => {
            document.getElementById("btnConfirmDelSess").onclick = async () => {
              try {
                await Bridge.deleteSession(agent, id, cwd);
                app.closeSheet();
                state.activeSession = null;
                app.toast("已永久删除本地会话记录");
                renderProjects();
              } catch (err) { app.toast(err.message); }
            };
          },
        });
      };
    } catch (err) {
      box.innerHTML = `<div class="empty-block">${esc(err.message)}</div>`;
    }
  }

  async function openProjectSession(room, localPath, agent, sessId) {
    state.activeRoomName = room || "";
    state.activeRoomPath = localPath || "";
    state.activeSession = sessId || null;
    state.sessionAgent = "";
    state.sessionPage = 1;
    S().switchView("projects");
    await renderProjects();
    if (sessId) await openSessionDetail(agent || "claude", sessId, localPath || "");
  }

  function openDeleteRoomModal(roomObj) {
    const app = S();
    app.openSheet({
      title: `删除项目工作室「${roomObj.room}」`,
      body: `<p style="margin:0;color:var(--label-2)">该操作将移除本机映射与云端房间记录。${roomObj.space_count ? `该项目关联了 <strong>${roomObj.space_count}</strong> 个知识空间、<strong>${roomObj.document_count}</strong> 篇文档。` : ""}</p>
      <label style="display:flex;align-items:center;gap:8px;cursor:pointer"><input type="checkbox" id="delRoomWithKb" /> 同时永久删除关联的知识空间</label>
      <div class="form-field" id="delConfirmWrap" hidden><label>请输入项目名「${esc(roomObj.room)}」以确认删除</label><input class="form-input mono" id="delConfirmInput" placeholder="${esc(roomObj.room)}" /></div>`,
      foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs danger" id="btnConfirmDelRoom">确认删除</button>`,
      onMount: () => {
        const chk = document.getElementById("delRoomWithKb");
        const wrap = document.getElementById("delConfirmWrap");
        chk.onchange = () => { wrap.hidden = !chk.checked; };
        document.getElementById("btnConfirmDelRoom").onclick = async () => {
          const withKb = chk.checked;
          const confirmName = document.getElementById("delConfirmInput").value.trim();
          if (withKb && confirmName !== roomObj.room) { app.toast("输入的项目名不匹配"); return; }
          try {
            await Bridge.deleteRoom({ room: roomObj.room, delete_knowledge: withKb, confirm_name: confirmName });
            app.closeSheet();
            state.activeRoomName = "";
            await app.refreshNative();
            renderProjects();
            app.toast("已删除项目");
          } catch (err) { app.toast(err.message); }
        };
      },
    });
  }

  /* -----------------------------------------------------------------------
     VIEW 4: 3-Pane Knowledge Library (Spaces -> Docs -> Reader/Editor)
  ----------------------------------------------------------------------- */
  async function renderKnowledge() {
    const app = S();
    const spEl = document.getElementById("kbSpaces");
    const docsEl = document.getElementById("kbDocs");
    const rdEl = document.getElementById("kbReader");
    if (!spEl || !docsEl || !rdEl) return;

    const spaces = app.spaces || [];
    if (!state.activeSpaceId && spaces.length) state.activeSpaceId = spaces[0].id;
    spEl.innerHTML = spaces.map((sp) => `<button class="kb-space-row${sp.id === state.activeSpaceId ? " active" : ""}" data-sp-id="${esc(sp.id)}">
      ${I.book}<span class="trunc" style="flex:1;text-align:left">${esc(sp.name)}</span>
      <span class="muted-note num">${sp.document_count || 0}</span>
    </button>`).join("") || `<div class="empty-block">暂无空间</div>`;
    spEl.querySelectorAll("[data-sp-id]").forEach((b) => {
      b.onclick = () => { state.activeSpaceId = b.dataset.spId; state.kbSearchHits = null; state.activeDocId = ""; renderKnowledge(); };
    });

    if (state.kbSearchHits !== null) {
      docsEl.innerHTML = state.kbSearchHits.map((h) => `<button class="kb-doc-row${h.document_id === state.activeDocId ? " active" : ""}" data-doc-open="${esc(h.document_id)}" data-doc-sp="${esc(h.space_id)}">
        <div class="kb-doc-title trunc">${esc(h.title)}</div>
        <div class="kb-doc-sub trunc">${esc(h.snippet || "")}</div>
      </button>`).join("") || `<div class="empty-block">无检索结果</div>`;
    } else if (state.activeSpaceId) {
      const res = await Bridge.api("GET", `/spaces/${encodeURIComponent(state.activeSpaceId)}/documents`).catch(() => ({ documents: [] }));
      state.docs = res.documents || [];
      if (!state.activeDocId && state.docs.length) state.activeDocId = state.docs[0].id;
      docsEl.innerHTML = state.docs.map((d) => `<button class="kb-doc-row${d.id === state.activeDocId ? " active" : ""}" data-doc-open="${esc(d.id)}" data-doc-sp="${esc(state.activeSpaceId)}">
        <div class="kb-doc-title trunc">${esc(d.title)}</div>
        <div class="kb-doc-sub">v${d.version || 1} · ${esc(fmtTimeShort(d.updated_at))}</div>
      </button>`).join("") || `<div class="empty-block">该空间暂无文档</div>`;
    }
    docsEl.querySelectorAll("[data-doc-open]").forEach((b) => {
      b.onclick = () => openDoc(b.dataset.docOpen, b.dataset.docSp);
    });

    if (state.activeDocId) await renderDocReader(state.activeDocId);
    else rdEl.innerHTML = `<div class="empty-block" style="margin:auto">选择左侧文档开始阅读或编辑</div>`;
  }

  async function openDoc(docId, spaceId) {
    if (spaceId) state.activeSpaceId = spaceId;
    state.activeDocId = docId;
    state.docEditing = false;
    await renderDocReader(docId);
    document.querySelectorAll("[data-doc-open]").forEach((b) => b.classList.toggle("active", b.dataset.docOpen === docId));
  }

  async function renderDocReader(docId) {
    const rdEl = document.getElementById("kbReader");
    if (!rdEl) return;
    try {
      const [doc, verRes] = await Promise.all([
        Bridge.api("GET", `/documents/${encodeURIComponent(docId)}`),
        Bridge.api("GET", `/documents/${encodeURIComponent(docId)}/versions`).catch(() => ({ versions: [] })),
      ]);
      state.activeDoc = doc;
      state.docVersions = verRes.versions || [];
      const md = doc.content_markdown || "";
      if (state.docEditing) {
        rdEl.innerHTML = `<div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:12px">
          <input class="form-input" id="editDocTitle" value="${esc(doc.title)}" style="font-weight:600;max-width:440px"/>
          <div style="display:flex;gap:6px"><button class="btn-xs" id="btnCancelDocEdit">取消</button><button class="btn-xs primary" id="btnSaveDoc">保存新版本</button></div>
        </div>
        <textarea class="doc-editor-area" id="editDocBody">${esc(md)}</textarea>`;
        document.getElementById("btnCancelDocEdit").onclick = () => { state.docEditing = false; renderDocReader(docId); };
        document.getElementById("btnSaveDoc").onclick = async () => {
          try {
            await Bridge.api("PATCH", `/documents/${encodeURIComponent(docId)}`, { title: document.getElementById("editDocTitle").value.trim(), content_markdown: document.getElementById("editDocBody").value });
            state.docEditing = false;
            await S().refreshKnowledge();
            renderKnowledge();
            S().toast("已保存文档新版本");
          } catch (err) { S().toast(err.message); }
        };
        return;
      }
      const rendered = esc(md)
        .replace(/^### (.+)$/gm, "<h3>$1</h3>")
        .replace(/^## (.+)$/gm, "<h2>$1</h2>")
        .replace(/^# (.+)$/gm, "<h1>$1</h1>")
        .replace(/^- (.+)$/gm, "<li>$1</li>")
        .replace(/`([^`]+)`/g, '<code class="inline-code">$1</code>')
        .replace(/\n\n/g, "<br><br>");
      rdEl.innerHTML = `<div style="display:flex;align-items:center;justify-content:space-between;gap:10px;padding-bottom:14px;border-bottom:0.5px solid var(--separator);margin-bottom:18px">
        <div class="muted-note">版本 v${doc.version || 1} · 更新于 ${esc(fmtDateTime(doc.updated_at))}</div>
        <div style="display:flex;gap:6px">
          <button class="btn-xs" id="btnCiteDoc">引用至当前会话</button>
          <button class="btn-xs primary" id="btnEditDoc">编辑</button>
        </div>
      </div>
      <article class="doc-article">${rendered}</article>
      <div style="margin-top:28px;padding-top:16px;border-top:0.5px solid var(--separator)">
        <div class="insp-label">版本历史 (${state.docVersions.length})</div>
        <div class="doc-versions-list">${state.docVersions.map((v) => `<div class="doc-ver-row"><span><strong>v${v.version}</strong> · ${esc(v.summary || "更新")} · ${esc(v.author || "")}</span><button class="btn-xs" data-rb-ver="${v.version}">恢复此版本</button></div>`).join("")}</div>
      </div>`;
      document.getElementById("btnEditDoc").onclick = () => { state.docEditing = true; renderDocReader(docId); };
      document.getElementById("btnCiteDoc").onclick = () => {
        root.XYChat.attachRef({ id: doc.id, title: doc.title });
        S().switchView("chat");
        S().toast(`已引用《${doc.title}》`);
      };
      rdEl.querySelectorAll("[data-rb-ver]").forEach((b) => {
        b.onclick = async () => {
          await Bridge.api("POST", `/documents/${encodeURIComponent(docId)}/rollback`, { target_version: Number(b.dataset.rbVer) });
          await renderDocReader(docId);
          S().toast(`已恢复至 v${b.dataset.rbVer}`);
        };
      });
    } catch (err) {
      rdEl.innerHTML = `<div class="empty-block">${esc(err.message)}</div>`;
    }
  }

  function bindEvents() {
    document.querySelectorAll("[data-dtab]").forEach((b) => {
      b.onclick = () => { state.dirTab = b.dataset.dtab; renderDirectory(); };
    });
    document.getElementById("btnRefreshProjects").onclick = async () => { await S().refreshNative(); renderProjects(); S().toast("已刷新本地项目"); };
    document.getElementById("btnAddProjectBinding").onclick = async () => {
      const app = S();
      const picked = await Bridge.pickFolder("");
      if (!picked) return;
      const name = picked.split(/[\\/]/).filter(Boolean).pop() || "new-room";
      app.openSheet({
        title: "绑定新本地项目工作室",
        body: `<div class="form-field"><label>房间标识</label><input class="form-input mono" id="npRoom" value="${esc(name.toLowerCase())}" /></div>
        <div class="form-field"><label>本地目录</label><input class="form-input mono" id="npPath" value="${esc(picked)}" /></div>`,
        foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnSaveNp">保存并绑定</button>`,
        onMount: () => {
          document.getElementById("btnSaveNp").onclick = async () => {
            const r = document.getElementById("npRoom").value.trim();
            const p = document.getElementById("npPath").value.trim();
            if (!r || !p) return;
            const list = ((app.localState && app.localState.projects) || []).filter((x) => x.room !== r);
            list.push({ room: r, path: p });
            await Bridge.saveBinding({ url: (app.localState && app.localState.url) || "", node_id: (app.localState && app.localState.node_id) || "", pat: "", projects: list });
            app.closeSheet(); await app.refreshNative(); renderProjects(); app.toast("已绑定本地项目");
          };
        },
      });
    };
    document.getElementById("kbSearchInput").onkeydown = async (e) => {
      if (e.key === "Enter") {
        const q = e.target.value.trim();
        if (!q) { state.kbSearchHits = null; renderKnowledge(); return; }
        const res = await Bridge.api("POST", "/search", { query: q }).catch(() => ({ hits: [] }));
        state.kbSearchHits = res.hits || [];
        renderKnowledge();
      }
    };
    document.getElementById("btnKbExport").onclick = async () => {
      try { await Bridge.api("POST", "/export", {}); S().toast("已触发知识库便携 ZIP 导出"); } catch (err) { S().toast(err.message); }
    };
    document.getElementById("btnKbNewSpace").onclick = () => {
      const app = S();
      app.openSheet({
        title: "新建知识空间",
        body: `<div class="form-field"><label>空间名称</label><input class="form-input" id="spName" placeholder="例如：桌面端发布规范" /></div>`,
        foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnSaveSp">创建</button>`,
        onMount: () => {
          document.getElementById("btnSaveSp").onclick = async () => {
            const name = document.getElementById("spName").value.trim();
            if (!name) return;
            const sp = await Bridge.api("POST", "/spaces", { name, slug: `sp-${Date.now()}` });
            state.activeSpaceId = sp.id || state.activeSpaceId;
            app.closeSheet(); await app.refreshKnowledge(); renderKnowledge(); app.toast("已新建空间");
          };
        },
      });
    };
    document.getElementById("btnKbNewDoc").onclick = () => {
      const app = S();
      app.openSheet({
        title: "新建文档",
        body: `<div class="form-field"><label>标题</label><input class="form-input" id="ndTitle" placeholder="输入文档标题…" /></div>`,
        foot: `<button class="btn-xs" data-sheet-close>取消</button><button class="btn-xs primary" id="btnSaveNd">创建并编辑</button>`,
        onMount: () => {
          document.getElementById("btnSaveNd").onclick = async () => {
            const title = document.getElementById("ndTitle").value.trim();
            if (!title || !state.activeSpaceId) return;
            const d = await Bridge.api("POST", "/documents", { space_id: state.activeSpaceId, title, slug: `doc-${Date.now()}`, content_markdown: `# ${title}\n\n` });
            app.closeSheet();
            await app.refreshKnowledge();
            state.activeDocId = d.id;
            state.docEditing = true;
            renderKnowledge();
          };
        },
      });
    };
  }

  root.XYDir = { state, bindEvents, renderDirectory, renderProjects, renderKnowledge, openDoc, openProjectSession };
})(window);
