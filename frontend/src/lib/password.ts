/**
 * Generates start passwords in the browser with the Web Crypto random generator.
 */
import { GENERATED_PASSWORD_LENGTH } from "./constants";

/** Letters and digits without look-alikes (0/O, 1/l/I), so a password can be read out. */
const ALPHABET = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789";

// Bytes at or above this bound are discarded, so every character is equally likely (no modulo bias).
const UNBIASED_LIMIT = 256 - (256 % ALPHABET.length);

/** Returns a random password of `length` characters from ALPHABET. */
export function generatePassword(length: number = GENERATED_PASSWORD_LENGTH): string {
  let password = "";
  const buffer = new Uint8Array(length * 2);
  while (password.length < length) {
    crypto.getRandomValues(buffer);
    for (const byte of buffer) {
      if (byte < UNBIASED_LIMIT && password.length < length) {
        password += ALPHABET[byte % ALPHABET.length];
      }
    }
  }
  return password;
}
