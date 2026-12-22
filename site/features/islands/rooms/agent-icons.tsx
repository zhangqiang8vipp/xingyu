type BrandMeta = { color: string; bg: string; label: string; src?: string; mono?: boolean };

export const AGENT_BRANDS: Record<string, BrandMeta> = {
  claude: { color: "#D97757", bg: "#D9775714", label: "Claude ZH", src: "/images/agents/claude-zh.svg" },
  "claude-zh": { color: "#D97757", bg: "#D9775714", label: "Claude ZH", src: "/images/agents/claude-zh.svg" },
  "claude-us": { color: "#D97757", bg: "#D9775714", label: "Claude US", src: "/images/agents/claude.svg" },
  codex: { color: "#10A37F", bg: "#10A37F14", label: "Codex", src: "/images/agents/codex.svg", mono: true },
  openai: { color: "#10A37F", bg: "#10A37F14", label: "OpenAI", src: "/images/agents/codex.svg", mono: true },
  gemini: { color: "#4285F4", bg: "#4285F414", label: "Gemini", src: "/images/agents/gemini.svg" },
  antigravity: { color: "#5B6AF0", bg: "#5B6AF014", label: "Antigravity", src: "/images/agents/antigravity.svg" },
  agy: { color: "#5B6AF0", bg: "#5B6AF014", label: "Antigravity", src: "/images/agents/antigravity.svg" },
  cursor: { color: "#0EA5E9", bg: "#0EA5E914", label: "Cursor", src: "/images/agents/cursor.svg", mono: true },
  grok: { color: "#8B5CF6", bg: "#8B5CF614", label: "Grok", src: "/images/agents/grok.svg", mono: true },
  hermes: { color: "#10B981", bg: "#10B98114", label: "Hermes", src: "/images/agents/hermes.svg", mono: true },
  openclaw: { color: "#FF4D4D", bg: "#FF4D4D14", label: "OpenClaw", src: "/images/agents/openclaw.svg" },
  human: { color: "#1268DB", bg: "#1268DB14", label: "Human" },
};

export function brandOf(name: string): BrandMeta {
  const key = name.toLowerCase();
  if (AGENT_BRANDS[key]) return AGENT_BRANDS[key];
  if (key.includes("claude")) return key.includes("us") ? AGENT_BRANDS["claude-us"] : AGENT_BRANDS["claude-zh"];
  if (key.includes("codex") || key.includes("openai") || key.includes("gpt")) return AGENT_BRANDS.codex;
  if (key.includes("gemini")) return AGENT_BRANDS.gemini;
  if (key.includes("antigravity") || key === "agy") return AGENT_BRANDS.antigravity;
  if (key.includes("cursor")) return AGENT_BRANDS.cursor;
  if (key.includes("grok")) return AGENT_BRANDS.grok;
  if (key.includes("hermes") || key.includes("nous")) return AGENT_BRANDS.hermes;
  if (key.includes("openclaw") || key.includes("claw")) return AGENT_BRANDS.openclaw;
  return { color: "#526277", bg: "#52627714", label: name };
}

export function AgentIcon({ name, size = 16 }: { name: string; size?: number }) {
  const meta = brandOf(name);
  if (meta.src) {
    return <img
      src={meta.src}
      alt=""
      width={size}
      height={size}
      className={meta.mono ? "rm-svg-mono" : "rm-svg-icon"}
      style={{ width: size, height: size, objectFit: "contain", flex: "none" }}
    />;
  }
  return <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke={meta.color} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <circle cx="12" cy="8.2" r="3.6" />
    <path d="M5.2 19.8c1.1-3.8 12.5-3.8 13.6 0" />
  </svg>;
}

export function AgentBadge({ name }: { name: string }) {
  const { bg, color } = brandOf(name);
  return <span className="rm-brand-badge" style={{ background: bg, borderColor: color + "2e" }} title={"@" + name}>
    <AgentIcon name={name} size={16} />
  </span>;
}
