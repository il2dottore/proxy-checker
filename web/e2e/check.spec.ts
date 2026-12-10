import { expect, test, type Page, type Request } from "@playwright/test";
import fs from "node:fs";
import {
  fixturesUrl,
  GOST_HTTP,
  GOST_SOCKS5,
  MITM_HTTP,
  pasteAndStart,
  restrictToTestService,
  RESULTS_URL,
  startCheck,
  waitDone,
} from "./helpers";

const rows = (page: Page) => page.getByTestId("proxy-cell");

test("paste, results, filter, reload, copy and download", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await pasteAndStart(page, `${GOST_HTTP}\n${GOST_SOCKS5}\nthis is not a proxy`);

  await expect(page.getByText("+ 1 lines were not valid proxies")).toBeVisible();
  const navigated = Date.now();
  await expect(page).toHaveURL(RESULTS_URL);
  await expect(rows(page).first()).toBeVisible({ timeout: 3_000 });
  expect(Date.now() - navigated).toBeLessThan(4_000);

  await waitDone(page);
  await expect(rows(page)).toHaveCount(2);

  // Copy all, unfiltered.
  await page.getByRole("tab", { name: "TXT list" }).click();
  await page.getByRole("button", { name: "Copy all" }).click();
  await expect(page.getByText("Copied to the clipboard.")).toBeVisible();
  const clip = await page.evaluate(() => navigator.clipboard.readText());
  expect(clip.split("\n")).toHaveLength(2);

  // CSV download carries the exact header.
  const download = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download .csv" }).click();
  const file = await (await download).path();
  expect(fs.readFileSync(file, "utf8").split("\n")[0]).toBe(
    "proxy,exitIp,country,city,ipType,protocols,latencyMs,score,blacklists,servicesOk,servicesTotal",
  );

  // Filter by protocol, then reload.
  await page.getByRole("tab", { name: "Table" }).click();
  await page.getByRole("button", { name: /^SOCKS5 \(/ }).click();
  await expect(page.getByText("Found 1 proxies")).toBeVisible();
  await expect(page).toHaveURL(/\?protocol=socks5$/);
  await expect(rows(page)).toHaveCount(1);

  await page.reload();
  await expect(page).toHaveURL(/\?protocol=socks5$/);
  await expect(page.getByText("Found 1 proxies")).toBeVisible();
  await waitDone(page);
  const proxies = await rows(page).allTextContents();
  expect(new Set(proxies).size).toBe(proxies.length);
  expect(proxies.filter((p) => p.includes("172.31.72.20:1081"))).toHaveLength(1);
});

test("a long paste goes up in chunks: create, two adds, then start", async ({ page }) => {
  const calls: { method: string; url: string; body: string | null }[] = [];
  page.on("request", (r: Request) => {
    const u = new URL(r.url());
    if (u.pathname.startsWith("/api/v1/checks") && r.method() === "POST") {
      calls.push({ method: r.method(), url: u.pathname, body: r.postData() });
    }
  });

  const junk = Array.from({ length: 4_498 }, (_, i) => `10.255.${(i >> 8) & 255}.${(i & 255) + 1}:1`);
  await pasteAndStart(page, [GOST_HTTP, GOST_SOCKS5, ...junk].join("\n"));
  await expect(page).toHaveURL(RESULTS_URL);

  const paths = calls.map((c) => c.url.replace(/[0-9a-f-]{36}/, "{id}"));
  expect(paths).toEqual(["/api/v1/checks/{id}", "/api/v1/checks/{id}/proxies", "/api/v1/checks/{id}/proxies", "/api/v1/checks/{id}/start"]);
  expect(JSON.parse(calls[0].body ?? "{}").start).toBe(false);
  expect(JSON.parse(calls[0].body ?? "{}").proxies).toHaveLength(2_000);
  expect(JSON.parse(calls[1].body ?? "{}").proxies).toHaveLength(2_000);
  expect(JSON.parse(calls[2].body ?? "{}").proxies).toHaveLength(500);

  // The guard rejects the private junk targets; the two gost proxies stay.
  await waitDone(page);
  await expect(rows(page)).toHaveCount(2);
});

test("an uploaded file opens the results page", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tab", { name: "Upload file" }).click();
  await page.locator('input[type="file"]').setInputFiles({
    name: "proxies.txt",
    mimeType: "text/plain",
    buffer: Buffer.from(`${GOST_HTTP}\n${GOST_SOCKS5}\n${MITM_HTTP}\n`),
  });
  await expect(page.getByText("Selected: proxies.txt")).toBeVisible();
  await restrictToTestService(page);
  await startCheck(page);
  await expect(page).toHaveURL(RESULTS_URL);
  await expect(rows(page).first()).toBeVisible();
});

test("a URL to a text list opens the results page", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tab", { name: "From URL" }).click();
  await page.getByRole("textbox", { name: "List URL" }).fill(`${fixturesUrl}/proxies.txt`);
  await restrictToTestService(page);
  await startCheck(page);
  await expect(page).toHaveURL(RESULTS_URL);
  await expect(rows(page).first()).toBeVisible();
});

test("a URL that serves HTML is refused with a clear message", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("tab", { name: "From URL" }).click();
  await page.getByRole("textbox", { name: "List URL" }).fill(`${fixturesUrl}/page.html`);
  await restrictToTestService(page);
  await startCheck(page);
  await expect(page.getByText(/URL returned invalid content/)).toBeVisible();
  await expect(page).not.toHaveURL(/\/results\//);
});

// A proxy that re-signs HTTPS fails the echo certificate check, so the product
// reports its protocols as failed, lists it as not working and flags the row
// in the stream. The "TLS intercepted" badge sits in the table's Protocols
// column, which lists working proxies only, so a dead row never shows it; the
// flag is therefore asserted on the stream rather than on the badge.
for (const http2 of [true, false]) {
  test(`an intercepting proxy is reported as not working and flagged (HTTP/2 ${http2 ? "on" : "off"})`, async ({ page }) => {
    await pasteAndStart(page, MITM_HTTP, { http2 });
    await expect(page).toHaveURL(RESULTS_URL);
    await waitDone(page);

    await expect(page.getByRole("heading", { name: "0 working proxies out of 1 checked" })).toBeVisible();
    await page.getByRole("button", { name: "1 not working" }).click();
    await expect(page.getByText("HTTP: Protocol error")).toBeVisible();

    const id = page.url().split("/").pop();
    const body = await page.evaluate(async (i) => (await fetch(`/api/v1/checks/${i}/stream`)).text(), id);
    const result = body
      .split("\n")
      .filter(Boolean)
      .map((l) => JSON.parse(l))
      .find((l) => l.type === "result");
    expect(result.proxy).toBe(MITM_HTTP);
    expect(result.alive).toBe(false);
    expect(result.tlsIntercepted).toBe(true);
  });
}
