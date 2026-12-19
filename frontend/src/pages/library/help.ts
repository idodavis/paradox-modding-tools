import type { HelpSection } from "@/app/pages";

export const LIBRARY_STEPS = [
  "Press New workspace, pick the game and add the mods you load with it.",
  "Click a workspace's card to open it.",
];

export const LIBRARY_HELP: HelpSection[] = [
  {
    heading: "Workspaces",
    text: "A card is one workspace: an install of a game and the mods you load with it. Click it to open it. Its menu launches the game, opens its settings, or removes it from PMT, which leaves every mod's folder on disk.",
  },
  {
    heading: "Installs",
    text: "Installs, beside a game's name, lists the installs PMT has and those Steam knows. Add one, pick another folder for one that moved, or delete one that no workspace uses.",
  },
  {
    heading: "The game's documentation",
    text: "The open workspace's card says whose documentation of the game PMT reads. Press it for the steps that make the game write its own.",
  },
  {
    heading: "Reset all PMT data",
    text: "In the status bar. It takes every install and workspace out of PMT and deletes what PMT read of them. The games, the mods and the agent folders stay.",
  },
];
