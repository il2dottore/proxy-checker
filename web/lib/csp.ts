// buildCsp returns the Content-Security-Policy for one request. The nonce
// lets Next.js inline scripts run while 'strict-dynamic' extends trust to the
// scripts they load; no third-party origin is allowed.
export function buildCsp(nonce: string, dev = false): string {
  const scriptSrc = ["'self'", `'nonce-${nonce}'`, "'strict-dynamic'"];
  // React's dev tooling needs eval for stack reconstruction; never in production.
  if (dev) scriptSrc.push("'unsafe-eval'");
  return [
    "default-src 'self'",
    `script-src ${scriptSrc.join(" ")}`,
    "style-src 'self' 'unsafe-inline'",
    "img-src 'self' data:",
    "connect-src 'self'",
    "frame-ancestors 'none'",
  ].join("; ");
}
