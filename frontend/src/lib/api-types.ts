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

export type SessionResponse = {
  user: SessionUser;
  csrfToken: string;
};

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
