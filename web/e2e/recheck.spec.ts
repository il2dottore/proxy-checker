import { expect, test } from "@playwright/test";
import { GOST_HTTP, GOST_SOCKS5, pasteAndStart, RESULTS_URL, waitDone } from "./helpers";

test("recheck keeps the URL and restarts the progress from zero", async ({ page }) => {
  await pasteAndStart(page, `${GOST_HTTP}\n${GOST_SOCKS5}`);
  await expect(page).toHaveURL(RESULTS_URL);
  await waitDone(page);
  const url = page.url();
  await expect(page.getByText("Connection checks: 2 of 2")).toBeVisible();

  // Hold back the new run's stream so the reset stays on screen long enough
  // to observe.
  await page.route("**/api/v1/checks/*/stream", async (route) => {
    await new Promise((r) => setTimeout(r, 2_000));
    await route.continue();
  });
  const recheck = page.waitForResponse((r) => r.url().endsWith("/recheck") && r.request().method() === "POST");
  await page.getByRole("button", { name: "Recheck" }).click();
  expect((await recheck).status()).toBeLessThan(300);
  await expect(page.getByText(/Connection checks: 0 of/)).toBeVisible();
  expect(page.url()).toBe(url);

  await waitDone(page);
  await expect(page.getByText("Connection checks: 2 of 2")).toBeVisible();
  expect(page.url()).toBe(url);
});
