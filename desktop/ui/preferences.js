/* =========================================================================
   星屿 XINGYU — Read-Only Worktree Split Diff Sheet (◫),
   Authentic macOS Preferences Window (⌘,) & Instant 0ms Spotlight (⌘K)
========================================================================= */
(function (root) {
  "use strict";

  const { I, bSvg, esc, resolveCliBrand, getModelsForBrand, fmtUptime, fmtTimeShort } = root.XYIcons;
  const Bridge = root.XYBridge;
  const S = () => root.XYApp;

  const state = {
    diffOpen: false,
    diffMode: "split",
    diffSource: "",
    diffData: null,
    diffFileIdx: 0,
    diffFileQuery: "",
    prefOpen: false,
    prefTab: "general",
    spotOpen: false,
    spotIdx: 0,
    spotItems: [],
  };

  /* -----------------------------------------------------------------------
     Worktree & Message File Diff Sheet (STRICTLY READ-ONLY: zero accept/revert)
  ----------------------------------------------------------------------- */
  async function openDiffSheet(preferredSource) {
    state.diffOpen = true;
    document.getElementById("diffSheetBackdrop").hidden = false;
    const sel = document.getElementById("diffSourceSelect");
    const app = S();
    const projects = (app.localState && app.localState.projects) || [];
    const msgDiffs = root.XYChat ? root.XYChat.getExtractedDiffs() : [];

    let opts = projects.map((p) => `<option value="${esc(p.path)}">本地 Worktree · ${esc(p.room)}</option>`);
    if (msgDiffs.length) opts.push(`<option value="messages">当前会话代码差异 (${msgDiffs.length})</option>`);
    if (!opts.length) opts.push(`<option value="messages">无绑定本地目录</option>`);
    sel.innerHTML = opts.join("");

    if (preferredSource && preferredSource !== "auto") {
      state.diffSource = preferredSource;
    } else {
      const conv = app.conversations.find((c) => c.id === app.activeConvId);
      const matchProj = conv && projects.find((p) => p.room.toLowerCase() === String(conv.room || "").toLowerCase());
      state.diffSource = matchProj ? matchProj.path : (projects[0] ? projects[0].path : "messages");
    }
    sel.value = state.diffSource;
    await loadDiffData();
  }

  async function loadDiffData() {
    const branchEl = document.getElementById("diffBranchPill");
    const filesEl = document.getElementById("diffFiles");
    const canvasEl = document.getElementById("diffCanvas");
    if (!filesEl || !canvasEl) return;

    if (state.diffSource === "messages") {
      const files = (root.XYChat && root.XYChat.getExtractedDiffs()) || [];
      state.diffData = { branch: "会话摘录", files };
      branchEl.textContent = "会话摘录";
      state.diffFileIdx = 0;
      renderDiffView();
      return;
    }
    filesEl.innerHTML = `<div class="empty-block">正在读取 Git Diff…</div>`;
    try {
      const data = await Bridge.getProjectGitDiff(state.diffSource);
      state.diffData = data;
      branchEl.textContent = `${data.branch || "HEAD"} · ${(data.worktrees || []).length || 1} 工作树`;
      state.diffFileIdx = 0;
      renderDiffView();
    } catch (err) {
      filesEl.innerHTML = `<div class="empty-block">${esc(err.message)}</div>`;
      canvasEl.innerHTML = `<div class="empty-block" style="margin:auto">无法读取该目录的 Git 修改</div>`;
    }
  }

  function pairSplitRows(rows) {
    // Pair contiguous del / add hunks line-by-line with transparent spacer cells for perfect alignment.
    const out = [];
    let i = 0;
    while (i < rows.length) {
      const r = rows[i];
      if (r.t === "ctx" || r.t === "hunk") { out.push({ left: r, right: r }); i++; continue; }
      const dels = [];
      const adds = [];
      while (i < rows.length && rows[i].t === "del") dels.push(rows[i++]);
      while (i < rows.length && rows[i].t === "add") adds.push(rows[i++]);
      const n = Math.max(dels.length, adds.length);
      for (let k = 0; k < n; k++) {
        out.push({ left: dels[k] || null, right: adds[k] || null });
      }
    }
    return out;
  }

  function tokenizeDiffLine(str) {
    return String(str || "").match(/[\u4e00-\u9fa5]+|[A-Za-z0-9_]+|\s+|./g) || [];
  }

  function diffWordsInline(oldStr, newStr) {
    if (oldStr === newStr) return { leftHtml: esc(oldStr), rightHtml: esc(newStr) };
    const a = tokenizeDiffLine(oldStr);
    const b = tokenizeDiffLine(newStr);
    // Prefix/suffix trimming keeps LCS fast even on long lines.
    let pre = 0;
    while (pre < a.length && pre < b.length && a[pre] === b[pre]) pre++;
    let suf = 0;
    while (suf < a.length - pre && suf < b.length - pre && a[a.length - 1 - suf] === b[b.length - 1 - suf]) suf++;
    const aMid = a.slice(pre, a.length - suf);
    const bMid = b.slice(pre, b.length - suf);
    const commonPre = esc(a.slice(0, pre).join(""));
    const commonSuf = esc(a.slice(a.length - suf).join(""));
    if (aMid.length * bMid.length > 2500) {
      return {
        leftHtml: `${commonPre}${aMid.length ? `<del class="d2h-word-del">${esc(aMid.join(""))}</del>` : ""}${commonSuf}`,
        rightHtml: `${commonPre}${bMid.length ? `<ins class="d2h-word-ins">${esc(bMid.join(""))}</ins>` : ""}${commonSuf}`,
      };
    }
    const m = aMid.length;
    const n = bMid.length;
    const dp = Array.from({ length: m + 1 }, () => new Uint16Array(n + 1));
    for (let i = m - 1; i >= 0; i--) {
      for (let j = n - 1; j >= 0; j--) {
        dp[i][j] = aMid[i] === bMid[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
      }
    }
    const leftParts = [];
    const rightParts = [];
    let i = 0;
    let j = 0;
    while (i < m || j < n) {
      if (i < m && j < n && aMid[i] === bMid[j]) {
        const s = esc(aMid[i]);
        leftParts.push(s);
        rightParts.push(s);
        i++; j++;
      } else if (i < m && (j === n || dp[i + 1][j] >= dp[i][j + 1])) {
        leftParts.push(`<del class="d2h-word-del">${esc(aMid[i++])}</del>`);
      } else {
        rightParts.push(`<ins class="d2h-word-ins">${esc(bMid[j++])}</ins>`);
      }
    }
    return {
      leftHtml: `${commonPre}${leftParts.join("")}${commonSuf}`,
      rightHtml: `${commonPre}${rightParts.join("")}${commonSuf}`,
    };
  }

  function renderDiffView() {
    const filesEl = document.getElementById("diffFiles");
    const canvasEl = document.getElementById("diffCanvas");
    const totalsEl = document.getElementById("diffSummaryTotals");
    const allFiles = (state.diffData && state.diffData.files) || [];
    const q = (state.diffFileQuery || "").toLowerCase().trim();
    const files = q ? allFiles.filter((f) => String(f.path || "").toLowerCase().includes(q)) : allFiles;
    const totalAdd = allFiles.reduce((s, f) => s + (Number(f.add) || 0), 0);
    const totalDel = allFiles.reduce((s, f) => s + (Number(f.del) || 0), 0);
    if (totalsEl) {
      totalsEl.innerHTML = allFiles.length
        ? `<span>${allFiles.length} 个文件</span><span class="add">+${totalAdd}</span><span class="del">-${totalDel}</span>`
        : "";
    }
    document.querySelectorAll("[data-diffmode]").forEach((b) => b.classList.toggle("active", b.dataset.diffmode === state.diffMode));
    if (!files.length) {
      filesEl.innerHTML = `<div class="empty-block">${q ? "无匹配文件" : "工作树干净<br>无未提交改动"}</div>`;
      canvasEl.innerHTML = `<div class="empty-block" style="margin:auto">${q ? "请调整筛选关键词" : "当前没有检测到文件修改"}</div>`;
      return;
    }
    state.diffFileIdx = Math.max(0, Math.min(state.diffFileIdx, files.length - 1));
    filesEl.innerHTML = files.map((f, i) => {
      const fullPath = String(f.path || "");
      const parts = fullPath.split("/");
      const base = parts.pop() || fullPath;
      const dir = parts.join("/");
      return `<button class="diff-file-row${i === state.diffFileIdx ? " active" : ""}" data-dfi="${i}" title="${esc(fullPath)}">
        <span class="diff-tag ${f.tag === "A" ? "a" : f.tag === "D" ? "d" : "m"}">${esc(f.tag || "M")}</span>
        <span style="flex:1;min-width:0;display:flex;flex-direction:column;text-align:left">
          <span class="trunc mono" style="font-size:0.75rem;font-weight:500">${esc(base)}</span>
          ${dir ? `<span class="trunc mono muted-note" style="font-size:0.75rem">${esc(dir)}</span>` : ""}
        </span>
        <span class="diff-stat-mini"><span class="add">+${f.add || 0}</span><span class="del">-${f.del || 0}</span></span>
      </button>`;
    }).join("");
    filesEl.querySelectorAll("[data-dfi]").forEach((b) => {
      b.onclick = () => { state.diffFileIdx = Number(b.dataset.dfi); renderDiffView(); };
    });

    const cur = files[state.diffFileIdx];
    const rows = cur.rows || [];
    const pairs = pairSplitRows(rows);
    const narrow = window.innerWidth < 960;
    const hintBar = (narrow && state.diffMode === "split")
      ? `<div class="diff-narrow-hint"><span>当前窗口较窄，建议切换为逐行视图以减少横向滚动</span><button class="btn-xs" id="btnSwitchUnifiedNow">切换逐行</button></div>`
      : "";

    if (state.diffMode === "unified") {
      const rendered = [];
      pairs.forEach((p) => {
        if (p.left && p.right && p.left.t === "del" && p.right.t === "add") {
          const w = diffWordsInline(p.left.c, p.right.c);
          rendered.push(`<div class="ud-row del"><span class="ud-ln">${p.left.o ?? ""}</span><span class="ud-ln"></span><span class="ud-sig">-</span><span class="ud-code">${w.leftHtml}</span></div>`);
          rendered.push(`<div class="ud-row add"><span class="ud-ln"></span><span class="ud-ln">${p.right.n ?? ""}</span><span class="ud-sig">+</span><span class="ud-code">${w.rightHtml}</span></div>`);
        } else {
          if (p.left) rendered.push(`<div class="ud-row ${p.left.t}"><span class="ud-ln">${p.left.o ?? ""}</span><span class="ud-ln">${p.left.t === "ctx" ? (p.left.n ?? "") : ""}</span><span class="ud-sig">${p.left.t === "add" ? "+" : p.left.t === "del" ? "-" : " "}</span><span class="ud-code">${esc(p.left.c)}</span></div>`);
          if (p.right && p.right !== p.left) rendered.push(`<div class="ud-row ${p.right.t}"><span class="ud-ln"></span><span class="ud-ln">${p.right.n ?? ""}</span><span class="ud-sig">${p.right.t === "add" ? "+" : " "}</span><span class="ud-code">${esc(p.right.c)}</span></div>`);
        }
      });
      canvasEl.innerHTML = `<div class="diff-file-head mono"><span><span class="diff-tag ${cur.tag === "A" ? "a" : cur.tag === "D" ? "d" : "m"}" style="margin-right:8px">${esc(cur.tag || "M")}</span>${esc(cur.path)}</span><span class="diff-stat-mini"><span class="add">+${cur.add || 0}</span><span class="del">-${cur.del || 0}</span></span></div>
      <div class="ud-table">${rendered.join("")}</div>`;
    } else {
      canvasEl.innerHTML = `${hintBar}<div class="diff-file-head mono"><span><span class="diff-tag ${cur.tag === "A" ? "a" : cur.tag === "D" ? "d" : "m"}" style="margin-right:8px">${esc(cur.tag || "M")}</span>${esc(cur.path)}</span><span class="diff-stat-mini"><span class="add">+${cur.add || 0}</span><span class="del">-${cur.del || 0}</span></span></div>
      <table class="sd-table mono"><tbody>${pairs.map((p) => {
        const l = p.left;
        const r = p.right;
        const lc = !l ? "empty" : l.t === "del" ? "del" : l.t === "hunk" ? "hunk" : "ctx";
        const rc = !r ? "empty" : r.t === "add" ? "add" : r.t === "hunk" ? "hunk" : "ctx";
        let lHtml = l ? esc(l.c) : "";
        let rHtml = r ? esc(r.c) : "";
        if (l && r && l.t === "del" && r.t === "add") {
          const w = diffWordsInline(l.c, r.c);
          lHtml = w.leftHtml;
          rHtml = w.rightHtml;
        }
        return `<tr>
          <td class="sd-ln ${lc}">${l && l.o != null ? l.o : ""}</td>
          <td class="sd-code ${lc}">${lHtml}</td>
          <td class="sd-ln ${rc}">${r && r.n != null ? r.n : ""}</td>
          <td class="sd-code ${rc}">${rHtml}</td>
        </tr>`;
      }).join("")}</tbody></table>`;
      const sw = document.getElementById("btnSwitchUnifiedNow");
      if (sw) sw.onclick = () => { state.diffMode = "unified"; renderDiffView(); };
    }
  }

  /* -----------------------------------------------------------------------
     Authentic macOS Auxiliary Preferences Window (6 Panes, Cmd+,)
  ----------------------------------------------------------------------- */
  async function openPrefs(tab) {
    if (tab) state.prefTab = tab;
    state.prefOpen = true;
    document.getElementById("prefBackdrop").hidden = false;
    await renderPrefs();
  }

  async function renderPrefs() {
    const body = document.getElementById("prefBody");
    if (!body) return;
    document.querySelectorAll("[data-ptab]").forEach((b) => b.classList.toggle("active", b.dataset.ptab === state.prefTab));
    const app = S();
    const st = app.localState || {};

    if (state.prefTab === "general") {
      const tenantsRes = await Bridge.api("GET", "/auth/tenants").catch(() => ({ tenants: [] }));
      const tenants = tenantsRes.tenants || [];
      body.innerHTML = `<div class="pref-group">
        <div class="pref-row">
          <div class="pref-row-label"><strong>本机节点状态</strong><span class="muted-note">${st.running ? `运行中 · PID ${st.relay_pid || "—"} · 已运行 ${fmtUptime(st.uptime_secs)}` : "已停止"}</span></div>
          <div style="display:flex;gap:6px">
            ${st.running ? `<button class="btn-xs" id="pfRestart">重启</button><button class="btn-xs danger" id="pfStop">停止</button>` : `<button class="btn-xs primary" id="pfStart">启动节点</button>`}
          </div>
        </div>
        <div class="pref-row">
          <div class="pref-row-label"><strong>节点名称</strong><span class="muted-note">在工作室与 @ 中展示</span></div>
          <input class="form-input" id="pfNodeId" style="width:220px" value="${esc(st.node_id || st.hostname || "")}" />
        </div>
        <div class="pref-row">
          <div class="pref-row-label"><strong>服务地址</strong><span class="muted-note">支持云端代理或本地引擎 :8080</span></div>
          <input class="form-input mono" id="pfUrl" style="width:280px" value="${esc(st.url || "https://zhangwansen.click/mcp")}" />
        </div>
        <div class="pref-row">
          <div class="pref-row-label"><strong>个人访问令牌 (PAT)</strong><span class="muted-note">${st.has_pat ? `已配置（尾号 ${esc(st.pat_tail)}）` : "尚未填写"}</span></div>
          <input class="form-input mono" id="pfPat" type="password" style="width:240px" placeholder="留空则保留现有令牌" />
        </div>
        <div class="pref-row" style="justify-content:flex-end">
          <button class="btn-xs primary" id="pfSaveBind">保存并连接</button>
        </div>
      </div>
      <div class="pref-group">
        ${tenants.length ? `<div class="pref-row"><div class="pref-row-label"><strong>当前租户</strong><span class="muted-note">切换后自动刷新会话与通讯录</span></div>
          <select class="form-select" id="pfTenant" style="width:220px">${tenants.map((t) => `<option value="${esc(t.id)}"${t.active ? " selected" : ""}>${esc(t.name)}</option>`).join("")}</select>
        </div>` : ""}
        <div class="pref-row"><div class="pref-row-label"><strong>开机自动启动（托盘常驻）</strong></div><button class="xy-switch${st.autostart ? " on" : ""}" id="pfAutostart"></button></div>
        <div class="pref-row"><div class="pref-row-label"><strong>外观模式</strong></div><div class="seg-ctrl"><button class="seg-btn${app.theme === "light" ? " active" : ""}" data-pf-theme="light">浅色</button><button class="seg-btn${app.theme === "dark" ? " active" : ""}" data-pf-theme="dark">深色</button></div></div>
        <div class="pref-row"><div class="pref-row-label"><strong>本地配置与网页端</strong></div><div style="display:flex;gap:6px"><button class="btn-xs" id="pfOpenDir">打开配置目录</button><button class="btn-xs" id="pfOpenWeb">打开网页工作室</button></div></div>
      </div>`;
      const bStart = document.getElementById("pfStart"); if (bStart) bStart.onclick = async () => { await Bridge.startRelay().catch((e) => app.toast(e.message)); await app.refreshNative(); renderPrefs(); };
      const bStop = document.getElementById("pfStop"); if (bStop) bStop.onclick = async () => { await Bridge.stopRelay(); await app.refreshNative(); renderPrefs(); };
      const bRes = document.getElementById("pfRestart"); if (bRes) bRes.onclick = async () => { await Bridge.restartRelay().catch((e) => app.toast(e.message)); await app.refreshNative(); renderPrefs(); };
      document.getElementById("pfSaveBind").onclick = async () => {
        try {
          await Bridge.saveBinding({ url: document.getElementById("pfUrl").value.trim(), node_id: document.getElementById("pfNodeId").value.trim(), pat: document.getElementById("pfPat").value.trim(), projects: (st.projects || []).map((p) => ({ room: p.room, path: p.path })) });
          Bridge.setDemoMode(false);
          await app.hydrateAll();
          renderPrefs();
          app.toast("已保存配置并同步账号");
        } catch (err) { app.toast(err.message); }
      };
      document.getElementById("pfAutostart").onclick = async (e) => {
        const next = await Bridge.setAutostart(!st.autostart);
        st.autostart = next;
        e.target.classList.toggle("on", next);
      };
      body.querySelectorAll("[data-pf-theme]").forEach((b) => { b.onclick = () => { app.setTheme(b.dataset.pfTheme); renderPrefs(); }; });
      document.getElementById("pfOpenDir").onclick = () => Bridge.openConfigDir();
      document.getElementById("pfOpenWeb").onclick = () => Bridge.openCockpit();
      const tnSel = document.getElementById("pfTenant");
      if (tnSel) tnSel.onchange = async () => { await Bridge.api("POST", "/auth/switch-tenant", { tenant_id: tnSel.value }); await app.hydrateAll(); app.toast("已切换租户"); };
    } else if (state.prefTab === "cli") {
      const patsRes = await Bridge.api("GET", "/pats").catch(() => ({ pats: [] }));
      const clis = (Array.isArray(st.clis) ? st.clis : []).filter((c) => c && c.name && c.name !== "probe");
      const baseClis = ["claude", "claude-zh", "codex", "gemini", "agy", "grok", "opencode", "dsh", "qwen", "kimi", "hermes", "openclaw"];
      const seenKeys = new Set();
      const rows = [];
      const findCli = (key) => clis.find((c) => {
        const cn = String(c.name || "").toLowerCase();
        return cn === key || (key === "claude-zh" && cn === "claude-us");
      });
      baseClis.forEach((b) => {
        const hit = findCli(b);
        seenKeys.add(b);
        if (b === "claude-zh") seenKeys.add("claude-us");
        rows.push({ key: b, hit, ok: Boolean(hit && hit.ok) });
      });
      clis.forEach((c) => {
        const cn = String(c.name || "").toLowerCase();
        if (seenKeys.has(cn)) return;
        seenKeys.add(cn);
        rows.push({ key: cn, hit: c, ok: Boolean(c.ok) });
      });
      rows.sort((a, b) => Number(b.ok) - Number(a.ok));
      const readyCount = rows.filter((r) => r.ok).length;
      body.innerHTML = `<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px"><strong>官方与本机 CLI 智能体检测（已就绪 ${readyCount} / ${rows.length}）</strong><button class="btn-xs" id="pfRefreshClis">${I.refresh} 重新探测</button></div>
      <div class="cli-grid">${rows.map(({ key: b, hit, ok }) => {
        const brandKey = resolveCliBrand(b);
        const label = (root.XYIcons.BRANDS[b] || root.XYIcons.BRANDS[brandKey] || {}).name || b;
        const models = getModelsForBrand(b);
        return `<div class="cli-card">
          <div style="display:flex;align-items:center;gap:8px">${bSvg(b, 18)}<strong style="font-size:0.8125rem">${esc(label)}</strong><span class="status-pill ${ok ? "ok" : ""}" style="margin-left:auto">${ok ? "就绪" : "未就绪"}</span></div>
          <div class="muted-note mono trunc">${esc(hit ? hit.note : "待探测 / 可选安装")}</div>
          <div class="muted-note">默认模型：<span class="mono">${esc((models[0] || {}).id || "未配置")}</span>${models.length > 1 ? `（共 ${models.length} 个）` : ""}</div>
        </div>`;
      }).join("")}</div>
      <div class="pref-group" style="margin-top:16px">
        <div class="pref-row"><strong>个人访问令牌 (PAT)</strong><button class="btn-xs primary" id="pfCreatePat">+ 生成新令牌</button></div>
        ${(patsRes.pats || []).map((p) => `<div class="pref-row"><div><div style="font-weight:500">${esc(p.label)}</div><div class="muted-note">${esc((p.scopes || []).join(", "))}</div></div><button class="btn-xs danger" data-rev-pat="${esc(p.id)}">吊销</button></div>`).join("") || `<div class="pref-row muted-note">暂无令牌</div>`}
      </div>`;
      document.getElementById("pfRefreshClis").onclick = async () => { st.clis = await Bridge.refreshClis(); renderPrefs(); app.toast("已刷新本地 CLI 探测"); };
      document.getElementById("pfCreatePat").onclick = async () => {
        const r = await Bridge.api("POST", "/pats", { label: `桌面令牌 ${fmtTimeShort(new Date().toISOString())}`, scopes: ["knowledge:read", "knowledge:write", "mcp"] });
        if (r.token) { await navigator.clipboard.writeText(r.token).catch(() => {}); app.toast("新令牌已生成并复制到剪贴板"); }
        renderPrefs();
      };
      body.querySelectorAll("[data-rev-pat]").forEach((b) => { b.onclick = async () => { await Bridge.api("DELETE", `/pats/${encodeURIComponent(b.dataset.revPat)}`); renderPrefs(); }; });
    } else if (state.prefTab === "worktree") {
      const projs = st.projects || [];
      body.innerHTML = `<div class="pref-group">
        ${projs.map((p, i) => `<div class="pref-row">
          <div class="pref-row-label"><strong class="mono">${esc(p.room)}</strong><span class="muted-note mono trunc">${esc(p.path)}</span></div>
          <div style="display:flex;gap:6px"><button class="btn-xs" data-wt-pick="${i}">更换目录…</button><button class="btn-xs" data-wt-diff="${esc(p.path)}">Git Diff</button></div>
        </div>`).join("") || `<div class="pref-row muted-note">暂无本地工作树映射</div>`}
      </div>`;
      body.querySelectorAll("[data-wt-pick]").forEach((b) => {
        b.onclick = async () => {
          const i = Number(b.dataset.wtPick);
          const picked = await Bridge.pickFolder(projs[i].path);
          if (!picked) return;
          projs[i].path = picked;
          await Bridge.saveBinding({ url: st.url || "", node_id: st.node_id || "", pat: "", projects: projs.map((x) => ({ room: x.room, path: x.path })) });
          await app.refreshNative();
          renderPrefs();
        };
      });
      body.querySelectorAll("[data-wt-diff]").forEach((b) => { b.onclick = () => { state.prefOpen = false; document.getElementById("prefBackdrop").hidden = true; openDiffSheet(b.dataset.wtDiff); }; });
    } else if (state.prefTab === "bootstrap") {
      const fRes = await Bridge.api("GET", "/features").catch(() => ({ features: [] }));
      const feats = fRes.features || [];
      body.innerHTML = `<div class="pref-group">
        <div class="pref-row"><div class="pref-row-label"><strong>云端 4 层装配</strong><span class="muted-note">身份层 · 租户策略 · 房间知识 · CLI 能力实时下发</span></div><span class="status-pill ok">已同步</span></div>
        ${feats.map((f) => `<div class="pref-row"><div class="pref-row-label"><strong class="mono">${esc(f.name)}</strong><span class="muted-note">${esc(f.description || "")}</span></div><button class="xy-switch${f.enabled ? " on" : ""}" data-feat="${esc(f.name)}" data-on="${f.enabled ? "1" : "0"}"></button></div>`).join("") || `<div class="pref-row muted-note">暂无可配置特性开关</div>`}
      </div>`;
      body.querySelectorAll("[data-feat]").forEach((b) => {
        b.onclick = async () => {
          const next = b.dataset.on !== "1";
          try {
            if (next) await Bridge.api("PUT", `/features/${encodeURIComponent(b.dataset.feat)}`, { enabled: true });
            else await Bridge.api("DELETE", `/features/${encodeURIComponent(b.dataset.feat)}`);
            b.dataset.on = next ? "1" : "0";
            b.classList.toggle("on", next);
            app.toast(`${b.dataset.feat} 已${next ? "开启" : "关闭"}`);
          } catch (err) { app.toast(err.message); }
        };
      });
    } else if (state.prefTab === "security") {
      const e2ee = await Bridge.api("GET", "/e2ee/keys").catch(() => ({ enabled: false, devices: [] }));
      body.innerHTML = `<div class="pref-group">
        <div class="pref-row"><div class="pref-row-label"><strong>端到端加密 (E2EE)</strong><span class="muted-note">${e2ee.enabled ? "已开启密钥交换" : "未启用或离线"}</span></div><span class="status-pill ${e2ee.enabled ? "ok" : ""}">${e2ee.enabled ? "受保护" : "标准 TLS"}</span></div>
        <div class="pref-row"><div class="pref-row-label"><strong>本地令牌脱敏</strong><span class="muted-note">PAT 仅保存在 ~/.xingyu/config.json，界面绝不回显明文</span></div><span class="mono muted-note">${esc(st.pat_tail || "—")}</span></div>
      </div>`;
    } else if (state.prefTab === "perf") {
      const logs = st.logs || [];
      const domNodes = document.querySelectorAll("*").length;
      body.innerHTML = `<div class="pref-group">
        <div class="pref-row"><div class="pref-row-label"><strong>虚拟滚动压测</strong><span class="muted-note">当前 DOM 节点数：${domNodes.toLocaleString()}</span></div>
          <div style="display:flex;gap:6px"><button class="btn-xs" id="pfStress100k">压测 10 万条</button><button class="btn-xs primary" id="pfStress1m">压测 100 万条</button></div>
        </div>
      </div>
      <div style="display:flex;justify-content:space-between;align-items:center;margin:14px 0 8px"><strong>本机 Relay 实时日志 (${logs.length})</strong><button class="btn-xs" id="pfRefreshLogs">刷新</button></div>
      <div class="log-console">${logs.map((line) => {
        const cls = line.includes("[relay:err]") ? "log-line-err" : line.includes("[node]") ? "log-line-node" : "log-line-relay";
        return `<div class="${cls}">${esc(line)}</div>`;
      }).join("") || `<div class="muted-note">暂无日志</div>`}</div>`;
      document.getElementById("pfStress100k").onclick = () => { closePrefs(); app.switchView("chat"); root.XYChat.enterStressTest(100000); };
      document.getElementById("pfStress1m").onclick = () => { closePrefs(); app.switchView("chat"); root.XYChat.enterStressTest(1000000); };
      document.getElementById("pfRefreshLogs").onclick = async () => { await app.refreshNative(); renderPrefs(); };
    }
  }

  function closePrefs() {
    state.prefOpen = false;
    document.getElementById("prefBackdrop").hidden = true;
  }

  /* -----------------------------------------------------------------------
     Instant 0ms Spotlight (Cmd+K)
  ----------------------------------------------------------------------- */
  function openSpotlight() {
    state.spotOpen = true;
    state.spotIdx = 0;
    document.getElementById("spotlightBackdrop").hidden = false;
    const inp = document.getElementById("spotlightInput");
    inp.value = "";
    renderSpotlight("");
    inp.focus();
  }

  function closeSpotlight() {
    state.spotOpen = false;
    document.getElementById("spotlightBackdrop").hidden = true;
  }

  function renderSpotlight(query) {
    const app = S();
    const q = String(query || "").toLowerCase().trim();
    const items = [];
    app.conversations.forEach((c) => items.push({ grp: "会话", title: c.title || c.room, sub: c.kind === "dm" ? "私聊" : "工作室", run: () => root.XYChat.selectConversation(c.id) }));
    (app.localSessions || []).slice(0, 60).forEach((s) => items.push({
      grp: `本地 · ${s.agent}`,
      title: s.title || s.id,
      sub: `${String(s.id || "").slice(0, 10)}${s.cwd ? " · " + s.cwd : ""}`,
      run: () => root.XYChat.selectLocalCliSession(s.agent, s.id, s.cwd || ""),
    }));
    ((app.contacts && app.contacts.friends) || []).forEach((f) => items.push({ grp: "好友", title: f.alias || f.display_name, sub: f.email || "", run: () => root.XYChat.startDirectHuman(f.contact_principal_id) }));
    ((app.dir && app.dir.agents) || []).forEach((a) => items.push({ grp: "智能体", title: `@${a.handle} · ${a.display_name}`, sub: a.owner_name || "", run: () => root.XYChat.startDirectAgent(a.handle) }));
    (app.allDocs || []).forEach((d) => items.push({ grp: "知识文库", title: d.title, sub: `v${d.version || 1}`, run: () => { app.switchView("knowledge"); root.XYDir.openDoc(d.id, d.space_id); } }));
    items.push({ grp: "操作", title: "打开文件修改对比 (Worktree Diff)", sub: "分栏只读对比", run: () => openDiffSheet("auto") });
    items.push({ grp: "操作", title: "打开偏好设置 (⌘,)", sub: "节点、CLI、特性与日志", run: () => openPrefs("general") });
    items.push({ grp: "操作", title: "切换浅色 / 深色外观", sub: "Theme", run: () => app.setTheme(app.theme === "dark" ? "light" : "dark") });

    state.spotItems = items.filter((it) => !q || it.title.toLowerCase().includes(q) || it.sub.toLowerCase().includes(q) || it.grp.toLowerCase().includes(q)).slice(0, 14);
    state.spotIdx = Math.max(0, Math.min(state.spotIdx, Math.max(0, state.spotItems.length - 1)));
    const list = document.getElementById("spotlightList");
    list.innerHTML = state.spotItems.map((it, i) => `<button class="spot-row${i === state.spotIdx ? " active" : ""}" data-spi="${i}">
      <span class="meta-chip">${esc(it.grp)}</span>
      <span class="trunc" style="flex:1;text-align:left;font-weight:500">${esc(it.title)}</span>
      <span class="muted-note trunc">${esc(it.sub)}</span>
    </button>`).join("") || `<div class="empty-block">无匹配结果</div>`;
    list.querySelectorAll("[data-spi]").forEach((b) => {
      b.onclick = () => { const it = state.spotItems[Number(b.dataset.spi)]; closeSpotlight(); if (it) it.run(); };
    });
  }

  function bindEvents() {
    document.getElementById("btnCloseDiff").onclick = () => { state.diffOpen = false; document.getElementById("diffSheetBackdrop").hidden = true; };
    document.getElementById("diffSheetBackdrop").onclick = (e) => { if (e.target.id === "diffSheetBackdrop") { state.diffOpen = false; e.target.hidden = true; } };
    document.getElementById("diffSourceSelect").onchange = (e) => { state.diffSource = e.target.value; loadDiffData(); };
    document.getElementById("btnRefreshDiff").onclick = loadDiffData;
    document.querySelectorAll("[data-diffmode]").forEach((b) => { b.onclick = () => { state.diffMode = b.dataset.diffmode; renderDiffView(); }; });
    const diffFilter = document.getElementById("diffFileFilter");
    if (diffFilter) diffFilter.oninput = () => { state.diffFileQuery = diffFilter.value; state.diffFileIdx = 0; renderDiffView(); };

    document.getElementById("btnClosePref").onclick = closePrefs;
    document.getElementById("prefBackdrop").onclick = (e) => { if (e.target.id === "prefBackdrop") closePrefs(); };
    document.querySelectorAll("[data-ptab]").forEach((b) => { b.onclick = () => { state.prefTab = b.dataset.ptab; renderPrefs(); }; });

    document.getElementById("btnOpenSpotlight").onclick = openSpotlight;
    document.getElementById("spotlightBackdrop").onclick = (e) => { if (e.target.id === "spotlightBackdrop") closeSpotlight(); };
    const spotIn = document.getElementById("spotlightInput");
    spotIn.oninput = () => { state.spotIdx = 0; renderSpotlight(spotIn.value); };
    spotIn.onkeydown = (e) => {
      if (e.key === "Escape") closeSpotlight();
      else if (e.key === "ArrowDown") { e.preventDefault(); state.spotIdx = (state.spotIdx + 1) % Math.max(1, state.spotItems.length); renderSpotlight(spotIn.value); }
      else if (e.key === "ArrowUp") { e.preventDefault(); state.spotIdx = (state.spotIdx - 1 + state.spotItems.length) % Math.max(1, state.spotItems.length); renderSpotlight(spotIn.value); }
      else if (e.key === "Enter" && state.spotItems[state.spotIdx]) { e.preventDefault(); const it = state.spotItems[state.spotIdx]; closeSpotlight(); it.run(); }
    };
  }

  root.XYPrefs = { bindEvents, openDiffSheet, openPrefs, closePrefs, openSpotlight, closeSpotlight };
})(window);
