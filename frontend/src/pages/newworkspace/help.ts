import type { HelpSection } from "@/app/pages";

export const NEW_WORKSPACE_STEPS = [
  "Pick the game. PMT adds the install Steam knows, or you add its folder.",
  "Add the mods you load, or make a new one, and drag them into load order.",
  "Name the workspace and press Make.",
];

export const NEW_WORKSPACE_HELP: HelpSection[] = [
  {
    heading: "Mods",
    text: "Add mods lists the launcher's playsets, your mod folder and the Workshop's downloads. A Workshop mod is external: PMT reads it and never changes or publishes it.",
  },
  {
    heading: "A new mod",
    text: "What it makes, at the right, lists every folder and file before anything is written. Untick a folder you do not need.",
  },
  {
    heading: "Worth a look",
    text: "Lists the mods made for another version of the game than your install's, and the mods a playset has switched off.",
  },
];
