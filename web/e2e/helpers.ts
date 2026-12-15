import { test as base, expect, type Page } from "@playwright/test";
import axe from "axe-core";
import { execFileSync } from "node:child_process";
import { join } from "node:path";

export { expect };

type Role = "admin" | "guest" | "phone";

export const signedInAs = (role: Role) => ({
  // Read when the test starts, after the global setup has run.
  storageState: async ({}, use: (s: never) => Promise<void>) =>
    use(JSON.parse(process.env[`E2E_${role.toUpperCase()}`]!) as never),
});

/** Every page must run without console errors, and so without CSP violations,
 * and must not contact anything but the hub and the cover CDN. */
export const test = base.extend<{ clean: void }>({
  clean: [
    async ({ page }, use) => {
      const problems: string[] = [];
      page.on("pageerror", (e) => problems.push(String(e)));
      page.on("console", (m) => {
        // The browser logs refused requests itself; tests check those.
        if (m.type() === "error" && !m.text().startsWith("Failed to load"))
          problems.push(m.text());
      });
      page.on("request", (r) => {
        if (
          !/^https:\/\/(localhost:18443|127\.0\.0\.1:18443|i\.scdn\.co)\//.test(
            r.url(),
          )
        )
          problems.push(`third-party request: ${r.url()}`);
      });
      await page.route("https://i.scdn.co/**", (route) => {
        const hue = [
          ...route.request().url().split("/").pop()!.split("-")[0]!,
        ].reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 360, 7);
        return route.fulfill({
          contentType: "image/svg+xml",
          headers: { "access-control-allow-origin": "*" },
          body: `<svg xmlns="http://www.w3.org/2000/svg" width="640" height="640"><defs><linearGradient id="g" x2="1" y2="1"><stop stop-color="hsl(${hue} 70% 55%)"/><stop offset="1" stop-color="hsl(${(hue + 70) % 360} 65% 30%)"/></linearGradient></defs><rect width="640" height="640" fill="url(#g)"/><circle cx="430" cy="230" r="120" fill="hsl(${(hue + 30) % 360} 80% 75%)"/></svg>`,
        });
      });
      await use();
      expect(problems).toEqual([]);
    },
    { auto: true },
  ],
});

export function pairingCode(scopes: string): string {
  const out = execFileSync(
    join(import.meta.dirname, "../../bin/soloist-hub"),
    [
      "pair",
      "--name",
      "e2e pair",
      "--scopes",
      scopes,
      "--db",
      process.env.E2E_DB!,
    ],
    { encoding: "utf8" },
  );
  return /[A-Z0-9]{4}-[A-Z0-9]{4}/.exec(out)![0];
}

/** Issues a client certificate on the command line, the only place to do so. */
export function issueCert(name: string) {
  const db = process.env.E2E_DB!;
  execFileSync(
    join(import.meta.dirname, "../../bin/soloist-hub"),
    ["cert", "issue", "--name", name, "--out", `${db}.${name}.p12`, "--db", db],
    { stdio: "ignore" },
  );
}

/** Runs axe, the engine behind Lighthouse's accessibility score. */
export async function expectAccessible(page: Page) {
  await page.evaluate(axe.source);
  const { violations } = await page.evaluate(() =>
    (window as unknown as { axe: typeof axe }).axe.run(),
  );
  expect(
    violations.map((v) => [v.id, ...v.nodes.map((n) => n.html.slice(0, 120))]),
  ).toEqual([]);
}
