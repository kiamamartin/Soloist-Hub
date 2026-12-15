import { expect, expectAccessible, signedInAs, test } from "./helpers";

test.use(signedInAs("phone"));

const views = [
  "stage",
  "queue",
  "stats",
  "history",
  "device",
  "settings",
  "more",
];

for (const view of views)
  test(`${view} fits a 360 px phone and is accessible`, async ({ page }) => {
    await page.goto(`/#/${view}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.waitForLoadState("load");
    // Not innerWidth: a phone zooms out to fit a page that is too wide.
    const width = await page.evaluate(
      () => document.documentElement.scrollWidth,
    );
    expect(width).toBe(360);
    await expectAccessible(page);
  });

test("controls work by touch", async ({ page }) => {
  await page.goto("/");
  const play = page.getByRole("button", { name: "Play" });
  await play.tap();
  const pause = page.getByRole("button", { name: "Pause" });
  await expect(pause).toBeVisible();
  const box = (await pause.boundingBox())!;
  expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(44);

  await page.getByRole("link", { name: "Queue" }).tap();
  const player = page.getByRole("region", { name: "Player" });
  await player.getByRole("button", { name: "Pause" }).tap();
  await expect(player.getByRole("button", { name: "Play" })).toBeVisible();

  // Without the admin scope there is no way into Access.
  await page.getByRole("link", { name: "More" }).tap();
  await expect(page.getByRole("link", { name: "History" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Access" })).toHaveCount(0);
});
