import { Events } from "@wailsio/runtime";
import { defineStore } from "pinia";
import { ref } from "vue";

import { router } from "@/app/router";
import { useFrame } from "@/app/useFrame";
import { useSettings } from "@/app/useSettings";
import { useUnsavedTexts } from "@/app/useUnsavedTexts";
import { APP_WINDOW_NAME, describeEditorsWindow } from "@/app/windows";
import { readKept, writeKept } from "@/lib/kept";
import { splitPath } from "@/lib/path";
import { readQuery } from "@/lib/query";
import { useToasts } from "@/lib/useToasts";
import { findActiveTab, findTabPath, listEveryTab, makeFileTab } from "@/pages/workbench/code/tabs";
import {
  layoutQuery,
  useCloseTabs,
  useOpenAppWindow,
  useOpenTab,
  useSplitEditorGroup,
} from "@/queries/app";
import { caretQuery, useFormatText, useOverrideDefinition } from "@/queries/editor";
import type { AskedDefinition } from "@/queries/editor";
import { unsavedTextsQuery, useApplyEdit, useSaveTexts } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { AppRangeShown, WorkspaceTextChanged } from "@events";
import type { Occurrence, Site } from "@internal/document";
import type { Fix } from "@internal/loadorder";
import type { EditorGroup, OpenTabOptions, ShownRange, SplitSide, Tab } from "@services/app";
import type { Mod } from "@services/workspace";

const SIDEBAR_VIEW = "workbench.sidebarView";

/** How many sites an app window keeps to step back through. */
const VISITED_LIMIT = 50;

/**
 * What Code shows in this app window beside its tabs, which Go keeps, and the acts on its tabs
 * and texts that a command, a menu or a part of the page runs.
 */
export const useWorkbenchStore = defineStore("workbench", () => {
  const { askToSave } = useUnsavedTexts();
  const { mutateAsync: openAppWindow } = useOpenAppWindow();
  const { mutateAsync: openLayoutTab } = useOpenTab();
  const { mutateAsync: closeLayoutTabs } = useCloseTabs();
  const { mutate: splitEditorGroup } = useSplitEditorGroup();
  const { mutate: saveTexts } = useSaveTexts();
  const { mutateAsync: applyEdit } = useApplyEdit();
  const { mutate: formatText } = useFormatText();
  const { mutateAsync: override } = useOverrideDefinition();
  const modelsStore = useModelsStore();
  const frame = useFrame();
  const { openWorkspace } = useSettings();
  const { showToast } = useToasts();

  const sidebarView = ref(readKept("app", SIDEBAR_VIEW, "explorer"));
  const isSidebarFolded = ref(false);

  function setSidebarFolded(isFolded: boolean) {
    isSidebarFolded.value = isFolded;
  }

  /** Shows a view of the sidebar, which unfolds. */
  function showSidebarView(name: string) {
    sidebarView.value = name;
    isSidebarFolded.value = false;
    writeKept("app", SIDEBAR_VIEW, name);
  }

  /** Shows a view of the sidebar, or folds the sidebar where it shows that one. */
  function toggleSidebarView(name: string) {
    if (!isSidebarFolded.value && sidebarView.value === name) {
      isSidebarFolded.value = true;
    } else {
      showSidebarView(name);
    }
  }

  /** Whether the Search view is to put the keyboard in its search box, until it has. */
  const isSearchAwaited = ref(false);

  /** Shows the Search view, ready to be typed in. */
  function showSearch() {
    isSearchAwaited.value = true;
    showSidebarView("search");
  }

  /**
   * The definition whose references the Search view lists in place of a search's hits, and
   * undefined where it lists a search's.
   */
  const shownReferences = ref<AskedDefinition>();

  /** Lists a definition's references in the Search view, and shows that view. */
  function findReferences(asked: AskedDefinition) {
    shownReferences.value = asked;
    showSidebarView("search");
  }

  /** Whether the panel under the editor groups shows. It is closed until it is asked for. */
  const isPanelShown = ref(false);

  function setPanelShown(isShown: boolean) {
    isPanelShown.value = isShown;
  }

  /** The path the explorer is to reveal, until it takes it, and "" for none. */
  const revealedPath = ref("");

  /** Shows the explorer and has it reveal a file or a folder. */
  function revealInExplorer(path: string) {
    showSidebarView("explorer");
    revealedPath.value = path;
  }

  /** The range Go said an editor of this app window is to show, until that editor takes it. */
  const shownRange = ref<ShownRange>();

  Events.On(AppRangeShown, (appEvent) => {
    if (appEvent.data.appWindow === APP_WINDOW_NAME) {
      shownRange.value = appEvent.data;
    }
  });

  /** Returns the range that the editor of a file in an editor group is to show, once. */
  function takeShownRange(editorGroupId: number, path: string) {
    const shown = shownRange.value;
    if (shown?.editorGroup !== editorGroupId || shown.path !== path) {
      return undefined;
    }

    shownRange.value = undefined;

    return shown.range;
  }

  /**
   * Shows a tab in this app window: in the active editor group, unless the options name another.
   * Returns whether it shows: a failure is said by the mutation.
   */
  function openTab(tab: Tab, options: Partial<OpenTabOptions> = {}) {
    return openLayoutTab({
      appWindowName: APP_WINDOW_NAME,
      tab,
      options: { editorGroup: 0, beside: false, range: null, ...options },
    }).then(
      () => true,
      () => false,
    );
  }

  /**
   * Applies a fix of a finding of a file, and shows where it wrote. A fix that writes in another
   * file, as a missing text's, shows that file beside the one fixed.
   */
  async function applyFix(fix: Fix, fixedPath: string) {
    await applyEdit(fix);
    await openTab(makeFileTab(fix.caret.path, false), {
      range: fix.caret.range,
      beside: fix.caret.path !== fixedPath,
    });
  }

  /**
   * Runs an act with one of the user's own mods: the only one, else the one picked in the
   * palette, under the label given.
   */
  function pickMod(label: string, run: (mod: Mod) => unknown) {
    const mods = (openWorkspace.value?.mods ?? []).filter((mod) => !mod.isExternal);
    if (mods.length === 1) {
      void run(mods[0]);

      return;
    }

    frame.pickFrom({
      id: "mods",
      label,
      noun: "mod",
      prefix: "",
      list: () =>
        mods.map((mod) => ({
          id: `mod:${mod.id}`,
          label: mod.name,
          icon: "",
          words: "",
          description: "",
          shortcuts: [],
          isOff: false,
          act: { label: "Pick", run: () => run(mod) },
        })),
    });
  }

  /**
   * Copies a definition, as a caret's override names it, into a mod of the user's own, so that
   * the game uses the copy, and shows the copy. A refusal is said by the mutation.
   */
  function overrideDefinition(copied: Occurrence) {
    pickMod("Choose the mod to override in", async (mod) => {
      const fix = await override({ copied, modId: mod.id }).catch(() => undefined);
      if (fix !== undefined) {
        await openTab(makeFileTab(fix.caret.path, false), { range: fix.caret.range });
        showToast({ title: `${copied.key} copied into ${splitPath(fix.caret.path).name}` });
      }
    });
  }

  /** Overrides the definition written at a site, and says so where none there can be. */
  async function overrideAt({ path, range }: Site) {
    const caret = await readQuery(
      caretQuery({ path, version: 0, line: range.startLineNumber, column: range.startColumn }),
    );
    if (caret?.override == null) {
      showToast({ title: "Nothing here can be copied into a mod as an override." });

      return;
    }

    overrideDefinition(caret.override);
  }

  /** Opens tabs in a new app window of editors alone, and returns whether it opened. */
  function openEditorsWindow(tabs: Tab[]) {
    const { fullPath } = router.resolve({ name: "workbench", query: { explorer: "none" } });

    return openAppWindow({ appWindow: describeEditorsWindow(fullPath), tabs }).then(
      () => true,
      () => false,
    );
  }

  /** The sites the user went through, the oldest first, and where among them they are. */
  const visitedSites = ref<Site[]>([]);
  const sitePosition = ref(-1);

  /** Keeps where the user is. A site of another file than the one before is a new step. */
  function visitSite(site: Site) {
    if (visitedSites.value[sitePosition.value]?.path === site.path) {
      visitedSites.value[sitePosition.value] = site;

      return;
    }

    const before = visitedSites.value.slice(0, sitePosition.value + 1);
    visitedSites.value = [...before, site].slice(-VISITED_LIMIT);
    sitePosition.value = visitedSites.value.length - 1;
  }

  /** Shows the site a number of steps on, or back for less than none. Back from the first leaves Code. */
  function stepSite(by: number) {
    const site = visitedSites.value[sitePosition.value + by];
    if (site === undefined) {
      if (by < 0) {
        router.back();
      }

      return;
    }

    sitePosition.value += by;
    void openTab(makeFileTab(site.path, true), { range: site.range });
  }

  /** The file selected to compare another with, and "" for none. */
  const comparedPath = ref("");

  function selectForCompare(path: string) {
    comparedPath.value = path;
  }

  // What names a moved file follows it.
  Events.On(WorkspaceTextChanged, (appEvent) => {
    const { path, newPath } = appEvent.data;
    if (newPath === "") {
      return;
    }

    visitedSites.value = visitedSites.value.map((site) =>
      site.path === path ? { ...site, path: newPath } : site,
    );
    if (comparedPath.value === path) {
      comparedPath.value = newPath;
    }
  });

  /** Saves every unsaved text of the open workspace, whichever app window shows it. */
  async function saveUnsavedTexts() {
    saveTexts({ paths: (await readQuery(unsavedTextsQuery)) ?? [] });
  }

  /**
   * Closes tabs of an editor group, once the user said what becomes of the unsaved text that no
   * tab would show any more: saved, or let go. A question closed with no answer closes nothing.
   */
  async function closeTabs(editorGroup: EditorGroup, positions: number[]) {
    const closingPaths = positions.flatMap((position) => {
      const tab = editorGroup.tabs?.[position];

      return tab === undefined ? [] : [findTabPath(tab)];
    });
    const shownPaths = (await listEveryTab()).map(findTabPath);
    const unsavedPaths = (await readQuery(unsavedTextsQuery)) ?? [];
    const lostPaths = [...new Set(closingPaths)].filter(
      (path) =>
        unsavedPaths.includes(path) &&
        shownPaths.filter((other) => other === path).length ===
          closingPaths.filter((other) => other === path).length,
    );
    if (!(await askToSave(lostPaths))) {
      return;
    }

    await closeLayoutTabs({
      appWindowName: APP_WINDOW_NAME,
      editorGroupId: editorGroup.id,
      positions,
    }).catch(() => undefined);
  }

  async function findActive() {
    return findActiveTab(await readQuery(layoutQuery(APP_WINDOW_NAME)));
  }

  async function saveActiveText() {
    const { tab } = await findActive();
    if (tab !== undefined) {
      saveTexts({ paths: [findTabPath(tab)] });
    }
  }

  /** Formats the active tab's file, once Go has all that was typed in it. */
  async function formatActiveText() {
    const { tab } = await findActive();
    if (tab === undefined) {
      return;
    }

    const path = findTabPath(tab);
    const model = modelsStore.openModels.get(path)?.model;

    await (model && modelsStore.settleModel(model));
    formatText(path);
  }

  async function closeActiveTab() {
    const { editorGroup, tab } = await findActive();
    if (editorGroup !== undefined && tab !== undefined) {
      await closeTabs(editorGroup, [editorGroup.activeTab]);
    }
  }

  /** Makes an editor group at a side of the active one, with a copy of its active tab. */
  async function splitActiveGroup(side: SplitSide) {
    const { editorGroup, tab } = await findActive();
    if (editorGroup !== undefined && tab !== undefined) {
      splitEditorGroup({ appWindowName: APP_WINDOW_NAME, editorGroupId: editorGroup.id, side });
    }
  }

  return {
    sidebarView,
    isSidebarFolded,
    isSearchAwaited,
    shownReferences,
    isPanelShown,
    revealedPath,
    shownRange,
    visitedSites,
    sitePosition,
    comparedPath,
    setSidebarFolded,
    showSidebarView,
    toggleSidebarView,
    showSearch,
    findReferences,
    setPanelShown,
    revealInExplorer,
    takeShownRange,
    openTab,
    applyFix,
    pickMod,
    overrideDefinition,
    overrideAt,
    openEditorsWindow,
    visitSite,
    stepSite,
    selectForCompare,
    saveUnsavedTexts,
    closeTabs,
    saveActiveText,
    formatActiveText,
    closeActiveTab,
    splitActiveGroup,
  };
});
