"use client";

import { useTranslations } from "next-intl";
import { buttonVariants } from "@/components/ui/button";
import { Link } from "@/i18n/navigation";

// ExpiredState tells the visitor the 30-minute retention window has passed.
export function ExpiredState() {
  const t = useTranslations("Results.expired");
  return (
    <div className="mx-auto max-w-md space-y-4 py-12 text-center">
      <svg viewBox="0 0 120 120" role="img" aria-label={t("art")} className="mx-auto size-32 text-muted-foreground">
        <circle cx="60" cy="68" r="38" fill="none" stroke="currentColor" strokeWidth="6" strokeDasharray="10 8" />
        <rect x="50" y="12" width="20" height="10" rx="3" fill="currentColor" />
        <path d="M60 68V44M60 68l16 10" fill="none" stroke="currentColor" strokeWidth="6" strokeLinecap="round" />
        <path d="M96 24l8-8M104 32l8-4" fill="none" stroke="currentColor" strokeWidth="4" strokeLinecap="round" />
      </svg>
      <h1 className="text-2xl font-semibold">{t("title")}</h1>
      <p className="text-muted-foreground">{t("body")}</p>
      <Link href="/" className={buttonVariants()}>
        {t("cta")}
      </Link>
    </div>
  );
}
