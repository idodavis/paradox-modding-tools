import type { ListedCommand } from "@/app/commands";
import { HELP_WORDS } from "@/app/help";
import type { Page } from "@/app/pages";
import { findGameIcon } from "@/lib/game";
import { shiftRanges } from "@/lib/match";
import { splitPath } from "@/lib/path";
import type { Site } from "@internal/document";
import type { File } from "@internal/files";
import type { Range } from "@internal/jomini";
import type { Definition } from "@internal/loadorder";
import type { Hit } from "@internal/match";
import { SettingControl } from "@services/app";
import type { Setting } from "@services/app";
import type { ListedDatabase } from "@services/editor";
import type { Found } from "@services/search";
import type { Workspace } from "@services/workspace";

/** What a button of the palette's foot does with the row picked, under the button's words. */
interface PaletteAct {
  label: string;
  run: () => unknown;
}

/** One row of the palette: what the search finds, and what picking it runs. */
export interface PaletteItem {
  /** Names the item among every group's, as "command:settings.open". */
  id: string;
  label: string;
  /** Where what is typed fits the label, for an item of a group that Go finds. */
  ranges?: Range[];
  icon: string;
  /** The address of the picture that stands in the icon's place, where the item has one. */
  picture?: string;
  /** What the search also finds the item by, beside its label. */
  words: string;
  /** What stands under the label: what the item is, or why it is off. */
  description: string;
  /** Where what is typed fits the description, for a text that Go finds. */
  descriptionRanges?: Range[];
  shortcuts: string[];
  isOff: boolean;
  /** The setting a switch's row changes in place. Picking such a row leaves the palette open. */
  switched?: Setting;
  /** What picking the row does. */
  act: PaletteAct;
  /** What the row's second button does, where it has one. */
  otherAct?: PaletteAct;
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
  /** The definitions and the localization keys Go found for what is typed, once it has answered. */
  found: Found | undefined;
  /** The files Go found for what is typed, each with where it fits its relative path. */
  foundFiles: Hit<File>[];
  /** The databases of the open workspace, by their keys. */
  databases: Map<string, ListedDatabase>;
  /** Names a file or a folder by its origin and its relative path, as "Main › common/traits". */
  describePath: (path: string) => string;
  /** Shows a file in Code, at a range of it where one is given. */
  openFile: (path: string, range?: Range) => unknown;
  overrideAt: (site: Site) => unknown;
  runCommand: (id: string) => unknown;
  showPage: (page: Page) => unknown;
  enterWorkspace: (id: string) => unknown;
  switchSetting: (setting: Setting) => unknown;
  /** Opens Settings at a setting's row. */
  showSetting: (setting: Setting) => unknown;
  openHelp: () => unknown;
}

/** The mark that narrows the search to commands, pages, workspaces and settings. */
const COMMAND_PREFIX = ">";

/** The marks that narrow the search where typed first, each with what it narrows to. */
export const PALETTE_MARKS = [
  { prefix: COMMAND_PREFIX, label: "commands" },
  { prefix: "@", label: "definitions" },
  { prefix: "#", label: "localization keys" },
];

/** The id of the group a command hands the palette to open a workspace from. */
export const WORKSPACES_GROUP = "workspaces";

/** The id of the group a command hands the palette to open a file from. */
export const FILES_GROUP = "files";

function listDefinition(sources: PaletteSources, { choice, ranges }: Hit<Definition>) {
  const copy = choice.copies?.at(0);
  if (copy === undefined) {
    return [];
  }

  const database = sources.databases.get(choice.database);
  const item: PaletteItem = {
    id: `definition:${choice.database}:${choice.key}`,
    label: choice.title || choice.key,
    // Go gives where the search fits the title, then where it fits the key.
    ranges: ranges?.at(choice.title ? 0 : 1) ?? [],
    icon: database?.iconName ?? "i-lucide-braces",
    words: "",
    description: [
      database?.label ?? choice.database,
      choice.key,
      sources.describePath(copy.site.path),
    ].join(" · "),
    shortcuts: [],
    isOff: false,
    act: { label: "Open in Code", run: () => sources.openFile(copy.site.path, copy.site.range) },
    otherAct: choice.canOverride
      ? { label: "Override in a mod…", run: () => sources.overrideAt(copy.site) }
      : undefined,
  };

  return [item];
}

function listText(sources: PaletteSources, { choice, ranges }: Hit<Definition>) {
  const copy = choice.copies?.at(0);
  if (copy === undefined) {
    return [];
  }

  const owner = choice.textOf;
  // The text's first line stands in quotes, after its owner's database where it has an owner.
  const said = (choice.title ?? "").split("\n", 1)[0] ?? "";
  const before = owner
    ? `${sources.databases.get(owner.database)?.label ?? owner.database} · “`
    : "“";
  const item: PaletteItem = {
    id: `text:${choice.key}`,
    label: owner ? owner.title || owner.key : choice.key,
    ranges: owner ? [] : (ranges?.at(1) ?? []),
    icon: "i-lucide-quote",
    words: "",
    description: `${before}${said}”`,
    descriptionRanges: shiftRanges(
      (ranges?.at(0) ?? []).filter((range) => range.endLineNumber === 1),
      -before.length,
    ),
    shortcuts: [],
    isOff: false,
    act: { label: "Open in Code", run: () => sources.openFile(copy.site.path, copy.site.range) },
  };

  return [item];
}

function listFile(sources: PaletteSources, { choice, ranges }: Hit<File>): PaletteItem {
  const { parent, name } = splitPath(choice.path);

  return {
    id: `file:${choice.path}`,
    label: name,
    // The search fits the relative path, of which the label is the end.
    ranges: shiftRanges(ranges?.at(0) ?? [], choice.relativePath.length - name.length),
    icon: "i-lucide-file",
    words: "",
    description: sources.describePath(parent),
    shortcuts: [],
    isOff: false,
    act: { label: "Open in Code", run: () => sources.openFile(choice.path) },
  };
}

function listCommand(sources: PaletteSources, listed: ListedCommand): PaletteItem {
  return {
    id: `command:${listed.command.id}`,
    label: listed.command.label,
    icon: listed.command.icon,
    words: "",
    description: listed.failure,
    shortcuts: listed.shortcuts,
    isOff: listed.failure !== "",
    act: { label: "Run", run: () => sources.runCommand(listed.command.id) },
  };
}

function listSetting(sources: PaletteSources, setting: Setting): PaletteItem {
  const isSwitch = setting.control === SettingControl.ControlSwitch;
  const show = { label: "Show in Settings", run: () => sources.showSetting(setting) };
  const flip = {
    label: setting.value ? "Turn off" : "Turn on",
    run: () => sources.switchSetting(setting),
  };

  return {
    id: `setting:${setting.key}`,
    label: setting.label,
    icon: "i-lucide-sliders-horizontal",
    words: `${setting.description} ${setting.words}`,
    description: setting.description,
    shortcuts: [],
    isOff: false,
    switched: isSwitch ? setting : undefined,
    act: isSwitch ? flip : show,
    otherAct: isSwitch ? show : undefined,
  };
}

/**
 * One group of the palette. One a caller hands the palette to pick from, as the mods an override
 * may go in, is shown alone, with its label as the search box's words.
 */
export interface PaletteGroup {
  id: string;
  label: string;
  /** What one of its items is, for the row that says how many more it has, as "3 more settings". */
  noun: string;
  /** The mark that, typed first, narrows the search to the groups that have it. */
  prefix: string;
  /** Whether Go finds the group's items: those that fit what is typed alone, the best first. */
  isFound?: boolean;
  list: (sources: PaletteSources) => PaletteItem[];
}

/** The palette's groups, in the order it shows them where nothing is typed. */
export const PALETTE_GROUPS: PaletteGroup[] = [
  {
    id: "definitions",
    label: "Definitions",
    noun: "definition",
    prefix: "@",
    isFound: true,
    list: (sources) =>
      (sources.found?.definitions ?? []).flatMap((hit) => listDefinition(sources, hit)),
  },
  {
    id: "texts",
    label: "Texts that say it",
    noun: "text",
    prefix: "#",
    isFound: true,
    list: (sources) => (sources.found?.texts ?? []).flatMap((hit) => listText(sources, hit)),
  },
  {
    id: FILES_GROUP,
    label: "Files",
    noun: "file",
    prefix: "",
    isFound: true,
    list: (sources) => sources.foundFiles.map((hit) => listFile(sources, hit)),
  },
  {
    id: "recent",
    label: "Recently used",
    noun: "command",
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
    noun: "setting",
    prefix: COMMAND_PREFIX,
    list: (sources) => sources.settings.map((setting) => listSetting(sources, setting)),
  },
  {
    id: "commands",
    label: "Commands",
    noun: "command",
    prefix: COMMAND_PREFIX,
    list: (sources) =>
      sources.commands
        .filter((listed) => !sources.recentIds.includes(listed.command.id))
        .map((listed) => listCommand(sources, listed)),
  },
  {
    id: "pages",
    label: "Pages",
    noun: "page",
    prefix: COMMAND_PREFIX,
    list: (sources) =>
      sources.pages.map((page) => ({
        id: `page:${page.name}`,
        label: page.title,
        icon: page.icon,
        words: "",
        description: "",
        shortcuts: [],
        isOff: false,
        act: { label: "Show", run: () => sources.showPage(page) },
      })),
  },
  {
    id: WORKSPACES_GROUP,
    label: "Workspaces",
    noun: "workspace",
    prefix: COMMAND_PREFIX,
    list: (sources) =>
      sources.workspaces.map((workspace) => ({
        id: `workspace:${workspace.id}`,
        label: workspace.name,
        icon: "i-lucide-folder",
        picture: findGameIcon(workspace.game),
        words: workspace.game,
        description:
          workspace.openError || (workspace.id === sources.workspaceId ? "Open now" : ""),
        shortcuts: [],
        isOff: false,
        act: { label: "Open", run: () => sources.enterWorkspace(workspace.id) },
      })),
  },
  {
    id: "help",
    label: "Help",
    noun: "word",
    prefix: "",
    list: (sources) =>
      HELP_WORDS.map((helpWord) => ({
        id: `help:${helpWord.word}`,
        label: helpWord.word,
        icon: "i-lucide-circle-help",
        words: helpWord.meaning,
        description: helpWord.meaning,
        shortcuts: [],
        isOff: false,
        act: { label: "Open Help", run: () => sources.openHelp() },
      })),
  },
];

/** Returns the mark a typed text begins with, "" where it begins with none, and the words after it. */
export function splitTyped(typed: string) {
  const prefix = PALETTE_MARKS.find((mark) => typed.startsWith(mark.prefix))?.prefix ?? "";

  return { prefix, words: typed.slice(prefix.length).trim() };
}
