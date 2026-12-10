import { describe, expect, it } from "vitest";
import { applyFilters, emptyFilters, facetCounts } from "./filters";
import { row } from "./fixtures";

const f = (o: Partial<ReturnType<typeof emptyFilters>>) => ({ ...emptyFilters(), ...o });

describe("applyFilters", () => {
  it("matches a row when any selected protocol works", () => {
    const r = row("a");
    expect(applyFilters([r], f({ protocol: ["socks4", "http"] }))).toHaveLength(1);
    expect(applyFilters([r], f({ protocol: ["socks4"] }))).toHaveLength(0);
  });

  it("needs every selected service to work", () => {
    const r = row("a");
    expect(applyFilters([r], f({ service: ["google"] }))).toHaveLength(1);
    expect(applyFilters([r], f({ service: ["google", "x"] }))).toHaveLength(0);
  });

  it("buckets scores", () => {
    const rows = [4.0, 4.9, 5.0, 0.8, null].map((s, i) => row(`r${i}`, { score: s }));
    const ids = (b: number) => applyFilters(rows, f({ score: [b] })).map((r) => r.score);
    expect(ids(4)).toEqual([4.0, 4.9]);
    expect(ids(5)).toEqual([5.0]);
    expect(ids(1)).toEqual([]);
  });

  it("never matches dead rows", () => {
    expect(applyFilters([row("a", { alive: false })], emptyFilters())).toHaveLength(0);
  });

  it("uses the displayed protocol for type and country", () => {
    const r = row("a", {
      protocols: {
        http: {
          ok: true,
          latencyMs: 1,
          exitIp: "1.1.1.1",
          error: null,
          ipType: "mobile",
          geo: { countryCode: "DE", country: "Germany", region: "", city: "Berlin", asn: 1, org: "" },
        },
        socks5: { ok: true, latencyMs: 1, exitIp: "2.2.2.2", error: null, ipType: "corporate" },
      },
    });
    expect(applyFilters([r], f({ type: ["mobile"] }))).toHaveLength(1);
    expect(applyFilters([r], f({ type: ["residential"] }))).toHaveLength(0);
    expect(applyFilters([r], f({ country: ["DE"] }))).toHaveLength(1);
    expect(applyFilters([r], f({ country: ["MX"] }))).toHaveLength(0);
  });
});

describe("facetCounts", () => {
  it("counts types, services and sorts countries descending", () => {
    const de = { countryCode: "DE", country: "Germany", region: "", city: "B", asn: 1, org: "" };
    const c = facetCounts([row("a"), row("b", { geo: de }), row("c", { geo: de }), row("d", { alive: false })]);
    expect(c.country).toEqual([["DE", 2], ["MX", 1]]);
    expect(c.type).toEqual({ residential: 3 });
    expect(c.service).toEqual({ google: 3 });
  });
});
