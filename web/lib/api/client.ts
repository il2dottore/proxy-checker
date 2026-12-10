import createClient from "openapi-fetch";
import type { paths } from "./schema";

// Same-origin client: Caddy routes /api/* to the API service.
export const api = createClient<paths>({ baseUrl: "/api/v1" });
