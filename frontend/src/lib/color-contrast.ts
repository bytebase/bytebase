export type RGB3 = [number, number, number];

export const hexToRgb = (h: string): RGB3 => {
  const x = h.replace("#", "");
  return [0, 2, 4].map((i) => Number.parseInt(x.slice(i, i + 2), 16)) as RGB3;
};

export function relativeLuminance(hex: string): number {
  const [r, g, b] = hexToRgb(hex).map((value) => {
    const c = value / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export const MIN_TEXT_CONTRAST = 4.5;
export const contrastRatio = (a: number, b: number) =>
  (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);

/** RGB channels for a readable foreground on a hex fill. */
export function onFill(background: string, preferred?: string): string {
  const bg = relativeLuminance(background);
  if (
    preferred &&
    contrastRatio(bg, relativeLuminance(preferred)) >= MIN_TEXT_CONTRAST
  ) {
    return hexToRgb(preferred).join(" ");
  }
  return contrastRatio(bg, 0) > contrastRatio(bg, 1) ? "0 0 0" : "255 255 255";
}
