"use client";

import { Check, X } from "lucide-react";
import { useTranslations } from "next-intl";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import type { ResultRow } from "@/lib/results/types";
import { CountBadge } from "./CountBadge";
import { servicesTone } from "./format";

type Services = NonNullable<ResultRow["services"]>;

// ServicesList names each probed service and whether it answered.
export function ServicesList({
  data,
  names,
}: {
  data: Services;
  names: Record<string, string>;
}) {
  const t = useTranslations("Results");
  if (data.items.length === 0) return <p>{t("popover.noServices")}</p>;
  return (
    <ul className="space-y-1">
      {data.items.map((s) => (
        <li key={s.code} className="flex items-center gap-2">
          {s.ok ? (
            <Check aria-hidden className="size-4 text-[var(--status-green)]" />
          ) : (
            <X aria-hidden className="size-4 text-[var(--status-red)]" />
          )}
          <span>
            {t("details.serviceLine", {
              name: names[s.code] ?? s.code,
              status: s.ok ? t("popover.works") : t("popover.blocked"),
            })}
          </span>
        </li>
      ))}
    </ul>
  );
}

// ServicesPopover shows "ok / total" as a badge and the per-service outcome on click.
export function ServicesPopover({
  data,
  names,
}: {
  data: Services;
  names: Record<string, string>;
}) {
  const t = useTranslations("Results");
  return (
    <Popover>
      <PopoverTrigger
        className="rounded-full focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
        aria-label={t("badge.servicesAria", { ok: data.ok, total: data.total })}
      >
        <CountBadge tone={servicesTone(data.ok, data.total)}>
          {t("badge.servicesText", { ok: data.ok, total: data.total })}
        </CountBadge>
      </PopoverTrigger>
      <PopoverContent className="w-72 text-sm">
        <p className="mb-2 font-semibold">{t("popover.servicesTitle")}</p>
        <ServicesList data={data} names={names} />
      </PopoverContent>
    </Popover>
  );
}
