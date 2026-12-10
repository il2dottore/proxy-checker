"use client";

import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";
import { useResultsStore } from "@/stores/results";
import {
  useCheckStreamStore,
  type StreamStatus,
} from "@/stores/checkStream";
import type { Line } from "@/lib/results/types";
import { readNdjson } from "./ndjson";

const BATCH_MS = 100;
const BACKOFF_MS = [1000, 2000, 4000, 8000, 15000];
const STREAM_ERROR_TEXT =
  "The live connection was interrupted. Reconnecting automatically.";

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted) return resolve();
    const t = setTimeout(() => {
      signal.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(t);
      resolve();
    };
    signal.addEventListener("abort", onAbort, { once: true });
  });
}

export type CheckMode = "light" | "full" | "custom";

type Meta = "ok" | "expired" | "notfound" | "failed";

async function checkMeta(
  id: string,
  signal: AbortSignal,
  onMode: (mode: CheckMode) => void,
): Promise<Meta> {
  try {
    const res = await fetch(`/api/v1/checks/${encodeURIComponent(id)}`, { signal });
    if (res.status === 404) return "notfound";
    if (res.status === 410) return "expired";
    if (!res.ok) return "failed";
    const meta = (await res.json()) as { run?: number; mode?: CheckMode };
    if (meta.mode) onMode(meta.mode);
    // A recheck that ran while no stream was open leaves older rows behind.
    const results = useResultsStore.getState();
    if (typeof meta.run === "number" && meta.run > results.run) {
      results.reset(meta.run);
    }
    return "ok";
  } catch {
    return "failed";
  }
}

/** Follows a check's result stream, batching rows and reconnecting on failure. */
export function useCheckStream(checkId: string): {
  status: StreamStatus;
  /** The check's mode, or null until the metadata has loaded. */
  mode: CheckMode | null;
  reconnect(): void;
} {
  const status = useCheckStreamStore((s) => s.status);
  const [nonce, setNonce] = useState(0);
  // Keyed by check so a different check never shows the previous check's mode.
  const [known, setKnown] = useState<{ id: string; mode: CheckMode } | null>(null);
  const mode = known?.id === checkId ? known.mode : null;
  const reconnect = useCallback(() => setNonce((n) => n + 1), []);

  // A different check starts from empty stores.
  useEffect(() => {
    useResultsStore.getState().reset(0);
  }, [checkId]);

  useEffect(() => {
    const ctrl = new AbortController();
    const { signal } = ctrl;
    const setStatus = useCheckStreamStore.getState().setStatus;
    let buffer: Line[] = [];

    const flush = () => {
      if (!buffer.length) return;
      const lines = buffer;
      buffer = [];
      useResultsStore.getState().applyBatch(lines);
    };
    const timer = setInterval(flush, BATCH_MS);

    const run = async () => {
      let attempt = 0;
      let toasted = false;
      setStatus("connecting");
      while (!signal.aborted) {
        const meta = await checkMeta(checkId, signal, (m) =>
          setKnown({ id: checkId, mode: m }),
        );
        if (signal.aborted) return;
        if (meta === "expired" || meta === "notfound") {
          setStatus(meta);
          return;
        }
        try {
          if (meta === "failed") throw new Error("meta");
          const res = await fetch(
            `/api/v1/checks/${encodeURIComponent(checkId)}/stream`,
            { signal, headers: { Accept: "application/x-ndjson" } },
          );
          if (!res.ok || !res.body) throw new Error("stream");
          setStatus("open");
          attempt = 0;
          toasted = false;
          for await (const line of readNdjson(res.body)) {
            const l = line as Line;
            if (l.type === "heartbeat") continue;
            if (l.type === "done") {
              flush();
              setStatus("done");
              return;
            }
            buffer.push(l);
          }
          throw new Error("closed");
        } catch {
          if (signal.aborted) return;
          flush();
          // The server closes the stream when the check expires. Ask before
          // calling it an interruption, so an expired or deleted check moves
          // straight to its own state without a reconnect toast.
          if (meta === "ok") {
            const now = await checkMeta(checkId, signal, (m) =>
              setKnown({ id: checkId, mode: m }),
            );
            if (signal.aborted) return;
            if (now === "expired" || now === "notfound") {
              setStatus(now);
              return;
            }
          }
          setStatus("error");
          if (!toasted) {
            toasted = true;
            toast.error(STREAM_ERROR_TEXT);
          }
          const wait = BACKOFF_MS[Math.min(attempt, BACKOFF_MS.length - 1)];
          attempt++;
          await sleep(wait, signal);
        }
      }
    };
    void run();

    return () => {
      clearInterval(timer);
      ctrl.abort();
      flush();
    };
  }, [checkId, nonce]);

  return { status, mode, reconnect };
}
