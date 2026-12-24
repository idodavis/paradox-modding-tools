import type { Frame, ListedCommand } from "@/app/commands";
import type { HelpTerm } from "@/app/help";
import { findFileIcon } from "@/lib/fileIcons";
import { findDatabaseIcon, findGameIcon } from "@/lib/game";
import { shiftRanges } from "@/lib/match";
import { splitPath } from "@/lib/path";
import type { Site } from "@internal/document";
import type { File } from "@internal/files";
import type { Range } from "@internal/jomini";
import type { Definition } from "@internal/loadorder";
import type { Hit } from "@internal/match";
import { SettingControl } from "@services/app";
import type { Setting, SettingKey } from "@services/app";
import type { Workspace } from "@services/workspace";

/** What a button of the palette's foot does with the row picked, under the button's words. */
export interface PaletteAct {
  label: string;
  run: () => unknown;
  /** Whether the palette stays open after it, as for a switch flipped in place. */
  keepsOpen?: boolean;
}

/** One part of a row's second line, as a definition's database, its key or its file. */
interface PaletteDetail {
  text: string;
  /** Whether it is drawn in the code font, as a key. */
  isCode?: boolean;
  /** Whether it stands brighter than the rest of the line, as a database's name. */
  isToned?: boolean;
  ranges?: Range[];
}

/** One row of the palette: what the search finds, and what picking it runs. */
export interface PaletteItem {
  /** Names the item among every group's, as "command:settings.open". */
  id: string;
  label: string;
  /** Where what is typed fits the label. */
  ranges?: Range[];
  /** The origin a file is of, which stands after the label in its origin color. */
  origin?: { name: string; color: string };
  /** What stands dim after the label on its line, as a file's folder. */
  suffix?: string;
  icon: string;
  /** The address of the picture that stands in the icon's place, at a picture's size. */
  picture?: string;
  /** The address of the picture that stands in the icon's place, at the icon's size. */
  iconPicture?: string;
  /** What Go matches the item by beside its label, in a group that Go does not find. */
  searchText?: string;
  /** The parts of the second line, which stand joined by dots. */
  details?: PaletteDetail[];
  /** The key caps of its first shortcut. */
  shortcut?: string[];
  disabled?: boolean;
  /** The setting the row changes in place, by a switch or a list of choices. */
  setting?: Setting;
  act: PaletteAct;
  otherAct?: PaletteAct;
}

/** One group of the palette. */
export interface PaletteGroup {
  id: string;
  label: string;
  /** What one of its items is, for the row that says how many more it has, as "3 more settings". */
  noun: string;
  /** The marks it is in view under, typed first, with "" for none. */
  marks: string[];
  /** Whether Go finds its items for what is typed, where the others are matched by their label. */
  isFound: boolean;
}

/** The id of the group a command hands the palette to open a workspace from. */
export const WORKSPACES_GROUP = "workspaces";

/** The id of the group a command hands the palette to open a file from. */
export const FILES_GROUP = "files";

/** The palette's groups, in the order it shows them. */
export const PALETTE_GROUPS: PaletteGroup[] = [
  { id: "settings", label: "Settings", noun: "setting", marks: ["", ">"], isFound: false },
  { id: "commands", label: "Commands", noun: "command", marks: ["", ">"], isFound: false },
  { id: WORKSPACES_GROUP, label: "Workspaces", noun: "workspace", marks: [">"], isFound: false },
  { id: "help", label: "Help", noun: "term", marks: [""], isFound: false },
  { id: "definitions", label: "Definitions", noun: "definition", marks: ["", "@"], isFound: true },
  { id: "texts", label: "Texts that say it", noun: "text", marks: [""], isFound: true },
  { id: "keys", label: "Localization keys", noun: "localization key", marks: ["#"], isFound: true },
  { id: FILES_GROUP, label: "Files", noun: "file", marks: [""], isFound: true },
];

/** A mark that narrows the search where typed first. */
interface PaletteMark {
  prefix: string;
  /** What it narrows to, as the foot names it. */
  label: string;
  /** What the palette says while the mark is typed alone. */
  hint: string;
}

/** The marks that narrow the search where typed first. */
export const PALETTE_MARKS: PaletteMark[] = [
  { prefix: ">", label: "commands", hint: "Type a command, a setting or a workspace." },
  { prefix: "@", label: "definitions", hint: "Type a definition's title or key." },
  { prefix: "#", label: "localization keys", hint: "Type a localization key or its text." },
];

/** Returns the mark a typed text begins with, "" where it begins with none, and the words after it. */
export function splitTyped(typed: string) {
  const prefix = PALETTE_MARKS.find((mark) => typed.startsWith(mark.prefix))?.prefix ?? "";

  return { prefix, words: typed.slice(prefix.length).trim() };
}

/** Shows a file in Code, at a range of it where one is given. */
type OpenFile = (path: string, range?: Range) => unknown;

/**
 * Returns the row of a definition Go found: its title, then its database, its key and its file.
 * One with no copy has none.
 */
export function makeDefinitionItem(
  { choice, ranges }: Hit<Definition>,
  nameDatabase: (key: string) => string,
  describeFile: (path: string) => string,
  openFile: OpenFile,
  overrideAt: (site: Site) => unknown,
): PaletteItem[] {
  const site = choice.copies?.at(0)?.site;
  if (site === undefined) {
    return [];
  }

  // Go gives where the search fits the title, then where it fits the key.
  const [titleRanges, keyRanges] = [ranges?.at(0) ?? [], ranges?.at(1) ?? []];
  const key = { text: choice.key, isCode: true, ranges: keyRanges };

  return [
    {
      id: `definition:${choice.database}:${choice.key}`,
      label: choice.title || choice.key,
      ranges: choice.title ? titleRanges : keyRanges,
      icon: findDatabaseIcon(choice.database),
      details: [
        { text: nameDatabase(choice.database), isToned: true },
        ...(choice.title ? [key] : []),
        { text: describeFile(site.path) },
      ],
      act: openAct(openFile, site),
      otherAct: choice.canOverride
        ? { label: "Override in a mod…", run: () => overrideAt(site) }
        : undefined,
    },
  ];
}

/**
 * Returns the row of a text Go found under "Texts that say it": the title of the definition it is
 * the text of, then that definition's database and the text. A text of no definition stands under
 * its own first line, with its key.
 */
export function makeTextItem(
  { choice, ranges }: Hit<Definition>,
  nameDatabase: (key: string) => string,
  openFile: OpenFile,
): PaletteItem[] {
  const site = choice.copies?.at(0)?.site;
  if (site === undefined) {
    return [];
  }

  const owner = choice.textOf;
  const said = (choice.title ?? "").split("\n", 1)[0] ?? "";
  const saidRanges = (ranges?.at(0) ?? []).filter((range) => range.endLineNumber === 1);
  const label = owner ? owner.title || owner.key : said;
  // The quote stands after its opening mark, and not where it says what the label does.
  const quote = { text: `“${said}”`, ranges: shiftRanges(saidRanges, -1) };

  return [
    {
      id: `text:${choice.key}`,
      label,
      ranges: owner ? [] : saidRanges,
      icon: "i-lucide-quote",
      details: owner
        ? [
            { text: nameDatabase(owner.database), isToned: true },
            ...(said === label ? [] : [quote]),
          ]
        : [{ text: choice.key, isCode: true, ranges: ranges?.at(1) ?? [] }],
      act: openAct(openFile, site),
    },
  ];
}

/** Returns the row of a localization key Go found: the key, then its file. */
export function makeLocalizationKeyItem(
  { choice, ranges }: Hit<Definition>,
  describeFile: (path: string) => string,
  openFile: OpenFile,
): PaletteItem[] {
  const site = choice.copies?.at(0)?.site;
  if (site === undefined) {
    return [];
  }

  return [
    {
      id: `key:${choice.key}`,
      label: choice.key,
      ranges: ranges?.at(1) ?? [],
      suffix: describeFile(site.path),
      icon: "i-lucide-languages",
      act: openAct(openFile, site),
    },
  ];
}

/** Returns the row of a file Go found: its name, then its origin and its folder. */
export function makeFileItem(
  { choice, ranges }: Hit<File>,
  origin: PaletteItem["origin"],
  openFile: OpenFile,
): PaletteItem {
  const { name } = splitPath(choice.path);

  return {
    id: `file:${choice.path}`,
    label: name,
    // The search fits the relative path, of which the label is the end.
    ranges: shiftRanges(ranges?.at(0) ?? [], choice.relativePath.length - name.length),
    origin,
    suffix: splitPath(choice.relativePath).parent,
    icon: "i-lucide-file",
    iconPicture: findFileIcon(choice.path),
    act: { label: "Open in Code", run: () => openFile(choice.path) },
  };
}

/** Returns the row of a command, off with why where it does not apply now. */
export function makeCommandItem(
  { command, kbds, failure }: ListedCommand,
  runCommand: (id: string) => unknown,
): PaletteItem {
  return {
    id: `command:${command.id}`,
    label: command.label,
    icon: command.icon,
    details: failure ? [{ text: failure }] : undefined,
    shortcut: kbds,
    disabled: failure !== "",
    act: { label: "Run", run: () => runCommand(command.id) },
  };
}

/**
 * Returns the row of a setting. A switch is flipped by picking its row, and a list of choices is
 * changed in its row; any other setting is shown in Settings.
 */
export function makeSettingItem(
  setting: Setting,
  writeSetting: (key: SettingKey, value: unknown) => unknown,
  openSettings: (key: string) => unknown,
): PaletteItem {
  const isSwitch = setting.control === SettingControl.ControlSwitch;
  const show = { label: "Show in Settings", run: () => openSettings(setting.key) };
  const flip = {
    label: setting.value ? "Turn off" : "Turn on",
    run: () => writeSetting(setting.key, !setting.value),
    keepsOpen: true,
  };

  return {
    id: `setting:${setting.key}`,
    label: setting.label,
    icon: "i-lucide-sliders-horizontal",
    searchText: `${setting.description} ${setting.words}`,
    details: [{ text: setting.description }],
    setting: isSwitch || setting.control === SettingControl.ControlChoice ? setting : undefined,
    act: isSwitch ? flip : show,
    otherAct: isSwitch ? show : undefined,
  };
}

/** Returns the row of a workspace, which says where it is the one open or why it does not open. */
export function makeWorkspaceItem(
  workspace: Workspace,
  isOpen: boolean,
  enterWorkspace: (id: string) => unknown,
): PaletteItem {
  const status = workspace.openError || (isOpen ? "Open now" : "");

  return {
    id: `workspace:${workspace.id}`,
    label: workspace.name,
    icon: "i-lucide-folder",
    picture: findGameIcon(workspace.game),
    searchText: workspace.game,
    details: status ? [{ text: status }] : undefined,
    disabled: isOpen,
    act: { label: "Open", run: () => enterWorkspace(workspace.id) },
  };
}

/** Returns the row of a term of Help, which opens Help at its terms. */
export function makeHelpItem(
  { term, meaning }: HelpTerm,
  openHelp: Frame["openHelp"],
): PaletteItem {
  return {
    id: `help:${term}`,
    label: term,
    icon: "i-lucide-circle-help",
    searchText: meaning,
    details: [{ text: meaning }],
    act: { label: "Open Help", run: () => openHelp("terms") },
  };
}

function openAct(openFile: OpenFile, site: Site) {
  return { label: "Open in Code", run: () => openFile(site.path, site.range) };
}
