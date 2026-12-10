"use client";

import { Loader2, RefreshCw } from "lucide-react";
import { useTranslations } from "next-intl";
import { Button } from "@/components/ui/button";
import type { StreamStatus } from "@/stores/checkStream";
import type { Progress } from "@/lib/results/types";
import type { Mode } from "./ResultRow";

const bar =
  "h-2 w-full appearance-none overflow-hidden rounded-full [&::-webkit-progress-bar]:bg-muted [&::-webkit-progress-value]:bg-primary [&::-moz-progress-bar]:bg-primary";

// SummaryCard shows the headline count, the two progress bars and the run state.
export function SummaryCard({
  progress,
  mode,
  status,
  recheckBusy,
  onRecheck,
  onReconnect,
}: {
  progress: Progress;
  mode: Mode | null;
  status: StreamStatus;
  recheckBusy: boolean;
  onRecheck: () => void;
  onReconnect: () => void;
}) {
  const t = useTranslations("Results.summary");
  const done = status === "done";
  return (
    <section className="rounded-lg border bg-card p-4" aria-label={t("heading", { alive: progress.alive, total: progress.checked })}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-semibold">
          {t("heading", { alive: progress.alive, total: progress.checked })}
        </h1>
        <div className="flex items-center gap-2">
          {status === "error" && (
            <Button type="button" variant="outline" size="sm" onClick={onReconnect}>
              {t("reconnect")}
            </Button>
          )}
          {done ? (
            <Button type="button" size="sm" onClick={onRecheck} disabled={recheckBusy}>
              <RefreshCw aria-hidden className={recheckBusy ? "animate-spin" : undefined} />
              {t("recheck")}
            </Button>
          ) : (
            <span
              role="status"
              className="inline-flex items-center gap-1.5 rounded-full border border-[var(--status-amber)]/30 bg-[var(--status-amber-bg)] px-2.5 py-1 text-xs font-semibold text-[var(--status-amber)]"
            >
              <Loader2 aria-hidden className="size-3 animate-spin" />
              {status === "error" ? t("streamError") : status === "connecting" ? t("connecting") : t("checking")}
            </span>
          )}
        </div>
      </div>
      <div className="mt-4 grid gap-3 sm:grid-cols-2">
        <label className="space-y-1 text-sm">
          <span className="text-muted-foreground tabular-nums">
            {t("checkedBar", { checked: progress.checked, total: progress.total })}
          </span>
          <progress className={bar} value={progress.checked} max={Math.max(progress.total, 1)} />
        </label>
        {mode !== null && mode !== "light" && (
          <label className="space-y-1 text-sm">
            <span className="text-muted-foreground tabular-nums">
              {t("ratedBar", { rated: progress.rated, total: progress.alive })}
            </span>
            <progress className={bar} value={progress.rated} max={Math.max(progress.alive, 1)} />
          </label>
        )}
      </div>
    </section>
  );
}
