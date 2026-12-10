import { expect, test } from "@playwright/test";
import { randomBytes } from "node:crypto";
import { GOST_HTTP } from "./helpers";

// uuidV7 builds a version 7 id: 48 bits of millisecond time, then random bits.
function uuidV7(): string {
  const b = randomBytes(16);
  b.writeUIntBE(Date.now(), 0, 6);
  b[6] = (b[6] & 0x0f) | 0x70;
  b[8] = (b[8] & 0x3f) | 0x80;
  const h = b.toString("hex");
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

test("an unknown check says it was not found", async ({ page }) => {
  await page.goto(`/results/${uuidV7()}`);
  await expect(page.getByRole("heading", { name: "Check not found" })).toBeVisible();
});

test("an expired check says its results have expired", async ({ page, request }) => {
  // The short edge fronts an api whose checks live five seconds.
  const short = process.env.E2E_SHORT_URL ?? "http://localhost";
  const id = uuidV7();
  const res = await request.post(`${short}/api/v1/checks/${id}`, {
    data: { proxies: [GOST_HTTP], start: false, mode: "light", timeoutSec: 10, useHttp2: false },
  });
  expect(res.status()).toBeLessThan(300);
  await page.waitForTimeout(7_000);
  await page.goto(`${short}/results/${id}`);
  await expect(page.getByRole("heading", { name: "These results have expired" })).toBeVisible();
});
