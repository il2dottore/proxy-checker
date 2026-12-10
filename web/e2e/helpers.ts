import { expect, type Page } from "@playwright/test";

// The testenv gost listeners: one HTTP and one SOCKS5 proxy.
export const GOST_HTTP = "172.31.72.20:8080";
export const GOST_SOCKS5 = "socks5://172.31.72.20:1081";
export const MITM_HTTP = "172.31.72.24:8080";

export const fixturesUrl = process.env.E2E_FIXTURES_URL ?? "http://fixtures";

export const RESULTS_URL = /\/results\/[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}$/;

// restrictToTestService turns the check into a Custom one that probes only the
// test service, by unticking every other service under Advanced settings.
export async function restrictToTestService(page: Page) {
  await page.getByRole("button", { name: "Advanced settings" }).click();
  const chips = page.getByRole("list").filter({ hasText: "Test service" });
  await expect(chips.getByRole("checkbox", { name: "Test service" })).toBeChecked();
  const others = chips.getByRole("listitem").filter({ hasNotText: "Test service" }).getByRole("checkbox");
  const n = await others.count();
  for (let i = 0; i < n; i++) await others.nth(i).uncheck();
  await expect(chips.getByRole("checkbox", { name: "Test service" })).toBeChecked();
}

export async function startCheck(page: Page) {
  await page.getByRole("button", { name: "Start checking" }).click();
}

// enterList puts the whole list into the box in one input event, as a paste
// does. Typing it through fill() takes tens of seconds for thousands of lines.
async function enterList(page: Page, text: string) {
  const box = page.getByRole("textbox", { name: "Proxy list" });
  await box.evaluate((el, value) => {
    const area = el as HTMLTextAreaElement;
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")?.set?.call(area, value);
    area.dispatchEvent(new Event("input", { bubbles: true }));
  }, text);
  await expect(box).toHaveValue(text);
}

export async function pasteAndStart(page: Page, text: string, opts: { http2?: boolean } = {}) {
  await page.goto("/");
  if (opts.http2) await page.getByRole("checkbox", { name: "Use HTTP/2" }).check();
  await restrictToTestService(page);
  await enterList(page, text);
  await startCheck(page);
}

// waitDone waits for the summary to show the run is finished, which is when
// the Recheck button replaces the running indicator.
export async function waitDone(page: Page) {
  await expect(page.getByRole("button", { name: "Recheck" })).toBeVisible({ timeout: 60_000 });
}
