"use client";

import { ChevronDown } from "lucide-react";
import { useTranslations } from "next-intl";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { PROTOCOL_ORDER } from "./format";
import { TlsInterceptedBadge } from "./TlsInterceptedBadge";
import { Trunc } from "./Trunc";
import { CopyButton } from "./CopyButton";
import type { ResultRow } from "@/lib/results/types";

// DeadGroup lists the proxies that failed, with the error for each protocol tried.
export function DeadGroup({ rows }: { rows: ResultRow[] }) {
  const t = useTranslations("Results.dead");
  if (rows.length === 0) return null;
  return (
    <Collapsible className="rounded-md border border-[var(--status-red)]/30 bg-[var(--status-red-bg)]/40">
      <CollapsibleTrigger className="group flex w-full items-center gap-2 px-3 py-2 text-left text-sm font-medium text-[var(--status-red)]">
        <ChevronDown aria-hidden className="size-4 transition-transform group-data-[state=open]:rotate-180" />
        {t("heading", { count: rows.length })}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ul className="divide-y border-t text-sm">
          {rows.map((r) => (
            <li key={r.id} className="px-3 py-2">
              <div className="flex items-center gap-1 font-mono text-xs">
                <span className="size-2 rounded-full bg-[var(--status-red)]" aria-hidden />
                <Trunc value={r.proxy} className="max-w-[28ch]" />
                <CopyButton value={r.proxy} what={r.proxy} />
                {r.tlsIntercepted && <TlsInterceptedBadge />}
              </div>
              <ul className="mt-1 space-y-0.5 pl-3 text-muted-foreground">
                {PROTOCOL_ORDER.filter((p) => r.protocols[p]).map((p) => (
                  <li key={p}>
                    {t("protocolError", {
                      protocol: p.toUpperCase(),
                      error: r.protocols[p].error?.text ?? t("noError"),
                    })}
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  );
}
