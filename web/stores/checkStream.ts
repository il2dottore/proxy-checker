import { create } from "zustand";

export type StreamStatus =
  | "connecting"
  | "open"
  | "done"
  | "error"
  | "expired"
  | "notfound";

type CheckStreamState = {
  status: StreamStatus;
  setStatus: (status: StreamStatus) => void;
};

export const useCheckStreamStore = create<CheckStreamState>((set) => ({
  status: "connecting",
  setStatus: (status) => set({ status }),
}));
