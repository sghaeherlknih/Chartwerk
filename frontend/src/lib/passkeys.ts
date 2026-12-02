/**
 * The second sign-in step and the passkeys of the account (WebAuthn), adapted from the BTCTracker.
 *
 * A passkey ceremony has three parts: the backend issues a challenge, the browser lets the device
 * answer it (this is where the fingerprint, face or PIN prompt appears), and the backend verifies
 * the answer. The private key never leaves the device; this code only passes messages along.
 */
import {
  browserSupportsWebAuthn,
  startAuthentication,
  startRegistration,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
} from "@simplewebauthn/browser";
import { ApiError, apiRequest, setCsrfToken, UNEXPECTED_RESPONSE_CODE } from "./api";
import type { EnrollmentResponse, Passkey, SessionResponse } from "./api-types";
import { API, ROUTES } from "./constants";

/** Error codes for what can go wrong in the browser, before the backend is involved. */
export const PASSKEY_CANCELLED_CODE = "webauthn.cancelled";
export const PASSKEY_UNSUPPORTED_CODE = "webauthn.unsupported";
export const PASSKEY_ALREADY_ON_DEVICE_CODE = "webauthn.already_on_device";
export const PASSKEY_FAILED_CODE = "webauthn.failed";
export const PASSKEY_WRONG_ADDRESS_CODE = "webauthn.wrong_address";

type CreationOptions = { publicKey: PublicKeyCredentialCreationOptionsJSON };
type RequestOptions = { publicKey: PublicKeyCredentialRequestOptionsJSON };

/**
 * Enrolls the first passkey of the account and completes the sign-in. The returned recovery codes
 * exist in readable form only in this answer.
 *
 * @throws ApiError with a `webauthn.*` code when the browser or the user stopped the prompt,
 *   otherwise with the backend's code
 */
export async function enrollPasskey(): Promise<EnrollmentResponse> {
  requireBrowserSupport();
  const options = await apiRequest<CreationOptions>("POST", API.passkeyEnrollBegin);
  const credential = await promptDevice(() => startRegistration({ optionsJSON: options.publicKey }));
  const enrollment = await apiRequest<EnrollmentResponse>("POST", API.passkeyEnrollFinish, credential);
  if (!Array.isArray(enrollment?.recoveryCodes) || enrollment.recoveryCodes.length === 0 || !enrollment.session) {
    throw new ApiError(200, UNEXPECTED_RESPONSE_CODE);
  }
  setCsrfToken(enrollment.session.csrfToken);
  return enrollment;
}

/**
 * Confirms the sign-in with an enrolled passkey.
 *
 * @throws ApiError, see enrollPasskey
 */
export async function confirmWithPasskey(): Promise<SessionResponse> {
  requireBrowserSupport();
  const options = await apiRequest<RequestOptions>("POST", API.passkeyVerifyBegin);
  const assertion = await promptDevice(() => startAuthentication({ optionsJSON: options.publicKey }));
  const session = await apiRequest<SessionResponse>("POST", API.passkeyVerifyFinish, assertion);
  setCsrfToken(session.csrfToken);
  return session;
}

/** Completes the sign-in with a one-time recovery code instead of the passkey. */
export async function redeemRecoveryCode(code: string): Promise<SessionResponse> {
  const session = await apiRequest<SessionResponse>("POST", API.recovery, { code });
  setCsrfToken(session.csrfToken);
  return session;
}

/**
 * Adds a further passkey to the fully signed-in account, for example for a second device.
 *
 * @param name what the user calls this passkey; may be empty
 * @throws ApiError, see enrollPasskey
 */
export async function addPasskey(name: string): Promise<Passkey> {
  requireBrowserSupport();
  const options = await apiRequest<CreationOptions>("POST", API.accountPasskeysBegin, { name });
  const credential = await promptDevice(() => startRegistration({ optionsJSON: options.publicKey }));
  return apiRequest<Passkey>("POST", API.accountPasskeysFinish, credential);
}

/** The page a session belongs on: the passkey step first, then a forced password change. */
export function nextRouteFor(session: SessionResponse): string {
  if (session.secondFactor !== "complete") {
    return ROUTES.passkey;
  }
  return session.user.mustChangePassword ? ROUTES.password : ROUTES.home;
}

function requireBrowserSupport(): void {
  if (!browserSupportsWebAuthn()) {
    throw new ApiError(0, PASSKEY_UNSUPPORTED_CODE);
  }
}

/**
 * Runs the browser's passkey prompt and turns its failures into error codes the UI has sentences
 * for. The browser's own message is not passed on.
 */
async function promptDevice<T>(prompt: () => Promise<T>): Promise<T> {
  try {
    return await prompt();
  } catch (error) {
    throw new ApiError(0, promptErrorCode(error));
  }
}

/** Maps the DOMException name of a failed prompt (kept by @simplewebauthn) to an error code. */
export function promptErrorCode(error: unknown): string {
  const name = error instanceof Error ? error.name : "";
  switch (name) {
    case "NotAllowedError":
    case "AbortError":
      // The user dismissed the prompt, or it timed out.
      return PASSKEY_CANCELLED_CODE;
    case "InvalidStateError":
      // The device already holds a passkey for this account.
      return PASSKEY_ALREADY_ON_DEVICE_CODE;
    case "NotSupportedError":
      return PASSKEY_UNSUPPORTED_CODE;
    case "SecurityError":
      // The page does not run on the address the passkeys are bound to (e.g. an IP address).
      return PASSKEY_WRONG_ADDRESS_CODE;
    default:
      return PASSKEY_FAILED_CODE;
  }
}
