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
  };

  const CHECK_SVG = '<svg viewBox="0 0 24 24"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg>';
  const DASH_SVG = '<svg viewBox="0 0 24 24"><path d="M7 12h10"/></svg>';

  // 各 CLI 适配器的品牌配色与 SVG 图标（icons/agents/*.svg）
  const AGENT_BRANDS = {
    claude: { color: "#D97757", icon: "claude" },
    "claude-us": { color: "#D97757", icon: "claude" },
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
  };
  function brandOf(name) {
    const k = String(name || "").toLowerCase();
    if (AGENT_BRANDS[k]) return AGENT_BRANDS[k];
    if (k.includes("claude")) return AGENT_BRANDS.claude;
    if (k.includes("codex") || k.includes("openai") || k.includes("gpt")) return AGENT_BRANDS.codex;
    if (k.includes("gemini")) return AGENT_BRANDS.gemini;
    if (k.includes("antigravity")) return AGENT_BRANDS.agy;
    if (k.includes("grok")) return AGENT_BRANDS.grok;
    if (k.includes("deepseek") || k.includes("dsh")) return AGENT_BRANDS.dsh;
    if (k.includes("qwen") || k.includes("通义")) return AGENT_BRANDS.qwen;
    if (k.includes("kimi") || k.includes("moonshot")) return AGENT_BRANDS.kimi;
    if (k.includes("hermes") || k.includes("nous")) return AGENT_BRANDS.hermes;
    return { color: "#7C8798", icon: "agent" };
  }

  let st = null; // get_state 结果
  let acct = null; // fetch_account 结果
  let acctLoading = false;
  const ui = { editPat: false, patBusy: false, connectErr: "", showAll: false };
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
    if (!acct) renderAccount();
    try {
      acct = await invoke("fetch_account");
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
        const res = await invoke("fetch_account");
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
  }

  function roomTag(text, cls) {
    const t = document.createElement("span");
    t.className = "tag " + cls;
    t.textContent = text;
    return t;
  }

  function renderProjectRows(rooms, enabledCount) {
    el.projList.textContent = "";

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
      sig.projects = "";
      return;
    }

    const limit = 5;
    const shown = ui.showAll ? rooms : rooms.slice(0, limit);
    const hiddenCount = rooms.length - shown.length;

    shown.forEach((room) => el.projList.appendChild(buildProjectRow(room)));

    if (hiddenCount > 0 || ui.showAll) {
      const exp = document.createElement("button");
      exp.type = "button";
      exp.className = "prow-expand";
      exp.textContent = ui.showAll ? "收起部分房间" : `展开其余 ${hiddenCount} 个项目`;
      exp.addEventListener("click", () => {
        ui.showAll = !ui.showAll;
        renderProjects();
      });
      el.projList.appendChild(exp);
    }
    sig.projects = JSON.stringify(rooms.map((r) => [r.room, r.enabled, r.local_path, r.source, r.has_relay]));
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

    const sub = document.createElement("div");
    sub.className = "prow-sub" + (room.local_path ? " path" : "");
    sub.textContent = room.local_path || "本机未找到同名目录 — 打开开关后选择文件夹";
    sub.title = room.local_path || "";

    main.append(title, sub);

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

    row.append(sw, main, actions);
    return row;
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
    const joined = lines.join("\n");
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
    el.logHint.textContent = `${lines.length} 行`;
    if (nearBottom || first) el.logBox.scrollTop = el.logBox.scrollHeight;
  }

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
      const target = document.getElementById(a.dataset.target);
      if (!target) return;
      setActiveNav(a.dataset.target);
      target.scrollIntoView({ behavior: "smooth", block: "start" });
    });
  });
  let scrollTick = 0;
  el.main.addEventListener("scroll", () => {
    if (scrollTick) return;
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

  (async function loop() {
    await refresh();
    setTimeout(loop, 1500);
  })();
})();