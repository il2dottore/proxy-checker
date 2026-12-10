import type { ResultRow } from "@/lib/results/types";

/** Regional-indicator flag for an ISO 3166 alpha-2 code, or "" when the code is malformed. */
export function flagEmoji(code: string): string {
  if (!/^[A-Za-z]{2}$/.test(code)) return "";
  return [...code.toUpperCase()]
    .map((c) => String.fromCodePoint(0x1f1e6 + c.charCodeAt(0) - 65))
    .join("");
}

/** The exit address a row is presented with. */
export function exitIp(row: ResultRow): string | null {
  return row.exitIpV4 ?? row.exitIpV6;
}

export const PROTOCOL_ORDER = ["http", "https", "socks4", "socks5"] as const;

/** Protocols that connected, in display order. */
export function workingProtocols(row: ResultRow): string[] {
  return PROTOCOL_ORDER.filter((p) => row.protocols[p]?.ok);
}

export type Tone = "green" | "amber" | "red" | "none";

export function blacklistTone(count: number): Tone {
  if (count === 0) return "green";
  return count < 5 ? "amber" : "red";
}

export function servicesTone(ok: number, total: number): Tone {
  if (total > 0 && ok === total) return "green";
  return ok === 0 ? "red" : "amber";
}
