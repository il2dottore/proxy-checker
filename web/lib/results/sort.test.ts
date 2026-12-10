import { describe, expect, it } from "vitest";
import { row } from "./fixtures";
import { sortRows } from "./sort";

describe("sortRows", () => {
  const rows = [row("a", { score: null }), row("b", { score: 2 }), row("c", { score: 4 })];
  it("puts null scores last in both directions", () => {
    expect(sortRows(rows, "score", "asc").map((r) => r.id)).toEqual(["b", "c", "a"]);
    expect(sortRows(rows, "score", "desc").map((r) => r.id)).toEqual(["c", "b", "a"]);
  });
  it("does not mutate its input", () => {
    sortRows(rows, "score", "asc");
    expect(rows[0].id).toBe("a");
  });
});
