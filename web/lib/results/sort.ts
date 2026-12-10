import { displayedGeo, displayedProtocol, type ResultRow } from "./types";

export type SortKey = "score" | "location" | "latency" | "blacklists" | "services";

function value(r: ResultRow, key: SortKey): number | string | null {
  switch (key) {
    case "score":
      return r.score;
    case "location": {
      const g = displayedGeo(r);
      return g ? `${g.country}, ${g.city}` : null;
    }
    case "latency":
      return displayedProtocol(r)?.latencyMs ?? null;
    case "blacklists":
      return r.blacklists?.count ?? null;
    case "services":
      return r.services?.ok ?? null;
  }
}

/** Sorts a copy; rows with no value for the key come last in both directions. */
export function sortRows(
  rows: ResultRow[],
  key: SortKey,
  dir: "asc" | "desc",
): ResultRow[] {
  const sign = dir === "asc" ? 1 : -1;
  return rows
    .map((r) => ({ r, v: value(r, key) }))
    .sort((a, b) => {
      if (a.v === null && b.v === null) return 0;
      if (a.v === null) return 1;
      if (b.v === null) return -1;
      const cmp =
        typeof a.v === "string" && typeof b.v === "string"
          ? a.v.localeCompare(b.v)
          : (a.v as number) - (b.v as number);
      return cmp * sign;
    })
    .map((x) => x.r);
}
