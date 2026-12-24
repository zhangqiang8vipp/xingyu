import { useState } from "react";
import { MoreHorizontal } from "lucide-react";
import type { ChatMessage, Conversation } from "./types";
import { type Host, base, enc, errorText } from "./client";
import type { T } from "./Panels";

export function MessageActions({
  host,
  room,
  message,
  me,
  t,
  refresh,
}: {
  host: Host;
  room: Conversation;
  message: ChatMessage;
  me: string;
  t: T;
  refresh: () => void;
}) {
  const mine = message.from_agent === "human" && message.sender_id === me;
  const pin =
    room.kind !== "group" ||
    room.my_role === "admin" ||
    room.my_role === "owner";
  const pinned = room.pinned_message_id === message.id;
  const [open, set] = useState(false),
    [draft, edit] = useState<string>(),
    [busy, wait] = useState(false),
    [error, fail] = useState("");
  if (!mine && !pin) return null;
  async function change(action: "pin" | "retract" | "edit") {
    if (
      action === "retract" &&
      !confirm(t("确认撤回这条消息？", "Retract this message?"))
    )
      return;
    wait(true);
    fail("");
    try {
      const url = base(room.id) + "/messages/" + enc(message.id);
      if (action === "edit")
        await host.request(url, { body: draft?.trim() }, "PATCH");
      else if (action === "pin" && pinned)
        await host.request(url + "/pin", undefined, "DELETE");
      else await host.request(url + "/" + action, {});
      refresh();
      set(false);
      edit(undefined);
    } catch (e) {
      fail(errorText(e));
    } finally {
      wait(false);
    }
  }
  return (
    <>
      <button
        aria-label="Message options"
        onClick={() => {
          set(true);
          fail("");
        }}
      >
        <MoreHorizontal />
      </button>
      {open && (
        <div
          className="shade9"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) set(false);
          }}
          onKeyDown={(e) => {
            if (e.key === "Escape") set(false);
          }}
        >
          <div className="dialog9 options9" role="dialog" aria-modal="true">
            {draft === undefined ? (
              <>
                <p className="cut">{message.body}</p>
                {mine && (
                  <button onClick={() => edit(message.body)}>
                    {t("编辑", "Edit")}
                  </button>
                )}
                {pin && (
                  <button disabled={busy} onClick={() => change("pin")}>
                    {pinned ? t("取消置顶", "Unpin") : t("置顶", "Pin")}
                  </button>
                )}
                {mine && (
                  <button disabled={busy} onClick={() => change("retract")}>
                    {t("撤回", "Retract")}
                  </button>
                )}
              </>
            ) : (
              <>
                <textarea
                  rows={5}
                  autoFocus
                  value={draft}
                  onChange={(e) => edit(e.target.value)}
                />
                <button
                  className="primary"
                  disabled={!draft.trim() || busy}
                  onClick={() => change("edit")}
                >
                  {t("保存", "Save")}
                </button>
              </>
            )}
            <button
              autoFocus={draft === undefined}
              onClick={() => {
                set(false);
                edit(undefined);
              }}
            >
              {t("取消", "Cancel")}
            </button>
            {error && <p role="alert">{error}</p>}
          </div>
        </div>
      )}
    </>
  );
}
