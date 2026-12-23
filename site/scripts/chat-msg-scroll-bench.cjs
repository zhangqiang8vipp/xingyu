// Large-conversation scroll benchmark via headless Chrome DevTools Protocol.
// Usage: RUNS=3 FRAMES_UP=90 FRAMES_DOWN=90 STEP=520 node chat-msg-scroll-bench.cjs <url> <out.json> [width] [height]
// <url> should be the demo chat with the perf seed, e.g. http://127.0.0.1:3101/studio?view=chat&demo=1&perf=10000
// Set CHROME_PATH if Chrome is not at the default Windows location; CDP_PORT overrides 9347.
const { spawn } = require("child_process");
const fs = require("fs");
const os = require("os");
const path = require("path");
const chrome = process.env.CHROME_PATH || "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const url = process.argv[2] || "http://127.0.0.1:3101/studio?view=chat&demo=1&perf=10000";
const outFile = process.argv[3] || path.join(os.tmpdir(), "xy-msgperf.json");
const W = Number(process.argv[4] || 1280);
const H = Number(process.argv[5] || 900);
const port = Number(process.env.CDP_PORT || 9347);
const prof = fs.mkdtempSync(path.join(os.tmpdir(), "xy-cdp-"));
const child = spawn(chrome, [
  "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
  "--disable-background-timer-throttling", "--disable-renderer-backgrounding", "--disable-backgrounding-occluded-windows",
  `--user-data-dir=${prof}`, `--window-size=${W},${H}`,
  `--remote-debugging-port=${port}`, "about:blank",
], { stdio: "ignore" });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
function pct(sorted, p) {
  if (!sorted.length) return 0;
  const i = Math.min(sorted.length - 1, Math.max(0, Math.ceil((p / 100) * sorted.length) - 1));
  return Math.round(sorted[i] * 10) / 10;
}
(async () => {
  const result = { url, viewport: { width: W, height: H }, at: new Date().toISOString() };
  try {
    let list;
    for (let i = 0; i < 40; i++) {
      try { list = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json(); if (list.some((t) => t.type === "page")) break; } catch {}
      await sleep(250);
    }
    const page = list.find((t) => t.type === "page");
    const ws = new WebSocket(page.webSocketDebuggerUrl);
    let id = 0; const pending = new Map();
    const errors = [];
    ws.onmessage = (ev) => {
      const m = JSON.parse(ev.data);
      if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); return; }
      if (m.method === "Runtime.exceptionThrown") {
        const d = m.params.exceptionDetails;
        errors.push(String(d.exception?.description || d.text || "exception").slice(0, 300));
      }
    };
    await new Promise((r) => (ws.onopen = r));
    const send = (method, params = {}) => new Promise((res) => { const i = ++id; pending.set(i, res); ws.send(JSON.stringify({ id: i, method, params })); });
    const evalv = async (expression) => {
      const r = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
      if (r.result?.exceptionDetails) throw new Error("eval failed: " + JSON.stringify(r.result.exceptionDetails).slice(0, 400));
      return r.result?.result?.value;
    };
    await send("Page.enable");
    await send("Runtime.enable");
    await send("Emulation.setDeviceMetricsOverride", { width: W, height: H, deviceScaleFactor: 1, mobile: false });
    await send("Page.navigate", { url });

    // Wait for the conversation list to hydrate.
    const t0 = Date.now();
    let ready = false;
    while (Date.now() - t0 < 120000) {
      try { ready = await evalv(`!!document.querySelector('.xm-conv')`); } catch {}
      if (ready) break;
      await sleep(250);
    }
    result.listReadyMs = Date.now() - t0;
    if (!ready) throw new Error("conversation list never rendered");
    await sleep(800);

    // Click the conversation and watch for the newest message row to be on screen.
    const perfN = (() => { try { return new URL(url).searchParams.get("perf") || ""; } catch { return ""; } })();
    await evalv(`(() => {
      window.__perfState = null;
      const N = ${JSON.stringify(perfN)};
      const lastId = N ? 'xm-msg-perf-' + (Number(N) - 1) : '';
      const watch = new Promise((resolve) => {
        const t0 = performance.now();
        const done = (extra) => resolve(Object.assign({ openMs: Math.round(performance.now() - t0) }, extra));
        const check = () => {
          const msgs = document.querySelector('.xm-msgs');
          const rows = document.querySelectorAll('.xm-msg-row').length;
          if (msgs && rows > 0 && (!lastId || document.getElementById(lastId))) {
            const lastEl = lastId ? document.getElementById(lastId) : null;
            done({
              rows,
              domNodes: document.querySelectorAll('*').length,
              scrollHeight: Math.round(msgs.scrollHeight),
              scrollTop: Math.round(msgs.scrollTop),
              clientHeight: msgs.clientHeight,
              atBottom: Math.round(msgs.scrollHeight - msgs.scrollTop - msgs.clientHeight),
              lastRowTop: lastEl ? Math.round(lastEl.getBoundingClientRect().top) : null,
            });
            return;
          }
          requestAnimationFrame(check);
        };
        requestAnimationFrame(check);
        const c = document.querySelector('.xm-conv');
        if (c) c.click();
      });
      watch.then((v) => { window.__perfState = v; });
      return true;
    })()`);
    const openDeadline = Date.now() + 300000;
    let openRes = null;
    let lastLog = Date.now();
    while (Date.now() < openDeadline) {
      await sleep(150);
      const raw = await evalv(`window.__perfState ? JSON.stringify(window.__perfState) : ""`);
      if (raw) { openRes = typeof raw === "string" ? JSON.parse(raw) : raw; break; }
      if (Date.now() - lastLog > 15000) {
        lastLog = Date.now();
        console.log("waiting for 10k open:", (Date.now() - (openDeadline - 300000)) + "ms", await evalv(`JSON.stringify({ rows: document.querySelectorAll('.xm-msg-row').length, sh: document.querySelector('.xm-msgs') ? Math.round(document.querySelector('.xm-msgs').scrollHeight) : 0 })`));
      }
    }
    if (!openRes) throw new Error("open wait timeout: newest message row never mounted");
    result.open = openRes;

    // Let layout / measurement settle.
    await sleep(2500);
    result.settled = await evalv(`(() => {
      const el = document.querySelector('.xm-msgs');
      const rows = document.querySelectorAll('.xm-msg-row');
      const vlist = document.querySelector('.xm-msg-vlist');
      return {
        rows: rows.length,
        domNodes: document.querySelectorAll('*').length,
        scrollHeight: Math.round(el.scrollHeight), scrollTop: Math.round(el.scrollTop), clientHeight: el.clientHeight,
        virtual: !!vlist, vlistHeight: vlist ? Math.round(vlist.getBoundingClientRect().height) : null,
      };
    })()`);

    // Scroll up then back down for RUNS repetitions; sample rAF frame deltas.
    const RUNS = Number(process.env.RUNS || 3);
    const FRAMES_UP = Number(process.env.FRAMES_UP || 90);
    const FRAMES_DOWN = Number(process.env.FRAMES_DOWN || 90);
    const STEP = Number(process.env.STEP || 520);
    const bench = await evalv(`(async () => {
      const el = document.querySelector('.xm-msgs');
      el.style.scrollBehavior = 'auto';
      const RUNS = ${RUNS}, UP = ${FRAMES_UP}, DOWN = ${FRAMES_DOWN}, STEP = ${STEP};
      const snap = () => { const m = document.querySelector('.xm-msg-row'); return m ? m.getBoundingClientRect().height : 0; };
      el.scrollTop = el.scrollHeight;
      await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
      const longTasks = [];
      let obs = null;
      try { obs = new PerformanceObserver((l) => { for (const e of l.getEntries()) longTasks.push(Math.round(e.duration)); }); obs.observe({ entryTypes: ['longtask'] }); } catch {}
      const frames = [];
      const rowSamples = [];
      for (let run = 0; run < RUNS; run++) {
        await new Promise((resolve) => {
          let count = 0;
          let last = 0;
          const tick = (ts) => {
            if (count > 0) { if (count > 2) frames.push(ts - last); }
            last = ts;
            if (count < UP) el.scrollTop = Math.max(0, el.scrollTop - STEP);
            else if (count < UP + DOWN) el.scrollTop = Math.min(el.scrollHeight - el.clientHeight, el.scrollTop + STEP);
            count++;
            if (count >= UP + DOWN) { resolve(); return; }
            requestAnimationFrame(tick);
          };
          requestAnimationFrame(tick);
        });
        rowSamples.push(Math.round(snap() * 10) / 10);
      }
      if (obs) obs.disconnect();
      return { frames, longTasks, rowSamples, endScrollTop: Math.round(el.scrollTop), endScrollHeight: Math.round(el.scrollHeight) };
    })()`);
    const sorted = bench.frames.slice().sort((a, b) => a - b);
    result.scroll = {
      runs: RUNS, framesUp: FRAMES_UP, framesDown: FRAMES_DOWN, step: STEP,
      samples: sorted.length,
      p50: pct(sorted, 50), p95: pct(sorted, 95), p99: pct(sorted, 99),
      max: sorted.length ? Math.round(sorted[sorted.length - 1] * 10) / 10 : 0,
      avg: sorted.length ? Math.round((sorted.reduce((a, b) => a + b, 0) / sorted.length) * 10) / 10 : 0,
      over33: sorted.filter((x) => x > 33.4).length,
      over50: sorted.filter((x) => x > 50).length,
      longTasks: bench.longTasks.length,
      longTaskMaxMs: bench.longTasks.length ? Math.max(...bench.longTasks) : 0,
      rowSamples: bench.rowSamples,
      endScrollTop: bench.endScrollTop,
      endScrollHeight: bench.endScrollHeight,
    };
    result.errors = errors;
    ws.close();
  } catch (e) {
    result.error = String(e && e.stack ? e.stack : e);
  } finally {
    try { child.kill(); } catch {}
    try { fs.rmSync(prof, { recursive: true, force: true }); } catch {}
    fs.writeFileSync(outFile, JSON.stringify(result, null, 2));
    console.log(JSON.stringify(result, null, 2));
  }
})();