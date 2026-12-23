// Functional verification for the virtualized long-conversation message list (demo perf seed).
// Usage: node chat-msg-virt-check.cjs [base-url]   (default http://127.0.0.1:3101)
// Checks desktop 1000-message demo: virtual window, open-at-bottom, send, quote jump, load older anchor;
// then mobile 390x844 with 200 messages. Writes %TEMP%/xy-virt-report.json.
// Set CHROME_PATH if Chrome is not at the default Windows location; CDP_PORT overrides 9349.
const { spawn } = require("child_process");
const fs = require("fs");
const os = require("os");
const path = require("path");
const chrome = process.env.CHROME_PATH || "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const base = process.argv[2] || "http://127.0.0.1:3101";
const port = Number(process.env.CDP_PORT || 9349);
const prof = fs.mkdtempSync(path.join(os.tmpdir(), "xy-cdp-"));
const child = spawn(chrome, ["--headless=new", "--disable-gpu", "--hide-scrollbars", `--user-data-dir=${prof}`, "--window-size=1280,900", `--remote-debugging-port=${port}`, "about:blank"], { stdio: "ignore" });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
(async () => {
  const report = { steps: [], errors: [] };
  const step = (name, data) => { report.steps.push({ name, ...data }); console.log(name, JSON.stringify(data)); };
  try {
    let list;
    for (let i = 0; i < 40; i++) { try { list = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json(); if (list.some((t) => t.type === "page")) break; } catch {} await sleep(250); }
    const page = list.find((t) => t.type === "page");
    const ws = new WebSocket(page.webSocketDebuggerUrl);
    let id = 0; const pending = new Map();
    ws.onmessage = (ev) => {
      const m = JSON.parse(ev.data);
      if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); return; }
      if (m.method === "Runtime.exceptionThrown") report.errors.push(String(m.params.exceptionDetails?.exception?.description || m.params.exceptionDetails?.text || "").slice(0, 300));
    };
    await new Promise((r) => (ws.onopen = r));
    const send = (method, params = {}) => new Promise((res) => { const i = ++id; pending.set(i, res); ws.send(JSON.stringify({ id: i, method, params })); });
    const evalv = async (expression) => {
      const r = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
      if (r.result?.exceptionDetails) throw new Error("eval: " + JSON.stringify(r.result.exceptionDetails).slice(0, 400));
      return r.result?.result?.value;
    };
    const waitFor = async (expr, ms) => { const t = Date.now(); while (Date.now() - t < ms) { if (await evalv(expr)) return true; await sleep(120); } return false; };
    await send("Page.enable"); await send("Runtime.enable");

    // ---------- desktop ----------
    await send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false });
    await send("Page.navigate", { url: base + "/studio?view=chat&demo=1&perf=1000" });
    if (!(await waitFor(`!!document.querySelector('.xm-conv')`, 60000))) throw new Error("conv list not ready");
    await sleep(500);
    await evalv(`document.querySelector('.xm-conv').click(); true`);
    if (!(await waitFor(`!!document.getElementById('xm-msg-perf-999')`, 20000))) throw new Error("last perf message never mounted");
    await sleep(900);
    const snap = `(() => { const el = document.querySelector('.xm-msgs'); const rows = [...document.querySelectorAll('.xm-msg-row')]; const box = el.getBoundingClientRect(); const vis = rows.filter(r => { const b = r.getBoundingClientRect(); return b.bottom > box.top && b.top < box.bottom; }); const last = document.getElementById('xm-msg-perf-999'); const lb = last ? last.getBoundingClientRect() : null; return JSON.stringify({ virtual: !!document.querySelector('.xm-msg-vlist'), rows: rows.length, vis: vis.length, nodes: document.querySelectorAll('*').length, top: Math.round(el.scrollTop), sh: Math.round(el.scrollHeight), ch: el.clientHeight, gap: Math.round(el.scrollHeight - el.scrollTop - el.clientHeight), lastVisible: !!(lb && lb.top < box.bottom && lb.bottom > box.top), lastText: document.getElementById('xm-msg-perf-999')?.innerText?.slice(0, 40) || '' }); })()`;
    step("open", JSON.parse(await evalv(snap)));

    // send a message -> should append and stay pinned to bottom
    await evalv(`(() => {
      const ta = document.querySelector('.xm-composer textarea');
      const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set;
      setter.call(ta, '虚拟列表发送测试消息');
      ta.dispatchEvent(new Event('input', { bubbles: true }));
      return true;
    })()`);
    await sleep(200);
    await evalv(`document.querySelector('.xm-send').click(); true`);
    await sleep(900);
    const sent = JSON.parse(await evalv(`(() => { const el = document.querySelector('.xm-msgs'); const rows = [...document.querySelectorAll('.xm-msg-row')]; const lastRow = rows[rows.length - 1]; const box = el.getBoundingClientRect(); const lb = lastRow ? lastRow.getBoundingClientRect() : null; return JSON.stringify({ rows: rows.length, gap: Math.round(el.scrollHeight - el.scrollTop - el.clientHeight), lastRowId: lastRow?.id, lastVisible: !!(lb && lb.top < box.bottom && lb.bottom > box.top), lastText: lastRow?.innerText?.slice(0, 60), input: document.querySelector('.xm-composer textarea').value, err: document.querySelector('.xm-err')?.innerText || '' }); })()`));
    step("send", sent);

    // quote jump: click the reply block of a rendered reply message
    const quoteInfo = JSON.parse(await evalv(`(() => {
      const qs = [...document.querySelectorAll('.xm-msg-row .xm-quote')].filter(q => q.id !== 'none');
      const q = qs[0];
      if (!q) return JSON.stringify({ clicked: false });
      const row = q.closest('.xm-msg-row');
      const rowId = row?.id || '';
      const idx = Number(rowId.replace('xm-msg-perf-', ''));
      q.click();
      return JSON.stringify({ clicked: true, rowId, targetId: 'xm-msg-perf-' + (idx - 5) });
    })()`));
    step("quote", quoteInfo);
    if (quoteInfo.clicked) {
      await sleep(1200);
      const qres = JSON.parse(await evalv(`(() => { const t = document.getElementById(${JSON.stringify(quoteInfo.targetId || "xm-msg-perf-0")}); const el = document.querySelector('.xm-msgs'); const box = el.getBoundingClientRect(); if (!t) return JSON.stringify({ mounted: false }); const b = t.getBoundingClientRect(); return JSON.stringify({ mounted: true, inView: b.bottom > box.top && b.top < box.bottom, hit: t.classList.contains('is-quote-hit'), top: Math.round(b.top) }); })()`));
      step("quoteTarget", qres);
    }

    // load earlier: scroll to top, click the older button, verify anchor stays put
    await evalv(`(() => { const el = document.querySelector('.xm-msgs'); el.style.scrollBehavior = 'auto'; el.scrollTop = 0; el.style.scrollBehavior = ''; return true; })()`);
    await sleep(600);
    const beforeOlder = JSON.parse(await evalv(`(() => { const el = document.querySelector('.xm-msgs'); const box = el.getBoundingClientRect(); const rows = [...document.querySelectorAll('.xm-msg-row')]; const anchor = rows.find(r => r.getBoundingClientRect().bottom > box.top + 1); const btn = document.querySelector('.xm-older'); return JSON.stringify({ btn: !!btn, btnText: btn?.innerText || '', anchorId: anchor?.id || '', anchorTop: anchor ? Math.round(anchor.getBoundingClientRect().top) : 0, sh: Math.round(el.scrollHeight), rows: rows.length }); })()`));
    step("olderBefore", beforeOlder);
    if (beforeOlder.btn) {
      await evalv(`document.querySelector('.xm-older').click(); true`);
      await sleep(1000);
      const afterOlder = JSON.parse(await evalv(`(() => { const el = document.querySelector('.xm-msgs'); const a = document.getElementById(${JSON.stringify(beforeOlder.anchorId || "")}); const old = document.querySelector('.xm-msg-row[id^="xm-msg-perf-old-"]'); const box = el.getBoundingClientRect(); return JSON.stringify({ sh: Math.round(el.scrollHeight), top: Math.round(el.scrollTop), anchorTop: a ? Math.round(a.getBoundingClientRect().top) : null, anchorDelta: a ? Math.round(a.getBoundingClientRect().top - ${Number(beforeOlder.anchorTop)}) : null, olderRows: document.querySelectorAll('.xm-msg-row[id^="xm-msg-perf-old-"]').length, olderMounted: !!old, olderInView: old ? (() => { const b = old.getBoundingClientRect(); return b.bottom > box.top && b.top < box.bottom; })() : false, btnStill: !!document.querySelector('.xm-older'), rows: document.querySelectorAll('.xm-msg-row').length }); })()`));
      step("olderAfter", afterOlder);
    }

    // back to bottom
    await evalv(`(() => { const el = document.querySelector('.xm-msgs'); el.scrollTop = el.scrollHeight; return true; })()`);
    await sleep(700);
    step("bottomAgain", JSON.parse(await evalv(`(() => { const el = document.querySelector('.xm-msgs'); const last = document.querySelector('.xm-msg-row:last-of-type'); const rows = [...document.querySelectorAll('.xm-msg-row')]; const lastRow = rows[rows.length - 1]; const box = el.getBoundingClientRect(); const b = lastRow.getBoundingClientRect(); return JSON.stringify({ gap: Math.round(el.scrollHeight - el.scrollTop - el.clientHeight), lastId: lastRow.id, lastVisible: b.top < box.bottom && b.bottom > box.top, rows: rows.length }); })()`)));

    // ---------- mobile ----------
    await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 844, deviceScaleFactor: 2, mobile: true });
    await send("Page.navigate", { url: base + "/studio?view=chat&demo=1&perf=200" });
    if (!(await waitFor(`!!document.querySelector('.xm-conv')`, 60000))) throw new Error("mobile conv list not ready");
    await sleep(500);
    await evalv(`document.querySelector('.xm-conv').click(); true`);
    if (!(await waitFor(`!!document.getElementById('xm-msg-perf-199')`, 20000))) throw new Error("mobile last perf message never mounted");
    await sleep(900);
    step("mobile", JSON.parse(await evalv(`(() => { const el = document.querySelector('.xm-msgs'); const rows = [...document.querySelectorAll('.xm-msg-row')]; const last = document.getElementById('xm-msg-perf-199'); const box = el.getBoundingClientRect(); const b = last ? last.getBoundingClientRect() : null; return JSON.stringify({ innerW: innerWidth, scrollW: document.documentElement.scrollWidth, virtual: !!document.querySelector('.xm-msg-vlist'), rows: rows.length, gap: Math.round(el.scrollHeight - el.scrollTop - el.clientHeight), lastVisible: !!(b && b.top < box.bottom && b.bottom > box.top), err: document.querySelector('.xm-err')?.innerText || '' }); })()`)));

    report.errors = report.errors.slice(0, 10);
    console.log("ERRORS", JSON.stringify(report.errors));
    fs.writeFileSync(path.join(os.tmpdir(), "xy-virt-report.json"), JSON.stringify(report, null, 2));
    ws.close();
  } catch (e) {
    console.error("ERR", e);
    report.errors.push(String(e));
    fs.writeFileSync(path.join(os.tmpdir(), "xy-virt-report.json"), JSON.stringify(report, null, 2));
  } finally { try { child.kill(); } catch {} try { fs.rmSync(prof, { recursive: true, force: true }); } catch {} }
})();