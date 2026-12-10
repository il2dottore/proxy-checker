import { create } from "zustand";
import { api } from "@/lib/api/client";

export type ServiceInfo = { code: string; displayName: string };

type ServicesState = {
  services: ServiceInfo[];
  status: "idle" | "loading" | "ready" | "error";
  load: () => Promise<void>;
};

export const useServicesStore = create<ServicesState>((set, get) => ({
  services: [],
  status: "idle",
  load: async () => {
    if (get().status === "loading" || get().status === "ready") return;
    set({ status: "loading" });
    try {
      const { data } = await api.GET("/services");
      if (data) set({ services: data, status: "ready" });
      else set({ status: "error" });
    } catch {
      set({ status: "error" });
    }
  },
}));
