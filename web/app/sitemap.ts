import type { MetadataRoute } from "next";
import { siteUrl } from "@/lib/seo";

// Rendered per request so URLs use the runtime SITE_URL.
export const dynamic = "force-dynamic";

export default function sitemap(): MetadataRoute.Sitemap {
  return ["/", "/rating", "/legal/privacy", "/legal/terms"].map((path) => ({ url: siteUrl() + path }));
}
