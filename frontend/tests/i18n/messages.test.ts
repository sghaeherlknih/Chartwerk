import { describe, expect, it } from "vitest";
import de from "../../locales/de.json";
import en from "../../locales/en.json";
import { loadMessages, mergeMessages, type Messages } from "@/i18n/messages";

/** Flattens a message tree into sorted dotted keys, e.g. "home.title". */
function flattenKeys(messages: Messages, prefix = ""): string[] {
  return Object.entries(messages)
    .flatMap(([key, value]) =>
      typeof value === "string" ? [`${prefix}${key}`] : flattenKeys(value, `${prefix}${key}.`),
    )
    .sort();
}

/** Returns every leaf value of a message tree. */
function leafValues(messages: Messages): string[] {
  return Object.values(messages).flatMap((value) => (typeof value === "string" ? [value] : leafValues(value)));
}

describe("locale files", () => {
  it("define exactly the same keys in every language", () => {
    expect(flattenKeys(de)).toEqual(flattenKeys(en));
  });

  it("contain no empty translations", () => {
    for (const value of [...leafValues(de), ...leafValues(en)]) {
      expect(value.trim()).not.toBe("");
    }
  });
});

describe("mergeMessages", () => {
  it("fills keys missing from the override with the base value", () => {
    const base: Messages = { group: { a: "base a", b: "base b" }, top: "base top" };
    const override: Messages = { group: { a: "override a" } };

    expect(mergeMessages(base, override)).toEqual({
      group: { a: "override a", b: "base b" },
      top: "base top",
    });
  });

  it("does not modify its inputs", () => {
    const base: Messages = { group: { a: "base" } };
    const override: Messages = { group: { a: "override" } };

    mergeMessages(base, override);

    expect(base).toEqual({ group: { a: "base" } });
    expect(override).toEqual({ group: { a: "override" } });
  });
});

describe("loadMessages", () => {
  it("returns the German texts for the German locale", async () => {
    const messages = await loadMessages("de");
    expect(messages).toEqual(mergeMessages(en, de));
    expect((messages.login as Messages).title).toBe(de.login.title);
  });

  it("returns the fallback texts unchanged for the fallback locale", async () => {
    expect(await loadMessages("en")).toEqual(en);
  });
});
