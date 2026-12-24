import { Window } from "@wailsio/runtime";

import type { PaletteGroup } from "@/app/palette";
import { router } from "@/app/router";
import type { useWorkbenchStore } from "@/stores/workbench";
import { ID } from "@internal/install";
import { SettingKey, SplitSide } from "@services/app";
import type { Tab } from "@services/app";
import { Service as WorkspaceService } from "@services/workspace";
import type { Install, OpenWorkspace } from "@services/workspace";

/** What a command's tests ask about, as it is when they are asked. */
export interface CommandContext {
  openWorkspace: OpenWorkspace | null;
  /** The open workspace's install, and undefined where none is open or PMT has it no longer. */
  install: Install | undefined;
  /** Whether PMT has that install and its folder is there. */
  isInstallFound: boolean;
  /** The name of the page this app window shows, and "" where it shows none. */
  page: string;
  /** The tab the user works in, in this app window, and undefined where it has none. */
  activeTab: Tab | undefined;
}

/** A list the palette shows alone for one to be picked, as the mod to write in. */
export interface PickedList extends Pick<PaletteGroup, "id" | "label" | "noun"> {
  items: () => { id: string; label: string; run: () => unknown }[];
}

/** The acts of the frame that a command runs. */
export interface Frame {
  /** Opens the palette with a text typed, as ">" for the commands alone. */
  openPalette: (typed: string) => void;
  /** Opens the palette on the workspaces alone, to open one. */
  pickWorkspace: () => void;
  /** Opens the palette on the open workspace's files alone, to open one. */
  pickFile: () => void;
  /** Opens the palette on a list of the caller's alone, to pick one of its items. */
  pickFrom: (asked: PickedList) => void;
  /** Opens Settings at a setting's row by its key, or at its first page for "". */
  openSettings: (key: string) => void;
  /** Opens Help at its top, or at the words PMT uses for "terms". */
  openHelp: (shown?: "terms") => void;
  /** Opens How a mod works on a game by its id, with the name of the user's mod. Both may be "". */
  openModWorks: (game: ID, modName: string) => void;
  /** Opens the steps that make the game write its dumps. */
  openDumpsGuide: () => void;
  openReleases: () => void;
  openLicenses: () => void;
  /** Switches between light and dark, and keeps the contrast. */
  switchMode: () => void;
  switchTips: () => void;
  copyBugReport: () => unknown;
  /** Opens a new issue of PMT's tracker, with the bug report filled in. */
  reportBug: () => unknown;
  /** Asks about the unsaved text before it is left, and returns whether to go on. */
  leaveUnsavedTexts: () => Promise<boolean>;
}

/** A test of whether a command applies now, with the sentence said where it does not. */
interface CommandTest {
  name: string;
  /** The name of the page the test asks to be shown, and "" where it asks for none. */
  page: string;
  failure: string;
  /** Whether it passes, where it asks for no page. */
  passes?: (context: CommandContext) => boolean;
}

const COMMAND_TESTS = [
  {
    name: "workspaceOpen",
    page: "",
    failure: "No workspace is open.",
    passes: (context) => context.openWorkspace !== null,
  },
  {
    name: "installFound",
    page: "",
    failure: "The install's folder was not found.",
    passes: (context) => context.isInstallFound,
  },
  { name: "codeShown", page: "workbench", failure: "Code is not the page shown." },
  {
    name: "tabActive",
    page: "",
    failure: "No tab is open.",
    passes: (context) => context.activeTab !== undefined,
  },
] as const satisfies CommandTest[];

/** One command: what the palette, a menu or a shortcut runs. */
export interface Command {
  id: string;
  label: string;
  icon: string;
  /** Up to two shortcuts, each its keys in the order ctrl, meta, alt, shift: "ctrl_shift_p". */
  shortcuts: string[];
  /** Whether its shortcuts also run it from a shell, which keeps every other key. */
  runsFromShell?: boolean;
  /** Whether its shortcuts act on the editor alone, so that they do nothing in a text box. */
  isOfEditor?: boolean;
  /** The tests it applies by, all of which must pass. */
  tests: (typeof COMMAND_TESTS)[number]["name"][];
  run: (frame: Frame, context: CommandContext) => unknown;
}

/** The frame's own commands, and Code's. */
export const COMMANDS: Command[] = [
  {
    id: "palette.open",
    label: "Search and commands",
    icon: "i-lucide-search",
    shortcuts: ["ctrl_k", "ctrl_shift_p"],
    runsFromShell: true,
    tests: [],
    run: (frame) => frame.openPalette(""),
  },
  {
    id: "workspace.open",
    label: "Open a workspace…",
    icon: "i-lucide-folder-open",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.pickWorkspace(),
  },
  {
    id: "workspace.create",
    label: "New workspace…",
    icon: "i-lucide-plus",
    shortcuts: [],
    tests: [],
    run: () => router.push({ name: "newworkspace" }),
  },
  {
    id: "mod.create",
    label: "New mod…",
    icon: "i-lucide-file-plus",
    shortcuts: [],
    tests: [],
    run: () => router.push({ name: "newworkspace", query: { mods: "new" } }),
  },
  {
    id: "workspace.rescan",
    label: "Rescan the install",
    icon: "i-lucide-refresh-cw",
    shortcuts: [],
    tests: ["workspaceOpen", "installFound"],
    run: (_frame, context) => WorkspaceService.RescanInstall(context.install?.id ?? ""),
  },
  {
    id: "workspace.launch",
    label: "Launch the game in debug mode",
    icon: "i-lucide-play",
    shortcuts: [],
    tests: ["workspaceOpen", "installFound"],
    run: (_frame, context) => WorkspaceService.LaunchGame(context.install?.id ?? ""),
  },
  {
    id: "dumps.guide",
    label: "Get the game's documentation",
    icon: "i-lucide-book-open-text",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.openDumpsGuide(),
  },
  {
    id: "settings.open",
    label: "Settings",
    icon: "i-lucide-sliders-horizontal",
    shortcuts: ["ctrl_,"],
    tests: [],
    run: (frame) => frame.openSettings(""),
  },
  {
    id: "settings.theme",
    label: "Theme…",
    icon: "i-lucide-palette",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.openSettings(SettingKey.ThemeSetting),
  },
  {
    id: "settings.mode",
    label: "Switch between light and dark",
    icon: "i-lucide-sun-moon",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.switchMode(),
  },
  {
    id: "settings.shortcuts",
    label: "Keyboard shortcuts",
    icon: "i-lucide-keyboard",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.openSettings(SettingKey.ShortcutsSetting),
  },
  {
    id: "settings.tips",
    label: "Switch the tips for new modders",
    icon: "i-lucide-lightbulb",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.switchTips(),
  },
  {
    id: "help.open",
    label: "Help",
    icon: "i-lucide-circle-help",
    shortcuts: ["f1"],
    tests: [],
    run: (frame) => frame.openHelp(),
  },
  {
    id: "help.modWorks",
    label: "How a mod works",
    icon: "i-lucide-layers",
    shortcuts: [],
    tests: [],
    run: (frame, context) => frame.openModWorks(context.openWorkspace?.game ?? ID.$zero, ""),
  },
  {
    id: "help.releases",
    label: "Releases",
    icon: "i-lucide-tag",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.openReleases(),
  },
  {
    id: "help.licenses",
    label: "Licenses",
    icon: "i-lucide-scale",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.openLicenses(),
  },
  {
    id: "help.copyBugReport",
    label: "Copy the bug report",
    icon: "i-lucide-clipboard-list",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.copyBugReport(),
  },
  {
    id: "help.bugReport",
    label: "Report a bug",
    icon: "i-lucide-bug",
    shortcuts: [],
    tests: [],
    run: (frame) => frame.reportBug(),
  },
  {
    id: "appWindow.reload",
    label: "Reload the app window",
    icon: "i-lucide-rotate-cw",
    shortcuts: [],
    tests: [],
    run: async (frame) => (await frame.leaveUnsavedTexts()) && Window.Reload(),
  },
  {
    id: "text.save",
    label: "Save the file",
    icon: "i-lucide-save",
    shortcuts: ["ctrl_s"],
    tests: ["codeShown", "tabActive"],
    run: () => runInCode((workbenchStore) => workbenchStore.saveActiveText()),
  },
  {
    id: "text.saveAll",
    label: "Save all files",
    icon: "i-lucide-save-all",
    shortcuts: ["ctrl_alt_s"],
    tests: ["codeShown"],
    run: () => runInCode((workbenchStore) => workbenchStore.saveUnsavedTexts()),
  },
  {
    id: "text.format",
    label: "Format document",
    icon: "i-lucide-align-left",
    shortcuts: ["alt_shift_f"],
    tests: ["codeShown", "tabActive"],
    run: () => runInCode((workbenchStore) => workbenchStore.formatActiveText()),
  },
  {
    id: "tab.close",
    label: "Close the tab",
    icon: "i-lucide-x",
    shortcuts: ["ctrl_w"],
    isOfEditor: true,
    tests: ["codeShown", "tabActive"],
    run: () => runInCode((workbenchStore) => workbenchStore.closeActiveTab()),
  },
  {
    id: "editorGroup.split",
    label: "Split the editor to the right",
    icon: "i-lucide-columns-2",
    shortcuts: ["ctrl_\\"],
    tests: ["codeShown", "tabActive"],
    run: () => runInCode((workbenchStore) => workbenchStore.splitActiveGroup(SplitSide.SideRight)),
  },
  {
    id: "site.back",
    label: "Go back",
    icon: "i-lucide-arrow-left",
    shortcuts: ["alt_arrowleft"],
    isOfEditor: true,
    tests: ["codeShown"],
    run: () => runInCode((workbenchStore) => workbenchStore.stepSite(-1)),
  },
  {
    id: "site.forward",
    label: "Go forward",
    icon: "i-lucide-arrow-right",
    shortcuts: ["alt_arrowright"],
    isOfEditor: true,
    tests: ["codeShown"],
    run: () => runInCode((workbenchStore) => workbenchStore.stepSite(1)),
  },
  {
    id: "explorer.show",
    label: "Show the explorer",
    icon: "i-lucide-folder-tree",
    shortcuts: ["ctrl_shift_e"],
    tests: ["codeShown"],
    run: () => runInCode((workbenchStore) => workbenchStore.showSidebarView("explorer")),
  },
  {
    id: "file.find",
    label: "Go to a file…",
    icon: "i-lucide-file-search",
    shortcuts: ["ctrl_p"],
    tests: ["workspaceOpen"],
    run: (frame) => frame.pickFile(),
  },
  {
    id: "search.show",
    label: "Search the files",
    icon: "i-lucide-search",
    shortcuts: ["ctrl_shift_f"],
    tests: ["codeShown"],
    run: () => runInCode((workbenchStore) => workbenchStore.showSearch()),
  },
  {
    id: "sourceControl.show",
    label: "Show source control",
    icon: "i-lucide-git-compare",
    shortcuts: ["ctrl_shift_g"],
    tests: ["codeShown"],
    run: () => runInCode((workbenchStore) => workbenchStore.showSidebarView("sourceControl")),
  },
  {
    id: "panel.toggle",
    label: "Show or hide the panel",
    icon: "i-lucide-panel-bottom",
    shortcuts: ["ctrl_j"],
    runsFromShell: true,
    tests: ["codeShown"],
    run: () =>
      runInCode((workbenchStore) => (workbenchStore.isPanelShown = !workbenchStore.isPanelShown)),
  },
  {
    id: "wiki.toggle",
    label: "Show or hide the Wiki pane",
    icon: "i-lucide-book-open-text",
    shortcuts: ["ctrl_shift_w"],
    tests: ["codeShown"],
    run: () => runInCode((workbenchStore) => workbenchStore.toggleWiki()),
  },
];

/** A command as it is now: its shortcuts, and why it does not apply, "" where it does. */
export interface ListedCommand {
  command: Command;
  shortcuts: string[];
  /** Its first shortcut in words, as the one key cap a menu and the palette draw. */
  kbds: string[];
  failure: string;
}

/** Returns the sentence of the first test a command fails, and "" where the command applies. */
export function findFailure(command: Command, context: CommandContext) {
  const failed = COMMAND_TESTS.find(
    (test) =>
      command.tests.includes(test.name) &&
      !("passes" in test ? test.passes(context) : context.page === test.page),
  );

  return failed?.failure ?? "";
}

/** Returns the name of the one page a command applies on, and "" where it applies on any. */
export function findCommandPage(command: Command) {
  const paged = COMMAND_TESTS.find((test) => test.page !== "" && command.tests.includes(test.name));

  return paged?.page ?? "";
}

/**
 * Returns the keys of a key press as a shortcut is written, "ctrl_shift_p", and "" while only
 * modifier keys are down.
 */
export function toShortcut(event: KeyboardEvent) {
  if (["Control", "Shift", "Alt", "Meta"].includes(event.key)) {
    return "";
  }

  const modifiers = [
    event.ctrlKey && "ctrl",
    event.metaKey && "meta",
    event.altKey && "alt",
    event.shiftKey && "shift",
  ];

  return [...modifiers.filter(Boolean), event.key.toLowerCase()].join("_");
}

/** The keys whose words are not their names with a capital. */
const KEY_WORDS: Record<string, string> = {
  arrowleft: "←",
  arrowright: "→",
  arrowup: "↑",
  arrowdown: "↓",
  escape: "Esc",
  delete: "Del",
};

/** Returns a shortcut in words, as its one key cap shows it: "Ctrl Shift P". */
export function describeShortcut(shortcut: string) {
  return shortcut
    .split("_")
    .map((key) => KEY_WORDS[key] ?? key.charAt(0).toUpperCase() + key.slice(1))
    .join(" ");
}

/**
 * Runs an act of Code's store, which is imported when a command first needs it, so that the frame
 * starts without the editor.
 */
async function runInCode(run: (workbenchStore: ReturnType<typeof useWorkbenchStore>) => unknown) {
  const { useWorkbenchStore: useStore } = await import("@/stores/workbench");

  return run(useStore());
}
