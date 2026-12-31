/** Returns the color of a database or a database group as CSS, from its hue or its word in PMT's facts. */
export function toDatabaseColor(color: string): string {
  if (/^\d+$/.test(color)) return `oklch(var(--ol) calc(var(--oc) * 0.75) ${color})`;
  if (color === "white") return "var(--fg-1)";
  const [, hue] = /^deep (\d+)$/.exec(color) ?? [];

  return hue
    ? `oklch(calc(var(--ol) * 0.8) calc(var(--oc) * 1.2) ${hue})`
    : `var(--marker-${color})`;
}
