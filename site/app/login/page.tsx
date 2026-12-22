import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import type { PageSearchParams } from "@/app/content-utils";

export const dynamic = "force-dynamic";

export default async function LoginRedirectPage({ searchParams }: { searchParams: PageSearchParams }) {
  const [query] = await Promise.all([searchParams, cookies()]);
  const next = new URLSearchParams();
  const mode = typeof query.mode === "string" && ["login", "register", "forgot-password", "reset-password"].includes(query.mode)
    ? query.mode
    : "login";
  next.set("mode", mode);
  const returnTo = typeof query.return_to === "string" ? query.return_to : "";
  if (returnTo.startsWith("/") && !returnTo.startsWith("//") && !returnTo.includes("\\") && !/[\u0000-\u001f]/.test(returnTo) && !returnTo.startsWith("/login")) {
    next.set("return_to", returnTo);
  }
  const token = typeof query.token === "string" ? query.token : "";
  if (token) {
    next.set("token", token);
  }
  redirect(`/studio?${next.toString()}`);
}
