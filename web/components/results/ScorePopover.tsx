"use client";

import { useTranslations } from "next-intl";
import { ScoreBadge } from "@/components/ScoreBadge";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Link } from "@/i18n/navigation";
import { displayedIpType, type ResultRow } from "@/lib/results/types";

const one = (n: number) => n.toFixed(1);

// ScorePopover opens the rating breakdown behind a score badge.
export function ScorePopover({ row }: { row: ResultRow }) {
  const t = useTranslations("Results");
  const b = row.scoreBreakdown;
  const type = displayedIpType(row);
  const final = row.score ?? (b ? b.type + b.reputation + b.services : 0);
  return (
    <Popover>
      <PopoverTrigger
        className="rounded-full focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
        aria-label={`${t("popover.scoreTitle")}: ${row.score === null ? "" : one(row.score)}`}
      >
        <ScoreBadge score={row.score} />
      </PopoverTrigger>
      <PopoverContent className="w-64 text-sm">
        <p className="mb-2 font-semibold">{t("popover.scoreTitle")}</p>
        {b && (
          <ul className="space-y-1 tabular-nums">
            <li>
              {t("popover.ipType", {
                value: one(b.type),
                type: t(`types.${type ?? "unknown"}`),
              })}
            </li>
            <li>
              {t("popover.blacklists", {
                value: one(b.reputation),
                n: row.blacklists?.count ?? 0,
              })}
            </li>
            <li>
              {t("popover.services", {
                value: one(b.services),
                k: row.services ? row.services.total - row.services.ok : 0,
              })}
            </li>
            <li className="border-t pt-1 font-semibold">
              {t("popover.final", { value: one(final) })}
            </li>
          </ul>
        )}
        <Link href="/rating" className="mt-3 inline-block text-primary underline-offset-4 hover:underline">
          {t("popover.howRated")}
        </Link>
      </PopoverContent>
    </Popover>
  );
}
