<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, useTemplateRef, watchEffect } from "vue";

import { useSettings } from "@/app/useSettings";
import { APP_WINDOW_NAME, IS_MAIN_WINDOW, MAIN_WINDOW_NAME } from "@/app/windows";
import { findIconName } from "@/lib/file";
import { describePath, ORIGIN_VANILLA } from "@/lib/origin";
import { splitPath } from "@/lib/path";
import { useToasts } from "@/lib/useToasts";
import { useCloseTabs, useMoveTab, useShowTab, useSplitEditorGroup } from "@/queries/app";
import { placeQuery, rootsQuery, unsavedTextsQuery } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import { SplitSide } from "@services/app";
import type { EditorGroup, Tab } from "@services/app";

import {
  findTabPath,
  listCompareSides,
  makeCompareTab,
  nameCompareSide,
  TAB_COMPARE,
  TAB_DRAG_TYPE,
} from "./tabs";

const { tab, editorGroup, position, hasExplorer, splitKeys } = defineProps<{
  tab: Tab;
  /** The editor group that holds the tab, at the position given. */
  editorGroup: EditorGroup;
  position: number;
  /** Whether its app window has an explorer to reveal the file in. */
  hasExplorer: boolean;
  /** The keys of the shortcut that splits an editor group to the right, and none where it has none. */
  splitKeys: string[] | undefined;
}>();

const modelsStore = useModelsStore();
const workbenchStore = useWorkbenchStore();
const { copyText } = useToasts();
const { openWorkspace } = useSettings();
const { data: roots } = useQuery(rootsQuery);

function describe(described: string) {
  return openWorkspace.value == null
    ? undefined
    : describePath(openWorkspace.value, roots.value ?? [], described);
}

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

const { data: place } = useQuery(() => placeQuery(path.value));
const title = computed(() =>
  tab.tabType === TAB_COMPARE
    ? listCompareSides(tab).map(nameCompareSide).join(" ↔ ")
    : splitPath(tab.id).name,
);
const iconName = computed(() =>
  tab.tabType === TAB_COMPARE ? "i-lucide-git-compare" : findIconName(place.value?.format),
);

// A file this app window has open says itself how its text stands. Go says it of the others.
const { data: unsavedPaths } = useQuery(unsavedTextsQuery);

function isUnsaved(other: Tab) {
  const otherPath = findTabPath(other);

  return (
    modelsStore.openModels.get(otherPath)?.textState.isUnsaved ??
    unsavedPaths.value?.includes(otherPath) ??
    false
  );
}

const isStale = computed(() => modelsStore.openModels.get(path.value)?.textState.isStale ?? false);

const { mutate: showLayoutTab, mutateAsync: showLayoutTabFirst } = useShowTab();
const { mutate: closeLayoutTabs } = useCloseTabs();
const { mutate: moveTab } = useMoveTab();
const { mutate: splitEditorGroup } = useSplitEditorGroup();
const here = computed(() => ({
  appWindowName: APP_WINDOW_NAME,
  editorGroupId: editorGroup.id,
}));

function show() {
  showLayoutTab({ ...here.value, position });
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
  await showLayoutTabFirst({ ...here.value, position });
  splitEditorGroup({ ...here.value, side });
}

/** Moves the tab into an app window of its own. Its text stays open, so nothing is asked. */
async function moveOut() {
  if (await workbenchStore.openEditorsWindow([tab])) {
    closeLayoutTabs({ ...here.value, positions: [position] });
  }
}

function moveBack() {
  moveTab({
    appWindow: APP_WINDOW_NAME,
    editorGroup: editorGroup.id,
    position,
    toAppWindow: MAIN_WINDOW_NAME,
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
        kbds: splitKeys,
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
      { label: "Select for compare", onSelect: () => workbenchStore.selectForCompare(path.value) },
      ...(selected === "" || selected === path.value
        ? []
        : [
            {
              label: `Compare with ${describe(selected)?.relativePath ?? splitPath(selected).name}`,
              onSelect: () => compareWith(selected),
            },
          ]),
    ],
    [
      IS_MAIN_WINDOW
        ? {
            label: "Move into a new window",
            icon: "i-lucide-app-window",
            onSelect: () => void moveOut(),
          }
        : { label: "Back into the main window", onSelect: moveBack },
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
    <div
      ref="element"
      :aria-selected="isShown"
      class="group flex h-full shrink-0 cursor-pointer items-center gap-1.5 border-r border-default px-2.5 text-12 text-muted hover:bg-elevated aria-selected:bg-default aria-selected:text-highlighted"
      draggable="true"
      role="tab"
      :title="path"
      @auxclick.middle="closeWhere((_, other) => other === position)"
      @click="show"
      @dblclick="keep"
      @dragend="endDrag"
      @dragstart="startDrag"
    >
      <UIcon class="size-3.5 shrink-0" :name="iconName" />
      <span class="max-w-60 truncate" :class="{ italic: tab.isPreview }">{{ title }}</span>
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
      <span class="relative flex size-4 shrink-0 items-center justify-center">
        <span
          v-if="isUnsaved(tab)"
          class="size-2 rounded-full bg-(--ui-text-toned) group-hover:hidden"
          title="Unsaved"
        />
        <UButton
          :aria-label="`Close ${title}`"
          class="absolute inset-0 hidden p-0 group-hover:flex"
          :class="{ flex: isShown && !isUnsaved(tab) }"
          icon="i-lucide-x"
          size="xs"
          variant="ghost"
          @click.stop="closeWhere((_, other) => other === position)"
        />
      </span>
    </div>
  </UContextMenu>
</template>
