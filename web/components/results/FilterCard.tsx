"use client";

import { useTranslations } from "next-intl";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { applyFilters, emptyFilters, facetCounts, type Filters } from "@/lib/results/filters";
import type { ResultRow } from "@/lib/results/types";
import { flagEmoji, PROTOCOL_ORDER } from "./format";
import type { Mode } from "./ResultRow";

const TYPES = ["mobile", "residential", "corporate"] as const;
const BUCKETS = [5, 4, 3, 2, 1] as const;

function toggle<T>(list: T[], v: T): T[] {
  return list.includes(v) ? list.filter((x) => x !== v) : [...list, v];
}

function Chip({
  pressed,
  onClick,
  children,
}: {
  pressed: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={onClick}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors",
        pressed ? "border-primary bg-primary text-primary-foreground" : "bg-card hover:bg-muted",
      )}
    >
      {children}
    </button>
  );
}

function Group({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <fieldset className="min-w-0">
      <legend className="mb-1.5 text-xs font-semibold text-muted-foreground">{title}</legend>
      <div className="flex flex-wrap gap-1.5">{children}</div>
    </fieldset>
  );
}

// FilterCard offers the filters with live counts; the parent owns the selection.
export function FilterCard({
  rows,
  filters,
  onChange,
  mode,
  serviceNames,
}: {
  rows: ResultRow[];
  filters: Filters;
  onChange: (next: Filters) => void;
  mode: Mode;
  serviceNames: Record<string, string>;
}) {
  const t = useTranslations("Results");
  const counts = facetCounts(rows);
  const protocolCount = (p: string) => rows.filter((r) => r.alive && r.protocols[p]?.ok).length;
  const bucketCount = (b: number) => applyFilters(rows, { ...emptyFilters(), score: [b] }).length;
  const set = <K extends keyof Filters>(k: K, v: Filters[K]) => onChange({ ...filters, [k]: v });
  const any = Object.values(filters).some((v) => v.length > 0);
  const services = Object.keys(counts.service).sort();

  return (
    <section className="rounded-lg border bg-card p-4" aria-label={t("filters.title")}>
      <div className="mb-3 flex items-center justify-between">
        <h2 className="text-sm font-semibold">{t("filters.title")}</h2>
        {any && (
          <Button type="button" variant="ghost" size="xs" onClick={() => onChange(emptyFilters())}>
            {t("filters.clear")}
          </Button>
        )}
      </div>
      <div className="grid gap-4 md:grid-cols-2">
        <Group title={t("filters.type")}>
          {TYPES.map((v) => (
            <Chip key={v} pressed={filters.type.includes(v)} onClick={() => set("type", toggle(filters.type, v))}>
              {t(`types.${v}`)} <span className="tabular-nums">({counts.type[v] ?? 0})</span>
            </Chip>
          ))}
        </Group>
        <Group title={t("filters.protocol")}>
          {PROTOCOL_ORDER.map((v) => (
            <Chip key={v} pressed={filters.protocol.includes(v)} onClick={() => set("protocol", toggle(filters.protocol, v))}>
              {v.toUpperCase()} <span className="tabular-nums">({protocolCount(v)})</span>
            </Chip>
          ))}
        </Group>
        <Group title={t("filters.score")}>
          {BUCKETS.map((b) => (
            <Chip key={b} pressed={filters.score.includes(b)} onClick={() => set("score", toggle(filters.score, b))}>
              {b === 5 ? t("filters.scoreBucket5") : `${b}.0–${b}.9`} <span className="tabular-nums">({bucketCount(b)})</span>
            </Chip>
          ))}
        </Group>
        <Group title={t("filters.country")}>
          {counts.country.map(([code, n]) => (
            <Chip key={code} pressed={filters.country.includes(code)} onClick={() => set("country", toggle(filters.country, code))}>
              <span aria-hidden>{flagEmoji(code)}</span> {code} <span className="tabular-nums">({n})</span>
            </Chip>
          ))}
        </Group>
        {mode !== "light" && services.length > 0 && (
          <div className="md:col-span-2">
            <Group title={t("filters.service")}>
              {services.map((code) => (
                <Chip key={code} pressed={filters.service.includes(code)} onClick={() => set("service", toggle(filters.service, code))}>
                  {serviceNames[code] ?? code} <span className="tabular-nums">({counts.service[code]})</span>
                </Chip>
              ))}
            </Group>
          </div>
        )}
      </div>
    </section>
  );
}
