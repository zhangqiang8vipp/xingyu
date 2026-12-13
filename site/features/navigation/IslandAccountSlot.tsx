import Link from "next/link";
import { currentIdentity } from "@/server/auth/identity";
import { getAdminIdentity } from "@/server/auth/admin-auth";
import { listMyOrganizations } from "@/db/organization-access";
import IslandAccountMenu from "./IslandAccountMenu";

/**
 * Right-side identity slot on the public AXIS glass island.
 * Keeps unauthenticated HTML completely static/cache-safe; upgrades to the
 * role-scoped Avatar Hub popover when signed in (Personal / Org Member / Org Admin / Site Admin).
 */
export default async function IslandAccountSlot() {
  let user: Awaited<ReturnType<typeof currentIdentity>> = null;
  let admin: Awaited<ReturnType<typeof getAdminIdentity>> = null;
  let orgs: Awaited<ReturnType<typeof listMyOrganizations>> = [];

  try {
    user = await currentIdentity();
    admin = await getAdminIdentity(user);
    if (user && !admin) {
      orgs = await listMyOrganizations(user.userId).catch(() => []);
    }
  } catch {
    // In static or test renders without request cookies/DB, fall back cleanly to guest link.
  }

  if (!user && !admin) {
    return (
      <Link className="xy-island-login" href="/login" prefetch={false}>
        登录
      </Link>
    );
  }

  const displayName = user?.displayName || admin?.displayName || "星屿用户";
  const isAdmin = Boolean(admin);
  const isOrgAdmin = !isAdmin && orgs.some((org) => org.role === "owner" || org.role === "admin");
  const isOrgMember = !isAdmin && orgs.length > 0;
  const roleLabel = isAdmin
    ? "站点管理员"
    : isOrgAdmin
      ? `组织管理员 · ${orgs.length} 个组织`
      : isOrgMember
        ? `组织成员 · ${orgs.length} 个组织`
        : "个人账号";

  return (
    <IslandAccountMenu
      displayName={displayName}
      roleLabel={roleLabel}
      isAdmin={isAdmin}
      isLegacyAdminOnly={isAdmin && !user}
    />
  );
}
