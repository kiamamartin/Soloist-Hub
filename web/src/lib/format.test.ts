import { describe, expect, it } from "vitest";
import { average, darken, luminance, type RGB } from "./color";
import {
  clock,
  coverURL,
  duration,
  positionAt,
  span,
  spotifyLink,
} from "./format";

describe("format", () => {
  it.each([
    [0, "0:00"],
    [185_900, "3:05"],
    [3_729_000, "1:02:09"],
    [-5, "0:00"],
  ])("clock(%d) = %s", (ms, want) => expect(clock(ms)).toBe(want));

  it.each([
    [45_000, "45 s"],
    [720_000, "12 min"],
    [12_000_000, "3 h 20 min"],
    [7_200_000, "2 h"],
  ])("duration(%d) = %s", (ms, want) => expect(duration(ms)).toBe(want));

  it("names the largest unit of a span", () => {
    expect(span(5 * 60_000)).toBe("5 min");
    expect(span(47 * 3_600_000)).toBe("47 h");
    expect(span(72 * 3_600_000)).toBe("3 days");
  });

  it("only links real Spotify URIs", () => {
    expect(spotifyLink("spotify:track:4uLU6hMCjMI75M1A2tKUQC")).toBe(
      "https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC",
    );
    for (const bad of [
      undefined,
      "",
      "javascript:alert(1)",
      "spotify:track:../x",
      "spotify:user:x",
    ])
      expect(spotifyLink(bad)).toBeNull();
  });

  it("picks the nearest cover and only from the cover CDN", () => {
    const cover = (size: string, host = "i.scdn.co") => ({
      size,
      url: `https://${host}/${size}`,
    });
    const all = [cover("small"), cover("default"), cover("xlarge")];
    expect(coverURL(all, "xlarge")).toContain("/xlarge");
    expect(coverURL([cover("small")], "xlarge")).toContain("/small");
    expect(coverURL([cover("small", "evil.example")], "small")).toBeNull();
    expect(coverURL(undefined, "small")).toBeNull();
  });

  it("interpolates the position and stays inside the track", () => {
    const track = { duration_ms: 10_000 } as never;
    const at = { position_ms: 4000, timestamp_ms: 1000, speed: 1 };
    expect(positionAt(at, track, 3000)).toBe(6000);
    expect(positionAt({ ...at, speed: 0 }, track, 3000)).toBe(4000);
    expect(positionAt(at, track, 99_000)).toBe(10_000);
  });
});

describe("backdrop colours", () => {
  const contrast = (a: RGB, b: RGB) => {
    const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
    return (hi! + 0.05) / (lo! + 0.05);
  };

  it("keeps the faintest text readable on a panel over any cover", () => {
    const faint: RGB = [0xa9, 0xa9, 0xb1]; // --fg-2
    const covers: RGB[] = [
      [255, 255, 255],
      [255, 0, 0],
      [0, 255, 0],
      [0, 0, 255],
      [255, 230, 0],
      [0, 0, 0],
    ];
    for (const cover of covers) {
      // --glass is 6% white on top
      const panel = darken(cover).map((v) => v + (255 - v) * 0.06) as RGB;
      expect(contrast(faint, panel)).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("lets colourful pixels outweigh grey ones", () => {
    const [r, g] = average([200, 200, 200, 255, 255, 0, 0, 255]);
    expect(r).toBeGreaterThan(g * 2);
  });
});
