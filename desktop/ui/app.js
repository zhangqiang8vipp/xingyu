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

    async refreshNative() {
      try {
        App.localState = await Bridge.getState();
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
        const res = await Bridge.api("GET", `/conversations?limit=80${cursorQ}`);
        const incoming = res.data || [];
        if (append) {
          const seen = new Set(App.conversations.map((c) => c.id));
          incoming.forEach((c) => { if (!seen.has(c.id)) App.conversations.push(c); });
        } else {
          App.conversations = incoming;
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
        await Promise.all([App.refreshDirectory(), App.refreshConversations(), App.refreshKnowledge()]);
        App.updateFooter();
        root.XYChat.renderConvList();
        if (!App.activeConvId && App.conversations.length) {
          await root.XYChat.selectConversation(App.conversations[0].id);
        } else {
          root.XYChat.renderChatHeader();
          root.XYChat.renderMessages(false);
        }
        Bridge.startSSE((payload) => root.XYChat.handleSSE(payload));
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
    await App.hydrateAll();
    setInterval(() => {
      if (Bridge.isDesktop() && !Bridge.isDemoMode()) {
        Bridge.getState().then((st) => { App.localState = st; App.updateFooter(); }).catch(() => {});
      }
    }, 4000);
  });
})(window);
