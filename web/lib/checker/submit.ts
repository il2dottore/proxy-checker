import { v7 } from "uuid";
import { api } from "@/lib/api/client";
import type { components } from "@/lib/api/schema";
import { MAX_FILE_BYTES } from "./schema";
import { chunk } from "./preprocess";

export type Settings = {
  mode: "light" | "full" | "custom";
  services: string[];
  timeoutSec: number;
  useHttp2: boolean;
  publish: boolean;
  locale: string;
};

export type SubmitOutcome =
  | { ok: true; checkId: string; accepted: number; total: number; invalid: number }
  // checkId is set when the check was still started, so the caller can show its results.
  | { ok: false; toast: string; checkId?: string };

// ApiResult is a transport-neutral response; status 0 means the request never
// got an answer (network error).
export type Problem = { type?: string; detail?: string };
export type ApiResult = { status: number; data?: unknown; problem?: Problem };

type CreateBody = components["schemas"]["CreateCheckRequest"];

export type PostReq =
  | { kind: "create"; id: string; body: CreateBody }
  | { kind: "add"; id: string; body: { proxies: string[] } }
  | { kind: "start"; id: string };
export type PostFn = (req: PostReq) => Promise<ApiResult>;

export const TOAST = {
  noValid: "No valid proxies found",
  rateLimited: "Too many requests",
  unavailable: "The checking service is temporarily unavailable",
  invalidContent: "URL returned invalid content (HTML/JSON instead of proxy list)",
  fetchFailed: "Could not fetch the URL",
  tooLarge: "The list is too large to send",
  fileTooBig: "The file is larger than 5 MB",
  generic: "Something went wrong. Please try again.",
} as const;

const ADD_CONCURRENCY = 4;

function slug(p?: Problem): string {
  return p?.type?.replace("urn:proxyprobe:problem:", "") ?? "";
}

function asResult(status: number, body: unknown): ApiResult {
  if (status >= 200 && status < 300) return { status, data: body };
  const p = (body && typeof body === "object" ? body : {}) as Problem;
  return { status, problem: { type: p.type, detail: p.detail } };
}

// defaultPost sends each request through the typed API client and folds
// network failures into status 0.
export const defaultPost: PostFn = async (req) => {
  try {
    const params = { path: { checkId: req.id } };
    if (req.kind === "create") {
      const r = await api.POST("/checks/{checkId}", { params, body: req.body });
      return asResult(r.response.status, r.data ?? r.error);
    }
    if (req.kind === "add") {
      const r = await api.POST("/checks/{checkId}/proxies", { params, body: req.body });
      return asResult(r.response.status, r.data ?? r.error);
    }
    const r = await api.POST("/checks/{checkId}/start", { params });
    return asResult(r.response.status, r.data ?? r.error);
  } catch {
    return { status: 0 };
  }
};

// toastFor turns a failed response into the fixed user-facing text.
export function toastFor(res: ApiResult): string {
  const s = slug(res.problem);
  if (res.status === 429) return TOAST.rateLimited;
  if (res.status === 503) return TOAST.unavailable;
  if (res.status === 413) return TOAST.tooLarge;
  if (res.status === 422) {
    if (s === "invalid-content") return res.problem?.detail || TOAST.invalidContent;
    if (s === "fetch-failed") return res.problem?.detail || TOAST.fetchFailed;
    return TOAST.noValid;
  }
  return TOAST.generic;
}

export function successText(o: { accepted: number; total: number; invalid: number }): string {
  const base = `Sent ${o.accepted} of ${o.total} proxies for checking (max 30,000 per check)`;
  return o.invalid > 0 ? `${base} + ${o.invalid} lines were not valid proxies` : base;
}

const transient = (r: ApiResult) => r.status === 0 || r.status >= 500;

// withRetry repeats a request once after a network error or a 5xx.
async function withRetry(post: PostFn, req: PostReq): Promise<{ res: ApiResult; retried: boolean }> {
  const first = await post(req);
  if (!transient(first)) return { res: first, retried: false };
  return { res: await post(req), retried: true };
}

function settingsBody(s: Settings) {
  return {
    mode: s.mode,
    ...(s.mode === "custom" ? { services: s.services } : {}),
    timeoutSec: s.timeoutSec,
    useHttp2: s.useHttp2,
    publish: s.publish,
    locale: s.locale,
  };
}

type Counts = { accepted?: number; invalidCount?: number };
const counts = (r: ApiResult) => (r.data ?? {}) as Counts;

export async function submitPaste(
  lines: string[],
  s: Settings,
  deps: { post?: PostFn; newId?: () => string } = {},
): Promise<SubmitOutcome> {
  const post = deps.post ?? defaultPost;
  const id = (deps.newId ?? v7)();
  const chunks = chunk(lines);
  const multi = chunks.length > 1;
  const total = lines.length;

  const created = await withRetry(post, {
    kind: "create",
    id,
    body: { ...settingsBody(s), proxies: chunks[0] ?? [], start: !multi },
  });

  let accepted = 0;
  let invalid = 0;
  if (created.res.status === 409 && created.retried) {
    // The first attempt reached the server. A single-chunk check may not have
    // started, and its counters are unknown, so assume every line was accepted.
    accepted = chunks[0]?.length ?? 0;
    if (!multi) {
      const started = await withRetry(post, { kind: "start", id });
      if (started.res.status !== 200) return { ok: false, toast: toastFor(started.res) };
    }
  } else if (created.res.status !== 201) {
    return { ok: false, toast: toastFor(created.res) };
  } else {
    accepted = counts(created.res).accepted ?? 0;
    invalid = counts(created.res).invalidCount ?? 0;
  }

  if (multi) {
    const rest = chunks.slice(1);
    let next = 0;
    let rateLimited = false;
    const worker = async () => {
      while (next < rest.length) {
        const part = rest[next++];
        const { res } = await withRetry(post, { kind: "add", id, body: { proxies: part } });
        if (res.status === 200 || res.status === 201) {
          accepted += counts(res).accepted ?? 0;
          invalid += counts(res).invalidCount ?? 0;
        } else {
          if (res.status === 429) rateLimited = true;
          invalid += part.length;
        }
      }
    };
    await Promise.all(Array.from({ length: Math.min(ADD_CONCURRENCY, rest.length) }, worker));

    // Chunks already stored are still started, so a rate-limited add does not strand them.
    const started = await withRetry(post, { kind: "start", id });
    if (rateLimited) {
      return { ok: false, toast: TOAST.rateLimited, ...(started.res.status === 200 ? { checkId: id } : {}) };
    }
    if (started.res.status !== 200) return { ok: false, toast: toastFor(started.res) };
  }

  return { ok: true, checkId: id, accepted, total, invalid };
}

function outcomeFromCreate(id: string, res: ApiResult): SubmitOutcome {
  if (res.status !== 201) return { ok: false, toast: toastFor(res) };
  const c = counts(res);
  const accepted = c.accepted ?? 0;
  const invalid = c.invalidCount ?? 0;
  const skipped = ((res.data ?? {}) as { skipped?: number }).skipped ?? 0;
  return { ok: true, checkId: id, accepted, total: accepted + invalid + skipped, invalid };
}

export async function submitUrl(
  url: string,
  s: Settings,
  deps: { post?: PostFn; newId?: () => string } = {},
): Promise<SubmitOutcome> {
  const id = (deps.newId ?? v7)();
  const res = await (deps.post ?? defaultPost)({
    kind: "create",
    id,
    body: { ...settingsBody(s), sourceUrl: url, start: true },
  });
  return outcomeFromCreate(id, res);
}

// buildFileForm lays out the multipart fields of a file create.
export function buildFileForm(file: File, s: Settings): FormData {
  const form = new FormData();
  form.append("file", file);
  const body = settingsBody(s);
  form.append("mode", body.mode);
  for (const svc of body.services ?? []) form.append("services", svc);
  form.append("timeoutSec", String(body.timeoutSec));
  form.append("useHttp2", String(body.useHttp2));
  form.append("publish", String(body.publish));
  form.append("locale", body.locale);
  return form;
}

// fileOutcome maps an upload response to an outcome; a non-JSON body counts as an empty problem.
export function fileOutcome(id: string, status: number, responseText: string): SubmitOutcome {
  let parsed: unknown = null;
  try {
    parsed = JSON.parse(responseText);
  } catch {
    // keep null
  }
  return outcomeFromCreate(id, asResult(status, parsed));
}

// submitFile uploads the file as multipart through XHR so progress is reported.
export function submitFile(file: File, s: Settings, onProgress: (pct: number) => void): Promise<SubmitOutcome> {
  if (file.size > MAX_FILE_BYTES) return Promise.resolve({ ok: false, toast: TOAST.fileTooBig });
  const id = v7();
  const form = buildFileForm(file, s);

  return new Promise((resolve) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", `/api/v1/checks/${id}/file`);
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(Math.round((e.loaded / e.total) * 100));
    };
    xhr.onerror = () => resolve({ ok: false, toast: TOAST.generic });
    xhr.onload = () => resolve(fileOutcome(id, xhr.status, xhr.responseText));
    xhr.send(form);
  });
}
