import { describe, expect, it } from "vitest";
import { generatePassword } from "@/lib/password";

describe("generatePassword", () => {
  it("creates passwords of the requested length from the readable alphabet", () => {
    const password = generatePassword(40);

    expect(password).toHaveLength(40);
    expect(password).toMatch(/^[a-km-np-zA-HJ-NP-Z2-9]+$/);
    expect(password).not.toMatch(/[01lIoO]/);
  });

  it("defaults to a length that satisfies the password policy", () => {
    expect(generatePassword().length).toBeGreaterThanOrEqual(12);
  });

  it("does not repeat itself", () => {
    const passwords = new Set(Array.from({ length: 50 }, () => generatePassword()));

    expect(passwords.size).toBe(50);
  });

  it("uses every character of the alphabet over many draws", () => {
    const seen = new Set(generatePassword(20_000));

    // 24 lowercase + 24 uppercase letters + 8 digits, without look-alikes.
    expect(seen.size).toBe(56);
  });
});
