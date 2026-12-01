"use client";

/**
 * Hands the response's CSP nonce to `get-nonce`, from which Radix UI's scroll lock reads it when
 * it inserts its <style> element. Without it, the strict style policy would block that element.
 */
import { setNonce } from "get-nonce";
import { useEffect } from "react";

export function CspNonce({ nonce }: { nonce: string | undefined }) {
  useEffect(() => {
    if (nonce) {
      setNonce(nonce);
    }
  }, [nonce]);
  return null;
}
