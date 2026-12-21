<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { useEventListener } from "@vueuse/core";
import { computed, onActivated, onDeactivated, ref, useTemplateRef, watch } from "vue";
import { useRouter } from "vue-router";

import { useSettings } from "@/app/useSettings";
import type { Indent } from "@/app/useSettings";
import { APP_WINDOW_NAME, describeExplorerWindow } from "@/app/windows";
import ExplorerView from "@/components/ExplorerView.vue";
import FindingTally from "@/components/FindingTally.vue";
import TipStrip from "@/components/TipStrip.vue";
import { ENCODING_LABELS } from "@/lib/file";
import { makeKeptStorage } from "@/lib/kept";
import { useSavedPixelSize } from "@/lib/splitter";
import { describeLanguage } from "@/lib/syntax";
import { layoutQuery, useCloseAppWindow, useOpenAppWindow } from "@/queries/app";
import { placeQuery, useSaveTexts } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import { Encoding } from "@internal/files";
import { SettingKey } from "@services/app";
import type { EditorGroup } from "@services/app";

import {
  findActiveTab,
  findTabPath,
  listCompareSides,
  makeCompareTab,
  makeFileTab,
  nameCompareSide,
  TAB_COMPARE,
  TAB_FILE,
} from "./code/tabs";
import { useCaret } from "./code/useCaret";
import { useCompletions } from "./code/useCompletions";
import { useFindings } from "./code/useFindings";
import { useSites } from "./code/useSites";
import { useSyntax } from "./code/useSyntax";
import WorkbenchEditorGroup from "./code/WorkbenchEditorGroup.vue";
import WorkbenchPanel from "./code/WorkbenchPanel.vue";
import WorkbenchSearchView from "./WorkbenchSearchView.vue";
import WorkbenchSidebarViews from "./WorkbenchSidebarViews.vue";

const { explorer = "" } = defineProps<{
  /**
   * What this app window's explorer lists, as the address says it: every section for none given,
   * no explorer for "none", else one section by its name or one folder by its path.
   */
  explorer?: string;
}>();

const router = useRouter();
const modelsStore = useModelsStore();
const workbenchStore = useWorkbenchStore();
const { workspaceId, readSetting } = useSettings();
const { mutateAsync: openAppWindow } = useOpenAppWindow();
const { mutate: closeAppWindow } = useCloseAppWindow();
const { mutate: saveTexts } = useSaveTexts();

const hasSidebar = computed(() => explorer !== "none");
const explorerView = useTemplateRef("explorerView");

// The sidebar is as wide as it was left, in pixels, and folds to a strip of its views' buttons.
const SIDEBAR_SIZE = "pmt.app.workbench.sidebarSize";
const splitter = useTemplateRef("splitter");
const sidebarSize = useSavedPixelSize(splitter, 0, SIDEBAR_SIZE, 280);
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
  { id: "editors", slot: "editors" as const, order: 1 },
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

function setSidebarFolded(pane: number, isFolded: boolean) {
  if (hasSidebar.value && pane === 0) {
    workbenchStore.setSidebarFolded(isFolded);
  }
}

// The editor groups are Go's, as rows of columns. An app window with none yet shows one that is
// empty, which the first tab opened makes.
const { data: appWindow } = useQuery(() => layoutQuery(APP_WINDOW_NAME));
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
  { id: "editorGroups", slot: "editorGroups" as const, order: 0 },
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
const { findingList } = useFindings();

useSyntax();
useSites();
useCompletions();

function closeFoldedPanel(pane: number) {
  if (pane === 1) {
    workbenchStore.setPanelShown(false);
  }
}

// An app window of editors alone closes with its last tab.
const tabCount = computed(
  () => groupRows.value.flat().flatMap((editorGroup) => editorGroup.tabs ?? []).length,
);
watch(tabCount, (count) => {
  if (!hasSidebar.value && count === 0) {
    closeAppWindow(APP_WINDOW_NAME);
  }
});

// What the explorer asks for is done with this app window's tabs.
const active = computed(() => findActiveTab(appWindow.value));
const activePath = computed(() =>
  active.value.tab === undefined ? "" : findTabPath(active.value.tab),
);

function openFile(path: string, isPreview: boolean) {
  void workbenchStore.openTab(makeFileTab(path, isPreview));
}

function openSite(site: Site, isPreview: boolean) {
  void workbenchStore.openTab(makeFileTab(site.path, isPreview), { range: site.range });
}

function openExplorerWindow(explored: string, title: string) {
  const { fullPath } = router.resolve({ name: "workbench", query: { explorer: explored } });

  void openAppWindow({ appWindow: describeExplorerWindow(fullPath, explored, title) });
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

  return [
    [
      {
        label: "Open to the side",
        icon: "i-lucide-columns-2",
        onSelect: () =>
          paths.forEach(
            (path) => void workbenchStore.openTab(makeFileTab(path, false), { beside: true }),
          ),
      },
      {
        label: "Open in a new window",
        icon: "i-lucide-app-window",
        onSelect: () =>
          void workbenchStore.openEditorsWindow(paths.map((path) => makeFileTab(path, false))),
      },
    ],
    [
      ...(paths.length === 1
        ? [{ label: "Select for compare", onSelect: () => workbenchStore.selectForCompare(first) }]
        : []),
      ...(paths.length === 1 && selected !== "" && selected !== first
        ? [{ label: "Compare with selected", onSelect: () => compare(selected, first) }]
        : []),
      ...(paths.length === 2 && second !== undefined
        ? [{ label: "Compare the two selected", onSelect: () => compare(first, second) }]
        : []),
    ],
  ];
}

// The page's own items stand in the status bar while it is shown.
const isShown = ref(false);

onActivated(() => (isShown.value = true));
onDeactivated(() => (isShown.value = false));

const activeOpen = computed(() => modelsStore.openModels.get(activePath.value));
const { data: activePlace } = useQuery(() => ({
  ...placeQuery(activePath.value),
  enabled: activePath.value !== "",
}));
// A file's text is saved in another encoding where the file takes typing.
const canSaveAs = computed(
  () => active.value.tab?.tabType === TAB_FILE && activePlace.value?.readOnlyReason === "",
);
const items = computed(() => {
  const { tab } = active.value;
  if (tab?.tabType === TAB_COMPARE) {
    const [left, right] = listCompareSides(tab).map(nameCompareSide);

    return [`Comparing ${left} with ${right}`];
  }
  if (tab?.tabType !== TAB_FILE || activeOpen.value === undefined) {
    return [];
  }

  const site = workbenchStore.visitedSites[workbenchStore.sitePosition];
  const caret = site?.path === activePath.value ? site.range : undefined;
  const indent = readSetting<Indent>(SettingKey.IndentSetting, { with: "tabs", size: 4 });

  return [
    caret === undefined ? "" : `Ln ${caret.startLineNumber}, Col ${caret.startColumn}`,
    indent.with === "tabs" ? `Tabs: ${indent.size}` : `Spaces: ${indent.size}`,
    describeLanguage(activeOpen.value.model.getLanguageId()),
    canSaveAs.value ? "" : ENCODING_LABELS[activeOpen.value.encoding],
  ].filter(Boolean);
});
// The tip says what the word at the caret does and whom it acts on, in its hover card's words.
const { caret } = useCaret(() => {
  const site = workbenchStore.visitedSites[workbenchStore.sitePosition];

  return site?.path === activePath.value && active.value.tab?.tabType === TAB_FILE
    ? { path: site.path, line: site.range.startLineNumber, column: site.range.startColumn }
    : undefined;
});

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
      onSelect: () => saveTexts({ paths: [activePath.value], encoding }),
    })),
]);

// The mouse's back and forward buttons step through the sites the user went through.
const MOUSE_STEPS: Record<number, number> = { 3: -1, 4: 1 };

useEventListener(window, "mouseup", (mouseEvent) => {
  const by = MOUSE_STEPS[mouseEvent.button];
  if (isShown.value && by !== undefined) {
    mouseEvent.preventDefault();
    workbenchStore.stepSite(by);
  }
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div class="flex min-h-0 flex-1">
      <nav
        v-if="hasSidebar && workbenchStore.isSidebarFolded"
        class="flex w-10 shrink-0 flex-col items-center gap-1 border-r border-default bg-muted py-1.5"
      >
        <WorkbenchSidebarViews />
      </nav>
      <USplitter
        ref="splitter"
        class="min-w-0 flex-1"
        :items="panes"
        @collapse="setSidebarFolded($event, true)"
        @dragging="sidebarSize.save"
        @expand="setSidebarFolded($event, false)"
        @layout="sidebarSize.keep"
      >
        <template #sidebar>
          <div class="flex h-full min-h-0 w-full flex-col bg-muted">
            <nav class="flex h-10 shrink-0 items-center gap-0.5 pr-1.5 pl-2">
              <WorkbenchSidebarViews />
              <span class="flex-1" />
              <UButton
                v-if="workbenchStore.sidebarView === 'explorer'"
                aria-label="Collapse all"
                color="neutral"
                icon="i-lucide-copy-minus"
                title="Collapse all"
                variant="ghost"
                @click="explorerView?.collapseAll()"
              />
              <UButton
                aria-label="Close the sidebar"
                color="neutral"
                icon="i-lucide-x"
                title="Close the sidebar"
                variant="ghost"
                @click="workbenchStore.setSidebarFolded(true)"
              />
            </nav>
            <ExplorerView
              v-show="workbenchStore.sidebarView === 'explorer'"
              ref="explorerView"
              v-model:revealed-path="workbenchStore.revealedPath"
              :active-path="activePath"
              class="min-h-0 flex-1"
              :explored="explorer"
              :file-menu="listFileMenu"
              @open="openFile"
              @open-site="openSite"
              @open-window="openExplorerWindow"
            />
            <WorkbenchSearchView
              v-show="workbenchStore.sidebarView === 'search'"
              class="min-h-0 flex-1"
              @open="openSite"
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
                  @close="workbenchStore.setPanelShown(false)"
                  @open="openSite"
                />
              </template>
            </USplitter>
            <TipStrip>
              <template v-if="caret && tipSentence">
                <code class="font-mono text-12 text-(--syn-name)">{{ caret.word }}</code>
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
      </USplitter>
    </div>

    <Teleport v-if="isShown" defer to="#status-bar-items">
      <UButton
        v-if="findingList"
        aria-label="Problems"
        size="xs"
        title="Problems"
        variant="ghost"
        @click="workbenchStore.setPanelShown(!workbenchStore.isPanelShown)"
      >
        <FindingTally :severities="findingList.severities ?? []" :tally="findingList.tally ?? {}" />
      </UButton>
      <span v-for="item in items" :key="item">{{ item }}</span>
      <UDropdownMenu v-if="activeOpen && canSaveAs" :items="encodingMenu">
        <UButton :label="ENCODING_LABELS[activeOpen.encoding]" size="xs" variant="ghost" />
      </UDropdownMenu>
    </Teleport>
  </div>
</template>
