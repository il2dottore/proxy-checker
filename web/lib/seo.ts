import type { Metadata } from "next";

// SITE_URL is the public origin used for canonical and Open Graph URLs.
export const SITE_URL = (process.env.SITE_URL ?? "http://localhost").replace(/\/+$/, "");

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
  const url = SITE_URL + path;
  return {
    title,
    description,
    alternates: { canonical: url },
    openGraph: { title, description, url, type: "website", siteName: SITE_NAME },
  };
}
