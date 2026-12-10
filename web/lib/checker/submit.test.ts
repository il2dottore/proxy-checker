import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { submitFile, submitPaste, submitUrl, type ApiResult, type PostFn, type PostReq, type Settings } from "./submit";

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

describe("rate limit on an add chunk", () => {
  it("still starts the check and reports the rate-limit toast with the id", async () => {
    const f = fake({ add: [{ status: 429 }] });
    const r = await submitPaste(lines(4000), settings, deps(f.post));
    expect(r).toEqual({ ok: false, toast: "Too many requests", checkId: "id-1" });
    expect(f.calls.map((c) => c.req.kind)).toEqual(["create", "add", "start"]);
  });

  it("omits the id when the start fails too", async () => {
    const f = fake({ add: [{ status: 429 }], start: [{ status: 429 }] });
    expect(await submitPaste(lines(4000), settings, deps(f.post))).toEqual({ ok: false, toast: "Too many requests" });
  });
});

describe("submitUrl", () => {
  it("sends the url with start true and sums total from the counters", async () => {
    const f = fake({ create: [{ status: 201, data: { accepted: 7, invalidCount: 2, skipped: 1 } }] });
    const r = await submitUrl("https://x.example/l.txt", settings, deps(f.post));
    expect(r).toEqual({ ok: true, checkId: "id-1", accepted: 7, total: 10, invalid: 2 });
    expect(f.calls[0].req).toMatchObject({ kind: "create", body: { sourceUrl: "https://x.example/l.txt", start: true } });
  });

  const problem = (slug: string, detail?: string): ApiResult => ({
    status: 422,
    problem: { type: `urn:proxyprobe:problem:${slug}`, detail },
  });

  it.each([
    [problem("invalid-content", "URL returned invalid content (HTML/JSON instead of proxy list)"), "URL returned invalid content (HTML/JSON instead of proxy list)"],
    [problem("fetch-failed", "Could not fetch the URL"), "Could not fetch the URL"],
    [problem("invalid-content"), "URL returned invalid content (HTML/JSON instead of proxy list)"],
    [problem("fetch-failed"), "Could not fetch the URL"],
    [problem("no-valid-proxies"), "No valid proxies found"],
    [{ status: 429 } as ApiResult, "Too many requests"],
  ])("maps failures to a toast %#", async (res, toast) => {
    const f = fake({ create: [res] });
    expect(await submitUrl("https://x.example/l.txt", settings, deps(f.post))).toEqual({ ok: false, toast });
  });
});

describe("submitFile", () => {
  class FakeXhr {
    static last: FakeXhr;
    upload: { onprogress?: (e: { lengthComputable: boolean; loaded: number; total: number }) => void } = {};
    onload?: () => void;
    onerror?: () => void;
    status = 0;
    responseText = "";
    opened?: { method: string; url: string };
    sent?: FormData;
    constructor() {
      FakeXhr.last = this;
    }
    open(method: string, url: string) {
      this.opened = { method, url };
    }
    send(form: FormData) {
      this.sent = form;
    }
  }
  const file = (size = 10) => new File([new Uint8Array(size)], "p.txt", { type: "text/plain" });

  beforeEach(() => vi.stubGlobal("XMLHttpRequest", FakeXhr));
  afterEach(() => vi.unstubAllGlobals());

  it("rejects a file over 5 MB without sending", async () => {
    const r = await submitFile(file(5 * 1024 * 1024 + 1), settings, () => {});
    expect(r).toEqual({ ok: false, toast: "The file is larger than 5 MB" });
    expect(FakeXhr.last).toBeUndefined();
  });

  it("posts multipart fields, rounds progress and maps a 201", async () => {
    const pct: number[] = [];
    const p = submitFile(file(), { ...settings, mode: "custom", services: ["a", "b"], useHttp2: true }, (n) => pct.push(n));
    const x = FakeXhr.last;
    expect(x.opened).toMatchObject({ method: "POST" });
    expect(x.opened?.url).toMatch(/^\/api\/v1\/checks\/[0-9a-f-]+\/file$/);
    expect(x.sent?.getAll("services")).toEqual(["a", "b"]);
    expect(x.sent?.get("mode")).toBe("custom");
    expect(x.sent?.get("timeoutSec")).toBe("10");
    expect(x.sent?.get("useHttp2")).toBe("true");
    expect(x.sent?.get("publish")).toBe("false");
    expect(x.sent?.get("locale")).toBe("en");
    expect(x.sent?.get("file")).toBeInstanceOf(File);
    x.upload.onprogress?.({ lengthComputable: true, loaded: 1, total: 3 });
    x.upload.onprogress?.({ lengthComputable: false, loaded: 1, total: 0 });
    x.upload.onprogress?.({ lengthComputable: true, loaded: 2, total: 3 });
    expect(pct).toEqual([33, 67]);
    x.status = 201;
    x.responseText = JSON.stringify({ accepted: 4, invalidCount: 1, skipped: 0 });
    x.onload?.();
    const r = await p;
    expect(r).toMatchObject({ ok: true, accepted: 4, total: 5, invalid: 1 });
  });

  it("maps a problem response and a non-JSON body", async () => {
    const p = submitFile(file(), settings, () => {});
    FakeXhr.last.status = 422;
    FakeXhr.last.responseText = JSON.stringify({ type: "urn:proxyprobe:problem:no-valid-proxies" });
    FakeXhr.last.onload?.();
    expect(await p).toEqual({ ok: false, toast: "No valid proxies found" });

    const q = submitFile(file(), settings, () => {});
    FakeXhr.last.status = 503;
    FakeXhr.last.responseText = "<html>";
    FakeXhr.last.onload?.();
    expect(await q).toEqual({ ok: false, toast: "The checking service is temporarily unavailable" });
  });

  it("maps a network error to the generic toast", async () => {
    const p = submitFile(file(), settings, () => {});
    FakeXhr.last.onerror?.();
    expect(await p).toEqual({ ok: false, toast: "Something went wrong. Please try again." });
  });
});
