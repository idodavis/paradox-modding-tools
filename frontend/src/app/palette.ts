import type { ListedCommand } from "@/app/commands";
import { HELP_WORDS } from "@/app/help";
import type { Page } from "@/app/pages";
import { SettingControl } from "@services/app";
import type { Setting } from "@services/app";
import type { Workspace } from "@services/workspace";

/** One row of the palette: what the search finds, and what picking it runs. */
export interface PaletteItem {
  /** Names the item among every group's, as "command:settings.open". */
  id: string;
  label: string;
  icon: string;
  /** What the search also finds the item by, beside its label. */
  words: string;
  /** What stands at the row's right: where the item is from, or why it is off. */
  suffix: string;
  shortcuts: string[];
  isOff: boolean;
  /** The setting a switch's row changes in place. Picking such a row leaves the palette open. */
  switched?: Setting;
  run: () => unknown;
}

/** What the palette's groups list their items from. */
export interface PaletteSources {
  commands: ListedCommand[];
  /** The ids of the commands used last, the newest first. */
  recentIds: string[];
  pages: Page[];
  workspaces: Workspace[];
  /** The id of the open workspace, and "" where none is open. */
  workspaceId: string;
  settings: Setting[];
  runCommand: (id: string) => unknown;
  showPage: (page: Page) => unknown;
  enterWorkspace: (id: string) => unknown;
  /** Switches a setting that is a switch, and opens Settings at the row of any other. */
  pickSetting: (setting: Setting) => unknown;
  openHelp: () => unknown;
}

/** The mark that narrows the search to commands, pages, workspaces and settings. */
export const COMMAND_PREFIX = ">";

/** The id of the group a command hands the palette to open a workspace from. */
export const WORKSPACES_GROUP = "workspaces";

function listCommand(sources: PaletteSources, listed: ListedCommand): PaletteItem {
  return {
    id: `command:${listed.command.id}`,
    label: listed.command.label,
    icon: listed.command.icon,
    words: "",
    suffix: listed.failure,
    shortcuts: listed.shortcuts,
    isOff: listed.failure !== "",
    run: () => sources.runCommand(listed.command.id),
  };
}

/** One group of the palette. */
interface PaletteGroup {
  id: string;
  label: string;
  /** The mark that, typed first, narrows the search to the groups that have it. */
  prefix: string;
  list: (sources: PaletteSources) => PaletteItem[];
}

/** The palette's groups, in the order it shows them where nothing is typed. */
export const PALETTE_GROUPS: PaletteGroup[] = [
  {
    id: "recent",
    label: "Recently used",
    prefix: COMMAND_PREFIX,
    list: (sources) =>
      sources.recentIds
        .map((id) => sources.commands.find((listed) => listed.command.id === id))
        .filter((listed) => listed !== undefined)
        .map((listed) => listCommand(sources, listed)),
  },
  {
    id: "settings",
    label: "Settings",
    prefix: COMMAND_PREFIX,
    list: (sources) =>
      sources.settings.map((setting) => ({
        id: `setting:${setting.key}`,
        label: setting.label,
        icon: "i-lucide-sliders-horizontal",
        words: `${setting.description} ${setting.words}`,
        suffix: setting.heading,
        shortcuts: [],
        isOff: false,
        switched: setting.control === SettingControl.ControlSwitch ? setting : undefined,
        run: () => sources.pickSetting(setting),
      })),
  },
  {
    id: "commands",
    label: "Commands",
    prefix: COMMAND_PREFIX,
    list: (sources) =>
      sources.commands
        .filter((listed) => !sources.recentIds.includes(listed.command.id))
        .map((listed) => listCommand(sources, listed)),
  },
  {
    id: "pages",
    label: "Pages",
    prefix: COMMAND_PREFIX,
    list: (sources) =>
      sources.pages.map((page) => ({
        id: `page:${page.name}`,
        label: page.title,
        icon: page.icon,
        words: "",
        suffix: "",
        shortcuts: [],
        isOff: false,
        run: () => sources.showPage(page),
      })),
  },
  {
    id: WORKSPACES_GROUP,
    label: "Workspaces",
    prefix: COMMAND_PREFIX,
    list: (sources) =>
      sources.workspaces.map((workspace) => ({
        id: `workspace:${workspace.id}`,
        label: workspace.name,
        icon: workspace.id === sources.workspaceId ? "i-lucide-check" : "i-lucide-folder",
        words: workspace.game,
        suffix: workspace.openError,
        shortcuts: [],
        isOff: false,
        run: () => sources.enterWorkspace(workspace.id),
      })),
  },
  {
    id: "help",
    label: "Help",
    prefix: "",
    list: (sources) =>
      HELP_WORDS.map((helpWord) => ({
        id: `help:${helpWord.word}`,
        label: helpWord.word,
        icon: "i-lucide-circle-help",
        words: helpWord.meaning,
        suffix: "Words PMT uses",
        shortcuts: [],
        isOff: false,
        run: () => sources.openHelp(),
      })),
  },
];

/**
 * Returns the mark a typed text begins with and the words after it. The marks are the groups'
 * prefixes, and "@" and "#", the definitions' and the localization keys', which no group has yet.
 */
export function splitTyped(typed: string) {
  const prefix = [COMMAND_PREFIX, "@", "#"].find((mark) => typed.startsWith(mark)) ?? "";

  return { prefix, words: typed.slice(prefix.length).trim() };
}
