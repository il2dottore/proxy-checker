import type { MetadataRoute } from "next";
import { siteUrl } from "@/lib/seo";

// Rendered per request so URLs use the runtime SITE_URL.
export const dynamic = "force-dynamic";

export default function robots(): MetadataRoute.Robots {
  return {
    rules: { userAgent: "*", allow: "/", disallow: "/results/" },
    sitemap: `${siteUrl()}/sitemap.xml`,
  };
}
