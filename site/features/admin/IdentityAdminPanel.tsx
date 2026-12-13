import Link from "next/link";
import type {ReactNode} from "react";
import ThemeToggle from "@/features/navigation/ThemeToggle";
import AxisMark from "@/features/navigation/AxisMark";
import ExistingLoginStyleLoader from "./ExistingLoginStyleLoader";

/** Same sign-in chrome and CSS used by the original XingYu admin login. */
export default async function IdentityAdminPanel({
  title,description,eyebrow="XINGYU IDENTITY",hideBackLink=false,children,
}:{
  title:string;description:string;eyebrow?:string;hideBackLink?:boolean;children:ReactNode;
}){
  return <main className="signin admin-signin"><ExistingLoginStyleLoader/>
    <div className="admin-login-theme"><ThemeToggle/></div>
    <div>
      <span className="admin-mark" aria-hidden="true"><AxisMark /></span>
      <small>{eyebrow}</small>
      <h1>{title}</h1>
      <p>{description}</p>
      <div className="admin-login-form">{children}</div>
      {hideBackLink ? null : <Link className="admin-login-back" href="/">← 返回首页</Link>}
    </div>
  </main>;
}
