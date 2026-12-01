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
  return (
    <div className="mx-auto w-full max-w-7xl px-[max(1rem,env(safe-area-inset-left))] py-8">
      <UserManagement currentUserId={session.user.id} />
    </div>
  );
}
