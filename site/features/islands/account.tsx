"use client";

import { useState, useSyncExternalStore } from "react";
import { Preferences, useLanguage } from "./chrome";
import { Icon, Wordmark } from "./icons";
import type { Language } from "./publication";
import "./account.css";

const subscribe = () => () => {};
export default function Account({ language, initial, unavailable }: { language: Language; initial: string; unavailable: boolean }) {
  const ready = useSyncExternalStore(subscribe, () => true, () => false);
  const locale = useLanguage(language);
  const { lang, t } = locale;
  const [mode, setMode] = useState(initial);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [visible, setVisible] = useState(false);
  const [busy, setBusy] = useState(false);
  const login = mode === "login";
  const registration = mode === "register";
  const forgot = mode === "forgot-password";
  const reset = mode === "reset-password";
  function show(next: string, note = "") {
    setMode(next);
    setNotice(note);
    setVisible(false);
    setError("");
  }

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const body = Object.fromEntries(new FormData(event.currentTarget));
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const response = await fetch(login ? "/api/identity/login" : "/api/studio/account", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...body, action: mode }),
      });
      if (!response.ok) {
        setError(response.status >= 500 ? t("暂时无法连接，请稍后重试。", "Service unavailable. Try again later.")
          : login ? t("请检查邮箱和密码。", "Check your email and password.")
          : reset ? t("重置码无效或已过期。", "The reset code is invalid or expired.")
          : response.status === 409 ? t("邮箱已注册，请直接登录。", "This email is already registered. Sign in instead.")
          : t("请求未完成，请检查输入。", "Please check the form and try again."));
        return;
      }
      if (forgot) {
        show("reset-password", t("本地服务未配置邮件投递，请向管理员获取一次性重置码。", "Email delivery is unavailable. Contact the administrator for a one-time reset code."));
      } else if (reset) {
        show("login", t("密码已更新，请重新登录。", "Password changed. Please sign in."));
      } else {
        const target = new URL(location.href);
        const returnTo = target.searchParams.get("return_to") || "";
        if (returnTo.startsWith("/") && !returnTo.startsWith("//") && !returnTo.includes("\\") && !/[\u0000-\u001f]/.test(returnTo) && !returnTo.startsWith("/login")) {
          location.replace(returnTo);
          return;
        }
        target.searchParams.delete("mode");
        target.searchParams.delete("return_to");
        location.replace(target.pathname + target.search);
      }
    } catch {
      setError(t("网络连接失败，请重试。", "Connection failed. Please try again."));
    } finally { setBusy(false); }
  }

  return <div className="is-shell is-account" lang={lang}>
    <header className="is-header is-wrap"><Wordmark /><div className="is-tools"><Preferences locale={locale} /></div></header>
    <main className="ac-wrap">
      <div className="ac-illustration">
        <div><h2>{t("给想法一个家。", "A home for your ideas.")}</h2>
          <p>{t("在这里，安静地写，自由地分享。", "Write in peace. Share on your terms.")}</p></div>
      </div>
      <div className="ac-form">
        <h1>{login ? t("欢迎回来", "Welcome back") : registration ? t("创建星屿账号", "Create an account")
          : forgot ? t("找回密码", "Recover your account") : t("设置新密码", "Set a new password")}</h1>
        <p>{login ? t("登录以继续你的创作。", "Sign in to pick up where you left off.")
          : registration ? t("注册后将自动创建你的个人空间和博客。", "Your personal workspace and blog will be created when you sign up.")
          : forgot ? t("使用注册邮箱申请重置码。", "Request a reset code with your account email.")
          : t("请输入有效的重置码和新密码。", "Enter a valid code and your new password.")}</p>
        <form key={mode} method="post" onSubmit={submit}>
          {registration && <label>{t("昵称", "Name")}<input name="name" autoComplete="nickname" placeholder={t("如何称呼你", "Your name")} required /></label>}
          {!reset && <label>{t("邮箱", "Email")}<input autoComplete="email" name="email" type="email" placeholder="you@example.com" required /></label>}
          {reset && <label>{t("重置码", "Reset code")}<input name="token" autoComplete="one-time-code" required /></label>}
          {!forgot && <div className="ac-password">
            <label htmlFor="ac-pw">{reset ? t("新密码", "New password") : t("密码", "Password")}</label>
            {login && <button className="ac-forgot" type="button" disabled={busy} onClick={() => show("forgot-password")}>{t("忘记密码？", "Forgot password?")}</button>}
            <input id="ac-pw" name="password" autoComplete={login ? "current-password" : "new-password"} type={visible ? "text" : "password"} required minLength={login ? undefined : 8}
              placeholder={login ? t("输入密码", "Enter your password") : t("至少 8 位", "At least 8 characters")} />
            <button type="button" className="is-icon" aria-pressed={visible} aria-label={t("显示密码", "Show password")} onClick={() => setVisible(v => !v)}><Icon name="eye" /></button>
          </div>}
          {notice && <p role="status">{notice}</p>}
          {(error || unavailable) && <p role="alert">{error || t("无法连接到 Go 服务。", "The Go service is unavailable.")}</p>}
          <button className="is-btn is-primary" disabled={!ready || busy || unavailable} type="submit">{busy ? t("请稍候…", "Please wait…")
            : login ? t("登录", "Sign in") : registration ? t("创建账号", "Create account")
            : forgot ? t("申请重置", "Request reset") : t("更新密码", "Change password")}<Icon name="arrow" /></button>
        </form>
        <div className="ac-switch">{login ? t("还没有账号？", "New here? ") : ""}
          <button type="button" disabled={busy} onClick={() => show(login ? "register" : "login")}>
            {login ? t("立即注册", "Create an account") : t("返回登录", "Back to sign in")}</button>
          {forgot && <button disabled={busy} type="button" onClick={() => show("reset-password")}>{t("已有重置码", "I have a code")}</button>}
        </div>
        <a className="ac-demo" href="/studio?demo=1" data-route-transition="none"><Icon name="compass" size={17} />
          {t("预览示例数据（Demo）", "Try demo preview")}<Icon name="external" size={15} /></a>
      </div>
    </main>
  </div>;
}
