// Single source of truth: integrations/plugins/xingyu-knowledge/skills/xingyu-knowledge/SKILL.md
// Run from repo root: node integrations/plugins/sync-skills.mjs
import { copyFileSync, mkdirSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const source = resolve(here, "xingyu-knowledge/skills/xingyu-knowledge/SKILL.md");
const targets = [
  resolve(here, "adapters/claude/skills/xingyu-knowledge/SKILL.md"),
  resolve(here, "adapters/codex/skills/xingyu-knowledge/SKILL.md"),
  resolve(here, "adapters/doubao/skills/xingyu-knowledge/SKILL.md"),
];

for (const target of targets) {
  mkdirSync(dirname(target), { recursive: true });
  copyFileSync(source, target);
  console.log(`synced ${target}`);
}