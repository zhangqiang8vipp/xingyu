import Link from "next/link";
import AxisMark from "@/features/navigation/AxisMark";
import ThemeToggle from "@/features/navigation/ThemeToggle";
import ExistingLoginStyleLoader from "@/features/admin/ExistingLoginStyleLoader";

export default function NotFound() {
  return (
    <main className="signin admin-signin">
      <ExistingLoginStyleLoader />
      <div className="admin-login-theme"><ThemeToggle /></div>
      <div>
        <span className="admin-mark" aria-hidden="true"><AxisMark /></span>
        <small>404 / NOT FOUND</small>
        <h1>这座岛上没有这一页</h1>
        <p>链接可能已经移动、被撤回，或者地址有误。</p>
        <div className="admin-login-form">
          <Link
            href="/"
            style={{
              height: 46,
              display: "grid",
              placeItems: "center",
              borderRadius: 12,
              background: "var(--fill-inverse)",
              color: "var(--on-fill-inverse)",
              fontSize: 13,
              fontWeight: 600,
              textDecoration: "none",
            }}
          >
            返回首页
          </Link>
        </div>
        <Link className="admin-login-back" href="/archive">浏览全部文章 →</Link>
      </div>
    </main>
  );
}
