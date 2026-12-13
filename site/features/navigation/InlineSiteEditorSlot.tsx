import { getAdminIdentity } from "@/server/auth/admin-auth";
import type { EditablePage } from "@/features/admin/AdminPageEditor";
import type { SiteSettingsForm } from "@/features/admin/AdminSettingsPanel";
import InlineSiteEditor from "./InlineSiteEditor";

type Props =
  | { kind: "home"; settings: SiteSettingsForm }
  | { kind: "about" | "connect"; page: EditablePage };

/** Server gate: mounts zero client JS/DOM for visitors; unlocks seamless inline edit for Site Admins. */
export default async function InlineSiteEditorSlot(props: Props) {
  let isAdmin = false;
  try {
    isAdmin = Boolean(await getAdminIdentity());
  } catch {
    return null;
  }
  if (!isAdmin) return null;
  return <InlineSiteEditor {...props} />;
}
