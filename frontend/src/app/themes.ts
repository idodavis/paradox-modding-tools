/** A theme by its family: the one name its light and its dark blocks of themes.css begin with. */
export interface Theme {
  name: string;
  label: string;
}

/** The theme that follows the open workspace's game, which has no blocks of its own. */
const GAME_THEME = "game";

/** The themes, in the order Settings' gallery shows them. */
export const THEMES: Theme[] = [
  { name: GAME_THEME, label: "The game's own" },
  { name: "pmt", label: "PMT" },
  { name: "catppuccin", label: "Catppuccin" },
  { name: "one", label: "One" },
  { name: "pierre", label: "Pierre Soft" },
  { name: "jetbrains", label: "JetBrains" },
  { name: "vscode", label: "VS Code Modern" },
  { name: "ck3", label: "Crusader Kings" },
  { name: "eu5", label: "Europa Universalis" },
  { name: "vic3", label: "Victoria" },
];

/**
 * Returns the block of themes.css for a theme and a mode of the settings, as "pmt-dark", and
 * whether the mode is of high contrast, as "dark-contrast" is. The game's own theme is the open
 * workspace's game's, and PMT's where no workspace is open.
 */
export function describeTheme(theme: string, mode: string, game: string) {
  const name = theme === GAME_THEME ? game || "pmt" : theme;
  const isDark = mode.startsWith("dark");

  return {
    block: `${name}-${isDark ? "dark" : "light"}`,
    isDark,
    isHighContrast: mode.endsWith("contrast"),
  };
}
