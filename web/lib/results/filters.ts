import {
  displayedGeo,
  displayedIpType,
  type ResultRow,
} from "./types";

export type Filters = {
  type: string[];
  country: string[];
  protocol: string[];
  service: string[];
  score: number[];
};

export const emptyFilters = (): Filters => ({
  type: [],
  country: [],
  protocol: [],
  service: [],
  score: [],
});

// Bucket 5 is exactly 5.0; buckets 1 to 4 span n to n + 0.9. Scores below 1.0
// and null fall in no bucket.
function inBucket(score: number | null, bucket: number): boolean {
  if (score === null) return false;
  if (bucket === 5) return score === 5;
  return score >= bucket && score <= bucket + 0.9;
}

/** Filters online rows: any selected protocol, every selected service. */
export function applyFilters(rows: ResultRow[], f: Filters): ResultRow[] {
  return rows.filter((r) => {
    if (!r.alive) return false;
    if (f.type.length) {
      const t = displayedIpType(r);
      if (!t || !f.type.includes(t)) return false;
    }
    if (f.country.length) {
      const c = displayedGeo(r)?.countryCode;
      if (!c || !f.country.includes(c)) return false;
    }
    if (f.protocol.length && !f.protocol.some((p) => r.protocols[p]?.ok)) {
      return false;
    }
    if (f.service.length) {
      const ok = new Set(
        (r.services?.items ?? []).filter((s) => s.ok).map((s) => s.code),
      );
      if (!f.service.every((s) => ok.has(s))) return false;
    }
    if (f.score.length && !f.score.some((b) => inBucket(r.score, b))) {
      return false;
    }
    return true;
  });
}

/** Counts per type, per country (descending) and per working service. */
export function facetCounts(rows: ResultRow[]): {
  type: Record<string, number>;
  country: [string, number][];
  service: Record<string, number>;
} {
  const type: Record<string, number> = {};
  const country = new Map<string, number>();
  const service: Record<string, number> = {};
  for (const r of rows) {
    if (!r.alive) continue;
    const t = displayedIpType(r);
    if (t) type[t] = (type[t] ?? 0) + 1;
    const c = displayedGeo(r)?.countryCode;
    if (c) country.set(c, (country.get(c) ?? 0) + 1);
    for (const s of r.services?.items ?? []) {
      if (s.ok) service[s.code] = (service[s.code] ?? 0) + 1;
    }
  }
  const sorted = [...country].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
  return { type, country: sorted, service };
}
