"use client";

import { useTranslations } from "next-intl";
import { buttonVariants } from "@/components/ui/button";
import { Link } from "@/i18n/navigation";

// NotFoundState is shown for a check id the server has never seen.
export function NotFoundState() {
  const t = useTranslations("Results.notFound");
  return (
    <div className="mx-auto max-w-md space-y-4 py-12 text-center">
      <svg viewBox="0 0 120 120" role="img" aria-label={t("art")} className="mx-auto size-32 text-muted-foreground">
        <rect x="18" y="14" width="64" height="84" rx="6" fill="none" stroke="currentColor" strokeWidth="6" />
        <circle cx="74" cy="72" r="20" className="fill-background" stroke="currentColor" strokeWidth="6" />
        <path d="M89 87l16 16" stroke="currentColor" strokeWidth="8" strokeLinecap="round" />
        <path d="M66 64l16 16M82 64L66 80" stroke="currentColor" strokeWidth="4" strokeLinecap="round" />
      </svg>
      <h1 className="text-2xl font-semibold">{t("title")}</h1>
      <p className="text-muted-foreground">{t("body")}</p>
      <Link href="/" className={buttonVariants()}>
        {t("cta")}
      </Link>
    </div>
  );
}
