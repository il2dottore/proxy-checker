"use client";

import { useTranslations } from "next-intl";
import { cn } from "@/lib/utils";

type Props = {
  value: string;
  onChange: (v: string) => void;
  readOnly?: boolean;
  error?: string;
};

export function ProxyTextarea({ value, onChange, readOnly, error }: Props) {
  const t = useTranslations("Checker");
  return (
    <div className="relative">
      <textarea
        id="proxy-text"
        aria-label={t("pasteLabel")}
        aria-invalid={!!error}
        aria-describedby={error ? "proxy-text-error" : undefined}
        value={value}
        readOnly={readOnly}
        spellCheck={false}
        autoComplete="off"
        onChange={(e) => onChange(e.target.value)}
        className={cn(
          "h-56 w-full resize-y rounded-md border bg-background p-3 font-mono text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring",
          error && "border-destructive",
          readOnly && "opacity-70",
        )}
      />
      {value === "" && (
        <div aria-hidden className="pointer-events-none absolute inset-0 p-3 text-sm text-muted-foreground">
          <p className="mb-1 font-sans font-medium">{t("hintTitle")}</p>
          <pre className="font-mono text-xs leading-5 whitespace-pre-wrap">{t("hintFormats")}</pre>
        </div>
      )}
      {error && (
        <p id="proxy-text-error" role="alert" className="mt-1 text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
