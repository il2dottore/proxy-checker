"use client";

import { useTranslations } from "next-intl";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { toCsv, toJson, toTxt } from "@/lib/results/export";
import type { ResultRow } from "@/lib/results/types";

const FORMATS = [
  { ext: "txt", mime: "text/plain", build: toTxt },
  { ext: "csv", mime: "text/csv", build: toCsv },
  { ext: "json", mime: "application/json", build: toJson },
] as const;

function download(name: string, mime: string, body: string) {
  const url = URL.createObjectURL(new Blob([body], { type: `${mime};charset=utf-8` }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  URL.revokeObjectURL(url);
}

// TxtList numbers the working proxies and offers them as a copy and as downloads.
export function TxtList({ rows }: { rows: ResultRow[] }) {
  const t = useTranslations("Results");
  async function copyAll() {
    try {
      await navigator.clipboard.writeText(toTxt(rows));
      toast.success(t("txt.copied"));
    } catch {
      toast.error(t("txt.copyFailed"));
    }
  }
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        <Button type="button" size="sm" onClick={copyAll} disabled={rows.length === 0}>
          {t("txt.copyAll")}
        </Button>
        {FORMATS.map((f) => (
          <Button
            key={f.ext}
            type="button"
            size="sm"
            variant="outline"
            disabled={rows.length === 0}
            onClick={() => download(`proxies.${f.ext}`, f.mime, f.build(rows))}
          >
            {t("txt.download")} .{f.ext}
          </Button>
        ))}
      </div>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("txt.empty")}</p>
      ) : (
        <ol
          aria-label={t("txt.label")}
          className="max-h-96 overflow-auto rounded-md border bg-muted/30 p-3 font-mono text-xs"
        >
          {rows.map((r, i) => (
            <li key={r.id} className="flex gap-3">
              <span aria-hidden className="w-10 shrink-0 text-right text-muted-foreground tabular-nums">
                {i + 1}
              </span>
              <span className="break-all">{r.proxy}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}
