/** One page of Settings. */
interface SettingsPage {
  /** The section that Go's settings name, for a page that lists settings. */
  value: string;
  /** Missing for the open workspace's page, which has its name. */
  label?: string;
  icon: string;
  about: string;
}

/** The pages in the rail's order, a list for each part of it. The second is the open workspace's. */
export const SETTINGS_PAGES: readonly (readonly SettingsPage[])[] = [
  [
    {
      value: "general",
      label: "General",
      icon: "i-lucide-settings",
      about: "Help for new modders, what a workspace opens with, and messages about errors.",
    },
    {
      value: "appearance",
      label: "Appearance",
      icon: "i-lucide-palette",
      about: "The colors of PMT, and the size of what it shows.",
    },
    {
      value: "editor",
      label: "Editor",
      icon: "i-lucide-code",
      about: "The editor's font, indentation, suggestions and display.",
    },
    {
      value: "checks",
      label: "Health Checks",
      icon: "i-lucide-activity",
      about: "The problems that Health and the editor look for in your mods.",
    },
    {
      value: "tools",
      label: "Tools",
      icon: "i-lucide-wrench",
      about: "The explorer, the Wiki, the Visual view and the Terminal, all in Code.",
    },
    {
      value: "keyboard",
      label: "Keyboard Shortcuts",
      icon: "i-lucide-keyboard",
      about: "Click a shortcut and press the new keys, or Escape to cancel.",
    },
    {
      value: "agents",
      label: "Agents",
      icon: "i-lucide-sparkles",
      about: "Install agents, and set their files, permissions and access to PMT's tools.",
    },
  ],
  [
    {
      value: "workspace",
      icon: "i-lucide-folder",
      about: "This workspace's name, language, install and mods, and the settings it overrides.",
    },
    {
      value: "mods",
      label: "Mods and Load Order",
      icon: "i-lucide-layers",
      about: "Mods load top to bottom after the game.",
    },
  ],
  [
    {
      value: "changed",
      label: "Modified",
      icon: "i-lucide-pencil",
      about: "The settings you changed from their defaults.",
    },
  ],
];
