/* =========================================================================
   星屿 XINGYU — Offline Markdown Renderer (marked + DOMPurify)
   Powered by GitHub open-source libraries bundled locally in vendor/:
   - marked (GFM tables, task lists, headings, code fences, links)
   - DOMPurify (strict XSS sanitization before inserting into DOM)
========================================================================= */
(function (root) {
  "use strict";

  const { I, esc } = root.XYIcons;

  function parseInlineDiff(text, fallbackName = "变更片段") {
    const lines = String(text || "").replace(/\r/g, "").split("\n");
    const files = [];
    let cur = null;
    let oLn = 1;
    let nLn = 1;
    const ensure = (p) => {
      if (!cur || cur.path !== p) {
        cur = { path: p, add: 0, del: 0, rows: [] };
        files.push(cur);
      }
    };
    lines.forEach((line) => {
      if (line.startsWith("+++ ")) {
        const p = line.slice(4).trim().replace(/^b\//, "");
        if (p && p !== "/dev/null") ensure(p);
        return;
      }
      if (line.startsWith("--- ")) return;
      if (line.startsWith("@@ ")) {
        const m = line.match(/@@ -(\d+)(?:,\d+)? \+(\d+)/);
        if (m) { oLn = Number(m[1]); nLn = Number(m[2]); }
        return;
      }
      if (!cur) ensure(fallbackName);
      if (line.startsWith("+")) { cur.add++; cur.rows.push({ t: "add", o: null, n: nLn++, c: line.slice(1) }); }
      else if (line.startsWith("-")) { cur.del++; cur.rows.push({ t: "del", o: oLn++, n: null, c: line.slice(1) }); }
      else { cur.rows.push({ t: "ctx", o: oLn++, n: nLn++, c: line.startsWith(" ") ? line.slice(1) : line }); }
    });
    return { files };
  }

  function renderCodeFence(codeText, langRaw) {
    const lang = String(langRaw || "").trim().split(/\s+/)[0].toLowerCase();
    const code = String(codeText || "").replace(/\n$/, "");
    if (lang === "diff" || lang === "patch") {
      const parsed = parseInlineDiff(code, "变更片段");
      const f = parsed.files[0];
      if (f) {
        const rowsHtml = f.rows.map((r) => `<div class="ud-row ${r.t}"><span class="ud-ln">${r.o ?? ""}</span><span class="ud-ln">${r.n ?? ""}</span><span class="ud-sig">${r.t === "add" ? "+" : r.t === "del" ? "-" : " "}</span><span class="ud-code">${esc(r.c)}</span></div>`).join("");
        return `<div class="fold-card diff-card">
          <button type="button" class="fold-head" data-fold="toggle">
            ${I.file}<span class="trunc mono" style="flex:1;text-align:left">${esc(f.path)}</span>
            <span class="diff-stat-mini"><span class="add">+${f.add}</span><span class="del">-${f.del}</span></span>
            <span class="pin-link" data-open-diff="1">并排对比</span>
          </button>
          <div class="fold-body open"><div class="ud-table">${rowsHtml}</div></div>
        </div>`;
      }
    }
    if (["bash", "sh", "shell", "pwsh", "powershell", "console"].includes(lang)) {
      const lineCnt = code.split("\n").length;
      const ok = !/FAIL|exit status [1-9]|错误|Error:/i.test(code);
      return `<div class="fold-card">
        <button type="button" class="fold-head" data-fold="toggle">
          ${I.term}<span style="flex:1;text-align:left">已运行命令（${lineCnt} 行输出）</span>
          <span class="status-pill ${ok ? "ok" : "err"}">${ok ? "退出码 0" : "异常退出"}</span>
          ${I.chevR}
        </button>
        <div class="fold-body"><pre class="shell-pre mono">${esc(code)}</pre></div>
      </div>`;
    }
    const label = lang || "code";
    return `<div class="md-code-wrap">
      <div class="md-code-head">
        <span class="md-code-lang mono">${esc(label)}</span>
        <button type="button" class="md-copy-btn" data-copy-code="1">复制</button>
      </div>
      <pre class="code-block md-code-pre mono"><code>${esc(code)}</code></pre>
    </div>`;
  }

  let markedInstance = null;
  function getMarked() {
    if (markedInstance) return markedInstance;
    const lib = root.marked;
    if (!lib) return null;
    const MarkedCtor = lib.Marked || (typeof lib === "function" ? lib : null);
    if (MarkedCtor) {
      try {
        const inst = new MarkedCtor({ gfm: true, breaks: true });
        inst.use({
          renderer: {
            code(arg1, arg2) {
              if (arg1 && typeof arg1 === "object") {
                return renderCodeFence(arg1.text || "", arg1.lang || "");
              }
              return renderCodeFence(arg1 || "", arg2 || "");
            },
            table(arg1, arg2) {
              // Fall back to default table HTML wrapped inside a horizontally scrollable div
              let html = "";
              if (arg1 && typeof arg1 === "object" && Array.isArray(arg1.header)) {
                const ths = arg1.header.map((c) => `<th>${this.parser.parseInline(c.tokens || [])}</th>`).join("");
                const trs = (arg1.rows || []).map((row) =>
                  `<tr>${row.map((c) => `<td>${this.parser.parseInline(c.tokens || [])}</td>`).join("")}</tr>`
                ).join("");
                html = `<table><thead><tr>${ths}</tr></thead><tbody>${trs}</tbody></table>`;
              } else {
                html = `<table><thead>${arg1 || ""}</thead><tbody>${arg2 || ""}</tbody></table>`;
              }
              return `<div class="md-table-wrap">${html}</div>`;
            },
            link(arg1, arg2, arg3) {
              let href = "";
              let title = "";
              let text = "";
              if (arg1 && typeof arg1 === "object") {
                href = String(arg1.href || "");
                title = String(arg1.title || "");
                text = this.parser.parseInline(arg1.tokens || []);
              } else {
                href = String(arg1 || "");
                title = String(arg2 || "");
                text = String(arg3 || href);
              }
              const safeHref = /^(https?:|mailto:|#)/i.test(href) ? href : "#";
              const tAttr = title ? ` title="${esc(title)}"` : "";
              return `<a href="${esc(safeHref)}" target="_blank" rel="noopener noreferrer"${tAttr}>${text}</a>`;
            },
          },
        });
        markedInstance = inst;
        return inst;
      } catch {
        return null;
      }
    }
    return lib;
  }

  function enhanceTokens(html) {
    // Only decorate text outside HTML tags/code blocks
    const parts = html.split(/(<pre[\s\S]*?<\/pre>|<code[\s\S]*?<\/code>|<[^>]+>)/g);
    return parts.map((seg, i) => {
      if (i % 2 === 1) return seg;
      let out = seg;
      out = out.replace(/\[\[([^\]]+)\]\]/g, `<button type="button" class="cite-chip" data-doc-title="$1">${I.book}<span>$1</span></button>`);
      out = out.replace(/(^|[^A-Za-z0-9._\-@])(@(?:全体成员|所有人|全体|[A-Za-z0-9][A-Za-z0-9._\-]*))/g, '$1<span class="mention-tag">$2</span>');
      return out;
    }).join("");
  }

  function render(source) {
    const raw = String(source || "");
    if (!raw.trim()) return "";
    const m = getMarked();
    let html = "";
    if (m && typeof m.parse === "function") {
      try {
        html = m.parse(raw);
      } catch {
        html = `<div class="msg-prose">${esc(raw).replace(/\n/g, "<br>")}</div>`;
      }
    } else {
      html = `<div class="msg-prose">${esc(raw).replace(/\n/g, "<br>")}</div>`;
    }
    html = enhanceTokens(html);
    if (root.DOMPurify && typeof root.DOMPurify.sanitize === "function") {
      html = root.DOMPurify.sanitize(html, {
        USE_PROFILES: { html: true, svg: true, svgFilters: false },
        ADD_ATTR: ["target", "rel", "data-fold", "data-open-diff", "data-copy-code", "data-doc-title", "data-doc-id"],
      });
    }
    return `<div class="md-body">${html}</div>`;
  }

  function bindCodeCopy(container) {
    if (!container) return;
    container.querySelectorAll("[data-copy-code]").forEach((btn) => {
      if (btn._xyCopyBound) return;
      btn._xyCopyBound = true;
      btn.onclick = async (e) => {
        e.stopPropagation();
        const wrap = btn.closest(".md-code-wrap");
        const codeEl = wrap && wrap.querySelector("code");
        const text = codeEl ? codeEl.textContent || "" : "";
        try {
          await navigator.clipboard.writeText(text);
          const old = btn.textContent;
          btn.textContent = "已复制";
          window.setTimeout(() => { btn.textContent = old || "复制"; }, 1400);
        } catch {
          if (root.XYApp && root.XYApp.toast) root.XYApp.toast("复制失败，请手动选取");
        }
      };
    });
  }

  root.XYMarkdown = { render, parseInlineDiff, bindCodeCopy };
})(window);
