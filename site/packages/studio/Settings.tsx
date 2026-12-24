import { useState } from "react";
import type { Conversation, ChatMember } from "./types";
import { base, enc, errorText, type Host, key, label, useData } from "./client";
import { Picker, type T } from "./Panels";
import { isVirtualRoomId } from "./rooms";
import { disableApprovalPush, enableApprovalPush, isWebPushSupported } from "./webpush";

type Props = {
  room: Conversation;
  host: Host;
  refresh: () => void;
  t: T;
  me: string;
  advanced: () => void;
  close: () => void;
  removed: () => void;
};
export function Settings({
  room,
  host,
  refresh,
  t,
  me,
  advanced,
  removed,
}: Props) {
  const [tab, TAB] = useState("profile"),
    [busy, set] = useState(false),
    [notice, note] = useState(""),
    [tick, sync] = useState(0),
    [pushBusy, setPushBusy] = useState(false);
  const root = base(room.id),
    group = room.kind === "group",
    owner = room.my_role === "owner",
    manage = owner || room.my_role === "admin";
  const invites = useData<{
    data: { id: string; token: string; revoked_at?: string; uses: number }[];
  }>(host, tab === "invite" ? root + "/invites" : "", tick);
  const requests = useData<{ data: { id: string; display_name: string }[] }>(
    host,
    tab === "invite" ? root + "/join-requests?status=pending" : "",
    tick,
  );
  const events = useData<{
    data: {
      id: string;
      action: string;
      actor_name: string;
      created_at: string;
    }[];
  }>(host, tab === "audit" ? root + "/events?limit=50" : "", tick);
  async function change(
    path: string,
    body: unknown = {},
    method?: "PATCH" | "DELETE",
    ask?: string,
    end = false,
  ) {
    if (busy || (ask && !confirm(ask))) return;
    set(true);
    note("");
    try {
      await host.request(
        root + path,
        method === "DELETE" ? undefined : body,
        method,
      );
      sync((n) => n + 1);
      refresh();
      note(t("操作已完成", "Updated"));
      if (end) removed();
    } catch (e) {
      note(errorText(e));
    } finally {
      set(false);
    }
  }
  function member(m: ChatMember) {
    return "/members/" + enc(m.member_id) + "?type=" + m.member_type;
  }
  function toggle(
    field: "notify_muted" | "pinned" | "auto_digest" | "muted_all" | "archived",
    text: string,
  ) {
    return (
      <label className="row">
        <span className="grow">{text}</span>
        <input
          type="checkbox"
          checked={!!room[field]}
          onChange={() =>
            change(
              ["notify_muted", "pinned"].includes(field) ? "/preferences" : "",
              { [field]: !room[field] },
              "PATCH",
            )
          }
        />
      </label>
    );
  }
  async function handlePush(enable: boolean) {
    if (pushBusy) return;
    setPushBusy(true);
    note("");
    try {
      const res = enable ? await enableApprovalPush() : await disableApprovalPush();
      if (res.ok) {
        note(enable ? t("已开启手机/桌面审批推送", "Approval push enabled") : t("已关闭审批推送", "Approval push disabled"));
      } else {
        note(t("推送操作未完成：", "Push failed: ") + (res.reason || "unknown"));
      }
    } catch (e) {
      note(errorText(e));
    } finally {
      setPushBusy(false);
    }
  }
  const entry = (
    <button className="line" onClick={advanced}>
      {t("高级会话工具", "Advanced tools")} ↗
    </button>
  );
  if (isVirtualRoomId(room.id))
    return (
      <>
        <p>
          {t(
            "该工作室尚未建立正式会话，首次发言后可配置群资料。",
            "Send a message to enable settings.",
          )}
        </p>
        {entry}
      </>
    );
  const tabs = [
    ["profile", "资料", "Profile"],
    ["members", "成员", "Members"],
    ...(group && manage ? [["invite", "邀请审批", "Invitations"]] : []),
    ["audit", "记录", "Events"],
  ];
  return (
    <div className="settings9">
      <div className="row">
        {tabs.map(([k, cn, en]) => (
          <button
            className={k === tab ? "primary" : ""}
            key={k}
            onClick={() => {
              note("");
              TAB(k);
            }}
          >
            {t(cn, en)}
          </button>
        ))}
      </div>
      <p role="status">
        {notice || events.error || invites.error || requests.error}
      </p>
      <fieldset disabled={busy}>
        {tab === "profile" && (
          <>
            {toggle("pinned", t("置顶会话", "Pin conversation"))}
            {toggle("notify_muted", t("消息免打扰", "Mute notifications"))}
            {isWebPushSupported() && (
              <div className="row">
                <span className="grow">{t("审批弹窗推送（PWA）", "Approval push alerts")}</span>
                <button type="button" disabled={pushBusy} onClick={() => void handlePush(true)}>
                  {t("开启", "Enable")}
                </button>
                <button type="button" disabled={pushBusy} onClick={() => void handlePush(false)}>
                  {t("关闭", "Disable")}
                </button>
              </div>
            )}
            {!group || manage ? (
              <>
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    const fields = Object.fromEntries(
                      new FormData(e.currentTarget),
                    );
                    const delta = Object.fromEntries(
                      Object.entries(fields).filter(
                        ([k, v]) =>
                          String(room[k as keyof Conversation] ?? "") !== v,
                      ),
                    );
                    if ("slow_mode_seconds" in delta)
                      void change(
                        "",
                        {
                          ...delta,
                          slow_mode_seconds: Number(delta.slow_mode_seconds),
                        },
                        "PATCH",
                      );
                    else if (Object.keys(delta).length)
                      void change("", delta, "PATCH");
                  }}
                >
                  {(
                    ["title", "model", "description", "announcement"] as const
                  ).map((k, i) => (
                    <label key={k}>
                      {t(["名称", "默认模型", "简介", "公告"][i], k)}
                      <input
                        className="field"
                        name={k}
                        defaultValue={room[k] || ""}
                      />
                    </label>
                  ))}
                  {group && (
                    <label>
                      {t("慢速模式（秒）", "Slow mode (s)")}
                      <input
                        className="field"
                        type="number"
                        min="0"
                        name="slow_mode_seconds"
                        defaultValue={room.slow_mode_seconds || 0}
                      />
                    </label>
                  )}
                  <button className="primary">{t("保存", "Save")}</button>
                </form>
                {toggle("auto_digest", t("自动沉淀", "Auto digest"))}
                {group && toggle("muted_all", t("全员禁言", "Mute all"))}
                {toggle("archived", t("归档", "Archive"))}
              </>
            ) : (
              <p>{room.announcement}</p>
            )}
            <button
              onClick={() =>
                change(
                  "/digest",
                  {},
                  undefined,
                  t("将当前会话沉淀到知识空间？", "Create a digest?"),
                )
              }
            >
              {t("沉淀到知识库", "Create digest")}
            </button>
            {entry}
            <button
              className="red"
              onClick={() =>
                change(
                  group ? (owner ? "/dissolve" : "/leave") : "",
                  {},
                  group ? undefined : "DELETE",
                  t(
                    "确认操作？此操作会影响会话访问。",
                    "Confirm changing access to this conversation?",
                  ),
                  true,
                )
              }
            >
              {group
                ? owner
                  ? t("解散工作室", "Dissolve")
                  : t("退出工作室", "Leave")
                : t("删除会话", "Delete")}
            </button>
          </>
        )}
        {tab === "members" && (
          <>
            {manage && group && (
              <button onClick={() => TAB("add")}>
                ＋ {t("添加成员", "Add member")}
              </button>
            )}
            {room.members.map((m) => (
              <details key={key(m)} className="item9">
                <summary>
                  {label(m)} · {m.role}
                </summary>
                <small>{m.handle || m.member_id}</small>
                {group &&
                  manage &&
                  m.member_id !== me &&
                  m.role !== "owner" && (
                    <>
                      {m.member_type === "human" && (
                        <>
                          <button
                            onClick={() =>
                              change(member(m), { muted: !m.muted }, "PATCH")
                            }
                          >
                            {m.muted
                              ? t("解除禁言", "Unmute")
                              : t("禁言", "Mute")}
                          </button>
                          {owner && (
                            <>
                              <button
                                onClick={() =>
                                  change(
                                    member(m),
                                    {
                                      role:
                                        m.role === "admin" ? "member" : "admin",
                                    },
                                    "PATCH",
                                    t("更改管理员权限？", "Change privileges?"),
                                  )
                                }
                              >
                                {m.role === "admin"
                                  ? t("取消管理员", "Demote")
                                  : t("设为管理员", "Promote")}
                              </button>
                              <button
                                onClick={() =>
                                  change(
                                    "/transfer-owner",
                                    { member_id: m.member_id },
                                    undefined,
                                    t(
                                      "确认转让工作室？",
                                      "Transfer ownership?",
                                    ),
                                  )
                                }
                              >
                                {t("转让", "Transfer")}
                              </button>
                            </>
                          )}
                        </>
                      )}
                      <button
                        className="red"
                        onClick={() =>
                          change(
                            member(m),
                            {},
                            "DELETE",
                            t("移除该成员？", "Remove member?"),
                          )
                        }
                      >
                        {t("移除", "Remove")}
                      </button>
                    </>
                  )}
              </details>
            ))}
          </>
        )}
        {tab === "add" && (
          <Picker
            {...{ host, t, me }}
            mode="add"
            open={() => {}}
            create={() => {}}
            choose={(m) => {
              void change("/members", {
                member_type: m.member_type,
                member_id: m.member_id,
              });
              TAB("members");
            }}
          />
        )}
        {tab === "invite" && (
          <>
            <button
              onClick={() =>
                change("/invites", {
                  requires_approval: true,
                  expires_in_seconds: 86400,
                })
              }
            >
              {t(
                "创建一天有效的审批邀请码",
                "Create a 24-hour invite with approval",
              )}
            </button>
            {invites.data?.data
              ?.filter((i) => !i.revoked_at)
              .map((i) => (
                <div className="item9" key={i.id}>
                  <code>{i.token}</code>
                  <button
                    onClick={() =>
                      change(
                        "/invites/" + enc(i.id),
                        {},
                        "DELETE",
                        t("撤销邀请？", "Revoke invite?"),
                      )
                    }
                  >
                    {t("撤销", "Revoke")}
                  </button>
                </div>
              ))}
            {requests.data?.data?.map((r) => (
              <div className="row" key={r.id}>
                {r.display_name}
                {["approve", "reject"].map((a, i) => (
                  <button
                    key={a}
                    onClick={() =>
                      change("/join-requests/" + enc(r.id) + "/" + a)
                    }
                  >
                    {t(i ? "拒绝" : "批准", a)}
                  </button>
                ))}
              </div>
            ))}
          </>
        )}
        {tab === "audit" &&
          events.data?.data?.map((e) => (
            <div key={e.id} className="item9">
              {e.actor_name} · {e.action}
              <small>{e.created_at}</small>
            </div>
          ))}
      </fieldset>
    </div>
  );
}
