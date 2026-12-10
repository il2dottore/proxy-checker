import { describe, expect, it } from "vitest";
import { submitPaste, type ApiResult, type PostFn, type PostReq, type Settings } from "./submit";

const settings: Settings = { mode: "full", services: [], timeoutSec: 10, useHttp2: false, publish: false, locale: "en" };
const lines = (n: number) => Array.from({ length: n }, (_, i) => `h${i}.example:80`);
const created = (accepted: number, invalidCount = 0): ApiResult => ({
  status: 201,
  data: { accepted, invalidCount, invalid: [], skipped: 0 },
});

// script returns the next scripted response for a request kind, or 200/201 defaults.
function fake(script: Partial<Record<PostReq["kind"], ApiResult[]>> = {}) {
  const calls: { req: PostReq; done?: number }[] = [];
  let finished = 0;
  const post: PostFn = async (req) => {
    const entry: { req: PostReq; done?: number } = { req };
    calls.push(entry);
    await new Promise((r) => setTimeout(r, req.kind === "add" ? 5 : 0));
    entry.done = finished++;
    const next = script[req.kind]?.shift();
    if (next) return next;
    if (req.kind === "create") return created(req.body.proxies?.length ?? 0);
    if (req.kind === "add") return created(req.body.proxies.length);
    return { status: 200, data: { status: "running" } };
  };
  return { post, calls };
}
const deps = (post: PostFn) => ({ post, newId: () => "id-1" });

describe("submitPaste", () => {
  it("sends 1500 lines as one create that starts the check", async () => {
    const f = fake();
    const r = await submitPaste(lines(1500), settings, deps(f.post));
    expect(r).toEqual({ ok: true, checkId: "id-1", accepted: 1500, total: 1500, invalid: 0 });
    expect(f.calls).toHaveLength(1);
    expect(f.calls[0].req).toMatchObject({ kind: "create", id: "id-1", body: { start: true } });
  });

  it("creates pending, adds the rest, then starts after both adds", async () => {
    const f = fake();
    const r = await submitPaste(lines(5000), settings, deps(f.post));
    expect(r.ok).toBe(true);
    expect(f.calls.map((c) => c.req.kind)).toEqual(["create", "add", "add", "start"]);
    expect(f.calls[0].req).toMatchObject({ body: { start: false } });
    expect(f.calls[3].done!).toBeGreaterThan(f.calls[1].done!);
    expect(f.calls[3].done!).toBeGreaterThan(f.calls[2].done!);
    if (r.ok) expect(r.accepted).toBe(5000);
  });

  it("limits adds to four in flight", async () => {
    let inFlight = 0;
    let peak = 0;
    const post: PostFn = async (req) => {
      if (req.kind === "add") {
        inFlight++;
        peak = Math.max(peak, inFlight);
        await new Promise((r) => setTimeout(r, 5));
        inFlight--;
        return created(req.body.proxies.length);
      }
      if (req.kind === "create") return created(2000);
      return { status: 200, data: {} };
    };
    const r = await submitPaste(lines(20000), settings, deps(post));
    expect(r.ok).toBe(true);
    expect(peak).toBe(4);
  });

  it("treats 500 then 409 on a single-chunk create as stored, and starts it", async () => {
    const f = fake({ create: [{ status: 500 }, { status: 409 }] });
    const r = await submitPaste(lines(10), settings, deps(f.post));
    expect(r).toEqual({ ok: true, checkId: "id-1", accepted: 10, total: 10, invalid: 0 });
    expect(f.calls.map((c) => c.req.kind)).toEqual(["create", "create", "start"]);
  });

  it("carries on with the adds when a retried pending create answers 409", async () => {
    const f = fake({ create: [{ status: 0 }, { status: 409 }] });
    const r = await submitPaste(lines(4000), settings, deps(f.post));
    expect(r.ok).toBe(true);
    expect(f.calls.map((c) => c.req.kind)).toEqual(["create", "create", "add", "start"]);
  });

  it("counts an add that fails twice as invalid and still succeeds", async () => {
    const f = fake({ add: [{ status: 500 }, { status: 502 }] });
    const r = await submitPaste(lines(4000), settings, deps(f.post));
    expect(r).toEqual({ ok: true, checkId: "id-1", accepted: 2000, total: 4000, invalid: 2000 });
  });

  it("maps 429 to the rate-limit toast", async () => {
    const f = fake({ create: [{ status: 429 }] });
    expect(await submitPaste(lines(3), settings, deps(f.post))).toEqual({ ok: false, toast: "Too many requests" });
  });

  it("maps 422 to the no-valid-proxies toast", async () => {
    const f = fake({ create: [{ status: 422 }] });
    expect(await submitPaste(lines(3), settings, deps(f.post))).toEqual({ ok: false, toast: "No valid proxies found" });
  });

  it("maps 503 to the unavailable toast after one retry", async () => {
    const f = fake({ create: [{ status: 503 }, { status: 503 }] });
    expect(await submitPaste(lines(3), settings, deps(f.post))).toEqual({
      ok: false,
      toast: "The checking service is temporarily unavailable",
    });
    expect(f.calls).toHaveLength(2);
  });

  it("appends the invalid count to the success toast data", async () => {
    const f = fake({ create: [created(8, 2)] });
    const r = await submitPaste(lines(10), settings, deps(f.post));
    expect(r).toEqual({ ok: true, checkId: "id-1", accepted: 8, total: 10, invalid: 2 });
  });

  it("sends custom services only for custom mode", async () => {
    const f = fake();
    await submitPaste(lines(1), { ...settings, mode: "custom", services: ["google"] }, deps(f.post));
    expect(f.calls[0].req).toMatchObject({ body: { mode: "custom", services: ["google"] } });
    const g = fake();
    await submitPaste(lines(1), settings, deps(g.post));
    expect((g.calls[0].req as { body: object }).body).not.toHaveProperty("services");
  });

  it("surfaces the problem detail for invalid-content", async () => {
    const f = fake({
      create: [{ status: 422, problem: { type: "urn:proxyprobe:problem:invalid-content", detail: "URL returned invalid content (HTML/JSON instead of proxy list)" } }],
    });
    const r = await submitPaste(lines(1), settings, deps(f.post));
    expect(r).toEqual({ ok: false, toast: "URL returned invalid content (HTML/JSON instead of proxy list)" });
  });
});

describe("outcome text", () => {
  it("formats the success and invalid suffix", async () => {
    const { successText } = await import("./submit");
    expect(successText({ accepted: 5, total: 6, invalid: 0 })).toBe("Sent 5 of 6 proxies for checking (max 30,000 per check)");
    expect(successText({ accepted: 5, total: 6, invalid: 1 })).toBe(
      "Sent 5 of 6 proxies for checking (max 30,000 per check) + 1 lines were not valid proxies",
    );
  });
});
