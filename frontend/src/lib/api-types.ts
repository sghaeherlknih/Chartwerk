/**
 * Shapes of the backend's JSON responses (see contracts/routes.json for the route list).
 */

export type Role = "admin" | "user";

export type SessionUser = {
  id: string;
  username: string;
  role: Role;
  mustChangePassword: boolean;
};

/**
 * Where the sign-in stands: the password alone opens only the passkey step. "enroll" means the
 * account has no passkey yet, "verify" that one must confirm this sign-in.
 */
export type SecondFactor = "enroll" | "verify" | "complete";

export type SessionResponse = {
  user: SessionUser;
  csrfToken: string;
  secondFactor: SecondFactor;
};

/** Answer to the first passkey enrollment; the codes are shown exactly once. */
export type EnrollmentResponse = {
  session: SessionResponse;
  recoveryCodes: string[];
};

export type Passkey = {
  id: string;
  name: string;
  createdAt: string;
  lastUsedAt: string | null;
};

export type PasskeyList = { items: Passkey[] };

export type AccountSession = {
  id: string;
  /** Coarse "browser/system" label such as "chrome/windows". */
  device: string;
  createdAt: string;
  lastSeenAt: string;
  /** False while the sign-in waits for its passkey step. */
  verified: boolean;
  current: boolean;
};

export type AccountSessionList = { items: AccountSession[] };

export type RecoveryCodeStatus = { unused: number };

export type RecoveryCodeList = { recoveryCodes: string[] };

export type SetupStatus = {
  setupRequired: boolean;
  setupEnabled: boolean;
};

export type ManagedUser = {
  id: string;
  username: string;
  role: Role;
  disabled: boolean;
  mustChangePassword: boolean;
  createdAt: string;
  lastLoginAt: string | null;
  /** Number of enrolled passkeys; 0 means the user enrolls one at the next sign-in. */
  passkeys: number;
};

export type UserPage = {
  items: ManagedUser[];
  total: number;
  limit: number;
  offset: number;
};

export type ErrorEnvelope = {
  error: {
    code: string;
    message: string;
    requestId?: string;
    fields?: { field: string; code: string }[];
  };
};
