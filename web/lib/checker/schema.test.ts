import { describe, expect, it } from "vitest";
import { checkerSchema, settingsSchema } from "./schema";

const base = { mode: "full", services: ["google"], timeoutSec: 10, useHttp2: false, publish: false, locale: "en" };

describe("settingsSchema", () => {
  it("accepts the defaults", () => {
    expect(settingsSchema.safeParse(base).success).toBe(true);
  });
  it("rejects custom with zero services", () => {
    expect(settingsSchema.safeParse({ ...base, mode: "custom", services: [] }).success).toBe(false);
  });
  it("rejects a timeout above 60", () => {
    expect(settingsSchema.safeParse({ ...base, timeoutSec: 65 }).success).toBe(false);
  });
  it("rejects a timeout that is not a multiple of 5", () => {
    expect(settingsSchema.safeParse({ ...base, timeoutSec: 12 }).success).toBe(false);
  });
});

describe("checkerSchema", () => {
  const form = { ...base, source: "paste", text: "", url: "", file: null };
  it("flags an empty paste on the text field", () => {
    const r = checkerSchema.safeParse(form);
    expect(r.success).toBe(false);
    expect(r.error?.issues[0].path).toEqual(["text"]);
  });
  it("accepts a non-empty paste", () => {
    expect(checkerSchema.safeParse({ ...form, text: "1.1.1.1:80" }).success).toBe(true);
  });
  it("requires an http(s) URL for the url source", () => {
    expect(checkerSchema.safeParse({ ...form, source: "url", url: "ftp://x" }).success).toBe(false);
    expect(checkerSchema.safeParse({ ...form, source: "url", url: "https://x.example/l.txt" }).success).toBe(true);
  });
  it("requires a file for the file source", () => {
    const r = checkerSchema.safeParse({ ...form, source: "file" });
    expect(r.success).toBe(false);
    expect(r.error?.issues[0].path).toEqual(["file"]);
  });
});
