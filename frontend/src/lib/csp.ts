/**
 * Content Security Policy for every page.
 *
 * Scripts run only from this origin or with the per-request nonce, which stops injected scripts
 * (XSS). Network access is limited to this origin, framing is forbidden (clickjacking), and
 * forms may only post back to the app.
 *
 * Trade-off (security vs. stability): inline style *attributes* are allowed via style-src-attr,
 * because UI libraries set them during server rendering; injected <style> elements still need
 * the nonce. In development Next.js injects styles and uses eval for debugging, so the policy is
 * relaxed there only.
 */

/** Returns a fresh random nonce for one response. */
export function createNonce(): string {
  return btoa(crypto.randomUUID());
}

/** Builds the policy header value for a response that uses `nonce`. */
export function buildContentSecurityPolicy(nonce: string, isDevelopment: boolean): string {
  const scriptSources = ["'self'", `'nonce-${nonce}'`, "'strict-dynamic'"];
  if (isDevelopment) {
    scriptSources.push("'unsafe-eval'");
  }
  const styleElementSources = isDevelopment ? ["'self'", "'unsafe-inline'"] : ["'self'", `'nonce-${nonce}'`];

  const directives: Record<string, string[]> = {
    "default-src": ["'self'"],
    "script-src": scriptSources,
    "style-src": styleElementSources,
    "style-src-elem": styleElementSources,
    "style-src-attr": ["'unsafe-inline'"],
    "img-src": ["'self'", "data:", "blob:"],
    "font-src": ["'self'"],
    "connect-src": ["'self'"],
    "worker-src": ["'self'", "blob:"],
    "object-src": ["'none'"],
    "base-uri": ["'self'"],
    "form-action": ["'self'"],
    "frame-ancestors": ["'none'"],
  };
  return Object.entries(directives)
    .map(([directive, sources]) => `${directive} ${sources.join(" ")}`)
    .join("; ");
}
