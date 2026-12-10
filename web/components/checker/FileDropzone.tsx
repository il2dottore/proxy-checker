"use client";

import { useDropzone } from "react-dropzone";
import { useTranslations } from "next-intl";
import { cn } from "@/lib/utils";

type Props = {
  file: File | null;
  onFile: (f: File | null) => void;
  progress: number | null;
  readOnly?: boolean;
  error?: string;
};

export function FileDropzone({ file, onFile, progress, readOnly, error }: Props) {
  const t = useTranslations("Checker");
  const { getRootProps, getInputProps, isDragActive, open } = useDropzone({
    multiple: false,
    noClick: true,
    noKeyboard: true,
    disabled: readOnly,
    onDrop: (accepted) => onFile(accepted[0] ?? null),
  });

  return (
    <div>
      <div
        {...getRootProps()}
        className={cn(
          "flex h-56 flex-col items-center justify-center gap-2 rounded-md border-2 border-dashed p-4 text-center text-sm",
          isDragActive && "border-primary bg-muted",
          error && "border-destructive",
        )}
      >
        <input {...getInputProps({ "aria-label": t("dropSelect") })} />
        <p>
          {isDragActive ? (
            t("dropActive")
          ) : (
            <>
              {t("dropPrompt")}{" "}
              <button type="button" onClick={open} disabled={readOnly} className="font-medium underline underline-offset-2">
                {t("dropSelect")}
              </button>
            </>
          )}
        </p>
        <p className="text-muted-foreground">{t("dropLimit")}</p>
        {file && <p className="font-medium">{t("fileChosen", { name: file.name })}</p>}
        {progress !== null && (
          <div className="w-full max-w-xs">
            <div
              role="progressbar"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={progress}
              className="h-2 overflow-hidden rounded bg-muted"
            >
              <div className="h-full bg-primary transition-[width]" style={{ width: `${progress}%` }} />
            </div>
            <p className="mt-1 text-xs">{t("uploading", { pct: progress })}</p>
          </div>
        )}
      </div>
      {error && (
        <p role="alert" className="mt-1 text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
