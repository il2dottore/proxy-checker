import { beforeEach, describe, expect, it } from "vitest";
import { row } from "@/lib/results/fixtures";
import { useResultsStore } from "./results";

const s = () => useResultsStore.getState();

describe("results store", () => {
  beforeEach(() => s().reset(1));

  it("replaces a partial row with the final one", () => {
    s().applyBatch([row("a", { stage: "protocols", score: null }), row("a")]);
    expect(s().selectRows()).toHaveLength(1);
    expect(s().selectRows()[0].stage).toBe("done");
  });

  it("dedupes a replay of the same rows", () => {
    const rows = ["a", "b", "c", "d", "e"].map((i) => row(i));
    s().applyBatch(rows);
    const v = s().version;
    s().applyBatch(rows);
    expect(s().selectRows()).toHaveLength(5);
    expect(s().version).toBeGreaterThan(v);
  });

  it("ignores rows from an older run and stores newer ones", () => {
    s().reset(2);
    s().applyBatch([row("a", { run: 1 })]);
    expect(s().selectRows()).toHaveLength(0);
    s().applyBatch([row("a", { run: 2 })]);
    expect(s().selectRows()).toHaveLength(1);
  });

  it("clears rows and progress on a reset line", () => {
    s().applyBatch([
      row("a"),
      { type: "progress", total: 2, checked: 1, alive: 1, rated: 0 },
    ]);
    s().applyBatch([{ type: "reset", run: 2 }]);
    expect(s().rows.size).toBe(0);
    expect(s().progress.total).toBe(0);
    expect(s().run).toBe(2);
  });

  it("returns a stable array until the version changes", () => {
    s().applyBatch([row("a")]);
    expect(s().selectRows()).toBe(s().selectRows());
  });
});
