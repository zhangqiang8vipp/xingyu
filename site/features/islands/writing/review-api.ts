import { request } from "../studio-kit";
import type { Writer } from "./api";
import type { Draft } from "./demo";

type Ticket = { id: string; created_at: string; status: string };
export type Proposal = Ticket & { proposed_title: string; rationale: string; base_version: number; content_markdown?: string };
export type Conflict = Ticket & { head_version: number; base_version: number };
type Relation = { id: string; target_uri: string; relation_type: string; relation_status: string };
type Verification = { document_id: string; verified_until: string; notes: string };
type Note = { quote_exact: string; body_markdown: string; status: string };
type Review = {
  proposals: Proposal[];
  conflicts: Conflict[];
  relations: Relation[];
  annotations: Note[];
  verification?: Verification;
};

const key = (id: string) => "xingyu-demo-review:" + id;
const post = (data: object) => ({ method: "POST", body: JSON.stringify(data) });

function sample(id: string, t: Writer["t"]): Review {
  const raw = localStorage.getItem(key(id));
  if (raw) return JSON.parse(raw) as Review;
  return {
    proposals: id === "sea" ? [{
      id: "example", base_version: 1, status: "open", created_at: "2026-12-15T11:00:00+08:00",
      proposed_title: t("退潮以后，去捡一片海", "A piece of the sea at low tide"),
      rationale: t("建议把蓝玻璃的细节提前到开头。", "Consider opening with the blue sea glass."),
    }] : [],
    conflicts: id === "sea" ? [{
      id: "example", base_version: 1, head_version: 1, status: "open", created_at: "2026-12-15T13:20:00+08:00",
    }] : [],
    relations: [], annotations: [],
  };
}

/** 所有审阅操作都限定在所选文档。体验数据独立存放，不发送到服务端。 */
export function reviewApi(api: Writer, doc: Draft) {
  const { demo, t } = api;
  const path = "/api/v1/documents/" + encodeURIComponent(doc.id);
  async function assertCurrent() {
    const latest = await api.get(doc.id);
    if (!doc.head_version_id || latest.head_version_id !== doc.head_version_id) {
      throw new Error(t("文档已更新，请先核对新版本。", "The document changed. Check its latest version."));
    }
  }
  function change(mutate: (data: Review) => void) {
    const data = sample(doc.id, t);
    mutate(data);
    localStorage.setItem(key(doc.id), JSON.stringify(data));
  }
  return {
    async read(): Promise<Review> {
      if (demo) return sample(doc.id, t);
      const [proposals, conflicts, relations, details] = await Promise.all([
        request<{ proposals: Proposal[] }>(path + "/proposals"),
        request<{ conflicts: Conflict[] }>(path + "/conflicts"),
        request<{ relations: Relation[] }>(path + "/relations"),
        request<Pick<Review,"verification" | "annotations">>(path + "/review"),
      ]);
      return {
        proposals: proposals.proposals ?? [], conflicts: conflicts.conflicts ?? [],
        relations: relations.relations ?? [], verification: details.verification,
        annotations: details.annotations ?? [],
      };
    },
    async propose(title: string, content: string, reason: string) {
      const data = { base_version: doc.head_version, proposed_title: title, content_markdown: content, rationale: reason };
      if (!demo) await request(path + "/proposals", post(data));
      else change(state => state.proposals.unshift({ ...data, status: "open", created_at: new Date().toISOString(), id: crypto.randomUUID() }));
      return t("提案已提交。原文未变。", "Proposal submitted. Your original is unchanged.");
    },
    async resolve(ticket: Conflict, content: string) {
      if (ticket.status !== "open" || !content.trim()) throw new Error(t("请检查冲突状态和正文。", "Check the ticket and content."));
      await assertCurrent();
      if (demo) {
        if (!sample(doc.id, t).conflicts.some(row => row.id === ticket.id && row.status === "open")) throw new Error(t("此冲突已解决。", "Already resolved."));
        await api.save({ ...doc, content_markdown: content }, doc);
        change(data => { data.conflicts = data.conflicts.map(row => row.id === ticket.id ? { ...row, status: "resolved" } : row); });
      } else {
        const result = await request<{ status: string; document_id: string }>(
          "/api/v1/conflicts/" + encodeURIComponent(ticket.id) + "/resolve", post({ content_markdown: content }),
        );
        if (result.document_id !== doc.id || result.status !== "updated") {
          throw new Error(t("未确认合并，可能已生成提案或新冲突。", "Merge not confirmed. Check for a proposal or another conflict."));
        }
      }
      return t("已按确认的正文提交合并。", "Submitted the approved resolution.");
    },
    async relate(target: string, type: string) {
      const data = { target_uri: target, relation_type: type };
      if (!demo) await request(path + "/relations", post(data));
      else change(state => state.relations.unshift({ ...data, id: crypto.randomUUID(), relation_status: "active" }));
      return t("已保存引用。", "Reference saved.");
    },
    async verify(interval: number, notes: string) {
      await assertCurrent();
      const data = { document_id: doc.id, interval_days: interval, notes };
      const info = demo ? { ...data, verified_until: new Date(Date.now() + interval * 86400000).toISOString() }
        : await request<Verification>("/api/v1/verifications", post(data));
      if (demo) change(state => { state.verification = info; });
      return t("复核已记录，下次复核日期为 ", "Verified. Next review on ") + new Date(info.verified_until).toLocaleDateString(api.lang);
    },
    async annotate(quote: string, text: string) {
      await assertCurrent();
      const i = doc.content_markdown.indexOf(quote);
      if (i === -1) throw new Error(t("请使用正文中的原文。", "Use an exact quote from the document."));
      const data = {
        document_id: doc.id, quote_exact: quote, quote_prefix: doc.content_markdown.slice(Math.max(0, i - 36), i),
        quote_suffix: doc.content_markdown.slice(i + quote.length, i + quote.length + 36),
        line_hint: doc.content_markdown.slice(0, i).split("\n").length, body_markdown: text,
      };
      if (!demo) await request("/api/v1/annotations", post(data));
      else change(state => state.annotations.unshift({ ...data, status: "open" }));
      return t("已添加批注。", "Annotation added.");
    },
    async reanchor() {
      const count = { anchored: 0, orphaned: 0 };
      if (!demo) Object.assign(count, await request(path + "/reanchor", post({})));
      else change(state => {
        for (const row of state.annotations) {
          if (row.status !== "open") continue;
          if (doc.content_markdown.includes(row.quote_exact)) count.anchored++;
          else { row.status = "orphaned"; count.orphaned++; }
        }
      });
      return t("已定位 ", "Matched ") + count.anchored + t(" 条，未匹配 ", ", unmatched ") + count.orphaned;
    },
  };
}
