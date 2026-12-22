import type { HelpSection } from "@/app/pages";

/** A term PMT uses that a new modder may not know, with its meaning. */
export interface HelpTerm {
  term: string;
  meaning: string;
}

/** The terms Help explains, in the order a new modder meets them. */
export const HELP_TERMS: HelpTerm[] = [
  {
    term: "install",
    meaning: "A game's installation folder on this computer. PMT reads it and never changes it.",
  },
  {
    term: "workspace",
    meaning:
      "One install and the mods you load with it, in their load order. PMT reads them together, as the game does.",
  },
  {
    term: "load order",
    meaning:
      "The order the game reads your mods in, after its own files. Where two mods have the same file, the later one's is used.",
  },
  {
    term: "game files",
    meaning:
      "The game's own files, sometimes called vanilla. They are read only: a mod overrides them in whole or in part.",
  },
  {
    term: "database",
    meaning:
      "One folder (usually) of the game's script and the game concept it defines, containing one or many entries such as trade-goods or events.",
  },
  {
    term: "definition",
    meaning:
      "One named entry of a database, a single trait or one event, along with its block of code.",
  },
  {
    term: "scope",
    meaning:
      "What a line of script acts on, as a character or a country. An effect or a trigger works only in certain scopes.",
  },
];

/** The help of the frame itself, which Help shows on every page. */
export const FRAME_HELP: HelpSection[] = [
  {
    heading: "The top bar",
    text: "The logo opens the Library. Beside it you switch workspaces, and each tab is a page of the open workspace. A tab's menu opens its page in an app window of its own.",
  },
  {
    heading: "Search",
    text: "Ctrl K finds a setting, a command, a term of Help, a definition, a text or a file. Type > first for commands, settings and workspaces alone, @ for definitions and # for localization keys. A command that does not apply now is listed, off, with why.",
  },
  {
    heading: "Settings",
    text: "Ctrl , opens Settings over any page.",
  },
  {
    heading: "The status bar",
    text: "At the left is the install's game and version, with when PMT last scanned it: its menu scans it again or gets the game's documentation, and the button beside it launches the game. At the right are the jobs that run, the app windows open, the bulb with the tips and this page's help, and PMT's version, which opens Releases.",
  },
];
