"use client";

import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  clearLocalKeyAndLock,
  createAndSaveKeyPair,
  disableMCPUnlock,
  enableMCPUnlock,
  fetchMCPUnlockStatus,
  fetchServerE2EEKeys,
  importPrivateKeyBackup,
  loadExtraRecipients,
  registerServerE2EEKey,
  rekeyLocalPassphrase,
  revokeServerE2EEKey,
  rotateAllKeysAndDocuments,
  saveExtraRecipients,
  unlockLocalOrCloudKey,
  type MCPUnlockStatus,
  type ServerE2EEKey,
} from "@/features/crypto/client-sync";
import { sm2Fingerprint, sm2ValidatePublic } from "@/features/crypto/sm2";
import {
  getUnlockedKeySession,
  loadLocalWrappedKeyRing,
  setUnlockedKeySession,
  subscribeKeySession,
  type RecipientPublicKey,
  type UnlockedKeyIdentity,
  type WrappedLocalKeyRing,
} from "@/features/crypto/vault";
import { studioUrl } from "../studio-kit";
import { Copy } from "../tools/shared";
import { useAction, type SectionProps } from "./shared";

export function SecurityKeys({ demo, locale }: SectionProps) {
  const { t } = locale;
  const action = useAction(locale);
  const [session, setSession] = useState<UnlockedKeyIdentity | null>(() => getUnlockedKeySession());
  const [localRing, setLocalRing] = useState<WrappedLocalKeyRing | null>(null);
  const [serverKeys, setServerKeys] = useState<ServerE2EEKey[]>([]);
  const [mcpStatus, setMcpStatus] = useState<MCPUnlockStatus>({ unlocked: false });
  const [extraRecipients, setExtraRecipients] = useState<RecipientPublicKey[]>(() => loadExtraRecipients());

  const [lockedTab, setLockedTab] = useState<"unlock" | "create" | "import">("unlock");
  const [utilTab, setUtilTab] = useState<"keys" | "import" | "collab">("keys");

  const [genPassphrase, setGenPassphrase] = useState("");
  const [genLabel, setGenLabel] = useState(() => t("主设备 SM2 私钥", "Primary SM2 Key"));
  const [genSyncCloud, setGenSyncCloud] = useState(true);
  const [confirmOverwrite, setConfirmOverwrite] = useState(false);

  const [unlockPass, setUnlockPass] = useState("");
  const [rekeyOpen, setRekeyOpen] = useState(false);
  const [rekeyPass, setRekeyPass] = useState("");
  const [rekeySyncCloud, setRekeySyncCloud] = useState(true);

  const [importText, setImportText] = useState("");
  const [importPass, setImportPass] = useState("");

  const [collabLabel, setCollabLabel] = useState("");
  const [collabPubHex, setCollabPubHex] = useState("");

  const [rotPass, setRotPass] = useState("");
  const [rotLabel, setRotLabel] = useState("");
  const [rotSyncCloud, setRotSyncCloud] = useState(true);
  const [rotPurgeHistory, setRotPurgeHistory] = useState(false);
  const [rotRevokeOld, setRotRevokeOld] = useState(true);
  const [mcpTtl, setMcpTtl] = useState<15 | 30 | 60>(15);
  const [showPrivateHex, setShowPrivateHex] = useState(false);

  const refreshState = useCallback(async () => {
    const ring = await loadLocalWrappedKeyRing().catch(() => null);
    setLocalRing(ring);
    if (!demo) {
      const [keys, mcp] = await Promise.all([
        fetchServerE2EEKeys("self").catch(() => []),
        fetchMCPUnlockStatus().catch(() => ({ unlocked: false })),
      ]);
      setServerKeys(keys);
      setMcpStatus(mcp);
    }
  }, [demo]);

  useEffect(() => {
    const unsub = subscribeKeySession(() => setSession(getUnlockedKeySession()));
    let active = true;
    void loadLocalWrappedKeyRing()
      .catch(() => null)
      .then(ring => {
        if (!active) return;
        setLocalRing(ring);
        if (!ring && demo) setLockedTab("create");
      });
    if (!demo) {
      void Promise.all([
        fetchServerE2EEKeys("self").catch(() => []),
        fetchMCPUnlockStatus().catch(() => ({ unlocked: false })),
      ]).then(([keys, mcp]) => {
        if (!active) return;
        setServerKeys(keys);
        setMcpStatus(mcp);
        if (!keys.some(k => Boolean(k.encrypted_backup))) {
          void loadLocalWrappedKeyRing().catch(() => null).then(ring => {
            if (active && !ring) setLockedTab("create");
          });
        }
      });
    }
    return () => {
      active = false;
      unsub();
    };
  }, [demo]);

  function handleGenerate(e: FormEvent) {
    e.preventDefault();
    if (genPassphrase.trim().length < 8) return;
    if (hasExistingKey) {
      if (!confirmOverwrite) return;
      if (!window.confirm(t(
        "确定新建全新 SM2 密钥对并覆盖本机默认密钥？\n\n新建后无法用新密钥解开旧数据；如需保留历史数据并换密，请取消后先「口令解锁」，再用右侧「密钥更换与泄露应急轮换」。",
        "Create a brand-new SM2 key and overwrite the local default key? Old encrypted data will NOT be readable with the new key.",
      ))) {
        return;
      }
    }
    action.run(async () => {
      await createAndSaveKeyPair(genPassphrase, genLabel.trim() || t("主私钥", "Primary Key"), genSyncCloud, demo);
      setGenPassphrase("");
      setConfirmOverwrite(false);
      await refreshState();
    }, t("SM2 公私钥已生成（每次保存会用新 SM4 密钥封存内容）。", "SM2 keypair generated."));
  }

  function handleUnlock(e: FormEvent) {
    e.preventDefault();
    if (!unlockPass) return;
    action.run(async () => {
      await unlockLocalOrCloudKey(unlockPass, demo);
      setUnlockPass("");
      await refreshState();
    }, t("SM2 私钥已解锁到浏览器内存。", "Private key unlocked."));
  }

  function handleRekeyPassphrase(e: FormEvent) {
    e.preventDefault();
    if (rekeyPass.trim().length < 8) return;
    action.run(async () => {
      await rekeyLocalPassphrase(rekeyPass, rekeySyncCloud, demo);
      setRekeyPass("");
      setRekeyOpen(false);
      await refreshState();
    }, t("已重设本地及备份保护口令，SM2 密钥不变。", "Passphrase updated cleanly."));
  }

  function handleImport(e: FormEvent) {
    e.preventDefault();
    if (!importText.trim() || !importPass) return;
    action.run(async () => {
      await importPrivateKeyBackup(importText, importPass, genSyncCloud, demo);
      setImportText("");
      setImportPass("");
      await refreshState();
    }, t("密钥备份已导入并解锁。", "Key backup imported and unlocked."));
  }

  function handleDownloadBackup() {
    if (!localRing) return;
    const blob = new Blob([JSON.stringify(localRing, null, 2)], { type: "application/json;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `xingyu-sm2-${localRing.fingerprint.slice(0, 8)}.xingyu-key.json`;
    a.click();
    URL.revokeObjectURL(url);
  }

  function handleAddCollab(e: FormEvent) {
    e.preventDefault();
    const clean = collabPubHex.trim().toLowerCase();
    const fp = sm2Fingerprint(clean);
    action.run(async () => {
      if (!sm2ValidatePublic(clean)) {
        throw new Error(t("无效的 SM2 公钥（需 130 位十六进制 04...）", "Invalid SM2 public key (expected 130-char 04... hex)."));
      }
      const next: RecipientPublicKey = {
        kid: `collab-${fp.slice(0, 12)}`,
        publicKey: clean,
        fingerprint: fp,
        label: collabLabel.trim() || fp.slice(0, 8),
      };
      if (!demo) {
        await registerServerE2EEKey({
          kid: next.kid,
          label: next.label ?? next.kid,
          public_key: next.publicKey,
        }).catch(() => null);
      }
      const merged = [next, ...extraRecipients.filter(r => r.publicKey !== next.publicKey)];
      setExtraRecipients(merged);
      saveExtraRecipients(merged);
      setCollabLabel("");
      setCollabPubHex("");
      await refreshState();
    }, t("协作者公钥已加入受信清单。", "Recipient public key added."));
  }

  function handleRemoveCollab(pubHex: string) {
    const merged = extraRecipients.filter(r => r.publicKey !== pubHex);
    setExtraRecipients(merged);
    saveExtraRecipients(merged);
  }

  function handleRevokeServerKey(kid: string) {
    if (!window.confirm(t(
      `确定吊销密钥 ${kid}？新加密与 MCP 将不再使用它；若老文还用它加密，请先用「密钥更换」迁移再吊销。`,
      `Revoke key ${kid}?`,
    ))) {
      return;
    }
    action.run(async () => {
      if (!demo) await revokeServerE2EEKey(kid);
      if (session?.kid === kid) await clearLocalKeyAndLock();
      await refreshState();
    }, t(`密钥 ${kid} 已吊销作废。`, `Key ${kid} revoked.`));
  }

  function handleRotate(e: FormEvent) {
    e.preventDefault();
    if (!session || rotPass.trim().length < 8) return;
    action.run(async () => {
      if (demo) {
        await createAndSaveKeyPair(rotPass, rotLabel.trim() || session.label, rotSyncCloud, true);
        setMcpStatus({ unlocked: false });
        setRotPass("");
        await refreshState();
        return;
      }
      const res = await rotateAllKeysAndDocuments({
        newPassphrase: rotPass,
        label: rotLabel.trim() || session.label,
        syncBackup: rotSyncCloud,
        purgePlaintextHistory: rotPurgeHistory,
        revokeOldKey: rotRevokeOld,
        extraRecipients,
      });
      setRotPass("");
      await refreshState();
      if (res.skippedDocs > 0) {
        throw new Error(t(
          `已轮换 ${res.rotatedDocs} 篇，跳过 ${res.skippedDocs} 篇非当前私钥文档。`,
          `Rotated ${res.rotatedDocs}; skipped ${res.skippedDocs}.`,
        ));
      }
    }, t("主密钥更换完成：全部密文已用新公钥重加密，旧密钥已作废并清空云端缓存。", "Key rotated cleanly."));
  }

  function handleEnableMcp() {
    action.run(async () => {
      if (demo) {
        setMcpStatus({
          unlocked: true,
          kid: session?.kid,
          fingerprint: session?.fingerprint,
          expires_at: new Date(Date.now() + mcpTtl * 60_000).toISOString(),
        });
        return;
      }
      const st = await enableMCPUnlock(mcpTtl, session);
      setMcpStatus(st);
    }, t(`已临时授权云端 AI 内存解锁 ${mcpTtl} 分钟。`, `Cloud AI RAM unlock enabled for ${mcpTtl}m.`));
  }

  function handleDisableMcp() {
    action.run(async () => {
      if (!demo) await disableMCPUnlock();
      setMcpStatus({ unlocked: false });
    }, t("云端 AI 临时私钥已从内存擦除。", "Cloud AI key wiped from RAM."));
  }

  const hasSavedBackup = Boolean(localRing || serverKeys.some(k => Boolean(k.encrypted_backup)));
  const hasExistingKey = Boolean(hasSavedBackup || serverKeys.some(k => k.status === "active"));

  return (
    <div className="st-stack">
      {action.feedback}

      <div className="kv-grid">
        {/* Left column: Primary KeyRing + Passphrase / Quick Actions */}
        <div className="kv-col">
          <section className="st-panel kv-card st-stack">
            <div className="kv-head">
              <div>
                <h2 className="st-title">{t("国密零知识密钥环", "Guomi Zero-Knowledge KeyRing")}</h2>
                <p className="kv-sub">
                  {t(
                    "无默认密钥：SM2 私钥随机生成于本机；每次保存自动生成全新 128 位 SM4 一次性密钥封装正文，再由 SM2 公钥锁住。",
                    "No default key: SM2 stays client-side; each save seals prose with a fresh 128-bit SM4 DEK.",
                  )}
                </p>
              </div>
              <span className="cm-badge">
                {session ? t("已解锁", "Unlocked") : localRing ? t("已锁", "Locked") : t("未配置", "Unset")}
              </span>
            </div>

            {session ? (
              <>
                <div className="kv-rows">
                  <div className="kv-row">
                    <span className="kv-row-k">{t("当前密钥", "Active key")}</span>
                    <div className="kv-row-v">
                      <code>{session.kid}</code>
                      <span className="st-muted" style={{ fontSize: 12.5 }}>{session.label}</span>
                    </div>
                  </div>
                  <div className="kv-row">
                    <span className="kv-row-k">{t("SM2 指纹", "Fingerprint")}</span>
                    <div className="kv-row-v">
                      <code>{session.fingerprint}</code>
                      <Copy value={session.publicHex} t={t} />
                    </div>
                  </div>
                  <div className="kv-row">
                    <span className="kv-row-k">{t("64 位私钥", "Private hex")}</span>
                    <div className="kv-row-v">
                      <code>
                        {showPrivateHex ? session.privateHex : `${session.privateHex.slice(0, 6)}••••••••••••${session.privateHex.slice(-4)}`}
                      </code>
                      <button type="button" className="st-btn kv-btn-xs" onClick={() => setShowPrivateHex(v => !v)}>
                        {showPrivateHex ? t("隐藏", "Hide") : t("显示", "Reveal")}
                      </button>
                      <Copy value={session.privateHex} t={t} />
                    </div>
                  </div>
                  <div className="kv-row">
                    <span className="kv-row-k">Windows MCP</span>
                    <div className="kv-row-v">
                      <code>{`setx XINGYU_E2EE_PRIVATE_KEY "${showPrivateHex ? session.privateHex : session.privateHex.slice(0, 8) + "••••"}"`}</code>
                      <Copy value={`setx XINGYU_E2EE_PRIVATE_KEY "${session.privateHex}"`} t={t} />
                    </div>
                  </div>
                </div>

                {rekeyOpen && (
                  <form className="kv-form" onSubmit={handleRekeyPassphrase}>
                    <div className="kv-note">
                      {t("当前私钥已在内存解锁，无需旧口令即可直接重设新的本地及备份保护口令（SM2 公私钥不变）。", "Reset local passphrase directly while unlocked.")}
                    </div>
                    <div className="kv-field-row">
                      <label className="kv-field">
                        <span>{t("新保护口令（≥ 8 位）", "New passphrase (min 8)")}</span>
                        <input
                          className="st-field"
                          type="password"
                          minLength={8}
                          required
                          value={rekeyPass}
                          onChange={e => setRekeyPass(e.target.value)}
                          placeholder={t("建议 12 位以上混合口令", "12+ chars recommended")}
                        />
                      </label>
                      <div className="kv-field" style={{ justifyContent: "flex-end" }}>
                        <button type="submit" className="st-btn st-primary" disabled={action.busy || rekeyPass.trim().length < 8}>
                          {t("保存新口令", "Update Passphrase")}
                        </button>
                      </div>
                    </div>
                    <label className="kv-check">
                      <input type="checkbox" checked={rekeySyncCloud} onChange={e => setRekeySyncCloud(e.target.checked)} />
                      <span>{t("同步更新服务器口令加密备份（跨设备恢复生效）", "Sync updated wrapped backup")}</span>
                    </label>
                  </form>
                )}

                <div className="kv-toolbar">
                  <div className="kv-toolbar-left">
                    <button type="button" className="st-btn kv-btn-xs" onClick={() => { setShowPrivateHex(false); setUnlockedKeySession(null); }}>
                      🔒 {t("锁定", "Lock")}
                    </button>
                    <button type="button" className="st-btn kv-btn-xs" onClick={() => setRekeyOpen(v => !v)}>
                      🔑 {rekeyOpen ? t("收起改口令", "Cancel") : t("重设保护口令", "Reset Passphrase")}
                    </button>
                    {localRing && (
                      <button type="button" className="st-btn kv-btn-xs" onClick={handleDownloadBackup}>
                        💾 {t("导出备份", "Export")}
                      </button>
                    )}
                    <button
                      type="button"
                      className="st-btn kv-btn-xs"
                      onClick={() => {
                        if (window.confirm(t("清除本机缓存的私钥副本？（若有云端加密备份或已导出私钥，仍可找回）", "Clear local wrapped key?"))) {
                          void action.run(() => clearLocalKeyAndLock().then(refreshState), t("已清除本机密钥副本。", "Local key removed."));
                        }
                      }}
                    >
                      {t("清除本机", "Clear local")}
                    </button>
                  </div>
                  <a className="cm-action" style={{ fontSize: 12.5, minHeight: 28 }} href={studioUrl("library", demo)} data-route-transition="none">
                    🔐 {t("存量老文加密 ↗", "Migrate docs ↗")}
                  </a>
                </div>
              </>
            ) : (
              <>
                <div className="kv-subtabs" role="tablist">
                  {hasSavedBackup && (
                    <button type="button" aria-pressed={lockedTab === "unlock"} onClick={() => setLockedTab("unlock")}>
                      {t("口令解锁", "Unlock")}
                    </button>
                  )}
                  <button type="button" aria-pressed={lockedTab === "create"} onClick={() => setLockedTab("create")}>
                    {t("新建密钥对", "New KeyPair")}
                  </button>
                  <button type="button" aria-pressed={lockedTab === "import"} onClick={() => setLockedTab("import")}>
                    {t("粘贴私钥 / 备份", "Import")}
                  </button>
                </div>

                {lockedTab === "unlock" && hasSavedBackup && (
                  <form className="kv-form" onSubmit={handleUnlock}>
                    <div className="kv-note">
                      {localRing
                        ? t(
                          `当前本机缓存密钥：${localRing.kid}（指纹 ${localRing.fingerprint.slice(0, 8)}）${serverKeys.some(k => Boolean(k.encrypted_backup)) ? " · 若与本机不匹配将自动继续尝试云端备份" : ""}`,
                          `Local key: ${localRing.kid} (${localRing.fingerprint.slice(0, 8)})`,
                        )
                        : t(
                          `本机暂无缓存密钥，将从云端加密备份中匹配解锁（共 ${serverKeys.filter(k => Boolean(k.encrypted_backup)).length} 份）。`,
                          `Will unlock from ${serverKeys.filter(k => Boolean(k.encrypted_backup)).length} cloud backup(s).`,
                        )}
                    </div>
                    <div className="kv-field-row">
                      <label className="kv-field">
                        <span>{t("输入保护口令解锁", "Passphrase")}</span>
                        <input
                          className="st-field"
                          type="password"
                          value={unlockPass}
                          onChange={e => setUnlockPass(e.target.value)}
                          placeholder={t("创建密钥时自设的保护口令", "Your passphrase")}
                        />
                      </label>
                      <div className="kv-field" style={{ justifyContent: "flex-end" }}>
                        <button type="submit" className="st-btn st-primary" disabled={action.busy || !unlockPass}>
                          {t("解锁私钥", "Unlock")}
                        </button>
                      </div>
                    </div>
                    <div className="kv-note">
                      {t(
                        "零知识约束：服务端不存明文口令。若忘记口令：如有 64 位 SM2 私钥或 .xingyu-key.json 请切到「粘贴私钥 / 备份」直接恢复；若仅测试过暂无重要密文，切到「新建密钥对」重开即可。",
                        "Zero-knowledge: passphrases are never stored on server. Paste 64-hex private key in Import if forgotten, or create a fresh keypair.",
                      )}
                    </div>
                  </form>
                )}

                {lockedTab === "create" && (
                  <form className="kv-form" onSubmit={handleGenerate}>
                    {hasExistingKey && (
                      <div className="kv-note" style={{ color: "var(--cm-warn)", border: "1px solid color-mix(in srgb, var(--cm-warn) 35%, transparent)" }}>
                        {t(
                          "⚠️ 检测到您已有 SM2 密钥！新建不会读取旧数据，也会覆盖本机默认密钥，旧密文将无法用新密钥解开。若想更换密钥并保留历史数据，请先切到「口令解锁」，再使用右侧「密钥更换与泄露应急轮换」。",
                          "⚠️ Existing SM2 key detected. Creating a new key overwrites the local default key and CANNOT decrypt old data. Unlock first and use Rotate instead to preserve data.",
                        )}
                      </div>
                    )}
                    <div className="kv-field-row">
                      <label className="kv-field">
                        <span>{t("密钥名称", "Key label")}</span>
                        <input className="st-field" value={genLabel} onChange={e => setGenLabel(e.target.value)} required />
                      </label>
                      <label className="kv-field">
                        <span>{t("自设保护口令（≥ 8 位）", "Passphrase (min 8)")}</span>
                        <input
                          className="st-field"
                          type="password"
                          value={genPassphrase}
                          onChange={e => setGenPassphrase(e.target.value)}
                          minLength={8}
                          required
                          placeholder={t("建议 12 位以上混合口令", "12+ chars recommended")}
                        />
                      </label>
                    </div>
                    <label className="kv-check">
                      <input type="checkbox" checked={genSyncCloud} onChange={e => setGenSyncCloud(e.target.checked)} />
                      <span>{t("将口令加密后的密钥包同步至账户（无口令无法解开，方便换电脑恢复）", "Sync passphrase-wrapped backup to server")}</span>
                    </label>
                    {hasExistingKey && (
                      <label className="kv-check" style={{ color: "var(--cm-warn)" }}>
                        <input type="checkbox" checked={confirmOverwrite} onChange={e => setConfirmOverwrite(e.target.checked)} />
                        <span>{t("我已知晓新建无法解开旧密文，确认覆盖本机默认密钥", "I understand the new key cannot decrypt old data")}</span>
                      </label>
                    )}
                    <button
                      type="submit"
                      className="st-btn st-primary"
                      disabled={action.busy || genPassphrase.trim().length < 8 || (hasExistingKey && !confirmOverwrite)}
                    >
                      {t("生成国密 SM2 公私钥对", "Generate SM2 KeyPair")}
                    </button>
                  </form>
                )}

                {lockedTab === "import" && (
                  <form className="kv-form" onSubmit={handleImport}>
                    <label className="kv-field">
                      <span>{t("粘贴 64 位 SM2 私钥或 .xingyu-key.json", "64-hex private key or backup JSON")}</span>
                      <textarea
                        className="st-field"
                        rows={2}
                        value={importText}
                        onChange={e => setImportText(e.target.value)}
                        placeholder='{"v":1,...} 或 64 位十六进制私钥'
                      />
                    </label>
                    <div className="kv-field-row">
                      <label className="kv-field">
                        <span>{t("保护口令（JSON 用原口令，64 位私钥设新口令）", "Passphrase")}</span>
                        <input className="st-field" type="password" value={importPass} onChange={e => setImportPass(e.target.value)} />
                      </label>
                      <div className="kv-field" style={{ justifyContent: "flex-end" }}>
                        <button type="submit" className="st-btn st-primary" disabled={action.busy || !importText.trim() || !importPass}>
                          {t("导入并解锁", "Import")}
                        </button>
                      </div>
                    </div>
                  </form>
                )}
              </>
            )}
          </section>

          {/* Compact tabbed utilities: Registered Keys / Import / Collaborators */}
          <section className="st-panel kv-card st-stack">
            <div className="kv-head">
              <div className="kv-subtabs" role="tablist">
                <button type="button" aria-pressed={utilTab === "keys"} onClick={() => setUtilTab("keys")}>
                  {t(`已登记公钥 (${serverKeys.length})`, `Keys (${serverKeys.length})`)}
                </button>
                <button type="button" aria-pressed={utilTab === "collab"} onClick={() => setUtilTab("collab")}>
                  {t(`协作者 (${extraRecipients.length})`, `Recipients (${extraRecipients.length})`)}
                </button>
                <button type="button" aria-pressed={utilTab === "import"} onClick={() => setUtilTab("import")}>
                  {t("导入 / 切换私钥", "Import / Switch")}
                </button>
              </div>
            </div>

            {utilTab === "keys" && (
              serverKeys.length === 0 ? (
                <p className="kv-sub">
                  {demo
                    ? t("演示模式仅保存本机 IndexedDB 密钥；正式账号登录后会展示云端登记的全部 SM2 公钥与吊销记录。", "Demo mode keeps keys locally in browser IndexedDB.")
                    : t("账户下尚未登记任何 SM2 公钥。", "No SM2 keys registered yet.")}
                </p>
              ) : (
                <div className="kv-keylist">
                  {serverKeys.map(k => (
                    <div key={k.id} className="kv-keyitem">
                      <div className="kv-keyitem-meta">
                        <strong>{k.label}</strong>{" "}
                        <span className="cm-badge" style={{ padding: "1px 8px", fontSize: 11 }}>
                          {k.status === "active" ? t("使用中", "active") : k.status === "revoked" ? t("已吊销", "revoked") : t("已轮换", "rotated")}
                        </span>
                        <p><code>{k.kid}</code> · fp <code>{k.fingerprint}</code></p>
                      </div>
                      <div className="cm-row">
                        <Copy value={k.public_key} t={t} />
                        {k.status === "active" && (
                          <button type="button" className="st-btn kv-btn-xs" disabled={action.busy} onClick={() => handleRevokeServerKey(k.kid)}>
                            {t("吊销", "Revoke")}
                          </button>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )
            )}

            {utilTab === "collab" && (
              <div className="kv-form">
                <form className="kv-form" onSubmit={handleAddCollab}>
                  <div className="kv-field-row">
                    <label className="kv-field">
                      <span>{t("协作者名称", "Label")}</span>
                      <input className="st-field" value={collabLabel} onChange={e => setCollabLabel(e.target.value)} placeholder={t("例如：运维伙伴", "Ops Partner")} />
                    </label>
                    <label className="kv-field">
                      <span>{t("SM2 公钥 (04...130位)", "SM2 Public Key")}</span>
                      <input className="st-field" value={collabPubHex} onChange={e => setCollabPubHex(e.target.value)} placeholder="04..." />
                    </label>
                  </div>
                  <button type="submit" className="st-btn kv-btn-xs" style={{ width: "fit-content" }} disabled={action.busy || !collabPubHex.trim()}>
                    {t("加入受信接收方", "Add Recipient")}
                  </button>
                </form>
                {extraRecipients.length > 0 && (
                  <div className="kv-keylist">
                    {extraRecipients.map(r => (
                      <div key={r.publicKey} className="kv-keyitem">
                        <div className="kv-keyitem-meta">
                          <strong>{r.label || r.kid}</strong>
                          <p><code>{r.fingerprint}</code></p>
                        </div>
                        <button type="button" className="cm-action" style={{ minHeight: 26, fontSize: 12 }} onClick={() => handleRemoveCollab(r.publicKey)}>
                          {t("移除", "Remove")}
                        </button>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {utilTab === "import" && (
              <form className="kv-form" onSubmit={handleImport}>
                <label className="kv-field">
                  <span>{t("粘贴 .xingyu-key.json 或 64 位 SM2 私钥", "Backup JSON or 64-hex private key")}</span>
                  <textarea className="st-field" rows={2} value={importText} onChange={e => setImportText(e.target.value)} placeholder='{"v":1,...} 或 64 位私钥' />
                </label>
                <div className="kv-field-row">
                  <label className="kv-field">
                    <span>{t("备份解密口令 / 新保护口令", "Passphrase")}</span>
                    <input className="st-field" type="password" value={importPass} onChange={e => setImportPass(e.target.value)} />
                  </label>
                  <div className="kv-field" style={{ justifyContent: "flex-end" }}>
                    <button type="submit" className="st-btn st-primary" disabled={action.busy || !importText.trim() || !importPass}>
                      {t("导入并激活", "Import & Unlock")}
                    </button>
                  </div>
                </div>
              </form>
            )}
          </section>
        </div>

        {/* Right column: Cloud MCP Lease + Compromise Key Rotation */}
        <div className="kv-col">
          <section className="st-panel kv-card st-stack">
            <div className="kv-head">
              <div>
                <h2 className="st-title">{t("云端 AI / MCP 临时授权", "Cloud AI / MCP Ephemeral Unlock")}</h2>
                <p className="kv-sub">
                  {t(
                    "默认全锁定（AI 仅见 [E2EE_LOCKED]）。开启后仅在引擎 RAM 暂存私钥与搜索种子，不落盘，到期自动擦除。",
                    "RAM-only temporary lease so remote MCP tools can search & read E2EE docs.",
                  )}
                </p>
              </div>
              <span className="cm-badge">{mcpStatus.unlocked ? t("已授权", "Unlocked") : t("已锁定", "Locked")}</span>
            </div>
            {mcpStatus.unlocked ? (
              <div className="kv-pill-row">
                <span className="kv-sub" style={{ margin: 0 }}>
                  {t("到期：", "Expires: ")}
                  <code>{mcpStatus.expires_at ? new Date(mcpStatus.expires_at).toLocaleString() : "-"}</code>
                </span>
                <button type="button" className="st-btn st-primary kv-btn-xs" onClick={handleDisableMcp} disabled={action.busy}>
                  {t("立即撤销并擦除", "Lock Now")}
                </button>
              </div>
            ) : (
              <div className="kv-pill-row">
                <div className="kv-subtabs">
                  {([15, 30, 60] as const).map(m => (
                    <button key={m} type="button" aria-pressed={mcpTtl === m} onClick={() => setMcpTtl(m)}>
                      {m} {t("分钟", "m")}
                    </button>
                  ))}
                </div>
                <button type="button" className="st-btn st-primary kv-btn-xs" disabled={action.busy || !session} onClick={handleEnableMcp}>
                  {session ? t("授权云端 AI 解密", "Enable MCP Unlock") : t("需先解锁左侧私钥", "Unlock key first")}
                </button>
              </div>
            )}
          </section>

          <section className="st-panel kv-card st-stack">
            <div className="kv-head">
              <div>
                <h2 className="st-title">{t("密钥更换与泄露应急轮换", "Key Replacement & Rotation")}</h2>
                <p className="kv-sub">
                  {t(
                    "生成新一对 SM2 密钥，在本地解开全部私密文章/行内密文并用新公钥重加密；泄露的旧私钥无法再解当前密文。",
                    "Generates fresh SM2 pair, re-seals all E2EE docs & secrets, and invalidates leaked key.",
                  )}
                </p>
              </div>
            </div>
            <form className="kv-form" onSubmit={handleRotate}>
              <div className="kv-field-row">
                <label className="kv-field">
                  <span>{t("新密钥名称", "New label")}</span>
                  <input className="st-field" value={rotLabel} onChange={e => setRotLabel(e.target.value)} placeholder={t("例如：2026-Q4 更换主密钥", "2026-Q4 Key")} />
                </label>
                <label className="kv-field">
                  <span>{t("新保护口令（≥ 8 位）", "New passphrase (min 8)")}</span>
                  <input className="st-field" type="password" minLength={8} required value={rotPass} onChange={e => setRotPass(e.target.value)} />
                </label>
              </div>
              <div className="kv-checks">
                <label className="kv-check">
                  <input type="checkbox" checked={rotRevokeOld} onChange={e => setRotRevokeOld(e.target.checked)} />
                  <span>{t("按私钥泄露处理：吊销旧密钥 (revoked) 并清空云端 MCP 内存缓存", "Revoke old key & wipe Cloud MCP RAM")}</span>
                </label>
                <label className="kv-check">
                  <input type="checkbox" checked={rotPurgeHistory} onChange={e => setRotPurgeHistory(e.target.checked)} />
                  <span>{t("清空旧版历史快照与遗留明文分片（防旧密钥溯源历史）", "Purge old document_versions snapshots")}</span>
                </label>
                <label className="kv-check">
                  <input type="checkbox" checked={rotSyncCloud} onChange={e => setRotSyncCloud(e.target.checked)} />
                  <span>{t("同步新的口令加密密钥备份到服务器", "Sync new wrapped backup")}</span>
                </label>
              </div>
              <button type="submit" className="st-btn st-primary" disabled={action.busy || !session || rotPass.trim().length < 8}>
                {session ? t("一键更换密钥并重加密全部私密内容", "Rotate Key & Re-encrypt All") : t("请先在左侧解锁当前私钥后再更换", "Unlock current key first")}
              </button>
            </form>
          </section>
        </div>
      </div>
    </div>
  );
}
