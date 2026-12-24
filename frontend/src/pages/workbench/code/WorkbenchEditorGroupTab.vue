<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, useTemplateRef, watchEffect } from "vue";

import { useCommands } from "@/app/useCommands";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { APP_WINDOW_NAME, findCodeHolder } from "@/app/windows";
import { findFileIcon } from "@/lib/fileIcons";
import { findDatabaseIcon } from "@/lib/game";
import { ORIGIN_VANILLA } from "@/lib/origin";
import { splitPath } from "@/lib/path";
import {
  findTabPath,
  listCompareSides,
  makeCompareTab,
  nameCompareSide,
  TAB_DRAG_TYPE,
} from "@/lib/tabs";
import { useToasts } from "@/lib/useToasts";
import {
  appWindowsQuery,
  useCloseTabs,
  useMoveTab,
  useShowTab,
  useSplitEditorGroup,
} from "@/queries/app";
import { databasesQuery } from "@/queries/editor";
import { placeQuery, unsavedTextsQuery } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import { SplitSide, TabType } from "@services/app";
import type { EditorGroup, Tab } from "@services/app";

const { tab, editorGroup, position, isGroupActive, hasExplorer } = defineProps<{
  tab: Tab;
  /** The editor group that holds the tab, at the position given. */
  editorGroup: EditorGroup;
  position: number;
  /** Whether its editor group is the one the user works in, whose shown tab alone is marked. */
  isGroupActive: boolean;
  /** Whether its app window has an explorer to reveal the file in. */
  hasExplorer: boolean;
}>();

const modelsStore = useModelsStore();
const workbenchStore = useWorkbenchStore();
const { copyText } = useToasts();
const { describePath } = useOpenedWorkspace();
const { findCommand } = useCommands();

const path = computed(() => findTabPath(tab));
const isShown = computed(() => editorGroup.activeTab === position);

// The tab that shows is in sight in a strip too narrow for all its tabs.
const element = useTemplateRef("element");
watchEffect(
  () => {
    if (isShown.value) {
      element.value?.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
  },
  { flush: "post" },
);

const { data: place } = useQuery(() => ({ ...placeQuery(path.value), enabled: path.value !== "" }));
// A database's Sheet is named as the explorer names the database.
const { data: databases } = useQuery(() => ({
  ...databasesQuery([tab.origin]),
  enabled: tab.tabType === TabType.TabSheet,
}));
const sheetDatabase = computed(() =>
  databases.value?.[tab.origin]?.find((database) => database.key === tab.id),
);
const title = computed(() => {
  if (tab.tabType === TabType.TabSheet) {
    return sheetDatabase.value?.label ?? tab.id;
  }

  return tab.tabType === TabType.TabCompare
    ? listCompareSides(tab).map(nameCompareSide).join(" ↔ ")
    : splitPath(tab.id).name;
});
const iconName = computed(() => {
  if (tab.tabType === TabType.TabSheet) {
    return findDatabaseIcon(tab.id);
  }

  return tab.tabType === TabType.TabCompare ? "i-lucide-git-compare" : "i-lucide-file";
});
// A file's tab has the icon its row of the explorer has.
const fileIcon = computed(() =>
  tab.tabType === TabType.TabFile ? findFileIcon(tab.id) : undefined,
);

const { data: unsavedPaths } = useQuery(unsavedTextsQuery);

function isUnsaved(other: Tab) {
  return unsavedPaths.value?.includes(findTabPath(other)) ?? false;
}

const isTabUnsaved = computed(() => isUnsaved(tab));
// The active editor group's shown tab has its close button at rest, where no dot of unsaved text
// stands in its place; every other tab has it under the pointer alone.
const closeClass = computed(() =>
  isShown.value && isGroupActive && !isTabUnsaved.value
    ? ""
    : "opacity-0 group-hover:opacity-100 focus-visible:opacity-100",
);

const isStale = computed(() => modelsStore.openModels.get(path.value)?.textState.isStale ?? false);

const { mutate: showLayoutTab, mutateAsync: showLayoutTabFirst } = useShowTab();
const { mutate: closeLayoutTabs } = useCloseTabs();
const { mutate: moveTab } = useMoveTab();
const { mutate: splitEditorGroup } = useSplitEditorGroup();
function show() {
  showLayoutTab({ editorGroupId: editorGroup.id, position });
}

/** Keeps a preview tab, so that the next preview opens beside it. */
function keep() {
  void workbenchStore.openTab({ ...tab, isPreview: false }, { editorGroup: editorGroup.id });
}

/** Closes the tabs of the editor group that a test passes, by each one's position. */
function closeWhere(passes: (other: Tab, otherPosition: number) => boolean) {
  const positions = (editorGroup.tabs ?? []).flatMap((other, otherPosition) =>
    passes(other, otherPosition) ? [otherPosition] : [],
  );

  void workbenchStore.closeTabs(editorGroup, positions);
}

// A split copies the tab its editor group shows, so this one shows first.
async function split(side: SplitSide) {
  await showLayoutTabFirst({ editorGroupId: editorGroup.id, position });
  splitEditorGroup({ editorGroupId: editorGroup.id, side });
}

/** Moves the tab into an app window of its own. Its text stays open, so nothing is asked. */
async function moveOut() {
  if (await workbenchStore.openEditorsWindow([tab])) {
    closeLayoutTabs({ editorGroupId: editorGroup.id, positions: [position] });
  }
}

const { data: appWindows } = useQuery(appWindowsQuery);
const codeHolderName = computed(() => findCodeHolder(appWindows.value));

function moveBack() {
  moveTab({
    appWindow: APP_WINDOW_NAME,
    editorGroup: editorGroup.id,
    position,
    toAppWindow: codeHolderName.value,
    toEditorGroup: 0,
    toPosition: 0,
    toSide: SplitSide.$zero,
  });
}

function compareWith(leftPath: string) {
  void workbenchStore.openTab(
    makeCompareTab({ path: leftPath, isOnDisk: false }, { path: path.value, isOnDisk: false }),
  );
}

const menu = computed(() => {
  const gameCopy = place.value?.copies?.find((copy) => copy.origin === ORIGIN_VANILLA);
  const selected = workbenchStore.comparedPath;

  return [
    [
      { label: "Close", onSelect: () => closeWhere((_, other) => other === position) },
      { label: "Close the others", onSelect: () => closeWhere((_, other) => other !== position) },
      {
        label: "Close tabs to the right",
        onSelect: () => closeWhere((_, other) => other > position),
      },
      { label: "Close saved", onSelect: () => closeWhere((other) => !isUnsaved(other)) },
      { label: "Close all", onSelect: () => closeWhere(() => true) },
    ],
    [
      {
        label: "Split right",
        icon: "i-lucide-columns-2",
        kbds: findCommand("editorGroup.split")?.kbds,
        onSelect: () => void split(SplitSide.SideRight),
      },
      {
        label: "Split down",
        icon: "i-lucide-rows-2",
        onSelect: () => void split(SplitSide.SideBottom),
      },
    ],
    [
      ...(gameCopy === undefined
        ? []
        : [{ label: "Compare with the game's copy", onSelect: () => compareWith(gameCopy.path) }]),
      { label: "Select for compare", onSelect: () => (workbenchStore.comparedPath = path.value) },
      ...(selected === "" || selected === path.value
        ? []
        : [
            {
              label: `Compare with ${describePath(selected)?.relativePath ?? splitPath(selected).name}`,
              onSelect: () => compareWith(selected),
            },
          ]),
    ],
    [
      codeHolderName.value === APP_WINDOW_NAME
        ? {
            label: "Move into a new window",
            icon: "i-lucide-app-window",
            onSelect: () => void moveOut(),
          }
        : { label: "Back into Code", onSelect: moveBack },
    ],
    [
      { label: "Copy path", onSelect: () => void copyText("Path", path.value) },
      ...(hasExplorer
        ? [
            {
              label: "Reveal in explorer",
              onSelect: () => workbenchStore.revealInExplorer(path.value),
            },
          ]
        : []),
    ],
  ];
});

// A tab dragged takes where it is, for the strip or the editor it is let go over, and its path as
// text for anything else. Let go outside every app window, it moves into one of its own.
function startDrag(dragEvent: DragEvent) {
  dragEvent.dataTransfer?.setData(
    TAB_DRAG_TYPE,
    JSON.stringify({ appWindow: APP_WINDOW_NAME, editorGroup: editorGroup.id, position }),
  );
  dragEvent.dataTransfer?.setData("text/plain", path.value);
}

function endDrag(dragEvent: DragEvent) {
  const isOutside =
    dragEvent.clientX < 0 ||
    dragEvent.clientY < 0 ||
    dragEvent.clientX > window.innerWidth ||
    dragEvent.clientY > window.innerHeight;
  if (dragEvent.dataTransfer?.dropEffect === "none" && isOutside) {
    void moveOut();
  }
}
</script>

<template>
  <UContextMenu :items="menu">
    <!-- The shown tab is on the editor's own floor, and the active editor group's has the
         accent along its bottom, as the panel's selected tab has. -->
    <div
      ref="element"
      :aria-selected="isShown"
      class="group flex h-full shrink-0 cursor-pointer items-center gap-1.75 border-r border-b-2 border-default border-b-transparent ps-3 pe-2.5 text-12 text-dimmed hover:bg-elevated hover:text-toned aria-selected:bg-(--bg-0) aria-selected:text-highlighted"
      :class="{ 'aria-selected:border-b-primary': isGroupActive }"
      draggable="true"
      role="tab"
      :title="path"
      @auxclick.middle="closeWhere((_, other) => other === position)"
      @click="show"
      @dblclick="keep"
      @dragend="endDrag"
      @dragstart="startDrag"
    >
      <img
        v-if="fileIcon"
        alt=""
        class="size-3.5 shrink-0"
        :class="{ 'opacity-60': !isShown }"
        :src="fileIcon"
      />
      <UIcon
        v-else
        class="size-3.5 shrink-0"
        :class="{ 'opacity-60': !isShown }"
        :name="iconName"
      />
      <span class="max-w-80 truncate" :class="{ italic: tab.isPreview }">{{ title }}</span>
      <UIcon
        v-if="place?.readOnlyReason"
        class="size-3 shrink-0 text-dimmed"
        name="i-lucide-lock"
      />
      <span
        v-if="isStale"
        class="size-1.5 shrink-0 rounded-full bg-warning"
        title="Changed on disk"
      />
      <!-- The close button keeps its size while it is hidden, under the dot of an unsaved tab, and
           leaves the keyboard where it is, since it goes with its tab. -->
      <span
        class="relative flex size-4 shrink-0 items-center justify-center"
        @mousedown.left.prevent
      >
        <span
          v-if="isTabUnsaved"
          class="size-1.75 rounded-full bg-(--ui-text-toned) group-hover:invisible"
          title="Unsaved"
        />
        <UButton
          :aria-label="`Close ${title}`"
          class="absolute inset-0 size-4 justify-center p-0"
          :class="closeClass"
          color="neutral"
          icon="i-lucide-x"
          size="xs"
          variant="ghost"
          @click.stop="closeWhere((_, other) => other === position)"
        />
      </span>
    </div>
  </UContextMenu>
</template>
