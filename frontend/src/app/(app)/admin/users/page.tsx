/**
 * User management page, for administrators only.
 */
import { redirect } from "next/navigation";
import { UserManagement } from "@/components/admin/user-management";
import { getSession } from "@/lib/api.server";
import { ROLE_ADMIN, ROUTES } from "@/lib/constants";

export default async function AdminUsersPage() {
  const session = await getSession();
  if (!session) {
    redirect(ROUTES.login);
  }
  if (session.user.role !== ROLE_ADMIN) {
    redirect(ROUTES.home);
  }
  return <UserManagement currentUserId={session.user.id} />;
}
