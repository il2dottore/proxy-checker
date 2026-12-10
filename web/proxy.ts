import createMiddleware from "next-intl/middleware";
import { NextRequest } from "next/server";
import { buildCsp } from "@/lib/csp";
import { routing } from "@/i18n/routing";

const handleI18n = createMiddleware(routing);

// proxy applies locale routing and stamps a fresh CSP nonce on every page
// request. Next.js reads the nonce from the request's CSP header and adds it
// to the scripts it renders.
export default function proxy(request: NextRequest) {
  const nonce = btoa(crypto.randomUUID());
  const csp = buildCsp(nonce, process.env.NODE_ENV !== "production");

  const headers = new Headers(request.headers);
  headers.set("x-nonce", nonce);
  headers.set("content-security-policy", csp);

  const response = handleI18n(new NextRequest(request, { headers }));
  response.headers.set("content-security-policy", csp);
  return response;
}

export const config = {
  // Skip the API (served by another service), Next internals and static files.
  matcher: ["/((?!api|_next|_vercel|.*\\..*).*)"],
};
