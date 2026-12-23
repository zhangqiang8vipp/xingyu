(() => {
  const T = window.__TAURI__;
  const invoke = (cmd, args) => T.core.invoke(cmd, args);
  const $ = (id) => document.getElementById(id);

  const el = {
    capsule: $("capsule"),
    capName: $("capName"),
    capState: $("capState"),
    bannerPid: $("bannerPid"),
    btnStart: $("btnStart"),
    btnRestart: $("btnRestart"),
    btnStop: $("btnStop"),
    errBox: $("errBox"),
    sideDot: $("sideDot"),
    sideMetaText: $("sideMetaText"),
    verText: $("verText"),
    btnCockpit: $("btnCockpit"),
    btnAgentDesk: $("btnAgentDesk"),
    btnLibrary: $("btnLibrary"),
    btnConfigDir: $("btnConfigDir"),
    btnRefresh: $("btnRefresh"),
    // account card
    acctDesc: $("acctDesc"),
    acctCtl: $("acctCtl"),
    rowUrl: $("rowUrl"),
    rowUrlEdit: $("rowUrlEdit"),
    endpointChip: $("endpointChip"),
    btnEditUrl: $("btnEditUrl"),
    fUrl: $("fUrl"),
    btnSaveUrl: $("btnSaveUrl"),
    btnCancelUrl: $("btnCancelUrl"),
    rowName: $("rowName"),
    rowNameEdit: $("rowNameEdit"),
    deviceChip: $("deviceChip"),
    btnEditName: $("btnEditName"),
    fNodeId: $("fNodeId"),
    btnSaveName: $("btnSaveName"),
    btnCancelName: $("btnCancelName"),
    chkAutostart: $("chkAutostart"),
    // projects
    roomSummary: $("roomSummary"),
    projList: $("projList"),
    // cli
    cliSummary: $("cliSummary"),
    cliList: $("cliList"),
    btnProbe: $("btnProbe"),
    // logs
    logBox: $("logBox"),
    logHint: $("logHint"),
    // misc
    nav: $("nav"),
    main: $("main"),
    toast: $("toast"),
    // delete project modal
    delModal: $("delModal"),
    dmStep: $("dmStep"),
    dmTitle: $("dmTitle"),
    dmClose: $("dmClose"),
    dmPane1: $("dmPane1"),
    dmPane2: $("dmPane2"),
    dmPane3: $("dmPane3"),
    dmDesc1: $("dmDesc1"),
    dmDesc2: $("dmDesc2"),
    dmDesc3: $("dmDesc3"),
    dmKnowWrap: $("dmKnowWrap"),
    dmKnow: $("dmKnow"),
    dmKnowText: $("dmKnowText"),
    dmKnowHint: $("dmKnowHint"),
    dmTarget: $("dmTarget"),
    dmInput: $("dmInput"),
    dmError: $("dmError"),
    dmBack: $("dmBack"),
    dmCancel: $("dmCancel"),
    dmNext: $("dmNext"),
  };

  const CHECK_SVG = '<svg viewBox="0 0 24 24"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg>';
  const DASH_SVG = '<svg viewBox="0 0 24 24"><path d="M7 12h10"/></svg>';
  const TRASH_SVG = '<svg viewBox="0 0 24 24"><path d="M4 7h16M9 7V4h6v3m-8 0 1 13h8l1-13M10 11v6m4-6v6"/></svg>';

  // 各 CLI 适配器的品牌配色与 SVG 图标（icons/agents/*.svg）
  const AGENT_BRANDS = {
    claude: { color: "#D97757", icon: "claude" },
    "claude-zh": { color: "#D97757", icon: "claude-zh" },
    "claude-us": { color: "#D97757", icon: "claude-zh" },
    codex: { color: "#10A37F", icon: "codex", mono: true },
    agy: { color: "#5B6AF0", icon: "antigravity" },
    antigravity: { color: "#5B6AF0", icon: "antigravity" },
    gemini: { color: "#4285F4", icon: "gemini" },
    grok: { color: "#8B5CF6", icon: "grok", mono: true },
    dsh: { color: "#4D6BFE", icon: "dsh" },
    opencode: { color: "#F59E0B", icon: "opencode", mono: true },
    qwen: { color: "#7C6CF6", icon: "qwen" },
    kimi: { color: "#1783FF", icon: "kimi" },
    hermes: { color: "#10B981", icon: "hermes", mono: true },
    openclaw: { color: "#FF4D4D", icon: "openclaw" },
  };
  function brandOf(name) {
    const k = String(name || "").toLowerCase();
    if (AGENT_BRANDS[k]) return AGENT_BRANDS[k];
    if (k.includes("claude")) return k.includes("zh") ? AGENT_BRANDS["claude-zh"] : AGENT_BRANDS["claude"];
    if (k.includes("codex") || k.includes("openai") || k.includes("gpt")) return AGENT_BRANDS.codex;
    if (k.includes("gemini")) return AGENT_BRANDS.gemini;
    if (k.includes("antigravity")) return AGENT_BRANDS.agy;
    if (k.includes("grok")) return AGENT_BRANDS.grok;
    if (k.includes("deepseek") || k.includes("dsh")) return AGENT_BRANDS.dsh;
    if (k.includes("qwen") || k.includes("通义")) return AGENT_BRANDS.qwen;
    if (k.includes("kimi") || k.includes("moonshot")) return AGENT_BRANDS.kimi;
    if (k.includes("hermes") || k.includes("nous")) return AGENT_BRANDS.hermes;
    if (k.includes("openclaw") || k.includes("claw")) return AGENT_BRANDS.openclaw;
    return { color: "#7C8798", icon: "agent" };
  }

  let st = null; // get_state 结果
  let acct = null; // fetch_account 结果
  let acctLoading = false;
  const PROJECT_PAGE_SIZE = 8;
  const ui = { editPat: false, patBusy: false, connectErr: "", showAll: false, sessionBrowsers: null, sessionDelete: null, sideSessions: null, activeWorkspaceRoom: null, sideProjectQuery: "", sideProjectLimit: 8, projQuery: "", projPage: 1 };
  const sig = { status: "", clis: "", logs: "", acct: "", projects: "", autostart: null, pat: "" };

  function toast(text) {
    el.toast.textContent = text;
    el.toast.classList.add("is-show");
    clearTimeout(toast._t);
    toast._t = setTimeout(() => el.toast.classList.remove("is-show"), 2200);
  }

  function fmtUptime(sec) {
    sec = Math.max(0, sec | 0);
    const h = Math.floor(sec / 3600);
    const m = Math.floor((sec % 3600) / 60);
    const s = sec % 60;
    const p = (n) => String(n).padStart(2, "0");
    return h > 0 ? `${h}:${p(m)}:${p(s)}` : `${p(m)}:${p(s)}`;
  }

  function hostOf(url) {
    try {
      return new URL(url).host;
    } catch (_) {
      return (url || "").replace(/^https?:\/\//, "").replace(/\/mcp\/?$/, "");
    }
  }

  function nodeLabel() {
    if (!st) return "这台电脑";
    return st.node_id || st.hostname || "这台电脑";
  }

  /* ============================================================ state → hero */
  function renderState(state) {
    st = state;
    const running = state.running;
    const mode = running ? "on" : state.error ? "err" : "off";
    if (sig.status !== mode) {
      sig.status = mode;
      el.capsule.dataset.status = mode;
    }
    const name = state.node_id || state.hostname || "这台电脑";
    if (el.capName.textContent !== name) el.capName.textContent = name;
    const stateText = running
      ? `运行中 · ${fmtUptime(state.uptime_secs)}`
      : state.error
        ? "启动受阻"
        : "已停止";
    if (el.capState.textContent !== stateText) el.capState.textContent = stateText;

    const pidText = running && state.relay_pid ? `PID ${state.relay_pid} · relay` : "";
    if (el.bannerPid.textContent !== pidText) el.bannerPid.textContent = pidText;

    el.sideDot.className = "side-dot " + (running ? "" : state.error ? "is-err" : "is-off");
    const railDot = document.getElementById("railDot");
    if (railDot) railDot.className = "rail-dot " + (running ? "" : state.error ? "is-err" : "is-off");
    const meta = running ? "节点运行中 · 改动即时保存" : state.error ? "节点未运行" : "节点已停止";
    if (el.sideMetaText.textContent !== meta) el.sideMetaText.textContent = meta;

    el.btnStart.hidden = running;
    el.btnStop.hidden = !running;
    el.btnRestart.hidden = !running;
    el.btnStart.classList.add("is-solid");
    el.btnRestart.classList.add("is-solid");

    if (state.error) {
      if (el.errBox.textContent !== state.error) el.errBox.textContent = state.error;
      el.errBox.hidden = false;
    } else if (!el.errBox.hidden) {
      el.errBox.hidden = true;
    }

    if (el.verText.textContent !== "v" + state.version) el.verText.textContent = "v" + state.version;

    const host = hostOf(state.url);
    if (el.endpointChip.textContent !== host) {
      el.endpointChip.textContent = host;
      el.endpointChip.title = state.url;
    }
    const dev = state.node_id || state.hostname || "—";
    if (el.deviceChip.textContent !== dev) el.deviceChip.textContent = dev;
    el.deviceChip.title = state.node_id ? state.node_id : `未设置，使用主机名 ${state.hostname}`;

    // PAT 状态变化 → 决定是否自动拉取账号
    const patSig = state.has_pat ? "1" : "0";
    if (sig.pat !== patSig) {
      sig.pat = patSig;
      if (state.has_pat) {
        loadAccount();
      } else {
        acct = null;
        renderAccount();
      }
    }

    if (sig.autostart !== state.autostart) {
      sig.autostart = state.autostart;
      el.chkAutostart.checked = !!state.autostart;
    }

    renderClis(state.clis || []);
    renderLogs(state.logs || []);
  }

  /* ============================================================ account */
  async function loadAccount() {
    if (acctLoading) return;
    acctLoading = true;
    if (!acct) {
      try {
        const cached = await invoke("fetch_account", { fast: true });
        if (cached && cached.ok) {
          acct = cached;
          renderAccount();
        }
      } catch (_) {}
    }
    if (!acct) renderAccount();
    try {
      acct = await invoke("fetch_account", { fast: false });
    } catch (e) {
      acct = { ok: false, rooms: [], error: String(e), display_name: "", handle: "", role: "", email: "" };
    } finally {
      acctLoading = false;
    }
    renderAccount();
  }

  function syncModelFromAccount() {
    renderAccount();
  }

  function renderAccount() {
    // ---- account control cell
    const key = JSON.stringify([st && st.has_pat, ui.editPat, ui.patBusy, ui.connectErr, acct, acctLoading]);
    if (key !== sig.acct) {
      sig.acct = key;
      renderAccountCtl();
    }
    // ---- projects (depends on acct.rooms which may be mutated by UI)
    renderProjects();
  }

  function renderAccountCtl() {
    el.acctCtl.textContent = "";
    const hasPat = st && st.has_pat;

    if (hasPat && !ui.editPat) {
      if (!acct || (acctLoading && !acct.ok)) {
        el.acctCtl.appendChild(chip("验证账号中…"));
        return;
      }
      if (acct.ok) {
        const wrap = document.createElement("div");
        wrap.className = "acct";
        const av = document.createElement("span");
        av.className = "avatar";
        av.textContent = (acct.display_name || acct.handle || "星").slice(0, 1);
        const meta = document.createElement("div");
        meta.className = "acct-meta";
        const b = document.createElement("b");
        b.textContent = acct.display_name || acct.handle;
        const em = document.createElement("em");
        em.textContent = "@" + (acct.handle || "");
        b.appendChild(em);
        const sub = document.createElement("span");
        const roleLabel = acct.role === "admin" ? "管理员" : "成员";
        sub.textContent = `${roleLabel} · ${acct.email || ""}`;
        sub.title = sub.textContent;
        meta.append(b, sub);
        const btn = document.createElement("button");
        btn.className = "mini";
        btn.textContent = "更换令牌";
        btn.addEventListener("click", () => {
          ui.editPat = true;
          ui.connectErr = "";
          renderAccountCtl();
          const inp = el.acctCtl.querySelector("input");
          if (inp) inp.focus();
        });
        wrap.append(av, meta, btn);
        el.acctCtl.appendChild(wrap);
        el.acctDesc.textContent = `已连接星屿账号，自动同步 ${(acct.rooms || []).length} 个项目房间`;
        return;
      }
      // PAT 存在但验证失败
      const bad = document.createElement("div");
      bad.className = "acct-bad";
      const txt = document.createElement("span");
      txt.textContent = acct.error || "账号验证失败";
      const retry = document.createElement("button");
      retry.className = "mini";
      retry.textContent = "重试";
      retry.addEventListener("click", () => loadAccount());
      const change = document.createElement("button");
      change.className = "mini";
      change.textContent = "更换令牌";
      change.addEventListener("click", () => {
        ui.editPat = true;
        ui.connectErr = "";
        renderAccountCtl();
        const inp = el.acctCtl.querySelector("input");
        if (inp) inp.focus();
      });
      bad.append(txt, retry, change);
      el.acctCtl.appendChild(bad);
      return;
    }

    // 输入 PAT
    const wrap = document.createElement("div");
    wrap.className = "acct";
    const inp = document.createElement("input");
    inp.className = "input";
    inp.type = "password";
    inp.placeholder = "粘贴 xy_pat_…（在星屿 Studio 的「访问令牌」里创建）";
    inp.autocomplete = "off";
    inp.style.maxWidth = "250px";
    const go = document.createElement("button");
    go.className = "mini strong";
    go.textContent = ui.patBusy ? "连接中…" : "连接";
    go.disabled = ui.patBusy;
    const submit = async () => {
      const pat = inp.value.trim();
      if (!pat) {
        inp.focus();
        return;
      }
      ui.patBusy = true;
      ui.connectErr = "";
      renderAccountCtl();
      try {
        const projects = ((st && st.projects) || []).map((p) => ({ room: p.room, path: p.path, exists: true }));
        await invoke("save_binding", {
          payload: { node_id: (st && (st.node_id || st.hostname)) || "", url: (st && st.url) || "", pat, projects },
        });
        const res = await invoke("fetch_account", { fast: false });
        if (res && res.ok) {
          acct = res;
          ui.editPat = false;
          ui.patBusy = false;
          sig.acct = "";
          toast(`已连接 ${res.display_name || res.handle}`);
          await refresh();
        } else {
          acct = res;
          ui.patBusy = false;
          ui.connectErr = (res && res.error) || "连接失败";
          renderAccountCtl();
        }
      } catch (e) {
        ui.patBusy = false;
        ui.connectErr = String(e);
        renderAccountCtl();
      }
    };
    go.addEventListener("click", submit);
    inp.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter") submit();
    });
    wrap.append(inp, go);
    if (ui.editPat && st && st.has_pat) {
      const cancel = document.createElement("button");
      cancel.className = "mini";
      cancel.textContent = "取消";
      cancel.addEventListener("click", () => {
        ui.editPat = false;
        ui.connectErr = "";
        renderAccountCtl();
      });
      wrap.appendChild(cancel);
    }
    el.acctCtl.appendChild(wrap);
    if (ui.connectErr) {
      const err = document.createElement("span");
      err.className = "acct-bad";
      err.style.marginLeft = "8px";
      err.textContent = ui.connectErr;
      el.acctCtl.appendChild(err);
    }
    el.acctDesc.textContent = "用访问令牌（PAT）连接你的组织与项目，项目列表自动同步";
  }

  function chip(text) {
    const c = document.createElement("span");
    c.className = "chip";
    c.textContent = text;
    return c;
  }

  /* ============================================================ projects */
  function renderProjects() {
    const rooms = (acct && acct.rooms) || [];
    const enabledCount = rooms.filter((r) => r.enabled).length;
    el.roomSummary.textContent = rooms.length
      ? `${enabledCount} / ${rooms.length} 个在本机运行`
      : "";

    renderProjectRows(rooms, enabledCount);
    renderSideProjects();
  }

  function roomTag(text, cls) {
    const t = document.createElement("span");
    t.className = "tag " + cls;
    t.textContent = text;
    return t;
  }

  function renderProjectRows(rooms, enabledCount) {
    el.projList.textContent = "";

    const tools = document.getElementById("projTools");
    const countEl = document.getElementById("projCount");
    const pager = document.getElementById("projPager");
    if (pager) pager.textContent = "";
    if (tools) tools.hidden = rooms.length <= 4 && !String(ui.projQuery || "").trim();
    if (!acct || !acct.ok) {
      const empty = document.createElement("div");
      empty.className = "prow-empty";
      const b = document.createElement("b");
      b.textContent = acctLoading ? "正在同步账号项目…" : "还看不到项目";
      const p = document.createElement("span");
      p.textContent =
        st && !st.has_pat
          ? "先在上方连接星屿账号（PAT），这里会自动列出你账号里的全部项目房间。"
          : (acct && acct.error) || "同步失败，稍后点右上角「刷新」重试。";
      empty.append(b, p);
      el.projList.appendChild(empty);
      if (countEl) countEl.textContent = "";
      sig.projects = "";
      return;
    }
    if (!rooms.length) {
      const empty = document.createElement("div");
      empty.className = "prow-empty";
      const b = document.createElement("b");
      b.textContent = "账号里还没有项目房间";
      const p = document.createElement("span");
      p.textContent = "在指挥台里发一条消息创建房间，或把其他成员拉进项目后再回来刷新。";
      empty.append(b, p);
      el.projList.appendChild(empty);
      if (countEl) countEl.textContent = "";
      sig.projects = "";
      return;
    }

    const q = String(ui.projQuery || "").trim().toLowerCase();
    const filtered = q
      ? rooms.filter((r) => `${r.room || ""} ${r.local_path || ""} ${r.workspace_name || ""}`.toLowerCase().includes(q))
      : rooms;
    const pages = Math.max(1, Math.ceil(filtered.length / PROJECT_PAGE_SIZE));
    ui.projPage = Math.min(Math.max(1, Number(ui.projPage || 1)), pages);
    const start = (ui.projPage - 1) * PROJECT_PAGE_SIZE;
    const shown = filtered.slice(start, start + PROJECT_PAGE_SIZE);
    if (countEl) {
      countEl.textContent = q
        ? `匹配 ${filtered.length} / 共 ${rooms.length} 个项目`
        : `共 ${rooms.length} 个项目 · 第 ${ui.projPage}/${pages} 页`;
    }
    if (!shown.length) {
      const empty = document.createElement("div");
      empty.className = "prow-empty";
      const b = document.createElement("b");
      b.textContent = "没有匹配的项目";
      const p = document.createElement("span");
      p.textContent = `没有找到包含「${String(ui.projQuery || "").trim()}」的项目名或目录。`;
      empty.append(b, p);
      el.projList.appendChild(empty);
    }
    shown.forEach((room) => el.projList.appendChild(buildProjectRow(room)));

    if (pages > 1 && pager) {
      const prev = document.createElement("button");
      prev.type = "button";
      prev.className = "pager-btn";
      prev.textContent = "上一页";
      prev.disabled = ui.projPage <= 1;
      prev.addEventListener("click", () => {
        if (ui.projPage <= 1) return;
        ui.projPage -= 1;
        renderProjects();
        document.getElementById("secProjects")?.scrollIntoView({ behavior: "smooth", block: "start" });
      });
      const meta = document.createElement("span");
      meta.className = "pager-meta";
      meta.textContent = `第 ${ui.projPage} / ${pages} 页 · 每页 ${PROJECT_PAGE_SIZE} 个`;
      const next = document.createElement("button");
      next.type = "button";
      next.className = "pager-btn";
      next.textContent = "下一页";
      next.disabled = ui.projPage >= pages;
      next.addEventListener("click", () => {
        if (ui.projPage >= pages) return;
        ui.projPage += 1;
        renderProjects();
        document.getElementById("secProjects")?.scrollIntoView({ behavior: "smooth", block: "start" });
      });
      pager.append(prev, meta, next);
    }
    sig.projects = JSON.stringify(
      rooms.map((r) => [r.room, r.enabled, r.local_path, r.source, r.has_relay, r.workspace_name || "", r.space_count || 0, r.document_count || 0, r.session_count || 0]),
    );
  }

  function buildProjectRow(room) {
    const row = document.createElement("div");
    row.className = "prow" + (room.enabled ? "" : " is-off");

    // 开关
    const sw = document.createElement("label");
    sw.className = "switch is-sm";
    const cb = document.createElement("input");
    cb.type = "checkbox";
    cb.checked = !!room.enabled;
    cb.addEventListener("change", async () => {
      if (cb.checked) {
        if (!room.local_path) {
          const dir = await pickFolder(room);
          if (!dir) {
            cb.checked = false;
            return;
          }
          room.local_path = dir;
          room.source = "manual";
        }
        room.enabled = true;
      } else {
        room.enabled = false;
      }
      renderProjects();
      await saveProjects();
    });
    const knob = document.createElement("i");
    sw.append(cb, knob);

    const main = document.createElement("div");
    main.className = "prow-main";
    const title = document.createElement("div");
    title.className = "prow-title";
    const name = document.createElement("span");
    name.className = "room";
    name.textContent = room.room;
    title.appendChild(name);
    if (room.has_relay) title.appendChild(roomTag("本机在线", "live"));
    if (room.enabled && room.source === "auto") title.appendChild(roomTag("自动匹配", "auto"));
    if (room.enabled && !room.local_path) title.appendChild(roomTag("待选目录", "warn"));
    if (room.space_count > 0) title.appendChild(roomTag(`知识空间 ${room.space_count}`, "wk"));

    const sub = document.createElement("div");
    sub.className = "prow-sub" + (room.local_path ? " path" : "");
    sub.textContent = room.local_path || "本机未找到同名目录 — 打开开关后选择文件夹";
    sub.title = room.local_path || "";

    main.append(title, sub, buildProjectSessions(room));

    const actions = document.createElement("div");
    actions.className = "prow-actions";
    const pick = document.createElement("button");
    pick.type = "button";
    pick.className = "mini";
    pick.textContent = room.local_path ? "更改目录" : "选择目录…";
    pick.addEventListener("click", async () => {
      const dir = await pickFolder(room);
      if (!dir) return;
      room.local_path = dir;
      room.source = "manual";
      room.enabled = true;
      renderProjects();
      await saveProjects();
    });
    actions.appendChild(pick);

    const delBtn = document.createElement("button");
    delBtn.type = "button";
    delBtn.className = "mini is-danger";
    delBtn.title = `删除项目 #${room.room}`;
    delBtn.setAttribute("aria-label", `删除项目 #${room.room}`);
    delBtn.innerHTML = TRASH_SVG + "<span>删除</span>";
    delBtn.addEventListener("click", () => openDelete(room.room));
    actions.appendChild(delBtn);

    row.append(sw, main, actions);
    return row;
  }

  function agentLabel(name) {
    const k = String(name || "").toLowerCase();
    const labels = { claude: "Claude", "claude-zh": "Claude ZH", "claude-us": "Claude ZH", codex: "Codex", grok: "Grok", dsh: "DSH", opencode: "OpenCode", hermes: "Hermes", openclaw: "OpenClaw", agy: "Antigravity", gemini: "Gemini", qwen: "Qwen", kimi: "Kimi" };
    return labels[k] || name;
  }

  function relTime(iso) {
    const t = Date.parse(iso || "");
    if (!t) return "";
    const sec = Math.max(0, (Date.now() - t) / 1000);
    if (sec < 60) return "刚刚";
    if (sec < 3600) return `${Math.floor(sec / 60)} 分钟前`;
    if (sec < 86400) return `${Math.floor(sec / 3600)} 小时前`;
    if (sec < 86400 * 30) return `${Math.floor(sec / 86400)} 天前`;
    return new Date(t).toLocaleDateString("zh-CN", { month: "numeric", day: "numeric" });
  }

  function buildSessIcon(name, cls) {
    const brand = brandOf(name);
    const ico = document.createElement("span");
    ico.className = cls || "sess-ico";
    ico.style.setProperty("--brand", brand.color);
    const img = document.createElement("img");
    img.src = "./icons/agents/" + brand.icon + ".svg";
    img.alt = "";
    img.draggable = false;
    if (brand.mono) img.className = "is-mono";
    ico.appendChild(img);
    return ico;
  }

  const RESUMABLE_SESSION_AGENTS = new Set(["claude", "claude-zh", "codex", "grok", "opencode"]);

  async function resumeSession(room, session) {
    try {
      await invoke("resume_session", { agent: session.agent, id: session.id, cwd: room.local_path });
      toast(`已在新终端继续 ${agentLabel(session.agent)} 会话`);
    } catch (e) {
      toast(String(e));
    }
  }

// ---------- inline collapsible session browser under each project card ----------
  const SESSION_PAGE_SIZE = 25;
  const SESSION_DETAIL_LIMIT = 30;

  function sessionBrowser(room) {
    if (!ui.sessionBrowsers) ui.sessionBrowsers = new Map();
    let b = ui.sessionBrowsers.get(room.room);
    if (!b) {
      b = {
        room,
        expanded: false,
        root: null,
        loadedOnce: false,
        query: "",
        filter: "all",
        page: 1,
        pageSize: SESSION_PAGE_SIZE,
        cursorStack: [""],
        total: 0,
        pages: 1,
        hasMore: false,
        hasPrev: false,
        agents: [],
        sessions: [],
        loading: false,
        error: "",
        mode: "",
        requestSeq: 0,
        searchTimer: null,
        selectedId: null,
        detail: null,
        detailLoading: false,
        detailError: "",
        detailSeq: 0,
        loadingOlder: false,
        pendingPreserve: null,
        detailCache: new Map(),
      };
      ui.sessionBrowsers.set(room.room, b);
    }
    b.room = room;
    return b;
  }

  function sideSessionState(room) {
    if (!ui.sideSessions) ui.sideSessions = new Map();
    let s = ui.sideSessions.get(room.room);
    if (!s) {
      s = { expanded: false, loading: false, error: "", sessions: [], total: 0, loadedKey: "" };
      ui.sideSessions.set(room.room, s);
    }
    return s;
  }

  function sideRoomKey(room) {
    return `${room.room}|${room.local_path || ""}|${Number(room.session_count || 0)}`;
  }

  function loadSideSessions(room) {
    const s = sideSessionState(room);
    const key = sideRoomKey(room);
    if (!room.local_path || s.loading || s.loadedKey === key) return;
    s.loading = true;
    s.error = "";
    renderSideProjects();
    (async () => {
      try {
        const res = await invoke("list_project_sessions", {
          projectDir: room.local_path,
          query: "",
          agent: "",
          page: 1,
          pageSize: 6,
          refresh: false,
        });
        s.sessions = Array.isArray(res.sessions) ? res.sessions : [];
        s.total = Number(res.total || 0);
        s.loadedKey = key;
      } catch (e) {
        s.error = String(e);
      } finally {
        s.loading = false;
        renderSideProjects();
      }
    })();
  }

  function toggleSideProject(room) {
    const s = sideSessionState(room);
    s.expanded = !s.expanded;
    renderSideProjects();
    if (s.expanded && room.local_path) loadSideSessions(room);
  }

  /* keep persisted collapse state */
  if (ui.sideProjectsCollapsed == null) {
    try { ui.sideProjectsCollapsed = localStorage.getItem("xy.sideProjectsCollapsed") === "1"; }
    catch (_) { ui.sideProjectsCollapsed = false; }
  }
  function renderSideProjects() {
    const box = document.getElementById("sideProjects");
    if (!box) return;
    const toggle = document.getElementById("sideProjToggle");
    const tools = document.getElementById("sideProjTools");
    const collapsed = !!ui.sideProjectsCollapsed;
    if (toggle) {
      toggle.setAttribute("aria-expanded", collapsed ? "false" : "true");
      toggle.title = collapsed ? "展开项目列表" : "折叠项目列表";
    }
    box.textContent = "";
    const allRooms = (acct && acct.ok && (acct.rooms || [])) || [];
    if (collapsed) {
      box.hidden = true;
      if (tools) tools.hidden = true;
      return;
    }
    if (tools) tools.hidden = allRooms.length <= 4;
    if (!allRooms.length) {
      box.hidden = true;
      return;
    }
    const q = String(ui.sideProjectQuery || "").trim().toLowerCase();
    const filtered = q ? allRooms.filter((r) => String(r.room || "").toLowerCase().includes(q)) : allRooms;
    if (!filtered.length) {
      box.hidden = false;
      const none = document.createElement("div");
      none.className = "sp-hint";
      none.textContent = "没有匹配的项目";
      box.appendChild(none);
      return;
    }
    const limit = Math.max(6, Number(ui.sideProjectLimit || 8));
    const shown = filtered.slice(0, limit);
    box.hidden = false;
    shown.forEach((room) => {
      const s = sideSessionState(room);
      const item = document.createElement("div");
      item.className = "sp-item";

      const row = document.createElement("div");
      row.className = "sp-row";
      const caret = document.createElement("button");
      caret.type = "button";
      caret.className = "sp-caret" + (s.expanded ? " is-open" : "");
      caret.textContent = "▸";
      caret.title = s.expanded ? "收起该项目会话" : "展开该项目会话";
      caret.setAttribute("aria-expanded", s.expanded ? "true" : "false");
      caret.addEventListener("click", (e) => {
        e.stopPropagation();
        toggleSideProject(room);
      });
      const name = document.createElement("button");
      name.type = "button";
      name.className = "sp-name" + (ui.activeWorkspaceRoom === room.room ? " is-active" : "");
      name.title = room.local_path || "尚未绑定本地目录";
      const dot = document.createElement("span");
      dot.className = "sp-dot" + (room.has_relay || room.enabled ? " is-on" : "");
      const title = document.createElement("span");
      title.className = "sp-title";
      title.textContent = room.room;
      const count = document.createElement("span");
      count.className = "sp-count";
      count.textContent = String(Number(room.session_count || 0));
      name.append(dot, title, count);
      name.addEventListener("click", () => {
        if (!room.local_path) {
          toast(`项目 ${room.room} 还没有绑定本地目录`);
          const target = document.getElementById("secProjects");
          if (target) target.scrollIntoView({ behavior: "smooth", block: "start" });
          return;
        }
        openSessionWorkspace(room, { expandSide: true });
      });
      row.append(caret, name);
      item.appendChild(row);

      if (s.expanded) {
        const sub = document.createElement("div");
        sub.className = "sp-sessions";
        if (!room.local_path) {
          const hint = document.createElement("div");
          hint.className = "sp-hint";
          hint.textContent = "未绑定本地目录";
          sub.appendChild(hint);
        } else if (s.loading) {
          const hint = document.createElement("div");
          hint.className = "sp-hint";
          hint.textContent = "正在读取会话索引…";
          sub.appendChild(hint);
        } else if (s.error) {
          const hint = document.createElement("div");
          hint.className = "sp-hint is-error";
          hint.textContent = s.error;
          sub.appendChild(hint);
        } else if (!s.sessions.length) {
          const hint = document.createElement("div");
          hint.className = "sp-hint";
          hint.textContent = "未识别到本地会话";
          sub.appendChild(hint);
        } else {
          s.sessions.forEach((sess) => {
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "sp-sess" + (ui.activeWorkspaceRoom === room.room && ui.workspaceSessionId === sess.id ? " is-selected" : "");
            btn.title = `${agentLabel(sess.agent)} · ${sess.title || "(untitled)"}`;
            btn.appendChild(buildSessIcon(sess.agent, "sess-ico is-xs"));
            const stTitle = document.createElement("span");
            stTitle.className = "sp-sess-title";
            stTitle.textContent = sess.title || "(untitled)";
            const stTime = document.createElement("span");
            stTime.className = "sp-sess-time";
            stTime.textContent = relTime(sess.updated_at);
            btn.append(stTitle, stTime);
            btn.addEventListener("click", () => openSessionWorkspace(room, { sessionId: sess.id }));
            sub.appendChild(btn);
          });
          if (s.total > s.sessions.length) {
            const more = document.createElement("button");
            more.type = "button";
            more.className = "sp-more";
            more.textContent = `右侧查看全部 ${s.total} 个 →`;
            more.addEventListener("click", () => openSessionWorkspace(room));
            sub.appendChild(more);
          }
        }
        item.appendChild(sub);
      }
      box.appendChild(item);
    });
    if (filtered.length > shown.length) {
      const more = document.createElement("button");
      more.type = "button";
      more.className = "sp-more";
      more.textContent = `显示更多项目（还有 ${filtered.length - shown.length} 个）`;
      more.addEventListener("click", () => {
        ui.sideProjectLimit = limit + 12;
        renderSideProjects();
      });
      box.appendChild(more);
    }
  }

  function ensureSessionWorkspace() {
    let overlay = document.getElementById("sessionSheet");
    if (overlay) return overlay;
    overlay = document.createElement("div");
    overlay.id = "sessionSheet";
    overlay.className = "ssh-overlay";
    overlay.innerHTML = `
      <div class="ssh-dialog" role="dialog" aria-modal="true" aria-label="本地会话工作区">
        <header class="ssh-head">
          <button type="button" class="ssh-back" id="sshBack" title="返回" aria-label="返回">←</button>
          <div class="ssh-head-info">
            <span class="ssh-eyebrow">本地会话工作区 · SQLite 全文索引</span>
            <h2 id="sshWsTitle"></h2>
            <p id="sshWsPath"></p>
          </div>
          <button type="button" class="ssh-close" id="sshClose" aria-label="关闭">✕</button>
        </header>
        <div class="ssb-mount" id="sshMount"></div>
      </div>`;
    document.body.appendChild(overlay);
    overlay.querySelector("#sshBack").addEventListener("click", closeSessionWorkspace);
    overlay.querySelector("#sshClose").addEventListener("click", closeSessionWorkspace);
    return overlay;
  }

  function closeSessionWorkspace() {
    const overlay = document.getElementById("sessionSheet");
    if (!overlay) return;
    const prev = ui.activeWorkspaceRoom && ui.sessionBrowsers ? ui.sessionBrowsers.get(ui.activeWorkspaceRoom) : null;
    if (prev) {
      clearTimeout(prev.searchTimer);
      prev.root = null;
    }
    overlay.classList.remove("is-open");
    ui.activeWorkspaceRoom = null;
    ui.workspaceSessionId = null;
    renderSideProjects();
  }

  function openSessionWorkspace(room, opts = {}) {
    if (!room || !room.local_path) {
      toast("这个项目还没有绑定本地目录");
      return;
    }
    const overlay = ensureSessionWorkspace();
    if (ui.activeWorkspaceRoom && ui.activeWorkspaceRoom !== room.room && ui.sessionBrowsers) {
      const prev = ui.sessionBrowsers.get(ui.activeWorkspaceRoom);
      if (prev) {
        clearTimeout(prev.searchTimer);
        prev.root = null;
      }
    }
    const side = sideSessionState(room);
    if (opts.expandSide !== false) {
      side.expanded = true;
      if (!side.loading && side.loadedKey !== sideRoomKey(room)) loadSideSessions(room);
    }
    ui.activeWorkspaceRoom = room.room;
    ui.workspaceSessionId = opts.sessionId || null;
    const b = sessionBrowser(room);
    b.query = "";
    b.filter = "all";
    b.page = 1;
    b.total = 0;
    b.pages = 1;
    b.hasMore = false;
    b.hasPrev = false;
    b.agents = [];
    b.sessions = [];
    b.loading = true;
    b.error = "";
    b.requestSeq++;
    b.detailSeq++;
    b.selectedId = opts.sessionId || null;
    b.detail = null;
    b.detailError = "";
    b.detailLoading = !!opts.sessionId;
    b.loadingOlder = false;
    b.pendingPreserve = null;
    b.pendingSelectId = opts.sessionId || null;
    b.root = null;
    const mount = overlay.querySelector("#sshMount");
    mount.textContent = "";
    const panel = buildInlinePanel(b);
    panel.classList.add("is-workspace-panel");
    mount.appendChild(panel);
    overlay.querySelector("#sshWsTitle").textContent = room.room;
    overlay.querySelector("#sshWsPath").textContent = room.local_path || "";
    overlay.classList.add("is-open");
    setActiveNav("secProjects");
    renderSideProjects();
    const input = panel.querySelector('[data-role="search"]');
    if (input) setTimeout(() => input.focus(), 50);
  }

  function buildProjectSessions(room) {
    const wrap = document.createElement("div");
    wrap.className = "prow-sessions";
    if (!room.local_path) return wrap;
    const count = Number(room.session_count || 0);
    if (!count) {
      const none = document.createElement("span");
      none.className = "sess-none";
      none.textContent = "未识别到本地会话";
      wrap.appendChild(none);
      return wrap;
    }
    const latest = (room.sessions || [])[0] || null;
    const openBtn = document.createElement("button");
    openBtn.type = "button";
    openBtn.className = "sess-open";
    openBtn.title = "在右侧会话工作区打开此项目";

    const line = document.createElement("span");
    line.className = "sess-line";
    const sum = document.createElement("span");
    sum.className = "sess-sum";
    sum.textContent = `识别到 ${count} 个会话`;
    line.appendChild(sum);
    (room.session_agents || []).slice(0, 4).forEach((a) => {
      const chip = document.createElement("span");
      chip.className = "sess-chip";
      chip.title = `${agentLabel(a.agent)} · ${a.count} 个会话`;
      chip.appendChild(buildSessIcon(a.agent, "sess-ico"));
      const label = document.createElement("span");
      label.textContent = `${agentLabel(a.agent)} ${a.count}`;
      chip.appendChild(label);
      line.appendChild(chip);
    });
    if (latest) {
      const latestEl = document.createElement("span");
      latestEl.className = "sess-latest";
      const t = relTime(latest.updated_at);
      latestEl.textContent = `最近：${latest.title}${t ? " · " + t : ""}`;
      latestEl.title = latest.title;
      line.appendChild(latestEl);
    }
    openBtn.appendChild(line);

    const foot = document.createElement("span");
    foot.className = "sess-foot";
    const more = document.createElement("span");
    more.className = "sess-more";
    more.textContent = `打开会话工作区 →`;
    foot.appendChild(more);
    openBtn.appendChild(foot);
    openBtn.addEventListener("click", () => openSessionWorkspace(room, { expandSide: true }));
    wrap.appendChild(openBtn);
    return wrap;
  }

  function buildInlinePanel(b) {
    const panel = document.createElement("div");
    panel.className = "psb";
    panel.dataset.room = b.room.room;
    panel.innerHTML = `
      <div class="psb-side">
        <div class="psb-tools">
          <div class="ssh-search">
            <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
            <input data-role="search" type="search" placeholder="全文搜索：标题、提问或对话内容…" autocomplete="off" spellcheck="false">
          </div>
          <div class="ssh-filters" data-role="filters"></div>
        </div>
        <div class="ssh-list" data-role="list"></div>
        <div class="ssh-pager" data-role="pager"></div>
      </div>
      <section class="ssh-detail" data-role="detail"></section>`;
    b.root = panel;
    const input = panel.querySelector('[data-role="search"]');
    input.value = b.query || "";
    input.addEventListener("input", (e) => {
      b.query = e.target.value || "";
      clearTimeout(b.searchTimer);
      b.searchTimer = setTimeout(() => {
        if (b.root === panel) loadSessionPage(b, { page: 1 });
      }, 240);
    });
    renderSessionFilters(b);
    renderSessionList(b);
    renderSessionPager(b);
    if (b.selectedId && !b.detail && !b.detailLoading) {
      // keep existing selection; detail will be re-fetched below if missing
    }
    renderSessionDetail(b);
    loadSessionPage(b, { page: b.page || 1, refresh: true });
    return panel;
  }

  async function loadSessionPage(b, { page = 1, refresh = false } = {}) {
    if (!b || !b.room || !b.room.local_path || !b.root) return;
    const seq = ++b.requestSeq;
    b.page = Math.max(1, Number(page) || 1);
    if (b.page === 1) b.cursorStack = [""];
    const cursor = b.page > 1 ? String((b.cursorStack && b.cursorStack[b.page - 1]) || "") : "";
    b.loading = true;
    b.error = "";
    renderSessionList(b);
    renderSessionPager(b);
    try {
      const res = await invoke("list_project_sessions", {
        projectDir: b.room.local_path,
        query: b.query,
        agent: b.filter === "all" ? "" : b.filter,
        page: b.page,
        pageSize: b.pageSize,
        refresh,
        cursor,
      });
      if (seq !== b.requestSeq) return;
      b.loading = false;
      b.loadedOnce = true;
      b.sessions = Array.isArray(res.sessions) ? res.sessions : [];
      b.total = Number(res.total || 0);
      b.pages = Math.max(1, Number(res.pages || 1));
      b.page = Math.max(1, Number(res.page || b.page));
      if (!Array.isArray(b.cursorStack)) b.cursorStack = [""];
      if (b.page === 1) b.cursorStack = [""];
      if (res.has_more && res.next_cursor) b.cursorStack[b.page] = String(res.next_cursor);
      b.hasMore = !!res.has_more;
      b.hasPrev = !!res.has_prev;
      b.agents = Array.isArray(res.agents) ? res.agents : [];
      b.mode = res.query_mode || "";
      if (b.filter !== "all" && !b.agents.some((a) => String(a.agent || "").toLowerCase() === b.filter)) {
        b.filter = "all";
      }
      renderSessionFilters(b);
      renderSessionList(b);
      renderSessionPager(b);
      if (!b.sessions.length) {
        b.selectedId = null;
        b.detail = null;
        b.detailError = "";
        b.detailLoading = false;
        renderSessionDetail(b);
        return;
      }
      const pending = b.pendingSelectId;
      b.pendingSelectId = null;
      if (pending && b.sessions.some((s) => s.id === pending)) {
        selectSessionById(b, pending);
      } else {
        const stillVisible = b.sessions.some((s) => s.id === b.selectedId);
        if (!stillVisible) {
          const pick = (!b.query.trim() && b.page === 1 && b.filter === "all")
            ? (b.sessions.find((s) => String(s.snippet || "").trim() && !String(s.snippet || "").includes("⟦")) || b.sessions[0])
            : b.sessions[0];
          selectSessionById(b, pick.id);
        } else {
          renderSessionDetail(b);
        }
      }
    } catch (e) {
      if (seq !== b.requestSeq) return;
      b.loading = false;
      b.error = String(e);
      b.sessions = [];
      b.total = 0;
      b.pages = 1;
      b.hasMore = false;
      b.hasPrev = false;
      renderSessionFilters(b);
      renderSessionList(b);
      renderSessionPager(b);
      renderSessionDetail(b);
    }
  }

  function renderSessionFilters(b) {
    const box = b && b.root && b.root.querySelector('[data-role="filters"]');
    if (!b || !box) return;
    box.textContent = "";
    const allCount = b.agents.length
      ? b.agents.reduce((sum, a) => sum + Number(a.count || 0), 0)
      : b.total;
    const entries = [["all", "全部", allCount], ...b.agents.map((a) => [String(a.agent || "").toLowerCase(), agentLabel(a.agent), Number(a.count || 0)])];
    entries.forEach(([key, label, count]) => {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className = "ssh-chip" + (b.filter === key ? " is-active" : "");
      if (key !== "all") btn.appendChild(buildSessIcon(key, "sess-ico is-xs"));
      const txt = document.createElement("span");
      txt.textContent = `${label} ${count}`;
      btn.appendChild(txt);
      btn.addEventListener("click", () => {
        if (b.filter === key || b.loading) return;
        b.filter = key;
        renderSessionFilters(b);
        loadSessionPage(b, { page: 1 });
      });
      box.appendChild(btn);
    });
  }

  function appendHighlighted(el, text) {
    const raw = String(text || "");
    const re = /⟦([\s\S]*?)⟧/g;
    let last = 0;
    let m;
    while ((m = re.exec(raw))) {
      if (m.index > last) el.appendChild(document.createTextNode(raw.slice(last, m.index)));
      const mark = document.createElement("mark");
      mark.textContent = m[1];
      el.appendChild(mark);
      last = re.lastIndex;
    }
    if (last < raw.length) el.appendChild(document.createTextNode(raw.slice(last)));
  }

  function renderSessionList(b) {
    const box = b && b.root && b.root.querySelector('[data-role="list"]');
    if (!b || !box) return;
    box.textContent = "";
    if (b.loading) {
      const loading = document.createElement("div");
      loading.className = "ssh-empty";
      loading.innerHTML = `<div class="ssh-spinner"></div><span>正在查询会话索引…</span>`;
      box.appendChild(loading);
      return;
    }
    if (b.error) {
      const err = document.createElement("div");
      err.className = "ssh-empty is-error";
      const title = document.createElement("b");
      title.textContent = "加载会话失败";
      const msg = document.createElement("span");
      msg.textContent = b.error;
      const retry = document.createElement("button");
      retry.type = "button";
      retry.className = "ssh-btn";
      retry.textContent = "重试";
      retry.addEventListener("click", () => loadSessionPage(b, { page: b.page }));
      err.append(title, msg, retry);
      box.appendChild(err);
      return;
    }
    if (!b.sessions.length) {
      const empty = document.createElement("div");
      empty.className = "ssh-empty";
      const title = document.createElement("b");
      title.textContent = b.query.trim() ? "没有找到匹配的会话" : "这里还没有会话";
      const msg = document.createElement("span");
      msg.textContent = b.query.trim() ? "试试更短的关键词，或切换上方来源筛选。" : "本地 Agent 产生对话后会自动进入索引。";
      empty.append(title, msg);
      box.appendChild(empty);
      return;
    }
    const hasQuery = !!b.query.trim();
    b.sessions.forEach((s) => {
      const item = document.createElement("button");
      item.type = "button";
      item.className = "ssh-item" + (b.selectedId === s.id ? " is-selected" : "");
      item.appendChild(buildSessIcon(s.agent, "sess-ico is-md"));
      const body = document.createElement("div");
      body.className = "ssh-item-body";
      const title = document.createElement("div");
      title.className = "ssh-item-title";
      title.textContent = s.title || "(untitled)";
      const sub = document.createElement("div");
      sub.className = "ssh-item-sub";
      const rt = relTime(s.updated_at);
      const bits = [agentLabel(s.agent)];
      if (s.message_count) bits.push(`${s.message_count} 条`);
      if (rt) bits.push(rt);
      sub.textContent = bits.join(" · ");
      body.append(title, sub);
      if (hasQuery && String(s.snippet || "").trim()) {
        const hit = document.createElement("div");
        hit.className = "ssh-item-hit";
        appendHighlighted(hit, s.snippet);
        body.appendChild(hit);
      }
      item.appendChild(body);
      item.addEventListener("click", () => selectSessionById(b, s.id));
      box.appendChild(item);
    });
  }

  function renderSessionPager(b) {
    const box = b && b.root && b.root.querySelector('[data-role="pager"]');
    if (!b || !box) return;
    box.textContent = "";
    if (!b.total) return;
    const meta = document.createElement("span");
    meta.className = "ssh-pager-meta";
    meta.textContent = `共 ${b.total} 个 · 第 ${b.page}/${b.pages} 页`;
    const prev = document.createElement("button");
    prev.type = "button";
    prev.className = "ssh-page-btn";
    prev.textContent = "上一页";
    prev.disabled = b.loading || !b.hasPrev;
    prev.addEventListener("click", () => { if (!b.loading && b.hasPrev) loadSessionPage(b, { page: b.page - 1 }); });
    const next = document.createElement("button");
    next.type = "button";
    next.className = "ssh-page-btn";
    next.textContent = "下一页";
    next.disabled = b.loading || !b.hasMore;
    next.addEventListener("click", () => { if (!b.loading && b.hasMore) loadSessionPage(b, { page: b.page + 1 }); });
    box.append(meta, prev, next);
  }

  function sessionDetailKey(b, agent, id) {
    return `${agent || ""}:${id || ""}:${(b && b.room && b.room.local_path) || ""}`;
  }

  async function selectSessionById(b, id) {
    if (!b) return;
    const target = b.sessions.find((s) => s.id === id) || null;
    const cacheKey = target ? sessionDetailKey(b, target.agent, target.id) : "";
    const cached = cacheKey ? b.detailCache.get(cacheKey) : null;
    b.selectedId = id;
    if (b === (ui.activeWorkspaceRoom && ui.sessionBrowsers && ui.sessionBrowsers.get(ui.activeWorkspaceRoom))) {
      ui.workspaceSessionId = id;
      renderSideProjects();
    }
    b.detailError = "";
    b.loadingOlder = false;
    b.pendingPreserve = null;
    if (!target) {
      b.detail = null;
      b.detailLoading = false;
      renderSessionList(b);
      renderSessionDetail(b);
      return;
    }
    if (cached) {
      b.detail = cached;
      b.detailLoading = false;
      renderSessionList(b);
      renderSessionDetail(b);
      return;
    }
    b.detail = null;
    b.detailLoading = true;
    renderSessionList(b);
    renderSessionDetail(b);
    const seq = ++b.detailSeq;
    try {
      const detail = await invoke("get_session_detail", {
        agent: target.agent,
        id: target.id,
        cwd: b.room.local_path,
        limit: SESSION_DETAIL_LIMIT,
      });
      if (seq !== b.detailSeq) return;
      if (detail && detail.error) b.detailError = detail.error;
      else {
        b.detail = detail;
        b.detailCache.set(cacheKey, detail);
      }
    } catch (e) {
      if (seq !== b.detailSeq) return;
      b.detailError = String(e);
    }
    b.detailLoading = false;
    renderSessionDetail(b);
  }

  async function loadOlderMessages(b) {
    const d = b && b.detail;
    if (!b || !d || b.loadingOlder || !d.has_more_older) return;
    const oldScroll = b.root && b.root.querySelector(".ssh-transcript");
    const keep = oldScroll ? { top: oldScroll.scrollTop, height: oldScroll.scrollHeight } : null;
    b.loadingOlder = true;
    renderSessionDetail(b);
    const seq = b.detailSeq;
    try {
      const older = await invoke("get_session_detail", {
        agent: d.agent,
        id: d.id,
        cwd: b.room.local_path,
        limit: SESSION_DETAIL_LIMIT,
        beforeSeq: d.first_seq,
      });
      if (seq !== b.detailSeq) return;
      if (!older || older.error) throw new Error((older && older.error) || "读取失败");
      d.messages = [...(Array.isArray(older.messages) ? older.messages : []), ...(d.messages || [])];
      d.first_seq = older.first_seq ?? d.first_seq;
      d.has_more_older = !!older.has_more_older;
      d.truncated = !!older.has_more_older;
      b.detailCache.set(sessionDetailKey(b, d.agent, d.id), d);
      b.loadingOlder = false;
      b.pendingPreserve = keep;
      renderSessionDetail(b);
    } catch (e) {
      if (seq !== b.detailSeq) return;
      b.loadingOlder = false;
      renderSessionDetail(b);
      toast("加载更早消息失败：" + (e && e.message ? e.message : e));
    }
  }

  async function copyToClipboard(text, okMsg) {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      toast(okMsg || "已复制");
    } catch (e) {
      const ta = document.createElement("textarea");
      ta.value = text;
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.select();
      try { document.execCommand("copy"); toast(okMsg || "已复制"); }
      catch (err) { toast("复制失败"); }
      ta.remove();
    }
  }

  function ensureSessionConfirm() {
    let box = document.getElementById("sshConfirm");
    if (box) return box;
    box = document.createElement("div");
    box.id = "sshConfirm";
    box.className = "ssh-confirm";
    box.hidden = true;
    box.innerHTML = `
      <div class="ssh-confirm-card" role="alertdialog" aria-modal="true" aria-labelledby="sshConfirmTitle">
        <span class="ssh-eyebrow">删除本地会话</span>
        <h3 id="sshConfirmTitle">删除这条会话？</h3>
        <p>会话会从星屿索引和本机 Agent 的原始存储中移除，删除后无法恢复。</p>
        <div class="ssh-confirm-target"><b id="sshConfirmName"></b><code id="sshConfirmId"></code></div>
        <p class="ssh-confirm-warn">这是不可逆操作：对应的本地会话文件 / 数据库记录也会一并删除。</p>
        <div class="ssh-confirm-err" id="sshConfirmErr" hidden></div>
        <div class="ssh-confirm-foot">
          <button type="button" class="ssh-btn" id="sshConfirmCancel">取消</button>
          <button type="button" class="ssh-btn is-danger" id="sshConfirmOk">永久删除</button>
        </div>
      </div>`;
    document.body.appendChild(box);
    box.addEventListener("mousedown", (e) => {
      if (e.target === box && !(ui.sessionDelete && ui.sessionDelete.busy)) closeSessionDeleteConfirm();
    });
    box.querySelector("#sshConfirmCancel").addEventListener("click", closeSessionDeleteConfirm);
    box.querySelector("#sshConfirmOk").addEventListener("click", submitSessionDelete);
    return box;
  }

  function openSessionDeleteConfirm(b, session) {
    const box = ensureSessionConfirm();
    if (!box || !session) return;
    ui.sessionDelete = { browser: b, target: session, busy: false };
    box.querySelector("#sshConfirmName").textContent = session.title || "(untitled)";
    box.querySelector("#sshConfirmId").textContent = `${agentLabel(session.agent)} · ${session.id}`;
    const err = box.querySelector("#sshConfirmErr");
    err.hidden = true;
    err.textContent = "";
    const ok = box.querySelector("#sshConfirmOk");
    ok.disabled = false;
    ok.textContent = "永久删除";
    box.querySelector("#sshConfirmCancel").disabled = false;
    box.hidden = false;
    setTimeout(() => { if (box && !box.hidden) ok.focus(); }, 30);
  }

  function closeSessionDeleteConfirm() {
    if (ui.sessionDelete && ui.sessionDelete.busy) return;
    const box = document.getElementById("sshConfirm");
    if (box) box.hidden = true;
    ui.sessionDelete = null;
  }

  async function submitSessionDelete() {
    const ctx = ui.sessionDelete;
    const box = document.getElementById("sshConfirm");
    if (!ctx || !box || ctx.busy) return;
    const b = ctx.browser;
    const target = ctx.target;
    ctx.busy = true;
    const ok = box.querySelector("#sshConfirmOk");
    const cancel = box.querySelector("#sshConfirmCancel");
    const err = box.querySelector("#sshConfirmErr");
    ok.disabled = true;
    cancel.disabled = true;
    ok.textContent = "正在删除…";
    err.hidden = true;
    err.textContent = "";
    try {
      await invoke("delete_session", {
        agent: target.agent,
        id: target.id,
        cwd: target.cwd || (b && b.room && b.room.local_path) || "",
      });
      if (b) {
        b.detailCache.delete(sessionDetailKey(b, target.agent, target.id));
        if (b.selectedId === target.id) {
          b.selectedId = null;
          b.detail = null;
          b.detailError = "";
          b.detailLoading = false;
          b.loadingOlder = false;
        }
        b.detailSeq++;
        b.room.session_count = Math.max(0, Number(b.room.session_count || 0) - 1);
        if (ui.sideSessions) ui.sideSessions.delete(b.room.room);
        if (ui.activeWorkspaceRoom === b.room.room) ui.workspaceSessionId = null;
      }
      ctx.busy = false;
      closeSessionDeleteConfirm();
      toast(`已删除 ${agentLabel(target.agent)} 会话`);
      renderProjects();
      if (ui.activeWorkspaceRoom && ui.sessionBrowsers) {
        const cur = ui.sessionBrowsers.get(ui.activeWorkspaceRoom);
        if (cur === b && b.root) loadSessionPage(b, { page: 1, refresh: true });
      }
      void loadAccount();
    } catch (e) {
      ctx.busy = false;
      ok.disabled = false;
      cancel.disabled = false;
      ok.textContent = "永久删除";
      err.textContent = "删除失败：" + (e && e.message ? e.message : String(e));
      err.hidden = false;
    }
  }

  function svgIcon(kind) {
    if (kind === "copy") return `<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h10"/></svg>`;
    if (kind === "trash") return `<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 7h16"/><path d="M9 7V5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/><path d="M6.5 7l.8 12a2 2 0 0 0 2 1.8h5.4a2 2 0 0 0 2-1.8l.8-12"/><path d="M10 11v5.5M14 11v5.5"/></svg>`;
    return "";
  }

  function renderSessionDetail(b) {
    const box = b && b.root && b.root.querySelector('[data-role="detail"]');
    if (!b || !box) return;
    box.textContent = "";
    if (!b.selectedId) {
      const empty = document.createElement("div");
      empty.className = "ssh-detail-empty";
      empty.innerHTML = `<div class="ssh-empty-orb">◌</div><b>选择一条会话查看对话内容</b><span>左侧可按来源筛选、全文搜索并翻页浏览。</span>`;
      box.appendChild(empty);
      return;
    }
    if (b.detailLoading) {
      const loading = document.createElement("div");
      loading.className = "ssh-detail-empty";
      loading.innerHTML = `<div class="ssh-spinner"></div><span>正在读取会话记录…</span>`;
      box.appendChild(loading);
      return;
    }
    if (b.detailError) {
      const err = document.createElement("div");
      err.className = "ssh-detail-empty is-error";
      err.innerHTML = `<b>读取会话失败</b><span></span>`;
      err.querySelector("span").textContent = b.detailError;
      box.appendChild(err);
      return;
    }
    const d = b.detail;
    if (!d) return;
    const brief = b.sessions.find((s) => s.id === b.selectedId) || { agent: d.agent, id: d.id, title: d.title, updated_at: d.updated_at };
    const wrap = document.createElement("div");
    wrap.className = "ssh-detail-inner";

    const head = document.createElement("div");
    head.className = "ssh-dhead";
    head.appendChild(buildSessIcon(d.agent || brief.agent, "sess-ico is-lg"));
    const htext = document.createElement("div");
    htext.className = "ssh-dhead-text";
    const htitle = document.createElement("h3");
    htitle.textContent = d.title || brief.title || "(untitled)";
    const hmeta = document.createElement("div");
    hmeta.className = "ssh-dmeta";
    const canResume = RESUMABLE_SESSION_AGENTS.has(String(d.agent || "").toLowerCase()) && !!b.room.local_path;
    const bits = [agentLabel(d.agent), `${d.message_count || brief.message_count || 0} 条消息`];
    const rt = relTime(d.updated_at || brief.updated_at);
    if (rt) bits.push(rt);
    hmeta.textContent = bits.join(" · ");
    htext.append(htitle, hmeta);
    head.appendChild(htext);

    const actions = document.createElement("div");
    actions.className = "ssh-actions";
    if (canResume) {
      const go = document.createElement("button");
      go.type = "button";
      go.className = "ssh-btn is-primary";
      go.textContent = "继续会话 ↗";
      go.title = "在新终端恢复此会话";
      go.addEventListener("click", async () => {
        if (go.disabled) return;
        go.disabled = true;
        go.textContent = "正在打开终端…";
        try {
          await resumeSession(b.room, { agent: d.agent, id: d.id });
        } finally {
          go.disabled = false;
          go.textContent = "继续会话 ↗";
        }
      });
      actions.appendChild(go);
    }
    if (canResume && d.resume_command) {
      const copyCmd = document.createElement("button");
      copyCmd.type = "button";
      copyCmd.className = "ssh-btn";
      copyCmd.innerHTML = `${svgIcon("copy")}<span>复制恢复命令</span>`;
      copyCmd.addEventListener("click", () => copyToClipboard(d.resume_command, "已复制恢复命令"));
      actions.appendChild(copyCmd);
    }
    const copyId = document.createElement("button");
    copyId.type = "button";
    copyId.className = "ssh-btn";
    copyId.innerHTML = `${svgIcon("copy")}<span>复制 ID</span>`;
    copyId.addEventListener("click", () => copyToClipboard(d.id || brief.id, "已复制会话 ID"));
    actions.appendChild(copyId);
    const deleteBtn = document.createElement("button");
    deleteBtn.type = "button";
    deleteBtn.className = "ssh-btn is-danger-ghost";
    deleteBtn.innerHTML = `${svgIcon("trash")}<span>删除</span>`;
    deleteBtn.title = "删除这条本地会话（不可恢复）";
    deleteBtn.addEventListener("click", () => openSessionDeleteConfirm(b, {
      agent: d.agent || brief.agent,
      id: d.id || brief.id,
      title: d.title || brief.title || "(untitled)",
      cwd: d.cwd || b.room.local_path,
    }));
    actions.appendChild(deleteBtn);
    head.appendChild(actions);
    wrap.appendChild(head);

    const metaGrid = document.createElement("div");
    metaGrid.className = "ssh-meta-grid";
    const addMeta = (label, value, mono) => {
      if (!value) return;
      const cell = document.createElement("div");
      cell.className = "ssh-meta-cell";
      const l = document.createElement("span");
      l.className = "ssh-meta-label";
      l.textContent = label;
      const v = document.createElement("span");
      v.className = "ssh-meta-value" + (mono ? " is-mono" : "");
      v.textContent = value;
      v.title = value;
      cell.append(l, v);
      metaGrid.appendChild(cell);
    };
    addMeta("来源", agentLabel(d.agent));
    addMeta("项目目录", d.cwd || b.room.local_path, true);
    addMeta("存储路径", d.storage_path, true);
    addMeta("会话 ID", d.id || brief.id, true);
    wrap.appendChild(metaGrid);

    const transcript = document.createElement("div");
    transcript.className = "ssh-transcript";
    if (d.has_more_older) {
      const olderBtn = document.createElement("button");
      olderBtn.type = "button";
      olderBtn.className = "ssh-older";
      olderBtn.disabled = !!b.loadingOlder;
      olderBtn.textContent = b.loadingOlder ? "正在读取更早消息…" : `↑ 加载更早的 ${SESSION_DETAIL_LIMIT} 条消息`;
      olderBtn.addEventListener("click", () => loadOlderMessages(b));
      transcript.appendChild(olderBtn);
    }
    const msgs = Array.isArray(d.messages) ? d.messages : [];
    if (!msgs.length) {
      const empty = document.createElement("div");
      empty.className = "ssh-transcript-empty";
      empty.textContent = "这条会话没有可展示的正文消息（可能只包含系统上下文或尚未产生回复）。";
      transcript.appendChild(empty);
    } else {
      msgs.forEach((m) => {
        const row = document.createElement("div");
        row.className = "ssh-msg " + (m.role === "user" ? "is-user" : "is-assistant");
        const who = document.createElement("div");
        who.className = "ssh-msg-head";
        const role = document.createElement("span");
        role.className = "ssh-msg-role";
        role.textContent = m.role === "user" ? "你" : agentLabel(d.agent);
        const tm = document.createElement("span");
        tm.className = "ssh-msg-time";
        tm.textContent = m.time ? new Date(m.time).toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "";
        who.append(role, tm);
        const bubble = document.createElement("div");
        bubble.className = "ssh-msg-body";
        bubble.textContent = m.text || "";
        row.append(who, bubble);
        transcript.appendChild(row);
      });
      const note = document.createElement("div");
      note.className = "ssh-truncated";
      note.textContent = d.has_more_older
        ? `已加载最新 ${msgs.length} 条，共 ${d.message_count} 条消息`
        : `已加载全部 ${msgs.length} 条 / 共 ${d.message_count} 条消息`;
      transcript.appendChild(note);
    }
    wrap.appendChild(transcript);
    box.appendChild(wrap);
    const preserve = b.pendingPreserve;
    b.pendingPreserve = null;
    if (msgs.length) {
      requestAnimationFrame(() => {
        if (preserve) transcript.scrollTop = preserve.top + (transcript.scrollHeight - preserve.height);
        else transcript.scrollTop = transcript.scrollHeight;
      });
    }
  }
    async function pickFolder(room) {
    const initial = room.local_path || `D:\\ai\\${room.room}`;
    try {
      return await invoke("pick_folder", { initial });
    } catch (_) {
      return null;
    }
  }

  async function saveProjects() {
    if (!st || !acct || !acct.ok) return;
    const projects = acct.rooms
      .filter((r) => r.enabled && r.local_path)
      .map((r) => ({ room: r.room, path: r.local_path, exists: true }));
    try {
      await invoke("save_binding", {
        payload: {
          node_id: st.node_id || st.hostname || "",
          url: st.url || "",
          pat: "",
          projects,
        },
      });
      toast(st.running ? "已保存 · 重启节点后生效" : "已保存 · 启动节点即可生效");
      await refresh();
    } catch (e) {
      toast("保存失败：" + String(e));
    }
  }

  /* ======================================================== delete project */
  const del = { room: null, step: 1, also: false, busy: false };

  function findRoom(name) {
    return ((acct && acct.rooms) || []).find((r) => r.room === name) || null;
  }

  function openDelete(roomName) {
    del.room = roomName;
    del.step = 1;
    del.also = false;
    del.busy = false;
    el.dmKnow.checked = false;
    el.dmInput.value = "";
    el.dmError.hidden = true;
    el.dmError.textContent = "";
    el.delModal.hidden = false;
    renderDelete();
  }

  function closeDelete() {
    if (del.busy) return;
    el.delModal.hidden = true;
    del.room = null;
  }

  function renderDelete() {
    if (!del.room) return;
    const roomName = del.room;
    const proj = findRoom(roomName);
    const spaceCount = proj && proj.space_count ? proj.space_count : 0;
    const docCount = (proj && proj.document_count) || 0;
    const wsName = (proj && proj.workspace_name) || roomName;
    const spaceLabel = proj && proj.project_spaces && proj.project_spaces.length ? proj.project_spaces.join("、") : wsName;
    const canKnowledge = spaceCount > 0;
    if (!canKnowledge) del.also = false;

    el.dmStep.textContent = `第 ${del.step} / 3 步`;
    el.dmPane1.hidden = del.step !== 1;
    el.dmPane2.hidden = del.step !== 2;
    el.dmPane3.hidden = del.step !== 3;
    el.dmBack.hidden = del.step === 1;
    el.dmClose.disabled = del.busy;
    el.dmCancel.disabled = del.busy;
    el.dmBack.disabled = del.busy;
    el.dmKnow.disabled = !canKnowledge || del.busy;
    el.dmInput.disabled = del.busy;

    if (del.step === 1) {
      el.dmTitle.textContent = `删除项目 #${roomName}？`;
      el.dmDesc1.textContent =
        "将永久删除该项目的作战室消息、文件锁、成员绑定与本机项目映射，删除后无法恢复。";
      el.dmNext.textContent = "继续删除";
      el.dmNext.disabled = del.busy;
    } else if (del.step === 2) {
      el.dmTitle.textContent = "再次确认删除";
      el.dmDesc2.textContent = `即将删除项目 #${roomName}，请再次确认。`;
      el.dmKnowWrap.className = canKnowledge ? "dm-check" : "dm-check is-disabled";
      el.dmKnow.checked = del.also && canKnowledge;
      el.dmKnowText.textContent = canKnowledge
        ? `同时删除知识空间「${spaceLabel}」（${spaceCount} 个空间 · ${docCount} 篇文档，含自动记录子空间）`
        : "同时删除知识空间（未找到该项目的知识空间）";
      el.dmKnowHint.textContent = canKnowledge
        ? "勾选后需在下一步输入完整项目名，才允许删除。"
        : "没有可删除的知识空间，只删除项目本身。";
      el.dmNext.textContent = del.also && canKnowledge ? "下一步：输入项目名确认" : "确认删除";
      el.dmNext.disabled = del.busy;
    } else {
      el.dmTitle.textContent = "输入项目名称以确认";
      el.dmDesc3.textContent = `此操作将永久删除项目 #${roomName} 及知识空间「${spaceLabel}」（${spaceCount} 个空间 · ${docCount} 篇文档），并清空检索索引，不可恢复。请输入完整项目名以确认：`;
      el.dmTarget.textContent = roomName;
      el.dmInput.placeholder = `输入 ${roomName}`;
      el.dmNext.textContent = "永久删除项目与知识空间";
      el.dmNext.disabled = del.busy || el.dmInput.value.trim() !== roomName;
    }
  }

  async function submitDelete() {
    if (!del.room || del.busy) return;
    const roomName = del.room;
    const withKnowledge = del.also;
    del.busy = true;
    el.dmError.hidden = true;
    el.dmNext.textContent = "正在删除…";
    el.dmNext.disabled = true;
    el.dmCancel.disabled = true;
    el.dmBack.disabled = true;
    el.dmClose.disabled = true;
    try {
      const res = await invoke("delete_room", {
        payload: {
          room: roomName,
          delete_knowledge: withKnowledge,
          confirm_name: withKnowledge ? el.dmInput.value.trim() : "",
        },
      });
      del.busy = false;
      el.delModal.hidden = true;
      del.room = null;
      const spaces = (res && res.deleted_spaces) || 0;
      const docs = (res && res.deleted_documents) || 0;
      toast(
        withKnowledge
          ? `已删除项目 #${roomName} 及 ${spaces} 个知识空间（${docs} 篇文档）`
          : `已删除项目 #${roomName}`,
      );
      await loadAccount();
      await refresh();
    } catch (e) {
      del.busy = false;
      el.dmError.textContent = typeof e === "string" ? e : (e && e.message) || String(e);
      el.dmError.hidden = false;
      renderDelete();
    }
  }

  /* ============================================================ cli */
  function renderClis(clis) {
    const list = clis && clis.length ? clis : [{ name: "探测中…", ok: false, note: "" }];
    const key = JSON.stringify(list);
    if (key === sig.clis) return;
    sig.clis = key;
    const okCount = list.filter((c) => c.ok).length;
    el.cliSummary.textContent = list.length > 1 ? `${okCount} / ${list.length} 已就绪` : "";
    el.cliList.textContent = "";
    list.forEach((c) => {
      const li = document.createElement("li");
      li.className = "cli " + (c.ok ? "is-ok" : "is-miss");
      const brand = brandOf(c.name);
      li.style.setProperty("--brand", brand.color);
      const ico = document.createElement("span");
      ico.className = "agent-ico";
      const img = document.createElement("img");
      img.src = "./icons/agents/" + brand.icon + ".svg";
      img.alt = "";
      img.draggable = false;
      if (brand.mono) img.className = "is-mono";
      const stDot = document.createElement("span");
      stDot.className = "st";
      stDot.innerHTML = c.ok ? CHECK_SVG : DASH_SVG;
      ico.append(img, stDot);
      const meta = document.createElement("div");
      meta.className = "meta";
      const strong = document.createElement("strong");
      strong.textContent = c.name;
      const small = document.createElement("small");
      small.textContent = c.note || (c.ok ? "ready" : "未安装");
      small.title = small.textContent;
      meta.append(strong, small);
      li.append(ico, meta);
      el.cliList.appendChild(li);
    });
  }

  /* ============================================================ logs */
  function renderLogs(lines) {
    const tail = lines.slice(-200);
    const joined = tail.join("\n");
    if (joined === sig.logs) return;
    const nearBottom = el.logBox.scrollHeight - el.logBox.scrollTop - el.logBox.clientHeight < 40;
    const first = sig.logs === "";
    sig.logs = joined;
    el.logBox.textContent = "";
    if (!lines.length) {
      const d = document.createElement("span");
      d.className = "empty";
      d.textContent = "（暂无日志）";
      el.logBox.appendChild(d);
    }
    const frag = document.createDocumentFragment();
    const re = /^(\d\d:\d\d:\d\d)\s+(\[[^\]]+\])?\s?([\s\S]*)$/;
    lines.slice(-200).forEach((line) => {
      const span = document.createElement("span");
      span.className = "ln";
      const m = re.exec(line);
      if (!m) {
        span.textContent = line;
      } else {
        const t = document.createElement("span");
        t.className = "t";
        t.textContent = m[1] + "  ";
        span.appendChild(t);
        if (m[2]) {
          const tag = document.createElement("span");
          const raw = m[2];
          tag.className = raw === "[node]" ? "tag-node" : raw === "[relay]" ? "tag-relay" : "tag-err";
          if (raw === "[relay:err]" || /失败|错误|error|Traceback/i.test(line)) span.className = "ln is-err";
          tag.textContent = raw + " ";
          span.appendChild(tag);
        }
        span.appendChild(document.createTextNode(m[3]));
      }
      frag.appendChild(span);
    });
    el.logBox.appendChild(frag);
    el.logHint.textContent = lines.length > tail.length ? `${lines.length} 行 · 显示最近 ${tail.length} 行` : `${lines.length} 行`;
    if (nearBottom || first) el.logBox.scrollTop = el.logBox.scrollHeight;
  }

  /* ============================================================ native workspace (Agent desk + library) */
  const W = {
    main: $("main"),
    viewAgent: $("viewAgent"),
    viewLibrary: $("viewLibrary"),
    chatEmpty: $("chatEmpty"),
    chatThread: $("chatThread"),
    chatTitle: $("chatTitle"),
    chatAvatar: $("chatAvatar"),
    chatDesc: $("chatDesc"),
    chatMeta: $("chatMeta"),
    chatMessages: $("chatMessages"),
    chatInput: $("chatInput"),
    btnChatSend: $("btnChatSend"),
    chatMentionPop: $("chatMentionPop"),
    chatReplyBar: $("chatReplyBar"),
    chatReplyText: $("chatReplyText"),
    btnChatReplyCancel: $("btnChatReplyCancel"),
    chatDigestNote: $("chatDigestNote"),
    chatAnnounce: $("chatAnnounce"),
    chatModelEdit: $("chatModelEdit"),
    btnChatModel: $("btnChatModel"),
    chatPinned: $("chatPinned"),
    btnDigest: $("btnDigest"),
    btnAutoDigest: $("btnAutoDigest"),
    btnChatMembers: $("btnChatMembers"),
    btnChatMentionOnly: $("btnChatMentionOnly"),
    btnChatSearch: $("btnChatSearch"),
    btnChatTasks: $("btnChatTasks"),
    chatTasksPane: $("chatTasksPane"),
    chatMembersPane: $("chatMembersPane"),
    chatSearchBar: $("chatSearchBar"),
    chatSearchInput: $("chatSearchInput"),
    btnChatSearchScope: $("btnChatSearchScope"),
    btnChatSearchGo: $("btnChatSearchGo"),
    btnChatSearchClose: $("btnChatSearchClose"),
    chatSearchPane: $("chatSearchPane"),
    agentCards: $("agentCards"),
    agentScopeTabs: $("agentScopeTabs"),
    sideConversations: $("sideConversations"),
    btnRefreshConvs: $("btnRefreshConvs"),
    btnNewChat: $("btnNewChat"),
    btnLibRefresh: $("btnLibRefresh"),
    libSpaces: $("libSpaces"),
    libSpaceTitle: $("libSpaceTitle"),
    libDocCount: $("libDocCount"),
    libDocs: $("libDocs"),
    libDocSearch: $("libDocSearch"),
    libDocTitle: $("libDocTitle"),
    libDocMeta: $("libDocMeta"),
    libDocBody: $("libDocBody"),
    newChatModal: $("newChatModal"),
    ncClose: $("ncClose"),
    ncCancel: $("ncCancel"),
    ncCreate: $("ncCreate"),
    ncTitle: $("ncTitle"),
    ncAgents: $("ncAgents"),
    ncHint: $("ncHint"),
    btnAgentNew: $("btnAgentNew"),
    agentModal: $("agentModal"),
    agentModalTitle: $("agentModalTitle"),
    agentModalClose: $("agentModalClose"),
    afHandle: $("afHandle"),
    afDisplay: $("afDisplay"),
    afRuntime: $("afRuntime"),
    afVisibility: $("afVisibility"),
    afAvatar: $("afAvatar"),
    afCaps: $("afCaps"),
    afErr: $("afErr"),
    afDisable: $("afDisable"),
    afHint: $("afHint"),
    afCancel: $("afCancel"),
    afSave: $("afSave"),
  };
  const ws = {
    view: "",
    convs: [],
    convLoaded: false,
    convLoading: false,
    convCursor: "",
    convHasMore: false,
    convMoreLoading: false,
    convSeq: 0,
    convQuery: "",
    agentScope: "all",
    agents: [],
    activeConv: null,
    modelEditOpen: "",
    modelDraft: "",
    messages: [],
    messagesConvId: "",
    msgSeq: 0,
    msgHasMore: false,
    msgCursor: "",
    msgOlderLoading: false,
    mentionOnly: false,
    msgCache: new Map(),
    // Windowed renderer for long threads (>= MSG_VLIST_THRESHOLD messages); mirrors the Web virtualizer.
    vlist: { active: false, convId: "", heights: new Map(), items: null, rendered: null, listEl: null, stick: true, scrollRaf: 0 },
    replyTarget: null,
    sending: false,
    digesting: false,
    pollTimer: null,
    sseReady: false,
    // Coalesced SSE-driven refresh (a burst of conversation.message events must not fan out into
    // one list+message reload per event).
    sseRefreshTimer: 0,
    ssePendingMsg: false,
    lib: { loaded: false, spaces: [], spaceId: "", docs: [], docId: "", openDocId: "", query: "" },
    search: { open: false, global: false, q: "", timer: null, seq: 0 },
    tasks: { open: false, status: "", items: [] },
    members: { open: false, invitesLoaded: false, invites: [], joinRequests: [], auditLoaded: false, auditEvents: [], auditHasMore: false, humanQuery: "", humanResults: [], humanBusy: false, humanErr: "", humanTimer: null, qrInviteId: "" },
    features: { conv_tasks: true, conv_search: true, conv_sse: true, conv_rename: true, conv_delete: true, conv_mention_guard: true },
    picked: new Set(),
    agentForm: { open: false, busy: false, editHandle: "" },
  };
  function featureOn(name) { return ws.features[name] !== false; }
  async function loadFeatures() {
    try {
      const res = await studio("GET", "/features");
      const d = (res && res.data) || {};
      Object.keys(ws.features).forEach((k) => { if (typeof d[k] === "boolean") ws.features[k] = d[k]; });
    } catch (_) {
      // Older engine without the snapshot endpoint: keep all features enabled.
    }
    applyFeatureFlags();
  }
  function applyFeatureFlags() {
    if (W.btnChatTasks) W.btnChatTasks.hidden = !featureOn("conv_tasks");
    if (W.btnChatSearch) W.btnChatSearch.hidden = !featureOn("conv_search");
    if (!featureOn("conv_tasks")) closeChatTasks();
    if (!featureOn("conv_search")) closeChatSearch();
    renderSideConvs();
  }

  function escHtml(v) {
    return String(v == null ? "" : v).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }
  function wsErr(e) {
    const raw = e && e.message ? e.message : String(e);
    return raw.replace(/^Error:\s*/, "");
  }
  async function studio(method, path, body) {
    return invoke("studio_api", { method, path, body: body === undefined ? null : body });
  }
  function convTitle(c) {
    if (!c) return "未命名会话";
    if (c.title) return c.title;
    const names = (c.members || []).filter((m) => m.member_type === "agent").map((m) => "@" + m.member_id);
    return names.length ? names.join("、") : "未命名会话";
  }
  function convKindLabel(k) { return k === "dm" ? "单聊" : k === "group" ? "群聊" : "频道"; }
  function fmtTime(s) {
    if (!s) return "";
    const d = new Date(s);
    if (Number.isNaN(d.getTime())) return "";
    const now = new Date();
    const sameDay = d.toDateString() === now.toDateString();
    return sameDay ? d.toTimeString().slice(0, 5) : (d.getMonth() + 1) + "/" + d.getDate();
  }

  function setPrimaryActive(view) {
    const v = view === "node" ? "" : view;
    document.querySelectorAll("#primaryNav a").forEach((a) => a.classList.toggle("is-active", a.dataset.view === v));
    document.querySelectorAll("#railNav button[data-view]").forEach((b) => {
      const on = v ? b.dataset.view === v : b.dataset.view === "node";
      b.classList.toggle("is-on", on);
    });
  }
  function setNodeNavActive(id) {
    document.querySelectorAll("#nav a").forEach((a) => a.classList.toggle("is-active", a.dataset.target === id));
  }

  function sseScheduleRefresh(reloadActiveMsg) {
    if (reloadActiveMsg) ws.ssePendingMsg = true;
    if (ws.sseRefreshTimer) return;
    ws.sseRefreshTimer = setTimeout(() => {
      ws.sseRefreshTimer = 0;
      const needMsg = ws.ssePendingMsg;
      ws.ssePendingMsg = false;
      if (ws.view !== "chat") return;
      void loadConversations(true);
      if (needMsg && ws.activeConv) void loadMessages(ws.activeConv.id, true);
    }, 180);
  }
  async function setupStudioSse() {
    const ev = window.__TAURI__ && window.__TAURI__.event;
    if (!ws.sseReady && ev && ev.listen) {
      try {
        await ev.listen("studio-sse", (msg) => {
          const p = (msg && msg.payload) || {};
          const inner = p.data && typeof p.data === "object" ? p.data : {};
          const name = inner.event || (p.event !== "message" ? p.event : "") || "";
          const d = inner.event ? (inner.data || {}) : (p.data || {});
          if (name === "connected") {
            // Reconnected (or first connect): catch up on anything missed while offline.
            if (ws.view === "chat") {
              void loadConversations(true);
              if (ws.activeConv) void loadMessages(ws.activeConv.id, true);
            }
            return;
          }
          if (name !== "conversation.message" && name !== "conversation.task" && name !== "conversation.updated" && name !== "conversation.deleted" && name !== "war_room.message" && name !== "war_room.people") return;
          if (ws.view !== "chat") return;
          if (name === "conversation.deleted") {
            if (d.conversation_id) {
              ws.msgCache.delete(d.conversation_id);
              // Drop it from the sidebar right away; the tail-merge in loadConversations would otherwise
              // keep the deleted entry until the app restarts.
              ws.convs = ws.convs.filter((c) => c.id !== d.conversation_id);
            }
            if (ws.activeConv && d.conversation_id === ws.activeConv.id) {
              ws.activeConv = null;
              stopPoll();
              closeChatSearch();
              W.chatThread.hidden = true;
              W.chatEmpty.hidden = false;
            }
            void loadConversations(true);
            return;
          }
          if (name === "conversation.updated" && ws.activeConv && d.conversation_id === ws.activeConv.id) {
            if (d.title) ws.activeConv.title = d.title;
            if (typeof d.announcement === "string") ws.activeConv.announcement = d.announcement;
            if (typeof d.description === "string") ws.activeConv.description = d.description;
            if (typeof d.avatar_url === "string") ws.activeConv.avatar_url = d.avatar_url;
            if (typeof d.model === "string") {
              ws.activeConv.model = d.model;
              ws.convs.forEach((x) => { if (x.id === ws.activeConv.id) x.model = d.model; });
            }
            if ("pinned_message_id" in d) { void reloadActiveConvMembers().then(() => renderMessages()); }
            renderChatHeader();
            if (ws.members.open) renderMembersPane();
            void loadConversations(true);
            return;
          }
          sseScheduleRefresh(ws.activeConv && d.conversation_id === ws.activeConv.id);
        });
        ws.sseReady = true;
      } catch (_) {}
    }
    // Each workspace entry re-subscribes with the latest PAT / server URL.
    try { await invoke("studio_sse_start"); } catch (_) {}
  }

  async function openWorkspace(view) {
    ws.view = view;
    if (ui.activeWorkspaceRoom) closeSessionWorkspace();
    W.main.classList.add("ws-mode");
    W.viewAgent.hidden = view !== "chat";
    W.viewLibrary.hidden = view !== "library";
    setPrimaryActive(view);
    if (view === "chat") {
      await loadFeatures();
      if (featureOn("conv_sse")) void setupStudioSse();
      await Promise.all([loadAgents(), loadConversations(true)]);
      if (ws.activeConv && ws.convs.some((c) => c.id === ws.activeConv.id)) {
        await openConversation(ws.activeConv.id, true);
      } else {
        ws.activeConv = null;
        stopPoll();
        W.chatThread.hidden = true;
        W.chatEmpty.hidden = false;
      }
    } else if (view === "library") {
      await loadLibrary();
    }
  }
  function exitWorkspace() {
    if (!ws.view) return;
    ws.view = "";
    W.main.classList.remove("ws-mode");
    W.viewAgent.hidden = true;
    W.viewLibrary.hidden = true;
    stopPoll();
  }

  /* ---- agents ---- */
  async function loadAgents() {
    try {
      const res = await studio("GET", "/agents");
      ws.agents = Array.isArray(res.data) ? res.data : [];
      renderAgentCards();
      renderNewChatAgents();
    } catch (e) {
      W.agentCards.innerHTML = '<div class="ws-error">' + escHtml(wsErr(e)) + "</div>";
    }
  }
  function agentScopeText(a) {
    if (a && a.scope === "mine") return "我的";
    if (a && a.owner_name) return "组织 · " + a.owner_name;
    return "组织共享";
  }
  function renderAgentScopeTabs(all, mine, org) {
    if (!W.agentScopeTabs) return;
    W.agentScopeTabs.innerHTML = "";
    const defs = [["all", "全部", all.length], ["mine", "我的 Agent", mine.length], ["org", "组织内其他 Agent", org.length]];
    defs.forEach(([key, label, n]) => {
      const b = document.createElement("button");
      b.type = "button";
      b.role = "tab";
      b.className = "agent-scope-tab" + (ws.agentScope === key ? " is-on" : "");
      b.setAttribute("aria-selected", ws.agentScope === key ? "true" : "false");
      b.textContent = label + " · " + n;
      b.addEventListener("click", () => {
        ws.agentScope = key;
        renderAgentCards();
      });
      W.agentScopeTabs.appendChild(b);
    });
  }
  function renderAgentCards() {
    W.agentCards.innerHTML = "";
    const all = ws.agents.filter((a) => a && a.handle);
    const mine = all.filter((a) => a.scope === "mine");
    const org = all.filter((a) => a.scope !== "mine");
    if (!["all", "mine", "org"].includes(ws.agentScope)) ws.agentScope = "all";
    renderAgentScopeTabs(all, mine, org);
    if (!all.length) {
      W.agentCards.innerHTML = '<div class="ws-loading">还没有接入 Agent。启动桌面端 Relay 后，自己与组织成员的 Agent 会出现在这里。</div>';
      return;
    }
    const groups = [];
    if (ws.agentScope !== "org") groups.push(["我的 Agent", mine]);
    if (ws.agentScope !== "mine") groups.push(["组织内其他 Agent", org]);
    let shown = 0;
    groups.forEach(([label, items]) => {
      if (!items.length) return;
      const h = document.createElement("div");
      h.className = "agent-group-label";
      h.textContent = label + " · " + items.length;
      W.agentCards.appendChild(h);
      items.forEach((a) => {
        const row = document.createElement("div");
        row.className = "agent-card-row";
        const b = document.createElement("button");
        b.type = "button";
        b.className = "agent-card";
        b.dataset.scope = a.scope || "org";
        const status = (a.runtime_kind || "agent") + (a.online ? " · 在线" : " · 离线");
        b.innerHTML =
          '<span class="agent-avatar">' + escHtml(String(a.handle).slice(0, 2)) + "</span>" +
          '<span class="agent-card-info"><b>' + escHtml(a.display_name || a.handle) + "</b>" +
          '<span><i class="agent-dot' + (a.online ? " on" : "") + '"></i>' + escHtml(status) + "</span>" +
          '<em class="agent-scope-tag">' + escHtml(agentScopeText(a)) + "</em></span>";
        b.addEventListener("click", () => { void startDm(a.handle); });
        row.appendChild(b);
        if (a.scope === "mine" && a.source === "profile") {
          const edit = document.createElement("button");
          edit.type = "button";
          edit.className = "agent-card-edit";
          edit.title = "编辑「" + (a.display_name || a.handle) + "」的档案";
          edit.textContent = "编辑";
          edit.addEventListener("click", () => openAgentForm(a));
          row.appendChild(edit);
        }
        W.agentCards.appendChild(row);
        shown++;
      });
    });
    if (!shown) {
      W.agentCards.innerHTML = '<div class="ws-loading">' +
        (ws.agentScope === "mine" ? "你还没有登记自己的 Agent；切换到「组织内其他 Agent」看看同事的智能体。" : "组织内暂时没有其他成员的 Agent。") +
        "</div>";
    }
  }
  function setAgentFormErr(msg) {
    if (!W.afErr) return;
    W.afErr.hidden = !msg;
    W.afErr.textContent = msg || "";
  }
  function openAgentForm(a) {
    const f = ws.agentForm;
    f.editHandle = a ? String(a.handle || "") : "";
    W.agentModalTitle.textContent = a ? "编辑 Agent 档案" : "登记我的 Agent";
    W.afHandle.value = a ? a.handle : "";
    W.afHandle.disabled = Boolean(a);
    W.afDisplay.value = a ? (a.display_name || "") : "";
    W.afRuntime.value = a && ["cli", "remote", "relay"].includes(a.runtime_kind) ? a.runtime_kind : "cli";
    W.afVisibility.value = a && a.visibility === "private" ? "private" : "workspace";
    W.afAvatar.value = a ? (a.avatar_url || "") : "";
    W.afCaps.value = a ? JSON.stringify(a.capabilities || {}, null, 2) : "{}";
    W.afDisable.hidden = !a;
    W.afHint.textContent = a ? "" : "登记后仅自己可编辑";
    W.afSave.disabled = false;
    W.afSave.textContent = "保存";
    setAgentFormErr("");
    W.agentModal.hidden = false;
    f.open = true;
    setTimeout(() => { if (!a) W.afHandle.focus(); else W.afDisplay.focus(); }, 30);
  }
  function closeAgentForm() {
    if (ws.agentForm.busy) return;
    ws.agentForm.open = false;
    W.agentModal.hidden = true;
  }
  async function submitAgentForm() {
    const f = ws.agentForm;
    if (f.busy) return;
    const handle = W.afHandle.value.trim().replace(/^@/, "").toLowerCase();
    if (!f.editHandle && !/^[a-z0-9][a-z0-9._-]{0,31}$/.test(handle)) {
      setAgentFormErr("标识需为 1–32 位小写字母、数字或 . _ -，且不能以符号开头");
      return;
    }
    let caps = {};
    const rawCaps = W.afCaps.value.trim();
    if (rawCaps) {
      try {
        const parsed = JSON.parse(rawCaps);
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("bad");
        caps = parsed;
      } catch (e) {
        setAgentFormErr("能力配置必须是合法的 JSON 对象");
        return;
      }
    }
    f.busy = true;
    setAgentFormErr("");
    W.afSave.disabled = true;
    W.afSave.textContent = "保存中…";
    try {
      const payload = {
        display_name: W.afDisplay.value.trim(),
        runtime_kind: W.afRuntime.value,
        visibility: W.afVisibility.value,
        avatar_url: W.afAvatar.value.trim(),
        capabilities: caps,
      };
      if (f.editHandle) {
        await studio("PATCH", "/agents/" + encodeURIComponent(f.editHandle), payload);
      } else {
        await studio("POST", "/agents", Object.assign({ handle }, payload));
        ws.picked.add(handle);
        if (ws.agentScope === "org") ws.agentScope = "all";
      }
      f.busy = false;
      f.open = false;
      W.agentModal.hidden = true;
      await loadAgents();
      showWsToast(f.editHandle ? "已更新 @" + f.editHandle : "已登记 @" + handle);
    } catch (e) {
      setAgentFormErr(wsErr(e));
    } finally {
      f.busy = false;
      W.afSave.disabled = false;
      W.afSave.textContent = "保存";
    }
  }
  async function disableAgentProfile(handle) {
    const f = ws.agentForm;
    if (!handle || f.busy) return;
    if (!window.confirm("停用 @" + handle + "？停用后不再出现在 Agent 名册中。")) return;
    f.busy = true;
    setAgentFormErr("");
    try {
      await studio("DELETE", "/agents/" + encodeURIComponent(handle));
      ws.picked.delete(handle);
      f.busy = false;
      f.open = false;
      W.agentModal.hidden = true;
      await loadAgents();
      showWsToast("已停用 @" + handle);
    } catch (e) {
      setAgentFormErr(wsErr(e));
    } finally {
      f.busy = false;
    }
  }
  async function startDm(handle) {
    try {
      const res = await studio("POST", "/conversations", { kind: "dm", members: [{ type: "agent", id: handle }] });
      const id = res && (res.id || (res.conversation && res.conversation.id));
      await loadConversations(true);
      if (id) await openConversation(id);
    } catch (e) { showWsToast(wsErr(e)); }
  }

  /* ---- conversation list (sidebar) ---- */
  async function loadConversations(silent) {
    const firstLoad = !ws.convLoaded && !ws.convs.length;
    if (firstLoad) {
      ws.convLoading = true;
      renderSideConvs();
    }
    const seq = ++ws.convSeq;
    try {
      const res = await studio("GET", "/conversations?limit=30");
      if (ws.convSeq !== seq) return;
      const fresh = Array.isArray(res.data) ? res.data : [];
      const ids = new Set(fresh.map((c) => c.id));
      const tail = ws.convs.filter((c) => !ids.has(c.id));
      ws.convs = [...fresh, ...tail];
      ws.convCursor = res.next_cursor || "";
      ws.convHasMore = !!res.has_more && !!ws.convCursor;
      ws.convLoading = false;
      ws.convLoaded = true;
      renderSideConvs();
    } catch (e) {
      if (ws.convSeq !== seq) return;
      ws.convLoading = false;
      ws.convLoaded = true;
      if (!silent) W.sideConversations.innerHTML = '<div class="side-conv-empty">' + escHtml(wsErr(e)) + "</div>";
      else if (!ws.convs.length) W.sideConversations.innerHTML = '<div class="side-conv-empty">' + escHtml(wsErr(e)) + "</div>";
    }
  }
  async function loadOlderConversations() {
    if (ws.convMoreLoading || !ws.convHasMore || !ws.convCursor) return;
    const seq = ws.convSeq;
    const cursor = ws.convCursor;
    ws.convMoreLoading = true;
    renderSideConvs();
    try {
      const res = await studio("GET", "/conversations?limit=30&cursor=" + encodeURIComponent(cursor));
      if (ws.convSeq !== seq) return;
      const page = Array.isArray(res.data) ? res.data : [];
      const seen = new Set(ws.convs.map((c) => c.id));
      ws.convs = [...ws.convs, ...page.filter((c) => !seen.has(c.id))];
      ws.convCursor = res.next_cursor || "";
      ws.convHasMore = !!res.has_more && !!ws.convCursor;
    } catch (e) {
      showWsToast(wsErr(e));
    } finally {
      ws.convMoreLoading = false;
      if (ws.convSeq === seq) renderSideConvs();
    }
  }
  function renderSideConvs() {
    W.sideConversations.innerHTML = "";
    W.sideConversations.setAttribute("aria-busy", ws.convLoading ? "true" : "false");
    if (ws.convLoading && !ws.convs.length) {
      for (let i = 0; i < 5; i++) {
        const s = document.createElement("div");
        s.className = "side-conv-skel";
        s.innerHTML = '<i style="width:' + (46 + (i * 13) % 28) + '%"></i><i class="short" style="width:' + (58 + (i * 9) % 30) + '%"></i>';
        W.sideConversations.appendChild(s);
      }
      return;
    }
    if (!ws.convs.length) {
      const d = document.createElement("div");
      d.className = "side-conv-empty";
      d.textContent = ws.convQuery ? "没有匹配的会话" : "还没有会话，点上方「新对话」开始";
      W.sideConversations.appendChild(d);
      return;
    }
    const shownConvs = ws.convQuery
      ? ws.convs.filter((c) => ((convTitle(c) || "") + " " + (c.last_message || "") + " " + (c.kind || "")).toLowerCase().includes(ws.convQuery))
      : ws.convs;
    if (!shownConvs.length) {
      const d = document.createElement("div");
      d.className = "side-conv-empty";
      d.textContent = "没有匹配的会话";
      W.sideConversations.appendChild(d);
      return;
    }
    shownConvs.forEach((c) => {
      const b = document.createElement("div");
      b.setAttribute("role", "button");
      b.tabIndex = 0;
      b.className = "side-conv" + (ws.activeConv && ws.activeConv.id === c.id ? " is-active" : "");
      const unread = Number(c.unread || 0);
      const preview = c.last_message || "";
      b.innerHTML =
        '<span class="side-conv-top"><b>' + escHtml(convTitle(c)) + '</b><span class="kind">' + escHtml(convKindLabel(c.kind)) + "</span>" +
        (unread > 0 ? '<span class="unread">' + (unread > 99 ? "99+" : unread) + "</span>" : "") +
        (featureOn("conv_rename") ? '<button type="button" class="side-conv-ren" title="重命名">✎</button>' : "") +
        (featureOn("conv_delete") ? '<button type="button" class="side-conv-del" title="删除会话">×</button>' : "") + "</span>" +
        (preview ? "<small>" + escHtml(String(preview).replace(/\s+/g, " ").slice(0, 60)) + "</small>" : "<small>" + escHtml(fmtTime(c.updated_at || c.last_at)) + "</small>");
      b.addEventListener("click", () => {
        void (async () => {
          if (ws.view !== "chat") {
            ws.activeConv = c;
            await openWorkspace("chat");
          }
          await openConversation(c.id);
        })();
      });
      const renBtn = b.querySelector(".side-conv-ren");
      if (renBtn) renBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        startRenameSideConv(c, b);
      });
      const delBtn = b.querySelector(".side-conv-del");
      if (delBtn) delBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        void deleteSideConv(c);
      });
      W.sideConversations.appendChild(b);
    });
    if (ws.convHasMore) {
      const more = document.createElement("button");
      more.type = "button";
      more.className = "side-conv-more";
      more.disabled = ws.convMoreLoading;
      more.textContent = ws.convMoreLoading ? "加载中…" : "加载更多会话";
      more.addEventListener("click", () => { void loadOlderConversations(); });
      W.sideConversations.appendChild(more);
    }
  }
  async function deleteSideConv(c) {
    if (!featureOn("conv_delete")) return;
    if (!window.confirm("删除会话「" + convTitle(c) + "」？删除后不再显示在列表中。")) return;
    try {
      await studio("DELETE", "/conversations/" + c.id);
    } catch (e) {
      window.alert("删除失败：" + wsErr(e));
      return;
    }
    ws.msgCache.delete(c.id);
    if (ws.activeConv && ws.activeConv.id === c.id) {
      ws.activeConv = null;
      stopPoll();
      closeChatSearch();
      W.chatThread.hidden = true;
      W.chatEmpty.hidden = false;
    }
    ws.convs = ws.convs.filter((x) => x.id !== c.id);
    renderSideConvs();
    void loadConversations(true);
  }
  function startRenameSideConv(c, row) {
    if (!featureOn("conv_rename")) return;
    const titleEl = row.querySelector(".side-conv-top b");
    if (!titleEl) return;
    const inp = document.createElement("input");
    inp.className = "side-conv-ren-input";
    inp.value = c.title || convTitle(c);
    inp.maxLength = 80;
    titleEl.replaceWith(inp);
    inp.focus();
    inp.select();
    let done = false;
    const finish = async (save) => {
      if (done) return;
      done = true;
      const next = inp.value.trim();
      if (!save || !next || next === (c.title || "")) {
        renderSideConvs();
        return;
      }
      try {
        const res = await studio("PATCH", "/conversations/" + c.id, { title: next });
        c.title = (res.data && res.data.title) || next;
        if (ws.activeConv && ws.activeConv.id === c.id) {
          ws.activeConv.title = c.title;
          renderChatHeader();
        }
      } catch (e) {
        window.alert("重命名失败：" + wsErr(e));
      }
      renderSideConvs();
      void loadConversations(true);
    };
    inp.addEventListener("keydown", (e) => {
      if (e.key === "Enter") { e.preventDefault(); void finish(true); }
      else if (e.key === "Escape") { e.preventDefault(); void finish(false); }
    });
    inp.addEventListener("blur", () => { void finish(true); });
    inp.addEventListener("click", (e) => e.stopPropagation());
  }

  /* ---- thread ---- */
  function stopPoll() {
    if (ws.pollTimer) { clearInterval(ws.pollTimer); ws.pollTimer = null; }
  }
  function startPoll() {
    stopPoll();
    // SSE (studio-sse) drives live refresh; keep a slow fallback poll in case the stream drops.
    ws.pollTimer = setInterval(() => {
      if (ws.view !== "chat" || !ws.activeConv || document.hidden) return;
      void loadMessages(ws.activeConv.id, true);
      void loadConversations(true);
    }, featureOn("conv_sse") ? 30000 : 8000);
  }
  const MSG_CACHE_MAX = 8;
  function cacheActiveMessages() {
    if (!ws.messagesConvId || ws.mentionOnly) return;
    ws.msgCache.delete(ws.messagesConvId);
    ws.msgCache.set(ws.messagesConvId, {
      messages: ws.messages.slice(),
      cursor: ws.msgCursor,
      hasMore: ws.msgHasMore,
    });
    while (ws.msgCache.size > MSG_CACHE_MAX) {
      ws.msgCache.delete(ws.msgCache.keys().next().value);
    }
  }
  function restoreCachedMessages(id) {
    const entry = ws.msgCache.get(id);
    if (!entry) return false;
    // Re-insert to keep the most recently used conversation at the end.
    ws.msgCache.delete(id);
    ws.msgCache.set(id, entry);
    ws.messages = entry.messages.slice();
    ws.messagesConvId = id;
    ws.msgCursor = entry.cursor || "";
    ws.msgHasMore = !!entry.hasMore;
    ws.msgOlderLoading = false;
    return true;
  }
  async function openConversation(id, silent) {
    let conv = ws.convs.find((c) => c.id === id) || ws.activeConv;
    ws.activeConv = conv || { id, title: "", kind: "group", members: [] };
    W.chatEmpty.hidden = true;
    W.chatThread.hidden = false;
    W.chatDigestNote.hidden = true;
    ws.mentionOnly = false;
    ws.modelEditOpen = "";
    updateChatMentionButton();
    clearReplyTarget();
    closeChatSearch();
    closeChatTasks();
    closeChatMembers();
    renderChatHeader();
    renderSideConvs();
    const cached = restoreCachedMessages(id);
    if (cached) {
      renderMessages();
      scrollChatToBottom();
    }
    await loadMessages(id, cached || silent);
    startPoll();
    const newest = ws.messages.length ? ws.messages[ws.messages.length - 1].id : "";
    try {
      await studio("POST", "/conversations/" + encodeURIComponent(id) + "/read", newest ? { message_id: newest } : {});
      // Clear the local unread badge right away; otherwise the sidebar keeps showing the old count
      // until the next conversation-list refresh.
      const cur = ws.convs.find((c) => c.id === id);
      if (cur && Number(cur.unread || 0) > 0) {
        cur.unread = 0;
        renderSideConvs();
      }
    } catch (_) {}
    if (!silent) setTimeout(() => W.chatInput.focus(), 30);
  }
  function updateChatMentionButton() {
    if (!W.btnChatMentionOnly) return;
    W.btnChatMentionOnly.textContent = ws.mentionOnly ? "查看全部" : "@我";
    W.btnChatMentionOnly.classList.toggle("strong", !!ws.mentionOnly);
    W.btnChatMentionOnly.title = ws.mentionOnly ? "返回全部消息" : "只看 @我 和 @全体成员 的消息";
  }
  async function toggleChatMentionOnly() {
    const c = ws.activeConv;
    if (!c || ws.msgSeq === undefined) return;
    const id = c.id;
    ws.mentionOnly = !ws.mentionOnly;
    updateChatMentionButton();
    closeChatSearch();
    closeChatTasks();
    clearReplyTarget();
    ws.messages = [];
    ws.messagesConvId = id;
    ws.msgCursor = "";
    ws.msgHasMore = false;
    ws.msgOlderLoading = false;
    if (!ws.mentionOnly) {
      const cached = restoreCachedMessages(id);
      if (cached) {
        renderMessages();
        scrollChatToBottom();
      }
    }
    await loadMessages(id, !ws.mentionOnly && ws.messages.length > 0);
    scrollChatToBottom();
  }
  function renderChatHeader() {
    const c = ws.activeConv;
    if (!c) return;
    updateChatMentionButton();
    W.chatTitle.textContent = convTitle(c);
    if (W.chatAvatar) {
      const av = c.kind === "group" ? String(c.avatar_url || "").trim() : "";
      if (av) { W.chatAvatar.src = av; W.chatAvatar.hidden = false; } else { W.chatAvatar.removeAttribute("src"); W.chatAvatar.hidden = true; }
    }
    if (W.chatDesc) {
      const desc = c.kind === "group" ? String(c.description || "").trim() : "";
      W.chatDesc.textContent = desc;
      W.chatDesc.title = desc;
      W.chatDesc.hidden = !desc;
    }
    const members = (c.members || []).map((m) => (m.member_type === "agent" ? "@" + m.member_id : "我"));
    W.chatMeta.textContent = convKindLabel(c.kind) + (members.length ? " · " + members.join(" ") : "") + (c.project_id ? " · 项目 " + c.project_id : "");
    if (W.btnAutoDigest) {
      const on = c.auto_digest === true;
      W.btnAutoDigest.textContent = "自动沉淀：" + (on ? "开" : "关");
      W.btnAutoDigest.classList.toggle("strong", on);
    }
    if (W.btnChatModel) {
      const mdl = String(c.model || "").trim();
      W.btnChatModel.textContent = mdl ? "模型：" + mdl : "模型：默认";
      W.btnChatModel.classList.toggle("strong", !!mdl || ws.modelEditOpen === c.id);
      W.btnChatModel.title = mdl
        ? "会话默认模型：" + mdl + "（新消息未单独指定模型时自动带上，点击修改或清空）"
        : "会话默认模型：未设置（新消息不自动带模型，点击设置）";
    }
    if (W.chatModelEdit) {
      const editing = ws.modelEditOpen === c.id;
      W.chatModelEdit.hidden = !editing;
      W.chatModelEdit.innerHTML = "";
      if (editing) {
        const tag = document.createElement("b");
        tag.textContent = "默认模型";
        const input = document.createElement("input");
        input.id = "chatModelInput";
        input.className = "chat-model-input";
        input.maxLength = 64;
        input.placeholder = "如 claude-opus-4.5（留空保存即清空，恢复默认）";
        input.value = ws.modelDraft;
        input.addEventListener("input", () => { ws.modelDraft = input.value; });
        input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); void saveChatModel(); } });
        const save = document.createElement("button");
        save.type = "button";
        save.className = "mini strong";
        save.textContent = "保存";
        save.addEventListener("click", () => { void saveChatModel(); });
        const cancel = document.createElement("button");
        cancel.type = "button";
        cancel.className = "mini";
        cancel.textContent = "取消";
        cancel.addEventListener("click", () => { ws.modelEditOpen = ""; renderChatHeader(); });
        W.chatModelEdit.append(tag, input, save, cancel);
      }
    }
    if (W.chatAnnounce) {
      const note = String(c.announcement || "").trim();
      const archived = c.kind === "group" && c.archived === true;
      W.chatAnnounce.innerHTML = "";
      W.chatAnnounce.hidden = !note && !archived;
      if (archived) {
        const tag = document.createElement("b");
        tag.textContent = "已归档";
        const body = document.createElement("span");
        body.className = "chat-announce-body";
        body.textContent = "本群已归档，当前为只读状态，不能发送消息。";
        W.chatAnnounce.appendChild(tag);
        W.chatAnnounce.appendChild(body);
      }
      if (note) {
        const tag = document.createElement("b");
        tag.textContent = "群公告";
        const body = document.createElement("span");
        body.className = "chat-announce-body";
        body.textContent = note;
        W.chatAnnounce.appendChild(tag);
        W.chatAnnounce.appendChild(body);
        if (c.kind === "group" && featureOn("conv_rename")) {
          const edit = document.createElement("button");
          edit.type = "button";
          edit.className = "mini";
          edit.textContent = "编辑";
          edit.addEventListener("click", () => { openChatMembers(); });
          W.chatAnnounce.appendChild(edit);
        }
      }
    }
    if (W.chatPinned) {
      const pid = String(c.pinned_message_id || "");
      const canPin = c.kind !== "group" || c.my_role === "owner" || c.my_role === "admin";
      W.chatPinned.innerHTML = "";
      W.chatPinned.hidden = !pid;
      if (pid) {
        const tag = document.createElement("b");
        tag.textContent = "置顶";
        const body = document.createElement("span");
        body.className = "chat-announce-body chat-pinned-body";
        const from = c.pinned_from === "human" ? "我" : (c.pinned_from ? "@" + c.pinned_from : "");
        body.textContent = (from ? from + "：" : "") + String(c.pinned_body || "已置顶消息");
        body.title = "点击定位到原消息";
        body.addEventListener("click", () => {
          scrollToChatMessage(pid, "is-pinned-flash");
        });
        W.chatPinned.appendChild(tag);
        W.chatPinned.appendChild(body);
        if (canPin) {
          const off = document.createElement("button");
          off.type = "button";
          off.className = "mini";
          off.textContent = "取消置顶";
          off.addEventListener("click", () => { void pinChatMessage(pid, true); });
          W.chatPinned.appendChild(off);
        }
      }
    }
  }
  async function toggleAutoDigest() {
    const c = ws.activeConv;
    if (!c) return;
    const next = c.auto_digest !== true;
    try {
      const res = await studio("PATCH", "/conversations/" + encodeURIComponent(c.id), { auto_digest: next });
      const val = res && res.data && typeof res.data.auto_digest === "boolean" ? res.data.auto_digest : next;
      c.auto_digest = val;
      ws.convs.forEach((x) => { if (x.id === c.id) x.auto_digest = val; });
      renderChatHeader();
      showWsToast(val ? "已开启自动沉淀：结果/决策消息会写入知识库" : "已关闭自动沉淀");
    } catch (e) { showWsToast(wsErr(e)); }
  }
  async function saveChatModel() {
    const c = ws.activeConv;
    if (!c) return;
    const next = String(ws.modelDraft || "").trim();
    try {
      const res = await studio("PATCH", "/conversations/" + encodeURIComponent(c.id), { model: next });
      const val = res && res.data && typeof res.data.model === "string" ? res.data.model : next;
      c.model = val;
      ws.convs.forEach((x) => { if (x.id === c.id) x.model = val; });
      ws.modelEditOpen = "";
      renderChatHeader();
      showWsToast(val ? "会话默认模型已设为 " + val + "：新消息未单独指定模型时自动继承" : "已清除会话默认模型");
    } catch (e) { showWsToast(wsErr(e)); }
  }
  async function loadMessages(id, silent) {
    const seq = ++ws.msgSeq;
    const showSkeleton = ws.messagesConvId !== id;
    if (showSkeleton && ws.activeConv && ws.activeConv.id === id) renderMessageSkeleton();
    try {
      const mentionQuery = ws.mentionOnly ? "&mention=me" : "";
      const res = await studio("GET", "/conversations/" + encodeURIComponent(id) + "/messages?limit=80" + mentionQuery);
      if (!ws.activeConv || ws.activeConv.id !== id) return;
      if (ws.msgSeq !== seq) return;
      W.chatMessages.removeAttribute("aria-busy");
      const rows = Array.isArray(res.data) ? res.data : [];
      const latest = rows.slice().reverse();
      const wasBottom = ws.vlist.active ? ws.vlist.stick : isNearBottom();
      const prevTop = W.chatMessages.scrollTop;
      if (!silent || ws.messagesConvId !== id) {
        ws.messages = latest;
        ws.messagesConvId = id;
        ws.msgHasMore = !!res.has_more;
        ws.msgCursor = res.next_cursor || "";
        ws.msgOlderLoading = false;
        cacheActiveMessages();
        renderMessages({ pinBottom: true });
        scrollChatToBottom();
        return;
      }
      const byId = new Map(ws.messages.map((m) => [m.id, m]));
      let changed = false;
      latest.forEach((m) => {
        const cur = byId.get(m.id);
        if (!cur) {
          ws.messages.push(m);
          byId.set(m.id, m);
          changed = true;
        } else if (JSON.stringify(cur) !== JSON.stringify(m)) {
          Object.assign(cur, m);
          changed = true;
        }
      });
      if (changed) {
        cacheActiveMessages();
        renderMessages({ pinBottom: wasBottom });
        if (!wasBottom && !ws.vlist.active) W.chatMessages.scrollTop = prevTop;
      }
      if (wasBottom) scrollChatToBottom();
    } catch (e) {
      if (!ws.activeConv || ws.activeConv.id !== id || ws.msgSeq !== seq) return;
      if (!silent || ws.messagesConvId !== id) {
        W.chatMessages.removeAttribute("aria-busy");
        W.chatMessages.innerHTML = '<div class="ws-error">' + escHtml(wsErr(e)) + "</div>";
      }
    }
  }
  function renderMessageSkeleton() {
    W.chatMessages.innerHTML = "";
    W.chatMessages.classList.remove("is-virtual");
    ws.vlist.active = false;
    ws.vlist.listEl = null;
    ws.vlist.rendered = null;
    W.chatMessages.setAttribute("aria-busy", "true");
    const wrap = document.createElement("div");
    wrap.className = "chat-skel";
    for (let i = 0; i < 4; i++) {
      const row = document.createElement("div");
      row.className = "chat-msg-skel" + (i % 2 ? " is-mine" : "");
      row.innerHTML = '<i class="chat-skel-av"></i><div class="chat-skel-bubble"><i style="width:' + (62 + (i * 7) % 24) + '%"></i><i class="short" style="width:' + (38 + (i * 11) % 26) + '%"></i></div>';
      wrap.appendChild(row);
    }
    W.chatMessages.appendChild(wrap);
  }
  async function loadOlderChatMessages() {
    const c = ws.activeConv;
    if (!c || ws.msgOlderLoading || !ws.msgHasMore || !ws.msgCursor) return;
    const id = c.id;
    ws.msgOlderLoading = true;
    const el = W.chatMessages;
    const btn = el.querySelector(".chat-older");
    if (btn) { btn.disabled = true; btn.textContent = "加载中…"; }
    const prevHeight = el.scrollHeight;
    const prevTop = el.scrollTop;
    // Anchor on the message currently at the top of the viewport; after prepending older rows that
    // same message must stay under the user's eyes (both when already virtual and when this page
    // pushes the list over MSG_VLIST_THRESHOLD for the first time).
    let anchorId = "";
    let anchorTop = 0;
    {
      const boxTop = el.getBoundingClientRect().top;
      const rows = el.querySelectorAll(".chat-msg[data-msg-id]");
      for (const r of rows) {
        const rc = r.getBoundingClientRect();
        if (rc.bottom > boxTop + 2) { anchorId = String(r.dataset.msgId || ""); anchorTop = rc.top - boxTop; break; }
      }
    }
    try {
      const mentionQuery = ws.mentionOnly ? "&mention=me" : "";
      const res = await studio("GET", "/conversations/" + encodeURIComponent(id) + "/messages?limit=50&before=" + encodeURIComponent(ws.msgCursor) + mentionQuery);
      if (!ws.activeConv || ws.activeConv.id !== id) return;
      const older = (Array.isArray(res.data) ? res.data : []).slice().reverse();
      const seen = new Set(ws.messages.map((m) => m.id));
      const add = older.filter((m) => !seen.has(m.id));
      if (add.length) ws.messages = [...add, ...ws.messages];
      ws.msgHasMore = !!res.has_more;
      ws.msgCursor = res.next_cursor || "";
    } catch (e) {
      showWsToast(wsErr(e));
    } finally {
      ws.msgOlderLoading = false;
      if (ws.activeConv && ws.activeConv.id === id) {
        cacheActiveMessages();
        if (ws.vlist.active || ws.messages.length >= MSG_VLIST_THRESHOLD) {
          // Virtual (or just crossed the threshold): render anchored on the message that was at the
          // top of the viewport before the prepend, so the rows we added do not shift what the user sees.
          renderMessages({ pinBottom: false, anchorKey: anchorId, anchorTop: anchorTop });
        } else {
          renderMessages();
          requestAnimationFrame(() => { el.scrollTop = prevTop + (el.scrollHeight - prevHeight); });
        }
      }
    }
  }
  function isNearBottom() {
    const elx = W.chatMessages;
    return elx.scrollHeight - elx.scrollTop - elx.clientHeight < 80;
  }
  function chatAuthorLabel(author) {
    return author === "human" ? "我" : "@" + (author || "agent");
  }
  function clearReplyTarget() {
    ws.replyTarget = null;
    if (W.chatReplyBar) W.chatReplyBar.hidden = true;
    if (W.chatReplyText) W.chatReplyText.textContent = "";
  }
  function beginReply(m) {
    if (!m || !m.id) return;
    ws.replyTarget = { id: m.id, author: chatAuthorLabel(m.from_agent), body: String(m.body || "").replace(/\s+/g, " ").slice(0, 120) };
    if (W.chatReplyText) {
      W.chatReplyText.innerHTML = "";
      const label = document.createElement("span");
      label.textContent = "回复 ";
      const b = document.createElement("b");
      b.textContent = ws.replyTarget.author;
      label.appendChild(b);
      label.appendChild(document.createTextNode("：" + (ws.replyTarget.body || "（无正文）")));
      W.chatReplyText.appendChild(label);
    }
    if (W.chatReplyBar) W.chatReplyBar.hidden = false;
    if (W.chatInput) W.chatInput.focus();
  }
  function scrollToChatMessage(id, extraClass, silent) {
    const targetId = String(id || "").replace(/"/g, "");
    const flash = extraClass || "is-quote-hit";
    const mark = (node) => {
      node.classList.add(flash);
      setTimeout(() => node.classList.remove(flash), 1800);
    };
    const st = ws.vlist;
    if (!st.active) {
      const target = W.chatMessages && W.chatMessages.querySelector('[data-msg-id="' + targetId + '"]');
      if (!target) { if (!silent) showWsToast("原消息不在当前已加载的消息中"); return; }
      target.scrollIntoView({ block: "center", behavior: "smooth" });
      mark(target);
      return;
    }
    const items = st.items || [];
    const idx = vlistIndexOfMessage(items, targetId);
    if (idx < 0) { if (!silent) showWsToast("原消息不在当前已加载的消息中"); return; }
    const el = W.chatMessages;
    const offs = vlistCompute(items);
    st.stick = false;
    el.scrollTop = Math.max(0, (offs[idx] || 0) - Math.round((el.clientHeight || 640) / 2));
    // The scroll handler mounts the rows around the target; once mounted, center it and flash.
    // Centering can shift the mounted window by one row (which rebuilds the row DOM), so wait a
    // couple of frames and re-query before marking the highlight.
    let tries = 0;
    const tick = () => {
      if (!ws.vlist.active || ws.vlist.convId !== st.convId) return;
      const target = el.querySelector('[data-msg-id="' + targetId + '"]');
      if (!target) {
        if (tries++ < 40) requestAnimationFrame(tick);
        return;
      }
      const box = el.getBoundingClientRect();
      const rect = target.getBoundingClientRect();
      const delta = (rect.top + rect.height / 2) - (box.top + box.height / 2);
      if (Math.abs(delta) > 4 && tries++ < 8) {
        el.scrollTop += delta;
        requestAnimationFrame(() => requestAnimationFrame(tick));
        return;
      }
      mark(target);
    };
    requestAnimationFrame(tick);
  }
  // ---- Long message list virtualization (>= MSG_VLIST_THRESHOLD messages) ----
  // Desktop counterpart of the Web chat virtualizer (site/features/islands/chat/index.tsx):
  // only the rows around the viewport exist in the DOM; measured heights feed a running offset
  // table so the scrollbar still represents the whole conversation.
  const MSG_VLIST_THRESHOLD = 120;
  const MSG_VROW_EST = 86;
  const MSG_VOLDER_EST = 46;
  const MSG_VOVERSCAN_PX = 700;
  function vlistKeyAt(items, i) {
    const it = items && items[i];
    if (!it) return "";
    return it.kind === "older" ? "__older__" : String(it.m.id || ("idx-" + i));
  }
  function vlistIndexOfKey(items, key) {
    if (!items || !key) return -1;
    for (let i = 0; i < items.length; i++) if (vlistKeyAt(items, i) === key) return i;
    return -1;
  }
  function vlistIndexOfMessage(items, msgId) {
    if (!items || !msgId) return -1;
    for (let i = 0; i < items.length; i++) {
      const it = items[i];
      if (it.kind === "msg" && String(it.m.id) === String(msgId)) return i;
    }
    return -1;
  }
  function vlistCompute(items) {
    const offs = new Array(items.length + 1);
    const heights = ws.vlist.heights;
    let y = 0;
    for (let i = 0; i < items.length; i++) {
      offs[i] = y;
      const it = items[i];
      const cached = heights.get(vlistKeyAt(items, i));
      y += cached > 0 ? cached : (it.kind === "older" ? MSG_VOLDER_EST : MSG_VROW_EST);
    }
    offs[items.length] = y;
    return offs;
  }
  function vlistIndexAt(offs, y) {
    const last = Math.max(0, offs.length - 2);
    let lo = 0;
    let hi = last;
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1;
      if (offs[mid] <= y) lo = mid; else hi = mid - 1;
    }
    return lo;
  }
  function vlistBuildRow(items, i) {
    const it = items[i];
    const row = document.createElement("div");
    row.className = "chat-vrow";
    row.dataset.idx = String(i);
    row.dataset.key = vlistKeyAt(items, i);
    row.appendChild(it.kind === "older" ? buildOlderChatButton() : buildChatMessageRow(it.m));
    return row;
  }
  function vlistApplyGeometry() {
    const st = ws.vlist;
    if (!st.listEl || !st.items) return;
    const offs = vlistCompute(st.items);
    st.listEl.style.height = (offs[st.items.length] || 0) + "px";
    st.listEl.querySelectorAll(".chat-vrow").forEach((row) => {
      const i = Number(row.dataset.idx);
      if (i >= 0 && i < st.items.length) row.style.transform = "translateY(" + (offs[i] || 0) + "px)";
    });
  }
  function vlistMeasure() {
    const st = ws.vlist;
    if (!st.listEl) return false;
    let changed = false;
    st.listEl.querySelectorAll(".chat-vrow").forEach((row) => {
      const key = row.dataset.key;
      const h = Math.round(row.getBoundingClientRect().height * 10) / 10;
      if (!(h > 0)) return;
      const old = st.heights.get(key);
      if (!(old > 0) || Math.abs(old - h) > 0.5) { st.heights.set(key, h); changed = true; }
    });
    return changed;
  }
  function vlistPadTop() {
    // Rows sit inside .chat-messages' padding box, so document offsets are padding-top + row offset.
    const v = parseFloat(getComputedStyle(W.chatMessages).paddingTop);
    return isFinite(v) ? v : 0;
  }
  function vlistRender(pinBottom, anchorKey, anchorTop) {
    const st = ws.vlist;
    const el = W.chatMessages;
    const items = st.items;
    const viewH = () => el.clientHeight || 640;
    st.listEl = document.createElement("div");
    st.listEl.className = "chat-vlist";
    el.appendChild(st.listEl);
    st.rendered = null;
    // Rebuilding rows (innerHTML="") collapses scrollHeight, which resets el.scrollTop to 0. Keep the
    // wanted scroll offset in a local and assign it once the rows + offsets are in place again.
    let offs = vlistCompute(items);
    let wantTop = 0;
    if (pinBottom) {
      wantTop = Math.max(0, offs[items.length] - viewH());
    } else if (anchorKey) {
      const ai = vlistIndexOfKey(items, anchorKey);
      if (ai >= 0) wantTop = Math.max(0, offs[ai] + vlistPadTop() - anchorTop);
    } else {
      wantTop = el.scrollTop;
    }
    for (let guard = 0; guard < 6; guard++) {
      offs = vlistCompute(items);
      const start = Math.max(0, vlistIndexAt(offs, wantTop - MSG_VOVERSCAN_PX));
      const end = Math.max(start + 1, Math.min(items.length, vlistIndexAt(offs, wantTop + viewH() + MSG_VOVERSCAN_PX) + 1));
      if (st.rendered && st.rendered[0] === start && st.rendered[1] === end) break;
      // Height corrections while re-windowing must not move the row the user is reading.
      const keepIdx = !pinBottom && st.rendered ? vlistIndexAt(offs, wantTop) : -1;
      const keepRow = keepIdx >= 0 ? st.listEl.querySelector('.chat-vrow[data-idx="' + keepIdx + '"]') : null;
      const keepTop = keepRow ? keepRow.getBoundingClientRect().top - el.getBoundingClientRect().top : 0;
      st.listEl.innerHTML = "";
      for (let i = start; i < end; i++) st.listEl.appendChild(vlistBuildRow(items, i));
      st.rendered = [start, end];
      vlistApplyGeometry();
      if (vlistMeasure()) vlistApplyGeometry();
      if (pinBottom) {
        wantTop = Math.max(0, vlistCompute(items)[items.length] - viewH());
      } else if (keepRow) {
        const after = st.listEl.querySelector('.chat-vrow[data-idx="' + keepIdx + '"]');
        if (after) wantTop += (after.getBoundingClientRect().top - el.getBoundingClientRect().top) - keepTop;
      }
    }
    el.scrollTop = Math.max(0, wantTop);
    if (!pinBottom && anchorKey) {
      // Heights measured during the loop can shift the anchor row; snap it back to anchorTop using
      // the latest offset table so the prepended / refreshed content never moves the reading position.
      const ai2 = vlistIndexOfKey(items, anchorKey);
      if (ai2 >= 0) el.scrollTop = Math.max(0, vlistCompute(items)[ai2] + vlistPadTop() - anchorTop);
    }
    st.stick = pinBottom;
  }
  function vlistOnScroll() {
    const st = ws.vlist;
    if (!st.active || !st.listEl || !st.items) return;
    const el = W.chatMessages;
    st.stick = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
    if (st.scrollRaf) return;
    st.scrollRaf = requestAnimationFrame(() => {
      st.scrollRaf = 0;
      if (!st.active || !st.listEl || !st.items) return;
      const savedTop = el.scrollTop;
      const offs = vlistCompute(st.items);
      const viewH = el.clientHeight || 640;
      const start = Math.max(0, vlistIndexAt(offs, savedTop - MSG_VOVERSCAN_PX));
      const end = Math.max(start + 1, Math.min(st.items.length, vlistIndexAt(offs, savedTop + viewH + MSG_VOVERSCAN_PX) + 1));
      if (st.rendered && st.rendered[0] === start && st.rendered[1] === end) return;
      const keepIdx = vlistIndexAt(offs, savedTop);
      const keepRow = st.listEl.querySelector('.chat-vrow[data-idx="' + keepIdx + '"]');
      const keepTop = keepRow ? keepRow.getBoundingClientRect().top - el.getBoundingClientRect().top : 0;
      st.listEl.innerHTML = "";
      for (let i = start; i < end; i++) st.listEl.appendChild(vlistBuildRow(st.items, i));
      st.rendered = [start, end];
      vlistApplyGeometry();
      let top = savedTop;
      if (vlistMeasure()) {
        vlistApplyGeometry();
        if (keepRow) {
          const after = st.listEl.querySelector('.chat-vrow[data-idx="' + keepIdx + '"]');
          if (after) top += (after.getBoundingClientRect().top - el.getBoundingClientRect().top) - keepTop;
        }
      }
      el.scrollTop = Math.max(0, top);
    });
  }
  function scrollChatToBottom() {
    const el = W.chatMessages;
    ws.vlist.stick = true;
    // Content-visibility rows / virtual rows settle their heights over a frame or two, so pin to the
    // bottom for a few frames instead of a single assignment (scroll anchoring is disabled in CSS).
    let frames = ws.vlist.active ? 6 : 3;
    const step = () => {
      if (!ws.activeConv) return;
      el.scrollTop = el.scrollHeight;
      if (--frames > 0) requestAnimationFrame(step);
    };
    step();
  }
  function escapeChatMentionPattern(value) {
    return String(value).replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  }
  function appendChatBody(bubble, body) {
    const members = ws.activeConv && Array.isArray(ws.activeConv.members) ? ws.activeConv.members : [];
    const names = [...new Set(members
      .filter((m) => m.member_type === "human")
      .map((m) => String(m.display_name || "").trim())
      .filter(Boolean))]
      .sort((a, b) => b.length - a.length)
      .map(escapeChatMentionPattern);
    const nameAlternatives = names.length ? "|" + names.join("|") : "";
    const regex = new RegExp(
      "(?<![\\p{L}\\p{N}])@(?:[A-Za-z0-9_.-]+|全体成员|所有人|all" + nameAlternatives + ")(?![\\p{L}\\p{N}])",
      "giu",
    );
    let last = 0;
    let match;
    while ((match = regex.exec(body)) !== null) {
      if (match.index > last) bubble.appendChild(document.createTextNode(body.slice(last, match.index)));
      const mention = document.createElement("span");
      mention.className = "chat-mention-text";
      mention.textContent = match[0];
      bubble.appendChild(mention);
      last = match.index + match[0].length;
      if (match[0].length === 0) regex.lastIndex += 1;
    }
    if (last < body.length) bubble.appendChild(document.createTextNode(body.slice(last)));
  }
  function renderMessages(opts) {
    const o = opts || {};
    const st = ws.vlist;
    const el = W.chatMessages;
    const convId = ws.activeConv ? ws.activeConv.id : "";
    if (st.convId !== convId) {
      st.convId = convId;
      st.heights = new Map();
      st.stick = true;
      st.active = false;
      st.items = null;
      st.rendered = null;
      st.listEl = null;
    }
    const wasNearBottom = st.active ? st.stick : isNearBottom();
    // Remember which message sits at the top of the viewport so re-renders (new message while
    // scrolled up, retract, pin…) keep the reading position instead of jumping.
    let anchorKey = o.anchorKey || "";
    let anchorTop = typeof o.anchorTop === "number" ? o.anchorTop : 0;
    if (!wasNearBottom && !anchorKey) {
      const boxTop = el.getBoundingClientRect().top;
      const rows = el.querySelectorAll(".chat-msg[data-msg-id]");
      for (const r of rows) {
        const rc = r.getBoundingClientRect();
        if (rc.bottom > boxTop + 2) { anchorKey = String(r.dataset.msgId || ""); anchorTop = rc.top - boxTop; break; }
      }
    }
    el.innerHTML = "";
    el.classList.remove("is-virtual");
    el.removeAttribute("aria-busy");
    st.listEl = null;
    st.rendered = null;
    if (!ws.messages.length) {
      st.active = false;
      st.items = null;
      const d = document.createElement("div");
      d.className = "chat-empty-thread";
      d.textContent = ws.mentionOnly
        ? "还没有 @你 或 @全体成员 的消息。"
        : "还没有消息。在下方输入 @Agent 派任务，或不 @ 直接广播给全员。";
      el.appendChild(d);
      return;
    }
    const items = [];
    if (ws.msgHasMore || ws.msgOlderLoading) items.push({ kind: "older" });
    ws.messages.forEach((m) => items.push({ kind: "msg", m }));
    const useVirtual = ws.messages.length >= MSG_VLIST_THRESHOLD;
    st.active = useVirtual;
    st.items = items;
    if (!useVirtual) {
      for (const it of items) el.appendChild(it.kind === "older" ? buildOlderChatButton() : buildChatMessageRow(it.m));
      return;
    }
    el.classList.add("is-virtual");
    const pinBottom = typeof o.pinBottom === "boolean" ? o.pinBottom : wasNearBottom;
    vlistRender(pinBottom, anchorKey, anchorTop);
  }
  function buildOlderChatButton() {
    const olderBtn = document.createElement("button");
    olderBtn.type = "button";
    olderBtn.className = "chat-older";
    olderBtn.disabled = ws.msgOlderLoading;
    olderBtn.textContent = ws.msgOlderLoading ? "加载中…" : "↑ 加载更早的消息";
    olderBtn.addEventListener("click", () => { void loadOlderChatMessages(); });
    return olderBtn;
  }
  function buildChatMessageRow(m) {
    const mine = m.from_agent === "human";
      const retracted = m.retracted === true;
      const row = document.createElement("div");
      row.className = "chat-msg" + (mine ? " is-mine" : "") + (retracted ? " is-retracted" : "");
      if (m.id) row.dataset.msgId = m.id;
      const who = mine ? "我" : (m.from_agent || "agent");
      const to = Array.isArray(m.to_agents) && m.to_agents.length ? m.to_agents.map((a) => "@" + a).join(" ") : (m.to_agent ? "@" + m.to_agent : "广播");
      const meta = document.createElement("div");
      meta.className = "chat-msg-meta";
      meta.textContent = who + " → " + to + " · " + fmtTime(m.at || m.created_at) + (m.kind && m.kind !== "chat" ? " · " + m.kind : "") + (retracted ? " · 已撤回" : "");
      if (!retracted && m.id) {
        const replyBtn = document.createElement("button");
        replyBtn.type = "button";
        replyBtn.className = "chat-retract-btn chat-reply-btn";
        replyBtn.textContent = "回复";
        replyBtn.addEventListener("click", () => beginReply(m));
        meta.appendChild(replyBtn);
      }
      if (mine && !retracted && m.id) {
        const retractBtn = document.createElement("button");
        retractBtn.type = "button";
        retractBtn.className = "chat-retract-btn";
        retractBtn.textContent = "撤回";
        retractBtn.addEventListener("click", () => { void retractChatMessage(m.id); });
        meta.appendChild(retractBtn);
      }
      if (!retracted && m.id && (ws.activeConv.kind !== "group" || ws.activeConv.my_role === "owner" || ws.activeConv.my_role === "admin")) {
        const isPinned = String(ws.activeConv.pinned_message_id || "") === String(m.id);
        const pinBtn = document.createElement("button");
        pinBtn.type = "button";
        pinBtn.className = "chat-retract-btn chat-pin-btn";
        pinBtn.textContent = isPinned ? "取消置顶" : "置顶";
        pinBtn.addEventListener("click", () => { void pinChatMessage(m.id, isPinned); });
        meta.appendChild(pinBtn);
      }
      const bubble = document.createElement("div");
      const isTask = !retracted && (m.kind === "dispatch" || m.kind === "handoff" || m.kind === "question" || m.kind === "result");
      bubble.className = "chat-bubble" + (isTask ? " is-task" : "") + (retracted ? " is-retracted" : "");
      if (retracted) {
        bubble.textContent = "此消息已撤回";
      } else {
        appendChatBody(bubble, String(m.body || ""));
      }
      const wrap = document.createElement("div");
      wrap.className = "bubble-wrap";
      wrap.appendChild(meta);
      if (!retracted && m.reply_to_id) {
        const orig = ws.messages.find((x) => x.id === m.reply_to_id);
        const quote = document.createElement(orig ? "button" : "div");
        if (orig) {
          quote.type = "button";
          quote.title = "点击跳转到原消息";
          quote.addEventListener("click", () => scrollToChatMessage(orig.id));
        }
        quote.className = "chat-quote" + (orig ? "" : " is-missing");
        const qAuthor = document.createElement("span");
        qAuthor.className = "chat-quote-author";
        qAuthor.textContent = orig ? chatAuthorLabel(orig.from_agent) : "引用";
        const qText = document.createElement("span");
        qText.className = "chat-quote-text";
        qText.textContent = orig
          ? (orig.retracted ? "此消息已撤回" : String(orig.body || "").replace(/\s+/g, " ").slice(0, 120))
          : "原消息不在当前已加载的消息中";
        quote.appendChild(qAuthor);
        quote.appendChild(qText);
        wrap.appendChild(quote);
      }
      wrap.appendChild(bubble);
      const cites = document.createElement("div");
      cites.className = "chat-cites";
      const addCiteRow = (label, items) => {
        if (!Array.isArray(items) || !items.length) return;
        const line = document.createElement("div");
        line.className = "chat-cite-row";
        const tag = document.createElement("span");
        tag.className = "chat-cite-label";
        tag.textContent = label;
        line.appendChild(tag);
        items.forEach((item) => {
          const chip = document.createElement("span");
          chip.className = "chat-cite-item";
          chip.textContent = item;
          chip.title = item;
          line.appendChild(chip);
        });
        cites.appendChild(line);
      };
      if (!retracted) {
        addCiteRow("引用", m.references);
        addCiteRow("来源", m.sources);
      }
      if (cites.childElementCount) wrap.appendChild(cites);
      if (isTask) {
        const status = String(m.status || "open").toLowerCase();
        const foot = document.createElement("div");
        foot.className = "chat-task-foot is-" + status;
        const badge = document.createElement("span");
        badge.className = "chat-task-status";
        badge.textContent = status === "done" ? "已完成" : status === "claimed" ? "处理中" : "待认领";
        foot.appendChild(badge);
        if (m.kind !== "result") {
          const actions = document.createElement("span");
          actions.className = "chat-task-actions";
          const addBtn = (label, action) => {
            const b = document.createElement("button");
            b.type = "button";
            b.textContent = label;
            b.addEventListener("click", () => { void doTaskAction(m.id, action); });
            actions.appendChild(b);
          };
          if (status === "open") addBtn("认领", "claim");
          if (status !== "done") addBtn("完成", "complete");
          if (status !== "open") addBtn("重试", "retry");
          foot.appendChild(actions);
        }
        wrap.appendChild(foot);
      }
      if (!mine) {
        const av = document.createElement("span");
        av.className = "agent-avatar";
        av.textContent = String(who).slice(0, 2);
        row.appendChild(av);
      }
      row.appendChild(wrap);
      return row;
  }
  async function pinChatMessage(messageID, unpin) {
    const c = ws.activeConv;
    if (!c || !messageID) return;
    try {
      if (unpin) {
        await studio("DELETE", "/conversations/" + encodeURIComponent(c.id) + "/messages/" + encodeURIComponent(messageID) + "/pin");
      } else {
        await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/messages/" + encodeURIComponent(messageID) + "/pin", {});
      }
      await reloadActiveConvMembers();
      renderMessages();
      showWsToast(unpin ? "已取消置顶" : "已置顶消息");
    } catch (e) { showWsToast(wsErr(e)); }
  }
  async function retractChatMessage(messageID) {
    const c = ws.activeConv;
    if (!c || !messageID) return;
    if (!confirm("撤回这条消息？撤回后会话中仅显示「此消息已撤回」。")) return;
    try {
      await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/messages/" + encodeURIComponent(messageID) + "/retract", {});
      await loadMessages(c.id, true);
      if (ws.tasks.open) await loadTasks();
      await loadConversations(true);
      showWsToast("消息已撤回");
    } catch (e) { showWsToast(wsErr(e)); }
  }
  async function doTaskAction(messageID, action) {
    if (!ws.activeConv || !messageID) return;
    const id = ws.activeConv.id;
    try {
      await studio("POST", "/conversations/" + encodeURIComponent(id) + "/messages/" + encodeURIComponent(messageID) + "/" + action, {});
      await loadMessages(id, true);
      if (ws.tasks.open) await loadTasks();
      await loadConversations(true);
    } catch (e) {
      showWsToast(wsErr(e));
    }
  }
  /* ---- tasks view ---- */
  function closeChatTasks() {
    ws.tasks.open = false;
    if (W.chatTasksPane) {
      W.chatTasksPane.hidden = true;
      W.chatTasksPane.innerHTML = "";
    }
    if (W.chatMessages) W.chatMessages.hidden = false;
  }
  function renderTasksPane() {
    const pane = W.chatTasksPane;
    if (!pane) return;
    pane.innerHTML = "";
    const bar = document.createElement("div");
    bar.className = "chat-task-tabs";
    [["", "全部"], ["open", "待认领"], ["claimed", "处理中"], ["done", "已完成"]].forEach(([val, label]) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "mini" + (ws.tasks.status === val ? " strong" : "");
      b.textContent = label;
      b.addEventListener("click", () => { ws.tasks.status = val; void loadTasks(); });
      bar.appendChild(b);
    });
    const close = document.createElement("button");
    close.type = "button";
    close.className = "mini";
    close.textContent = "关闭";
    close.addEventListener("click", () => { closeChatTasks(); });
    bar.appendChild(close);
    pane.appendChild(bar);
    if (!ws.tasks.items.length) {
      const empty = document.createElement("div");
      empty.className = "chat-search-empty";
      empty.textContent = "当前筛选下没有任务卡片（dispatch / handoff / question）。";
      pane.appendChild(empty);
      return;
    }
    ws.tasks.items.forEach((m) => {
      const card = document.createElement("div");
      card.className = "chat-task-card";
      const meta = document.createElement("div");
      meta.className = "chat-msg-meta";
      const to = Array.isArray(m.to_agents) && m.to_agents.length ? m.to_agents.map((a) => "@" + a).join(" ") : (m.to_agent ? "@" + m.to_agent : "广播");
      meta.textContent = (m.from_agent || "agent") + " → " + to + " · " + fmtTime(m.at || m.created_at) + " · " + (m.kind || "task");
      const body = document.createElement("div");
      body.className = "chat-task-body";
      body.textContent = m.body || "";
      const status = String(m.status || "open").toLowerCase();
      const foot = document.createElement("div");
      foot.className = "chat-task-foot is-" + status;
      const badge = document.createElement("span");
      badge.className = "chat-task-status";
      badge.textContent = status === "done" ? "已完成" : status === "claimed" ? "处理中" : "待认领";
      foot.appendChild(badge);
      const actions = document.createElement("span");
      actions.className = "chat-task-actions";
      const addBtn = (label, action) => {
        const b = document.createElement("button");
        b.type = "button";
        b.textContent = label;
        b.addEventListener("click", () => { void doTaskAction(m.id, action); });
        actions.appendChild(b);
      };
      if (status === "open") addBtn("认领", "claim");
      if (status !== "done") addBtn("完成", "complete");
      if (status !== "open") addBtn("重试", "retry");
      foot.appendChild(actions);
      card.appendChild(meta);
      card.appendChild(body);
      card.appendChild(foot);
      pane.appendChild(card);
    });
  }
  async function loadTasks() {
    if (!ws.activeConv || !W.chatTasksPane) return;
    const id = ws.activeConv.id;
    W.chatTasksPane.innerHTML = '<div class="chat-search-empty">加载任务中…</div>';
    try {
      const qs = ws.tasks.status ? "?status=" + encodeURIComponent(ws.tasks.status) : "";
      const res = await studio("GET", "/conversations/" + encodeURIComponent(id) + "/tasks" + qs);
      if (!ws.activeConv || ws.activeConv.id !== id || !ws.tasks.open) return;
      ws.tasks.items = Array.isArray(res.data) ? res.data : (Array.isArray(res.tasks) ? res.tasks : []);
      renderTasksPane();
    } catch (e) {
      W.chatTasksPane.innerHTML = '<div class="ws-error">' + escHtml(wsErr(e)) + "</div>";
    }
  }
  function openChatTasks() {
    if (!featureOn("conv_tasks")) return;
    if (!ws.activeConv || !W.chatTasksPane) return;
    if (ws.search.open) closeChatSearch();
    if (ws.members.open) closeChatMembers();
    ws.tasks.open = true;
    W.chatMessages.hidden = true;
    W.chatTasksPane.hidden = false;
    void loadTasks();
  }
  /* ---- group management (members / rename) ---- */
  function closeChatMembers() {
    ws.members.open = false;
    ws.members.busy = false;
    ws.members.qrInviteId = "";
    if (W.chatMembersPane) {
      W.chatMembersPane.hidden = true;
      W.chatMembersPane.innerHTML = "";
    }
    if (W.btnChatMembers) W.btnChatMembers.classList.remove("strong");
    if (W.chatMessages && !ws.tasks.open && !ws.search.open) W.chatMessages.hidden = false;
  }
  function memberAgentInfo(handle) {
    const key = String(handle || "").toLowerCase();
    return ws.agents.find((a) => a && String(a.handle || "").toLowerCase() === key) || null;
  }
  function memberRoleLabel(role) {
    const r = String(role || "member");
    if (r === "owner") return "群主";
    if (r === "admin") return "管理员";
    if (r === "readonly") return "只读";
    return "成员";
  }
  function auditActionLabel(a) {
    const map = {
      "conversation.created": "创建群聊",
      "conversation.updated": "修改群设置",
      "conversation.dissolved": "解散群聊",
      "member.added": "添加成员",
      "member.joined": "通过邀请加入",
      "member.removed": "移出成员",
      "member.left": "退出群聊",
      "member.role_changed": "调整成员角色",
      "member.muted": "禁言成员",
      "member.unmuted": "解除禁言",
      "message.retracted": "撤回消息",
      "message.pinned": "置顶消息",
      "message.unpinned": "取消置顶",
      "owner.transferred": "转让群主",
      "invite.created": "创建邀请链接",
      "invite.revoked": "撤销邀请链接",
      "join_request.created": "提交入群申请",
      "join_request.approved": "同意入群申请",
      "join_request.rejected": "拒绝入群申请",
    };
    return map[a] || a;
  }
  function renderMembersPane() {
    const pane = W.chatMembersPane;
    const c = ws.activeConv;
    if (!pane || !c) return;
    const canManage = c.kind === "group" && (c.my_role === "owner" || c.my_role === "admin");
    pane.innerHTML = "";
    const head = document.createElement("div");
    head.className = "cm-head";
    const title = document.createElement("b");
    title.className = "cm-title";
    title.textContent = c.kind === "group" ? "群聊管理" : (c.kind === "dm" ? "单聊成员" : "会话成员");
    const close = document.createElement("button");
    close.type = "button";
    close.className = "mini";
    close.textContent = "关闭";
    close.addEventListener("click", closeChatMembers);
    head.appendChild(title);
    head.appendChild(close);
    pane.appendChild(head);

    if (c.kind === "group" && featureOn("conv_rename") && canManage) {
      const sec = document.createElement("div");
      sec.className = "cm-section";
      const label = document.createElement("label");
      label.className = "cm-label";
      label.textContent = "群名称";
      const row = document.createElement("div");
      row.className = "cm-row";
      const input = document.createElement("input");
      input.className = "cm-input";
      input.type = "text";
      input.maxLength = 80;
      input.placeholder = "输入群名称";
      input.value = c.title || "";
      const save = document.createElement("button");
      save.type = "button";
      save.className = "mini strong";
      save.textContent = "保存";
      const commit = async () => {
        const next = input.value.trim();
        if (!next) { showWsToast("群名称不能为空"); return; }
        if (next === (c.title || "")) return;
        save.disabled = true;
        try {
          const res = await studio("PATCH", "/conversations/" + encodeURIComponent(c.id), { title: next });
          const val = res && res.data && res.data.title ? res.data.title : next;
          c.title = val;
          ws.convs.forEach((x) => { if (x.id === c.id) x.title = val; });
          renderChatHeader();
          renderSideConvs();
          showWsToast("群名称已更新");
        } catch (e) { showWsToast(wsErr(e)); }
        finally { save.disabled = false; }
      };
      save.addEventListener("click", () => { void commit(); });
      input.addEventListener("keydown", (e) => { if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); void commit(); } });
      row.appendChild(input);
      row.appendChild(save);
      sec.appendChild(label);
      sec.appendChild(row);
      pane.appendChild(sec);

      // Group profile: description + avatar URL (metadata, group only).
      const profSec = document.createElement("div");
      profSec.className = "cm-section";
      const descLabel = document.createElement("label");
      descLabel.className = "cm-label";
      descLabel.textContent = "群简介";
      const descArea = document.createElement("textarea");
      descArea.className = "cm-input cm-textarea";
      descArea.rows = 2;
      descArea.maxLength = 500;
      descArea.placeholder = "一句话介绍本群（留空保存可清空）";
      descArea.value = c.description || "";
      const avLabel = document.createElement("label");
      avLabel.className = "cm-label";
      avLabel.textContent = "群头像 URL";
      const avInput = document.createElement("input");
      avInput.className = "cm-input";
      avInput.type = "text";
      avInput.maxLength = 500;
      avInput.placeholder = "https://…";
      avInput.value = c.avatar_url || "";
      const profRow = document.createElement("div");
      profRow.className = "cm-row";
      const profSave = document.createElement("button");
      profSave.type = "button";
      profSave.className = "mini strong";
      profSave.textContent = "保存群资料";
      profSave.addEventListener("click", async () => {
        const nextDesc = descArea.value.trim();
        const nextAv = avInput.value.trim();
        if (nextAv && !/^https?:\/\/\S+$/i.test(nextAv)) { showWsToast("群头像需为 http(s) 链接"); return; }
        if (nextDesc === String(c.description || "").trim() && nextAv === String(c.avatar_url || "").trim()) return;
        profSave.disabled = true;
        try {
          const res = await studio("PATCH", "/conversations/" + encodeURIComponent(c.id), { description: nextDesc, avatar_url: nextAv });
          const d = res && res.data ? res.data : {};
          const valDesc = typeof d.description === "string" ? d.description : nextDesc;
          const valAv = typeof d.avatar_url === "string" ? d.avatar_url : nextAv;
          c.description = valDesc;
          c.avatar_url = valAv;
          ws.convs.forEach((x) => { if (x.id === c.id) { x.description = valDesc; x.avatar_url = valAv; } });
          renderChatHeader();
          showWsToast(valDesc || valAv ? "群资料已更新" : "群资料已清空");
        } catch (e) { showWsToast(wsErr(e)); }
        finally { profSave.disabled = false; }
      });
      profRow.appendChild(profSave);
      profSec.appendChild(descLabel);
      profSec.appendChild(descArea);
      profSec.appendChild(avLabel);
      profSec.appendChild(avInput);
      profSec.appendChild(profRow);
      pane.appendChild(profSec);

      const annSec = document.createElement("div");
      annSec.className = "cm-section";
      const annLabel = document.createElement("label");
      annLabel.className = "cm-label";
      annLabel.textContent = "群公告";
      const annArea = document.createElement("textarea");
      annArea.className = "cm-input cm-textarea";
      annArea.rows = 3;
      annArea.maxLength = 1000;
      annArea.placeholder = "填写群公告，展示在本群聊天顶部（留空保存可清空）";
      annArea.value = c.announcement || "";
      const annRow = document.createElement("div");
      annRow.className = "cm-row";
      const annSave = document.createElement("button");
      annSave.type = "button";
      annSave.className = "mini strong";
      annSave.textContent = "保存公告";
      annSave.addEventListener("click", async () => {
        const next = annArea.value.trim();
        if (next === String(c.announcement || "").trim()) return;
        if (!next && String(c.announcement || "").trim() && !confirm("清空群公告？")) return;
        annSave.disabled = true;
        try {
          const res = await studio("PATCH", "/conversations/" + encodeURIComponent(c.id), { announcement: next });
          const val = res && res.data && typeof res.data.announcement === "string" ? res.data.announcement : next;
          c.announcement = val;
          ws.convs.forEach((x) => { if (x.id === c.id) x.announcement = val; });
          renderChatHeader();
          showWsToast(val ? "群公告已更新" : "群公告已清空");
        } catch (e) { showWsToast(wsErr(e)); }
        finally { annSave.disabled = false; }
      });
      annRow.appendChild(annSave);
      annSec.appendChild(annLabel);
      annSec.appendChild(annArea);
      annSec.appendChild(annRow);
      pane.appendChild(annSec);

      const muteAllSec = document.createElement("div");
      muteAllSec.className = "cm-section";
      const muteAllLabel = document.createElement("div");
      muteAllLabel.className = "cm-label";
      const muteAllActive = !!c.muted_all && (!c.muted_all_until || new Date(c.muted_all_until).getTime() > Date.now());
      muteAllLabel.textContent = "全员禁言" + (muteAllActive ? " · 生效中" : "");
      const muteAllBtn = document.createElement("button");
      muteAllBtn.type = "button";
      muteAllBtn.className = "mini" + (muteAllActive ? " strong" : "");
      muteAllBtn.textContent = muteAllActive ? "解除全员禁言" : "开启全员禁言";
      muteAllBtn.addEventListener("click", async () => {
        const next = !muteAllActive;
        if (!confirm(next ? "开启全员禁言？除群主和管理员外，其他成员将不能发言。" : "解除全员禁言？")) return;
        muteAllBtn.disabled = true;
        try {
          const res = await studio("PATCH", "/conversations/" + encodeURIComponent(c.id), { muted_all: next });
          const d = res && res.data ? res.data : {};
          c.muted_all = d.muted_all !== undefined ? !!d.muted_all : next;
          c.muted_all_until = d.muted_all_until || "";
          ws.convs.forEach((x) => { if (x.id === c.id) { x.muted_all = c.muted_all; x.muted_all_until = c.muted_all_until; } });
          renderChatHeader();
          showWsToast(c.muted_all ? "已开启全员禁言" : "已解除全员禁言");
        } catch (e) { showWsToast(wsErr(e)); }
        finally { muteAllBtn.disabled = false; }
      });
      muteAllSec.appendChild(muteAllLabel);
      muteAllSec.appendChild(muteAllBtn);
      pane.appendChild(muteAllSec);

      const slowSec = document.createElement("div");
      slowSec.className = "cm-section";
      const slowLabel = document.createElement("label");
      slowLabel.className = "cm-label";
      slowLabel.textContent = "慢速模式（普通成员发言间隔）";
      const slowSel = document.createElement("select");
      slowSel.className = "cm-input";
      [["0", "关闭"], ["5", "5 秒"], ["10", "10 秒"], ["30", "30 秒"], ["60", "60 秒"]].forEach(([val, text]) => {
        const o = document.createElement("option");
        o.value = val;
        o.textContent = text;
        slowSel.appendChild(o);
      });
      slowSel.value = String(c.slow_mode_seconds || 0);
      if (![...slowSel.options].some((o) => o.value === slowSel.value)) slowSel.value = "0";
      slowSel.addEventListener("change", async () => {
        const next = parseInt(slowSel.value, 10) || 0;
        slowSel.disabled = true;
        try {
          const res = await studio("PATCH", "/conversations/" + encodeURIComponent(c.id), { slow_mode_seconds: next });
          const val = res && res.data && typeof res.data.slow_mode_seconds === "number" ? res.data.slow_mode_seconds : next;
          c.slow_mode_seconds = val;
          ws.convs.forEach((x) => { if (x.id === c.id) x.slow_mode_seconds = val; });
          renderChatHeader();
          showWsToast(val ? "已开启慢速模式：" + val + " 秒" : "已关闭慢速模式");
        } catch (e) { showWsToast(wsErr(e)); }
        finally { slowSel.disabled = false; }
      });
      slowSec.appendChild(slowLabel);
      slowSec.appendChild(slowSel);
      pane.appendChild(slowSec);

      const archSec = document.createElement("div");
      archSec.className = "cm-section";
      const archLabel = document.createElement("div");
      archLabel.className = "cm-label";
      archLabel.textContent = "群归档" + (c.archived ? " · 已归档（只读）" : "");
      const archBtn = document.createElement("button");
      archBtn.type = "button";
      archBtn.className = "mini" + (c.archived ? " strong" : "");
      archBtn.textContent = c.archived ? "取消归档" : "归档群聊";
      archBtn.addEventListener("click", async () => {
        const next = !c.archived;
        if (!confirm(next ? "归档群聊？归档后所有成员都不能发言，可随时取消归档。" : "取消归档？成员将恢复发言。")) return;
        archBtn.disabled = true;
        try {
          const res = await studio("PATCH", "/conversations/" + encodeURIComponent(c.id), { archived: next });
          const d = res && res.data ? res.data : {};
          c.archived = d.archived !== undefined ? !!d.archived : next;
          ws.convs.forEach((x) => { if (x.id === c.id) x.archived = c.archived; });
          renderChatHeader();
          renderMembersPane();
          showWsToast(c.archived ? "群聊已归档" : "已取消归档");
        } catch (e) { showWsToast(wsErr(e)); }
        finally { archBtn.disabled = false; }
      });
      archSec.appendChild(archLabel);
      archSec.appendChild(archBtn);
      pane.appendChild(archSec);

      const invSec = document.createElement("div");
      invSec.className = "cm-section";
      const invLabel = document.createElement("div");
      invLabel.className = "cm-label";
      invLabel.textContent = "邀请链接与入群审批";
      invSec.appendChild(invLabel);

      const siteBase = (st && st.url ? String(st.url).replace(/\/mcp.*$/, "") : "https://zhangwansen.click");
      const invCreate = document.createElement("div");
      invCreate.className = "cm-row";
      const apprLabel = document.createElement("label");
      apprLabel.style.display = "flex";
      apprLabel.style.alignItems = "center";
      apprLabel.style.gap = "4px";
      const apprChk = document.createElement("input");
      apprChk.type = "checkbox";
      const apprTxt = document.createElement("span");
      apprTxt.textContent = "需审批";
      apprLabel.appendChild(apprChk);
      apprLabel.appendChild(apprTxt);
      const maxInput = document.createElement("input");
      maxInput.className = "cm-input";
      maxInput.type = "number";
      maxInput.min = "0";
      maxInput.max = "10000";
      maxInput.placeholder = "次数上限(0不限)";
      maxInput.style.width = "110px";
      const invBtn = document.createElement("button");
      invBtn.type = "button";
      invBtn.className = "mini strong";
      invBtn.textContent = "生成";
      invBtn.addEventListener("click", async () => {
        invBtn.disabled = true;
        try {
          const inv = await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/invites", {
            requires_approval: !!apprChk.checked,
            max_uses: parseInt(maxInput.value, 10) || 0,
          });
          const obj = inv && inv.invite ? inv.invite : inv;
          if (obj && obj.token) {
            maxInput.value = "";
            apprChk.checked = false;
            void loadMembersInvites(c);
            showWsToast("已生成邀请链接");
          }
        } catch (e) { showWsToast(wsErr(e)); }
        finally { invBtn.disabled = false; }
      });
      invCreate.appendChild(apprLabel);
      invCreate.appendChild(maxInput);
      invCreate.appendChild(invBtn);
      invSec.appendChild(invCreate);

      const invHint = document.createElement("div");
      invHint.className = "cm-hint";
      if (!ws.members.invitesLoaded) {
        invHint.textContent = "正在加载邀请链接…";
      } else if (!ws.members.invites.length) {
        invHint.textContent = "还没有邀请链接，点击「生成」创建。";
      }
      if (invHint.textContent) invSec.appendChild(invHint);

      (ws.members.invites || []).forEach((inv) => {
        const row = document.createElement("div");
        row.className = "cm-row";
        row.style.flexWrap = "wrap";
        const expired = inv.expires_at && new Date(inv.expires_at).getTime() <= Date.now();
        const exhausted = inv.max_uses > 0 && inv.uses >= inv.max_uses;
        const dead = !!inv.revoked_at || expired || exhausted;
        const url = siteBase + "/studio?view=chat&invite=" + inv.token;
        const link = document.createElement("span");
        link.className = "cm-hint";
        link.style.wordBreak = "break-all";
        link.style.flex = "1 1 140px";
        link.textContent = (inv.requires_approval ? "[审批] " : "[直接] ") + inv.uses + "/" + (inv.max_uses || "∞") + (inv.revoked_at ? " 已撤销" : expired ? " 已过期" : exhausted ? " 已用完" : "") + " · " + url;
        row.appendChild(link);
        if (!dead) {
          const cp = document.createElement("button");
          cp.type = "button";
          cp.className = "mini";
          cp.textContent = "复制";
          cp.addEventListener("click", async () => {
            try {
              await navigator.clipboard.writeText(url);
              showWsToast("已复制邀请链接");
            } catch (_) { showWsToast(url); }
          });
          const rv = document.createElement("button");
          rv.type = "button";
          rv.className = "mini cm-remove";
          rv.textContent = "撤销";
          rv.addEventListener("click", async () => {
            if (!confirm("撤销这条邀请链接？")) return;
            rv.disabled = true;
            try {
              await studio("DELETE", "/conversations/" + encodeURIComponent(c.id) + "/invites/" + encodeURIComponent(inv.id));
              await loadMembersInvites(c);
              showWsToast("已撤销邀请链接");
            } catch (e) { showWsToast(wsErr(e)); rv.disabled = false; }
          });
          const qrBtn = document.createElement("button");
          qrBtn.type = "button";
          qrBtn.className = "mini";
          qrBtn.textContent = ws.members.qrInviteId === inv.id ? "收起二维码" : "二维码";
          qrBtn.addEventListener("click", () => {
            ws.members.qrInviteId = ws.members.qrInviteId === inv.id ? "" : inv.id;
            renderMembersPane();
          });
          row.appendChild(qrBtn);
          row.appendChild(cp);
          row.appendChild(rv);
        }
        invSec.appendChild(row);
        if (!dead && ws.members.qrInviteId === inv.id) {
          const qrBox = document.createElement("div");
          qrBox.className = "cm-qr";
          try {
            qrBox.appendChild(buildQrSvg(url, 4));
            const qrCap = document.createElement("div");
            qrCap.className = "cm-hint";
            qrCap.textContent = "用手机扫码打开邀请链接";
            qrBox.appendChild(qrCap);
          } catch (e) {
            qrBox.textContent = "二维码生成失败：" + (e && e.message ? e.message : String(e));
          }
          invSec.appendChild(qrBox);
        }
      });

      if (ws.members.invitesLoaded && (ws.members.joinRequests || []).length) {
        const reqLabel = document.createElement("div");
        reqLabel.className = "cm-label";
        reqLabel.textContent = "待审批入群申请";
        invSec.appendChild(reqLabel);
        ws.members.joinRequests.forEach((r) => {
          const row = document.createElement("div");
          row.className = "cm-row";
          const who = document.createElement("span");
          who.style.flex = "1";
          who.textContent = r.display_name || String(r.user_id || "").slice(0, 8);
          const ok = document.createElement("button");
          ok.type = "button";
          ok.className = "mini strong";
          ok.textContent = "同意";
          const no = document.createElement("button");
          no.type = "button";
          no.className = "mini cm-remove";
          no.textContent = "拒绝";
          const decide = async (approve) => {
            ok.disabled = true;
            no.disabled = true;
            try {
              await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/join-requests/" + encodeURIComponent(r.id) + "/" + (approve ? "approve" : "reject"), {});
              await loadMembersInvites(c);
              if (approve) void loadConversations(true);
              showWsToast(approve ? "已同意入群申请" : "已拒绝入群申请");
            } catch (e) { showWsToast(wsErr(e)); ok.disabled = false; no.disabled = false; }
          };
          ok.addEventListener("click", () => { void decide(true); });
          no.addEventListener("click", () => { void decide(false); });
          row.appendChild(who);
          row.appendChild(ok);
          row.appendChild(no);
          invSec.appendChild(row);
        });
      }
      pane.appendChild(invSec);

      const audSec = document.createElement("div");
      audSec.className = "cm-section";
      const audLabel = document.createElement("div");
      audLabel.className = "cm-label";
      audLabel.textContent = "群管理操作日志";
      audSec.appendChild(audLabel);
      const audHint = document.createElement("div");
      audHint.className = "cm-hint";
      if (!ws.members.auditLoaded) {
        audHint.textContent = "正在加载操作日志…";
      } else if (!(ws.members.auditEvents || []).length) {
        audHint.textContent = "暂无操作记录。";
      }
      if (audHint.textContent) audSec.appendChild(audHint);
      (ws.members.auditEvents || []).forEach((ev) => {
        const row = document.createElement("div");
        row.className = "cm-row";
        row.style.flexWrap = "wrap";
        const main = document.createElement("span");
        main.style.flex = "1 1 140px";
        const tid = ev.target_id ? String(ev.target_id).slice(0, 8) : "";
        main.textContent = auditActionLabel(ev.action) + (tid ? " · " + tid : "");
        const meta = document.createElement("span");
        meta.className = "cm-hint";
        const who = ev.actor_name || String(ev.actor_id || "").slice(0, 8);
        const t = ev.created_at ? new Date(ev.created_at) : null;
        meta.textContent = who + (t && !isNaN(t.getTime()) ? " · " + t.toLocaleString() : "");
        row.appendChild(main);
        row.appendChild(meta);
        audSec.appendChild(row);
      });
      if (ws.members.auditHasMore) {
        const more = document.createElement("button");
        more.type = "button";
        more.className = "mini";
        more.textContent = "加载更多";
        more.addEventListener("click", async () => {
          more.disabled = true;
          try { await loadMoreMembersAudit(c); } catch (e) { showWsToast(wsErr(e)); more.disabled = false; }
        });
        audSec.appendChild(more);
      }
      pane.appendChild(audSec);
    }

    if (c.kind === "group" && c.my_role === "owner") {
      const transferSec = document.createElement("div");
      transferSec.className = "cm-section";
      const transferLabel = document.createElement("div");
      transferLabel.className = "cm-label";
      transferLabel.textContent = "转让群主（转让后你将成为管理员）";
      const humanTargets = (c.members || []).filter((m) => m.member_type === "human" && String(m.member_id || "").toLowerCase() !== String(c.my_member_id || "").toLowerCase());
      if (!humanTargets.length) {
        const hint = document.createElement("div");
        hint.className = "cm-hint";
        hint.textContent = "群内暂无其他人类成员可转让。";
        transferSec.appendChild(transferLabel);
        transferSec.appendChild(hint);
      } else {
        const trow = document.createElement("div");
        trow.className = "cm-row";
        const tsel = document.createElement("select");
        tsel.className = "cm-input";
        humanTargets.forEach((m) => {
          const opt = document.createElement("option");
          opt.value = m.member_id;
          opt.textContent = (String(m.display_name || "").trim() || String(m.member_id).slice(0, 8)) + (m.role && m.role !== "member" ? " · " + memberRoleLabel(m.role) : "");
          tsel.appendChild(opt);
        });
        const tbtn = document.createElement("button");
        tbtn.type = "button";
        tbtn.className = "mini strong";
        tbtn.textContent = "转让";
        tbtn.disabled = !!ws.members.busy;
        tbtn.addEventListener("click", () => {
          if (!tsel.value) return;
          const label = tsel.options[tsel.selectedIndex] ? tsel.options[tsel.selectedIndex].textContent : tsel.value;
          void transferGroupOwner(tsel.value, label);
        });
        trow.appendChild(tsel);
        trow.appendChild(tbtn);
        transferSec.appendChild(transferLabel);
        transferSec.appendChild(trow);
      }
      pane.appendChild(transferSec);
      const dissolveSec = document.createElement("div");
      dissolveSec.className = "cm-section";
      const dissolveLabel = document.createElement("div");
      dissolveLabel.className = "cm-label";
      dissolveLabel.textContent = "解散群聊（不可恢复）";
      const dissolveHint = document.createElement("div");
      dissolveHint.className = "cm-hint";
      dissolveHint.textContent = "解散后所有成员都无法再访问该群，邀请链接立即失效。";
      const dissolveBtn = document.createElement("button");
      dissolveBtn.type = "button";
      dissolveBtn.className = "mini cm-remove";
      dissolveBtn.textContent = "解散群聊";
      dissolveBtn.disabled = !!ws.members.busy;
      dissolveBtn.addEventListener("click", () => { void dissolveGroupConversation(); });
      dissolveSec.appendChild(dissolveLabel);
      dissolveSec.appendChild(dissolveHint);
      dissolveSec.appendChild(dissolveBtn);
      pane.appendChild(dissolveSec);
    } else if (c.kind === "group") {
      const leaveSec = document.createElement("div");
      leaveSec.className = "cm-section";
      const leaveLabel = document.createElement("div");
      leaveLabel.className = "cm-label";
      leaveLabel.textContent = "退出群聊";
      const leaveBtn = document.createElement("button");
      leaveBtn.type = "button";
      leaveBtn.className = "mini cm-remove";
      leaveBtn.textContent = "退出群聊";
      leaveBtn.disabled = !!ws.members.busy;
      leaveBtn.addEventListener("click", () => { void leaveGroupConversation(); });
      leaveSec.appendChild(leaveLabel);
      leaveSec.appendChild(leaveBtn);
      pane.appendChild(leaveSec);
    }

    const members = Array.isArray(c.members) ? c.members.slice() : [];
    const memberSec = document.createElement("div");
    memberSec.className = "cm-section";
    const mlabel = document.createElement("div");
    mlabel.className = "cm-label";
    mlabel.textContent = "成员 · " + members.length;
    memberSec.appendChild(mlabel);
    const list = document.createElement("div");
    list.className = "cm-member-list";
    if (!members.length) {
      const empty = document.createElement("div");
      empty.className = "chat-search-empty";
      empty.textContent = "暂无成员信息";
      list.appendChild(empty);
    }
    members.forEach((m) => {
      const isAgent = m.member_type === "agent";
      const handle = String(m.member_id || "");
      const info = isAgent ? memberAgentInfo(handle) : null;
      const isSelf = !isAgent && c.my_member_id && handle.toLowerCase() === String(c.my_member_id).toLowerCase();
      const humanName = String(m.display_name || "").trim() || (isSelf ? "我" : handle.slice(0, 8));
      const row = document.createElement("div");
      row.className = "cm-member";
      const avatar = document.createElement("span");
      avatar.className = "agent-avatar";
      avatar.textContent = (isAgent ? handle : humanName).slice(0, 2);
      const infoBox = document.createElement("span");
      infoBox.className = "cm-member-info";
      const name = document.createElement("b");
      name.textContent = isAgent ? (info && info.display_name ? info.display_name + " @" + handle : "@" + handle) : humanName + (isSelf ? "（我）" : "");
      const meta = document.createElement("small");
      const roleText = memberRoleLabel(m.role);
      if (isAgent) {
        meta.textContent = agentScopeText(info || { handle, scope: "org" }) + (info && info.online ? " · 在线" : " · 离线") + (m.role && m.role !== "member" ? " · " + roleText : "");
      } else {
        meta.textContent = roleText + (isSelf ? " · 当前账号" : "") + (m.muted ? " · 已禁言" : "");
      }
      infoBox.appendChild(name);
      infoBox.appendChild(meta);
      row.appendChild(avatar);
      row.appendChild(infoBox);
      if (c.kind === "group" && canManage && !(m.role === "owner" || isSelf)) {
        let options = null;
        if (c.my_role === "owner") options = ["admin", "member", "readonly"];
        else if (m.role !== "admin") options = ["member", "readonly"];
        if (options) {
          const roleSel = document.createElement("select");
          roleSel.className = "cm-input cm-role-select";
          roleSel.title = "调整角色";
          roleSel.disabled = !!ws.members.busy;
          options.forEach((r) => {
            const opt = document.createElement("option");
            opt.value = r;
            opt.textContent = memberRoleLabel(r);
            if (String(m.role || "member") === r) opt.selected = true;
            roleSel.appendChild(opt);
          });
          roleSel.addEventListener("change", () => { void changeGroupMemberRole(handle, roleSel.value, isAgent ? "@" + handle : humanName); });
          row.appendChild(roleSel);
        }
      }
      if (c.kind === "group" && isAgent && canManage) {
        const rm = document.createElement("button");
        rm.type = "button";
        rm.className = "mini cm-remove";
        rm.textContent = "移出";
        rm.disabled = !!ws.members.busy;
        rm.addEventListener("click", () => { void removeGroupMember(handle, "agent", "@" + handle); });
        row.appendChild(rm);
      } else if (c.kind === "group" && !isAgent && canManage && !isSelf && m.role !== "owner" && !(c.my_role === "admin" && m.role === "admin")) {
        const muteBtn = document.createElement("button");
        muteBtn.type = "button";
        muteBtn.className = "mini cm-mute";
        muteBtn.textContent = m.muted ? "解除禁言" : "禁言";
        muteBtn.disabled = !!ws.members.busy;
        muteBtn.addEventListener("click", () => { void setGroupMemberMuted(handle, !m.muted, humanName); });
        row.appendChild(muteBtn);
        const rm = document.createElement("button");
        rm.type = "button";
        rm.className = "mini cm-remove";
        rm.textContent = "移出";
        rm.disabled = !!ws.members.busy;
        rm.addEventListener("click", () => { void removeGroupMember(handle, "human", humanName); });
        row.appendChild(rm);
      }
      list.appendChild(row);
    });
    memberSec.appendChild(list);
    pane.appendChild(memberSec);

    if (c.kind === "group" && canManage) {
      const addSec = document.createElement("div");
      addSec.className = "cm-section";
      const alabel = document.createElement("div");
      alabel.className = "cm-label";
      alabel.textContent = "添加 Agent";
      const active = new Set(members.filter((m) => m.member_type === "agent").map((m) => String(m.member_id || "").toLowerCase()));
      const candidates = ws.agents.filter((a) => a && a.handle && !active.has(String(a.handle).toLowerCase()));
      const row = document.createElement("div");
      row.className = "cm-row";
      if (!candidates.length) {
        const hint = document.createElement("div");
        hint.className = "cm-hint";
        hint.textContent = "没有可添加的 Agent；先启动 Relay 或登记新的 Agent 档案。";
        row.appendChild(hint);
      } else {
        const sel = document.createElement("select");
        sel.className = "cm-input";
        candidates.forEach((a) => {
          const opt = document.createElement("option");
          opt.value = a.handle;
          opt.textContent = "@" + a.handle + " · " + agentScopeText(a) + (a.online ? " · 在线" : "");
          sel.appendChild(opt);
        });
        const add = document.createElement("button");
        add.type = "button";
        add.className = "mini strong";
        add.textContent = "添加";
        add.disabled = !!ws.members.busy;
        add.addEventListener("click", () => { if (sel.value) void addGroupMember(sel.value); });
        row.appendChild(sel);
        row.appendChild(add);
      }
      addSec.appendChild(alabel);
      addSec.appendChild(row);
      const tip = document.createElement("div");
      tip.className = "cm-hint";
      tip.textContent = "群内 @Agent 只定向唤醒被 @ 的成员；移出后其历史消息保留。";
      addSec.appendChild(tip);

      const hlabel = document.createElement("div");
      hlabel.className = "cm-label";
      hlabel.textContent = "添加成员（人类）";
      const hrow = document.createElement("div");
      hrow.className = "cm-row";
      const hinput = document.createElement("input");
      hinput.className = "cm-input";
      hinput.type = "search";
      hinput.placeholder = "搜索姓名 / 邮箱 / 用户名";
      hinput.value = ws.members.humanQuery || "";
      const hlist = document.createElement("div");
      hlist.className = "cm-human-results";
      const renderHumanResults = () => {
        hlist.innerHTML = "";
        const q = String(ws.members.humanQuery || "").trim();
        if (!q) { hlist.hidden = true; return; }
        hlist.hidden = false;
        if (ws.members.humanBusy) {
          const e = document.createElement("div"); e.className = "cm-hint"; e.textContent = "搜索中…"; hlist.appendChild(e); return;
        }
        if (ws.members.humanErr) {
          const e = document.createElement("div"); e.className = "cm-hint"; e.textContent = ws.members.humanErr; hlist.appendChild(e); return;
        }
        const list = ws.members.humanResults || [];
        if (!list.length) {
          const e = document.createElement("div"); e.className = "cm-hint"; e.textContent = "没有可添加的成员"; hlist.appendChild(e); return;
        }
        list.forEach((h) => {
          const b = document.createElement("button");
          b.type = "button";
          b.className = "mini cm-human-pick";
          b.textContent = (h.display_name || h.handle || String(h.id).slice(0, 8)) + (h.email ? " · " + h.email : (h.handle ? " · @" + h.handle : ""));
          b.addEventListener("click", () => { void addHumanGroupMember(h); });
          hlist.appendChild(b);
        });
      };
      hinput.addEventListener("input", () => {
        ws.members.humanQuery = hinput.value;
        if (ws.members.humanTimer) { clearTimeout(ws.members.humanTimer); ws.members.humanTimer = null; }
        const q = hinput.value.trim();
        ws.members.humanErr = "";
        if (!q) { ws.members.humanResults = []; ws.members.humanBusy = false; renderHumanResults(); return; }
        ws.members.humanBusy = true;
        renderHumanResults();
        ws.members.humanTimer = setTimeout(async () => {
          const c2 = ws.activeConv;
          if (!c2) return;
          try {
            const res = await studio("GET", "/directory/humans?q=" + encodeURIComponent(q) + "&limit=12");
            const raw = (res && (res.data || res)) || [];
            const existing = new Set((c2.members || []).filter((m) => m.member_type === "human").map((m) => String(m.member_id || "").toLowerCase()));
            ws.members.humanResults = (Array.isArray(raw) ? raw : []).filter((h) => h && !existing.has(String(h.id).toLowerCase()));
          } catch (e) {
            ws.members.humanErr = wsErr(e);
            ws.members.humanResults = [];
          }
          ws.members.humanBusy = false;
          renderHumanResults();
        }, 220);
      });
      hrow.appendChild(hinput);
      addSec.appendChild(hlabel);
      addSec.appendChild(hrow);
      addSec.appendChild(hlist);
      renderHumanResults();
      pane.appendChild(addSec);
    } else if (c.kind === "group") {
      const hint = document.createElement("div");
      hint.className = "cm-hint";
      hint.textContent = "仅群主和管理员可以编辑群资料、调整成员角色和添加/移出成员。";
      pane.appendChild(hint);
    } else {
      const hint = document.createElement("div");
      hint.className = "cm-hint";
      hint.textContent = c.kind === "dm" ? "单聊成员固定，不能添加或移出成员。" : "房间成员由作战室维护。";
      pane.appendChild(hint);
    }
  }
  async function reloadActiveConvMembers() {
    const c = ws.activeConv;
    if (!c) return;
    try {
      const res = await studio("GET", "/conversations/" + encodeURIComponent(c.id));
      const fresh = res && (res.data || res);
      if (fresh && ws.activeConv && ws.activeConv.id === c.id) {
        if (Array.isArray(fresh.members)) ws.activeConv.members = fresh.members;
        if (fresh.title !== undefined) ws.activeConv.title = fresh.title;
        if (fresh.auto_digest !== undefined) ws.activeConv.auto_digest = fresh.auto_digest;
        if (fresh.announcement !== undefined) ws.activeConv.announcement = fresh.announcement;
        if (fresh.description !== undefined) ws.activeConv.description = fresh.description;
        if (fresh.avatar_url !== undefined) ws.activeConv.avatar_url = fresh.avatar_url;
        if (fresh.archived !== undefined) ws.activeConv.archived = !!fresh.archived;
        if (fresh.my_role !== undefined) ws.activeConv.my_role = fresh.my_role;
        if (fresh.my_member_id !== undefined) ws.activeConv.my_member_id = fresh.my_member_id;
        ["pinned_message_id", "pinned_by", "pinned_at", "pinned_body", "pinned_from"].forEach((k) => {
          if (fresh[k] !== undefined) ws.activeConv[k] = fresh[k];
        });
        ws.convs.forEach((x) => {
          if (x.id === c.id) {
            if (Array.isArray(fresh.members)) x.members = fresh.members;
            if (fresh.title !== undefined) x.title = fresh.title;
            if (fresh.auto_digest !== undefined) x.auto_digest = fresh.auto_digest;
            if (fresh.announcement !== undefined) x.announcement = fresh.announcement;
            if (fresh.description !== undefined) x.description = fresh.description;
            if (fresh.avatar_url !== undefined) x.avatar_url = fresh.avatar_url;
            if (fresh.my_role !== undefined) x.my_role = fresh.my_role;
          }
        });
        renderChatHeader();
        renderMembersPane();
      }
    } catch (e) { showWsToast(wsErr(e)); }
  }
  async function addGroupMember(handle) {
    const c = ws.activeConv;
    if (!c || c.kind !== "group" || ws.members.busy) return;
    ws.members.busy = true;
    renderMembersPane();
    try {
      await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/members", { members: [{ type: "agent", id: handle }] });
      ws.members.busy = false;
      await reloadActiveConvMembers();
      void loadConversations(true);
      showWsToast("已添加 @" + handle);
    } catch (e) {
      ws.members.busy = false;
      renderMembersPane();
      showWsToast(wsErr(e));
    }
  }
  async function addHumanGroupMember(h) {
    const c = ws.activeConv;
    if (!c || c.kind !== "group" || ws.members.busy || !h || !h.id) return;
    ws.members.busy = true;
    renderMembersPane();
    try {
      await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/members", { members: [{ type: "human", id: h.id }] });
      ws.members.busy = false;
      ws.members.humanQuery = "";
      ws.members.humanResults = [];
      ws.members.humanErr = "";
      await reloadActiveConvMembers();
      void loadConversations(true);
      showWsToast("已添加 " + (h.display_name || h.handle || "成员"));
    } catch (e) {
      ws.members.busy = false;
      ws.members.humanErr = wsErr(e);
      renderMembersPane();
      showWsToast(wsErr(e));
    }
  }
  async function changeGroupMemberRole(memberID, role, label) {
    const c = ws.activeConv;
    if (!c || c.kind !== "group" || ws.members.busy) return;
    if (role === "readonly" && !window.confirm("将 " + label + " 设为只读成员？只读成员不能发言。")) { renderMembersPane(); return; }
    ws.members.busy = true;
    renderMembersPane();
    try {
      await studio("PATCH", "/conversations/" + encodeURIComponent(c.id) + "/members/" + encodeURIComponent(memberID) + "?type=human", { role });
      ws.members.busy = false;
      await reloadActiveConvMembers();
      showWsToast("已将 " + label + " 设为" + memberRoleLabel(role));
    } catch (e) {
      ws.members.busy = false;
      renderMembersPane();
      showWsToast(wsErr(e));
    }
  }
  async function setGroupMemberMuted(memberID, muted, label) {
    const c = ws.activeConv;
    if (!c || c.kind !== "group" || ws.members.busy) return;
    if (muted && !window.confirm("禁言 " + label + "？禁言期间该成员不能在本群发言，可随时解除。")) return;
    ws.members.busy = true;
    renderMembersPane();
    try {
      await studio("PATCH", "/conversations/" + encodeURIComponent(c.id) + "/members/" + encodeURIComponent(memberID) + "?type=human", { muted: !!muted });
      ws.members.busy = false;
      await reloadActiveConvMembers();
      showWsToast(muted ? "已禁言 " + label : "已解除 " + label + " 的禁言");
    } catch (e) {
      ws.members.busy = false;
      renderMembersPane();
      showWsToast(wsErr(e));
    }
  }
  async function removeGroupMember(handle, mtype, label) {
    const c = ws.activeConv;
    if (!c || c.kind !== "group" || ws.members.busy) return;
    const typ = mtype || "agent";
    const shown = label || ("@" + handle);
    if (!window.confirm("将 " + shown + " 移出群聊？历史消息会保留。")) return;
    ws.members.busy = true;
    renderMembersPane();
    try {
      await studio("DELETE", "/conversations/" + encodeURIComponent(c.id) + "/members/" + encodeURIComponent(handle) + "?type=" + encodeURIComponent(typ));
      ws.members.busy = false;
      await reloadActiveConvMembers();
      void loadConversations(true);
      showWsToast("已移出 " + shown);
    } catch (e) {
      ws.members.busy = false;
      renderMembersPane();
      showWsToast(wsErr(e));
    }
  }
  async function transferGroupOwner(memberID, label) {
    const c = ws.activeConv;
    if (!c || c.kind !== "group" || ws.members.busy) return;
    if (!window.confirm("将群主转让给 " + label + "？转让后你将成为管理员。")) return;
    ws.members.busy = true;
    renderMembersPane();
    try {
      await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/transfer-owner", { member_id: memberID });
      ws.members.busy = false;
      await reloadActiveConvMembers();
      renderMembersPane();
      renderChatHeader();
      renderSideConvs();
      showWsToast("已转让群主给 " + label);
    } catch (e) {
      ws.members.busy = false;
      renderMembersPane();
      showWsToast(wsErr(e));
    }
  }
  async function leaveGroupConversation() {
    const c = ws.activeConv;
    if (!c || c.kind !== "group" || ws.members.busy) return;
    if (!window.confirm("退出群聊「" + convTitle(c) + "」？退出后将不再收到该群消息。")) return;
    ws.members.busy = true;
    try {
      await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/leave", {});
    } catch (e) {
      ws.members.busy = false;
      renderMembersPane();
      showWsToast(wsErr(e));
      return;
    }
    ws.members.busy = false;
    ws.members.open = false;
    if (W.chatMembersPane) W.chatMembersPane.hidden = true;
    ws.msgCache.delete(c.id);
    if (ws.activeConv && ws.activeConv.id === c.id) {
      ws.activeConv = null;
      stopPoll();
      closeChatSearch();
      W.chatThread.hidden = true;
      W.chatEmpty.hidden = false;
    }
    ws.convs = ws.convs.filter((x) => x.id !== c.id);
    renderSideConvs();
    void loadConversations(true);
    showWsToast("已退出群聊");
  }
  async function dissolveGroupConversation() {
    const c = ws.activeConv;
    if (!c || c.kind !== "group" || c.my_role !== "owner" || ws.members.busy) return;
    if (!window.confirm("确认解散群聊「" + convTitle(c) + "」？解散后所有成员都无法再访问，邀请链接立即失效，且不可恢复。")) return;
    ws.members.busy = true;
    try {
      await studio("POST", "/conversations/" + encodeURIComponent(c.id) + "/dissolve", {});
    } catch (e) {
      ws.members.busy = false;
      renderMembersPane();
      showWsToast(wsErr(e));
      return;
    }
    ws.members.busy = false;
    ws.members.open = false;
    if (W.chatMembersPane) W.chatMembersPane.hidden = true;
    ws.msgCache.delete(c.id);
    if (ws.activeConv && ws.activeConv.id === c.id) {
      ws.activeConv = null;
      stopPoll();
      closeChatSearch();
      W.chatThread.hidden = true;
      W.chatEmpty.hidden = false;
    }
    ws.convs = ws.convs.filter((x) => x.id !== c.id);
    renderSideConvs();
    void loadConversations(true);
    showWsToast("群聊已解散");
  }
  async function loadMembersInvites(c) {
    if (!c || c.kind !== "group") return;
    try {
      const [iv, rq, ev] = await Promise.all([
        studio("GET", "/conversations/" + encodeURIComponent(c.id) + "/invites"),
        studio("GET", "/conversations/" + encodeURIComponent(c.id) + "/join-requests?status=pending"),
        studio("GET", "/conversations/" + encodeURIComponent(c.id) + "/events?limit=50"),
      ]);
      ws.members.invites = (iv && iv.data) || [];
      ws.members.joinRequests = (rq && rq.data) || [];
      ws.members.auditEvents = (ev && ev.data) || [];
      ws.members.auditHasMore = !!(ev && ev.has_more);
      ws.members.invitesLoaded = true;
      ws.members.auditLoaded = true;
      if (ws.members.open && ws.activeConv && ws.activeConv.id === c.id) renderMembersPane();
    } catch (e) {
      showWsToast(wsErr(e));
    }
  }
  async function loadMoreMembersAudit(c) {
    if (!c || c.kind !== "group" || !(ws.members.auditEvents || []).length) return;
    const before = ws.members.auditEvents[ws.members.auditEvents.length - 1].created_at || "";
    const ev = await studio("GET", "/conversations/" + encodeURIComponent(c.id) + "/events?limit=50&before=" + encodeURIComponent(before));
    ws.members.auditEvents = ws.members.auditEvents.concat((ev && ev.data) || []);
    ws.members.auditHasMore = !!(ev && ev.has_more);
    if (ws.members.open && ws.activeConv && ws.activeConv.id === c.id) renderMembersPane();
  }
  function openChatMembers() {
    if (!ws.activeConv || !W.chatMembersPane) return;
    if (ws.search.open) closeChatSearch();
    if (ws.tasks.open) closeChatTasks();
    ws.members.open = true;
    ws.members.busy = false;
    ws.members.invitesLoaded = false;
    ws.members.invites = [];
    ws.members.joinRequests = [];
    ws.members.auditLoaded = false;
    ws.members.auditEvents = [];
    ws.members.auditHasMore = false;
    if (ws.members.humanTimer) { clearTimeout(ws.members.humanTimer); ws.members.humanTimer = null; }
    ws.members.humanQuery = "";
    ws.members.humanResults = [];
    ws.members.humanBusy = false;
    ws.members.humanErr = "";
    if (W.btnChatMembers) W.btnChatMembers.classList.add("strong");
    W.chatMembersPane.hidden = false;
    W.chatMessages.hidden = true;
    renderMembersPane();
    const c = ws.activeConv;
    if (c && c.kind === "group" && (c.my_role === "owner" || c.my_role === "admin")) {
      void loadMembersInvites(c);
    }
  }
  /* ---- message search ---- */
  function escReg(s) { return String(s).replace(/[.*+?^${}()|[\]\\]/g, "\\$&"); }
  function hlText(text, q) {
    const raw = String(text || "");
    if (!q) return escHtml(raw);
    const re = new RegExp(escReg(q), "ig");
    let out = "", last = 0, m;
    while ((m = re.exec(raw))) {
      out += escHtml(raw.slice(last, m.index)) + "<mark>" + escHtml(m[0]) + "</mark>";
      last = m.index + m[0].length;
      if (!m[0].length) re.lastIndex++;
    }
    return out + escHtml(raw.slice(last));
  }
  function closeChatSearch() {
    ws.search.open = false;
    ws.search.q = "";
    if (ws.search.timer) { clearTimeout(ws.search.timer); ws.search.timer = null; }
    W.chatSearchBar.hidden = true;
    W.chatSearchPane.hidden = true;
    W.chatSearchPane.innerHTML = "";
    W.chatMessages.hidden = false;
  }
  function openChatSearch() {
    if (!featureOn("conv_search")) return;
    if (!ws.activeConv) return;
    if (ws.tasks.open) closeChatTasks();
    if (ws.members.open) closeChatMembers();
    ws.search.open = true;
    W.chatSearchBar.hidden = false;
    W.chatMessages.hidden = true;
    W.chatSearchPane.hidden = false;
    W.btnChatSearchScope.textContent = ws.search.global ? "全局" : "本会话";
    W.chatSearchInput.placeholder = ws.search.global ? "搜索全部会话消息…" : "搜索本会话消息…";
    W.chatSearchInput.focus();
    W.chatSearchInput.select();
  }
  function scheduleChatSearch() {
    if (ws.search.timer) clearTimeout(ws.search.timer);
    ws.search.timer = setTimeout(() => { void runChatSearch(); }, 260);
  }
  async function runChatSearch() {
    if (!ws.search.open || !ws.activeConv) return;
    const q = W.chatSearchInput.value.trim();
    ws.search.q = q;
    if (!q) {
      W.chatSearchPane.innerHTML = '<div class="chat-search-empty">输入关键词搜索消息正文，支持自动忽略已撤回消息。</div>';
      return;
    }
    const seq = ++ws.search.seq;
    W.chatSearchPane.innerHTML = '<div class="chat-search-empty">搜索中…</div>';
    try {
      const path = ws.search.global
        ? "/conversations/messages/search?q=" + encodeURIComponent(q) + "&limit=30"
        : "/conversations/" + encodeURIComponent(ws.activeConv.id) + "/messages/search?q=" + encodeURIComponent(q) + "&limit=30";
      const res = await studio("GET", path);
      if (seq !== ws.search.seq || !ws.search.open) return;
      const rows = Array.isArray(res.data) ? res.data : [];
      renderChatSearch(rows, q);
    } catch (e) {
      if (seq === ws.search.seq) W.chatSearchPane.innerHTML = '<div class="ws-error">' + escHtml(wsErr(e)) + "</div>";
    }
  }
  function renderChatSearch(rows, q) {
    W.chatSearchPane.innerHTML = "";
    const head = document.createElement("div");
    head.className = "chat-search-count";
    head.textContent = "找到 " + rows.length + " 条" + (ws.search.global ? "（全局）" : "（本会话）");
    W.chatSearchPane.appendChild(head);
    if (!rows.length) {
      const d = document.createElement("div");
      d.className = "chat-search-empty";
      d.textContent = "没有匹配「" + q + "」的消息";
      W.chatSearchPane.appendChild(d);
      return;
    }
    rows.forEach((hit) => {
      const m = hit && hit.message ? hit.message : hit;
      if (!m) return;
      const cid = hit.conversation_id || m.conversation_id || (ws.activeConv && ws.activeConv.id) || "";
      const who = m.from_agent === "human" ? "我" : (m.from_agent || "agent");
      const b = document.createElement("button");
      b.type = "button";
      b.className = "chat-search-hit";
      const meta = document.createElement("div");
      meta.className = "chat-search-meta";
      meta.textContent = who + " · " + fmtTime(m.at || m.created_at) +
        (hit.conversation_title ? " · " + hit.conversation_title : "") +
        (m.kind && m.kind !== "chat" ? " · " + m.kind : "");
      const body = document.createElement("div");
      body.className = "chat-search-snippet";
      body.innerHTML = hlText(String(m.body || "").replace(/\s+/g, " ").slice(0, 220), q);
      b.appendChild(meta);
      b.appendChild(body);
      b.addEventListener("click", () => {
        closeChatSearch();
        void (async () => {
          if (cid && (!ws.activeConv || ws.activeConv.id !== cid)) await openConversation(cid, true);
          const mid = String(m.id || "").replace(/"/g, "");
          if (!mid) return;
          if (ws.vlist.active) {
            if (ws.vlist.items && vlistIndexOfMessage(ws.vlist.items, mid) >= 0) scrollToChatMessage(mid, "is-search-hit", true);
            return;
          }
          const target = W.chatMessages.querySelector('[data-msg-id="' + mid + '"]');
          if (target) {
            target.scrollIntoView({ block: "center", behavior: "smooth" });
            target.classList.add("is-search-hit");
            setTimeout(() => target.classList.remove("is-search-hit"), 1800);
          }
        })();
      });
      W.chatSearchPane.appendChild(b);
    });
  }
  W.btnChatTasks.addEventListener("click", () => { if (ws.tasks.open) closeChatTasks(); else openChatTasks(); });
  if (W.btnChatMentionOnly) W.btnChatMentionOnly.addEventListener("click", () => { void toggleChatMentionOnly(); });
  if (W.btnChatReplyCancel) W.btnChatReplyCancel.addEventListener("click", () => { clearReplyTarget(); W.chatInput.focus(); });
  W.btnChatSearch.addEventListener("click", () => {
    if (!ws.activeConv) return;
    if (ws.search.open) closeChatSearch(); else openChatSearch();
  });
  W.btnChatSearchScope.addEventListener("click", () => {
    ws.search.global = !ws.search.global;
    W.btnChatSearchScope.textContent = ws.search.global ? "全局" : "本会话";
    W.chatSearchInput.placeholder = ws.search.global ? "搜索全部会话消息…" : "搜索本会话消息…";
    void runChatSearch();
  });
  W.btnChatSearchGo.addEventListener("click", () => { void runChatSearch(); });
  W.btnChatSearchClose.addEventListener("click", closeChatSearch);
  if (W.chatMessages) W.chatMessages.addEventListener("scroll", vlistOnScroll, { passive: true });
  W.chatSearchInput.addEventListener("input", scheduleChatSearch);
  W.chatSearchInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); void runChatSearch(); }
    if (e.key === "Escape") { e.preventDefault(); closeChatSearch(); }
  });

  async function sendChat() {
    if (ws.activeConv && ws.activeConv.kind === "group" && ws.activeConv.archived) {
      showWsToast("群聊已归档，不能发送消息");
      return;
    }
    const text = W.chatInput.value.trim();
    if (!text || !ws.activeConv || ws.sending) return;
    ws.sending = true;
    W.btnChatSend.disabled = true;
    const id = ws.activeConv.id;
    const replyTo = ws.replyTarget;
    try {
      const payload = { body: text };
      if (replyTo && replyTo.id) payload.reply_to_id = replyTo.id;
      await studio("POST", "/conversations/" + encodeURIComponent(id) + "/messages", payload);
      W.chatInput.value = "";
      W.chatMentionPop.hidden = true;
      clearReplyTarget();
      await loadMessages(id, true);
      try { const newest = ws.messages.length ? ws.messages[ws.messages.length - 1].id : ""; await studio("POST", "/conversations/" + encodeURIComponent(id) + "/read", newest ? { message_id: newest } : {}); } catch (_) {}
      await loadConversations(true);
      scrollChatToBottom();
    } catch (e) {
      showWsToast(wsErr(e));
    } finally {
      ws.sending = false;
      W.btnChatSend.disabled = false;
      W.chatInput.focus();
    }
  }
  async function digestActive() {
    if (!ws.activeConv || ws.digesting) return;
    ws.digesting = true;
    W.btnDigest.disabled = true;
    const prev = W.btnDigest.textContent;
    W.btnDigest.textContent = "沉淀中…";
    try {
      const res = await studio("POST", "/conversations/" + encodeURIComponent(ws.activeConv.id) + "/digest", {});
      W.chatDigestNote.hidden = false;
      W.chatDigestNote.innerHTML =
        "已沉淀《" + escHtml(res.title || "会话纪要") + "》： " + Number(res.message_count || 0) + " 条消息 / " + Number(res.highlights || 0) + " 条决策结果" +
        (res.redacted ? "，已脱敏 " + Number(res.redaction_findings || 0) + " 处敏感信息" : "") +
        ' <a href="#" id="digestGoLib">去知识库查看</a>';
      const link = $("digestGoLib");
      if (link) link.addEventListener("click", (ev) => {
        ev.preventDefault();
        ws.lib.openDocId = res.document_id || "";
        void openWorkspace("library");
      });
    } catch (e) {
      showWsToast(wsErr(e));
    } finally {
      ws.digesting = false;
      W.btnDigest.disabled = false;
      W.btnDigest.textContent = prev;
    }
  }
  function buildQrSvg(text, border) {
    const m = window.XingyuQR.make(text);
    const b = border == null ? 4 : border;
    const dim = m.size + b * 2;
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 " + dim + " " + dim);
    svg.setAttribute("role", "img");
    svg.setAttribute("aria-label", "邀请二维码");
    svg.setAttribute("class", "cm-qr-svg");
    let d = "";
    for (let y = 0; y < m.size; y++) {
      for (let x = 0; x < m.size; x++) {
        if (m.modules[y][x]) d += "M" + (x + b) + " " + (y + b) + "h1v1h-1z";
      }
    }
    const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("d", d);
    path.setAttribute("fill", "#111827");
    svg.appendChild(path);
    return svg;
  }

  function showWsToast(msg) {
    if (typeof toast === "function") toast(msg);
    else { el.errBox.hidden = false; el.errBox.textContent = msg; }
  }

  /* ---- mentions ---- */
  function mentionCandidatesFor(q) {
    const c = ws.activeConv;
    const members = c && Array.isArray(c.members) ? c.members : [];
    const profiles = new Map(ws.agents.map((a) => [String(a.handle || "").toLowerCase(), a]));
    const out = [];
    const seen = new Set();
    const push = (kind, value, label, hint) => {
      const key = kind + ":" + String(value).toLowerCase();
      if (!value || seen.has(key)) return;
      seen.add(key);
      const hay = [value, label, hint].join(" ").toLowerCase();
      if (q && !hay.includes(q)) return;
      out.push({ kind, value: String(value), label, hint });
    };
    members.filter((m) => m.member_type === "human" && m.handle).forEach((m) => {
      push("human", m.handle, "@" + m.handle, m.display_name ? "人类成员 · " + m.display_name : "人类成员");
    });
    members.filter((m) => m.member_type !== "human").forEach((m) => {
      const h = String(m.member_id || "");
      const p = profiles.get(h.toLowerCase());
      push("agent", h, "@" + h, p && p.online ? "在线" : "Agent · 离线会按未读补偿");
    });
    return out.slice(0, 8);
  }
  function updateMentionPop() {
    const input = W.chatInput;
    const caret = input.selectionStart || input.value.length;
    const m = /@([^\s@]*)$/.exec(input.value.slice(0, caret));
    if (!m) { W.chatMentionPop.hidden = true; return; }
    const q = m[1].trim().toLowerCase();
    const group = ws.activeConv && ws.activeConv.kind === "group";
    const canAll = group && (ws.activeConv.my_role === "owner" || ws.activeConv.my_role === "admin")
      && (!q || "all".startsWith(q) || "全体成员".startsWith(q) || "所有人".startsWith(q));
    const cands = mentionCandidatesFor(q);
    if (!cands.length && !canAll) { W.chatMentionPop.hidden = true; return; }
    W.chatMentionPop.innerHTML = "";
    if (canAll) {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "chat-mention-item";
      b.textContent = "@all · 全体成员";
      b.addEventListener("click", () => insertMention("all"));
      W.chatMentionPop.appendChild(b);
    }
    cands.forEach((candidate) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "chat-mention-item";
      const label = document.createElement("span");
      label.className = "chat-mention-label";
      label.textContent = candidate.label;
      const hint = document.createElement("small");
      hint.className = "chat-mention-hint";
      hint.textContent = candidate.hint;
      b.appendChild(label);
      b.appendChild(hint);
      b.addEventListener("click", () => insertMention(candidate.value));
      W.chatMentionPop.appendChild(b);
    });
    W.chatMentionPop.hidden = false;
  }
  function insertMention(handle) {
    const input = W.chatInput;
    const caret = input.selectionStart || input.value.length;
    const before = input.value.slice(0, caret).replace(/@([^\s@]*)$/, "");
    const insert = "@" + handle + " ";
    input.value = before + insert + input.value.slice(caret);
    W.chatMentionPop.hidden = true;
    const pos = before.length + insert.length;
    input.focus();
    input.setSelectionRange(pos, pos);
  }
  W.chatInput.addEventListener("input", updateMentionPop);
  W.chatInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
      const mentionItem = W.chatMentionPop.hidden ? null : W.chatMentionPop.querySelector(".chat-mention-item");
      if (mentionItem) {
        e.preventDefault();
        mentionItem.click();
        return;
      }
      e.preventDefault();
      void sendChat();
    }
    if (e.key === "Escape") W.chatMentionPop.hidden = true;
  });
  W.btnChatSend.addEventListener("click", () => { void sendChat(); });
  W.btnAutoDigest.addEventListener("click", () => { void toggleAutoDigest(); });
  if (W.btnChatModel) W.btnChatModel.addEventListener("click", () => {
    const c = ws.activeConv;
    if (!c) return;
    if (ws.modelEditOpen === c.id) {
      ws.modelEditOpen = "";
    } else {
      ws.modelDraft = String(c.model || "");
      ws.modelEditOpen = c.id;
    }
    renderChatHeader();
    const input = $("chatModelInput");
    if (input) { input.focus(); input.select(); }
  });
    W.btnDigest.addEventListener("click", () => { void digestActive(); });
  W.btnChatMembers.addEventListener("click", () => {
    if (ws.members.open) closeChatMembers();
    else openChatMembers();
  });
  W.btnRefreshConvs.addEventListener("click", () => { void loadConversations(false); if (ws.activeConv) void openConversation(ws.activeConv.id, true); });

  /* ---- new chat modal ---- */
  function renderNewChatAgents() {
    W.ncAgents.innerHTML = "";
    ws.agents.forEach((a) => {
      if (!a.handle) return;
      const b = document.createElement("button");
      b.type = "button";
      b.className = "nc-agent" + (ws.picked.has(a.handle) ? " is-picked" : "");
      b.title = agentScopeText(a);
      b.innerHTML = '<span class="agent-avatar">' + escHtml(String(a.handle).slice(0, 2)) + '</span><span class="nc-agent-info"><b>' + escHtml(a.display_name || a.handle) + '</b><small>' + escHtml(agentScopeText(a)) + '</small></span>';
      b.addEventListener("click", () => {
        if (ws.picked.has(a.handle)) ws.picked.delete(a.handle); else ws.picked.add(a.handle);
        renderNewChatAgents();
      });
      W.ncAgents.appendChild(b);
    });
  }
  function openNewChat() {
    ws.picked.clear();
    W.ncTitle.value = "";
    renderNewChatAgents();
    W.ncHint.textContent = "选 1 位开始单聊 · 选多位建群聊";
    W.newChatModal.hidden = false;
    setTimeout(() => W.ncTitle.focus(), 30);
  }
  function closeNewChat() { W.newChatModal.hidden = true; }
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && W.newChatModal && !W.newChatModal.hidden) { e.preventDefault(); closeNewChat(); return; }
    if (e.key === "Escape" && W.agentModal && !W.agentModal.hidden) { e.preventDefault(); closeAgentForm(); }
  });
  if (W.btnAgentNew) W.btnAgentNew.addEventListener("click", () => openAgentForm(null));
  if (W.agentModalClose) W.agentModalClose.addEventListener("click", closeAgentForm);
  if (W.afCancel) W.afCancel.addEventListener("click", closeAgentForm);
  if (W.afSave) W.afSave.addEventListener("click", () => { void submitAgentForm(); });
  if (W.afDisable) W.afDisable.addEventListener("click", () => { void disableAgentProfile(ws.agentForm.editHandle); });
  if (W.agentModal) W.agentModal.addEventListener("click", (e) => { if (e.target === W.agentModal) closeAgentForm(); });
  W.btnNewChat.addEventListener("click", openNewChat);
  W.ncClose.addEventListener("click", closeNewChat);
  W.ncCancel.addEventListener("click", closeNewChat);
  W.ncCreate.addEventListener("click", async () => {
    const picked = Array.from(ws.picked);
    if (!picked.length) { W.ncHint.textContent = "请至少选择一位 Agent"; return; }
    W.ncCreate.disabled = true;
    try {
      const kind = picked.length > 1 ? "group" : "dm";
      const title = W.ncTitle.value.trim();
      const body = { kind, members: picked.map((h) => ({ type: "agent", id: h })) };
      if (title) body.title = title;
      const res = await studio("POST", "/conversations", body);
      const id = res && (res.id || (res.conversation && res.conversation.id));
      closeNewChat();
      await loadConversations(true);
      if (id) await openConversation(id);
    } catch (e) {
      W.ncHint.textContent = wsErr(e);
    } finally {
      W.ncCreate.disabled = false;
    }
  });

  /* ---- library ---- */
  function mdToHtml(md) {
    let text = String(md || "").replace(/\r\n/g, "\n");
    const blocks = [];
    text = text.replace(/```([\s\S]*?)```/g, (_, code) => {
      blocks.push(code.replace(/^[A-Za-z0-9_-]+\n/, ""));
      return "\u0000CODE" + (blocks.length - 1) + "\u0000";
    });
    let html = escHtml(text);
    html = html.replace(/^### (.+)$/gm, "<h3>$1</h3>").replace(/^## (.+)$/gm, "<h2>$1</h2>").replace(/^# (.+)$/gm, "<h1>$1</h1>");
    html = html.replace(/^&gt; (.+)$/gm, "<blockquote>$1</blockquote>");
    html = html.replace(/^- (.+)$/gm, "<li>$1</li>");
    html = html.replace(/\*\*([^*]+)\*\*/g, "<b>$1</b>");
    html = html.replace(/`([^`\n]+)`/g, "<code>$1</code>");
    html = html.replace(/\n{2,}/g, "</p><p>").replace(/\n/g, "<br>");
    html = "<p>" + html + "</p>";
    html = html.replace(/\u0000CODE(\d+)\u0000/g, (_, i) => "<pre><code>" + escHtml(blocks[Number(i)]) + "</code></pre>");
    return html;
  }
  async function loadLibrary() {
    if (!ws.lib.spaces.length || !ws.lib.loaded) {
      W.libSpaces.innerHTML = '<div class="ws-loading">加载中…</div>';
      try {
        const res = await studio("GET", "/spaces?limit=200");
        ws.lib.spaces = Array.isArray(res.spaces) ? res.spaces : (Array.isArray(res.data) ? res.data : []);
        ws.lib.spaces = ws.lib.spaces.filter((s) => !(s.slug === "root" && !(s.document_count || s.total_document_count)));
        ws.lib.spaces.sort((a, b) => Number(b.document_count || b.total_document_count || 0) - Number(a.document_count || a.total_document_count || 0));
        ws.lib.loaded = true;
      } catch (e) {
        W.libSpaces.innerHTML = '<div class="ws-error">' + escHtml(wsErr(e)) + "</div>";
        return;
      }
    }
    renderLibSpaces();
    const want = ws.lib.openDocId;
    if (!ws.lib.spaceId && ws.lib.spaces.length) {
      await selectLibSpace(ws.lib.spaces[0].id, want);
    } else if (ws.lib.spaceId) {
      await selectLibSpace(ws.lib.spaceId, want);
    }
  }
  function renderLibSpaces() {
    W.libSpaces.innerHTML = "";
    ws.lib.spaces.forEach((s) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "lib-space" + (ws.lib.spaceId === s.id ? " is-active" : "");
      const count = s.document_count || 0;
      b.innerHTML = "<b>" + escHtml(s.name || s.slug || "未命名") + "</b><span>" + count + "</span>";
      b.addEventListener("click", () => { void selectLibSpace(s.id); });
      W.libSpaces.appendChild(b);
    });
  }
  async function selectLibSpace(spaceId, openDocId) {
    ws.lib.spaceId = spaceId;
    const sp = ws.lib.spaces.find((s) => s.id === spaceId);
    W.libSpaceTitle.textContent = sp ? (sp.name || sp.slug || "文档") : "文档";
    renderLibSpaces();
    W.libDocs.innerHTML = '<div class="ws-loading">加载文档…</div>';
    try {
      const res = await studio("GET", "/spaces/" + encodeURIComponent(spaceId) + "/documents");
      ws.lib.docs = Array.isArray(res.documents) ? res.documents : (Array.isArray(res.data) ? res.data : []);
      renderLibDocs();
      const target = openDocId || ws.lib.openDocId;
      ws.lib.openDocId = "";
      if (target && ws.lib.docs.some((d) => d.id === target)) await openDoc(target);
      else if (ws.lib.docs.length && !ws.lib.docId) await openDoc(ws.lib.docs[0].id);
    } catch (e) {
      W.libDocs.innerHTML = '<div class="ws-error">' + escHtml(wsErr(e)) + "</div>";
    }
  }
  function renderLibDocs() {
    W.libDocs.innerHTML = "";
    const q = ws.lib.query.trim().toLowerCase();
    const list = ws.lib.docs.filter((d) => !q || String(d.title || "").toLowerCase().includes(q) || String(d.slug || "").toLowerCase().includes(q));
    W.libDocCount.textContent = String(list.length);
    if (!list.length) {
      W.libDocs.innerHTML = '<div class="side-conv-empty">' + (ws.lib.docs.length ? "没有匹配的文档" : "这个空间还没有文档") + "</div>";
      return;
    }
    list.forEach((d) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "lib-doc" + (ws.lib.docId === d.id ? " is-active" : "");
      b.innerHTML = "<b>" + escHtml(d.title || d.slug || "未命名") + "</b><small>" + escHtml(fmtTime(d.updated_at)) + (d.head_version ? " · v" + d.head_version : "") + "</small>";
      b.addEventListener("click", () => { void openDoc(d.id); });
      W.libDocs.appendChild(b);
    });
  }
  async function openDoc(id) {
    ws.lib.docId = id;
    renderLibDocs();
    W.libDocTitle.textContent = "加载中…";
    W.libDocMeta.textContent = "";
    W.libDocBody.innerHTML = "";
    try {
      const d = await studio("GET", "/documents/" + encodeURIComponent(id));
      W.libDocTitle.textContent = d.title || d.slug || "未命名文档";
      W.libDocMeta.textContent = (d.slug ? d.slug + " · " : "") + "v" + (d.head_version || 1) + (d.updated_at ? " · " + fmtTime(d.updated_at) : "");
      W.libDocBody.innerHTML = mdToHtml(d.content_markdown || d.content || "");
      W.libDocBody.scrollTop = 0;
    } catch (e) {
      W.libDocTitle.textContent = "无法读取文档";
      W.libDocBody.innerHTML = '<div class="ws-error">' + escHtml(wsErr(e)) + "</div>";
    }
  }
  W.bindLibSearch = null;
  W.libDocSearch.addEventListener("input", (e) => { ws.lib.query = e.target.value || ""; renderLibDocs(); });
  W.btnLibRefresh.addEventListener("click", () => { ws.lib.loaded = false; ws.lib.spaces = []; ws.lib.docId = ""; void loadLibrary(); });

  /* ---- primary nav + workspace boot ---- */
  document.querySelectorAll("#primaryNav a").forEach((a) => {
    a.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      void openWorkspace(a.dataset.view || "chat");
    });
  });
  /* ---- icon rail (immersive redesign chrome) ---- */
  function showNodeView() {
    if (ui.activeWorkspaceRoom) closeSessionWorkspace();
    exitWorkspace();
    setPrimaryActive("");
    setActiveNav("secOverview");
    if (el.main) el.main.scrollTop = 0;
  }
  document.querySelectorAll("#railNav button[data-view]").forEach((b) => {
    b.addEventListener("click", () => {
      const v = b.dataset.view;
      if (v === "node") { showNodeView(); return; }
      void openWorkspace(v);
    });
  });
  const railSearchBtn = document.getElementById("railSearch");
  if (railSearchBtn) railSearchBtn.addEventListener("click", () => openCmdk());
  /* ---- sidebar fold (Ctrl+B) + conversation filter ---- */
  const appEl = document.getElementById("app");
  function setListFolded(folded) {
    if (appEl) appEl.classList.toggle("list-folded", !!folded);
    try { localStorage.setItem("xy.sideFolded", folded ? "1" : "0"); } catch (_) {}
  }
  try {
    if (localStorage.getItem("xy.sideFolded") === "1" && appEl) appEl.classList.add("list-folded");
  } catch (_) {}
  const btnSideFoldEl = document.getElementById("btnSideFold");
  if (btnSideFoldEl) btnSideFoldEl.addEventListener("click", () => setListFolded(true));
  const railUnfoldEl = document.getElementById("railUnfold");
  if (railUnfoldEl) railUnfoldEl.addEventListener("click", () => setListFolded(false));
  window.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && (e.key === "b" || e.key === "B")) {
      e.preventDefault();
      setListFolded(!(appEl && appEl.classList.contains("list-folded")));
    }
  });
  const sideConvSearchEl = document.getElementById("sideConvSearch");
  if (sideConvSearchEl) sideConvSearchEl.addEventListener("input", (e) => {
    ws.convQuery = String(e.target.value || "").trim().toLowerCase();
    renderSideConvs();
  });
  /* ============================================================ refresh loop */
  async function refresh() {
    try {
      const state = await invoke("get_state");
      renderState(state);
    } catch (e) {
      el.capState.textContent = "无法读取状态";
      el.errBox.hidden = false;
      el.errBox.textContent = String(e);
    }
  }

  async function call(fn) {
    try {
      await fn();
    } catch (e) {
      el.errBox.hidden = false;
      el.errBox.textContent = String(e);
    }
    await refresh();
  }

  el.btnStart.addEventListener("click", () => call(() => invoke("start_relay")));
  el.btnStop.addEventListener("click", () => call(() => invoke("stop_relay")));
  el.btnRestart.addEventListener("click", () => call(() => invoke("restart_relay")));

  el.btnRefresh.addEventListener("click", async () => {
    el.btnRefresh.disabled = true;
    await refresh();
    sig.acct = "";
    await loadAccount();
    el.btnRefresh.disabled = false;
    toast("已刷新");
  });

  el.btnCockpit.addEventListener("click", () => call(() => invoke("open_cockpit")));
  el.btnAgentDesk.addEventListener("click", () => { void openWorkspace("chat"); });
  el.btnLibrary.addEventListener("click", () => { void openWorkspace("library"); });
  el.btnConfigDir.addEventListener("click", () => call(() => invoke("open_config_dir")));

  el.chkAutostart.addEventListener("change", () =>
    call(async () => {
      try {
        const res = await invoke("set_autostart", { payload: { enabled: el.chkAutostart.checked } });
        el.chkAutostart.checked = !!res;
        sig.autostart = res;
        toast(res ? "已开启开机自启" : "已关闭开机自启");
      } catch (e) {
        el.chkAutostart.checked = !el.chkAutostart.checked;
        toast(String(e));
      }
    }),
  );

  /* ---- endpoint edit ---- */
  el.btnEditUrl.addEventListener("click", () => {
    el.fUrl.value = (st && st.url) || "";
    el.rowUrl.hidden = true;
    el.rowUrlEdit.hidden = false;
    el.fUrl.focus();
  });
  const closeUrlEdit = () => {
    el.rowUrlEdit.hidden = true;
    el.rowUrl.hidden = false;
  };
  el.btnCancelUrl.addEventListener("click", closeUrlEdit);
  el.btnSaveUrl.addEventListener("click", async () => {
    const url = el.fUrl.value.trim();
    if (!url) return;
    await call(async () => {
      await invoke("save_binding", {
        payload: {
          node_id: (st && (st.node_id || st.hostname)) || "",
          url,
          pat: "",
          projects: ((st && st.projects) || []).map((p) => ({ room: p.room, path: p.path, exists: true })),
        },
      });
      closeUrlEdit();
      sig.acct = "";
      await loadAccount();
      toast("服务地址已保存");
    });
  });

  /* ---- device name edit ---- */
  el.btnEditName.addEventListener("click", () => {
    el.fNodeId.value = (st && st.node_id) || "";
    el.fNodeId.placeholder = `默认使用主机名：${(st && st.hostname) || ""}`;
    el.rowName.hidden = true;
    el.rowNameEdit.hidden = false;
    el.fNodeId.focus();
  });
  const closeNameEdit = () => {
    el.rowNameEdit.hidden = true;
    el.rowName.hidden = false;
  };
  el.btnCancelName.addEventListener("click", closeNameEdit);
  el.btnSaveName.addEventListener("click", async () => {
    const name = el.fNodeId.value.trim();
    await call(async () => {
      await invoke("save_binding", {
        payload: {
          node_id: name,
          url: (st && st.url) || "",
          pat: "",
          projects: ((st && st.projects) || []).map((p) => ({ room: p.room, path: p.path, exists: true })),
        },
      });
      closeNameEdit();
      toast(st && st.running ? "名字已保存 · 重启节点后生效" : "名字已保存");
    });
  });

  /* ---- delete project modal ---- */
  el.dmClose.addEventListener("click", closeDelete);
  el.dmCancel.addEventListener("click", closeDelete);
  el.delModal.addEventListener("click", (e) => {
    if (e.target === el.delModal) closeDelete();
  });
  el.dmBack.addEventListener("click", () => {
    if (del.busy || del.step <= 1) return;
    del.step -= 1;
    el.dmError.hidden = true;
    renderDelete();
  });
  el.dmKnow.addEventListener("change", () => {
    del.also = el.dmKnow.checked;
    renderDelete();
  });
  el.dmInput.addEventListener("input", () => {
    if (del.step === 3) el.dmNext.disabled = del.busy || el.dmInput.value.trim() !== del.room;
  });
  el.dmInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && del.step === 3 && el.dmInput.value.trim() === del.room && !del.busy) {
      void submitDelete();
    }
  });
  /* ---- command palette: Ctrl/Cmd + K ---- */
  const cmdkEl = document.getElementById("cmdk");
  const cmdkInput = document.getElementById("cmdkInput");
  const cmdkList = document.getElementById("cmdkList");
  const cmdkState = { open: false, items: [], active: 0 };
  function cmdkActions() {
    const actions = [
      {
        kind: "action", label: "刷新账号与项目", sub: "重新拉取房间列表与会话概览", keywords: "refresh reload 刷新 同步",
        run: () => { closeCmdk(); toast("正在刷新账号与项目"); void loadAccount(); },
      },
      {
        kind: "action", label: ui.sideProjectsCollapsed ? "展开侧边栏项目列表" : "折叠侧边栏项目列表", sub: "切换侧边栏项目树显示", keywords: "sidebar fold collapse 折叠 展开 侧边栏",
        run: () => {
          closeCmdk();
          ui.sideProjectsCollapsed = !ui.sideProjectsCollapsed;
          try { localStorage.setItem("xy.sideProjectsCollapsed", ui.sideProjectsCollapsed ? "1" : "0"); } catch (_) {}
          renderSideProjects();
        },
      },
      {
        kind: "action", label: "打开指挥台", sub: "在浏览器中打开星屿作战室", keywords: "cockpit war room 指挥台 作战室",
        run: () => { closeCmdk(); void call(() => invoke("open_cockpit")); },
  },
  {
    kind: "action", label: "打开 Agent 台", sub: "桌面内打开 Agent 台（单聊/群聊/@Agent）", keywords: "agent desk chat 会话 聊天 派单 智能体",
    run: () => { closeCmdk(); void openWorkspace("chat"); },
  },
  {
    kind: "action", label: "打开知识库", sub: "桌面内打开星屿知识空间", keywords: "knowledge library docs 知识库 文档 发布",
    run: () => { closeCmdk(); void openWorkspace("library"); },
      },
    ];
    return actions;
  }
  function cmdkCandidates() {
    const rooms = ((acct && acct.ok && acct.rooms) || []).map((r) => ({
      kind: "project",
      label: r.room || "",
      sub: [r.local_path || "", r.workspace_name ? `知识空间 ${r.space_count || 0}` : ""].filter(Boolean).join("  ·  "),
      keywords: `${r.room || ""} ${r.local_path || ""} ${r.workspace_name || ""}`,
      run: () => { closeCmdk(); openSessionWorkspace(r); },
    }));
    return [...rooms, ...cmdkActions()];
  }
  function cmdkFiltered() {
    const q = String(cmdkInput ? cmdkInput.value : "").trim().toLowerCase();
    const tokens = q ? q.split(/\s+/).filter(Boolean) : [];
    const all = cmdkCandidates();
    const matched = tokens.length
      ? all.filter((it) => tokens.every((t) => `${it.label} ${it.sub} ${it.keywords || ""}`.toLowerCase().includes(t)))
      : all.slice(0, 12);
    return matched.slice(0, 40);
  }
  function renderCmdk() {
    if (!cmdkList) return;
    cmdkState.items = cmdkFiltered();
    if (cmdkState.active >= cmdkState.items.length) cmdkState.active = Math.max(0, cmdkState.items.length - 1);
    cmdkList.textContent = "";
    if (!cmdkState.items.length) {
      const empty = document.createElement("div");
      empty.className = "cmdk-empty";
      empty.textContent = "没有匹配的项目或操作";
      cmdkList.appendChild(empty);
      return;
    }
    let lastKind = "";
    cmdkState.items.forEach((it, idx) => {
      if (it.kind !== lastKind) {
        lastKind = it.kind;
        const group = document.createElement("div");
        group.className = "cmdk-group";
        group.textContent = it.kind === "project" ? "项目" : "操作";
        cmdkList.appendChild(group);
      }
      const row = document.createElement("button");
      row.type = "button";
      row.className = "cmdk-item" + (idx === cmdkState.active ? " is-active" : "");
      row.setAttribute("role", "option");
      row.setAttribute("aria-selected", idx === cmdkState.active ? "true" : "false");
      const badge = document.createElement("span");
      badge.className = "cmdk-badge";
      badge.textContent = it.kind === "project" ? "项目" : "操作";
      const main = document.createElement("span");
      main.className = "cmdk-item-main";
      const title = document.createElement("span");
      title.className = "cmdk-item-title";
      title.textContent = it.label;
      const sub = document.createElement("span");
      sub.className = "cmdk-item-sub";
      sub.textContent = it.sub || "";
      main.append(title, sub);
      const enter = document.createElement("span");
      enter.className = "cmdk-item-enter";
      enter.textContent = "↵";
      row.append(badge, main, enter);
      row.addEventListener("mouseenter", () => {
        if (cmdkState.active === idx) return;
        cmdkState.active = idx;
        cmdkList.querySelectorAll(".cmdk-item").forEach((n, i) => n.classList.toggle("is-active", i === idx));
      });
      row.addEventListener("click", () => it.run && it.run());
      cmdkList.appendChild(row);
    });
  }
  function openCmdk() {
    if (!cmdkEl || cmdkState.open) return;
    cmdkState.open = true;
    cmdkState.active = 0;
    cmdkEl.hidden = false;
    if (cmdkInput) {
      cmdkInput.value = "";
      requestAnimationFrame(() => cmdkInput.focus());
    }
    renderCmdk();
  }
  function closeCmdk() {
    if (!cmdkEl || !cmdkState.open) return;
    cmdkState.open = false;
    cmdkEl.hidden = true;
  }
  if (cmdkInput) {
    cmdkInput.addEventListener("input", () => {
      cmdkState.active = 0;
      renderCmdk();
    });
    cmdkInput.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        if (!cmdkState.items.length) return;
        cmdkState.active = (cmdkState.active + 1) % cmdkState.items.length;
        renderCmdk();
        const active = cmdkList.querySelector(".cmdk-item.is-active");
        if (active) active.scrollIntoView({ block: "nearest" });
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        if (!cmdkState.items.length) return;
        cmdkState.active = (cmdkState.active - 1 + cmdkState.items.length) % cmdkState.items.length;
        renderCmdk();
        const active = cmdkList.querySelector(".cmdk-item.is-active");
        if (active) active.scrollIntoView({ block: "nearest" });
      } else if (e.key === "Enter") {
        e.preventDefault();
        const it = cmdkState.items[cmdkState.active];
        if (it && it.run) it.run();
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        closeCmdk();
      }
    });
  }
  if (cmdkEl) {
    cmdkEl.addEventListener("mousedown", (e) => {
      if (e.target === cmdkEl) closeCmdk();
    });
  }
  const btnCmdk = document.getElementById("btnCmdk");
  if (btnCmdk) btnCmdk.addEventListener("click", () => openCmdk());
  window.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      if (cmdkState.open) closeCmdk();
      else openCmdk();
      return;
    }
    if (e.key === "Escape" && cmdkState.open) {
      e.preventDefault();
      closeCmdk();
      return;
    }
    if (e.key === "Escape" && ui.sessionDelete) {
      e.preventDefault();
      closeSessionDeleteConfirm();
      return;
    }
    if (e.key === "Escape" && ui.activeWorkspaceRoom) {
      e.preventDefault();
      closeSessionWorkspace();
      return;
    }
    if (e.key === "Escape" && !el.delModal.hidden) {
      e.preventDefault();
      closeDelete();
    }
  });
  el.dmNext.addEventListener("click", () => {
    if (del.busy || !del.room) return;
    if (del.step === 1) {
      del.step = 2;
      renderDelete();
    } else if (del.step === 2) {
      if (del.also) {
        del.step = 3;
        el.dmError.hidden = true;
        renderDelete();
        requestAnimationFrame(() => el.dmInput.focus());
      } else {
        void submitDelete();
      }
    } else if (el.dmInput.value.trim() === del.room) {
      void submitDelete();
    }
  });

  /* ---- cli probe ---- */
  el.btnProbe.addEventListener("click", () =>
    call(async () => {
      el.btnProbe.disabled = true;
      el.btnProbe.textContent = "探测中…";
      try {
        await invoke("refresh_clis");
        sig.clis = "";
      } finally {
        el.btnProbe.disabled = false;
        el.btnProbe.textContent = "重新探测";
      }
    }),
  );

  /* ---- nav ---- */
  function setActiveNav(id) {
    el.nav.querySelectorAll("a").forEach((a) => a.classList.toggle("is-active", a.dataset.target === id));
  }
  el.nav.querySelectorAll("a").forEach((a) => {
    a.addEventListener("click", (ev) => {
      ev.preventDefault();
      if (ui.activeWorkspaceRoom) closeSessionWorkspace();
      exitWorkspace();
      setPrimaryActive("");
      const target = document.getElementById(a.dataset.target);
      if (!target) return;
      setActiveNav(a.dataset.target);
      target.scrollIntoView({ behavior: "smooth", block: "start" });
    });
  });
  const sideProjToggle = document.getElementById("sideProjToggle");
  if (sideProjToggle) {
    sideProjToggle.addEventListener("click", () => {
      ui.sideProjectsCollapsed = !ui.sideProjectsCollapsed;
      try { localStorage.setItem("xy.sideProjectsCollapsed", ui.sideProjectsCollapsed ? "1" : "0"); } catch (_) {}
      renderSideProjects();
    });
  }
  const projSearch = document.getElementById("projSearch");
  if (projSearch) {
    projSearch.addEventListener("input", (e) => {
      ui.projQuery = e.target.value || "";
      ui.projPage = 1;
      renderProjects();
    });
  }
  const sideProjSearch = document.getElementById("sideProjSearch");
  if (sideProjSearch) {
    sideProjSearch.addEventListener("input", (e) => {
      ui.sideProjectQuery = e.target.value || "";
      ui.sideProjectLimit = 8;
      renderSideProjects();
    });
  }
  let scrollTick = 0;
  el.main.addEventListener("scroll", () => {
    if (scrollTick || ui.activeWorkspaceRoom) return;
    scrollTick = requestAnimationFrame(() => {
      scrollTick = 0;
      const ids = ["secOverview", "secProjects", "secClis", "secLogs"];
      const top = el.main.scrollTop + 110;
      let current = ids[0];
      for (const id of ids) {
        const node = document.getElementById(id);
        if (node && node.offsetTop <= top) current = id;
      }
      setActiveNav(current);
    });
  });

  /* boot: Codex/Claude-style Agent desk is the default surface */
  setNodeNavActive("");
  void openWorkspace("chat");

  (async function loop() {
    await refresh();
    setTimeout(loop, 1500);
  })();
})();