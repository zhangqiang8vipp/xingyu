/* Standard Web Push Service Worker for XINGYU approval cards (zero secrets stored). */
self.addEventListener("push", (event) => {
  let data = {};
  try {
    data = event.data ? event.data.json() : {};
  } catch (_) {
    data = { body: event.data ? event.data.text() : "有新的审批请求等待处理" };
  }
  const room = String(data.room || "").trim();
  const title = room ? `星屿 · #${room} 待审批` : (data.title || "星屿 · 待审批");
  const body = data.body || "点击查看详情并一键处理";
  const convId = data.conversation_id || "";
  const gateId = data.gate_id || "";
  const targetUrl =
    "/studio" +
    (convId
      ? "?conversation_id=" +
        encodeURIComponent(convId) +
        (gateId ? "&gate_id=" + encodeURIComponent(gateId) : "")
      : "");
  event.waitUntil(
    self.registration.showNotification(title, {
      body,
      icon: "/xingyu-mcp-icon-64.png",
      badge: "/xingyu-mcp-icon-64.png",
      tag: gateId ? `xy-gate-${gateId}` : "xy-approval",
      renotify: true,
      requireInteraction: true,
      actions: [
        { action: "open", title: "立即处理" },
        { action: "dismiss", title: "稍后" },
      ],
      data: { url: targetUrl, conversation_id: convId, gate_id: gateId },
    })
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  if (event.action === "dismiss") return;
  const targetUrl = (event.notification && event.notification.data && event.notification.data.url) || "/studio";
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((clients) => {
      for (const client of clients) {
        if ("focus" in client && client.url.includes("/studio")) {
          if ("navigate" in client) client.navigate(targetUrl);
          return client.focus();
        }
      }
      if (self.clients.openWindow) return self.clients.openWindow(targetUrl);
      return undefined;
    })
  );
});
