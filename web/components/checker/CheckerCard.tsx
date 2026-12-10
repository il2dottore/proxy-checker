"use client";

import { useEffect, useRef } from "react";
import { Loader2 } from "lucide-react";
import { Controller, FormProvider, useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTranslations } from "next-intl";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useRouter } from "@/i18n/navigation";
import { countLines, preprocessPaste } from "@/lib/checker/preprocess";
import { checkerSchema, DEFAULT_TIMEOUT, type CheckerValues } from "@/lib/checker/schema";
import {
  submitFile,
  submitPaste,
  submitUrl,
  successText,
  type Settings,
  type SubmitOutcome,
} from "@/lib/checker/submit";
import { useServicesStore } from "@/stores/services";
import { useUploadStore } from "@/stores/upload";
import { FileDropzone } from "./FileDropzone";
import { ProxyTextarea } from "./ProxyTextarea";
import { SettingsPanel } from "./SettingsPanel";
import { UrlInput } from "./UrlInput";

export function CheckerCard() {
  const t = useTranslations("Checker");
  const locale = useLocale();
  const router = useRouter();
  const { phase, progress, begin, setProgress, finish } = useUploadStore();
  const { services, status: servicesStatus, load } = useServicesStore();
  const submitting = phase === "submitting";
  const seeded = useRef(false);

  const form = useForm<CheckerValues>({
    resolver: zodResolver(checkerSchema),
    defaultValues: {
      source: "paste",
      text: "",
      url: "",
      file: null,
      mode: "full",
      services: [],
      timeoutSec: DEFAULT_TIMEOUT,
      useHttp2: false,
      publish: false,
      locale,
    },
  });
  const { control, setValue, handleSubmit, formState } = form;
  const source = useWatch({ control, name: "source" });
  const text = useWatch({ control, name: "text" });
  const count = countLines(text);

  useEffect(() => {
    void load();
  }, [load]);

  // Every service starts ticked once the list arrives.
  useEffect(() => {
    if (servicesStatus === "ready" && !seeded.current) {
      seeded.current = true;
      setValue("services", services.map((s) => s.code));
    }
  }, [servicesStatus, services, setValue]);

  const errorText = (m?: string) => (m ? t(`errors.${m}` as "errors.emptyPaste") : undefined);

  const onSubmit = handleSubmit(async (v) => {
    begin();
    try {
      const mode = v.mode === "light" ? "light" : v.services.length < services.length ? "custom" : "full";
      const s: Settings = {
        mode,
        services: v.services,
        timeoutSec: v.timeoutSec,
        useHttp2: v.useHttp2,
        publish: v.publish,
        locale: v.locale,
      };
      let out: SubmitOutcome;
      if (v.source === "paste") {
        const { lines, dropped } = preprocessPaste(v.text);
        out = await submitPaste(lines, s);
        if (out.ok) out = { ...out, total: out.total + dropped };
      } else if (v.source === "file") {
        out = await submitFile(v.file as File, s, setProgress);
      } else {
        out = await submitUrl(v.url.trim(), s);
      }
      if (!out.ok) {
        toast.error(out.toast);
        if (out.checkId) {
          setValue("text", "");
          router.push(`/results/${out.checkId}`);
        }
        return;
      }
      toast.success(successText(out));
      setValue("text", "");
      setValue("url", "");
      setValue("file", null);
      router.push(`/results/${out.checkId}`);
    } finally {
      finish();
    }
  });

  return (
    <FormProvider {...form}>
      <form onSubmit={onSubmit} noValidate className="rounded-xl border bg-card p-5 shadow-sm">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-lg font-semibold">{t("title", { count })}</h2>
          <Tabs value={source} onValueChange={(v) => setValue("source", v as CheckerValues["source"])}>
            <TabsList aria-label={t("sourceLabel")}>
              <TabsTrigger value="paste" disabled={submitting}>
                {t("tabs.paste")}
              </TabsTrigger>
              <TabsTrigger value="file" disabled={submitting}>
                {t("tabs.file")}
              </TabsTrigger>
              <TabsTrigger value="url" disabled={submitting}>
                {t("tabs.url")}
              </TabsTrigger>
            </TabsList>
          </Tabs>
        </div>

        {source === "paste" && (
          <Controller
            control={control}
            name="text"
            render={({ field }) => (
              <ProxyTextarea
                value={field.value}
                onChange={field.onChange}
                readOnly={submitting}
                error={errorText(formState.errors.text?.message)}
              />
            )}
          />
        )}
        {source === "file" && (
          <Controller
            control={control}
            name="file"
            render={({ field }) => (
              <FileDropzone
                file={field.value}
                onFile={(f) => {
                  field.onChange(f);
                  void form.trigger("file");
                }}
                progress={progress}
                readOnly={submitting}
                error={errorText(formState.errors.file?.message)}
              />
            )}
          />
        )}
        {source === "url" && (
          <Controller
            control={control}
            name="url"
            render={({ field }) => (
              <UrlInput
                value={field.value}
                onChange={field.onChange}
                readOnly={submitting}
                error={errorText(formState.errors.url?.message)}
              />
            )}
          />
        )}

        <div className="mt-5">
          <SettingsPanel readOnly={submitting} errorText={errorText} />
        </div>

        <Button type="submit" size="lg" className="mt-5" disabled={submitting} aria-busy={submitting}>
          {submitting && <Loader2 className="animate-spin" aria-hidden />}
          {submitting ? t("starting") : t("start")}
        </Button>
      </form>
    </FormProvider>
  );
}
