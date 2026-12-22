import type { HelpSection } from "@/app/pages";

export const WORKBENCH_STEPS = [
  "Open a folder of one of your mods in the explorer, and click a file to read it.",
  "Double click a file, or type in it, to keep its tab. Ctrl S saves it.",
  "Right click a file or a tab for what can be done with it.",
];

export const WORKBENCH_HELP: HelpSection[] = [
  {
    heading: "The explorer",
    text: "Workspace lists the agent folder and your mods, in load order. External mods and Game files are read only. A file's menu renames, moves, copies and deletes it, and Ctrl Z takes the last of those back. A deleted file goes to PMT's trash.",
  },
  {
    heading: "Tabs",
    text: "A click opens a file in a preview tab, in italics, which the next file takes over. A double click or an edit keeps it. Drag a tab along the strip, onto a side of an editor to split it, or out of the app window for an app window of its own.",
  },
  {
    heading: "Unsaved text",
    text: "A dot on a tab means unsaved text. PMT keeps it until you save it or let it go, and asks before it would be lost. A file another program changed under unsaved text asks which of the two to keep.",
  },
  {
    heading: "Comparing",
    text: "A tab's menu compares its file with the game's copy or with a file you selected before. The compare steps through the changes, and shows the two side by side or as one text.",
  },
];
