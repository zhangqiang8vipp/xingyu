"use client";
import Studio from "../../packages/studio/Studio";
import type { Host } from "../../packages/studio/client";
import { request } from "./studio-kit";

const browser: Host = {
  tools: [
    ["desk", "检索与发布", "Search & publish"],
    ["chat", "高级会话与成员", "Chat tools"],
    ["rooms", "多端协作", "Collaboration"],
    ["home", "工作台总览", "Overview"],
    ["library", "知识文库", "Library"],
    ["editor", "文档编辑", "Editor"],
    ["templates", "模板库", "Templates"],
    ["assets", "素材与导入", "Media & import"],
    ["publish", "博客发布", "Publishing"],
    ["reviews", "评论与审阅", "Reviews"],
    ["team", "团队协作", "Team"],
    ["ask", "AI 问答", "Ask AI"],
    ["health", "知识健康与图谱", "Knowledge graph"],
    ["connections", "AI 与 MCP", "Connections"],
    ["notifications", "通知中心", "Notifications"],
    ["search", "全局搜索", "Search"],
    ["settings", "设置", "Settings"],
  ],
  request: (path, body, method) =>
    request("/api/v1" + path, {
      method: method ?? (body === undefined ? "GET" : "POST"),
      body: JSON.stringify(body),
    }),
  async subscribe(refresh) {
    const source = new EventSource("/api/engine/api/v1/events/stream", {
      withCredentials: true,
    });
    for (const name of [
      "open",
      "message",
      "conversation.message",
      "conversation.updated",
      "conversation.task",
      "conversation.read",
      "conversation.created",
      "conversation.deleted",
      "conversation.message_edited",
      "conversation.message_retracted",
      "room.message",
    ]) {
      source.addEventListener(name, refresh);
    }
    return () => source.close();
  },
  legacy() {
    window.location.assign("/studio?view=chat&ui=classic");
  },
};
export default function WebStudio({
  english,
  renderTool,
  view,
  navigate,
  profile,
}: {
  english: boolean;
  profile?: Host["profile"];
  view?: string;
  navigate?: (tool: string) => void;
  renderTool?: Host["renderTool"];
}) {
  return (
    <Studio
      host={renderTool ? { ...browser, renderTool, profile } : browser}
      english={english}
      route={
        !view
          ? undefined
          : view === "chat"
            ? ""
            : view === "advanced-chat"
              ? "chat"
              : view
      }
      navigate={navigate}
    />
  );
}
