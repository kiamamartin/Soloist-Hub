// Backdrop colours sampled from the cover. The cover itself is never altered.

export type RGB = [number, number, number];

// Dark enough that --fg-2 text on a glass panel over it keeps 4.5:1.
const maxLuminance = 0.03;

export function luminance([r, g, b]: RGB): number {
  const lin = (v: number) => {
    const c = v / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

export function darken(color: RGB): RGB {
  let c = color;
  while (luminance(c) > maxLuminance)
    c = c.map((v) => Math.floor(v * 0.95)) as RGB;
  return c;
}

/** Averages RGBA pixels, counting colourful ones more than grey ones. */
export function average(pixels: ArrayLike<number>): RGB {
  const sum = [0, 0, 0];
  let total = 0;
  for (let i = 0; i + 3 < pixels.length; i += 4) {
    const px = [pixels[i]!, pixels[i + 1]!, pixels[i + 2]!];
    const weight = 1 + Math.max(...px) - Math.min(...px);
    px.forEach((v, k) => (sum[k]! += v * weight));
    total += weight;
  }
  if (!total) return [18, 18, 20];
  return sum.map((v) => Math.round(v / total)) as RGB;
}

/** One colour per quarter of the cover, or null if it can't be read. */
export async function coverColors(url: string): Promise<string[] | null> {
  const img = new Image();
  img.crossOrigin = "anonymous"; // or the canvas can't be read back
  img.src = url;
  try {
    await img.decode();
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 16;
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    if (!ctx) return null;
    ctx.drawImage(img, 0, 0, 16, 16);
    return [
      [0, 0],
      [8, 0],
      [0, 8],
      [8, 8],
    ].map(([x, y]) => {
      const { data } = ctx.getImageData(x!, y!, 8, 8);
      return `rgb(${darken(average(data)).join(" ")})`;
    });
  } catch {
    return null;
  }
}
