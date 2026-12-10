import { describe, expect, it } from "vitest";
import { chunk, countLines, preprocessPaste } from "./preprocess";

describe("preprocessPaste", () => {
  it("trims, drops blank lines and exact duplicates", () => {
    const r = preprocessPaste("  1.1.1.1:80 \n\n\t\n1.1.1.1:80\n2.2.2.2:80\r\n");
    expect(r.lines).toEqual(["1.1.1.1:80", "2.2.2.2:80"]);
    expect(r.dropped).toBe(0);
  });

  it("keeps 30000 lines and reports the rest as dropped", () => {
    const text = Array.from({ length: 30010 }, (_, i) => `h${i}.example:80`).join("\n");
    const r = preprocessPaste(text);
    expect(r.lines).toHaveLength(30000);
    expect(r.dropped).toBe(10);
  });
});

describe("countLines", () => {
  it("counts non-empty lines", () => {
    expect(countLines("a\n\n b \n  ")).toBe(2);
    expect(countLines("")).toBe(0);
  });
});

describe("chunk", () => {
  it("splits into slices of the given size", () => {
    expect(chunk([1, 2, 3, 4, 5], 2)).toEqual([[1, 2], [3, 4], [5]]);
    expect(chunk(Array.from({ length: 4001 }, (_, i) => i)).map((c) => c.length)).toEqual([2000, 2000, 1]);
    expect(chunk([])).toEqual([]);
  });
});
