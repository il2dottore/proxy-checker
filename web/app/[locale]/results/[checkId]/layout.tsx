import type { Metadata } from "next";

// Results are private and short-lived, so search engines should skip them.
export const metadata: Metadata = { robots: { index: false, follow: false } };

export default function ResultsLayout({ children }: { children: React.ReactNode }) {
  return children;
}
