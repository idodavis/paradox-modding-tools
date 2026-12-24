<script setup lang="ts">
import { useOverlay } from "@nuxt/ui/composables";
import { useQuery } from "@pinia/colada";
import { useElementSize, useEventListener } from "@vueuse/core";
import { Window } from "@wailsio/runtime";
import {
  computed,
  defineAsyncComponent,
  onActivated,
  onDeactivated,
  ref,
  useTemplateRef,
  watch,
} from "vue";
import { useRouter } from "vue-router";

import { useMonaco } from "@/app/useMonaco";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { useSettings } from "@/app/useSettings";
import type { Indent } from "@/app/useSettings";
import { useUnsavedTexts } from "@/app/useUnsavedTexts";
import {
  APP_WINDOW_NAME,
  findCodeHolder,
  findPartWindow,
  IS_MAIN_WINDOW,
  makeExplorerWindow,
  MAIN_WINDOW_NAME,
  nameAppWindow,
} from "@/app/windows";
import ExplorerView from "@/components/ExplorerView.vue";
import FindingTally from "@/components/FindingTally.vue";
import StatusBarItems from "@/components/StatusBarItems.vue";
import TipStrip from "@/components/TipStrip.vue";
import { ENCODING_LABELS } from "@/lib/file";
import { formatCount, formatNumber } from "@/lib/format";
import { makeKeptStorage } from "@/lib/kept";
import { listNamesWithin } from "@/lib/path";
import { readQuery } from "@/lib/query";
import { useSavedPixelSize } from "@/lib/splitter";
import { describeLanguage } from "@/lib/syntax";
import {
  findActivePath,
  findActiveTab,
  listCompareSides,
  makeCompareTab,
  makeFileTab,
  makeSheetTab,
  nameCompareSide,
} from "@/lib/tabs";
import { appWindowsQuery, layoutQuery, useCloseAppWindow, useOpenAppWindow } from "@/queries/app";
import { gitStatusQuery, nameGitHead } from "@/queries/git";
import { useRefreshWiki, wikiQuery } from "@/queries/wiki";
import { openWorkspaceQuery, placeQuery } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import { Encoding } from "@internal/files";
import { SettingKey, TabType } from "@services/app";
import type { EditorGroup } from "@services/app";

import { useCaret } from "./code/useCaret";
import { useCompletions } from "./code/useCompletions";
import { useFindings } from "./code/useFindings";
import { useMergeConflicts } from "./code/useMergeConflicts";
import { useSites } from "./code/useSites";
import { useSyntax } from "./code/useSyntax";
import WorkbenchEditorGroup from "./code/WorkbenchEditorGroup.vue";
import WorkbenchPanel from "./code/WorkbenchPanel.vue";
import WorkbenchSearchView from "./WorkbenchSearchView.vue";
import WorkbenchSidebarViews from "./WorkbenchSidebarViews.vue";
import WorkbenchSourceControlView from "./WorkbenchSourceControlView.vue";
import WorkbenchWikiPane from "./WorkbenchWikiPane.vue";

const {
  explorer = "",
  alone = "",
  look = "",
} = defineProps<{
  /**
   * What this app window's explorer lists, as the address says it: every section for none given,
   * no explorer for "none", else one section by its name or one folder by its path.
   */
  explorer?: string;
  /**
   * What of Code this app window shows alone: "wiki" for the Wiki pane, a view of the panel by
   * its name, as "terminal", and "" for all of Code.
   */
  alone?: string;
  /** The key the Wiki is to show, and "" for none. */
  look?: string;
}>();

const router = useRouter();
const modelsStore = useModelsStore();
const workbenchStore = useWorkbenchStore();
const { readSetting } = useSettings();
const { workspaceId } = useOpenedWorkspace();
const { mutateAsync: openAppWindow } = useOpenAppWindow();
const { mutate: closeAppWindow } = useCloseAppWindow();
const { saveTexts } = useUnsavedTexts();

const hasSidebar = computed(() => explorer !== "none");
// An app window of one explorer has neither the sidebar's other views nor what Code says of the
// whole workspace, and is brought back from its own head.
const isExplorerWindow = computed(() => hasSidebar.value && explorer !== "");
const explorerView = useTemplateRef("explorerView");

workbenchStore.takeRequests(
  "revealedPath",
  (path) => explorerView.value?.reveal(path),
  () => explorerView.value != null,
);

// The sidebar is as wide as it was left, in pixels, and folds to a strip of its views' buttons.
// The Wiki pane at the editors' right is as wide as it was left too, and closes when folded shut.
const SIDEBAR_SIZE = "pmt.app.workbench.sidebarSize";
const WIKI_SIZE = "pmt.app.workbench.wikiSize";
const WIKI_MIN_SIZE = 320;
const splitter = useTemplateRef("splitter");
// USplitter's type leaves its element out, which every component has.
const { width: splitterWidth } = useElementSize(
  () => (splitter.value as { $el?: HTMLElement } | null)?.$el,
);
const sidebarSize = useSavedPixelSize(splitter, 0, SIDEBAR_SIZE, 280);
const wikiPane = explorer === "none" ? 1 : 2;
const wikiSize = useSavedPixelSize(splitter, wikiPane, WIKI_SIZE, 520);
const panes = computed(() => [
  ...(hasSidebar.value
    ? [
        {
          id: "sidebar",
          slot: "sidebar" as const,
          order: 0,
          sizeUnit: "px" as const,
          defaultSize: sidebarSize.size(),
          minSize: 160,
          collapsible: true,
          collapsedSize: 0,
        },
      ]
    : []),
  { id: "editors", slot: "editors" as const, order: 1, class: "min-w-[320px]" },
  ...(workbenchStore.isWikiShown
    ? [
        {
          id: "wiki",
          slot: "wiki" as const,
          order: 2,
          sizeUnit: "px" as const,
          defaultSize: fitWikiSize(),
          minSize: WIKI_MIN_SIZE,
          collapsible: true,
          collapsedSize: 0,
        },
      ]
    : []),
]);

watch(
  () => workbenchStore.isSidebarFolded,
  (isFolded) => {
    const sidebar = hasSidebar.value ? splitter.value?.panelsRef.at(0) : undefined;

    if (isFolded) {
      sidebar?.collapse();
    } else {
      sidebar?.expand();
    }
  },
);

/**
 * Returns the width of the Wiki pane: as it was left, or what the sidebar and the editors' 320
 * pixels leave it. Those are a class, since every pane sized in pixels would grow with the app
 * window. The splitter has no width while the page is hidden.
 */
function fitWikiSize() {
  const sidebarWidth = hasSidebar.value && !workbenchStore.isSidebarFolded ? sidebarSize.size() : 0;

  return Math.min(wikiSize.size(), (splitterWidth.value || Infinity) - sidebarWidth - 320);
}

// The Wiki pane narrows with the app window, and folds once it has no room.
watch(splitterWidth, () => {
  const size = fitWikiSize();

  if (size < WIKI_MIN_SIZE) {
    workbenchStore.isWikiShown = false;
  } else if (workbenchStore.isWikiShown) {
    splitter.value?.panelsRef.at(wikiPane)?.resize(size);
  }
});

function setPaneFolded(pane: number, isFolded: boolean) {
  if (hasSidebar.value && pane === 0) {
    workbenchStore.isSidebarFolded = isFolded;
  } else if (pane === wikiPane && isFolded) {
    workbenchStore.isWikiShown = false;
  }
}

function keepPaneSizes(sizes: number[]) {
  sidebarSize.keep(sizes);
  wikiSize.keep(sizes);
}

function savePaneSizes(handle: number, isDragging: boolean) {
  sidebarSize.save(handle, isDragging);
  wikiSize.save(handle, isDragging);
}

// The editor groups are Go's, as rows of columns. An app window with none yet shows one that is
// empty, which the first tab opened makes.
const { data: appWindow } = useQuery(() => layoutQuery(APP_WINDOW_NAME));
// The system's title of an app window of editors is the file the user works in there.
watch(
  () => (appWindow.value?.windowType === "editors" ? nameAppWindow(appWindow.value) : ""),
  (title) => {
    if (title !== "") {
      void Window.SetTitle(title);
    }
  },
  { immediate: true },
);
const groupRows = computed(() => {
  const kept = (appWindow.value?.editorGroups ?? []).map((groupRow) => groupRow ?? []);
  const empty: EditorGroup = { id: 0, tabs: null, activeTab: 0 };

  return kept.length > 0 ? kept : [[empty]];
});
const rowPanes = computed(() =>
  groupRows.value.map((groupRow, position) => ({
    id: `row-${groupRow.at(0)?.id}`,
    slot: "groupRow" as const,
    order: position,
    editorGroups: groupRow.map((editorGroup, column) => ({
      id: `group-${editorGroup.id}`,
      slot: "editorGroup" as const,
      order: column,
      editorGroup,
    })),
  })),
);
const sizeStorage = computed(() => makeKeptStorage({ workspace: workspaceId.value }));
// An app window of editors alone has a name of its own each time, so its sizes are not kept.
const sizesId = computed(() => (hasSidebar.value ? APP_WINDOW_NAME : undefined));

function isActiveGroup(editorGroup: EditorGroup) {
  return editorGroup.id === 0 || editorGroup.id === appWindow.value?.activeGroup;
}

// The panel under the editor groups is as high as it was left, in pixels, and closes when it is
// folded shut.
const PANEL_SIZE = "pmt.app.workbench.panelSize";
const editorsSplitter = useTemplateRef("editorsSplitter");
const panelSize = useSavedPixelSize(editorsSplitter, 1, PANEL_SIZE, 220);
const editorPanes = computed(() => [
  { id: "editorGroups", slot: "editorGroups" as const, order: 0, class: "min-h-[120px]" },
  ...(workbenchStore.isPanelShown
    ? [
        {
          id: "panel",
          slot: "panel" as const,
          order: 1,
          sizeUnit: "px" as const,
          defaultSize: panelSize.size(),
          minSize: 80,
          collapsible: true,
          collapsedSize: 0,
        },
      ]
    : []),
]);

// Monaco takes the app's services and colors from here, before anything below starts it.
useMonaco();

const { findingList } = useFindings();

useSyntax();
useSites();
useCompletions();
useMergeConflicts();

function closeFoldedPanel(pane: number) {
  if (pane === 1) {
    workbenchStore.isPanelShown = false;
  }
}

// An app window of editors alone closes with its last tab. The main window never closes so.
const tabCount = computed(
  () => groupRows.value.flat().flatMap((editorGroup) => editorGroup.tabs ?? []).length,
);
watch(tabCount, (count) => {
  if (!IS_MAIN_WINDOW && !hasSidebar.value && count === 0) {
    closeAppWindow(APP_WINDOW_NAME);
  }
});

// A workspace's Code opens with its panel on the problems.
workbenchStore.panelView = "problems";

// What the explorer asks for is done with this app window's tabs.
const active = computed(() => findActiveTab(appWindow.value));
const activePath = computed(() => findActivePath(appWindow.value));

function openFile(path: string, isPreview: boolean) {
  void workbenchStore.openTab(makeFileTab(path, isPreview));
}

function openSite(site: Site, isPreview: boolean) {
  void workbenchStore.openTab(makeFileTab(site.path, isPreview), { range: site.range });
}

function openSheet(database: string, origin: string) {
  void workbenchStore.openTab(makeSheetTab(database, origin));
}

const overlay = useOverlay();
const NewDefinitionDialog = defineAsyncComponent(
  () => import("./WorkbenchNewDefinitionDialog.vue"),
);

/**
 * Asks for a new definition, writes the one asked for and shows it in its file. The dialog is
 * made anew each time, and goes when it closes.
 */
async function defineNew() {
  const fix = await overlay.create(NewDefinitionDialog, { destroyOnClose: true }).open();
  if (fix !== undefined) {
    await workbenchStore.applyFix(fix, fix.caret.path);
  }
}

function openExplorerWindow(explored: string, title: string) {
  const { fullPath } = router.resolve({ name: "workbench", query: { explorer: explored } });

  void openAppWindow({ appWindow: makeExplorerWindow(fullPath, explored, title) });
}

function compare(leftPath: string, rightPath: string) {
  void workbenchStore.openTab(
    makeCompareTab({ path: leftPath, isOnDisk: false }, { path: rightPath, isOnDisk: false }),
  );
}

function listFileMenu(paths: string[]) {
  const [first, second] = paths;
  const selected = workbenchStore.comparedPath;
  if (first === undefined) {
    return [];
  }

  // An act on several rows says how many files it opens.
  const opened = paths.length === 1 ? "" : ` ${formatCount(paths.length, "file")}`;
  const compareItems =
    paths.length === 1
      ? [
          { label: "Select for compare", onSelect: () => (workbenchStore.comparedPath = first) },
          {
            label: "Compare with selected",
            icon: "i-lucide-git-compare",
            disabled: selected === "" || selected === first,
            onSelect: () => compare(selected, first),
          },
        ]
      : paths.length === 2 && second !== undefined
        ? [
            {
              label: "Compare the two selected",
              icon: "i-lucide-git-compare",
              onSelect: () => compare(first, second),
            },
          ]
        : [];

  return [
    [
      {
        label: `Open${opened} to the side`,
        icon: "i-lucide-columns-2",
        onSelect: () =>
          paths.forEach(
            (path) => void workbenchStore.openTab(makeFileTab(path, false), { beside: true }),
          ),
      },
      {
        label: `Open${opened} in a new app window`,
        icon: "i-lucide-app-window",
        onSelect: () =>
          void workbenchStore.openEditorsWindow(paths.map((path) => makeFileTab(path, false))),
      },
    ],
    compareItems,
  ];
}

// The page's own items stand in the status bar while it is shown.
const isShown = ref(false);

onActivated(() => {
  isShown.value = true;
  keepWorkedWindow();
});
onDeactivated(() => (isShown.value = false));

// The Wiki and the Terminal, each in an app window of its own, follow the one with editors that
// the user last worked in, and the one that holds Code once that has closed.
useEventListener(window, "focus", keepWorkedWindow);

function keepWorkedWindow() {
  if (isShown.value && alone === "") {
    workbenchStore.workedWindow = APP_WINDOW_NAME;
  }
}

const { data: appWindows } = useQuery(appWindowsQuery);
const codeHolderName = computed(() => findCodeHolder(appWindows.value));

watch(
  appWindows,
  (openWindows) => {
    const openNames = [MAIN_WINDOW_NAME, ...(openWindows ?? []).map((other) => other.name)];
    if (
      openWindows !== undefined &&
      codeHolderName.value === APP_WINDOW_NAME &&
      !openNames.includes(workbenchStore.workedWindow)
    ) {
      workbenchStore.workedWindow = APP_WINDOW_NAME;
    }
  },
  { immediate: true },
);

// The Wiki whose own app window closes goes back to the pane beside Code. The workspace that
// closes takes that app window with it, and leaves no Code to go back to.
watch(
  () => findPartWindow(appWindows.value ?? [], "wiki") !== undefined,
  async (isOpen) => {
    const isBack = !isOpen && codeHolderName.value === APP_WINDOW_NAME;
    if (isBack && (await readQuery(openWorkspaceQuery))) {
      workbenchStore.isWikiShown = true;
    }
  },
);

// A key to show in the Wiki is an order the address gives once. Taken, it leaves the address, so
// that the same key can be asked for again.
watch(
  () => look,
  (key) => {
    if (key !== "") {
      void workbenchStore.showInWiki(key);
      void router.replace({
        query: { explorer: explorer || undefined, alone: alone || undefined },
      });
    }
  },
  { immediate: true },
);

const activeOpen = computed(() => modelsStore.openModels.get(activePath.value));
const { data: activePlace } = useQuery(() => ({
  ...placeQuery(activePath.value),
  enabled: activePath.value !== "",
}));
// The status bar has the branch of the repository the active file is in, or else of the first.
const { data: gitStatus } = useQuery(() => ({
  ...gitStatusQuery,
  enabled: workspaceId.value !== "",
}));
const repository = computed(() => {
  const repositories = gitStatus.value?.repositories ?? [];

  return (
    repositories.find((listed) => listNamesWithin(listed.folder, activePath.value) !== undefined) ??
    repositories.at(0)
  );
});
const branchLabel = computed(() => {
  if (repository.value === undefined) {
    return "";
  }

  const { ahead, behind, upstream } = repository.value;
  const distance =
    upstream !== "" && (ahead > 0 || behind > 0)
      ? ` ${formatNumber(ahead)}↑ ${formatNumber(behind)}↓`
      : "";

  return nameGitHead(repository.value) + distance;
});
// The status bar says where the wiki's last refresh did not fetch every page, and fetches again.
const { data: wiki } = useQuery(() => ({ ...wikiQuery, enabled: workspaceId.value !== "" }));
const { mutate: refreshWiki } = useRefreshWiki();
// A file's text is saved in another encoding where the file takes typing.
const canSaveAs = computed(
  () => active.value.tab?.tabType === TabType.TabFile && activePlace.value?.readOnlyReason === "",
);
// The caret is the site the user is at, where that is in the active file's tab.
const caretSite = computed(() => {
  const site = workbenchStore.visitedSites[workbenchStore.sitePosition];

  return site?.path === activePath.value && active.value.tab?.tabType === TabType.TabFile
    ? site
    : undefined;
});
const items = computed(() => {
  const { tab } = active.value;
  if (tab?.tabType === TabType.TabCompare) {
    const [left, right] = listCompareSides(tab).map(nameCompareSide);

    return [`Comparing ${left} with ${right}`];
  }
  if (tab?.tabType !== TabType.TabFile || activeOpen.value === undefined) {
    return [];
  }

  const range = caretSite.value?.range;
  const indent = readSetting<Indent>(SettingKey.IndentSetting);

  return [
    range === undefined ? "" : `Ln ${range.startLineNumber}, Col ${range.startColumn}`,
    indent.with === "tabs" ? `Tabs: ${indent.size}` : `Spaces: ${indent.size}`,
    describeLanguage(activeOpen.value.model.getLanguageId()),
    canSaveAs.value ? "" : ENCODING_LABELS[activeOpen.value.encoding],
  ].filter(Boolean);
});
// The tip says what the word at the caret does and whom it acts on, in its hover card's words.
const { caret } = useCaret(() =>
  caretSite.value === undefined
    ? undefined
    : {
        path: caretSite.value.path,
        line: caretSite.value.range.startLineNumber,
        column: caretSite.value.range.startColumn,
      },
);

/** The key of the fact that says whom a word acts on, a row of the facts' hover_card_facts. */
const FACT_ACTS_ON = "acts-on";
const actsOn = computed(() =>
  caret.value?.hoverCard?.facts?.find((fact) => fact.key === FACT_ACTS_ON),
);
// The game's own words of a word seldom end in a full stop, and the tip goes on after them.
const tipSentence = computed(() =>
  caret.value?.hoverCard?.short?.replace(/[.?!]?$/, (end) => end || "."),
);

const encodingMenu = computed(() => [
  { type: "label" as const, label: "Save with encoding" },
  ...Object.values(Encoding)
    .filter((encoding) => encoding in ENCODING_LABELS)
    .map((encoding) => ({
      type: "checkbox" as const,
      label: ENCODING_LABELS[encoding],
      checked: activeOpen.value?.encoding === encoding,
      onSelect: () => void saveTexts([activePath.value], encoding),
    })),
]);

// The mouse's back and forward buttons step through the sites the user went through.
const MOUSE_STEPS: Record<number, number> = { 3: -1, 4: 1 };

useEventListener(window, "mouseup", (mouseEvent) => {
  const by = MOUSE_STEPS[mouseEvent.button];
  if (isShown.value && by !== undefined) {
    mouseEvent.preventDefault();
    void workbenchStore.stepSite(by);
  }
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <WorkbenchWikiPane
      v-if="alone === 'wiki'"
      is-alone
      @close="closeAppWindow(APP_WINDOW_NAME)"
      @open="openSite($event, false)"
      @open-file="openFile($event, false)"
    />
    <WorkbenchPanel
      v-else-if="alone !== ''"
      :alone-view="alone"
      :finding-list="findingList"
      @close="closeAppWindow(APP_WINDOW_NAME)"
      @open="openSite($event, false)"
    />
    <div v-else class="flex min-h-0 flex-1">
      <nav
        v-if="hasSidebar && !isExplorerWindow && workbenchStore.isSidebarFolded"
        class="flex w-10 shrink-0 flex-col items-center gap-1 border-r border-default bg-muted py-1.5"
      >
        <WorkbenchSidebarViews />
      </nav>
      <USplitter
        ref="splitter"
        class="min-w-0 flex-1"
        :items="panes"
        @collapse="setPaneFolded($event, true)"
        @dragging="savePaneSizes"
        @expand="setPaneFolded($event, false)"
        @layout="keepPaneSizes"
      >
        <template #sidebar>
          <div class="flex h-full min-h-0 w-full flex-col bg-muted">
            <nav class="flex h-10 shrink-0 items-center gap-0.5 pr-1.5 pl-2">
              <WorkbenchSidebarViews v-if="!isExplorerWindow" />
              <span class="flex-1" />
              <UButton
                v-if="workbenchStore.sidebarView === 'explorer'"
                aria-label="Collapse all"
                icon="i-lucide-chevrons-down-up"
                title="Collapse all"
                variant="ghost"
                @click="explorerView?.collapseAll()"
              />
              <UButton
                v-if="isExplorerWindow"
                icon="i-lucide-undo-2"
                label="Bring back"
                title="Back into the main app window"
                variant="ghost"
                @click="closeAppWindow(APP_WINDOW_NAME)"
              />
              <UButton
                v-else
                aria-label="Close the sidebar"
                icon="i-lucide-x"
                title="Close the sidebar"
                variant="ghost"
                @click="workbenchStore.isSidebarFolded = true"
              />
            </nav>
            <ExplorerView
              v-show="workbenchStore.sidebarView === 'explorer'"
              ref="explorerView"
              :active-path="activePath"
              class="min-h-0 flex-1"
              :explored="explorer"
              :file-menu="listFileMenu"
              @define="defineNew"
              @open="openFile"
              @open-sheet="openSheet"
              @open-site="openSite"
              @open-window="openExplorerWindow"
            />
            <WorkbenchSearchView
              v-show="workbenchStore.sidebarView === 'search'"
              class="min-h-0 flex-1"
              @open="openSite"
            />
            <WorkbenchSourceControlView
              v-show="workbenchStore.sidebarView === 'sourceControl'"
              class="min-h-0 flex-1"
            />
          </div>
        </template>
        <template #editors>
          <div class="flex h-full min-h-0 w-full min-w-0 flex-col">
            <USplitter
              ref="editorsSplitter"
              class="min-h-0 flex-1"
              :items="editorPanes"
              orientation="vertical"
              @collapse="closeFoldedPanel"
              @dragging="panelSize.save"
              @layout="panelSize.keep"
            >
              <template #editorGroups>
                <USplitter
                  :auto-save-id="sizesId && `${sizesId}.editorGroupRows`"
                  class="h-full"
                  :items="rowPanes"
                  orientation="vertical"
                  :storage="sizeStorage"
                >
                  <template #groupRow="{ item: rowPane }">
                    <USplitter
                      :auto-save-id="sizesId && `${sizesId}.${rowPane.id}`"
                      class="h-full"
                      :items="rowPane.editorGroups"
                      :storage="sizeStorage"
                    >
                      <template #editorGroup="{ item: groupPane }">
                        <WorkbenchEditorGroup
                          :editor-group="groupPane.editorGroup"
                          :finding-list="findingList"
                          :has-explorer="hasSidebar"
                          :has-wiki-button="
                            rowPane.order === 0 &&
                            groupPane.order === rowPane.editorGroups.length - 1
                          "
                          :is-active="isActiveGroup(groupPane.editorGroup)"
                        />
                      </template>
                    </USplitter>
                  </template>
                </USplitter>
              </template>
              <template #panel>
                <WorkbenchPanel
                  :finding-list="findingList"
                  @close="workbenchStore.isPanelShown = false"
                  @open="openSite"
                />
              </template>
            </USplitter>
            <TipStrip>
              <template v-if="caret && tipSentence">
                <code class="font-mono text-12 text-(--syn-definition)">{{ caret.word }}</code>
                {{ tipSentence }}
                <template v-if="actsOn">
                  Here that is <strong class="text-highlighted">{{ actsOn.sentence }}</strong>.
                </template>
              </template>
              <template v-else>
                Put the caret on a word to read here what it does, and rest the pointer on it for
                more.
              </template>
            </TipStrip>
          </div>
        </template>
        <template #wiki>
          <WorkbenchWikiPane
            @close="workbenchStore.isWikiShown = false"
            @open="openSite($event, false)"
            @open-file="openFile($event, false)"
          />
        </template>
      </USplitter>
    </div>

    <!-- An app window of one part of Code alone says nothing of Code in the status bar. -->
    <StatusBarItems v-if="isShown && alone === ''">
      <template v-if="!isExplorerWindow">
        <UButton
          v-if="findingList"
          aria-label="Problems"
          size="xs"
          title="Problems"
          variant="ghost"
          @click="workbenchStore.isPanelShown = !workbenchStore.isPanelShown"
        >
          <FindingTally
            :severities="findingList.severities ?? []"
            :tally="findingList.tally ?? {}"
          />
        </UButton>
        <UButton
          v-if="repository"
          icon="i-lucide-git-branch"
          :label="branchLabel"
          size="xs"
          title="Source control"
          variant="ghost"
          @click="workbenchStore.showSidebarView('sourceControl')"
        />
      </template>
      <UPopover v-if="wiki?.failure">
        <UButton
          color="warning"
          icon="i-lucide-triangle-alert"
          label="Wiki not fetched"
          size="xs"
          variant="ghost"
        />
        <template #content>
          <div class="flex w-80 flex-col items-start gap-2 p-3 text-12 text-toned">
            <p class="wrap-break-word">{{ wiki.failure }}</p>
            <UButton icon="i-lucide-refresh-cw" label="Retry" size="xs" @click="refreshWiki()" />
          </div>
        </template>
      </UPopover>
    </StatusBarItems>
    <StatusBarItems v-if="isShown && alone === ''" place="end">
      <span v-for="item in items" :key="item">{{ item }}</span>
      <UDropdownMenu v-if="activeOpen && canSaveAs" :items="encodingMenu">
        <UButton :label="ENCODING_LABELS[activeOpen.encoding]" size="xs" variant="ghost" />
      </UDropdownMenu>
    </StatusBarItems>
  </div>
</template>
