import type { ResultRow } from "./types";

type Over = Partial<ResultRow>;

/** Builds a working row for tests; override any field. */
export function row(id: string, over: Over = {}): ResultRow {
  return {
    type: "result",
    id,
    run: 1,
    proxy: `1.2.3.${id.length}:8080`,
    stage: "done",
    alive: true,
    score: 4.3,
    protocols: {
      http: { ok: true, latencyMs: 100, exitIp: "9.9.9.9", error: null },
    },
    displayProtocol: "http",
    exitIpV4: "9.9.9.9",
    exitIpV6: null,
    ipv6Capable: false,
    tlsIntercepted: false,
    geo: {
      countryCode: "MX",
      country: "Mexico",
      region: "Jalisco",
      city: "Guadalajara",
      asn: 1,
      org: "o",
    },
    ipType: "residential",
    blacklists: { count: 0, lists: [], ip: "9.9.9.9", limitedData: false },
    services: {
      ok: 1,
      total: 2,
      items: [
        { code: "google", ok: true, latencyMs: 1, status: 200 },
        { code: "x", ok: false, latencyMs: 1, status: 403 },
      ],
    },
    scoreBreakdown: { type: 0.5, reputation: 2, services: 1.8 },
    ...over,
  };
}
