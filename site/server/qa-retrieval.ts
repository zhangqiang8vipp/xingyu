import { env } from "cloudflare:workers";
import { ensurePersonalWorkspace, workspaceGrant } from "@/db/workspace-access";
import { accessibleSpaceIds } from "@/db/space-acl";
import { isKnowledgeOverviewQuestion } from "@/domain/knowledge/qa-overview";
import { askSearchTerms } from "@/domain/knowledge/qa-terms";

export type AskScope = "public" | "mine" | "all";
export type AskIdentity = { userId: number } | null;
export type AskArticleContext = { publicId?: string; postId?: number } | null;
export type AskSource = {
  id: number;
  title: string;
  excerpt: string;
  snippet: string;
  visibility: "public" | "personal";
  url: string;
};

type Row = {
  id: number; publicId: string; title: string; slug: string;
  excerpt: string; content: string; updatedAt: string;
};

function snippetFrom(row: Row, terms: string[]) {
  const plain = row.content.replace(/<[^>]*>/g, " ")
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/[#*|>{}]/g, " ")
    .replace(/\s+/g, " ").trim();
  const lower = plain.toLocaleLowerCase("en-US");
  const hits = terms.map(term => lower.indexOf(term)).filter(index => index >= 0);
  const start = hits.length ? Math.max(0, Math.min(...hits) - 170) : 0;
  const fragment = plain.slice(start, start + 1050);
  return (start > 0 ? "…" : "") + fragment + (start + 1050 < plain.length ? "…" : "");
}

function score(row: Row, terms: string[]) {
  const title = row.title.toLocaleLowerCase("en-US");
  const excerpt = row.excerpt.toLocaleLowerCase("en-US");
  const body = row.content.toLocaleLowerCase("en-US");
  return terms.reduce((n, term) =>
    n + (title.includes(term) ? 8 : 0)
      + (excerpt.includes(term) ? 4 : 0)
      + (body.includes(term) ? 1 : 0), 0);
}

async function queryRows(where: string, args: unknown[], terms: string[]) {
  const ftsTerms = terms.filter(term => Array.from(term).length >= 3 && !term.includes('"'));
  const result = new Map<number, Row>();
  const select = "SELECT p.id,p.public_id AS publicId,p.title,p.slug,p.excerpt," +
    "substr(p.content,1,24000) AS content,p.updated_at AS updatedAt ";
  if (ftsTerms.length) {
    const fts = await env.DB.prepare(select +
      "FROM posts_fts JOIN posts p ON p.id=posts_fts.rowid WHERE " + where +
      " AND posts_fts MATCH ? ORDER BY bm25(posts_fts) LIMIT 20")
      .bind(...args, ftsTerms.map(term => '"' + term + '"').join(" OR "))
      .all<Row>();
    for (const item of fts.results ?? []) result.set(item.id, item);
  }
  // Retrieve title/excerpt hits separately. A rare, older exact-title article
  // must not disappear behind 40 newer posts which only mention a common term.
  const headlinePatterns = terms.map(term =>
    "%" + term.replace(/[\\%_]/g, char => "\\" + char) + "%");
  const headlineClauses = headlinePatterns.map(() =>
    "(p.title LIKE ? ESCAPE '\\' OR p.excerpt LIKE ? ESCAPE '\\')").join(" OR ");
  const headlines = await env.DB.prepare(select + "FROM posts p WHERE " + where +
    " AND (" + headlineClauses + ") ORDER BY p.updated_at DESC,p.id DESC LIMIT 60")
    .bind(...args, ...headlinePatterns.flatMap(pattern => [pattern, pattern])).all<Row>();
  for (const item of headlines.results ?? []) result.set(item.id, item);

  // Short Chinese words (e.g. 技术, 经验) cannot be matched by trigram FTS5.
  // Also search title/excerpt/body to cover mixed-language phrasing.
  const patterns = terms.map(term => "%" + term.replace(/[\\%_]/g, char => "\\" + char) + "%");
  const clauses = patterns.map(() =>
    "(p.title LIKE ? ESCAPE '\\' OR p.excerpt LIKE ? ESCAPE '\\' OR p.content LIKE ? ESCAPE '\\')"
  ).join(" OR ");
  const like = await env.DB.prepare(select + "FROM posts p WHERE " + where +
    " AND (" + clauses + ") ORDER BY p.updated_at DESC,p.id DESC LIMIT 40")
    .bind(...args, ...patterns.flatMap(pattern => [pattern,pattern,pattern])).all<Row>();
  for (const item of like.results ?? []) result.set(item.id,item);
  return [...result.values()].sort((a,b) => score(b,terms)-score(a,terms) ||
    b.updatedAt.localeCompare(a.updatedAt)).slice(0, 6);
}

/** For overview questions, cite a small, varied sample of *real* articles.
 * Sampling by category avoids mistaking generic words such as 技术/经验 for topics.
 */
async function queryOverviewRows(where: string, args: unknown[]) {
  const result = await env.DB.prepare(
    "SELECT id,publicId,title,slug,excerpt,content,updatedAt FROM (" +
    "SELECT p.id,p.public_id AS publicId,p.title,p.slug,p.excerpt," +
    "substr(p.content,1,24000) AS content,p.updated_at AS updatedAt," +
    "ROW_NUMBER() OVER (PARTITION BY p.category_id ORDER BY " +
    "p.featured DESC,p.view_count DESC,p.updated_at DESC,p.id DESC) AS topicRank " +
    "FROM posts p WHERE " + where +
    ") WHERE topicRank<=5 ORDER BY topicRank ASC,updatedAt DESC LIMIT 5"
  ).bind(...args).all<Row>();
  return result.results ?? [];
}
async function findFocusedArticleSource(
  articleContext: NonNullable<AskArticleContext>,
  identity: AskIdentity,
  origin: string,
  terms: string[],
): Promise<AskSource[]> {
  const select = "SELECT p.id,p.public_id AS publicId,p.title,p.slug,p.excerpt," +
    "substr(p.content,1,24000) AS content,p.updated_at AS updatedAt ";
  // 1. Public published article lookup (safe for all visitors)
  if (articleContext.publicId) {
    const publicRow = await env.DB.prepare(
      select + "FROM posts p WHERE p.public_id=? AND p.workspace_id=1 AND p.space_id IS NULL AND p.status='published' LIMIT 1"
    ).bind(articleContext.publicId).first<Row>();
    if (publicRow) {
      return [toFocusedSource(publicRow, "public", origin, terms)];
    }
  } else if (articleContext.postId) {
    const publicRow = await env.DB.prepare(
      select + "FROM posts p WHERE p.id=? AND p.workspace_id=1 AND p.space_id IS NULL AND p.status='published' LIMIT 1"
    ).bind(articleContext.postId).first<Row>();
    if (publicRow) {
      return [toFocusedSource(publicRow, "public", origin, terms)];
    }
  }
  // 2. Authorized private / draft / space article lookup for signed-in users
  if (!identity) return [];
  const workspaceId = identity.userId === 1 ? 1 : await ensurePersonalWorkspace(identity.userId);
  await workspaceGrant(identity.userId, workspaceId);
  const accessible = await accessibleSpaceIds(identity.userId, workspaceId);
  const constraints = ["p.workspace_id=?"];
  const args: unknown[] = [workspaceId];
  if (articleContext.postId) {
    constraints.push("p.id=?");
    args.push(articleContext.postId);
  } else if (articleContext.publicId) {
    constraints.push("p.public_id=?");
    args.push(articleContext.publicId);
  } else {
    return [];
  }
  if (identity.userId !== 1) {
    constraints.push("(p.author_id=? OR p.created_by=? OR (p.author_id IS NULL AND p.created_by IS NULL))");
    args.push(identity.userId, identity.userId);
  }
  if (accessible !== null) {
    if (!accessible.length) return [];
    constraints.push("p.space_id IN (" + accessible.map(() => "?").join(",") + ")");
    args.push(...accessible);
  }
  const privateRow = await env.DB.prepare(
    select + "FROM posts p WHERE " + constraints.join(" AND ") + " LIMIT 1"
  ).bind(...args).first<Row>();
  if (!privateRow) return [];
  return [toFocusedSource(privateRow, "personal", origin, terms)];
}

function toFocusedSource(row: Row, visibility: "public" | "personal", origin: string, terms: string[]): AskSource {
  const plain = row.content.replace(/<[^>]*>/g, " ")
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/[#*|>{}]/g, " ")
    .replace(/\s+/g, " ").trim();
  const lower = plain.toLocaleLowerCase("en-US");
  const hits = terms.map(term => lower.indexOf(term)).filter(index => index >= 0);
  const start = hits.length ? Math.max(0, Math.min(...hits) - 260) : 0;
  const maxLen = 3200;
  const fragment = plain.slice(start, start + maxLen);
  const snippet = (start > 0 ? "…" : "") + fragment + (start + maxLen < plain.length ? "…" : "");
  return {
    id: 1,
    title: row.title,
    excerpt: row.excerpt.slice(0, 280),
    snippet,
    visibility,
    url: visibility === "public"
      ? origin + "/posts/" + encodeURIComponent(row.publicId) + "/" + encodeURIComponent(row.slug)
      : "/admin?section=articles&edit=" + row.id,
  };
}

export async function findAskSources(
  question: string, scope: AskScope, identity: AskIdentity, origin: string, articleContext?: AskArticleContext,
): Promise<AskSource[]> {
  if (articleContext && (articleContext.publicId || articleContext.postId)) {
    const terms = askSearchTerms(question);
    return findFocusedArticleSource(articleContext, identity, origin, terms);
  }
  if ((scope === "mine" || scope === "all") && !identity) throw new Error("ASK_LOGIN_REQUIRED");
  const terms = askSearchTerms(question);
  const overview = isKnowledgeOverviewQuestion(question);
  if (!terms.length && !overview) return [];
  const search = (where: string, args: unknown[]) =>
    overview ? queryOverviewRows(where, args) : queryRows(where, args, terms);
  const rows: Array<{ row: Row; visibility: "public" | "personal" }> = [];

  if (scope !== "mine") {
    const publicRows = await search(
      "p.workspace_id=1 AND p.space_id IS NULL AND p.status='published'", [],
    );
    rows.push(...publicRows.map(row => ({row,visibility: "public" as const})));
  }
  if (scope !== "public" && identity) {
    const workspaceId = identity.userId === 1 ? 1
      : await ensurePersonalWorkspace(identity.userId);
    await workspaceGrant(identity.userId,workspaceId);
    const accessible = await accessibleSpaceIds(identity.userId,workspaceId);
    const constraints = ["p.workspace_id=?"];
    const args: unknown[] = [workspaceId];
    if (identity.userId === 1) {
      constraints.push("p.space_id IS NOT NULL");
    } else {
      constraints.push("(p.author_id=? OR p.created_by=? OR (p.author_id IS NULL AND p.created_by IS NULL))");
      args.push(identity.userId,identity.userId);
    }
    if (accessible !== null) {
      if (!accessible.length) return rows.slice(0, 5).map(({row,visibility},i) => toSource(row,visibility,i,origin,terms));
      constraints.push("p.space_id IN (" + accessible.map(() => "?").join(",") + ")");
      args.push(...accessible);
    }
    const privateRows = await search(constraints.join(" AND "),args);
    rows.push(...privateRows.map(row => ({row,visibility:"personal" as const})));
  }
  if (!overview) rows.sort((a,b) => score(b.row,terms)-score(a.row,terms) ||
    b.row.updatedAt.localeCompare(a.row.updatedAt));
  const selected = overview && scope === "all"
    ? [...rows.filter(entry => entry.visibility === "public").slice(0,3),
       ...rows.filter(entry => entry.visibility === "personal").slice(0,2)]
    : rows.slice(0,5);
  if (overview && scope === "all") {
    for (const entry of rows) {
      if (selected.length >= 5) break;
      if (!selected.includes(entry)) selected.push(entry);
    }
  }
  return selected.slice(0,5).map(({row,visibility},i) => toSource(row,visibility,i,origin,terms));
}

function toSource(row: Row, visibility: "public" | "personal", index: number, origin: string, terms: string[]): AskSource {
  return {
    id:index+1,title:row.title,excerpt:row.excerpt.slice(0,280),
    snippet:snippetFrom(row,terms),visibility,
    url:visibility==="public"
      ? origin + "/posts/" + encodeURIComponent(row.publicId) + "/" + encodeURIComponent(row.slug)
      : "/admin?section=articles&edit=" + row.id,
  };
}
