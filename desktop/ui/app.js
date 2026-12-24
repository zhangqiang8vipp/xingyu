/* =========================================================================
   星屿 XINGYU — Desktop Application Bootstrapper
========================================================================= */
(function (root) {
  "use strict";

  const { I, avatarChar, avatarColor } = root.XYIcons;
  const Bridge = root.XYBridge;

  let toastTimer = null;

  const App = {
    theme: localStorage.getItem("xy_theme") || "light",
    activeView: "chat",
    activeConvId: "",
    sidebarCollapsed: false,
    me: null,
    localState: null,
    account: null,
    dir: { organizations: [], humans: [], agents: [], relays: [] },
    contacts: { friends: [], incoming_requests: [], outgoing_requests: [], devices: [], counts: {} },
    conversations: [],
    convNextCursor: "",
    convHasMore: false,
    spaces: [],
    allDocs: [],
    localSessions: [],
    localSessionAgents: [],
    localSessionTotal: 0,
    localCliMap: new Map(),

    setTheme(next) {
      App.theme = next === "dark" ? "dark" : "light";
      document.documentElement.setAttribute("data-theme", App.theme);
      localStorage.setItem("xy_theme", App.theme);
      const btn = document.getElementById("btnThemeToggle");
      if (btn) btn.innerHTML = App.theme === "dark" ? I.sun : I.moon;
    },

    toast(msg) {
      const el = document.getElementById("hudToast");
      if (!el) return;
      el.textContent = String(msg || "");
      el.hidden = false;
      clearTimeout(toastTimer);
      toastTimer = setTimeout(() => { el.hidden = true; }, 2600);
    },

    openSheet({ title, body, foot, wide, onMount }) {
      const bd = document.getElementById("sheetBackdrop");
      const box = document.getElementById("sheetBox");
      document.getElementById("sheetTitle").textContent = title || "";
      document.getElementById("sheetBody").innerHTML = body || "";
      document.getElementById("sheetFoot").innerHTML = foot || "";
      box.classList.toggle("wide", Boolean(wide));
      bd.hidden = false;
      box.querySelectorAll("[data-sheet-close]").forEach((b) => { b.onclick = App.closeSheet; });
      if (typeof onMount === "function") onMount(box);
    },

    closeSheet() {
      document.getElementById("sheetBackdrop").hidden = true;
    },

    switchView(view) {
      App.activeView = view;
      document.querySelectorAll("[data-nav]").forEach((b) => b.classList.toggle("active", b.dataset.nav === view));
      ["chat", "directory", "projects", "knowledge"].forEach((v) => {
        const el = document.getElementById(`view-${v}`);
        if (el) el.hidden = v !== view;
      });
      if (view === "directory") root.XYDir.renderDirectory();
      if (view === "projects") root.XYDir.renderProjects();
      if (view === "knowledge") root.XYDir.renderKnowledge();
    },

    updateFooter() {
      const st = App.localState || {};
      const nameEl = document.getElementById("footerNodeName");
      const subEl = document.getElementById("footerNodeSub");
      const dotEl = document.getElementById("footerNodeDot");
      const avaEl = document.getElementById("footerUserAva");
      if (nameEl) nameEl.textContent = (App.me && App.me.display_name) || st.node_id || "星屿节点";
      if (avaEl) {
        const label = (App.me && App.me.display_name) || st.node_id || "星";
        avaEl.textContent = avatarChar(label);
        let h = 0;
        for (let i = 0; i < label.length; i++) h = (h * 31 + label.charCodeAt(i)) >>> 0;
        avaEl.className = `ava ava-round ava-t${h % 6}`;
        avaEl.style.background = "";
      }
      if (dotEl) dotEl.className = "ava-dot" + (st.running ? " on" : "");
      if (subEl) {
        const mode = Bridge.isDemoMode() ? "演示预览" : st.running ? "运行中" : "已停止";
        subEl.textContent = `${st.node_id || "本机"} · ${mode}`;
      }
      const banner = document.getElementById("onboardBanner");
      if (banner) {
        banner.hidden = !(Bridge.isDesktop() && !Bridge.isDemoMode() && !st.has_pat);
      }
    },

    mergeLocalClisIntoDir() {
      if (!Bridge.isDesktop() || Bridge.isDemoMode()) return;
      const st = App.localState || {};
      const clis = Array.isArray(st.clis) ? st.clis : [];
      App.localCliMap = new Map();
      clis.forEach((cli) => {
        const raw = String(cli.name || "").trim().toLowerCase();
        if (!raw || raw === "probe") return;
        const entry = { ok: Boolean(cli.ok), note: cli.note || "" };
        App.localCliMap.set(raw, entry);
        if (raw === "claude-zh") App.localCliMap.set("claude-us", entry);
        if (raw === "claude-us") App.localCliMap.set("claude-zh", entry);
      });
      if (!clis.length) return;
      if (!App.dir) App.dir = { organizations: [], humans: [], agents: [], relays: [] };
      if (!Array.isArray(App.dir.agents)) App.dir.agents = [];
      const myId = (App.me && (App.me.user_id || App.me.ActorID || App.me.id)) || "";
      const myName = (App.me && (App.me.display_name || App.me.email)) || "我";
      const nodeId = st.node_id || "本机";
      const localModels = (st.local_models && typeof st.local_models === "object") ? st.local_models : {};
      const byHandle = new Map(App.dir.agents.map((a) => [String(a.handle || "").toLowerCase(), a]));
      clis.forEach((cli) => {
        const raw = String(cli.name || "").trim();
        if (!raw || raw === "probe") return;
        const h = raw.toLowerCase();
        const alt = h === "claude-zh" ? "claude-us" : h;
        const existing = byHandle.get(h) || byHandle.get(alt);
        const models = localModels[h] || localModels[alt] || (h === "claude-zh" ? (localModels.claude || []) : []);
        if (existing) {
          existing.local_installed = Boolean(cli.ok);
          existing.local_probed_missing = !cli.ok;
          existing.local_note = cli.note || "";
          if (h === "claude-zh") {
            existing.display_name = "claude-zh";
            existing.local_handle = "claude-zh";
            existing.dispatch_handle = existing.handle;
          }
          if (cli.ok) {
            existing.online = true;
            const nodes = Array.isArray(existing.nodes) ? existing.nodes : [];
            if (!nodes.includes(nodeId)) existing.nodes = [nodeId, ...nodes];
            if (models.length) {
              existing.capabilities = { ...(existing.capabilities || {}), models };
            }
          }
        } else if (cli.ok) {
          const created = {
            id: `local-${h}`,
            handle: h,
            display_name: raw,
            local_handle: h,
            runtime_kind: "cli",
            visibility: "private",
            status: "active",
            scope: "mine",
            owner_principal_id: myId,
            owner_name: myName,
            online: true,
            local_installed: true,
            local_probed_missing: false,
            local_note: cli.note || "ready",
            nodes: [nodeId],
            rooms: (st.projects || []).map((p) => p.room).filter(Boolean),
            capabilities: { models },
            source: "local-cli",
          };
          App.dir.agents.push(created);
          byHandle.set(h, created);
        }
      });
      // Mark any cloud-known agent whose handle matches a missing local CLI
      App.dir.agents.forEach((a) => {
        const ak = String(a.handle || "").toLowerCase();
        const cli = App.localCliMap.get(ak);
        if (cli && !cli.ok) {
          a.local_installed = false;
          a.local_probed_missing = true;
        }
      });
    },

    async refreshAllLocalSessions(query = "", refresh = false) {
      try {
        const res = await Bridge.listProjectSessions("*", query, "", 1, 300, refresh);
        if (!query) {
          App.localSessions = Array.isArray(res.sessions) ? res.sessions : [];
          App.localSessionAgents = Array.isArray(res.agents) ? res.agents : [];
          App.localSessionTotal = Number(res.total || App.localSessions.length);
        }
        return res;
      } catch {
        return { sessions: [], agents: [], total: 0 };
      }
    },

    async refreshNative() {
      try {
        let st = await Bridge.getState();
        if (Bridge.isDesktop() && !Bridge.isDemoMode() && (!Array.isArray(st.clis) || !st.clis.length)) {
          await Bridge.refreshClis().catch(() => null);
          st = await Bridge.getState();
        }
        App.localState = st;
        if (root.XYIcons && typeof root.XYIcons.setRealModels === "function") {
          root.XYIcons.setRealModels(st.local_models, st.default_models, Bridge.isDesktop() && !Bridge.isDemoMode());
        }
        App.mergeLocalClisIntoDir();
        App.updateFooter();
        if (App.localState.has_pat || Bridge.isDemoMode()) {
          App.account = await Bridge.fetchAccount(false).catch(() => App.account);
        }
      } catch {}
    },

    async refreshDirectory() {
      try {
        const [dirRes, ctRes] = await Promise.all([
          Bridge.api("GET", "/directory/overview").catch(() => null),
          Bridge.api("GET", "/contacts").catch(() => null),
        ]);
        if (dirRes) {
          App.dir = dirRes;
        } else {
          const [orgRes, humRes, agRes, wrRes] = await Promise.all([
            Bridge.api("GET", "/organizations").catch(() => null),
            Bridge.api("GET", "/directory/humans?limit=200").catch(() => null),
            Bridge.api("GET", "/agents?scope=all").catch(() => Bridge.api("GET", "/agents").catch(() => null)),
            Bridge.api("GET", "/war-room/overview").catch(() => null),
          ]);
          const myId = (App.me && (App.me.user_id || App.me.ActorID || App.me.id)) || "";
          const myName = (App.me && (App.me.display_name || App.me.email)) || "我";
          const agents = ((agRes && (agRes.data || agRes.agents)) || []).map((a) => {
            if (a && a.scope === "mine" && !a.owner_principal_id && myId) {
              return { ...a, owner_principal_id: myId, owner_name: a.owner_name || myName };
            }
            return a;
          });
          const rawHumans = (humRes && (humRes.data || humRes.humans)) || [];
          const humans = rawHumans.map((h) => ({
            ...h,
            is_me: Boolean(h.is_me || (myId && String(h.id || "").toLowerCase() === String(myId).toLowerCase())),
            org_ids: Array.isArray(h.org_ids) ? h.org_ids : [],
            unit_names: Array.isArray(h.unit_names) ? h.unit_names : [],
            team_names: Array.isArray(h.team_names) ? h.team_names : [],
            roles: Array.isArray(h.roles) ? h.roles : [],
          }));
          const relays = ((wrRes && wrRes.online_relays) || []).map((rl) => ({
            ...rl,
            online: rl.online !== undefined ? Boolean(rl.online) : rl.status !== "offline",
          }));
          const orgs = (orgRes && (orgRes.organizations || orgRes.data)) || [];
          if (orgs.length || humans.length || agents.length || relays.length) {
            App.dir = { organizations: orgs, humans, agents, relays };
          }
        }
        if (ctRes) App.contacts = ctRes;
        const incoming = (App.contacts && App.contacts.counts && App.contacts.counts.incoming) || 0;
        const badge = document.getElementById("navDirBadge");
        if (badge) { badge.textContent = String(incoming); badge.hidden = incoming === 0; }
      } catch {}
    },

    async refreshConversations(append = false) {
      try {
        const cursorQ = append && App.convNextCursor ? `&cursor=${encodeURIComponent(App.convNextCursor)}` : "";
        const parseMs = root.XYIcons.parseTimeMs || ((v) => Date.parse(v || "") || 0);
        const [res, roomsRes, actRes] = await Promise.all([
          Bridge.api("GET", `/conversations?limit=80${cursorQ}`),
          !append && !Bridge.isDemoMode()
            ? Bridge.api("GET", "/war-room/rooms").catch(() => ({ rooms: [] }))
            : Promise.resolve({ rooms: [] }),
          !append && !Bridge.isDemoMode()
            ? Bridge.api("GET", "/war-room/activity?limit=100").catch(() => ({ messages: [] }))
            : Promise.resolve({ messages: [] }),
        ]);
        const incoming = res.data || [];
        if (append) {
          const seen = new Set(App.conversations.map((c) => c.id));
          incoming.forEach((c) => { if (!seen.has(c.id)) App.conversations.push(c); });
        } else {
          const existingRooms = new Set(incoming.map((c) => String(c.room || "").toLowerCase()).filter(Boolean));
          const allAgents = (App.dir && Array.isArray(App.dir.agents)) ? App.dir.agents : [];
          const byAg = new Map(allAgents.map((a) => [String(a.handle || "").toLowerCase(), a]));
          const myId = (App.me && (App.me.user_id || App.me.ActorID || App.me.id)) || "";
          const myName = (App.me && (App.me.display_name || App.me.email)) || "我";
          const pseudo = new Set(["human", "system", "orchestrator", "xingyu-compactor", "xingyu-engine", "agent", ""]);
          const roomStats = new Map();
          const ensureStat = (rk) => {
            const lk = String(rk || "").toLowerCase();
            if (!roomStats.has(lk)) roomStats.set(lk, { participants: new Set(), lastMsg: "", lastFrom: "", lastAt: "", lastMs: 0 });
            return roomStats.get(lk);
          };
          ((actRes && actRes.messages) || []).forEach((m) => {
            const rk = String(m.room || "").trim();
            if (!rk || m.retracted) return;
            const st = ensureStat(rk);
            const fromA = String(m.from_agent || "").trim().replace(/^@/, "");
            if (fromA && !pseudo.has(fromA.toLowerCase())) st.participants.add(fromA);
            const tos = Array.isArray(m.to_agents) ? m.to_agents : (m.to_agent ? String(m.to_agent).split(",") : []);
            tos.forEach((raw) => {
              const t = String(raw || "").trim().replace(/^@/, "");
              if (t && !pseudo.has(t.toLowerCase())) st.participants.add(t);
            });
            const ms = parseMs(m.at);
            if (ms >= st.lastMs) {
              st.lastMs = ms;
              st.lastAt = m.at || "";
              st.lastFrom = fromA;
              st.lastMsg = String(m.body || "").replace(/\s+/g, " ").trim().slice(0, 120);
            }
          });
          const roomConvs = ((roomsRes && roomsRes.rooms) || [])
            .filter((r) => r.room && !existingRooms.has(String(r.room).toLowerCase()))
            .map((r) => {
              const rk = r.room;
              const stat = ensureStat(rk);
              if (Array.isArray(r.participants)) {
                r.participants.forEach((p) => {
                  const clean = String(p || "").trim().replace(/^@/, "");
                  if (clean && !pseudo.has(clean.toLowerCase())) stat.participants.add(clean);
                });
              }
              const realParticipants = [...stat.participants];
              const ts = r.last_at || stat.lastAt || new Date().toISOString();
              const members = [];
              if (myId) members.push({ member_type: "human", member_id: myId, role: "owner", display_name: myName });
              realParticipants.forEach((h) => {
                const prof = byAg.get(h.toLowerCase());
                members.push({
                  member_type: "agent",
                  member_id: h,
                  role: "member",
                  display_name: (prof && prof.display_name) || h,
                  handle: h,
                });
              });
              const lastMsg = String(r.last_message || stat.lastMsg || "").replace(/\s+/g, " ").trim().slice(0, 120);
              const lastFrom = r.last_from || stat.lastFrom || "";
              return {
                id: "room:" + rk,
                kind: "room",
                room: rk,
                title: rk,
                created_at: ts,
                updated_at: ts,
                last_at: ts,
                last_from: lastFrom,
                last_message: lastMsg || `${r.messages ?? 0} 条工作室协作消息`,
                unread: 0,
                my_role: "owner",
                my_member_id: myId,
                members,
              };
            });
          App.conversations = [...incoming, ...roomConvs].sort((a, b) =>
            parseMs(b.last_at || b.updated_at) - parseMs(a.last_at || a.updated_at),
          );
        }
        App.convNextCursor = res.next_cursor || "";
        App.convHasMore = Boolean(res.has_more && App.convNextCursor);
        root.XYChat.renderConvList();
      } catch {}
    },

    async refreshKnowledge() {
      try {
        const spRes = await Bridge.api("GET", "/spaces").catch(() => ({ spaces: [] }));
        App.spaces = spRes.spaces || [];
        const docs = [];
        for (const sp of App.spaces.slice(0, 8)) {
          const dRes = await Bridge.api("GET", `/spaces/${encodeURIComponent(sp.id)}/documents`).catch(() => ({ documents: [] }));
          (dRes.documents || []).forEach((d) => docs.push({ ...d, space_id: d.space_id || sp.id }));
        }
        App.allDocs = docs;
      } catch {}
    },

    async hydrateAll() {
      await App.refreshNative();
      if (!Bridge.isDemoMode() && App.localState && !App.localState.has_pat) {
        App.updateFooter();
        root.XYChat.renderConvList();
        root.XYChat.renderMessages(false);
        return;
      }
      try {
        App.me = await Bridge.api("GET", "/me").catch(() => null);
        await App.refreshDirectory();
        App.mergeLocalClisIntoDir();
        await Promise.all([App.refreshConversations(), App.refreshKnowledge(), App.refreshAllLocalSessions("", false)]);
        App.updateFooter();
        root.XYChat.renderConvList();
        if (document.getElementById("native-tools")) return;
        if (!App.activeConvId && App.conversations.length) {
          await root.XYChat.selectConversation(App.conversations[0].id);
        } else {
          root.XYChat.renderChatHeader();
          root.XYChat.renderMessages(false);
        }
        Bridge.startSSE((payload) => root.XYChat.handleSSE(payload));
        window.setTimeout(async () => {
          await App.refreshNative();
          root.XYChat.renderConvList();
        }, 1800);
        if (!App._nativePollTimer) {
          App._nativePollTimer = window.setInterval(() => {
            if (!document.hidden) void App.refreshNative();
          }, 15000);
        }
      } catch (err) {
        App.toast("连接失败：" + err.message);
      }
    },
  };

  function bindGlobal() {
    document.querySelectorAll("[data-nav]").forEach((btn) => {
      btn.onclick = () => App.switchView(btn.dataset.nav);
    });
    const setSidebar = (collapsed) => {
      App.sidebarCollapsed = collapsed;
      document.getElementById("appShell").classList.toggle("sidebar-collapsed", collapsed);
      document.getElementById("btnExpandSidebar").hidden = !collapsed;
    };
    document.getElementById("btnToggleSidebar").onclick = () => setSidebar(true);
    document.getElementById("btnExpandSidebar").onclick = () => setSidebar(false);
    document.getElementById("btnThemeToggle").onclick = () => App.setTheme(App.theme === "dark" ? "light" : "dark");
    document.getElementById("btnOpenPrefs").onclick = () => root.XYPrefs.openPrefs("general");
    document.getElementById("btnFooterNode").onclick = () => root.XYPrefs.openPrefs("general");
    document.getElementById("btnCloseSheet").onclick = App.closeSheet;
    document.getElementById("sheetBackdrop").onclick = (e) => { if (e.target.id === "sheetBackdrop") App.closeSheet(); };
    document.getElementById("btnOnboardConnect").onclick = () => root.XYPrefs.openPrefs("general");
    document.getElementById("btnEnterDemo").onclick = async () => {
      Bridge.setDemoMode(true);
      await App.hydrateAll();
      App.toast("已进入离线演示预览模式");
    };

    document.addEventListener("keydown", (e) => {
      if (document.getElementById("native-tools")?.hidden) return;
      const mod = e.metaKey || e.ctrlKey;
      if (mod && e.key.toLowerCase() === "k") { e.preventDefault(); root.XYPrefs.openSpotlight(); }
      else if (mod && e.key === ",") { e.preventDefault(); root.XYPrefs.openPrefs("general"); }
      else if (mod && e.key.toLowerCase() === "b") { e.preventDefault(); setSidebar(!App.sidebarCollapsed); }
      else if (mod && e.key === ".") { e.preventDefault(); root.XYChat.toggleInspector(); }
      else if (e.key === "Escape") {
        if (!document.getElementById("spotlightBackdrop").hidden) root.XYPrefs.closeSpotlight();
        else if (!document.getElementById("sheetBackdrop").hidden) App.closeSheet();
        else if (!document.getElementById("diffSheetBackdrop").hidden) { document.getElementById("diffSheetBackdrop").hidden = true; }
        else if (!document.getElementById("prefBackdrop").hidden) root.XYPrefs.closePrefs();
        else if (root.XYChat && root.XYChat.closePopovers) root.XYChat.closePopovers();
      }
    });
  }

  root.XYApp = App;

  document.addEventListener("DOMContentLoaded", async () => {
    App.setTheme(App.theme);
    bindGlobal();
    root.XYChat.bindEvents();
    root.XYDir.bindEvents();
    root.XYPrefs.bindEvents();
    if (document.getElementById("native-tools")) return;
    await App.hydrateAll();
    setInterval(() => {
      if (Bridge.isDesktop() && !Bridge.isDemoMode()) {
        Bridge.getState().then((st) => { App.localState = st; App.updateFooter(); }).catch(() => {});
      }
    }, 4000);
  });
})(window);
