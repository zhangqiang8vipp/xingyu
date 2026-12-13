import { redirect } from "next/navigation";
import { currentIdentity } from "@/server/auth/identity";
import { getAdminIdentity } from "@/server/auth/admin-auth";
import { getSiteSettings } from "@/db/queries";
import SiteNavigation from "@/features/navigation/SiteNavigation";
import SpacesIslandJump from "./SpacesIslandJump";
import SpacesWorkspaceClient from "./SpacesWorkspaceClient";

export const dynamic = "force-dynamic";

export default async function SpacesPage({
  searchParams,
}: {
  searchParams: Promise<{ spaceId?: string }>;
}) {
  const user = await currentIdentity();
  const admin = await getAdminIdentity(user);
  if (!user && !admin) {
    redirect("/login?return_to=%2Fspaces");
  }

  const search = await searchParams;
  const parsedId = Number(search.spaceId);
  const initialSpaceId = Number.isInteger(parsedId) && parsedId > 0 ? parsedId : null;
  const settings = await getSiteSettings();
  const displayName = user?.displayName || admin?.displayName || "星屿用户";
  const isPersonalAccount = !admin;

  return (
    <main className="xy-spaces-page">
      <link rel="stylesheet" href="/spaces.css" precedence="default" />
      <link rel="stylesheet" href="/account-admin.css" precedence="default" />
      <SiteNavigation brandName={settings.brandName}>
        <SpacesIslandJump />
      </SiteNavigation>
      <SpacesWorkspaceClient
        initialSpaceId={initialSpaceId}
        isPersonalAccount={isPersonalAccount}
        displayName={displayName}
        authorName={settings.authorName}
        avatarUrl={settings.avatarUrl}
      />
    </main>
  );
}
