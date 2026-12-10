import { afterEach, describe, expect, it, vi } from "vitest";
import robots from "@/app/robots";
import sitemap from "@/app/sitemap";

afterEach(() => vi.unstubAllEnvs());

describe("sitemap and robots", () => {
  it("use the runtime SITE_URL", () => {
    vi.stubEnv("SITE_URL", "https://example.test");
    expect(sitemap().map((e) => e.url)).toEqual([
      "https://example.test/",
      "https://example.test/rating",
      "https://example.test/legal/privacy",
      "https://example.test/legal/terms",
    ]);
    expect(robots().sitemap).toBe("https://example.test/sitemap.xml");
  });
});
