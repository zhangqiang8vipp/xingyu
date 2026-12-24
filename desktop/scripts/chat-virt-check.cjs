// Desktop (Tauri WebView2) long-thread virtualization verification.
// Seeds a temporary group with 200+ messages in production via API, drives the local release app
// through WebView2 CDP (127.0.0.1:9311), checks windowing / anchor stability / quote+search jump /
// send-at-bottom, writes screenshots + %TEMP%/xy-desktop-virt-report.json, then deletes the group.
const fs = require("fs");
const os = require("os");
const path = require("path");

const PROD = "https://zhangwansen.click";
const API = PROD + "/api/engine/api/v1";
const OUT = process.env.XINGYU_VIRT_OUT || path.join(__dirname, "..", "..", "docs", "reviews", "evidence", "2026-12-23-desktop-chat-virt");
const DPORT = 9311;
const pat = JSON.parse(fs.readFileSync(path.join(os.homedir(), ".xingyu", "config.json"), "utf8")).pat;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const report = { at: new Date().toISOString(), steps: [], errors: [], shots: [], ids: {} };
const step = (name, data) => { report.steps.push({ name, ...data }); console.log(name, JSON.stringify(data)); };

async function api(method, p, body) {
  const res = await fetch(API + p, {
    method,
    headers: { Cookie: "xingyu_session=" + pat, "Content-Type": "application/json" },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let json;
  try { json = JSON.parse(text); } catch { json = { raw: text.slice(0, 300) }; }
  if (!res.ok) throw new Error(method + " " + p + " -> " + res.status + " " + text.slice(0, 300));
  return json;
}

function cdpConnect(wsUrl) {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(wsUrl);
    let id = 0;
    const pending = new Map();
    ws.onmessage = (ev) => {
      const m = JSON.parse(ev.data);
      if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); return; }
      if (m.method === "Runtime.exceptionThrown") {
        report.errors.push("page-exc: " + String(m.params?.exceptionDetails?.exception?.description || m.params?.exceptionDetails?.text || "").slice(0, 200));
      }
    };
    ws.onopen = () => {
      const send = (method, params = {}) => new Promise((res, rej) => {
        const i = ++id;
        pending.set(i, (m) => (m.error ? rej(new Error(method + ": " + JSON.stringify(m.error))) : res(m.result || {})));
        ws.send(JSON.stringify({ id: i, method, params }));
      });
      const evalv = async (expression) => {
        const r = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
        if (r.exceptionDetails) throw new Error("eval: " + JSON.stringify(r.exceptionDetails).slice(0, 400));
        return r.result?.value;
      };
      resolve({ ws, send, evalv });
    };
    ws.onerror = () => reject(new Error("ws connect failed: " + wsUrl));
  });
}

async function waitFor(evalv, expr, ms, label) {
  const t = Date.now();
  while (Date.now() - t < ms) {
    try { if (await evalv(expr)) return true; } catch {}
    await sleep(120);
  }
  throw new Error("waitFor timeout: " + (label || expr));
}

async function shoot(c, file) {
  const r = await c.send("Page.captureScreenshot", { format: "png" });
  fs.writeFileSync(path.join(OUT, file), Buffer.from(r.data, "base64"));
  report.shots.push(file);
}

const SNAP = `(() => {
  const el = document.getElementById('chatMessages');
  const box = el.getBoundingClientRect();
  const rows = [...el.querySelectorAll('.chat-msg')];
  const topRow = rows.find(r => r.getBoundingClientRect().bottom > box.top + 2);
  const last = rows[rows.length - 1];
  return JSON.stringify({
    virtual: el.classList.contains('is-virtual'),
    rows: rows.length,
    vrows: el.querySelectorAll('.chat-vrow').length,
    olderBtn: !!el.querySelector('.chat-older'),
    listH: el.querySelector('.chat-vlist') ? Math.round(el.querySelector('.chat-vlist').getBoundingClientRect().height) : 0,
    scrollTop: Math.round(el.scrollTop), scrollHeight: el.scrollHeight, clientHeight: el.clientHeight,
    gap: Math.round(el.scrollHeight - el.scrollTop - el.clientHeight),
    topId: topRow ? topRow.dataset.msgId : '', topText: topRow ? topRow.innerText.replace(/\\s+/g, ' ').slice(0, 40) : '',
    lastText: last ? last.innerText.replace(/\\s+/g, ' ').slice(-60) : '',
    dom: document.querySelectorAll('*').length,
    title: (document.getElementById('chatTitle') || {}).textContent || '',
  });
})()`;
const snap = async (D) => JSON.parse(await D.evalv(SNAP));

// Scroll the message container from current position by total px over N frames, sampling rAF intervals.
const SCROLL_BENCH = (from, to, frames) => `new Promise((resolve) => {
  const el = document.getElementById('chatMessages');
  el.scrollTop = ${from === 'top' ? 0 : from === 'bottom' ? 'el.scrollHeight' : from};
  const deltas = []; let last = 0; let i = 0;
  const start = ${from === 'top' ? 0 : from === 'bottom' ? 'el.scrollHeight' : from};
  const end = ${to === 'top' ? 0 : to === 'bottom' ? 'el.scrollHeight' : to};
  const step = (ts) => {
    if (last) deltas.push(ts - last);
    last = ts;
    i++;
    const t = i / ${frames};
    el.scrollTop = start + (end - start) * t;
    if (i <= ${frames}) requestAnimationFrame(step);
    else {
      const s = deltas.slice().sort((a, b) => a - b);
      const q = (p) => s[Math.min(s.length - 1, Math.floor(s.length * p))] || 0;
      resolve(JSON.stringify({ n: s.length, p50: +q(0.5).toFixed(1), p95: +q(0.95).toFixed(1), p99: +q(0.99).toFixed(1), max: +(s[s.length - 1] || 0).toFixed(1), rows: el.querySelectorAll('.chat-msg').length, dom: document.querySelectorAll('*').length }));
    }
  };
  requestAnimationFrame(step);
})`;

(async () => {
  fs.mkdirSync(OUT, { recursive: true });
  let gid = "", created = false;
  let D;
  try {
    // ---------- seed: temp group + 200 messages (mixed heights) ----------
    const before = await api("GET", "/conversations?limit=50");
    report.ids.convsBefore = (before.data || []).map((c) => c.id);
    let grp = (before.data || []).find((c) => c.title === "验收走查 · 桌面虚拟化");
    if (grp) {
      gid = grp.id;
    } else {
      grp = await api("POST", "/conversations", {
        kind: "group",
        title: "验收走查 · 桌面虚拟化",
        members: [{ id: "codex", type: "agent" }],
      });
      gid = grp.id;
      created = true;
    }
    report.ids.group = gid;
    const existing = await api("GET", `/conversations/${gid}/messages?limit=1`);
    if (!(existing.data || []).length) {
      const ids = [];
      const TOTAL = 200;
      const LONG = "这是一条用于测试动态行高的长消息，包含多行内容：\n第一行：构建与类型检查全部通过。\n第二行：压测 P95 保持在 16.8ms 以内。\n第三行：迁移与回滚演练已完成。\n第四行：等待值班同学确认后发布。";
      for (let i = 1; i <= TOTAL; i++) {
        let body = `第 ${i} 条测试消息：用于桌面端消息列表虚拟化验收。`;
        if (i === 100) body = "唯一检索词 ALPHA-100：这条消息位于列表较早的位置，用于搜索命中跳转与引用跳转。";
        if (i % 9 === 0) body = `第 ${i} 条 · ` + LONG;
        if (i === 170) body = `第 ${i} 条：引用跳转测试，引用第 30 条消息。`;
        const payload = { body };
        if (i === 170 && ids[99]) payload.reply_to_id = ids[99];
        const m = await api("POST", `/conversations/${gid}/messages`, payload);
        ids.push(m.id);
      }
      report.ids.seeded = ids.length;
      report.ids.m100 = ids[99];
      report.ids.m170 = ids[169];
      report.ids.m200 = ids[199];
    }
    step("seeded", { group: gid, created, messages: report.ids.seeded });

    // ---------- connect desktop WebView2 ----------
    const dlist = await (await fetch(`http://127.0.0.1:${DPORT}/json/list`)).json();
    const dpage = dlist.find((t) => t.type === "page");
    if (!dpage) throw new Error("desktop CDP 9311 has no page");
    D = await cdpConnect(dpage.webSocketDebuggerUrl);
    await D.send("Page.enable").catch(() => {});
    await D.send("Runtime.enable").catch(() => {});
    await waitFor(D.evalv, `document.readyState === 'complete' && !!document.querySelector('#sideConversations')`, 20000, "desktop ready");
    await D.evalv(`(() => { const v = document.getElementById('viewAgent'); if (v && v.hidden) { const a = document.querySelector('[data-view="chat"]'); if (a) a.click(); } return true; })()`);
    // force conversation list refresh so the temp group shows up
    await D.evalv(`(() => { const b = document.getElementById('btnRefreshConvs'); if (b) b.click(); return true; })()`);
    await waitFor(D.evalv, `[...document.querySelectorAll('.side-conv')].some(e => e.innerText.includes('桌面虚拟化'))`, 20000, "desktop sidebar has temp group");

    // open the group: first page is 80 messages -> non-virtual
    await D.evalv(`(() => { const el = [...document.querySelectorAll('.side-conv')].find(e => e.innerText.includes('桌面虚拟化')); el.click(); return true; })()`);
    await waitFor(D.evalv, `(() => { const el = document.getElementById('chatMessages'); return el && el.querySelectorAll('.chat-msg').length >= 80 && !el.classList.contains('is-virtual'); })()`, 20000, "desktop initial 80 rows");
    await sleep(800);
    step("initial80", await snap(D));
    await shoot(D, "desktop-virt-01-initial-80-nonvirtual.png");

    // click "load older" -> 130 messages -> virtualization activates (>=120)
    await D.evalv(`(() => {
      const el = document.getElementById('chatMessages'); const box = el.getBoundingClientRect().top;
      const rows = [...el.querySelectorAll('.chat-msg[data-msg-id]')];
      const a = rows.find(r => r.getBoundingClientRect().bottom > box + 2);
      window.__anchorA = { id: a ? a.dataset.msgId : '', top: a ? a.getBoundingClientRect().top - box : 0 };
      el.querySelector('.chat-older').click(); return true;
    })()`);
    await waitFor(D.evalv, `(() => { const el = document.getElementById('chatMessages'); return el.classList.contains('is-virtual') && el.querySelectorAll('.chat-vrow .chat-msg').length >= 10; })()`, 15000, "desktop virtual after load older");
    await sleep(900);
    const after130 = await snap(D);
    const anchorA = JSON.parse(await D.evalv(`(() => { const el = document.getElementById('chatMessages'); const box = el.getBoundingClientRect().top; const a = window.__anchorA; const row = a && a.id ? el.querySelector('.chat-msg[data-msg-id="' + a.id + '"]') : null; return JSON.stringify({ before: a, mounted: !!row, delta: row ? +(row.getBoundingClientRect().top - box - a.top).toFixed(1) : null }); })()`));
    step("afterLoadOlder130", { ...after130, anchor: anchorA });
    await shoot(D, "desktop-virt-02-virtual-130.png");

    // scroll bench: bottom -> top, then top -> bottom
    const up = JSON.parse(await D.evalv(SCROLL_BENCH("bottom", "top", 90)));
    await sleep(300);
    const atTop = await snap(D);
    await shoot(D, "desktop-virt-03-scrolled-top.png");
    step("scrollUpBench", { bench: up, atTop: atTop });
    const down = JSON.parse(await D.evalv(SCROLL_BENCH("top", "bottom", 90)));
    await sleep(500);
    const atBottom = await snap(D);
    step("scrollDownBench", { bench: down, atBottom: atBottom });
    await shoot(D, "desktop-virt-04-scrolled-bottom.png");

    // quote jump: find message 170 (in current last-80 window) via search-free path: scroll to it through search hit
    // search hit on ALPHA-100 (message #100, inside the #71..#200 window loaded after one load-older)
    await D.evalv(`document.getElementById('btnChatSearch').click(); true`);
    await waitFor(D.evalv, `(() => { const b = document.getElementById('chatSearchBar'); return b && !b.hidden; })()`, 8000, "search bar");
    await D.evalv(`(() => { const ta = document.getElementById('chatSearchInput'); const s = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set; s.call(ta, 'ALPHA-100'); ta.dispatchEvent(new Event('input', { bubbles: true })); return true; })()`);
    await sleep(300);
    await D.evalv(`document.getElementById('btnChatSearchGo').click(); true`);
    await waitFor(D.evalv, `(() => { const p = document.getElementById('chatSearchPane'); return p && !p.hidden && p.querySelectorAll('.chat-search-hit').length >= 1; })()`, 12000, "search hits");
    await sleep(300);
    await shoot(D, "desktop-virt-05-search-pane.png");
    await D.evalv(`(() => { document.querySelector('#chatSearchPane .chat-search-hit').click(); return true; })()`);
    const searchJump = await (async () => {
      try {
        await waitFor(D.evalv, `!!document.querySelector('#chatMessages .chat-msg.is-search-hit')`, 8000, "search hit mounted + highlighted");
      } catch (e) { report.errors.push("searchJump: " + e.message); }
      await sleep(350);
      return JSON.parse(await D.evalv(`(() => { const el = document.getElementById('chatMessages'); const t = el.querySelector('.chat-msg.is-search-hit'); if (!t) return JSON.stringify({ hit: false }); const b = el.getBoundingClientRect(); const r = t.getBoundingClientRect(); return JSON.stringify({ hit: true, id: t.dataset.msgId, text: t.innerText.replace(/\\s+/g, ' ').slice(0, 50), centerDelta: Math.round((r.top + r.height / 2) - (b.top + b.height / 2)), rows: el.querySelectorAll('.chat-msg').length }); })()`));
    })();
    step("searchJump", searchJump);
    await shoot(D, "desktop-virt-06-search-hit-jump.png");

    // quote jump: reach message 170 via search ("引用跳转测试"), then click its quote block → message 100
    await D.evalv(`document.getElementById('btnChatSearch').click(); true`);
    await waitFor(D.evalv, `(() => { const b = document.getElementById('chatSearchBar'); return b && !b.hidden; })()`, 8000, "search bar 2");
    await D.evalv(`(() => { const ta = document.getElementById('chatSearchInput'); const s = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set; s.call(ta, '引用跳转测试'); ta.dispatchEvent(new Event('input', { bubbles: true })); return true; })()`);
    await sleep(300);
    await D.evalv(`document.getElementById('btnChatSearchGo').click(); true`);
    await waitFor(D.evalv, `(() => { const p = document.getElementById('chatSearchPane'); return p && !p.hidden && p.querySelectorAll('.chat-search-hit').length >= 1; })()`, 12000, "search hits 2");
    await sleep(300);
    await D.evalv(`(() => { document.querySelector('#chatSearchPane .chat-search-hit').click(); return true; })()`);
    await waitFor(D.evalv, `(() => { const el = document.getElementById('chatMessages'); return [...el.querySelectorAll('.chat-msg')].some(r => r.innerText.includes('引用跳转测试') && r.querySelector('.chat-quote')); })()`, 8000, "msg170 mounted with quote");
    await sleep(500);
    const quoteFound = await D.evalv(`(() => { const el = document.getElementById('chatMessages'); const rows = [...el.querySelectorAll('.chat-msg')]; const r = rows.find(x => x.innerText.includes('引用跳转测试')); if (!r) return false; r.querySelector('.chat-quote').click(); return true; })()`);
    let quoteJump = { clicked: quoteFound };
    if (quoteFound) {
      try {
        await waitFor(D.evalv, `!!document.querySelector('#chatMessages .chat-msg.is-quote-hit')`, 8000, "quote target mounted + highlighted");
      } catch (e) { report.errors.push("quoteJump: " + e.message); }
      await sleep(350);
      quoteJump = JSON.parse(await D.evalv(`(() => { const el = document.getElementById('chatMessages'); const t = el.querySelector('.chat-msg.is-quote-hit'); if (!t) return JSON.stringify({ clicked: true, hit: false }); const b = el.getBoundingClientRect(); const r = t.getBoundingClientRect(); return JSON.stringify({ clicked: true, hit: true, id: t.dataset.msgId, text: t.innerText.replace(/\\s+/g, ' ').slice(0, 50), centerDelta: Math.round((r.top + r.height / 2) - (b.top + b.height / 2)), rows: el.querySelectorAll('.chat-msg').length }); })()`));
    }
    step("quoteJump", quoteJump);
    await shoot(D, "desktop-virt-07-quote-jump.png");

    // load older again from the top: anchor a mid-list message and check it stays put
    await D.evalv(`(() => { const el = document.getElementById('chatMessages'); el.scrollTop = 0; return true; })()`);
    await sleep(700);
    const anchorB = JSON.parse(await D.evalv(`(() => {
      const el = document.getElementById('chatMessages'); const box = el.getBoundingClientRect().top;
      const rows = [...el.querySelectorAll('.chat-msg[data-msg-id]')];
      const a = rows.find(r => r.getBoundingClientRect().bottom > box + 2);
      window.__anchorB = { id: a ? a.dataset.msgId : '', top: a ? a.getBoundingClientRect().top - box : 0 };
      const btn = el.querySelector('.chat-older'); if (btn) btn.click();
      return JSON.stringify(window.__anchorB);
    })()`));
    await sleep(1500);
    const afterOlder2 = await snap(D);
    const anchorDeltaB = JSON.parse(await D.evalv(`(() => { const el = document.getElementById('chatMessages'); const box = el.getBoundingClientRect().top; const a = window.__anchorB; const row = a && a.id ? el.querySelector('.chat-msg[data-msg-id="' + a.id + '"]') : null; return JSON.stringify({ before: a, mounted: !!row, delta: row ? +(row.getBoundingClientRect().top - box - a.top).toFixed(1) : null }); })()`));
    step("afterLoadOlderMore", { snap: afterOlder2, anchor: anchorDeltaB });

    // send a message from the composer while scrolled to bottom
    await D.evalv(`(() => { const el = document.getElementById('chatMessages'); el.scrollTop = el.scrollHeight; return true; })()`);
    await sleep(500);
    await D.evalv(`(() => { const ta = document.getElementById('chatInput'); const s = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set; s.call(ta, '桌面虚拟化发送测试：消息应追加到末尾并保持贴底。'); ta.dispatchEvent(new Event('input', { bubbles: true })); document.getElementById('btnChatSend').click(); return true; })()`);
    await waitFor(D.evalv, `(() => { const el = document.getElementById('chatMessages'); const rows = [...el.querySelectorAll('.chat-msg')]; return rows.some(r => r.innerText.includes('桌面虚拟化发送测试')) && el.scrollHeight - el.scrollTop - el.clientHeight < 80; })()`, 15000, "sent message at bottom");
    await sleep(600);
    const afterSend = await snap(D);
    step("afterSend", afterSend);
    await shoot(D, "desktop-virt-08-after-send-bottom.png");

    // leave the page: switch back to a normal thread to confirm non-virtual restore
    await D.evalv(`(() => { const el = [...document.querySelectorAll('.side-conv')].find(e => e.innerText.includes('桌面虚拟化')); if (el) el.click(); return true; })()`);
    await sleep(1000);
    step("reopen", await snap(D));

    report.ok = true;
  } catch (e) {
    report.errors.push(String(e && e.stack ? e.stack : e));
    console.error("ERR", e);
  } finally {
    // cleanup: delete the temp conversation (soft delete via API; physical SQL cleanup follows)
    try {
      if (gid && created) await api("DELETE", "/conversations/" + gid);
      report.cleanup = { gid, deletedViaApi: !!(gid && created) };
    } catch (e) { report.cleanup = { gid, err: String(e.message || e) }; }
    report.errors = report.errors.slice(0, 12);
    fs.writeFileSync(path.join(os.tmpdir(), "xy-desktop-virt-report.json"), JSON.stringify(report, null, 2));
    console.log("DONE ok=" + report.ok + " errors=" + JSON.stringify(report.errors));
    try { D && D.ws.close(); } catch {}
    setTimeout(() => process.exit(0), 200);
  }
})();
