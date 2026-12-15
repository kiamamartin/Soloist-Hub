import type { APIResponse } from "@playwright/test";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import {
  expect,
  expectAccessible,
  issueCert,
  pairingCode,
  signedInAs,
  test,
} from "./helpers";

test.describe("logged out", () => {
  test("a pairing link logs in once, and the code is used up", async ({
    page,
    browser,
  }) => {
    const code = pairingCode("read");
    await page.goto(`/#/pair/${code}`);
    await expect(page.getByLabel("Pairing code or token")).toHaveValue(code);
    expect(page.url()).not.toContain(code);
    await expectAccessible(page);
    await page.getByRole("button", { name: "Log in" }).click();
    await expect(
      page.getByRole("heading", { name: "Slow Tide" }),
    ).toBeVisible();

    const other = await browser.newPage({ ignoreHTTPSErrors: true });
    await other.goto("https://localhost:18443/");
    await other.getByLabel("Pairing code or token").fill(code);
    await other.getByRole("button", { name: "Log in" }).click();
    await expect(other.getByRole("alert")).toContainText("isn't valid");
    await other.close();

    await page.goto("/#/settings");
    await page.getByRole("button", { name: "Log out" }).click();
    await expect(page.getByLabel("Pairing code or token")).toBeVisible();
    await page.reload();
    await expect(page.getByLabel("Pairing code or token")).toBeVisible();
  });
});

test.describe("read-only", () => {
  test.use(signedInAs("guest"));

  test("can watch but not touch", async ({ page }) => {
    await page.goto("/");
    await expect(
      page.getByRole("heading", { name: "Slow Tide" }),
    ).toBeVisible();
    await expect(page.getByRole("button", { name: "Play" })).toBeDisabled();
    await expect(page.getByLabel("Volume")).toBeDisabled();
    await expect(page.getByRole("link", { name: "Access" })).toHaveCount(0);
    await page.goto("/#/access");
    await expect(
      page.getByText("needs a key with the admin scope"),
    ).toBeVisible();
  });
});

test.describe("admin", () => {
  test.use(signedInAs("admin"));

  test("controls change what Soloist plays", async ({ page }) => {
    await page.goto("/");
    const position = page.getByLabel("Position");
    await page.getByRole("button", { name: "Play" }).click();
    await expect(page.getByRole("button", { name: "Pause" })).toBeVisible();
    await expect(page).toHaveTitle(/Slow Tide by Mira Vale/);
    // The bar moves between Soloist's updates.
    const before = Number(await position.inputValue());
    await expect
      .poll(async () => Number(await position.inputValue()))
      .toBeGreaterThan(before);

    await page.getByRole("button", { name: "Next" }).click();
    await expect(
      page.getByRole("heading", { name: "Copper Wire" }),
    ).toBeVisible();

    await page.getByRole("button", { name: "Shuffle" }).click();
    await expect(page.getByRole("button", { name: "Shuffle" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await page.getByRole("button", { name: "Repeat: off" }).click();
    await expect(
      page.getByRole("button", { name: "Repeat: all" }),
    ).toBeVisible();

    // Paused from the keyboard; another reader sees the same state.
    await page.keyboard.press("Space");
    await expect(page.getByRole("button", { name: "Play" })).toBeVisible();
    const state = await page.request.get("/api/v1/state");
    expect((await state.json()).playback).toMatchObject({
      status: "paused",
      shuffle: true,
      repeat: "context",
    });
  });

  test("volume stops at the ceiling", async ({ page }) => {
    await page.goto("/");
    const volume = page.getByLabel("Volume");
    await volume.fill("100");
    await expect(volume).toHaveValue("80");
    await volume.fill("30");
    await expect(volume).toHaveValue("30");
  });

  test("the command bar runs text", async ({ page }) => {
    await page.goto("/");
    const input = page.getByLabel("Search or type a command");
    await expect(page.getByRole("button", { name: "Next" })).toBeEnabled();
    await page.keyboard.press("/");
    await expect(input).toBeFocused();
    await expect(input).toHaveValue("");
    await expectAccessible(page);
    await input.fill("volume 25");
    await input.press("Enter");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(page.getByLabel("Volume")).toHaveValue("25");

    await page.keyboard.press("Control+k");
    await input.fill("volume 95");
    await input.press("Enter");
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("status")).toContainText("ceiling");
    // This hub isn't connected to Spotify, and says how to change that.
    await input.fill("play something");
    await input.press("Enter");
    await expect(dialog.getByRole("status")).toContainText("isn't connected");
    // Keys typed here aren't player shortcuts.
    await input.fill("");
    await input.pressSequentially("s r");
    await expect(input).toHaveValue("s r");
    await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
  });

  test("connecting Spotify goes to Spotify and back", async ({ page }) => {
    // Coming back counts as a login. The setup and the pairing test have used
    // that allowance up, and it refills at one every 6 s.
    await page.waitForTimeout(7000);
    let authorize: URL | undefined;
    await page.route("**/admin/spotify/login", async (route) => {
      const response = await route.fetch();
      authorize = new URL((await response.json()).url);
      // Decline, without asking the real Spotify.
      const state = authorize.searchParams.get("state");
      await route.fulfill({
        json: {
          url: `https://127.0.0.1:18443/oauth/callback?error=access_denied&state=${state}`,
        },
      });
    });
    await page.goto("/#/settings");
    await page.getByRole("button", { name: "Connect Spotify" }).click();
    // Back on the host the session belongs to, so still logged in.
    await expect(page.getByText("Spotify didn't connect")).toBeVisible();
    await expect(page).toHaveURL("https://localhost:18443/#/settings");
    expect(authorize!.origin + authorize!.pathname).toBe(
      "https://accounts.spotify.com/authorize",
    );
    expect(authorize!.searchParams.get("redirect_uri")).toBe(
      "https://127.0.0.1:18443/oauth/callback",
    );
  });

  test("queue shows more than the stream carries", async ({ page }) => {
    await page.goto("/#/queue");
    const next = page.getByRole("region", { name: "Up next" });
    await expect(next.getByRole("listitem")).toHaveCount(12);
    await expect(next.getByText("autoplay").first()).toBeVisible();
    // Fetching the queue announces it again, which must not cause a loop.
    let fetches = 0;
    page.on("request", (r) => {
      if (r.url().includes("/queue")) fetches++;
    });
    await page.waitForTimeout(1500);
    expect(fetches).toBe(0);
  });

  test("search results can be queued and played", async ({ page }) => {
    // Only Spotify's part is invented; the Go tests cover that side.
    const track = (type: string, name: string) => ({
      uri: `spotify:${type}:${name.replaceAll(" ", "")}`,
      entity_type: type,
      name,
      creators: [{ uri: "spotify:artist:x", name: "Found Artist" }],
      covers: [{ url: "https://i.scdn.co/image/found-small", size: "small" }],
      duration_ms: 200_000,
      explicit: false,
    });
    await page.route("**/api/v1/intent", (route) =>
      route.fulfill({
        json: {
          action: "search",
          results: {
            best: track("album", "Found Album"),
            items: [track("track", "Ember"), track("album", "Found Album")],
          },
        },
      }),
    );
    await page.goto("/");
    await expect(page.getByRole("button", { name: "Next" })).toBeEnabled();
    await page.getByRole("button", { name: "Search" }).click();
    await page.getByLabel("Search or type a command").fill("found");
    await page.keyboard.press("Enter");
    const results = page.getByRole("list", { name: "Results" });
    await expect(results.getByRole("listitem")).toHaveCount(2);
    await expect(results.getByRole("listitem").first()).toContainText(
      "Found Album",
    );
    await expectAccessible(page);
    const sent = page.waitForRequest("**/api/v1/commands");
    await page.getByRole("button", { name: "Add Ember to the queue" }).click();
    expect((await sent).postDataJSON()).toEqual({
      command: "add_to_queue",
      args: { uri: "spotify:track:Ember" },
    });
    await expect(page.getByRole("dialog").getByRole("status")).toHaveText(
      "Queued Ember",
    );
  });

  test("stats add up and follow the period", async ({ page }) => {
    await page.goto("/#/stats");
    const plays = page.locator("dl div", { hasText: "Plays" }).locator("dd");
    await expect(plays).toHaveText("59");
    await expect(
      page.getByRole("region", { name: "Top artists" }),
    ).toContainText("Mira Vale");
    await page.getByText("Week", { exact: true }).click();
    await expect(plays).not.toHaveText("59");
    await page.getByText("Show as a table").click();
    await expect(page.locator("figure details tbody tr")).toHaveCount(7);
  });

  test("history can be searched, filtered and paged", async ({ page }) => {
    await page.goto("/#/history");
    const rows = page.getByRole("main").getByRole("listitem");
    await expect(rows).toHaveCount(50);
    await page.getByRole("button", { name: "Load more" }).click();
    await expect(rows).not.toHaveCount(50);
    await page.getByLabel("Search history").fill("juno");
    await expect(rows.filter({ hasNotText: "Juno Park" })).toHaveCount(0);
    await expect(rows.first()).toBeVisible();
    await page.getByLabel("Search history").fill("");
    await page.getByLabel("Skipped only").check();
    await expect(rows.filter({ hasNotText: "Skipped" })).toHaveCount(0);
    await expect(rows.first()).toBeVisible();
  });

  test("tokens and certificates can be reviewed and revoked", async ({
    page,
  }) => {
    issueCert("e2e tablet");
    await page.goto("/#/access");
    await expect(page.getByText("e2e admin").first()).toBeVisible();
    await expectAccessible(page);
    page.once("dialog", (d) => void d.accept());
    await page
      .getByRole("button", { name: "Revoke certificate e2e tablet" })
      .click();
    await expect(page.getByText("e2e tablet")).toHaveCount(0);

    await page.getByText("Script", { exact: true }).click();
    await page.getByLabel("Name").fill("Throwaway");
    await page.getByRole("button", { name: "Create token" }).click();
    const secret = await page.getByText(/^shub_/).innerText();
    await page.getByRole("button", { name: "Done" }).click();
    await expect(page.getByText(secret)).toHaveCount(0);

    const asToken = { headers: { Authorization: `Bearer ${secret}` } };
    expect((await page.request.get("/api/v1/state", asToken)).status()).toBe(
      200,
    );
    page.on("dialog", (d) => d.accept());
    await page.getByRole("button", { name: "Revoke Throwaway" }).click();
    await expect(
      page.getByRole("button", { name: "Revoke Throwaway" }),
    ).toHaveCount(0);
    expect((await page.request.get("/api/v1/state", asToken)).status()).toBe(
      401,
    );
  });

  test("a pairing code comes with a QR code for the hub's address", async ({
    page,
  }) => {
    // Opening Access takes 4 requests of the admin allowance, which the test
    // before this one has mostly spent. It refills at one every 2 s.
    await page.waitForTimeout(10_000);
    await page.goto("/#/access");
    await page.getByLabel("Name").fill("Phone");
    await page.getByRole("button", { name: "Create code" }).click();
    await expect(page.getByText(/^[A-Z0-9]{4}-[A-Z0-9]{4}$/)).toBeVisible();
    await expect(page.getByRole("img", { name: /QR code/ })).toBeVisible();
  });

  test("device view shows the state of things", async ({ page }) => {
    await page.goto("/#/device");
    await expect(
      page.getByRole("heading", { name: "Living room" }),
    ).toBeVisible();
    await page.getByText("Raw state").click();
    await expect(page.getByRole("region", { name: "Raw state" })).toContainText(
      '"playback"',
    );
  });

  test("another site can't use the session", async ({ page, context }) => {
    // 127.0.0.1 is a different site from localhost.
    const server = createServer((_, res) => {
      res.setHeader("Content-Type", "text/html");
      res.end("<h1>evil</h1>");
    });
    await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
    const { port } = server.address() as AddressInfo;
    const evil = await context.newPage();
    await evil.goto(`http://127.0.0.1:${port}/`);
    const results = await evil.evaluate(async () => {
      const post = (init: RequestInit) =>
        fetch("https://localhost:18443/api/v1/commands", {
          method: "POST",
          credentials: "include",
          body: '{"command":"skip_next"}',
          ...init,
        }).then(
          (r) => r.type,
          () => "blocked",
        );
      return [
        await post({ headers: { "Content-Type": "application/json" } }),
        await post({ mode: "no-cors" }), // sent without a preflight
      ];
    });
    expect(results).toEqual(["blocked", "blocked"]);
    await evil.close();
    server.close();

    await page.goto("/");
    await expect(
      page.getByRole("heading", { name: "Copper Wire" }),
    ).toBeVisible(); // still the same track
    // The tests before this one may have used up the admin rate limit.
    let log!: APIResponse;
    await expect(async () => {
      log = await page.request.get("/api/v1/admin/audit?limit=100");
      expect(log.ok()).toBe(true);
    }).toPass({ intervals: [2000] });
    const { entries } = await log.json();
    expect(entries.map((e: { result: string }) => e.result)).toContain(
      "bad_origin",
    );
  });

  // Last, because the fake Soloist comes back with its initial state.
  test("shows Soloist going away and coming back", async ({ page }) => {
    await page.goto("/");
    const live = page.getByRole("navigation").getByRole("status");
    await expect(live).toHaveText("Live");

    process.kill(Number(process.env.E2E_SOLOIST_PID));
    await expect(page.getByRole("alert")).toContainText("isn't reachable");
    await expect(page.getByRole("button", { name: "Next" })).toBeDisabled();
    await expect(page.getByRole("alert")).toHaveCount(0, { timeout: 15_000 });
    await expect(live).toHaveText("Live");
    await expect(
      page.getByRole("heading", { name: "Slow Tide" }),
    ).toBeVisible();
  });
});
