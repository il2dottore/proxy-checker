"use client";

import { useMemo, useState } from "react";
import {
  ChevronFirst,
  ChevronLast,
  ChevronLeft,
  ChevronRight,
  ChevronsUpDown,
  ChevronUp,
  ChevronDown,
} from "lucide-react";
import {
  createColumnHelper,
  createPaginatedRowModel,
  rowPaginationFeature,
  tableFeatures,
  useTable,
  type PaginationState,
} from "@tanstack/react-table";
import { useTranslations } from "next-intl";
import { Button } from "@/components/ui/button";
import { sortRows, type SortKey } from "@/lib/results/sort";
import type { ResultRow as Row } from "@/lib/results/types";
import { DeadGroup } from "./DeadGroup";
import {
  BlacklistsCell,
  ExitIpCell,
  LatencyCell,
  LocationCell,
  ProtocolsCell,
  ProxyCell,
  RatingCell,
  ResultRow,
  ServicesCell,
  TypeCell,
  type Mode,
} from "./ResultRow";

const PAGE_SIZES = [20, 50, 100];

const features = tableFeatures({
  rowPaginationFeature,
  paginatedRowModel: createPaginatedRowModel(),
});
const helper = createColumnHelper<typeof features, Row>();

// Column ids that sort, mapped to the sort key the comparator understands.
const SORT_KEYS: Record<string, SortKey> = {
  rating: "score",
  location: "location",
  latency: "latency",
  blacklists: "blacklists",
  services: "services",
};
const COLUMN_IDS = [
  "rating",
  "proxy",
  "exitIp",
  "location",
  "type",
  "protocols",
  "latency",
  "blacklists",
  "services",
] as const;

type Sort = { id: string; dir: "asc" | "desc" } | null;

export function ResultsTable({
  rows,
  mode,
  archived,
  serviceNames = {},
}: {
  rows: Row[];
  mode: Mode;
  /** Archive pages link proxies and exit IPs to their history; live results do not. */
  archived: boolean;
  serviceNames?: Record<string, string>;
}) {
  const t = useTranslations("Results.table");
  const [sort, setSort] = useState<Sort>(null);
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [pagination, setPagination] = useState<PaginationState>({ pageIndex: 0, pageSize: 20 });

  const dead = useMemo(() => rows.filter((r) => !r.alive), [rows]);
  const data = useMemo(() => {
    const alive = rows.filter((r) => r.alive);
    return sort ? sortRows(alive, SORT_KEYS[sort.id], sort.dir) : alive;
  }, [rows, sort]);

  const pageCount = Math.max(1, Math.ceil(data.length / pagination.pageSize));
  const pageIndex = Math.min(pagination.pageIndex, pageCount - 1);

  const columns = useMemo(
    () =>
      helper.columns([
        helper.display({ id: "rating", cell: ({ row }) => <RatingCell row={row.original} mode={mode} /> }),
        helper.display({
          id: "proxy",
          cell: ({ row }) => (
            <ProxyCell
              row={row.original}
              expanded={expanded.has(row.original.id)}
              onToggle={() =>
                setExpanded((prev) => {
                  const next = new Set(prev);
                  if (!next.delete(row.original.id)) next.add(row.original.id);
                  return next;
                })
              }
            />
          ),
        }),
        helper.display({ id: "exitIp", cell: ({ row }) => <ExitIpCell row={row.original} /> }),
        helper.display({ id: "location", cell: ({ row }) => <LocationCell row={row.original} /> }),
        helper.display({ id: "type", cell: ({ row }) => <TypeCell row={row.original} /> }),
        helper.display({ id: "protocols", cell: ({ row }) => <ProtocolsCell row={row.original} /> }),
        helper.display({ id: "latency", cell: ({ row }) => <LatencyCell row={row.original} /> }),
        helper.display({
          id: "blacklists",
          cell: ({ row }) => <BlacklistsCell row={row.original} mode={mode} />,
        }),
        helper.display({
          id: "services",
          cell: ({ row }) => <ServicesCell row={row.original} mode={mode} names={serviceNames} />,
        }),
      ]),
    [mode, expanded, serviceNames],
  );

  const table = useTable({
    features,
    columns,
    data,
    state: { pagination: { pageIndex, pageSize: pagination.pageSize } },
    onPaginationChange: setPagination,
    // Rows stream in; the viewer's page must not jump back to the first one.
    autoResetPageIndex: false,
    getRowId: (r) => r.id,
  });

  function toggleSort(id: string) {
    setSort((s) => {
      if (!s || s.id !== id) return { id, dir: "asc" };
      return { id, dir: s.dir === "asc" ? "desc" : "asc" };
    });
  }

  const goTo = (i: number) => setPagination((p) => ({ ...p, pageIndex: i }));

  return (
    <div className="space-y-3" data-archived={archived}>
      <DeadGroup rows={dead} />
      <div className="max-h-[75vh] overflow-auto rounded-md border">
        <table aria-label={t("label")} className="w-full min-w-[60rem] caption-bottom text-sm">
          <thead>
            <tr>
              {COLUMN_IDS.map((id) => {
                const sortable = id in SORT_KEYS;
                const active = sort?.id === id ? sort.dir : null;
                const label = t(`cols.${id}`);
                return (
                  <th
                    key={id}
                    scope="col"
                    aria-sort={
                      sortable ? (active === "asc" ? "ascending" : active === "desc" ? "descending" : "none") : undefined
                    }
                    className="sticky top-0 z-10 border-b bg-card px-3 py-2 text-left text-xs font-semibold whitespace-nowrap"
                  >
                    {sortable ? (
                      <button
                        type="button"
                        onClick={() => toggleSort(id)}
                        className="inline-flex items-center gap-1 hover:text-primary"
                      >
                        {label}
                        {active === "asc" ? (
                          <ChevronUp aria-hidden className="size-3.5" />
                        ) : active === "desc" ? (
                          <ChevronDown aria-hidden className="size-3.5" />
                        ) : (
                          <ChevronsUpDown aria-hidden className="size-3.5 opacity-50" />
                        )}
                      </button>
                    ) : (
                      label
                    )}
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody>
            {table.getRowModel().rows.map((r) => (
              <ResultRow
                key={r.id}
                item={r.original}
                expanded={expanded.has(r.original.id)}
                colSpan={COLUMN_IDS.length}
                names={serviceNames}
              >
                {r.getAllCells().map((c) => (
                  <td key={c.id} className="px-3 py-2 align-middle">
                    <table.FlexRender cell={c} />
                  </td>
                ))}
              </ResultRow>
            ))}
            {data.length === 0 && (
              <tr>
                <td colSpan={COLUMN_IDS.length} className="px-3 py-8 text-center text-muted-foreground">
                  {t("empty")}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3 text-sm">
        <label className="flex items-center gap-2">
          {t("perPage")}
          <select
            value={pagination.pageSize}
            onChange={(e) => setPagination({ pageIndex: 0, pageSize: Number(e.target.value) })}
            className="rounded-md border bg-background px-2 py-1"
          >
            {PAGE_SIZES.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </label>
        <div className="flex items-center gap-1">
          <Button type="button" variant="outline" size="icon-sm" aria-label={t("first")} disabled={pageIndex === 0} onClick={() => goTo(0)}>
            <ChevronFirst aria-hidden />
          </Button>
          <Button type="button" variant="outline" size="icon-sm" aria-label={t("prev")} disabled={pageIndex === 0} onClick={() => goTo(pageIndex - 1)}>
            <ChevronLeft aria-hidden />
          </Button>
          <span className="px-2 tabular-nums">{t("pageOf", { page: pageIndex + 1, pages: pageCount })}</span>
          <Button type="button" variant="outline" size="icon-sm" aria-label={t("next")} disabled={pageIndex >= pageCount - 1} onClick={() => goTo(pageIndex + 1)}>
            <ChevronRight aria-hidden />
          </Button>
          <Button type="button" variant="outline" size="icon-sm" aria-label={t("last")} disabled={pageIndex >= pageCount - 1} onClick={() => goTo(pageCount - 1)}>
            <ChevronLast aria-hidden />
          </Button>
        </div>
      </div>
    </div>
  );
}
