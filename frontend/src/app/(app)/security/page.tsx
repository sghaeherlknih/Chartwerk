/**
 * Security page: passkeys, recovery codes and active sessions of the signed-in user. The app
 * layout already checked the session.
 */
import { SecuritySettings } from "@/components/security/security-settings";

export default function SecurityPage() {
  return <SecuritySettings />;
}
