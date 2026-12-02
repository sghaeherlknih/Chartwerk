"use client";

/**
 * Hands the page's CSP nonce to `get-nonce`, from which Radix UI's scroll lock reads it when it
 * inserts its <style> element. Without it, the strict style policy would block that element.
 *
 * Only the first nonce counts: the browser keeps enforcing the policy of the document it loaded,
 * while later client-side navigations render the layout again with a fresh nonce for a response
 * whose policy never applies. Taking that one made every dialog's style element blocked.
 */
import { setNonce } from "get-nonce";
import { useEffect } from "react";

let documentNonce: string | null = null;

export function CspNonce({ nonce }: { nonce: string | undefined }) {
  useEffect(() => {
    if (nonce && documentNonce === null) {
      documentNonce = nonce;
      setNonce(nonce);
    }
  }, [nonce]);
  return null;
}

/** Forgets the stored nonce; for tests only. */
export function resetCspNonceForTests(): void {
  documentNonce = null;
}
