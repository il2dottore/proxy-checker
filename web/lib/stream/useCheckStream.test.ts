// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { row } from "@/lib/results/fixtures";
import { useResultsStore } from "@/stores/results";
import { useCheckStream } from "./useCheckStream";

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));
import { toast } from "sonner";

const enc = new TextEncoder();
const json = (o: unknown) => JSON.stringify(o) + "\n";

function body(lines: string[], fail = false): Response {
  // Chunks are pulled one at a time so an error does not discard queued rows.
  const queue = [...lines];
  const stream = new ReadableStream<Uint8Array>(
    {
      pull(c) {
        const next = queue.shift();
        if (next !== undefined) c.enqueue(enc.encode(next));
        else if (fail) c.error(new Error("boom"));
        else c.close();
      },
    },
    { highWaterMark: 0 },
  );
  return new Response(stream, { status: 200 });
}
const meta = (status = 200) =>
  new Response(JSON.stringify({ run: 1 }), { status });

async function tick(ms = 0) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

describe("useCheckStream", () => {
  let fetchMock: ReturnType<typeof vi.fn>;
  beforeEach(() => {
    vi.useFakeTimers();
    useResultsStore.getState().reset(0);
    vi.mocked(toast.error).mockClear();
    fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("surfaces the check mode from the metadata and keeps it null when unavailable", async () => {
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ run: 1, mode: "light" }), { status: 200 }),
    );
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ run: 1, mode: "light" }), { status: 200 }),
    );
    fetchMock.mockResolvedValueOnce(body([json({ type: "done" })]));
    const { result } = renderHook(() => useCheckStream("c-mode"));
    expect(result.current.mode).toBeNull();
    await tick(10);
    expect(result.current.mode).toBe("light");

    fetchMock.mockReset();
    fetchMock.mockResolvedValue(new Response("{}", { status: 500 }));
    const failing = renderHook(() => useCheckStream("c-nomode"));
    await tick(10);
    expect(failing.result.current.mode).toBeNull();
    expect(failing.result.current.status).toBe("error");
  });

  it("reports expired on 410 and never opens the stream", async () => {
    fetchMock.mockResolvedValue(meta(410));
    const { result } = renderHook(() => useCheckStream("c1"));
    await tick(10);
    expect(result.current.status).toBe("expired");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("reports notfound on 404", async () => {
    fetchMock.mockResolvedValue(meta(404));
    const { result } = renderHook(() => useCheckStream("c1"));
    await tick(10);
    expect(result.current.status).toBe("notfound");
  });

  it("reconnects after a mid-stream error without duplicating rows", async () => {
    fetchMock
      .mockResolvedValueOnce(meta())
      .mockResolvedValueOnce(body([json(row("a")), json(row("b"))], true))
      .mockResolvedValueOnce(meta()) // asked right after the failure: still live
      .mockResolvedValueOnce(meta())
      .mockResolvedValueOnce(
        body([json(row("a")), json(row("b")), json(row("c")), json({ type: "done" })]),
      );
    const { result } = renderHook(() => useCheckStream("c1"));
    await tick(50);
    expect(result.current.status).toBe("error");
    expect(useResultsStore.getState().rows.size).toBe(2);
    expect(toast.error).toHaveBeenCalledTimes(1);
    await tick(1000);
    await tick(150);
    expect(result.current.status).toBe("done");
    expect(useResultsStore.getState().selectRows()).toHaveLength(3);
    expect(toast.error).toHaveBeenCalledTimes(1);
  });

  it("turns an expiry found before a retry into expired", async () => {
    fetchMock
      .mockResolvedValueOnce(meta())
      .mockResolvedValueOnce(body([], true))
      .mockResolvedValueOnce(meta())
      .mockResolvedValueOnce(meta(410));
    const { result } = renderHook(() => useCheckStream("c1"));
    await tick(50);
    expect(result.current.status).toBe("error");
    await tick(1000);
    expect(result.current.status).toBe("expired");
    expect(fetchMock).toHaveBeenCalledTimes(4);
  });

  it("moves to expired without a disconnect toast when the stream closes at expiry", async () => {
    fetchMock
      .mockResolvedValueOnce(meta())
      .mockResolvedValueOnce(body([json(row("a"))]))
      .mockResolvedValueOnce(meta(410));
    const { result } = renderHook(() => useCheckStream("c1"));
    await tick(50);
    expect(result.current.status).toBe("expired");
    expect(toast.error).not.toHaveBeenCalled();
    expect(fetchMock).toHaveBeenCalledTimes(3);
    expect(useResultsStore.getState().rows.size).toBe(1);
  });

  it("moves to notfound without a disconnect toast when the check is gone", async () => {
    fetchMock
      .mockResolvedValueOnce(meta())
      .mockResolvedValueOnce(body([], true))
      .mockResolvedValueOnce(meta(404));
    const { result } = renderHook(() => useCheckStream("c1"));
    await tick(50);
    expect(result.current.status).toBe("notfound");
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("applies rows in 100 ms batches", async () => {
    let ctrl!: ReadableStreamDefaultController<Uint8Array>;
    fetchMock.mockResolvedValueOnce(meta()).mockResolvedValueOnce(
      new Response(new ReadableStream<Uint8Array>({ start: (c) => void (ctrl = c) })),
    );
    const { unmount } = renderHook(() => useCheckStream("c1"));
    await tick(10);
    ctrl.enqueue(enc.encode(json(row("a"))));
    await tick(10);
    expect(useResultsStore.getState().rows.size).toBe(0);
    await tick(100);
    expect(useResultsStore.getState().rows.size).toBe(1);
    unmount();
  });
});
