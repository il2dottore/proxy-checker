"use client";

import { useTranslations } from "next-intl";
import { Checkbox } from "@/components/ui/checkbox";
import { Button } from "@/components/ui/button";
import { useServicesStore } from "@/stores/services";

type Props = { value: string[]; onChange: (v: string[]) => void; readOnly?: boolean; error?: string };

export function ServiceChips({ value, onChange, readOnly, error }: Props) {
  const t = useTranslations("Checker");
  const { services, status, load } = useServicesStore();

  if (status === "error") {
    return (
      <div role="alert" className="flex items-center gap-3 text-sm text-destructive">
        {t("servicesError")}
        <Button type="button" variant="outline" size="sm" onClick={() => void load()}>
          {t("servicesRetry")}
        </Button>
      </div>
    );
  }
  if (status !== "ready") return <p className="text-sm text-muted-foreground">{t("servicesLoading")}</p>;

  const toggle = (code: string, on: boolean) => {
    if (!on && value.length <= 1) return; // the last ticked service stays on
    onChange(on ? [...value, code] : value.filter((c) => c !== code));
  };

  return (
    <div>
      <ul className="flex flex-wrap gap-2">
        {services.map((s) => {
          const on = value.includes(s.code);
          return (
            <li key={s.code}>
              <label className="flex cursor-pointer items-center gap-2 rounded-full border px-3 py-1 text-sm has-[[data-state=checked]]:bg-muted">
                <Checkbox
                  checked={on}
                  disabled={readOnly || (on && value.length <= 1)}
                  onCheckedChange={(c) => toggle(s.code, c === true)}
                />
                {s.displayName}
              </label>
            </li>
          );
        })}
      </ul>
      {error && (
        <p role="alert" className="mt-1 text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
