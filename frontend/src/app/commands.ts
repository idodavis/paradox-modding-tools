/** The command table: each command of the app is one row, shaped as a menu item, with an id and a `when`. */
import type { CommandPaletteGroup, CommandPaletteItem, ContextMenuItem } from "@nuxt/ui";
import { useQueryCache } from "@pinia/colada";
import { useEventBus } from "@vueuse/core";
import { Dialogs } from "@wailsio/runtime";
import { isEqual } from "es-toolkit";
import * as monaco from "monaco-editor/editor/editor.api";
import { computed } from "vue";
import type { LocationQueryRaw } from "vue-router";

import { Format } from "@internal/engine/game/models";
import * as appApi from "@services/app/service";
import * as editorApi from "@services/editor/service";
import type { Change } from "@services/git/models";
import * as git from "@services/git/service";
import * as workspaceApi from "@services/workspace/service";
import type { Fix } from "@services/editor/models";
import type { Place } from "@services/workspace/models";
import AddModsDialog from "@/components/AddModsDialog.vue";
import { pickPath } from "@/components/FileSelector.vue";
import { confirm, copyText, reportError, toast } from "@/lib/feedback";
import { describeItems, nameOf } from "@/lib/file";
import { describeError, list, plural } from "@/lib/format";
import { toAddedMod } from "@/lib/modFields";
import { loadQuery } from "@/lib/query";
import {
  ask,
  findModel,
  flushTexts,
  save,
  saveUnsaved,
  unsavedModels,
  type Model,
} from "@/pages/code/editor/models";
import { COLLECTION } from "@/queries/publish";
import { copiesQuery, placeQuery } from "@/queries/workspace";
import { useAgentStore } from "@/stores/agent";
import { useEditorStore, type Tab } from "@/stores/editor";
import { STAGE, useGitStore } from "@/stores/git";
import { useSettingsStore } from "@/stores/settings";
import { nameLeft, offerUndo, useUndoStore, type Direction } from "@/stores/undo";
import { COMMAND_BUS, useWindowsStore } from "@/stores/windows";
import { useWorkspaceStore, VANILLA } from "@/stores/workspace";

import { isWorkspacePage, type PageName } from "./pages";
import CreateModForm from "./CreateModForm.vue";
import { router } from "./router";
import { BACK_LABEL, IS_MAIN_WINDOW, THIS_ROW, THIS_WINDOW } from "./windows";

/** createMod is the app's one Create a mod dialog, shown over whatever page or dialog is open. */
const createMod = useOverlay().create(CreateModForm);
/** Asks which mods on this computer to add, and answers with them, or with nothing if cancelled. */
export const addModsDialog = useOverlay().create(AddModsDialog);

/** The headings that Settings lists the commands under, in its order. */
export const HEADINGS = ["Files and Tabs", "Views", "Workspaces and Mods", "PMT"] as const;

/** A Command is one command: a menu item whose id names its area, such as `editor.save`. */
export type Command = Omit<CommandPaletteItem, "kbds"> & {
  /** `<area>.<verb>`: editor.save, file.rename, editor.openAlmanac, window.popOut … */
  id: string;
  heading: (typeof HEADINGS)[number];
  /** Whether the command applies now. One that does not is left out of the palette and its shortcut is off. */
  when: () => boolean;
  /** The keys of the command's shortcut, such as meta and K. */
  kbds?: string[];
  /** The keys of a second shortcut. */
  secondKbds?: string[];
};

/** OWN_KEYS holds the commands a focused editor or input handles itself. Their shortcuts are off while typing. */
const OWN_KEYS = new Set(["editor.undo", "editor.redo", "editor.find"]);
/** The commands whose shortcuts work while a dialog is open: those that show the search. */
const SEARCH_COMMANDS = new Set(["palette.open", "editor.goToFile"]);
/** The keys the editor has for itself, which no command can take. */
export const EDITOR_KEYS: readonly { label: string; kbds: string[] }[] = [
  { label: "Go to definition", kbds: ["F12"] },
  { label: "Peek definition", kbds: ["alt", "F12"] },
  { label: "Peek references", kbds: ["shift", "F12"] },
  { label: "Rename", kbds: ["F2"] },
  { label: "Suggest", kbds: ["meta", "Space"] },
  { label: "Quick fix", kbds: ["meta", "."] },
  { label: "Copy", kbds: ["meta", "C"] },
  { label: "Cut", kbds: ["meta", "X"] },
  { label: "Paste", kbds: ["meta", "V"] },
  { label: "Select all", kbds: ["meta", "A"] },
];
const SHORTCUTS_SETTING = "shortcuts.bindings";

const commandBus = useEventBus(COMMAND_BUS);
const choicesBus = useEventBus<CommandPaletteGroup>("pmt.choices");
const changedShortcuts = computed<Record<string, string[]>>(() => {
  try {
    const changed = useSettingsStore().value(SHORTCUTS_SETTING) || "{}";

    return JSON.parse(changed) as Record<string, string[]>;
  } catch {
    return {};
  }
});

/** run does a piece of work and reports its failure as a toast and a log line. */
function run(work: () => Promise<unknown>): void {
  void work().catch((error: unknown) => reportError(error, "command"));
}

const activeTab = () => useEditorStore().activeTab();
const activeFile = () => useEditorStore().activeFile();
const hasModel = () => !!activeModel();
const hasTab = () => !!activeTab();
const hasFile = () => !!activeFile();
const isOpen = () => useWorkspaceStore().isOpen();
const isCode = () => router.currentRoute.value.name === "code";
/** Returns the app window to show a dialog of Code in: this one if it shows a part of Code. */
const findCodePage = () => (THIS_ROW?.part ? THIS_WINDOW : useWindowsStore().findHolder("code"));
/**
 * canShowAgent reports whether this window can show the agent: the main one
 * or the agent's own.
 */
const canShowAgent = () => IS_MAIN_WINDOW || THIS_WINDOW === "agent";

/** COMMANDS holds every command of the app. */
export const COMMANDS: readonly Command[] = [
  {
    id: "palette.open",
    heading: "Views",
    label: "Search and commands",
    icon: "i-lucide-search",
    kbds: ["meta", "K"],
    secondKbds: ["meta", "shift", "P"],
    when: () => true,
    onSelect: () => commandBus.emit("palette.open"),
  },
  {
    id: "editor.save",
    heading: "Files and Tabs",
    label: "Save",
    prefix: "Code:",
    icon: "i-lucide-save",
    kbds: ["meta", "S"],
    when: hasModel,
    onSelect: actOn(activeModel, (model) => run(() => save(model))),
  },
  {
    id: "editor.saveAll",
    heading: "Files and Tabs",
    label: "Save all",
    prefix: "Code:",
    icon: "i-lucide-save-all",
    kbds: ["meta", "alt", "S"],
    when: () => unsavedModels().length > 0,
    onSelect: () => run(() => Promise.all(unsavedModels().map((model) => save(model)))),
  },
  {
    id: "editor.close",
    heading: "Files and Tabs",
    label: "Close the tab",
    icon: "i-lucide-x",
    kbds: ["meta", "W"],
    when: hasTab,
    onSelect: actOn(activeTab, (tab) => run(() => useEditorStore().closeTabs([tab]))),
  },
  {
    id: "editor.lastTab",
    heading: "Files and Tabs",
    label: "Go to the last tab",
    prefix: "Code:",
    icon: "i-lucide-history",
    kbds: ["meta", "tab"],
    when: () => isCode() && useEditorStore().listUsed().length > 1,
    onSelect: (event: Event) =>
      commandBus.emit(
        "editor.lastTab",
        event instanceof KeyboardEvent && (event.ctrlKey || event.altKey),
      ),
  },
  {
    id: "editor.splitRight",
    heading: "Files and Tabs",
    label: "Split right",
    prefix: "Code:",
    icon: "i-lucide-columns-2",
    kbds: ["meta", "\\"],
    when: hasTab,
    onSelect: () => useEditorStore().split("row"),
  },
  {
    id: "editor.splitDown",
    heading: "Files and Tabs",
    label: "Split down",
    prefix: "Code:",
    icon: "i-lucide-rows-2",
    when: hasTab,
    onSelect: () => useEditorStore().split("column"),
  },
  {
    id: "editor.moveToNextGroup",
    heading: "Files and Tabs",
    label: "Move the editor into the next group",
    prefix: "Code:",
    icon: "i-lucide-arrow-right-to-line",
    when: hasTab,
    onSelect: actOn(activeTab, moveToNextGroup),
  },
  {
    id: "editor.format",
    heading: "Files and Tabs",
    label: "Format document",
    prefix: "Code:",
    icon: "i-lucide-align-left",
    kbds: ["shift", "alt", "F"],
    when: () => hasModel() && canChange(),
    onSelect: () => runAction("editor.action.formatDocument"),
  },
  {
    id: "editor.foldAll",
    heading: "Files and Tabs",
    label: "Fold all in the file",
    prefix: "Code:",
    icon: "i-lucide-fold-vertical",
    when: hasModel,
    onSelect: () => runAction("editor.foldAll"),
  },
  {
    id: "editor.unfoldAll",
    heading: "Files and Tabs",
    label: "Unfold all in the file",
    prefix: "Code:",
    icon: "i-lucide-unfold-vertical",
    when: hasModel,
    onSelect: () => runAction("editor.unfoldAll"),
  },
  {
    id: "editor.find",
    heading: "Files and Tabs",
    label: "Find in the file",
    icon: "i-lucide-search",
    kbds: ["meta", "F"],
    when: hasModel,
    onSelect: () => runAction("actions.find"),
  },
  {
    id: "editor.findInFiles",
    heading: "Views",
    label: "Find in files",
    prefix: "Code:",
    icon: "i-lucide-text-search",
    kbds: ["meta", "shift", "F"],
    when: isOpen,
    onSelect: () => useWindowsStore().sendCommand("editor.findInFiles"),
  },
  {
    id: "editor.goToFile",
    heading: "Files and Tabs",
    label: "Go to file",
    icon: "i-lucide-file-search",
    kbds: ["meta", "P"],
    when: isOpen,
    onSelect: () => commandBus.emit("editor.goToFile"),
  },
  {
    id: "editor.back",
    heading: "Files and Tabs",
    label: "Go back",
    icon: "i-lucide-arrow-left",
    kbds: ["alt", "arrowleft"],
    when: () => true,
    onSelect: () => step(-1),
  },
  {
    id: "editor.forward",
    heading: "Files and Tabs",
    label: "Go forward",
    icon: "i-lucide-arrow-right",
    kbds: ["alt", "arrowright"],
    when: () => true,
    onSelect: () => step(1),
  },
  {
    id: "editor.openAlmanac",
    heading: "Views",
    label: "Open the definition under the cursor",
    prefix: "Almanac:",
    icon: "i-lucide-git-branch",
    kbds: ["meta", "shift", "G"],
    when: hasModel,
    onSelect: actOn(activeModel, (model) => run(() => openAlmanac(model))),
  },
  {
    id: "editor.toggleWiki",
    heading: "Views",
    label: "Show or hide the Wiki pane",
    prefix: "Code:",
    icon: "i-lucide-book-text",
    kbds: ["meta", "shift", "W"],
    when: isOpen,
    onSelect: () => useWindowsStore().sendCommand("editor.toggleWiki"),
  },
  {
    id: "editor.togglePanel",
    heading: "Views",
    label: "Show or hide the bottom panel",
    prefix: "Code:",
    icon: "i-lucide-panel-bottom",
    kbds: ["meta", "J"],
    when: isCode,
    onSelect: () => commandBus.emit("editor.togglePanel"),
  },
  {
    id: "editor.toggleProblems",
    heading: "Views",
    label: "Show or hide Problems",
    prefix: "Code:",
    icon: "i-lucide-circle-alert",
    kbds: ["meta", "shift", "M"],
    when: isCode,
    onSelect: () => commandBus.emit("editor.toggleProblems"),
  },
  {
    id: "terminal.toggle",
    heading: "Views",
    label: "Show or hide the Terminal",
    prefix: "Code:",
    icon: "i-lucide-square-terminal",
    kbds: ["meta", "`"],
    when: isCode,
    onSelect: () =>
      useWindowsStore().sendCommand("terminal.toggle", useWindowsStore().findHolder("terminal")),
  },
  {
    id: "editor.undo",
    heading: "Files and Tabs",
    label: "Undo",
    icon: "i-lucide-undo-2",
    kbds: ["meta", "Z"],
    when: () => hasModel() || useUndoStore().steps.undo.length > 0,
    onSelect: (event: Event) => undoOrRedo("undo", event),
  },
  {
    id: "editor.redo",
    heading: "Files and Tabs",
    label: "Redo",
    icon: "i-lucide-redo-2",
    kbds: ["meta", "Y"],
    secondKbds: ["meta", "shift", "Z"],
    when: () => hasModel() || useUndoStore().steps.redo.length > 0,
    onSelect: (event: Event) => undoOrRedo("redo", event),
  },
  {
    id: "file.new",
    heading: "Files and Tabs",
    label: "New file",
    icon: "i-lucide-file-plus",
    when: () => isOpen() && !!findModFolder(),
    onSelect: actOn(findModFolder, (folder) => run(() => createPath(folder, false))),
  },
  {
    id: "file.newFolder",
    heading: "Files and Tabs",
    label: "New folder",
    icon: "i-lucide-folder-plus",
    when: () => isOpen() && !!findModFolder(),
    onSelect: actOn(findModFolder, (folder) => run(() => createPath(folder, true))),
  },
  {
    id: "file.rename",
    heading: "Files and Tabs",
    label: "Rename",
    icon: "i-lucide-pencil",
    when: canChange,
    onSelect: actOn(activeFile, (place) =>
      run(async () => {
        const target = await Dialogs.SaveFile({
          Title: "Rename",
          Directory: place.root,
          Filename: place.name,
          ButtonText: "Rename",
        });
        if (!target) return;
        const moves = [{ from: place.path, to: target }];
        await useUndoStore().move(`Renamed ${place.name}`, moves);
      }),
    ),
  },
  {
    id: "file.delete",
    heading: "Files and Tabs",
    label: "Delete",
    icon: "i-lucide-trash-2",
    color: "error",
    when: canChange,
    onSelect: actOn(activeFile, (place) => run(() => trashFiles([place.path], place.relativePath))),
  },
  {
    id: "file.copyPath",
    heading: "Files and Tabs",
    label: "Copy path",
    icon: "i-lucide-copy",
    when: hasFile,
    onSelect: actOn(activeFile, (place) => run(() => copyText(place.path, "Path", place.path))),
  },
  {
    id: "file.copyRelativePath",
    heading: "Files and Tabs",
    label: "Copy relative path",
    icon: "i-lucide-clipboard-list",
    when: hasFile,
    onSelect: actOn(activeFile, ({ relativePath }) =>
      run(() => copyText(relativePath, "Path", relativePath)),
    ),
  },
  {
    id: "file.reveal",
    heading: "Files and Tabs",
    label: "Show in file manager",
    icon: "i-lucide-folder-open",
    when: hasFile,
    onSelect: actOn(activeFile, (place) => run(() => appApi.ShowFolder(place.path))),
  },
  {
    id: "file.copyToMod",
    heading: "Files and Tabs",
    label: "Copy into a mod…",
    icon: "i-lucide-copy-plus",
    when: () => canCopyToMod([activeFile()].flatMap((place) => place ?? [])),
    onSelect: actOn(activeFile, (place) => copyToMod([place])),
  },
  {
    id: "image.saveDds",
    heading: "Files and Tabs",
    label: "Save as DDS…",
    prefix: "Image:",
    icon: "i-lucide-file-image",
    when: () => canSaveAsDds(useEditorStore().activeFile()),
    onSelect: () => useWindowsStore().sendCommand("image.saveDds", findCodePage()),
  },
  {
    id: "explorer.show",
    heading: "Views",
    label: "Show the explorer",
    prefix: "Code:",
    icon: "i-lucide-files",
    kbds: ["meta", "shift", "E"],
    when: isCode,
    onSelect: () => commandBus.emit("explorer.show"),
  },
  {
    id: "explorer.reveal",
    heading: "Views",
    label: "Reveal in explorer",
    prefix: "Code:",
    icon: "i-lucide-list-tree",
    // Only the window that has Code has both the editors and the explorer.
    when: () => useWindowsStore().holds("code") && hasFile(),
    onSelect: () => useWindowsStore().sendCommand("explorer.reveal"),
  },
  {
    id: "explorer.collapseAll",
    heading: "Views",
    label: "Collapse all in the explorer",
    prefix: "Code:",
    icon: "i-lucide-chevrons-down-up",
    when: isOpen,
    onSelect: () => useWindowsStore().sendCommand("explorer.collapseAll"),
  },
  {
    id: "explorer.expandAll",
    heading: "Views",
    label: "Expand all in the explorer",
    prefix: "Code:",
    icon: "i-lucide-chevrons-up-down",
    when: isOpen,
    onSelect: () => useWindowsStore().sendCommand("explorer.expandAll"),
  },
  {
    id: "compare.lastCommit",
    heading: "Files and Tabs",
    label: "Active file with the last commit",
    prefix: "Compare:",
    icon: "i-lucide-git-compare",
    kbds: ["meta", "shift", "D"],
    when: canUseGit,
    onSelect: actOn(
      activeFile,
      (place) =>
        void useWindowsStore()
          .showCode()
          .then(() =>
            useEditorStore().open(
              { key: place.foldedPath, side: "changes", root: useGitStore().findRoot(place) },
              place,
            ),
          ),
    ),
  },
  {
    id: "compare.file",
    heading: "Files and Tabs",
    label: "Active file with another file",
    prefix: "Compare:",
    icon: "i-lucide-diff",
    when: hasFile,
    onSelect: actOn(activeFile, compareWithFile),
  },
  {
    id: "compare.game",
    heading: "Files and Tabs",
    label: "Active file with the game's copy",
    prefix: "Compare:",
    icon: "i-lucide-diff",
    when: hasGameCopy,
    onSelect: actOn(activeFile, compareWithGame),
  },
  {
    id: "compare.selected",
    heading: "Files and Tabs",
    label: "Two files selected in the explorer",
    prefix: "Compare:",
    icon: "i-lucide-diff",
    when: () => useEditorStore().listSelection().length === 2,
    onSelect: compareSelection,
  },
  {
    id: "publish.compare",
    heading: "Files and Tabs",
    label: "Compare this mod with Steam",
    prefix: "Publish:",
    icon: "i-lucide-cloud",
    when: canChange,
    onSelect: actOn(activeFile, (place) => {
      const params = { id: useWorkspaceStore().activeId() };
      void router.push({ name: "publish", params, query: { mod: place.origin, compare: "steam" } });
    }),
  },
  {
    id: "publish.collection",
    heading: "Workspaces and Mods",
    label: "Publish as a collection",
    icon: "i-lucide-upload",
    when: isOpen,
    onSelect: () => openPage("publish", { mod: COLLECTION }),
  },
  {
    id: "code.mode",
    heading: "Views",
    label: "Switch the tab to its other view",
    prefix: "Code:",
    icon: "i-lucide-eye",
    kbds: ["meta", "shift", "V"],
    when: () => !!useEditorStore().findOtherView(activeTab()),
    onSelect: () => useEditorStore().showView(useEditorStore().viewOf(activeTab()) === "Script"),
  },
  {
    id: "window.popOut",
    heading: "Files and Tabs",
    label: "Open the group in a new window",
    icon: "i-lucide-app-window",
    when: hasTab,
    onSelect: () =>
      useWindowsStore().popOut(
        "editor",
        useEditorStore()
          .activeGroup()
          ?.tabs.map((tab) => tab.id),
      ),
  },
  {
    id: "window.dockBack",
    heading: "Views",
    label: BACK_LABEL,
    icon: "i-lucide-panel-top-close",
    when: () => !IS_MAIN_WINDOW,
    onSelect: () => useWindowsStore().dockBack(),
  },
  {
    id: "window.reload",
    heading: "PMT",
    label: "Reload the window",
    icon: "i-lucide-refresh-cw",
    when: () => true,
    onSelect: () =>
      run(async () => {
        // Go keeps the unsaved text over a reload.
        await flushTexts();
        location.reload();
      }),
  },
  // The window that shows the panel carries this out, since it holds the shells.
  {
    id: "terminal.sendFile",
    heading: "Files and Tabs",
    label: "Send the file to the shell",
    prefix: "Code:",
    icon: "i-lucide-at-sign",
    when: hasFile,
    onSelect: () =>
      useWindowsStore().sendCommand("terminal.sendFile", useWindowsStore().findHolder("terminal")),
  },
  {
    id: "git.stage",
    heading: "Files and Tabs",
    label: "Stage the file",
    icon: "i-lucide-plus",
    when: canUseGit,
    onSelect: actOn(activeFile, (place) =>
      run(() => git.Run(useGitStore().findRoot(place), ...STAGE, place.path)),
    ),
  },
  {
    id: "git.unstage",
    heading: "Files and Tabs",
    label: "Unstage the file",
    icon: "i-lucide-minus",
    when: canUseGit,
    onSelect: actOnChange("staged", (root, file) => useGitStore().unstage(root, [file])),
  },
  {
    id: "git.commit",
    heading: "Files and Tabs",
    label: "Commit",
    icon: "i-lucide-git-commit-horizontal",
    when: () => useGitStore().repositories.length > 0,
    onSelect: () =>
      chooseRepository("git.commit", "Choose the repository to commit in", (root) =>
        useWindowsStore().sendCommand("git.commit", undefined, root),
      ),
  },
  {
    id: "git.discard",
    heading: "Files and Tabs",
    label: "Discard the file's changes",
    icon: "i-lucide-undo",
    color: "error",
    when: canUseGit,
    onSelect: actOnChange("unstaged", (root, file) => useGitStore().discard(root, [file])),
  },
  {
    id: "visual.newCoat",
    heading: "Files and Tabs",
    label: "New coat of arms",
    prefix: "Coat of arms:",
    icon: "i-lucide-shield-plus",
    when: isOpen,
    onSelect: () => useWindowsStore().sendCommand("visual.newCoat", findCodePage()),
  },
  {
    id: "workspace.open",
    heading: "Workspaces and Mods",
    label: "Open a workspace",
    icon: "i-lucide-layout-grid",
    when: () => true,
    onSelect: () => openPage("library"),
  },
  {
    id: "settings.open",
    heading: "PMT",
    label: "Settings",
    icon: "i-lucide-settings",
    kbds: ["meta", ","],
    when: () => true,
    onSelect: () => commandBus.emit("settings.open"),
  },
  {
    id: "mod.create",
    heading: "Workspaces and Mods",
    label: "Create a new mod",
    icon: "i-lucide-folder-plus",
    when: () => true,
    onSelect: () => {
      if (isOpen()) void createMod.open();
      else openPage("new-workspace", { mods: "new" });
    },
  },
  {
    id: "mod.add",
    heading: "Workspaces and Mods",
    label: "Add mods",
    icon: "i-lucide-plus",
    when: isOpen,
    onSelect: () => run(addMods),
  },
  {
    id: "folder.add",
    heading: "Workspaces and Mods",
    label: "Add folder…",
    icon: "i-lucide-folder-symlink",
    when: isOpen,
    onSelect: () => run(addFolder),
  },
  {
    id: "help.open",
    heading: "PMT",
    label: "Help",
    icon: "i-lucide-circle-help",
    kbds: ["F1"],
    when: () => true,
    onSelect: () => commandBus.emit("help.open"),
  },
  {
    id: "help.licenses",
    heading: "PMT",
    label: "Licenses",
    icon: "i-lucide-scroll-text",
    when: () => true,
    onSelect: () => commandBus.emit("help.licenses"),
  },
  {
    id: "folder.data",
    heading: "PMT",
    label: "Open PMT's data folder",
    icon: "i-lucide-folder-open",
    when: () => true,
    onSelect: () => run(appApi.ShowDataFolder),
  },
  {
    id: "folder.log",
    heading: "PMT",
    label: "Open PMT's log folder",
    icon: "i-lucide-folder-open",
    when: () => true,
    onSelect: () => run(appApi.ShowLogFolder),
  },
  {
    id: "docs.guide",
    heading: "Workspaces and Mods",
    label: "How to get the game's documentation",
    icon: "i-lucide-book-open",
    when: () => true,
    onSelect: () => commandBus.emit("docs.guide"),
  },
  {
    id: "game.launch",
    heading: "Workspaces and Mods",
    label: "Launch the game",
    icon: "i-lucide-play",
    when: isOpen,
    onSelect: () => run(() => workspaceApi.Launch(true)),
  },
  {
    id: "game.launchWithoutMods",
    heading: "Workspaces and Mods",
    label: "Launch without mods",
    icon: "i-lucide-play",
    when: isOpen,
    onSelect: () => run(() => workspaceApi.Launch(false)),
  },
  {
    id: "agent.togglePane",
    heading: "Views",
    label: "Show or hide the agent pane",
    icon: "i-lucide-sparkles",
    kbds: ["meta", "alt", "I"],
    when: () => IS_MAIN_WINDOW && useWorkspaceStore().isOpen(),
    onSelect: () => useAgentStore().togglePane(),
  },
  {
    id: "agent.focus",
    heading: "Views",
    label: "Ask the agent",
    icon: "i-lucide-message-circle",
    kbds: ["meta", "L"],
    when: () => isOpen() && !!useAgentStore().current,
    onSelect: () => useAgentStore().ask(),
  },
  {
    id: "agent.startSession",
    heading: "Views",
    label: "Start a new agent session",
    icon: "i-lucide-plus",
    when: () => canShowAgent() && isOpen() && !!useAgentStore().current,
    onSelect: () => {
      const agent = useAgentStore();
      if (agent.current) agent.start(agent.current.id);
      agent.ask();
    },
  },
  {
    id: "agent.stop",
    heading: "Views",
    label: "Stop the agent",
    icon: "i-lucide-square",
    when: () => useAgentStore().active?.state === "running",
    onSelect: () => {
      const agent = useAgentStore();
      if (agent.active) agent.cancel(agent.active);
    },
  },
  {
    id: "agent.keepAll",
    heading: "Views",
    label: "Keep all the agent's changes",
    icon: "i-lucide-check-check",
    when: () => canShowAgent() && !!useAgentStore().reviews?.length,
    onSelect: () => useAgentStore().keep(useAgentStore().reviews ?? []),
  },
  {
    id: "agent.undoAll",
    heading: "Views",
    label: "Undo all the agent's changes",
    icon: "i-lucide-undo-2",
    when: () => canShowAgent() && !!useAgentStore().reviews?.length,
    onSelect: () => run(() => useAgentStore().undo(useAgentStore().reviews ?? [])),
  },
];

/** The ways to launch the game, for the menu of a button that does the first. */
export const LAUNCHES = COMMANDS.filter(({ id }) => id.startsWith("game.launch"));

/** registerShortcuts registers every command's keyboard shortcuts, on while the command's `when` holds. */
export function registerShortcuts(): void {
  defineShortcuts(
    computed(() => {
      const shortcuts: Record<string, { handler: (event: Event) => void; usingInput: boolean }> =
        {};
      for (const command of COMMANDS.filter((row) => row.when())) {
        for (const kbds of listShortcuts(command).filter((keys) => keys.length)) {
          shortcuts[joinShortcut(kbds)] = {
            handler: (event) => {
              if (SEARCH_COMMANDS.has(command.id) || !isDialogOpen()) command.onSelect?.(event);
            },
            usingInput: !OWN_KEYS.has(command.id),
          };
        }
      }

      return shortcuts;
    }),
  );
}

/** Tells whether a dialog covers the page. Its overlay tells it from a popover, whose role is the same. */
function isDialogOpen(): boolean {
  return !!document.querySelector('[data-slot="overlay"][data-state="open"]');
}

/** Returns a command's shortcuts as PMT has them. One with none has an empty one, to be set. */
export function listDefaultShortcuts(command: Command): string[][] {
  return [command.kbds ?? [], ...(command.secondKbds ? [command.secondKbds] : [])];
}

/** Returns a command's shortcuts as the user set them, one of them empty where it has none. */
export function listShortcuts(command: Command): string[][] {
  const changed = changedShortcuts.value[command.id];

  return listDefaultShortcuts(command).map((own, slot) =>
    changed?.[slot] ? splitShortcut(changed[slot]) : own,
  );
}

/** Tells whether the user changed a shortcut of a command. */
export function hasChangedShortcut(command: Command): boolean {
  return command.id in changedShortcuts.value;
}

/** Gives a command other shortcuts, or its own again. */
export function writeShortcuts(command: Command, shortcuts: string[][]): void {
  const own = listDefaultShortcuts(command).map(joinShortcut);
  const next = shortcuts.map(joinShortcut);
  const changed = { ...changedShortcuts.value };
  if (isEqual(next, own)) delete changed[command.id];
  else changed[command.id] = next;
  const text = Object.keys(changed).length ? JSON.stringify(changed) : "";
  useSettingsStore().write(SHORTCUTS_SETTING, text);
}

/** Returns the command that has a shortcut, if any. */
export function findByShortcut(kbds: string[]): Command | undefined {
  const shortcut = joinShortcut(kbds);

  return COMMANDS.find((command) => listShortcuts(command).map(joinShortcut).includes(shortcut));
}

/** listPressedKeys returns the keys of a key press as a command row writes them. */
export function listPressedKeys(event: KeyboardEvent): string[] {
  const key = nameKey(event.key.toLowerCase());

  return [event.ctrlKey && "meta", event.shiftKey && "shift", event.altKey && "alt", key].filter(
    (part) => typeof part === "string",
  );
}

/** findCommand returns the command with the given id, or undefined when there is none. */
export function findCommand(id: string): Command | undefined {
  return COMMANDS.find((row) => row.id === id);
}

/** findKbds returns the keys of a command's first shortcut. It is empty for an unknown command. */
export function findKbds(id: string): string[] {
  const command = findCommand(id);

  return (command && listShortcuts(command)[0]) ?? [];
}

/**
 * hideDisabled returns a context menu's groups without their disabled items,
 * and without a group that has none left. A context menu lists only what can
 * be chosen.
 */
export function hideDisabled(groups: ContextMenuItem[][]): ContextMenuItem[][] {
  return groups
    .map((group) => group.filter((item) => !item.disabled))
    .filter((group) => group.length);
}

/** Returns keys as Nuxt UI writes a shortcut, such as meta_shift_p. */
export function joinShortcut(kbds: string[]): string {
  const shortcut = kbds.join("_").toLowerCase();

  // Nuxt UI compares the space bar by its name only beside Alt.
  return kbds.includes("alt") ? shortcut : shortcut.replace("space", " ");
}

/** splitShortcut returns a shortcut's keys as the command rows write them. */
function splitShortcut(shortcut: string): string[] {
  return shortcut.split("_").map(nameKey);
}

/** Returns a key as the command rows write it, such as K, F1 or arrowleft. */
function nameKey(key: string): string {
  if (key === " " || key === "space") return "Space";

  return key.length === 1 || /^f\d+$/.test(key) ? key.toUpperCase() : key;
}

/** compare opens the compare of two files in Code, the first on the left. */
export function compare(left: Place, right: Place): void {
  const pair = { left: { ...left }, right: { ...right } };
  useWindowsStore().sendCommand("compare.show", findCodePage(), pair);
}

/** compareWithGame opens the compare of a mod's file with the game's copy. It does nothing if there is none. */
export function compareWithGame(place: Place): void {
  run(async () => {
    const copy = findGameCopy(place, await loadQuery(copiesQuery(place.path)));
    if (copy) compare(copy, place);
  });
}

/** compareWithFile asks for another file and opens the compare of the given file with it. */
export function compareWithFile(place: Place): void {
  run(async () => {
    const path = await Dialogs.OpenFile({
      Title: "Compare with",
      Directory: place.root,
      CanChooseFiles: true,
    });
    const other = path ? await loadQuery(placeQuery(path)) : undefined;
    if (other) compare(other, place);
  });
}

/**
 * canCopyToMod reports whether the given files, none of them a folder, have
 * a mod they can all be copied into. No files have none.
 */
export function canCopyToMod(places: Place[]): boolean {
  return (
    places.length > 0 && places.every((place) => !place.isDir) && listCopyTargets(places).length > 0
  );
}

/** How many files a copy makes without asking first. */
const MANY_FILES = 50;
const MAX_OPENED = 10;

/**
 * Copies files and folders of the game or of other mods into a mod as one step, each file to its
 * own path, and opens the first copies. What the mod has already is named, and the rest is still
 * copied. The user picks the mod if none is given.
 */
export function copyToMod(places: Place[], modId = ""): void {
  const mods = modId ? [modId] : listCopyTargets(places);
  pickMod("file.copyToMod", "Choose the mod to copy into", mods, (target) =>
    run(async () => {
      const copies: string[] = [];
      const left: string[] = [];
      const paths = (await listCopied(places)) ?? [];
      await flushTexts();
      for (const path of paths) {
        await workspaceApi.CreateCopy(path, target).then(
          (copy) => copies.push(copy),
          (error: unknown) => left.push(describeError(error)),
        );
      }

      if (left.length) nameLeft(left);
      if (!copies.length) return;
      const owner = useWorkspaceStore().originName(target);
      const label = `Copied ${plural(copies.length, "file")} to ${owner}`;
      offerUndo(await useUndoStore().recordMade(label, copies), label);
      for (const path of copies.slice(0, MAX_OPENED)) {
        const copy = await loadQuery(placeQuery(path));
        if (copy) useEditorStore().show(copy);
      }
    }),
  );
}

/** Copies files and folders into a folder of a mod as one step, without the links in them, which are named. */
export function copyToFolder(places: Place[], folder: string): void {
  run(async () => {
    if (!(await listCopied(places))) return;
    await flushTexts();
    const copied = await workspaceApi.CopyTo(
      places.map(({ path }) => path),
      folder,
    );
    if (copied.links?.length) nameLeft(copied.links.map((link) => `${link} is a link`));
    await useUndoStore().recordMade(`Copied ${describeItems(places)}`, copied.paths ?? []);
  });
}

/** Lists the files that a copy of files and folders makes, or null if they are many and the user declines. */
async function listCopied(places: Place[]): Promise<string[] | null> {
  const held = await Promise.all(
    places.map(async ({ isDir, path }) => (isDir ? await workspaceApi.ListFiles(path) : [path])),
  );
  const paths = held.flatMap((listed) => listed ?? []);
  if (paths.length <= MANY_FILES) return paths;
  const isAgreed = await confirm.open({
    title: `Copy ${plural(paths.length, "file")}?`,
    body: `They are in ${list(places.map(({ name }) => name))}.`,
    confirm: "Copy",
  });

  return isAgreed ? paths : null;
}

/** Runs an action on the only mod of the given ids, or has the palette ask which when there are more. */
export function pickMod(
  id: string,
  label: string,
  mods: string[],
  act: (modId: string) => void,
): void {
  const [only] = mods;
  if (mods.length === 1 && only) {
    act(only);

    return;
  }

  const items = mods.map((modId) => ({
    label: useWorkspaceStore().originName(modId),
    onSelect: () => act(modId),
  }));
  choicesBus.emit({ id, label, items });
}

/**
 * listCopyTargets lists the mods the given files can be copied into: the
 * user's own that are not disabled and that none of the files is in.
 */
function listCopyTargets(places: Place[]): string[] {
  return useWorkspaceStore()
    .listOwnMods()
    .filter((mod) => !mod.disabled && places.every((place) => place.origin !== mod.id))
    .map((mod) => mod.id);
}

/** findOverride returns the fix that overrides the entry at a position. It is null if there is nothing to override. */
export async function findOverride(
  place: Place,
  line: number,
  column: number,
): Promise<Fix | null> {
  if (!place.readOnly) return null;

  return editorApi.BuildOverride(place.path, line, column, "").catch(() => null);
}

let overriding = false;

/**
 * Copies the entry at a position of a read-only file into a mod as one step, opens the copy, and
 * says where it went. It does nothing while another override is under way. The promise stays
 * unsettled if the palette's question is closed unanswered.
 */
export function overrideEntry(
  place: Place,
  line: number,
  column: number,
  text: string,
  modId?: string,
): Promise<void> {
  return new Promise((settle) => {
    pickMod(
      "editor.override",
      "Choose the mod to override in",
      modId ? [modId] : listCopyTargets([place]),
      (target) => {
        if (overriding) {
          settle();

          return;
        }

        overriding = true;
        run(async () => {
          try {
            const fix = await editorApi.BuildOverride(place.path, line, column, target);
            if (!fix) {
              const title = `${text || "This definition"} cannot be overridden in a mod`;
              toast?.add({ title, color: "warning" });

              return;
            }

            const step = await useEditorStore().applyFix(fix);
            if (!step) return;
            const copied = `${text || "The definition"} copied into ${fix.reveal?.place.relativePath}`;
            offerUndo(step, copied, fix.summary);
          } finally {
            overriding = false;
            settle();
          }
        });
      },
    );
  });
}

/** canSaveAsDds reports whether a file is a mod's picture that is not a DDS already. */
export function canSaveAsDds(place: Place | null | undefined): boolean {
  return (
    !!place && !place.readOnly && place.format === Format.FormatImage && !/\.dds$/i.test(place.name)
  );
}

/** findGameCopy returns the game's copy of a mod's file, or undefined if there is none. */
export function findGameCopy(place: Place, copies: Place[] | null | undefined): Place | undefined {
  const [first] = copies ?? [];

  return place.origin !== VANILLA && first?.origin === VANILLA ? first : undefined;
}

/**
 * Asks whether to move files and folders to PMT's trash, moves them as one step and offers to bring
 * them back. Returns the paths that went. The question ends with the given consequence.
 */
export async function trashFiles(
  paths: string[],
  label: string,
  consequence = "",
): Promise<string[]> {
  const body = `${label} ${paths.length > 1 ? "go" : "goes"} to PMT's trash.${consequence}`;
  if (!(await confirm.open({ title: "Delete?", body, confirm: "Delete", destructive: true })))
    return [];
  const moves = paths.map((from) => ({ from, to: "" }));
  const step = await useUndoStore().move(`Deleted ${label}`, moves);
  const gone = step?.moves.map(({ from }) => from) ?? [];
  if (step) offerUndo(step, "Deleted", gone.length < paths.length ? list(gone.map(nameOf)) : label);

  return gone;
}

/**
 * removeMod asks, then closes the mod's tabs and takes it out of a workspace but not off the disk. The mod is named
 * by the given name. It asks once more when closing the tabs would drop unsaved text, and keeps the mod on a no.
 */
export async function removeMod(workspaceId: string, modId: string, name: string): Promise<void> {
  const confirmed = await confirm.open({
    title: `Remove ${name || "this mod"}?`,
    body: "The mod leaves this workspace. Its folder stays on disk.",
    confirm: "Remove mod",
    destructive: true,
  });
  const isActive = workspaceId === useWorkspaceStore().activeId();
  const tabs = isActive ? listOriginTabs(modId) : [];
  if (!confirmed || !(await useEditorStore().closeTabs(tabs))) return;
  await workspaceApi.RemoveMod(workspaceId, modId);
}

/**
 * Asks, then takes a folder that is no mod out of the open workspace, but not off the disk. Asks
 * once more where any app window has unsaved text of it. Its tabs close in every app window.
 */
export async function removeFolder(folderId: string): Promise<void> {
  const workspace = useWorkspaceStore();
  const name = workspace.originName(folderId);
  const confirmed = await confirm.open({
    title: `Remove ${name}?`,
    body: "The folder leaves this workspace. It stays on disk, with its files.",
    confirm: "Remove folder",
    destructive: true,
  });
  if (!confirmed || !(await saveUnsaved(`Removing ${name}`, folderId))) return;
  listOriginTabs(folderId).forEach((tab) => useEditorStore().close(tab.id));
  await workspaceApi.RemoveFolder(workspace.activeId(), folderId);
}

function listOriginTabs(origin: string): Tab[] {
  const editor = useEditorStore();

  return editor.listTabs().filter((tab) => editor.placeOf(tab.key)?.origin === origin);
}

/** activeModel returns the model of the active tab's file, or null. */
function activeModel(): Model | null {
  const tab = activeTab();

  return tab ? findModel(tab.key) : null;
}

/** actOn makes a handler that calls an action on what a lookup finds, if anything. */
function actOn<T>(find: () => T | null | undefined, act: (value: T) => void): () => void {
  return () => {
    const value = find();
    if (value) act(value);
  };
}

/** canChange reports whether the active tab's file is a mod's. */
function canChange(): boolean {
  const place = useEditorStore().activeFile();

  return !!place && !place.readOnly;
}

/** Returns the folder of the active file's mod, or of the first of the user's own where that is none. */
function findModFolder(): string | undefined {
  return canChange() ? activeFile()?.root : useWorkspaceStore().listOwnMods()[0]?.dir;
}

/** hasGameCopy reports whether the active tab's file is a mod's with a game copy already loaded. */
function hasGameCopy(): boolean {
  const place = useEditorStore().activeFile();

  return (
    !!place && !!findGameCopy(place, useQueryCache().getQueryData(copiesQuery(place.path).key))
  );
}

/** canUseGit reports whether the active tab's file is a mod's, and that mod is in a repository. */
function canUseGit(): boolean {
  return canChange() && !!useGitStore().findRoot(useEditorStore().activeFile());
}

/** Returns a command that acts on the active file's staged or unstaged change, or tells that it has none. */
function actOnChange(
  kind: "staged" | "unstaged",
  act: (root: string, change: Change) => Promise<void>,
): () => void {
  return actOn(activeFile, (place) =>
    run(async () => {
      const root = useGitStore().findRoot(place);
      const { changes } = await git.ReadStatus(root);
      const change = changes?.find(
        (file) => file[kind] && file.place.foldedPath === place.foldedPath,
      );
      if (change) await act(root, change);
      else toast?.add({ title: `${place.name} has no ${kind} changes.` });
    }),
  );
}

/** chooseRepository runs an action on the active file's repository, or has the palette ask which. */
function chooseRepository(id: string, label: string, act: (root: string) => void): void {
  const repositories = useGitStore().repositories;
  let root = useGitStore().findRoot(useEditorStore().activeFile());
  if (!root && repositories.length === 1) root = repositories[0]?.root ?? "";
  if (root) {
    act(root);

    return;
  }

  const items = repositories.map((repository) => ({
    label: (repository.origins ?? []).map(useWorkspaceStore().originName).join(", "),
    suffix: repository.root,
    icon: "i-lucide-folder-git-2",
    onSelect: () => act(repository.root),
  }));
  choicesBus.emit({ id, label, items });
}

/**
 * step goes back or forward one place: through the editor's history in Code, and through the pages everywhere else
 * and where the editor's history ends.
 */
export function step(steps: number): void {
  if (!isCode() || !useEditorStore().go(steps)) router.go(steps);
}

/** moveToNextGroup moves a tab into the group after its own, if there is one. */
function moveToNextGroup(tab: Tab): void {
  const editor = useEditorStore();
  const groups = editor.listGroups();
  const next = groups[groups.findIndex((group) => group.id === editor.activeGroup()?.id) + 1];
  if (next) editor.move(tab.id, next.id, next.tabs.length);
}

/** runAction runs one of Monaco's actions in the focused editor, or the one showing the active file. */
function runAction(id: string): void {
  const editors = monaco.editor.getEditors();
  const model = activeModel()?.model;
  const target =
    editors.find((editor) => editor.hasTextFocus()) ??
    editors.find((editor) => editor.getModel() === model);
  void target?.getAction(id)?.run();
}

/** compareSelection opens the compare of the two files selected in the explorer. */
function compareSelection(): void {
  const [left, right] = useEditorStore().listSelection();
  if (left && right) compare(left, right);
}

/** Shows a page, a workspace's for the active one. The query holds what it opens at. */
export function openPage(name: PageName, query?: LocationQueryRaw): void {
  void (isWorkspacePage(name)
    ? router.push({ name, params: { id: useWorkspaceStore().activeId() }, query })
    : router.push({ name, query }));
}

/** Asks which mods to add to the open workspace, and tells which of a playset's were not added. */
async function addMods(): Promise<void> {
  const workspace = useWorkspaceStore();
  const installId = workspace.active()?.record.install ?? "";
  const taken = workspace.listMods().map((mod) => mod.dir);
  const picked = await addModsDialog.open({ installId, taken });
  if (!picked) return;
  const added = picked.mods.map((mod) => toAddedMod(mod));
  await workspaceApi.AddMods(workspace.activeId(), added);
  if (picked.skipped.length) {
    const title = `${plural(picked.skipped.length, "mod")} not added`;
    const names = list(picked.skipped.map((mod) => mod.descriptor.name || mod.dir));
    toast?.add({
      title,
      description: `Off in the playset, or missing: ${names}`,
      color: "warning",
    });
  }
}

async function addFolder(): Promise<void> {
  const folder = await pickPath("", { CanChooseFiles: false, CanChooseDirectories: true });
  if (folder) await workspaceApi.AddFolder(useWorkspaceStore().activeId(), folder);
}

/** openAlmanac opens Almanac on the name under the model's caret, if Almanac draws the name. */
async function openAlmanac(model: Model): Promise<void> {
  const card = await ask(model.model, () =>
    editorApi.Hover(model.place.path, model.caret.line, model.caret.column),
  );
  if (card?.node) {
    await router.push({
      name: "almanac",
      params: { id: useWorkspaceStore().activeId() },
      query: { subject: card.node },
    });
  }
}

/** Asks where to make a new file or folder, from a folder on. A new file opens. Cancelling does nothing. */
async function createPath(from: string, isFolder: boolean): Promise<void> {
  const title = isFolder ? "New folder" : "New file";
  const path = await Dialogs.SaveFile({ Title: title, Directory: from, ButtonText: "Create" });
  if (!path) return;
  const undoStore = useUndoStore();
  if (isFolder) {
    await undoStore.makeFolder(path);

    return;
  }

  const edits = [{ path, hash: "", edits: null }];
  if (await undoStore.edit(title, () => Promise.resolve(edits)))
    useEditorStore().show(await workspaceApi.Locate(path));
}

/**
 * Undoes or redoes the newest step for a key, which comes here only from outside a text editor. In a
 * tab's other view, from the palette, and where there is no step, it undoes or redoes in the active
 * file.
 */
function undoOrRedo(direction: Direction, event?: Event): void {
  const editor = useEditorStore();
  const undoStore = useUndoStore();
  const isInFile = !(event instanceof KeyboardEvent) || editor.viewOf(activeTab()) !== "Script";
  const hasStep = undoStore.steps[direction].length > 0;
  void undoStore.go(direction, isInFile || !hasStep ? activeModel() : null);
}
