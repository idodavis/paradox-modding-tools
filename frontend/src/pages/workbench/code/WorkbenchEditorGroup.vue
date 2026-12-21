<script setup lang="ts">
import { computed, ref, useTemplateRef } from "vue";

import { useCommands } from "@/app/useCommands";
import { APP_WINDOW_NAME } from "@/app/windows";
import { useMoveTab, useShowTab, useSplitEditorGroup } from "@/queries/app";
import { useWorkbenchStore } from "@/stores/workbench";
import { SplitSide } from "@services/app";
import type { EditorGroup, TabMove } from "@services/app";
import type { FindingList } from "@services/editor";

import { findTabPath, TAB_COMPARE, TAB_DRAG_TYPE, TAB_FILE, toTabKey } from "./tabs";
import type { FilePosition } from "./useCaret";
import WorkbenchEditorGroupBreadcrumbs from "./WorkbenchEditorGroupBreadcrumbs.vue";
import WorkbenchEditorGroupCompare from "./WorkbenchEditorGroupCompare.vue";
import WorkbenchEditorGroupEditor from "./WorkbenchEditorGroupEditor.vue";
import WorkbenchEditorGroupTab from "./WorkbenchEditorGroupTab.vue";

const { editorGroup, isActive, hasExplorer, findingList } = defineProps<{
  editorGroup: EditorGroup;
  /** Whether it is the editor group the user works in. */
  isActive: boolean;
  /** Whether its app window has an explorer, for a tab to reveal its file in. */
  hasExplorer: boolean;
  /** The findings of the open files, and undefined until Go has told them. */
  findingList: FindingList | undefined;
}>();

const workbenchStore = useWorkbenchStore();
const { mutate: showLayoutTab } = useShowTab();
const { mutate: splitEditorGroup } = useSplitEditorGroup();
const { mutate: moveTab } = useMoveTab();

const tabs = computed(() => editorGroup.tabs ?? []);
const shownTab = computed(() => tabs.value[editorGroup.activeTab]);
const filePath = computed(() => (shownTab.value?.tabType === TAB_FILE ? shownTab.value.id : ""));
const here = computed(() => ({ appWindowName: APP_WINDOW_NAME, editorGroupId: editorGroup.id }));
// Where the caret is in the file its editor shows, for the breadcrumbs to name the keys around it.
const caretPosition = ref<FilePosition>();

function makeActive() {
  if (!isActive && shownTab.value !== undefined) {
    showLayoutTab({ ...here.value, position: editorGroup.activeTab });
  }
}

/** Keeps the tab that shows where it is a preview, as once its file is edited. */
function keepShownTab() {
  if (shownTab.value?.isPreview) {
    void workbenchStore.openTab(
      { ...shownTab.value, isPreview: false },
      { editorGroup: editorGroup.id },
    );
  }
}

function closeOthers() {
  const others = tabs.value.map((_, position) => position);

  void workbenchStore.closeTabs(
    editorGroup,
    others.filter((position) => position !== editorGroup.activeTab),
  );
}

const { findCommand } = useCommands();
const splitKeys = computed(() => findCommand("editorGroup.split")?.shortcuts.at(0)?.split("_"));
const menu = computed(() => [
  [
    {
      label: "Split right",
      icon: "i-lucide-columns-2",
      kbds: splitKeys.value,
      disabled: shownTab.value === undefined,
      onSelect: () => splitEditorGroup({ ...here.value, side: SplitSide.SideRight }),
    },
    { label: "Close the others", onSelect: closeOthers },
    {
      label: "Close all",
      onSelect: () =>
        void workbenchStore.closeTabs(
          editorGroup,
          tabs.value.map((_, position) => position),
        ),
    },
  ],
]);

// The strip scrolls sideways by the wheel, which turns no other way over it.
const strip = useTemplateRef("strip");

function scrollStrip(wheelEvent: WheelEvent) {
  if (strip.value !== null) {
    strip.value.scrollLeft += wheelEvent.deltaY;
  }
}

// A tab dragged over the strip goes between two of its tabs, and one dragged over what the editor
// group shows goes among its tabs from the middle, and into a new editor group from a side.
const dragPosition = ref<number>();
const dragMarkerLeft = ref(0);
const dragSide = ref<SplitSide>();

const DRAG_SIDE_CLASSES: Record<SplitSide, string> = {
  [SplitSide.$zero]: "inset-0",
  [SplitSide.SideLeft]: "inset-y-0 left-0 w-1/2",
  [SplitSide.SideRight]: "inset-y-0 right-0 w-1/2",
  [SplitSide.SideTop]: "inset-x-0 top-0 h-1/2",
  [SplitSide.SideBottom]: "inset-x-0 bottom-0 h-1/2",
};

function isTabDrag(dragEvent: DragEvent) {
  return dragEvent.dataTransfer?.types.includes(TAB_DRAG_TYPE) ?? false;
}

function dragOverStrip(dragEvent: DragEvent) {
  if (!isTabDrag(dragEvent) || strip.value === null) {
    return;
  }

  dragEvent.preventDefault();

  const stripLeft = strip.value.getBoundingClientRect().left - strip.value.scrollLeft;
  const tabBounds = [...strip.value.querySelectorAll('[role="tab"]')].map((element) =>
    element.getBoundingClientRect(),
  );
  const after = tabBounds.findIndex((bounds) => dragEvent.clientX < bounds.left + bounds.width / 2);
  const markerLeft = after < 0 ? tabBounds.at(-1)?.right : tabBounds[after]?.left;

  dragPosition.value = after < 0 ? tabBounds.length : after;
  dragMarkerLeft.value = (markerLeft ?? stripLeft) - stripLeft;
}

function dragOverShown(dragEvent: DragEvent) {
  if (!isTabDrag(dragEvent)) {
    return;
  }

  // Monaco takes what is dragged over it otherwise.
  dragEvent.preventDefault();
  dragEvent.stopPropagation();

  const bounds = (dragEvent.currentTarget as HTMLElement).getBoundingClientRect();
  const across = (dragEvent.clientX - bounds.left) / bounds.width;
  const down = (dragEvent.clientY - bounds.top) / bounds.height;
  const nearest = [
    { side: SplitSide.SideLeft, distance: across },
    { side: SplitSide.SideRight, distance: 1 - across },
    { side: SplitSide.SideTop, distance: down },
    { side: SplitSide.SideBottom, distance: 1 - down },
  ].reduce((near, other) => (other.distance < near.distance ? other : near));

  // An editor group with no tab takes the tab whole, since there is nothing to split from.
  dragSide.value =
    nearest.distance < 0.25 && tabs.value.length > 0 ? nearest.side : SplitSide.$zero;
}

/** Clears what a drag showed once it leaves the element, not one of the element's children. */
function leaveDrag(dragEvent: DragEvent) {
  const element = dragEvent.currentTarget as HTMLElement;
  if (!(dragEvent.relatedTarget instanceof Node && element.contains(dragEvent.relatedTarget))) {
    dragPosition.value = undefined;
    dragSide.value = undefined;
  }
}

/** Moves the tab let go here to where the drag showed it would go. */
function moveDragged(dragEvent: DragEvent) {
  const dragged = dragEvent.dataTransfer?.getData(TAB_DRAG_TYPE);
  if (dragged) {
    dragEvent.preventDefault();
    dragEvent.stopPropagation();
    moveTab({
      ...(JSON.parse(dragged) as Pick<TabMove, "appWindow" | "editorGroup" | "position">),
      toAppWindow: APP_WINDOW_NAME,
      toEditorGroup: editorGroup.id,
      toPosition: dragPosition.value ?? tabs.value.length,
      toSide: dragSide.value ?? SplitSide.$zero,
    });
  }

  dragPosition.value = undefined;
  dragSide.value = undefined;
}
</script>

<template>
  <div class="flex h-full min-h-0 w-full min-w-0 flex-col" @pointerdown.capture="makeActive">
    <div class="flex h-8 shrink-0 items-stretch border-b border-default bg-muted">
      <div
        ref="strip"
        class="relative flex min-w-0 flex-1 [scrollbar-width:none] items-stretch overflow-x-auto"
        role="tablist"
        @dragleave="leaveDrag"
        @dragover="dragOverStrip"
        @drop="moveDragged"
        @wheel.passive="scrollStrip"
      >
        <WorkbenchEditorGroupTab
          v-for="(tab, position) in tabs"
          :key="toTabKey(tab)"
          :editor-group="editorGroup"
          :has-explorer="hasExplorer"
          :position="position"
          :split-keys="splitKeys"
          :tab="tab"
        />
        <UContextMenu :items="menu">
          <div class="min-w-6 flex-1" />
        </UContextMenu>
        <div
          v-if="dragPosition !== undefined"
          class="pointer-events-none absolute inset-y-0 w-0.5 bg-primary"
          :style="{ left: `${dragMarkerLeft}px` }"
        />
      </div>
      <UDropdownMenu :items="menu">
        <UButton
          aria-label="More for this editor group"
          class="self-center"
          color="neutral"
          icon="i-lucide-ellipsis"
          size="xs"
          variant="ghost"
        />
      </UDropdownMenu>
    </div>
    <WorkbenchEditorGroupBreadcrumbs
      v-if="shownTab"
      :caret-position="caretPosition"
      :editor-group-id="editorGroup.id"
      :path="findTabPath(shownTab)"
    />
    <div
      class="relative min-h-0 flex-1"
      @dragleave="leaveDrag"
      @dragover.capture="dragOverShown"
      @drop.capture="moveDragged"
    >
      <WorkbenchEditorGroupEditor
        v-show="filePath"
        v-model:caret-position="caretPosition"
        :editor-group-id="editorGroup.id"
        :finding-list="findingList"
        :is-active="isActive"
        :path="filePath"
        @edit="keepShownTab"
        @focus="makeActive"
      />
      <WorkbenchEditorGroupCompare
        v-if="shownTab?.tabType === TAB_COMPARE"
        :key="toTabKey(shownTab)"
        :tab="shownTab"
      />
      <p v-if="!shownTab" class="p-4 text-13 text-dimmed">Open a file from the explorer.</p>
      <div
        v-if="dragSide !== undefined"
        class="pointer-events-none absolute bg-primary/15"
        :class="DRAG_SIDE_CLASSES[dragSide]"
      />
    </div>
  </div>
</template>
