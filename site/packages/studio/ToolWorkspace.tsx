import { useLayoutEffect, useRef, useState, type CSSProperties } from "react";
import {
  ArrowLeft,
  Search,
  PanelLeft,
  BookOpen,
  Users,
  Settings2,
  MessageSquare,
  Layers,
  Globe,
  Folder,
  LayoutGrid,
} from "lucide-react";
import type { Host } from "./client";
import { PublishingDesk, type EditDraft } from "./PublishingDesk";
import css from "./workspace.css?inline";

function icon(name: string) {
  if (name.startsWith("prefs-") || name === "settings") return Settings2;
  if (["team", "directory", "invite"].includes(name)) return Users;
  if (["chat", "rooms", "sessions"].includes(name)) return MessageSquare;
  if (["assets", "projects"].includes(name)) return Folder;
  if (["library", "knowledge", "editor", "templates"].includes(name))
    return BookOpen;
  if (["desk", "publish", "reviews"].includes(name)) return Globe;
  if (["spotlight", "search"].includes(name)) return Search;
  return name === "home" ? LayoutGrid : Layers;
}
export function ToolWorkspace({
  host,
  tool,
  id,
  dark,
  en,
  still,
  image,
  change,
  drafts,
  updateDraft,
}: {
  drafts: Record<string, EditDraft>;
  updateDraft: (key: string, value?: EditDraft) => void;
  host: Host;
  tool: string;
  id: string;
  dark: boolean;
  en: boolean;
  still: boolean;
  image: string;
  change: (next: string) => void;
}) {
  const [filter, setFilter] = useState("");
  const [fold, toggle] = useState(() => innerWidth < 850);
  const rail = useRef<HTMLElement>(null);
  const items = host.tools ?? [];
  const title = items.find((x) => x[0] === tool)?.[en ? 2 : 1];
  useLayoutEffect(() => {
    const style = getComputedStyle(
      document
        .querySelector("[data-xingyu-v9]")!
        .shadowRoot!.querySelector(".app")!,
    );
    const el = rail.current!;
    for (const key of [
      "bg",
      "side",
      "text",
      "ink",
      "dim",
      "hover",
      "edge",
      "accent",
      "paper",
    ])
      el.style.setProperty("--v-" + key, style.getPropertyValue("--" + key));
  }, [dark, image]);
  return (
    <section
      className="xy-tool-frame"
      ref={rail}
      data-tool-name={tool}
      data-fold={fold}
      data-still={still}
      style={
        {
          colorScheme: dark ? "dark" : "light",
          "--texture": 'url("' + image + '")',
        } as CSSProperties
      }
    >
      <style>{css}</style>
      <header className="xy9-head">
        <button aria-label="Back to V9" onClick={() => change("")}>
          <ArrowLeft size={17} /> XINGYU
        </button>
        <button
          aria-label={en ? "Toggle tools" : "切换功能栏"}
          aria-expanded={!fold}
          onClick={() => toggle(!fold)}
        >
          <PanelLeft size={17} />
        </button>
        <strong>{title}</strong>
        {host.profile}
      </header>
      <nav className="xy9-rail" aria-label={en ? "Workspace" : "工作台"}>
        <label>
          <Search size={15} />
          <input
            type="search"
            placeholder={en ? "Find tools" : "搜索功能"}
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
        </label>
        {items
          .filter((x) =>
            x.join(" ").toLowerCase().includes(filter.trim().toLowerCase()),
          )
          .map(([k, cn, eng]) => {
            const Icon = icon(k);
            return (
              <button
                key={k}
                data-v9-nav={k}
                aria-current={k === tool ? "page" : undefined}
                onClick={() => {
                  if (k !== tool) change(k);
                  if (innerWidth < 850) toggle(true);
                }}
              >
                <Icon size={16} />
                {en ? eng : cn}
              </button>
            );
          })}
      </nav>
      <div className="xy9-content" key={tool}>
        {tool === "desk" ? (
          <PublishingDesk {...{ host, en, drafts, updateDraft }} />
        ) : (
          host.renderTool?.(tool, id, dark, () => change(""))
        )}
      </div>
    </section>
  );
}
