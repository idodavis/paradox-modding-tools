import { Window } from "@wailsio/runtime";

import { router } from "@/app/router";
import { readKept, writeKept } from "@/lib/kept";
import { ID } from "@internal/install";
import { Service as WorkspaceService } from "@services/workspace";
import type { Install, OpenWorkspace } from "@services/workspace";

/** What a command's tests ask about, as it is when they are asked. */
export interface CommandFacts {
  openWorkspace: OpenWorkspace | null;
  /** The open workspace's install, and undefined where none is open or PMT has it no longer. */
  install: Install | undefined;
}

/** The acts of the frame that a command runs. */
export interface Frame {
  /** Opens the palette with a text typed, as ">" for the commands alone. */
  openPalette: (typed: string) => void;
  /** Opens the palette on the workspaces alone, to open one. */
  pickWorkspace: () => void;
  /** Opens Settings at a setting's row by its key, or at its first page for "". */
  openSettings: (key: string) => void;
  openHelp: () => void;
  /** Opens How a mod works on a game by its id, with the name of the user's mod. Both may be "". */
  openModWorks: (game: ID, modName: string) => void;
  /** Opens the steps that make the game write its dumps. */
  openDumpsGuide: () => void;
  openReleases: () => void;
  openLicenses: () => void;
  /** Switches between light and dark, and keeps the contrast. */
  switchMode: () => void;
  switchTips: () => void;
  /** Copies what a bug report needs, which the frontend calls "diagnostics". */
  copyBugReport: () => unknown;
  /** Opens a new issue of PMT's tracker, with what a bug report needs filled in. */
  reportBug: () => unknown;
}

/** A test of whether a command applies now, with the sentence said where it does not. */
interface CommandTest {
  name: string;
  failure: string;
  passes: (facts: CommandFacts) => boolean;
}

const COMMAND_TESTS = [
  {
    name: "workspaceOpen",
    failure: "No workspace is open.",
    passes: (facts) => facts.openWorkspace !== null,
  },
  {
    name: "installFound",
    failure: "The install's folder was not found.",
    passes: (facts) => facts.install !== undefined && !facts.install.isMissing,
  },
] as const satisfies CommandTest[];

/** One command: what the palette, a menu or a shortcut runs. */
export interface Command {
  id: string;
  label: string;
  icon: string;
  /** Up to two shortcuts, each written as Nuxt UI writes keys: "ctrl_shift_p". */
  shortcuts: string[];
  /** The tests it applies by, all of which must pass. */
  tests: (typeof COMMAND_TESTS)[number]["name"][];
  run: (frame: Frame, facts: CommandFacts) => unknown;
}

/** The frame's own commands. */
export const COMMANDS: Command[] = [
  {
    id: "palette.open",
    label: "Search and commands",
    icon: "i-lucide-search",
    shortcuts: ["ctrl_k", "ctrl_shift_p"],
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
    run: (_frame, facts) => WorkspaceService.RescanInstall(facts.install?.id ?? ""),
  },
  {
    id: "workspace.launch",
    label: "Launch the game in debug mode",
    icon: "i-lucide-play",
    shortcuts: [],
    tests: ["workspaceOpen", "installFound"],
    run: (_frame, facts) => WorkspaceService.LaunchGame(facts.install?.id ?? ""),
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
    icon: "i-lucide-settings",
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
    run: (frame) => frame.openSettings("appearance.theme"),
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
    run: (frame) => frame.openSettings("keyboard.shortcuts"),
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
    run: (frame, facts) => frame.openModWorks(facts.openWorkspace?.game ?? ID.$zero, ""),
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
    label: "Copy diagnostics",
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
    label: "Reload the window",
    icon: "i-lucide-rotate-cw",
    shortcuts: [],
    tests: [],
    run: () => Window.Reload(),
  },
];

/** A command as it is now: its shortcuts, and why it does not apply, "" where it does. */
export interface ListedCommand {
  command: Command;
  shortcuts: string[];
  failure: string;
}

const RECENT_COMMANDS = "recentCommands";

/** Returns the ids of the five commands used last, the newest first. */
export function listRecentIds() {
  return readKept<string[]>("app", RECENT_COMMANDS, []);
}

/** Keeps a command as the one used last. */
export function keepRecentId(id: string) {
  const others = listRecentIds().filter((other) => other !== id);

  writeKept("app", RECENT_COMMANDS, [id, ...others].slice(0, 5));
}

/** Returns the sentence of the first test a command fails, and "" where the command applies. */
export function findFailure(command: Command, facts: CommandFacts) {
  const failed = COMMAND_TESTS.find(
    (test) => command.tests.includes(test.name) && !test.passes(facts),
  );

  return failed?.failure ?? "";
}

/**
 * Returns a command's shortcuts: those the user changed it to, else its own.
 * @param changed The setting of the shortcuts changed, by a command's id.
 */
export function listShortcuts(command: Command, changed: Record<string, string[]>) {
  return changed[command.id] ?? command.shortcuts;
}

/** Returns the command that keys run, or undefined where they run none. */
export function findShortcutCommand(keys: string, changed: Record<string, string[]>) {
  return COMMANDS.find((command) => listShortcuts(command, changed).includes(keys));
}

/**
 * Returns the keys of a key press as a shortcut is written, "ctrl_shift_p", and "" while only
 * modifier keys are down.
 */
export function writeShortcut(event: KeyboardEvent) {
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
