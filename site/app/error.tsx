"use client";

import Link from "next/link";
import AxisMark from "@/features/navigation/AxisMark";
import ThemeToggle from "@/features/navigation/ThemeToggle";
import ExistingLoginStyleLoader from "@/features/admin/ExistingLoginStyleLoader";

export default function ErrorPage({
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <main className="signin admin-signin">
      <ExistingLoginStyleLoader />
      <div className="admin-login-theme"><ThemeToggle /></div>
      <div>
        <span className="admin-mark" aria-hidden="true"><AxisMark /></span>
        <small>TEMPORARY ISSUE</small>
        <h1>页面暂时遇到一点波动</h1>
        <p>请稍后重试，或先回到首页继续浏览。</p>
        <div className="admin-login-form">
          <button type="button" onClick={() => reset()}>
            重新加载
          </button>
        </div>
        <Link className="admin-login-back" href="/">← 返回首页</Link>
      </div>
    </main>
  );
}
