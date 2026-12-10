import type { MetadataRoute } from "next";
import { SITE_URL } from "@/lib/seo";

export default function sitemap(): MetadataRoute.Sitemap {
  return ["/", "/rating", "/legal/privacy", "/legal/terms"].map((path) => ({ url: SITE_URL + path }));
}
