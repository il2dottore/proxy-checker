"use client";

import { useTranslations } from "next-intl";
import { cn } from "@/lib/utils";

type Props = { value: string; onChange: (v: string) => void; readOnly?: boolean; error?: string };

export function UrlInput({ value, onChange, readOnly, error }: Props) {
  const t = useTranslations("Checker");
  return (
    <div>
      <input
        type="url"
        inputMode="url"
        aria-label={t("urlLabel")}
        aria-invalid={!!error}
        placeholder={t("urlPlaceholder")}
        value={value}
        readOnly={readOnly}
        onChange={(e) => onChange(e.target.value)}
        className={cn(
          "h-10 w-full rounded-md border bg-background px-3 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring",
          error && "border-destructive",
        )}
      />
      <p className="mt-1 text-sm text-muted-foreground">{t("urlHelp")}</p>
      {error && (
        <p role="alert" className="mt-1 text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
