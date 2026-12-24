import { Events } from "@wailsio/runtime";
import { defineStore } from "pinia";
import { ref, watch } from "vue";
import type { Ref } from "vue";

import { router } from "@/app/router";
import { useFrame } from "@/app/useFrame";
import { useUnsavedTexts } from "@/app/useUnsavedTexts";
import {
  APP_WINDOW_NAME,
  findPartWindow,
  MAIN_WINDOW_NAME,
  makeEditorsWindow,
} from "@/app/windows";
import { listOwnMods } from "@/lib/origin";
import { splitPath } from "@/lib/path";
import { didSettle, readQuery } from "@/lib/query";
import { findActiveTab, findTabPath, makeFileTab } from "@/lib/tabs";
import { useKept } from "@/lib/useKept";
import { useToasts } from "@/lib/useToasts";
import {
  appWindowsQuery,
  layoutQuery,
  useCloseTabs,
  useOpenAppWindow,
  useOpenTab,
  useShowAppWindow,
  useSplitEditorGroup,
} from "@/queries/app";
import { caretQuery, useFormatText, useOverrideDefinition } from "@/queries/editor";
import type { AskedDefinition } from "@/queries/editor";
import { lexiconKeyQuery, pageSearchQuery } from "@/queries/wiki";
import {
  diskTextQuery,
  lostTextsQuery,
  openWorkspaceQuery,
  unsavedTextsQuery,
  useApplyEdit,
} from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { AppRangeShown, WorkspaceTextChanged } from "@events";
import type { Occurrence, Site } from "@internal/document";
import type { Fix } from "@internal/loadorder";
import { Service } from "@services/app";
import type { EditorGroup, OpenTabOptions, ShownRange, SplitSide, Tab } from "@services/app";
import type { LexiconKey } from "@services/wiki";
import type { Mod } from "@services/workspace";

/** A view of the sidebar, by its name. */
export type SidebarView = "explorer" | "search" | "sourceControl";

/** How many sites an app window keeps to step back through. */
const VISITED_LIMIT = 50;

/**
 * What a part of Code is asked to do, by the request's name. A request waits for its part, which
 * may not be drawn when it is asked: the sidebar is not while folded, and the editor of a tab Go
 * is opening is not yet.
 */
interface CodeRequests {
  /** Search's box is to take the keyboard, its text selected. */
  searchFocus: true;
  /** The explorer is to reveal a file or a folder. */
  revealedPath: string;
  /** An editor of this app window is to show a range of its file, as Go said. */
  shownRange: ShownRange;
}

/**
 * What Code shows in this app window beside its tabs, which Go keeps, and the acts on its tabs
 * and texts that a command, a menu or a part of the page runs.
 */
export const useWorkbenchStore = defineStore("workbench", () => {
  const { saveTexts, askToSave } = useUnsavedTexts();
  const { mutateAsync: openAppWindow } = useOpenAppWindow();
  const { mutate: showAppWindow } = useShowAppWindow();
  const { mutateAsync: openLayoutTab } = useOpenTab();
  const { mutateAsync: closeLayoutTabs } = useCloseTabs();
  const { mutate: splitEditorGroup } = useSplitEditorGroup();
  const { mutateAsync: applyEdit } = useApplyEdit();
  const { mutate: formatText } = useFormatText();
  const { mutateAsync: override } = useOverrideDefinition();
  const modelsStore = useModelsStore();
  const frame = useFrame();
  const { showToast } = useToasts();

  /**
   * The name of the app window with editors that the user last worked in, one value for every app
   * window. The Wiki and the Terminal follow its file while they have an app window of their own.
   */
  const workedWindow = useKept("app", "workbench.workedWindow", MAIN_WINDOW_NAME);

  const sidebarView = useKept<SidebarView>("app", "workbench.sidebarView", "explorer");
  const isSidebarFolded = ref(false);

  /** Shows a view of the sidebar, which unfolds. */
  function showSidebarView(name: SidebarView) {
    sidebarView.value = name;
    isSidebarFolded.value = false;
  }

  /** Shows a view of the sidebar, or folds the sidebar where it shows that one. */
  function toggleSidebarView(name: SidebarView) {
    if (!isSidebarFolded.value && sidebarView.value === name) {
      isSidebarFolded.value = true;
    } else {
      showSidebarView(name);
    }
  }

  const searchFocus = ref<true>();

  /** Shows the Search view, ready to be typed in. */
  function showSearch() {
    searchFocus.value = true;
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

  /** The view the panel shows, by its name in the panel's own table. */
  const panelView = ref("problems");

  /** Shows a view of the panel, which opens. */
  function showPanelView(name: string) {
    panelView.value = name;
    isPanelShown.value = true;
  }

  /** Whether the Terminal has shown, which starts a shell the first time alone. */
  const hasTerminalShown = ref(false);

  /** Whether the Wiki pane shows at the editors' right. It is closed until it is asked for. */
  const isWikiShown = ref(false);

  /** The tab the Wiki pane shows: the wiki's pages, or the Lexicon. */
  const wikiTab = ref<"pages" | "lexicon">("pages");

  /** The title of the wiki page picked, and "" for the best page of the file the user works in. */
  const wikiTitle = ref("");

  /** The key the Lexicon has open, and undefined for none. */
  const lexiconKey = ref<Pick<LexiconKey, "tab" | "database" | "key">>();

  /** Shows or hides the Wiki pane, and shows the Wiki's own app window where it has one. */
  async function toggleWiki() {
    const wikiWindow = findPartWindow((await readQuery(appWindowsQuery)) ?? [], "wiki");

    if (wikiWindow === undefined) {
      isWikiShown.value = !isWikiShown.value;
    } else {
      showAppWindow(wikiWindow.name);
    }
  }

  /**
   * Shows a key in the Wiki pane, or in the Wiki's own app window where it has one: its row of the
   * Lexicon, or else the first page of the wiki that holds it. Where neither has it, that is said.
   */
  async function showInWiki(key: string) {
    const wikiWindow = findPartWindow((await readQuery(appWindowsQuery)) ?? [], "wiki");
    if (wikiWindow !== undefined && wikiWindow.name !== APP_WINDOW_NAME) {
      const { fullPath } = router.resolve({
        name: "workbench",
        query: { explorer: "none", alone: "wiki", look: key },
      });

      await Service.ShowAddress(wikiWindow.name, fullPath);

      return;
    }

    const found = (await readQuery(lexiconKeyQuery(key))) ?? undefined;
    const title = found ? "" : (await readQuery(pageSearchQuery(key)))?.at(0);
    if (found === undefined && title === undefined) {
      showToast({ title: `Neither the Lexicon nor the wiki has ${key}.` });

      return;
    }

    lexiconKey.value = found;
    wikiTitle.value = title ?? wikiTitle.value;
    wikiTab.value = found ? "lexicon" : "pages";
    isWikiShown.value = true;
  }

  const revealedPath = ref<string>();

  /** Shows the explorer and has it reveal a file or a folder. */
  function revealInExplorer(path: string) {
    showSidebarView("explorer");
    revealedPath.value = path;
  }

  const shownRange = ref<ShownRange>();

  Events.On(AppRangeShown, (appEvent) => {
    if (appEvent.data.appWindow === APP_WINDOW_NAME) {
      shownRange.value = appEvent.data;
    }
  });

  const requests: { [Name in keyof CodeRequests]: Ref<CodeRequests[Name] | undefined> } = {
    searchFocus,
    revealedPath,
    shownRange,
  };

  /**
   * Has the part that calls this act on a request, from now on, each time one waits that the part
   * fits, and clears it. What `fits` reads, as whether the part is drawn yet, is watched too.
   */
  function takeRequests<Name extends keyof CodeRequests>(
    name: Name,
    act: (asked: CodeRequests[Name]) => unknown,
    fits: (asked: CodeRequests[Name]) => boolean = () => true,
  ) {
    const request = requests[name];

    watch(
      () => (request.value !== undefined && fits(request.value) ? request.value : undefined),
      (asked) => {
        if (asked !== undefined) {
          request.value = undefined;
          void act(asked);
        }
      },
      { immediate: true, flush: "post" },
    );
  }

  /**
   * Shows a tab in this app window, or in the one that holds Code where this one has no editors: in
   * the active editor group, unless the options name another. Returns whether it shows: a failure
   * is said by the mutation.
   */
  function openTab(tab: Tab, options: Partial<OpenTabOptions> = {}) {
    return didSettle(
      openLayoutTab({
        tab,
        options: { editorGroup: 0, beside: false, range: null, ...options },
      }),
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
  async function pickMod(label: string, run: (mod: Mod) => unknown) {
    const mods = listOwnMods(await readQuery(openWorkspaceQuery));
    if (mods.length === 1) {
      void run(mods[0]);

      return;
    }

    frame.pickFrom({
      id: "mods",
      label,
      noun: "mod",
      items: () => mods.map((mod) => ({ id: mod.id, label: mod.name, run: () => run(mod) })),
    });
  }

  /**
   * Copies a definition, as a caret's override names it, into a mod of the user's own, so that
   * the game uses the copy, and shows the copy. A refusal is said by the mutation.
   */
  function overrideDefinition(copied: Occurrence) {
    void pickMod("Select the mod to override in", async (mod) => {
      const copy = await override({ copied, modId: mod.id }).catch(() => undefined);
      if (copy !== undefined) {
        await openTab(makeFileTab(copy.path, false), { range: copy.range });
        showToast({ title: `${copied.key} copied into ${splitPath(copy.path).name}` });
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

    return didSettle(openAppWindow({ appWindow: makeEditorsWindow(fullPath), tabs }));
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

  /**
   * Shows the site a number of steps on, or back for less than none, past those whose file is
   * gone. Back from the first leaves Code.
   */
  async function stepSite(by: number): Promise<void> {
    const site = visitedSites.value[sitePosition.value + by];
    if (site === undefined) {
      if (by < 0) {
        router.back();
      }

      return;
    }
    if ((await readQuery(diskTextQuery(site.path)))?.contentHash === "") {
      return stepSite(by + Math.sign(by));
    }

    sitePosition.value += by;
    await openTab(makeFileTab(site.path, true), { range: site.range });
  }

  /** The file selected to compare another with, and "" for none. */
  const comparedPath = ref("");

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
    await saveTexts((await readQuery(unsavedTextsQuery)) ?? []);
  }

  /**
   * Closes tabs of an editor group, once the user said what becomes of the unsaved text that no
   * tab would show any more: saved, or let go. A question closed with no answer closes nothing.
   */
  async function closeTabs(editorGroup: EditorGroup, positions: number[]) {
    const lostPaths = await readQuery(
      lostTextsQuery({ appWindowName: APP_WINDOW_NAME, editorGroupId: editorGroup.id, positions }),
    );
    if (lostPaths === undefined || !(await askToSave(lostPaths))) {
      return;
    }

    await closeLayoutTabs({ editorGroupId: editorGroup.id, positions }).catch(() => undefined);
  }

  /** Runs an act with the active editor group of this app window and its tab, where it has one. */
  async function withActiveTab(run: (editorGroup: EditorGroup, tab: Tab) => unknown) {
    const { editorGroup, tab } = findActiveTab(await readQuery(layoutQuery(APP_WINDOW_NAME)));
    if (editorGroup !== undefined && tab !== undefined) {
      await run(editorGroup, tab);
    }
  }

  function saveActiveText() {
    return withActiveTab((_, tab) => saveTexts([findTabPath(tab)]));
  }

  /** Formats the active tab's file, once Go has all that was typed in it. */
  function formatActiveText() {
    return withActiveTab(async (_, tab) => {
      const path = findTabPath(tab);
      const model = modelsStore.openModels.get(path)?.model;

      await (model && modelsStore.settleModel(model));
      formatText(path);
    });
  }

  function closeActiveTab() {
    return withActiveTab((editorGroup) => closeTabs(editorGroup, [editorGroup.activeTab]));
  }

  /** Makes an editor group at a side of the active one, with a copy of its active tab. */
  function splitActiveGroup(side: SplitSide) {
    return withActiveTab((editorGroup) =>
      splitEditorGroup({ editorGroupId: editorGroup.id, side }),
    );
  }

  return {
    workedWindow,
    sidebarView,
    isSidebarFolded,
    searchFocus,
    shownReferences,
    isPanelShown,
    panelView,
    hasTerminalShown,
    isWikiShown,
    wikiTab,
    wikiTitle,
    lexiconKey,
    revealedPath,
    shownRange,
    visitedSites,
    sitePosition,
    comparedPath,
    showSidebarView,
    toggleSidebarView,
    showSearch,
    findReferences,
    showPanelView,
    toggleWiki,
    showInWiki,
    revealInExplorer,
    takeRequests,
    openTab,
    applyFix,
    pickMod,
    overrideDefinition,
    overrideAt,
    openEditorsWindow,
    visitSite,
    stepSite,
    saveUnsavedTexts,
    closeTabs,
    saveActiveText,
    formatActiveText,
    closeActiveTab,
    splitActiveGroup,
  };
});
