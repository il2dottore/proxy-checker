import type { Metadata } from "next";

// siteUrl is the public origin used for canonical and Open Graph URLs. It is
// read on every call so the value follows the runtime environment, not the
// one present at build time.
export function siteUrl(): string {
  return (process.env.SITE_URL ?? "http://localhost").replace(/\/+$/, "");
}

export const SITE_NAME = "ProxyProbe";

export function pageMetadata({
  title,
  description,
  path,
}: {
  title: string;
  description: string;
  path: string;
}): Metadata {
  const url = siteUrl() + path;
  return {
    title,
    description,
    alternates: { canonical: url },
    openGraph: { title, description, url, type: "website", siteName: SITE_NAME },
  };
}
