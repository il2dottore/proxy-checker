"use client";

import { ShieldAlert } from "lucide-react";
import { useTranslations } from "next-intl";
import { Badge } from "@/components/ui/badge";

// TlsInterceptedBadge warns that the proxy re-signs HTTPS traffic.
export function TlsInterceptedBadge() {
  const t = useTranslations("Results.table");
  return (
    <Badge variant="outline" className="border-[var(--status-amber)]/40 bg-[var(--status-amber-bg)] text-[var(--status-amber)]">
      <ShieldAlert aria-hidden />
      {t("tlsIntercepted")}
    </Badge>
  );
}
