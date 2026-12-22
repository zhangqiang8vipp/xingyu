(() => {
  const T = window.__TAURI__;
  const invoke = (cmd, args) => T.core.invoke(cmd, args);

  const $ = (id) => document.getElementById(id);
  const el = {
    hero: $("secRuntime"),
    statusTitle: $("statusTitle"),
    statusSub: $("statusSub"),
    endpointText: $("endpointText"),
    verText: $("verText"),
    runnerText: $("runnerText"),
    errBox: $("errBox"),
    btnStart: $("btnStart"),
    btnStop: $("btnStop"),
    btnRestart: $("btnRestart"),
    fNodeId: $("fNodeId"),
    fUrl: $("fUrl"),
    fPat: $("fPat"),
    patState: $("patState"),
    projList: $("projList"),
    btnAddProj: $("btnAddProj"),
    btnSave: $("btnSave"),
    saveNote: $("saveNote"),
    cliList: $("cliList"),
    btnProbe: $("btnProbe"),
    cliSummary: $("cliSummary"),
    logBox: $("logBox"),
    logHint: $("logHint"),
    btnCockpit: $("btnCockpit"),
    btnConfigDir: $("btnConfigDir"),
    chkAutostart: $("chkAutostart"),
    nav: $("nav"),
    main: $("xnMain"),
  };

  const CHECK_SVG =
    '<svg viewBox="0 0 24 24"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg>';
  const DASH_SVG = '<svg viewBox="0 0 24 24"><path d="M7 12h10"/></svg>';

  let dirty = false;
  let projDirty = false;
  let firstLoad = true;
  let firstLog = true;
  const sig = { status: "", clis: "", projects: "", logs: "", pat: "", autostart: null };

  function markDirty() {
    dirty = true;
    setSaveNote("有未保存的修改", "var(--warn)");
  }

  function setSaveNote(text, color) {
    el.saveNote.textContent = text;
    el.saveNote.style.color = color || "var(--ok)";
  }

  ["fNodeId", "fUrl", "fPat"].forEach((k) => el[k].addEventListener("input", markDirty));

  function fmtUptime(sec) {
    sec = Math.max(0, sec | 0);
    const h = Math.floor(sec / 3600);
    const m = Math.floor((sec % 3600) / 60);
    const s = sec % 60;
    const pad = (n) => String(n).padStart(2, "0");
    return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
  }

  function hostOf(url) {
    try {
      return new URL(url).host;
    } catch (_) {
      return (url || "").replace(/^https?:\/\//, "").replace(/\/mcp\/?$/, "");
    }
  }

  /* ---------------- projects ---------------- */
  function addProjectRow(room = "", path = "") {
    const row = document.createElement("div");
    row.className = "proj-row";
    const iRoom = document.createElement("input");
    iRoom.type = "text";
    iRoom.placeholder = "房间名，如 xingyu";
    iRoom.value = room;
    iRoom.dataset.role = "room";
    const iPath = document.createElement("input");
    iPath.type = "text";
    iPath.placeholder = "本地仓库目录，如 D:\\ai\\xingyu";
    iPath.value = path;
    iPath.dataset.role = "path";
    const del = document.createElement("button");
    del.type = "button";
    del.className = "proj-del";
    del.title = "移除这行";
    del.textContent = "×";
    del.addEventListener("click", () => {
      row.remove();
      projDirty = true;
      markDirty();
    });
    [iRoom, iPath].forEach((inp) =>
      inp.addEventListener("input", () => {
        projDirty = true;
        markDirty();
      }),
    );
    row.append(iRoom, iPath, del);
    el.projList.appendChild(row);
    return row;
  }

  el.btnAddProj.addEventListener("click", () => {
    projDirty = true;
    markDirty();
    const row = addProjectRow();
    row.querySelector('input[data-role="room"]').focus();
  });

  function renderProjects(projects) {
    if (projDirty) return;
    const s = JSON.stringify(projects);
    if (s === sig.projects) return;
    const active = document.activeElement;
    if (active && el.projList.contains(active)) return;
    sig.projects = s;
    el.projList.innerHTML = "";
    if (!projects.length) {
      addProjectRow("", "");
      return;
    }
    projects.forEach((p) => addProjectRow(p.room, p.path));
  }

  /* ---------------- cli ---------------- */
  function renderClis(clis) {
    const list = clis && clis.length ? clis : [{ name: "(尚未探测)", ok: false, note: "" }];
    const s = JSON.stringify(list);
    if (s === sig.clis) return;
    sig.clis = s;
    const okCount = list.filter((c) => c.ok).length;
    el.cliSummary.textContent =
      list.length > 1 ? `${okCount} / ${list.length} 已就绪 · 本机 PATH 探测` : "探测中…";
    el.cliList.innerHTML = "";
    list.forEach((c) => {
      const li = document.createElement("li");
      li.className = "cli " + (c.ok ? "is-ok" : "is-miss");
      const dot = document.createElement("span");
      dot.className = "dot";
      dot.innerHTML = c.ok ? CHECK_SVG : DASH_SVG;
      const meta = document.createElement("div");
      meta.className = "meta";
      const strong = document.createElement("strong");
      strong.textContent = c.name;
      const small = document.createElement("small");
      small.textContent = c.note || (c.ok ? "ready" : "未安装");
      small.title = small.textContent;
      meta.append(strong, small);
      li.append(dot, meta);
      el.cliList.appendChild(li);
    });
  }

  /* ---------------- logs ---------------- */
  function renderLogs(lines) {
    const joined = lines.join("\n");
    if (joined === sig.logs) return;
    const nearBottom =
      el.logBox.scrollHeight - el.logBox.scrollTop - el.logBox.clientHeight < 40;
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
          if (raw === "[relay:err]" || /失败|错误|error|Traceback/i.test(line)) {
            span.className = "ln is-err";
          }
          tag.textContent = raw + " ";
          span.appendChild(tag);
        }
        span.appendChild(document.createTextNode(m[3]));
      }
      frag.appendChild(span);
    });
    el.logBox.appendChild(frag);
    el.logHint.textContent = `${lines.length} 行 · 最近 ${Math.min(lines.length, 200)} 行显示`;
    if (nearBottom || firstLog) el.logBox.scrollTop = el.logBox.scrollHeight;
    firstLog = false;
  }

  /* ---------------- main render ---------------- */
  function render(state) {
    // hero status
    const mode = state.running ? "on" : state.error ? "err" : "off";
    if (mode !== sig.status) {
      sig.status = mode;
      el.hero.dataset.status = mode;
    }
    const nodeLabel = state.node_id || "未命名节点";
    const title = state.running ? "运行中" : state.error ? "启动受阻" : "未运行";
    const sub = state.running
      ? `已运行 ${fmtUptime(state.uptime_secs)}${state.relay_pid ? " · PID " + state.relay_pid : ""} · ${nodeLabel}`
      : state.error
        ? "查看下方提示并修正绑定后重试"
        : `已停止 · ${nodeLabel} · 点击「启动节点」接入星屿`;
    if (el.statusTitle.textContent !== title) el.statusTitle.textContent = title;
    if (el.statusSub.textContent !== sub) el.statusSub.textContent = sub;

    const host = hostOf(state.url);
    if (el.endpointText.textContent !== host) {
      el.endpointText.textContent = host;
      el.endpointText.title = state.url;
    }
    if (el.verText.textContent !== "v" + state.version) el.verText.textContent = "v" + state.version;
    if (el.runnerText.textContent !== state.runner) {
      el.runnerText.textContent = state.runner;
      el.runnerText.title = state.runner;
    }

    // error box
    if (state.error) {
      if (el.errBox.textContent !== state.error) el.errBox.textContent = state.error;
      el.errBox.hidden = false;
    } else if (!el.errBox.hidden) {
      el.errBox.hidden = true;
    }

    el.btnStart.disabled = state.running;
    el.btnStop.disabled = !state.running;
    el.btnStart.classList.toggle("is-primary", !state.running);
    el.btnRestart.classList.toggle("is-primary", state.running);

    // binding fields (don't clobber unsaved edits)
    if (!dirty || firstLoad) {
      if (el.fNodeId.value !== (state.node_id || "")) el.fNodeId.value = state.node_id || "";
      if (el.fUrl.value !== (state.url || "")) el.fUrl.value = state.url || "";
    }
    const patLabel = state.has_pat ? "已配置 " + state.pat_tail : "未配置";
    if (sig.pat !== patLabel) {
      sig.pat = patLabel;
      el.patState.textContent = patLabel;
      el.patState.className = state.has_pat ? "is-ok" : "is-miss";
    }

    renderProjects(state.projects || []);
    renderClis(state.clis || []);
    renderLogs(state.logs || []);

    // autostart
    if (sig.autostart !== state.autostart) {
      el.chkAutostart.checked = !!state.autostart;
      sig.autostart = state.autostart;
    }
    firstLoad = false;
  }

  async function refresh() {
    try {
      const state = await invoke("get_state");
      render(state);
    } catch (e) {
      el.hero.dataset.status = "err";
      el.statusTitle.textContent = "无法读取状态";
      el.statusSub.textContent = String(e);
    }
  }

  async function call(fn) {
    try {
      await fn();
    } catch (e) {
      setSaveNote(String(e), "var(--err)");
    }
    await refresh();
  }

  function errNote(e) {
    el.errBox.hidden = false;
    el.errBox.textContent = String(e);
  }

  el.btnStart.addEventListener("click", () =>
    call(async () => {
      try {
        await invoke("start_relay");
      } catch (e) {
        errNote(e);
      }
    }),
  );
  el.btnStop.addEventListener("click", () => call(() => invoke("stop_relay")));
  el.btnRestart.addEventListener("click", () =>
    call(async () => {
      try {
        await invoke("restart_relay");
      } catch (e) {
        errNote(e);
      }
    }),
  );

  el.btnSave.addEventListener("click", () =>
    call(async () => {
      const projects = [];
      el.projList.querySelectorAll(".proj-row").forEach((row) => {
        const room = row.querySelector('input[data-role="room"]').value.trim();
        const path = row.querySelector('input[data-role="path"]').value.trim();
        if (room || path) projects.push({ room, path, exists: true });
      });
      await invoke("save_binding", {
        payload: {
          node_id: el.fNodeId.value.trim(),
          url: el.fUrl.value.trim(),
          pat: el.fPat.value.trim(),
          projects,
        },
      });
      el.fPat.value = "";
      dirty = false;
      projDirty = false;
      setSaveNote("已保存 · 重启节点后生效", "var(--ok)");
    }),
  );

  el.btnProbe.addEventListener("click", () =>
    call(async () => {
      el.btnProbe.disabled = true;
      el.btnProbe.textContent = "探测中…";
      try {
        const clis = await invoke("refresh_clis");
        renderClis(clis);
      } finally {
        el.btnProbe.disabled = false;
        el.btnProbe.textContent = "重新探测";
      }
    }),
  );

  el.btnCockpit.addEventListener("click", () => call(() => invoke("open_cockpit")));
  el.btnConfigDir.addEventListener("click", () => call(() => invoke("open_config_dir")));

  el.chkAutostart.addEventListener("change", () =>
    call(async () => {
      const res = await invoke("set_autostart", {
        payload: { enabled: el.chkAutostart.checked },
      });
      el.chkAutostart.checked = !!res;
      sig.autostart = res;
    }),
  );

  /* ---------------- nav ---------------- */
  el.nav.querySelectorAll("a").forEach((a) => {
    a.addEventListener("click", (ev) => {
      ev.preventDefault();
      const target = document.getElementById(a.dataset.target);
      if (!target) return;
      setActiveNav(a.dataset.target);
      target.scrollIntoView({ behavior: "smooth", block: "start" });
    });
  });

  function setActiveNav(id) {
    el.nav.querySelectorAll("a").forEach((a) => {
      a.classList.toggle("is-active", a.dataset.target === id);
    });
  }

  let scrollTick = 0;
  el.main.addEventListener("scroll", () => {
    if (scrollTick) return;
    scrollTick = requestAnimationFrame(() => {
      scrollTick = 0;
      const ids = ["secRuntime", "secBinding", "secClis", "secLogs"];
      const top = el.main.scrollTop + 90;
      let current = ids[0];
      for (const id of ids) {
        const node = document.getElementById(id);
        if (node && node.offsetTop <= top) current = id;
      }
      setActiveNav(current);
    });
  });

  // 每轮等上一轮结束再排下一轮：刷新期间不堆叠请求
  (async function loop() {
    await refresh();
    setTimeout(loop, 1500);
  })();
})();