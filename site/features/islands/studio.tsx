"use client";

import { lazy, Suspense, useEffect, useState, useSyncExternalStore } from "react";
import type { Language } from "./publication";
import { useLanguage } from "./chrome";
import { type StudioProps, type StudioUser } from "./studio-kit";
import { ProfileMenu, Sidebar, Topbar, viewTitle } from "./studio-navigation";
import { CommandPalette } from "./studio-command";
import { StudioReader } from "./studio-reader";
import { useRegisterAskContext } from "./global-ask/context-bus";
import { setE2eeAccountScope } from "@/features/crypto/vault";
import Home, { seedHomeDesk } from "./studio-home";
import { seedRoomOverview } from "./rooms/api";
import "./studio.css";
import "./studio-pages.css";

const Writing = lazy(() => import("./writing"));
const Community = lazy(() => import("./community"));
const Tools = lazy(() => import("./tools"));
const Search = lazy(() => import("./studio-search"));
const Templates = lazy(() => import("./studio-templates"));
const Reviews = lazy(() => import("./studio-reviews"));
const Rooms = lazy(() => import("./rooms"));
const StudioV9 = lazy(() => import("./studio-v9"));
const AgentChat = lazy(() => import("./chat"));
const Health = lazy(() => import("./studio-health"));
const subscribe = () => () => {};

function Content(props: StudioProps & {initialConversation?:string}) {
  const { view } = props;
  if (view === "library" || view === "editor" || view === "publish") return <Writing {...props} />;
  if (view === "settings" || view === "notifications" || view === "team") return <Community {...props} />;
  if (view === "assets" || view === "ask" || view === "connections") return <Tools {...props} />;
  if (view === "rooms") return <Rooms {...props} />;
  if (view === "chat") return <AgentChat {...props} />;
  if (view === "health") return <Health {...props} />;
  if (view === "templates") return <Templates {...props} />;
  if (view === "search") return <Search {...props} />;
  if (view === "reviews") return <Reviews {...props} />;
  return <Home {...props} />;
}

export default function Studio({ demo, language, view: initialView, account, initialHome, initialRoomOverview }: {
  demo:boolean; language:Language; view:string; account:StudioUser | null;
  initialHome?: { spaces?: unknown[]; templates?: unknown[] } | null;
  initialRoomOverview?: unknown;
}) {
  const locale = useLanguage(language);
  const { t } = locale;
  const user = account ?? { name: t("林屿","Lin Yu"), email:"linyu@xingyu.space", role:"admin", id:"usr_01j8xingyu9k" };
  // Bind browser-local E2EE namespaces (IndexedDB keyring + collaborator list) to the signed-in
  // account before any child island mounts. Demo mode gets its own isolated `demo` namespace.
  // Switching principals in-place clears in-memory leases automatically (see setE2eeAccountScope).
  if (typeof window !== "undefined") {
    setE2eeAccountScope(demo ? "demo" : user.id);
  }
  if (initialHome && !demo) {
    seedHomeDesk(`${user.id}:${language}`, initialHome);
  }
  if (initialRoomOverview && !demo) {
    seedRoomOverview(initialRoomOverview);
  }
  const [spaState, setSpaState] = useState<{ base: string; view: string } | null>(null);
  const view = spaState?.base === initialView ? spaState.view : initialView;
  const [navSeq, setNavSeq] = useState(0);
  const props = { user, demo, view, locale };
  const [open,setOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [readDocId, setReadDocId] = useState("");
  const mounted = useSyncExternalStore(subscribe, () => true, () => false);
  const linkedDoc = mounted ? new URLSearchParams(window.location.search).get("reader") : null;
  const readerId = linkedDoc || readDocId;
  function closeReader() {
    if (linkedDoc) {
      const url = new URL(window.location.href);
      url.searchParams.delete("reader");
      window.history.replaceState(window.history.state, "", url);
      setNavSeq(n => n + 1);
    }
    setReadDocId("");
  }
  const title = viewTitle(view,locale);

  useRegisterAskContext(5, {
    surface: "studio",
    kind: "studio_view",
    lang: locale.lang,
    demo,
    title,
    bottomOffset: view === "rooms" || view === "chat" ? 88 : view === "editor" ? 52 : 24,
  });

  // Client-side SPA navigation for /studio?... links (0ms view switching, preserves history & back/forward)
  useEffect(() => {
    function syncFromLocation() {
      const sp = new URLSearchParams(window.location.search);
      setSpaState({ base: initialView, view: sp.get("view") || "home" });
      setNavSeq(n => n + 1);
      setOpen(false);
    }
    function onClick(e: MouseEvent) {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      const anchor = (e.target as HTMLElement | null)?.closest?.("a[href]") as HTMLAnchorElement | null;
      if (!anchor || anchor.target === "_blank" || anchor.hasAttribute("download")) return;
      let nextUrl: URL;
      try { nextUrl = new URL(anchor.href, window.location.origin); } catch { return; }
      if (nextUrl.origin !== window.location.origin || nextUrl.pathname !== "/studio") return;
      const curDemo = new URLSearchParams(window.location.search).get("demo") === "1";
      const nextDemo = nextUrl.searchParams.get("demo") === "1";
      if (!nextUrl.searchParams.has("ui") && new URLSearchParams(window.location.search).get("ui") === "classic") nextUrl.searchParams.set("ui","classic");
      if (curDemo !== nextDemo) return;
      e.preventDefault();
      if (nextUrl.search !== window.location.search) {
        window.history.pushState({}, "", nextUrl.pathname + nextUrl.search + nextUrl.hash);
      }
      syncFromLocation();
    }
    window.addEventListener("popstate", syncFromLocation);
    document.addEventListener("click", onClick);
    return () => {
      window.removeEventListener("popstate", syncFromLocation);
      document.removeEventListener("click", onClick);
    };
  }, [initialView]);

  useEffect(() => {
    document.title = title + " · " + t("星屿","Xingyu");
    function handleKey(e: KeyboardEvent) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k" && !e.defaultPrevented) {
        e.preventDefault();
        setCmdOpen(prev => !prev);
        return;
      }
      if (document.querySelector("dialog[open]")) return;
      if (e.key === "Escape") setOpen(false);
    }
    function handleRead(e: Event) {
      const id = (e as CustomEvent<string>).detail;
      if (id) setReadDocId(id);
    }
    const wide = matchMedia("(min-width:901px)");
    const close = () => setOpen(false);
    wide.addEventListener("change",close);
    document.addEventListener("keydown",handleKey);
    window.addEventListener("xingyu:read-doc", handleRead);
    return () => {
      document.removeEventListener("keydown",handleKey);
      wide.removeEventListener("change",close);
      window.removeEventListener("xingyu:read-doc", handleRead);
    };
  }, [demo,title,t,view]);
  const loading = <div className="st-muted" role="status">{t("正在打开…","Opening…")}</div>;
  const query=mounted?new URLSearchParams(window.location.search):null;
  if (mounted && !demo && !query?.has("invite") && query?.get("ui") !== "classic") {
    return <Suspense fallback={loading}><StudioV9 profile={<div className="is-shell xy9-account"><ProfileMenu {...props}/></div>} view={view} navigate={tool=>{
      const url=new URL(window.location.href);
      url.search = "";
      url.hash = "";
      url.searchParams.set("view",tool==="chat"?"advanced-chat":tool||"chat");
      window.history.pushState({}, "", url.pathname+url.search);
      setSpaState({base:initialView,view:url.searchParams.get("view")!});
      setNavSeq(n=>n+1);
    }} english={locale.lang === "en"} renderTool={(tool,conversation)=>
      <div className="is-shell st-shell st-tool-v9" lang={locale.lang}>
        <div className="st-main">
        <main className="st-page" data-view={tool}><Suspense fallback={loading}>
          <Content key={tool+":"+query?.get("doc")+":"+query?.get("space")} {...props} view={tool} initialConversation={conversation}/>
        </Suspense></main></div>
      </div>}/>
      {cmdOpen && <CommandPalette demo={demo} locale={locale} close={()=>setCmdOpen(false)} onReadDoc={setReadDocId}/>}
      {readerId && <StudioReader key={readerId} docId={readerId} standalone={!!linkedDoc} demo={demo} locale={locale} close={closeReader}/>}
    </Suspense>;
  }
  return <div className={"is-shell st-shell" + (open ? " st-open" : "")} lang={locale.lang}>
    {open && <button className="st-scrim st-mobile" aria-label={t("关闭导航","Close navigation")} onClick={() => setOpen(false)}/>}
    <Sidebar {...props} close={() => setOpen(false)} />
    <div className="st-main" inert={open}>
      <Topbar {...props} open={() => setOpen(true)} openCommand={() => setCmdOpen(true)} />
      <main className="st-page" data-view={view}>
        <Suspense fallback={loading}>{mounted ? <Content key={`${view}:${navSeq}`} {...props} /> : loading}</Suspense>
      </main>
    </div>
    {cmdOpen && <CommandPalette demo={demo} locale={locale} close={() => setCmdOpen(false)} onReadDoc={id => setReadDocId(id)} />}
    {readerId && <StudioReader key={readerId} docId={readerId} standalone={!!linkedDoc} demo={demo} locale={locale} close={closeReader} />}
  </div>;
}
