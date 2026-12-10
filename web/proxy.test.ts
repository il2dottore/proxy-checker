import { NextRequest } from "next/server";
import { describe, expect, it } from "vitest";
import proxy from "@/proxy";

function nonceOf(csp: string | null): string {
  const m = /'nonce-([^']+)'/.exec(csp ?? "");
  expect(m).not.toBeNull();
  return m![1];
}

describe("proxy", () => {
  it("sets the same nonce on the response and the forwarded request", () => {
    const res = proxy(new NextRequest("http://localhost/rating"));
    const nonce = nonceOf(res.headers.get("content-security-policy"));
    expect(res.headers.get("x-middleware-request-x-nonce")).toBe(nonce);
    expect(nonceOf(res.headers.get("x-middleware-request-content-security-policy"))).toBe(nonce);
  });

  it("issues a different nonce per request", () => {
    const a = nonceOf(proxy(new NextRequest("http://localhost/")).headers.get("content-security-policy"));
    const b = nonceOf(proxy(new NextRequest("http://localhost/")).headers.get("content-security-policy"));
    expect(a).not.toBe(b);
  });
});
