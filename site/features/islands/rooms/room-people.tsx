"use client";

import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Icon } from "../icons";
import { AgentIcon } from "./agent-icons";
import type { AgentProfile } from "./protocol";
import {
  fetchRoomPeople,
  type HumanDispatch,
  type HumanPresence,
  type RoomProject,
  type Snapshot,
  type Translate,
} from "./api";

type Role = "admin" | "editor" | "viewer";

type Props = {
  data: Snapshot;
  fleet?: AgentProfile[];
  room: string;
  demo: boolean;
  t: Translate;
  onClose: () => void;
  onFocusAgent?: (agent: string, nodeId?: string) => void;
  onInvite: (email: string, role: Role) => Promise<string>;
  onDispatch: (human: HumanPresence, body: string) => Promise<string>;
  onClaim: (task: HumanDispatch) => Promise<string>;
};

function roleLabel(role: string | undefined, zh: boolean): string {
  switch ((role || "").toLowerCase()) {
    case "owner":
      return zh ? "负责人" : "Owner";
    case "admin":
      return zh ? "管理员" : "Admin";
    case "editor":
    case "member":
      return zh ? "成员" : "Member";
    case "viewer":
      return zh ? "只读" : "Viewer";
    default:
      return zh ? "成员" : "Member";
  }
}

/**
 * 项目成员面板：把「同事账号」接进工作室。
 * - 成员列表来自工作室绑定的组织工作区（workspace owner + acl_grants）
 * - 邀请：已有星屿账号的邮箱 → 授予工作区成员权限，加入后即可进入本工作室
 * - 派单：把一条任务交给某位同事（demo 本地生效，live 走 room_post to_human）
 * - 待同事接手：指派给人的 open dispatch，可一键认领
 */
export default function RoomPeoplePanel({
  data,
  fleet,
  room,
  demo,
  t,
  onClose,
  onFocusAgent,
  onInvite,
  onDispatch,
  onClaim,
}: Props) {
  const zh = t("成员", "Member") === "成员";
  const [refreshed, setRefreshed] = useState<{
    room_project?: RoomProject | null;
    room_members?: HumanPresence[];
    pending_human_dispatches?: HumanDispatch[];
  } | null>(null);
  const [email, setEmail] = useState("");
  const [role, setRole] = useState<Role>("editor");
  const [memberFilter, setMemberFilter] = useState("");
  const [dispatchFor, setDispatchFor] = useState("");
  const [dispatchBody, setDispatchBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");

  // Live mode asks the engine directly when the panel opens; demo mode reads the snapshot.
  const source = !demo && refreshed ? refreshed : null;
  const project = source?.room_project ?? data.room_project ?? null;
  const tasks = source?.pending_human_dispatches ?? data.pending_human_dispatches ?? [];
  const members = useMemo(() => {
    const online = new Map((data.online_humans ?? []).map(h => [String(h.id), h]));
    const raw = source?.room_members ?? data.room_members ?? [];
    return raw.map(m => {
      const live = online.get(String(m.id));
      return live ? { ...m, online: true, status: live.status, last_seen_at: live.last_seen_at } : m;
    });
  }, [data.online_humans, data.room_members, source?.room_members]);

  useEffect(() => {
    if (demo) return;
    let alive = true;
    void fetchRoomPeople(room)
      .then(res => {
        if (alive) setRefreshed(res);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [demo, room]);

  async function submitInvite(e: FormEvent) {
    e.preventDefault();
    const value = email.trim();
    if (!value || busy) return;
    setBusy(true);
    setNote("");
    try {
      const msg = await onInvite(value, role);
      setNote(msg);
      setEmail("");
      setRefreshed(null);
    } catch (err) {
      setNote(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  async function submitDispatch(e: FormEvent, human: HumanPresence) {
    e.preventDefault();
    const value = dispatchBody.trim();
    if (!value || busy) return;
    setBusy(true);
    setNote("");
    try {
      const msg = await onDispatch(human, value);
      setNote(msg);
      setDispatchBody("");
      setDispatchFor("");
      setRefreshed(null);
    } catch (err) {
      setNote(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  async function claim(task: HumanDispatch) {
    if (busy) return;
    setBusy(true);
    setNote("");
    try {
      setNote(await onClaim(task));
      setRefreshed(null);
    } catch (err) {
      setNote(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <aside className="rm-people-panel" role="region" aria-label={t("项目成员", "Project members")}>
      <header className="rm-people-head">
        <div className="rm-people-title">
          <strong>{t("项目成员", "Project members")}</strong>
          <small>
            {project
              ? `${project.name} · #${room || project.slug}`
              : t("未绑定项目 · 邀请时会自动绑定到你的工作区", "Not bound yet · inviting binds your workspace")}
          </small>
        </div>
        <button
          type="button"
          className="rm-pane-btn"
          onClick={onClose}
          aria-label={t("关闭成员面板", "Close members")}
          title={t("关闭", "Close")}
        >
          <Icon name="close" size={14} />
        </button>
      </header>

      <div className="rm-people-body">
        {(members.length > 5 || (fleet && fleet.length > 0)) && (
          <input
            type="search"
            className="rm-people-search"
            value={memberFilter}
            onChange={e => setMemberFilter(e.target.value)}
            placeholder={t("筛选成员、邮箱或智能体模型…", "Filter people, agents or models…")}
          />
        )}
        <section className="rm-people-section">
          <h4>
            {t("项目里的人", "People on this project")}
            <span>{members.filter(m => m.online).length} {t("在线", "online")} / {members.length}</span>
          </h4>
          {members.length === 0 ? (
            <p className="rm-people-empty">
              {t("还没有成员。邀请一位已有星屿账号的同事加入这个项目。", "No members yet. Invite a teammate with a Xingyu account.")}
            </p>
          ) : (
            <ul className="rm-people-list">
              {members.filter(m => {
                const q = memberFilter.trim().toLowerCase();
                if (!q) return true;
                return `${m.display_name || ""} ${m.email || ""} ${m.handle || ""}`.toLowerCase().includes(q);
              }).map(m => {
                const open = dispatchFor === String(m.id);
                return (
                  <li key={String(m.id)} className={m.online ? "rm-person is-online" : "rm-person"}>
                    <span className="rm-person-avatar" aria-hidden="true">
                      {(m.display_name || "?").slice(0, 1)}
                    </span>
                    <span className="rm-person-meta">
                      <strong>
                        {m.display_name}
                        <em className="rm-person-role">{roleLabel(m.role, zh)}</em>
                      </strong>
                      <small>{m.email || m.handle || String(m.id)}</small>
                    </span>
                    <span className={m.online ? "rm-person-state is-on" : "rm-person-state"}>
                      {m.online ? t("在线", "online") : t("离线", "offline")}
                    </span>
                    <button
                      type="button"
                      className="rm-person-act"
                      aria-expanded={open}
                      onClick={() => {
                        setDispatchFor(open ? "" : String(m.id));
                        setDispatchBody("");
                      }}
                    >
                      {t("派单", "Assign")}
                    </button>
                    {open && (
                      <form className="rm-person-dispatch" onSubmit={e => void submitDispatch(e, m)}>
                        <input
                          value={dispatchBody}
                          onChange={e => setDispatchBody(e.target.value)}
                          placeholder={t(`交给 ${m.display_name} 的任务…`, `Task for ${m.display_name}…`)}
                          aria-label={t("派单内容", "Task description")}
                          autoFocus
                        />
                        <button type="submit" className="st-btn st-primary rm-person-send" disabled={busy || !dispatchBody.trim()}>
                          {t("派发", "Send")}
                        </button>
                      </form>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </section>

        {fleet && fleet.length > 0 && (
          <section className="rm-people-section">
            <h4>
              {t("在室智能体与可用模型", "In-room Agents & Models")}
              <span>{fleet.filter(f => f.isOnline).length} {t("在线", "online")} / {fleet.length}</span>
            </h4>
            <ul className="rm-people-list">
              {fleet.filter(p => {
                const q = memberFilter.trim().toLowerCase();
                if (!q) return true;
                return `${p.agent} ${p.primaryNode || ""} ${p.latestModel || ""}`.toLowerCase().includes(q);
              }).map(p => (
                <li key={p.agent} className="rm-person rm-person-agent">
                  <span className="rm-person-ag-ico"><AgentIcon name={p.agent} size={16} /></span>
                  <span className="rm-person-meta">
                    <strong>
                      @{p.agent}
                      <em className="rm-person-role">{p.isOnline ? t("在线", "Online") : t("离线", "Offline")}</em>
                    </strong>
                    <small>
                      {[p.primaryNode, p.latestModel || t("默认模型", "default")].filter(Boolean).join(" · ")}
                    </small>
                  </span>
                  {onFocusAgent && (
                    <button
                      type="button"
                      className="rm-person-act"
                      onClick={() => { onFocusAgent(p.agent, p.primaryNode); onClose(); }}
                    >
                      {t("派单", "Dispatch")}
                    </button>
                  )}
                </li>
              ))}
            </ul>
          </section>
        )}

        {tasks.length > 0 && (
          <section className="rm-people-section">
            <h4>
              {t("待同事接手", "Waiting for a teammate")}
              <span>{tasks.length}</span>
            </h4>
            <ul className="rm-human-tasks">
              {tasks.map(task => (
                <li key={String(task.id)} className="rm-human-task">
                  <span className="rm-human-task-body">
                    <strong>@{task.to_agent}</strong>
                    {task.body}
                  </span>
                  <button type="button" className="rm-person-act" disabled={busy} onClick={() => void claim(task)}>
                    {t("我来接手", "Claim")}
                  </button>
                </li>
              ))}
            </ul>
          </section>
        )}

        <form className="rm-people-invite" onSubmit={e => void submitInvite(e)}>
          <h4>{t("邀请同事加入项目", "Invite a teammate")}</h4>
          <div className="rm-people-invite-row">
            <input
              type="email"
              value={email}
              onChange={e => setEmail(e.target.value)}
              placeholder="name@xingyu.space"
              aria-label={t("同事的星屿账号邮箱", "Teammate email")}
            />
            <button
              type="submit"
              className="st-btn st-primary"
              disabled={busy || !email.trim()}
            >
              <Icon name="plus" size={13} />
              {t("邀请", "Invite")}
            </button>
          </div>
          <div className="rm-people-roles" role="group" aria-label={t("成员角色", "Member role")}>
            {(["editor", "admin", "viewer"] as Role[]).map(r => (
              <button
                key={r}
                type="button"
                className={role === r ? "is-active" : ""}
                aria-pressed={role === r}
                onClick={() => setRole(r)}
              >
                {roleLabel(r, zh)}
              </button>
            ))}
          </div>
          <p className="rm-people-hint">
            {t(
              "对方需要已有星屿账号；加入组织项目后，就能在这里看到并进入这个项目的指挥台。",
              "They need an existing Xingyu account. Once added to the project, this room shows up for them.",
            )}
          </p>
        </form>

        {note && (
          <p className="rm-people-note" role="status">
            <Icon name="check" size={13} />
            {note}
          </p>
        )}
      </div>
    </aside>
  );
}