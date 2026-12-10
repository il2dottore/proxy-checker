"use client";

import { useCallback, useState } from "react";
import { api } from "@/lib/api/client";
import { useResultsStore } from "@/stores/results";
import { useCheckStreamStore } from "@/stores/checkStream";

/**
 * Starts a new run of a finished check. A check that has expired (410) or is
 * gone (404) moves the page to that state instead of reporting a failure over
 * results that can no longer be rechecked.
 */
export function useRecheck(
  checkId: string,
  reconnect: () => void,
  onFailed: () => void,
): { busy: boolean; recheck: () => Promise<void> } {
  const [busy, setBusy] = useState(false);
  const recheck = useCallback(async () => {
    setBusy(true);
    try {
      const { data, response } = await api.POST("/checks/{checkId}/recheck", {
        params: { path: { checkId } },
      });
      if (response.status === 410 || response.status === 404) {
        useCheckStreamStore
          .getState()
          .setStatus(response.status === 410 ? "expired" : "notfound");
        return;
      }
      if (!response.ok || !data) {
        onFailed();
        return;
      }
      useResultsStore.getState().reset(data.run);
      reconnect();
    } catch {
      onFailed();
    } finally {
      setBusy(false);
    }
  }, [checkId, reconnect, onFailed]);
  return { busy, recheck };
}
