// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useCheckStreamStore } from "@/stores/checkStream";
import { useResultsStore } from "@/stores/results";
import { useRecheck } from "./useRecheck";

vi.mock("@/lib/api/client", () => ({ api: { POST: vi.fn() } }));
import { api } from "@/lib/api/client";

const post = vi.mocked(api.POST);

function reply(status: number, data?: unknown) {
  return { data, error: data ? undefined : {}, response: new Response(null, { status }) } as never;
}

describe("useRecheck", () => {
  beforeEach(() => {
    post.mockReset();
    useCheckStreamStore.getState().setStatus("done");
    useResultsStore.getState().reset(1);
  });

  it("switches to the expired state when the check has expired", async () => {
    post.mockResolvedValue(reply(410));
    const reconnect = vi.fn();
    const onFailed = vi.fn();
    const { result } = renderHook(() => useRecheck("c1", reconnect, onFailed));
    await act(() => result.current.recheck());
    expect(useCheckStreamStore.getState().status).toBe("expired");
    expect(onFailed).not.toHaveBeenCalled();
    expect(reconnect).not.toHaveBeenCalled();
    expect(result.current.busy).toBe(false);
  });

  it("switches to the not-found state when the check is gone", async () => {
    post.mockResolvedValue(reply(404));
    const onFailed = vi.fn();
    const { result } = renderHook(() => useRecheck("c1", vi.fn(), onFailed));
    await act(() => result.current.recheck());
    expect(useCheckStreamStore.getState().status).toBe("notfound");
    expect(onFailed).not.toHaveBeenCalled();
  });

  it("reports other failures and keeps the results", async () => {
    post.mockResolvedValue(reply(429));
    const onFailed = vi.fn();
    const { result } = renderHook(() => useRecheck("c1", vi.fn(), onFailed));
    await act(() => result.current.recheck());
    expect(onFailed).toHaveBeenCalledTimes(1);
    expect(useCheckStreamStore.getState().status).toBe("done");
  });

  it("starts the new run and reconnects", async () => {
    post.mockResolvedValue(reply(200, { status: "running", run: 2 }));
    const reconnect = vi.fn();
    const { result } = renderHook(() => useRecheck("c1", reconnect, vi.fn()));
    await act(() => result.current.recheck());
    expect(useResultsStore.getState().run).toBe(2);
    expect(reconnect).toHaveBeenCalledTimes(1);
  });
});
