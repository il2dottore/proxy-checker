import { defineConfig } from "vitest/config";

export default defineConfig({
  resolve: { alias: { "@": import.meta.dirname } },
  test: {
    environment: "node",
    include: ["**/*.test.ts", "**/*.test.tsx"],
    exclude: ["node_modules/**", ".next/**", "e2e/**"],
    // next-intl imports "next/server" without an extension; inlining lets Vite resolve it.
    server: { deps: { inline: ["next-intl"] } },
  },
});
