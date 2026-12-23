"use client";

import { useMemo, useState } from "react";
import "./diff-viewer.css";

export type DiffRow = {
  t: "ctx" | "add" | "del" | "hunk";
  o: number | null;
  n: number | null;
  c: string;
};

export type ParsedDiffFile = {
  path: string;
  tag: "M" | "A" | "D";
  add: number;
  del: number;
  rows: DiffRow[];
};

/** Parse unified diff text into per-file line records with add/del statistics. */
export function parseUnifiedDiff(raw: string, fallbackPath = "patch.diff"): ParsedDiffFile[] {
  const lines = String(raw || "").replace(/\r\n/g, "\n").split("\n");
  const files: ParsedDiffFile[] = [];
  let cur: ParsedDiffFile | null = null;
  let oLn = 1;
  let nLn = 1;
  let pendingOld = "";

  const ensure = (path: string, tag: "M" | "A" | "D" = "M"): ParsedDiffFile => {
    const next: ParsedDiffFile = { path: path || fallbackPath, tag, add: 0, del: 0, rows: [] };
    files.push(next);
    oLn = 1;
    nLn = 1;
    return next;
  };

  for (const line of lines) {
    if (line.startsWith("diff --git ")) {
      const m = / b\/(.+)$/.exec(line);
      cur = ensure(m ? m[1].trim() : fallbackPath, "M");
      pendingOld = "";
      continue;
    }
    if (line.startsWith("new file mode")) {
      if (cur) cur.tag = "A";
      continue;
    }
    if (line.startsWith("deleted file mode")) {
      if (cur) cur.tag = "D";
      continue;
    }
    if (line.startsWith("--- ")) {
      pendingOld = line.slice(4).trim();
      continue;
    }
    if (line.startsWith("+++ ")) {
      const next = line.slice(4).trim().replace(/^b\//, "");
      if (next && next !== "/dev/null") {
        if (!cur || cur.rows.length > 0) cur = ensure(next, pendingOld === "/dev/null" ? "A" : "M");
        else {
          cur.path = next;
          if (pendingOld === "/dev/null") cur.tag = "A";
        }
      } else if (cur) {
        cur.tag = "D";
      }
      continue;
    }
    if (line.startsWith("@@ ")) {
      const m = /@@ -(\d+)(?:,\d+)? \+(\d+)/.exec(line);
      if (m) {
        oLn = Number(m[1]);
        nLn = Number(m[2]);
      }
      if (!cur) cur = ensure(fallbackPath);
      cur.rows.push({ t: "hunk", o: null, n: null, c: line });
      continue;
    }
    if (line.startsWith("index ") || line.startsWith("similarity ") || line.startsWith("rename ")) continue;
    if (!cur) cur = ensure(fallbackPath);
    if (line.startsWith("+")) {
      cur.add++;
      cur.rows.push({ t: "add", o: null, n: nLn++, c: line.slice(1) });
    } else if (line.startsWith("-")) {
      cur.del++;
      cur.rows.push({ t: "del", o: oLn++, n: null, c: line.slice(1) });
    } else if (line.length > 0 || cur.rows.length > 0) {
      cur.rows.push({ t: "ctx", o: oLn++, n: nLn++, c: line.startsWith(" ") ? line.slice(1) : line });
    }
  }
  return files.filter(f => f.rows.length > 0);
}

type WordSeg = { text: string; kind: "eq" | "del" | "ins" };

function tokenize(str: string): string[] {
  return str.match(/[\u4e00-\u9fa5]+|[A-Za-z0-9_]+|\s+|./g) ?? [];
}

/** Intra-line word-level diff using prefix/suffix trimming + bounded LCS. */
export function computeWordDiff(oldStr: string, newStr: string): { left: WordSeg[]; right: WordSeg[] } {
  if (oldStr === newStr) {
    return { left: [{ text: oldStr, kind: "eq" }], right: [{ text: newStr, kind: "eq" }] };
  }
  const a = tokenize(oldStr);
  const b = tokenize(newStr);
  let pre = 0;
  while (pre < a.length && pre < b.length && a[pre] === b[pre]) pre++;
  let suf = 0;
  while (suf < a.length - pre && suf < b.length - pre && a[a.length - 1 - suf] === b[b.length - 1 - suf]) suf++;
  const preText = a.slice(0, pre).join("");
  const sufText = a.slice(a.length - suf).join("");
  const aMid = a.slice(pre, a.length - suf);
  const bMid = b.slice(pre, b.length - suf);

  const left: WordSeg[] = preText ? [{ text: preText, kind: "eq" }] : [];
  const right: WordSeg[] = preText ? [{ text: preText, kind: "eq" }] : [];

  if (aMid.length * bMid.length > 2500) {
    if (aMid.length) left.push({ text: aMid.join(""), kind: "del" });
    if (bMid.length) right.push({ text: bMid.join(""), kind: "ins" });
  } else {
    const m = aMid.length;
    const n = bMid.length;
    const dp: Uint16Array[] = Array.from({ length: m + 1 }, () => new Uint16Array(n + 1));
    for (let i = m - 1; i >= 0; i--) {
      for (let j = n - 1; j >= 0; j--) {
        dp[i][j] = aMid[i] === bMid[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
      }
    }
    let i = 0;
    let j = 0;
    while (i < m || j < n) {
      if (i < m && j < n && aMid[i] === bMid[j]) {
        left.push({ text: aMid[i], kind: "eq" });
        right.push({ text: bMid[j], kind: "eq" });
        i++; j++;
      } else if (i < m && (j === n || dp[i + 1][j] >= dp[i][j + 1])) {
        left.push({ text: aMid[i++], kind: "del" });
      } else {
        right.push({ text: bMid[j++], kind: "ins" });
      }
    }
  }
  if (sufText) {
    left.push({ text: sufText, kind: "eq" });
    right.push({ text: sufText, kind: "eq" });
  }
  return { left, right };
}

type SplitPair = { left: DiffRow | null; right: DiffRow | null };

function pairRows(rows: DiffRow[]): SplitPair[] {
  const out: SplitPair[] = [];
  let i = 0;
  while (i < rows.length) {
    const r = rows[i];
    if (r.t === "ctx" || r.t === "hunk") {
      out.push({ left: r, right: r });
      i++;
      continue;
    }
    const dels: DiffRow[] = [];
    const adds: DiffRow[] = [];
    while (i < rows.length && rows[i].t === "del") dels.push(rows[i++]);
    while (i < rows.length && rows[i].t === "add") adds.push(rows[i++]);
    const n = Math.max(dels.length, adds.length);
    for (let k = 0; k < n; k++) {
      out.push({ left: dels[k] ?? null, right: adds[k] ?? null });
    }
  }
  return out;
}

function Segs({ segs }: { segs: WordSeg[] }) {
  return (
    <>
      {segs.map((s, idx) =>
        s.kind === "del" ? (
          <del key={idx} className="xy-d2h-wdel">{s.text}</del>
        ) : s.kind === "ins" ? (
          <ins key={idx} className="xy-d2h-wins">{s.text}</ins>
        ) : (
          <span key={idx}>{s.text}</span>
        ),
      )}
    </>
  );
}

type Props = {
  /** Raw unified diff string or pre-parsed files. */
  raw?: string;
  files?: ParsedDiffFile[];
  defaultMode?: "unified" | "split";
  compact?: boolean;
  onExpandSplit?: () => void;
  zh?: boolean;
};

/**
 * Diff2Html-inspired code diff reviewer shared across Web Studio (rooms & chat).
 * Supports interactive file summary, M/A/D badges, Unified / Side-by-Side toggle,
 * intra-line word diff highlighting, dual sticky line numbers, and zero native <select>.
 */
export default function DiffViewer({
  raw,
  files: filesProp,
  defaultMode = "unified",
  compact = false,
  onExpandSplit,
  zh = true,
}: Props) {
  const files = useMemo(
    () => (filesProp && filesProp.length ? filesProp : parseUnifiedDiff(raw ?? "")),
    [filesProp, raw],
  );
  const [mode, setMode] = useState<"unified" | "split">(defaultMode);
  const [fileIdx, setFileIdx] = useState(0);
  const [showList, setShowList] = useState(!compact && files.length > 1);

  if (!files.length) return null;
  const safeIdx = Math.min(fileIdx, files.length - 1);
  const active = files[safeIdx];
  const pairs = pairRows(active.rows);
  const totalAdd = files.reduce((s, f) => s + f.add, 0);
  const totalDel = files.reduce((s, f) => s + f.del, 0);

  return (
    <div className={`xy-d2h${compact ? " is-compact" : ""}`}>
      <div className="xy-d2h-bar">
        <div className="xy-d2h-bar-l">
          {files.length > 1 && (
            <button
              type="button"
              className="xy-d2h-chip"
              onClick={() => setShowList(v => !v)}
            >
              {showList ? (zh ? "收起文件" : "Hide files") : `${files.length} ${zh ? "个文件" : "files"}`}
            </button>
          )}
          <span className={`xy-d2h-tag is-${active.tag.toLowerCase()}`}>{active.tag}</span>
          <code className="xy-d2h-path" title={active.path}>{active.path}</code>
          <span className="xy-d2h-stat">
            <b className="is-add">+{files.length > 1 ? totalAdd : active.add}</b>
            <b className="is-del">-{files.length > 1 ? totalDel : active.del}</b>
          </span>
        </div>
        <div className="xy-d2h-bar-r">
          {!compact && (
            <div className="xy-d2h-seg" role="group" aria-label={zh ? "对比视图" : "Diff view mode"}>
              <button
                type="button"
                className={mode === "unified" ? "is-on" : ""}
                onClick={() => setMode("unified")}
              >
                {zh ? "逐行" : "Unified"}
              </button>
              <button
                type="button"
                className={mode === "split" ? "is-on" : ""}
                onClick={() => setMode("split")}
              >
                {zh ? "并排" : "Split"}
              </button>
            </div>
          )}
          {compact && onExpandSplit && (
            <button type="button" className="xy-d2h-chip" onClick={onExpandSplit}>
              {zh ? "并排对比" : "Split view"}
            </button>
          )}
        </div>
      </div>

      {showList && files.length > 1 && (
        <div className="xy-d2h-summary">
          {files.map((f, i) => (
            <button
              type="button"
              key={f.path + i}
              className={`xy-d2h-file${i === safeIdx ? " is-on" : ""}`}
              onClick={() => setFileIdx(i)}
            >
              <span className={`xy-d2h-tag is-${f.tag.toLowerCase()}`}>{f.tag}</span>
              <code className="xy-d2h-file-name">{f.path}</code>
              <span className="xy-d2h-stat">
                <b className="is-add">+{f.add}</b>
                <b className="is-del">-{f.del}</b>
              </span>
            </button>
          ))}
        </div>
      )}

      <div className="xy-d2h-scroll">
        {mode === "unified" || compact ? (
          <div className="xy-d2h-unified">
            {pairs.map((p, idx) => {
              if (p.left && p.right && p.left.t === "del" && p.right.t === "add") {
                const w = computeWordDiff(p.left.c, p.right.c);
                return (
                  <div key={idx}>
                    <div className="xy-d2h-row is-del">
                      <span className="xy-d2h-ln">{p.left.o ?? ""}</span>
                      <span className="xy-d2h-ln" />
                      <span className="xy-d2h-sig">-</span>
                      <span className="xy-d2h-code"><Segs segs={w.left} /></span>
                    </div>
                    <div className="xy-d2h-row is-add">
                      <span className="xy-d2h-ln" />
                      <span className="xy-d2h-ln">{p.right.n ?? ""}</span>
                      <span className="xy-d2h-sig">+</span>
                      <span className="xy-d2h-code"><Segs segs={w.right} /></span>
                    </div>
                  </div>
                );
              }
              const row = p.left ?? p.right;
              if (!row) return null;
              return (
                <div key={idx} className={`xy-d2h-row is-${row.t}`}>
                  <span className="xy-d2h-ln">{row.o ?? ""}</span>
                  <span className="xy-d2h-ln">{row.n ?? ""}</span>
                  <span className="xy-d2h-sig">{row.t === "add" ? "+" : row.t === "del" ? "-" : " "}</span>
                  <span className="xy-d2h-code">{row.c}</span>
                </div>
              );
            })}
          </div>
        ) : (
          <table className="xy-d2h-split">
            <tbody>
              {pairs.map((p, idx) => {
                const l = p.left;
                const r = p.right;
                const lc = !l ? "empty" : l.t;
                const rc = !r ? "empty" : r.t;
                const wd = l && r && l.t === "del" && r.t === "add" ? computeWordDiff(l.c, r.c) : null;
                return (
                  <tr key={idx}>
                    <td className={`xy-d2h-sln is-${lc}`}>{l?.o ?? ""}</td>
                    <td className={`xy-d2h-scode is-${lc}`}>
                      {wd ? <Segs segs={wd.left} /> : (l?.c ?? "")}
                    </td>
                    <td className={`xy-d2h-sln is-${rc}`}>{r?.n ?? ""}</td>
                    <td className={`xy-d2h-scode is-${rc}`}>
                      {wd ? <Segs segs={wd.right} /> : (r?.c ?? "")}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}
