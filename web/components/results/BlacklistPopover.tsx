"use client";

import { useTranslations } from "next-intl";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import type { ResultRow } from "@/lib/results/types";
import { CountBadge } from "./CountBadge";
import { blacklistTone } from "./format";

type Blacklists = NonNullable<ResultRow["blacklists"]>;

// BlacklistsList groups the hit lists by category; shared by the popover and the row details.
export function BlacklistsList({ data }: { data: Blacklists }) {
  const t = useTranslations("Results");
  if (data.count === 0) return <p>{t("popover.notListed")}</p>;
  const groups = new Map<string, string[]>();
  for (const l of data.lists) groups.set(l.category, [...(groups.get(l.category) ?? []), l.name]);
  return (
    <div className="space-y-2">
      {[...groups].map(([category, names]) => (
        <div key={category}>
          <p className="font-medium">{t(`category.${category}`)}</p>
          <ul className="list-disc pl-5">
            {names.map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  );
}

// BlacklistPopover shows the hit count as a badge and the lists behind it on click.
export function BlacklistPopover({ data }: { data: Blacklists }) {
  const t = useTranslations("Results");
  return (
    <Popover>
      <PopoverTrigger
        className="rounded-full focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
        aria-label={t("badge.blacklistsAria", { n: data.count })}
      >
        <CountBadge tone={blacklistTone(data.count)}>{data.count}</CountBadge>
      </PopoverTrigger>
      <PopoverContent className="w-72 text-sm">
        <p className="mb-2 font-semibold">{t("popover.blacklistsTitle")}</p>
        <p className="mb-2 text-muted-foreground">{t("popover.blacklistIp", { ip: data.ip })}</p>
        {data.limitedData && (
          <p className="mb-2 rounded-md bg-[var(--status-amber-bg)] p-2 text-[var(--status-amber)]">
            {t("table.limitedData")}
          </p>
        )}
        <BlacklistsList data={data} />
      </PopoverContent>
    </Popover>
  );
}
