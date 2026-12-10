"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { useParams } from "next/navigation";
import { parseAsArrayOf, parseAsInteger, parseAsString, useQueryStates } from "nuqs";
import { useTranslations } from "next-intl";
import { toast } from "sonner";
import { ExpiredState } from "@/components/results/ExpiredState";
import { FilterCard } from "@/components/results/FilterCard";
import { NotFoundState } from "@/components/results/NotFoundState";
import type { Mode } from "@/components/results/ResultRow";
import { ResultsTable } from "@/components/results/ResultsTable";
import { SummaryCard } from "@/components/results/SummaryCard";
import { TxtList } from "@/components/results/TxtList";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api/client";
import { useCheckStream } from "@/lib/stream/useCheckStream";
import { applyFilters, type Filters } from "@/lib/results/filters";
import { useResultsStore } from "@/stores/results";
import { useServicesStore } from "@/stores/services";

const filterParsers = {
  type: parseAsArrayOf(parseAsString).withDefault([]),
  country: parseAsArrayOf(parseAsString).withDefault([]),
  protocol: parseAsArrayOf(parseAsString).withDefault([]),
  service: parseAsArrayOf(parseAsString).withDefault([]),
  score: parseAsArrayOf(parseAsInteger).withDefault([]),
};

export default function ResultsPage() {
  const { checkId } = useParams<{ checkId: string }>();
  const t = useTranslations("Results");
  const { status, reconnect } = useCheckStream(checkId);
  const rows = useResultsStore((s) => {
    void s.version;
    return s.selectRows();
  });
  const progress = useResultsStore((s) => s.progress);
  const [mode, setMode] = useState<Mode | null>(null);
  const [busy, setBusy] = useState(false);
  const [query, setQuery] = useQueryStates(filterParsers, { clearOnDefault: true });

  const loadServices = useServicesStore((s) => s.load);
  const serviceList = useServicesStore((s) => s.services);
  useEffect(() => {
    void loadServices();
  }, [loadServices]);
  const names = useMemo(
    () => Object.fromEntries(serviceList.map((s) => [s.code, s.displayName])),
    [serviceList],
  );

  // The check's mode decides whether rating and service columns exist at all.
  useEffect(() => {
    let live = true;
    api
      .GET("/checks/{checkId}", { params: { path: { checkId } } })
      .then(({ data }) => {
        if (live) setMode(data?.mode ?? "full");
      })
      .catch(() => live && setMode("full"));
    return () => {
      live = false;
    };
  }, [checkId]);

  const effectiveMode: Mode = mode ?? "full";
  const filters: Filters = useMemo(
    () => ({
      type: query.type,
      country: query.country,
      protocol: query.protocol,
      service: effectiveMode === "light" ? [] : query.service,
      score: query.score,
    }),
    [query, effectiveMode],
  );
  const alive = useMemo(() => applyFilters(rows, filters), [rows, filters]);
  const tableRows = useMemo(() => [...alive, ...rows.filter((r) => !r.alive)], [alive, rows]);

  const recheck = useCallback(async () => {
    setBusy(true);
    try {
      const { data, error } = await api.POST("/checks/{checkId}/recheck", {
        params: { path: { checkId } },
      });
      if (error || !data) {
        toast.error(t("summary.recheckFailed"));
        return;
      }
      useResultsStore.getState().reset(data.run);
      reconnect();
    } catch {
      toast.error(t("summary.recheckFailed"));
    } finally {
      setBusy(false);
    }
  }, [checkId, reconnect, t]);

  if (status === "expired") return <ExpiredState />;
  if (status === "notfound") return <NotFoundState />;

  return (
    <div className="space-y-4">
      <SummaryCard
        progress={progress}
        mode={effectiveMode}
        status={status}
        recheckBusy={busy}
        onRecheck={recheck}
        onReconnect={reconnect}
      />
      <FilterCard
        rows={rows}
        filters={filters}
        mode={effectiveMode}
        serviceNames={names}
        onChange={(f) => void setQuery(f)}
      />
      <section className="rounded-lg border bg-card p-4">
        <Tabs defaultValue="table">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <TabsList>
              <TabsTrigger value="table">{t("tabs.table")}</TabsTrigger>
              <TabsTrigger value="txt">{t("tabs.txt")}</TabsTrigger>
            </TabsList>
            <p className="text-sm text-muted-foreground tabular-nums">
              {t("found", { count: alive.length })}
            </p>
          </div>
          <TabsContent value="table">
            <ResultsTable rows={tableRows} mode={effectiveMode} archived={false} serviceNames={names} />
          </TabsContent>
          <TabsContent value="txt">
            <TxtList rows={alive} />
          </TabsContent>
        </Tabs>
      </section>
    </div>
  );
}
