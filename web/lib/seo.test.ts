import { afterEach, describe, expect, it, vi } from "vitest";
import { pageMetadata, siteUrl } from "@/lib/seo";

describe("pageMetadata", () => {
  afterEach(() => vi.unstubAllEnvs());

  const md = pageMetadata({ title: "Rating", description: "How scores work", path: "/rating" });

  it("sets the canonical URL from SITE_URL", () => {
    expect(md.alternates?.canonical).toBe(siteUrl() + "/rating");
  });

  it("sets open graph fields", () => {
    expect(md.openGraph).toMatchObject({
      title: "Rating",
      description: "How scores work",
      url: siteUrl() + "/rating",
      type: "website",
    });
  });

  it("uses the bare site URL for the home path", () => {
    expect(pageMetadata({ title: "t", description: "d", path: "/" }).alternates?.canonical).toBe(siteUrl() + "/");
  });

  it("follows SITE_URL changes at call time", () => {
    vi.stubEnv("SITE_URL", "https://example.test/");
    expect(pageMetadata({ title: "t", description: "d", path: "/x" }).alternates?.canonical).toBe(
      "https://example.test/x",
    );
  });
});
