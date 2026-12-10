import { z } from "zod";
import { countLines } from "./preprocess";

export const MAX_FILE_BYTES = 5 * 1024 * 1024;
export const TIMEOUT_MIN = 5;
export const TIMEOUT_MAX = 60;
export const TIMEOUT_STEP = 5;
export const DEFAULT_TIMEOUT = 10;

export const settingsSchema = z
  .object({
    mode: z.enum(["light", "full", "custom"]),
    services: z.array(z.string()),
    timeoutSec: z
      .number()
      .int()
      .min(TIMEOUT_MIN)
      .max(TIMEOUT_MAX)
      .refine((n) => n % TIMEOUT_STEP === 0, "Timeout moves in steps of 5"),
    useHttp2: z.boolean(),
    publish: z.boolean(),
    locale: z.string().regex(/^[a-z]{2}(-[A-Z]{2})?$/),
  })
  .refine((s) => s.mode !== "custom" || s.services.length > 0, {
    message: "Pick at least one service",
    path: ["services"],
  });

export function isHttpUrl(v: string): boolean {
  try {
    const u = new URL(v);
    return u.protocol === "http:" || u.protocol === "https:";
  } catch {
    return false;
  }
}

// The form keeps the Full/Light choice plus the ticked services; the wire mode
// (full vs custom) is derived on submit.
export const checkerSchema = z
  .object({
    source: z.enum(["paste", "file", "url"]),
    text: z.string(),
    url: z.string(),
    file: z.custom<File>((v) => v === null || (typeof File !== "undefined" && v instanceof File)).nullable(),
    mode: z.enum(["light", "full", "custom"]),
    services: z.array(z.string()),
    timeoutSec: settingsSchema.shape.timeoutSec,
    useHttp2: z.boolean(),
    publish: z.boolean(),
    locale: z.string(),
  })
  .superRefine((v, ctx) => {
    if (v.source === "paste" && countLines(v.text) === 0) {
      ctx.addIssue({ code: "custom", path: ["text"], message: "emptyPaste" });
    }
    if (v.source === "url" && !isHttpUrl(v.url.trim())) {
      ctx.addIssue({ code: "custom", path: ["url"], message: v.url.trim() === "" ? "emptyUrl" : "badUrl" });
    }
    if (v.source === "file") {
      if (!v.file) ctx.addIssue({ code: "custom", path: ["file"], message: "emptyFile" });
      else if (v.file.size > MAX_FILE_BYTES) ctx.addIssue({ code: "custom", path: ["file"], message: "fileTooBig" });
    }
    if (v.mode !== "light" && v.services.length === 0) {
      ctx.addIssue({ code: "custom", path: ["services"], message: "noServices" });
    }
  });

export type CheckerValues = z.infer<typeof checkerSchema>;
