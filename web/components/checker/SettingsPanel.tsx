"use client";

import { ChevronDown, CircleHelp } from "lucide-react";
import { Controller, useFormContext, useWatch } from "react-hook-form";
import { useTranslations } from "next-intl";
import { Checkbox } from "@/components/ui/checkbox";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { TIMEOUT_MAX, TIMEOUT_MIN, TIMEOUT_STEP, type CheckerValues } from "@/lib/checker/schema";
import { useServicesStore } from "@/stores/services";
import { ServiceChips } from "./ServiceChips";

function Help({ text }: { text: string }) {
  const t = useTranslations("Checker");
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button type="button" aria-label={`${t("help")} ${text}`} className="text-muted-foreground">
          <CircleHelp className="size-4" aria-hidden />
        </button>
      </TooltipTrigger>
      <TooltipContent className="max-w-64">{text}</TooltipContent>
    </Tooltip>
  );
}

const timeouts = Array.from({ length: (TIMEOUT_MAX - TIMEOUT_MIN) / TIMEOUT_STEP + 1 }, (_, i) => TIMEOUT_MIN + i * TIMEOUT_STEP);

export function SettingsPanel({ readOnly, errorText }: { readOnly: boolean; errorText: (m?: string) => string | undefined }) {
  const t = useTranslations("Checker");
  const { control, formState } = useFormContext<CheckerValues>();
  const servicesStatus = useServicesStore((st) => st.status);
  const mode = useWatch({ control, name: "mode" });

  return (
    <div className="space-y-4">
      <div className="flex items-center gap-2">
        <Controller
          control={control}
          name="publish"
          render={({ field }) => (
            <label className="flex items-center gap-2 text-sm">
              <Checkbox checked={field.value} disabled={readOnly} onCheckedChange={(c) => field.onChange(c === true)} />
              {t("publish")}
            </label>
          )}
        />
        <Help text={t("publishHelp")} />
      </div>

      <div className="flex flex-wrap items-end gap-4">
        <div>
          <div className="mb-1 flex items-center gap-1 text-sm font-medium">
            <span id="type-label">{t("type")}</span>
            <Help text={t("typeHelp")} />
          </div>
          <Controller
            control={control}
            name="mode"
            render={({ field }) => (
              <Select value={field.value === "light" ? "light" : "full"} onValueChange={field.onChange} disabled={readOnly}>
                <SelectTrigger aria-labelledby="type-label" className="w-72">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="full">
                    <span className="flex flex-col">
                      <span className="font-medium">{t("typeFull")}</span>
                      <span className="text-xs text-muted-foreground">{t("typeFullDesc")}</span>
                    </span>
                  </SelectItem>
                  <SelectItem value="light">
                    <span className="flex flex-col">
                      <span className="font-medium">{t("typeLight")}</span>
                      <span className="text-xs text-muted-foreground">{t("typeLightDesc")}</span>
                    </span>
                  </SelectItem>
                </SelectContent>
              </Select>
            )}
          />
        </div>

        <div>
          <div className="mb-1 flex items-center gap-1 text-sm font-medium">
            <span id="timeout-label">{t("timeout")}</span>
            <Help text={t("timeoutHelp")} />
          </div>
          <Controller
            control={control}
            name="timeoutSec"
            render={({ field }) => (
              <Select value={String(field.value)} onValueChange={(v) => field.onChange(Number(v))} disabled={readOnly}>
                <SelectTrigger aria-labelledby="timeout-label" className="w-28">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {timeouts.map((n) => (
                    <SelectItem key={n} value={String(n)}>
                      {t("timeoutOption", { sec: n })}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>

        <div className="flex items-center gap-2 pb-2">
          <Controller
            control={control}
            name="useHttp2"
            render={({ field }) => (
              <label className="flex items-center gap-2 text-sm">
                <Checkbox checked={field.value} disabled={readOnly} onCheckedChange={(c) => field.onChange(c === true)} />
                {t("http2")}
              </label>
            )}
          />
          <Help text={t("http2Help")} />
        </div>
      </div>

      {mode !== "light" && (
        <Collapsible>
          <div className="flex items-center gap-1">
            <CollapsibleTrigger className="group flex items-center gap-1 text-sm font-medium">
              <ChevronDown className="size-4 transition-transform group-data-[state=open]:rotate-180" aria-hidden />
              {t("advanced")}
            </CollapsibleTrigger>
            <Help text={t("advancedHelp")} />
          </div>
          {formState.errors.services && (
            <p role="alert" className="mt-1 text-sm text-destructive">
              {servicesStatus === "ready" ? errorText(formState.errors.services.message) : t("servicesUnavailable")}
            </p>
          )}
          <CollapsibleContent className="pt-3">
            <Controller
              control={control}
              name="services"
              render={({ field }) => (
                <ServiceChips
                  value={field.value}
                  onChange={field.onChange}
                  readOnly={readOnly}
                />
              )}
            />
          </CollapsibleContent>
        </Collapsible>
      )}
    </div>
  );
}
