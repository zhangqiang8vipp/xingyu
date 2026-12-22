(() => {
  const T = window.__TAURI__;
  const invoke = (cmd, args) => T.core.invoke(cmd, args);

  const $ = (id) => document.getElementById(id);
  const el = {
    statusPill: $("statusPill"),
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
    logBox: $("logBox"),
    logHint: $("logHint"),
    btnCockpit: $("btnCockpit"),
    btnConfigDir: $("btnConfigDir"),
    chkAutostart: $("chkAutostart"),
  };

  let dirty = false;
  let projDirty = false;
  let lastLogs = "";
  let firstLoad = true;

  function markDirty() {
    dirty = true;
    el.saveNote.textContent = "有未保存的修改";
    el.saveNote.style.color = "var(--ask)";
  }

  ["fNodeId", "fUrl", "fPat"].forEach((k) => {
    el[k].addEventListener("input", markDirty);
  });

  function addProjectRow(room = "", path = "") {
    const row = document.createElement("div");
    row.className = "xn-proj-row";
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
    del.className = "xn-proj-del";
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
    const active = document.activeElement;
    if (active && el.projList.contains(active)) return;
    el.projList.innerHTML = "";
    if (!projects.length) {
      addProjectRow("", "");
      projDirty = false;
      return;
    }
    projects.forEach((p) => addProjectRow(p.room, p.path));
  }

  function renderClis(clis) {
    el.cliList.innerHTML = "";
    const list = clis && clis.length ? clis : [{ name: "(尚未探测)", ok: false, note: "" }];
    list.forEach((c) => {
      const li = document.createElement("li");
      li.className = "xn-cli " + (c.ok ? "is-ok" : "is-miss");
      const dot = document.createElement("i");
      const name = document.createElement("strong");
      name.textContent = c.name;
      const note = document.createElement("small");
      note.textContent = c.note || "";
      note.title = c.note || "";
      li.append(dot, name, note);
      el.cliList.appendChild(li);
    });
  }

  function render(state) {
    // status pill
    el.statusPill.className = "xn-pill " + (state.running ? "is-on" : state.error ? "is-err" : "is-off");
    el.statusPill.innerHTML =
      "<i></i><b>" + (state.running ? "节点运行中" : state.error ? "未运行" : "已停止") + "</b>";
    el.verText.textContent = "v" + state.version;
    el.runnerText.textContent = state.runner;

    if (state.error) {
      el.errBox.hidden = false;
      el.errBox.textContent = state.error;
    } else {
      el.errBox.hidden = true;
    }

    el.btnStart.disabled = state.running;
    el.btnStop.disabled = !state.running;

    // binding fields (don't clobber unsaved edits)
    if (!dirty || firstLoad) {
      el.fNodeId.value = state.node_id || "";
      el.fUrl.value = state.url || "";
      el.patState.textContent = state.has_pat ? "已配置 " + state.pat_tail : "未配置";
      el.patState.className = state.has_pat ? "is-ok" : "is-miss";
    }
    renderProjects(state.projects || []);
    renderClis(state.clis || []);

    // logs
    const logs = (state.logs || []).join("\n");
    if (logs !== lastLogs) {
      const nearBottom =
        el.logBox.scrollHeight - el.logBox.scrollTop - el.logBox.clientHeight < 40;
      el.logBox.textContent = logs || "（暂无日志）";
      el.logHint.textContent = (state.logs || []).length + " 行";
      if (nearBottom) el.logBox.scrollTop = el.logBox.scrollHeight;
      lastLogs = logs;
    }

    // autostart checkbox
    if (document.activeElement !== el.chkAutostart) {
      el.chkAutostart.checked = !!state.autostart;
    }
    firstLoad = false;
  }

  async function refresh() {
    try {
      const state = await invoke("get_state");
      render(state);
    } catch (e) {
      el.statusPill.className = "xn-pill is-err";
      el.statusPill.innerHTML = "<i></i><b>无法读取状态</b>";
      el.errBox.hidden = false;
      el.errBox.textContent = String(e);
    }
  }

  async function call(fn) {
    try {
      await fn();
    } catch (e) {
      el.saveNote.textContent = String(e);
      el.saveNote.style.color = "var(--err)";
    }
    await refresh();
  }

  el.btnStart.addEventListener("click", () =>
    call(async () => {
      try {
        await invoke("start_relay");
      } catch (e) {
        el.errBox.hidden = false;
        el.errBox.textContent = String(e);
      }
    }),
  );
  el.btnStop.addEventListener("click", () => call(() => invoke("stop_relay")));
  el.btnRestart.addEventListener("click", () =>
    call(async () => {
      try {
        await invoke("restart_relay");
      } catch (e) {
        el.errBox.hidden = false;
        el.errBox.textContent = String(e);
      }
    }),
  );

  el.btnSave.addEventListener("click", () =>
    call(async () => {
      const projects = [];
      el.projList.querySelectorAll(".xn-proj-row").forEach((row) => {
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
      el.saveNote.textContent = "已保存 · 重启节点后生效";
      el.saveNote.style.color = "var(--ok)";
    }),
  );

  el.btnProbe.addEventListener("click", () =>
    call(async () => {
      const clis = await invoke("refresh_clis");
      renderClis(clis);
    }),
  );

  el.btnCockpit.addEventListener("click", () => call(() => invoke("open_cockpit")));
  el.btnConfigDir.addEventListener("click", () => call(() => invoke("open_config_dir")));

  el.chkAutostart.addEventListener("change", () =>
    call(async () => {
      await invoke("set_autostart", { payload: { enabled: el.chkAutostart.checked } });
    }),
  );

  (async function loop() {
    await refresh();
    setTimeout(loop, 1300);
  })();
})();