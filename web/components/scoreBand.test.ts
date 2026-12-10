import { describe, expect, it } from "vitest";
import { scoreBand } from "@/components/ScoreBadge";

describe("scoreBand", () => {
  it.each([
    [5, "green"],
    [4.5, "green"],
    [4.4, "lightgreen"],
    [3.0, "lightgreen"],
    [2.9, "amber"],
    [1.5, "amber"],
    [1.4, "red"],
    [0, "red"],
    [null, "none"],
  ] as const)("%s -> %s", (score, band) => {
    expect(scoreBand(score)).toBe(band);
  });
});
