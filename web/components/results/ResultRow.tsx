"use client";

import { ChevronDown, ChevronRight, ShieldAlert } from "lucide-react";
import { useTranslations } from "next-intl";
import { Badge } from "@/components/ui/badge";
import {
  displayedGeo,
  displayedIpType,
  displayedProtocol,
  type ResultRow as Row,
} from "@/lib/results/types";
import { BlacklistPopover } from "./BlacklistPopover";
import { CopyButton } from "./CopyButton";
import { exitIp, flagEmoji, workingProtocols } from "./format";
import { RowDetails } from "./RowDetails";
import { ScorePopover } from "./ScorePopover";
import { ServicesPopover } from "./ServicesPopover";

export type Mode = "light" | "full" | "custom";

// Trunc shortens a long value with an ellipsis; the title tooltip carries the full text.
function Trunc({ value, className }: { value: string; className?: string }) {
  return (
    <span title={value} className={`inline-block max-w-[16ch] truncate align-bottom ${className ?? ""}`}>
      {value}
    </span>
  );
}

function Dash() {
  const t = useTranslations("Results.table");
  return <span className="text-muted-foreground">{t("none")}</span>;
}

function Checking() {
  const t = useTranslations("Results.table");
  return <span className="text-muted-foreground italic">{t("checking")}</span>;
}

export function RatingCell({ row, mode }: { row: Row; mode: Mode }) {
  return (
    <span data-testid="rating-cell">
      {mode === "light" || (row.stage === "done" && row.score === null) ? (
        <Dash />
      ) : row.score === null ? (
        <Checking />
      ) : (
        <ScorePopover row={row} />
      )}
    </span>
  );
}

export function ProxyCell({
  row,
  expanded,
  onToggle,
}: {
  row: Row;
  expanded: boolean;
  onToggle: () => void;
}) {
  const t = useTranslations("Results.table");
  return (
    <div className="flex items-center gap-1">
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={expanded}
        aria-label={t(expanded ? "collapse" : "expand", { proxy: row.proxy })}
        className="rounded p-0.5 hover:bg-muted"
      >
        {expanded ? <ChevronDown aria-hidden className="size-4" /> : <ChevronRight aria-hidden className="size-4" />}
      </button>
      <span
        role="img"
        aria-label={t("working")}
        className="size-2 shrink-0 rounded-full bg-[var(--status-green)]"
      />
      <span data-testid="proxy-cell" className="font-mono text-xs">
        <Trunc value={row.proxy} className="max-w-[22ch]" />
      </span>
      <CopyButton value={row.proxy} what={row.proxy} />
    </div>
  );
}

export function ExitIpCell({ row }: { row: Row }) {
  const ip = exitIp(row);
  if (!ip) return <Dash />;
  return (
    <span className="inline-flex items-center gap-1 font-mono text-xs">
      <Trunc value={ip} />
      <CopyButton value={ip} what={ip} />
    </span>
  );
}

export function LocationCell({ row }: { row: Row }) {
  const geo = displayedGeo(row);
  if (!geo) return <Dash />;
  const text = [geo.country, geo.city].filter(Boolean).join(", ");
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden>{flagEmoji(geo.countryCode)}</span>
      <Trunc value={text} className="max-w-[22ch]" />
    </span>
  );
}

export function TypeCell({ row }: { row: Row }) {
  const t = useTranslations("Results");
  const type = displayedIpType(row);
  return type ? <span>{t(`types.${type}`)}</span> : <Dash />;
}

export function ProtocolsCell({ row }: { row: Row }) {
  const t = useTranslations("Results.table");
  const list = workingProtocols(row);
  return (
    <span className="inline-flex flex-wrap items-center gap-1">
      {list.map((p) => (
        <Badge key={p} variant="outline" className="font-mono">
          {p.toUpperCase()}
        </Badge>
      ))}
      {row.tlsIntercepted && (
        <Badge variant="outline" className="border-[var(--status-amber)]/40 bg-[var(--status-amber-bg)] text-[var(--status-amber)]">
          <ShieldAlert aria-hidden />
          {t("tlsIntercepted")}
        </Badge>
      )}
    </span>
  );
}

export function LatencyCell({ row }: { row: Row }) {
  const t = useTranslations("Results.table");
  const p = displayedProtocol(row);
  return p ? <span className="tabular-nums">{t("ms", { ms: p.latencyMs })}</span> : <Dash />;
}

export function BlacklistsCell({ row, mode }: { row: Row; mode: Mode }) {
  if (row.blacklists) return <BlacklistPopover data={row.blacklists} />;
  if (mode === "light" || row.stage === "done") return <Dash />;
  return <Checking />;
}

export function ServicesCell({
  row,
  mode,
  names,
}: {
  row: Row;
  mode: Mode;
  names: Record<string, string>;
}) {
  if (row.services) return <ServicesPopover data={row.services} names={names} />;
  if (mode === "light" || row.stage === "done") return <Dash />;
  return <Checking />;
}

// ResultRow renders one table row from its cells, plus the details panel when expanded.
export function ResultRow({
  item,
  expanded,
  colSpan,
  names,
  children,
}: {
  item: Row;
  expanded: boolean;
  colSpan: number;
  names: Record<string, string>;
  children: React.ReactNode;
}) {
  return (
    <>
      <tr className="border-b align-middle hover:bg-muted/40">{children}</tr>
      {expanded && (
        <tr className="border-b bg-muted/30">
          <td colSpan={colSpan} className="p-3">
            <RowDetails row={item} names={names} />
          </td>
        </tr>
      )}
    </>
  );
}
