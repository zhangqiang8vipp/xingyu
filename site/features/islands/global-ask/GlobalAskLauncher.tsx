"use client";

import { lazy, Suspense, useSyncExternalStore } from "react";

const GlobalAskWidget = lazy(() => import("./GlobalAskWidget"));
const subscribe = () => () => {};

/** 统一使用支持阅读弹窗、上下文和吸附定位的入口，避免首次点击前遮挡操作栏。 */
export default function GlobalAskLauncher() {
  const mounted = useSyncExternalStore(subscribe, () => true, () => false);
  if (!mounted) return null;
  return <Suspense fallback={null}><GlobalAskWidget /></Suspense>;
}
