"use client";

import { Check, X } from "lucide-react";
import { useTranslations } from "next-intl";
import type { ResultRow } from "@/lib/results/types";
import { BlacklistsList } from "./BlacklistPopover";
import { PROTOCOL_ORDER } from "./format";
import { ServicesList } from "./ServicesPopover";

// RowDetails is the expanded area under a row: protocols, services and blacklists.
export function RowDetails({
  row,
  names,
}: {
  row: ResultRow;
  names: Record<string, string>;
}) {
  const t = useTranslations("Results");
  const none = t("details.noIp");
  const panel = "rounded-md border bg-card p-3 text-sm";
  return (
    <div className="grid gap-3 md:grid-cols-3">
      <section className={panel} aria-label={t("details.main")}>
        <h4 className="mb-2 font-semibold">{t("details.main")}</h4>
        <ul className="space-y-1">
          {PROTOCOL_ORDER.filter((p) => row.protocols[p]).map((p) => {
            const r = row.protocols[p];
            const name = p.toUpperCase();
            return (
              <li key={p} className="flex flex-wrap items-center gap-2">
                {r.ok ? (
                  <Check aria-hidden className="size-4 text-[var(--status-green)]" />
                ) : (
                  <X aria-hidden className="size-4 text-[var(--status-red)]" />
                )}
                <span>{t(r.ok ? "details.protocolOk" : "details.protocolFail", { name })}</span>
                {r.ok && <span className="tabular-nums">{t("table.ms", { ms: r.latencyMs })}</span>}
                {r.ok && r.httpVersion && <span>{t("details.http", { v: r.httpVersion })}</span>}
                {r.ok && r.socks4a && <span>{t("details.socks4a")}</span>}
              </li>
            );
          })}
        </ul>
        <p className="mt-2 break-all">{t("details.exitV4", { ip: row.exitIpV4 ?? none })}</p>
        <p className="break-all">{t("details.exitV6", { ip: row.exitIpV6 ?? none })}</p>
      </section>
      <section className={panel} aria-label={t("details.services")}>
        <h4 className="mb-2 font-semibold">{t("details.services")}</h4>
        {row.services ? (
          <>
            <p className="mb-2 tabular-nums">
              {t("details.subScore", { value: (row.scoreBreakdown?.services ?? 0).toFixed(1) })}
            </p>
            <ServicesList data={row.services} names={names} />
          </>
        ) : (
          <p>{t("table.checking")}</p>
        )}
      </section>
      <section className={panel} aria-label={t("details.blacklists")}>
        <h4 className="mb-2 font-semibold">{t("details.blacklists")}</h4>
        {row.blacklists ? (
          <>
            <p className="mb-2 tabular-nums">
              {t("details.subScore", { value: (row.scoreBreakdown?.reputation ?? 0).toFixed(1) })}
            </p>
            {row.blacklists.limitedData && <p className="mb-2">{t("table.limitedData")}</p>}
            <BlacklistsList data={row.blacklists} />
          </>
        ) : (
          <p>{t("table.checking")}</p>
        )}
      </section>
    </div>
  );
}
