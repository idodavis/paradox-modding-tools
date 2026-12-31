export const HEALTH_START = [
  "Compatibility shows how your mods touch the same definitions and files.",
  "Mods shows whether each mod is sound on its own, and Error Log what the game's last run logged.",
  "Each panel lists its worst rows first. Open a panel for its view; the rail on the left switches between them.",
];

export const HEALTH_HELP = [
  {
    heading: "The Summary",
    text: "The summary has three panels, one for each question: Compatibility, how the mods touch the same definitions and files; Mods, whether each mod is sound on its own; and Error Log, what the game's last run logged. Each lists its worst rows first. Open a panel for its view; the rail on the left switches between them, and its edge drags to make it wider.",
  },
  {
    heading: "Severities",
    text: "Every row is critical, an error, a warning or info, by how much the game loses. Critical means the game loses a whole file, folder, definition or mod: it never reads it, or keeps another copy. An error means the game skips one statement, line or value and keeps running, so the mod plays while that part of it is lost. A warning may be fine, or only shows a player the wrong text. Info is only how things are, and is folded until you open it.",
  },
  {
    heading: "Checks",
    text: "Within a severity, rows are grouped by the check that found them, each with its count; a severity with several checks opens folded, so it reads as its list of checks. Each row's badge names its check, and the checks menu keeps only the checks you pick.",
  },
  {
    heading: "Compatibility",
    text: "Compatibility shows the load order. How the Game Picks a Copy, at its top, says for this workspace's game which copy the game keeps and what the load order can change. Drag the order's chips to preview another order without saving it; the page then lists the definitions that change hands, Save as workspace order keeps it, and Back to the workspace order drops it. A row opens beside the list with each copy, whether the game uses it and why, and Compare the two puts them side by side. Where the load order decides a conflict and another order would fix it, Try this order previews it. A row's menu can ignore the conflicts between two mods; Stop ignoring brings them back.",
  },
  {
    heading: "A Mod's View",
    text: "A mod's view says which of the workspace's mods it is judged with, counts what it holds, filters its problems by topic, and shows each language's share of its localization keys. Write the missing keys adds the keys a language lacks to its files, with the base language's text as the placeholder. A problem the game also logged says so.",
  },
  {
    heading: "Error Log",
    text: "The error log lists the lines from your mods apart from the game's own, by mod or by message, with repeats folded. Each line says why it is a mod's. Open error.log opens the log in Code as it was when you opened it; the tab does not follow the game's later writes. Live means the list follows the log while the workspace is open.",
  },
  {
    heading: "External Mods",
    text: "External mods: add subscribed Workshop mods, or copies of other people's mods, as external mods to check your mods against them. PMT keeps an external mod read only, never publishes it, and keeps it out of your totals.",
  },
];
