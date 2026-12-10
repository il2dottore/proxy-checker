import { create } from "zustand";

// Progress state only; the pasted list never enters a store.
type UploadState = {
  phase: "idle" | "submitting";
  progress: number | null;
  begin: () => void;
  setProgress: (pct: number | null) => void;
  finish: () => void;
};

export const useUploadStore = create<UploadState>((set) => ({
  phase: "idle",
  progress: null,
  begin: () => set({ phase: "submitting", progress: null }),
  setProgress: (progress) => set({ progress }),
  finish: () => set({ phase: "idle", progress: null }),
}));
