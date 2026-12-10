import { create } from "zustand";
import type { Line, Progress, ResultRow } from "@/lib/results/types";

export interface ResultsStore {
  run: number;
  rows: Map<string, ResultRow>;
  progress: Progress;
  /** Bumped on every change; the Map itself is mutated outside React state. */
  version: number;
  applyBatch(lines: Line[]): void;
  reset(run: number): void;
  selectRows(): ResultRow[];
}

const emptyProgress = (): Progress => ({
  type: "progress",
  total: 0,
  checked: 0,
  alive: 0,
  rated: 0,
});

let cache: { version: number; rows: ResultRow[] } | null = null;

export const useResultsStore = create<ResultsStore>((set, get) => ({
  run: 0,
  rows: new Map(),
  progress: emptyProgress(),
  version: 0,

  applyBatch(lines) {
    const s = get();
    let run = s.run;
    let progress = s.progress;
    let changed = false;
    for (const line of lines) {
      switch (line.type) {
        case "reset":
          s.rows.clear();
          progress = emptyProgress();
          run = line.run;
          changed = true;
          break;
        case "result":
          if (line.run < run) break;
          s.rows.set(line.id, line);
          changed = true;
          break;
        case "progress":
          progress = line;
          changed = true;
          break;
        default:
          break;
      }
    }
    if (changed) set({ run, progress, version: s.version + 1 });
  },

  reset(run) {
    get().rows.clear();
    set((s) => ({ run, progress: emptyProgress(), version: s.version + 1 }));
  },

  selectRows() {
    const { version, rows } = get();
    if (!cache || cache.version !== version) {
      cache = { version, rows: Array.from(rows.values()) };
    }
    return cache.rows;
  },
}));
