import { describe, expect, it } from "vitest";
import { SITE_URL, pageMetadata } from "@/lib/seo";

describe("pageMetadata", () => {
  const md = pageMetadata({ title: "Rating", description: "How scores work", path: "/rating" });

  it("sets the canonical URL from SITE_URL", () => {
    expect(md.alternates?.canonical).toBe(SITE_URL + "/rating");
  });

  it("sets open graph fields", () => {
    expect(md.openGraph).toMatchObject({
      title: "Rating",
      description: "How scores work",
      url: SITE_URL + "/rating",
      type: "website",
    });
  });

  it("uses the bare site URL for the home path", () => {
    expect(pageMetadata({ title: "t", description: "d", path: "/" }).alternates?.canonical).toBe(SITE_URL + "/");
  });
});
