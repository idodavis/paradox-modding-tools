import type { HelpSection } from "@/app/pages";

/** A word PMT uses that a new modder may not know, with its meaning. */
interface HelpWord {
  word: string;
  meaning: string;
}

/** The words Help explains, in the order a new modder meets them. */
export const HELP_WORDS: HelpWord[] = [
  {
    word: "install",
    meaning: "A game's installation folder on this computer. PMT reads it and never changes it.",
  },
  {
    word: "workspace",
    meaning:
      "One install and the mods you load with it, in their load order. PMT reads them together, as the game does.",
  },
  {
    word: "load order",
    meaning:
      "The order the game reads your mods in, after its own files. Where two mods have the same file, the later one's is used.",
  },
  {
    word: "game files",
    meaning:
      "The game's own files, sometimes called vanilla. They are read only: a mod overrides them in whole or in part.",
  },
  {
    word: "database",
    meaning:
      "One folder (usually) of the game's script and the game concept it defines, containing one or many entries such as trade-goods or events.",
  },
  {
    word: "definition",
    meaning:
      "One named entry of a database, a single trait or one event, along with its block of code.",
  },
  {
    word: "scope",
    meaning:
      "What a line of script acts on, as a character or a country. An effect or a trigger works only in certain scopes.",
  },
];

/** The help of the frame itself, which Help shows on every page. */
export const FRAME_HELP: HelpSection[] = [
  {
    heading: "The top bar",
    text: "The logo opens the Library. Beside it you switch workspaces, and each tab is a page of the open workspace. A tab's menu opens its page in a window of its own.",
  },
  {
    heading: "Search",
    text: "Ctrl K finds a setting, a command or a help page by any of its words. Type > first for commands alone. A command that does not apply now is listed, off, with why.",
  },
  {
    heading: "Settings",
    text: "Ctrl , opens Settings over any page. Every change saves as you make it. A setting is everyone's, and its row's menu sets it again for the open workspace alone.",
  },
  {
    heading: "The status bar",
    text: "At the left is the install's game and version, with when PMT last scanned it. At the right are the jobs that run, the bulb that switches the tips, and PMT's version, which opens Releases.",
  },
];
