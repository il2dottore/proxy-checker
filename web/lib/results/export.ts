import { displayedGeo, displayedProtocol, type ResultRow } from "./types";

const CSV_HEADER =
  "proxy,exitIp,country,city,ipType,protocols,latencyMs,score,blacklists,servicesOk,servicesTotal";

/** One host:port per line; the proxy field already brackets IPv6 hosts. */
export function toTxt(rows: ResultRow[]): string {
  return rows.map((r) => r.proxy).join("\n");
}

function cell(v: string | number | null | undefined): string {
  if (v === null || v === undefined) return "";
  const s = String(v);
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

export function toCsv(rows: ResultRow[]): string {
  const lines = rows.map((r) => {
    const geo = displayedGeo(r);
    const working = Object.entries(r.protocols)
      .filter(([, p]) => p.ok)
      .map(([name]) => name)
      .join(" ");
    return [
      r.proxy,
      r.exitIpV4 ?? r.exitIpV6,
      geo?.countryCode,
      geo?.city,
      r.ipType,
      working,
      displayedProtocol(r)?.latencyMs,
      r.score,
      r.blacklists?.count,
      r.services?.ok,
      r.services?.total,
    ]
      .map(cell)
      .join(",");
  });
  return [CSV_HEADER, ...lines].join("\n");
}

export function toJson(rows: ResultRow[]): string {
  return JSON.stringify(rows, null, 2);
}
