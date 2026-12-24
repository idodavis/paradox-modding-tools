import Color from "colorjs.io";

/** The names of the app's own origin colors, o1 to o16, which every theme draws in its own way. */
export const ORIGIN_COLORS = Array.from({ length: 16 }, (_, position) => `o${position + 1}`);

/**
 * Returns an origin color as CSS draws it: one of the app's own as its variable, and a color
 * picked by hand as it is.
 */
export function writeCssColor(color: string) {
  return ORIGIN_COLORS.includes(color) ? `var(--${color})` : color;
}

/**
 * Returns the colors a block of themes.css gives its variables, for a library that cannot read
 * variables. Each is written as six or eight hex digits: a built style sheet shortens #ff5555 to
 * #f55, which Monaco refuses.
 * @param block A theme's block, as "pmt-dark".
 * @param names The variables' names without their dashes, as "bg-0".
 */
export function readThemeColors<Name extends string>(
  block: string,
  isHighContrast: boolean,
  names: readonly Name[],
) {
  const probe = document.body.appendChild(document.createElement("div"));
  probe.dataset.theme = block;
  probe.dataset.contrast = isHighContrast ? "high" : "normal";

  const colors = names.map((name) => {
    // High contrast keeps the colors of script within the limits of words in a color.
    probe.style.color =
      isHighContrast && name.startsWith("syn-")
        ? `oklch(from var(--${name}) clamp(var(--text-darkest), l, var(--text-lightest)) c h)`
        : `var(--${name})`;

    const color = new Color(getComputedStyle(probe).color).to("srgb");

    return [name, color.toString({ format: "hex", collapse: false })];
  });
  probe.remove();

  return Object.fromEntries(colors) as Record<Name, string>;
}
