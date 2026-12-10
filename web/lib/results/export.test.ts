import { describe, expect, it } from "vitest";
import { toCsv, toJson, toTxt } from "./export";
import { row } from "./fixtures";

describe("exports", () => {
  const rows = [row("a", { proxy: "1.2.3.4:80" }), row("b", { proxy: "[2001:db8::1]:3128" })];
  it("txt is one host:port per line with bracketed IPv6", () => {
    expect(toTxt(rows)).toBe("1.2.3.4:80\n[2001:db8::1]:3128");
  });
  it("csv has the exact header and a row per proxy", () => {
    const lines = toCsv(rows).split("\n");
    expect(lines[0]).toBe(
      "proxy,exitIp,country,city,ipType,protocols,latencyMs,score,blacklists,servicesOk,servicesTotal",
    );
    expect(lines[1]).toBe("1.2.3.4:80,9.9.9.9,MX,Guadalajara,residential,http,100,4.3,0,1,2");
    expect(lines).toHaveLength(3);
  });
  it("json parses back", () => {
    expect(JSON.parse(toJson(rows))).toEqual(rows);
  });
});
