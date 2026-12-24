import type { Metadata, Viewport } from "next";
import "./globals.css";
import "@/features/ui/ui.css";
import DismissibleDetails from "@/features/markdown/DismissibleDetails";
import GlobalAskLauncher from "@/features/islands/global-ask/GlobalAskLauncher";
import FocusReturnTracker from "@/features/ui/FocusReturnTracker";
import ToastProvider from "@/features/ui/ToastProvider";

const themeBootstrap = `(function(){try{var root=document.documentElement;var saved=localStorage.getItem("xingyu-theme-mode");var legacy=localStorage.getItem("xingyu-theme");var theme=(saved==="light"||saved==="dark"||saved==="system")?saved:((legacy==="light"||legacy==="dark")?legacy:"system");var dark=theme==="system"?matchMedia("(prefers-color-scheme: dark)").matches:theme==="dark";root.dataset.themeMode=theme;root.dataset.theme=dark?"dark":"light";root.style.colorScheme=dark?"dark":"light"}catch(e){}})();`;

export const viewport: Viewport = { width: "device-width", initialScale: 1, themeColor: "#2563eb" };

export const metadata: Metadata = {
  title: { default: "星屿 Xingyu · 个人知识空间与独立博客", template: "%s · 星屿 Xingyu" },
  description: "整理私人笔记，与 AI 协作，把想分享的文章发布到自己的博客。",
  manifest: "/manifest.json",
  appleWebApp: {
    capable: true,
    title: "XINGYU",
    statusBarStyle: "default",
  },
  icons: {
    icon: "/favicon.svg",
    shortcut: "/favicon.svg",
    apple: "/xingyu-mcp-icon-64.png",
  },
};

const speculationRules = JSON.stringify({
  prerender: [
    {
      where: {
        and: [
          { href_matches: ["/", "/blog", "/blog/*", "/studio"] },
          { not: { href_matches: ["/api/*", "/oauth/*", "/mcp*"] } },
        ],
      },
      eagerness: "moderate",
    },
  ],
});

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="zh-CN" suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: themeBootstrap }} />
        <script type="speculationrules" dangerouslySetInnerHTML={{ __html: speculationRules }} />
      </head>
      <body id="page-content">
        <ToastProvider>
          <FocusReturnTracker />
          {children}
          <GlobalAskLauncher />
          <DismissibleDetails />
        </ToastProvider>
      </body>
    </html>
  );
}
