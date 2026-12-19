/** The names of the app's own origin colors, o1 to o16, which every theme draws in its own way. */
export const ORIGIN_COLORS = Array.from({ length: 16 }, (_, position) => `o${position + 1}`);

/**
 * Returns an origin color as CSS draws it: one of the app's own as its variable, and a color
 * picked by hand as it is.
 */
export function writeCssColor(color: string) {
  return ORIGIN_COLORS.includes(color) ? `var(--${color})` : color;
}
