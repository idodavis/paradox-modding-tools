<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref, useTemplateRef } from "vue";

import { useCommands } from "@/app/useCommands";
import { APP_WINDOW_NAME } from "@/app/windows";
import { makeFileTab, PATHS_DRAG_TYPE, showsSheet, TAB_DRAG_TYPE, toTabKey } from "@/lib/tabs";
import { useMoveTab, useShowTab, useShowTabView, useSplitEditorGroup } from "@/queries/app";
import type { TextPosition } from "@/queries/editor";
import { placeQuery } from "@/queries/workspace";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";
import { Format } from "@internal/files";
import { SplitSide, TabType, TabView } from "@services/app";
import type { EditorGroup, TabMove } from "@services/app";
import type { FindingList } from "@services/editor";

import WorkbenchEditorGroupBreadcrumbs from "./WorkbenchEditorGroupBreadcrumbs.vue";
import WorkbenchEditorGroupCompare from "./WorkbenchEditorGroupCompare.vue";
import WorkbenchEditorGroupEditor from "./WorkbenchEditorGroupEditor.vue";
import WorkbenchEditorGroupRichText from "./WorkbenchEditorGroupRichText.vue";
import WorkbenchEditorGroupSheet from "./WorkbenchEditorGroupSheet.vue";
import WorkbenchEditorGroupTab from "./WorkbenchEditorGroupTab.vue";

const {
  editorGroup,
  isActive,
  hasExplorer,
  hasWikiButton = false,
  findingList,
} = defineProps<{
  editorGroup: EditorGroup;
  /** Whether it is the editor group the user works in. */
  isActive: boolean;
  /** Whether its app window has an explorer, for a tab to reveal its file in. */
  hasExplorer: boolean;
  /** Whether its strip has the Wiki pane's button, as the top right editor group's does. */
  hasWikiButton?: boolean;
  /** The findings of the open files, and undefined until Go has told them. */
  findingList: FindingList | undefined;
}>();

const workbenchStore = useWorkbenchStore();
const { mutate: showLayoutTab } = useShowTab();
const { mutate: splitEditorGroup } = useSplitEditorGroup();
const { mutate: moveTab } = useMoveTab();
const { mutateAsync: showTabView } = useShowTabView();

const tabs = computed(() => editorGroup.tabs ?? []);
const shownTab = computed(() => tabs.value[editorGroup.activeTab]);
const shownFile = computed(() =>
  shownTab.value?.tabType === TabType.TabFile ? shownTab.value : undefined,
);
// The editor shows a file's text, and nothing while the file's tab shows it another way.
const filePath = computed(() =>
  shownFile.value?.view === TabView.$zero ? shownFile.value.id : "",
);

/** A way other than as its text that a file's tab shows its file, by its button's words. */
interface OtherView {
  view: TabView;
  label: string;
  icon: string;
  /** What the button that goes back to the text says. */
  text: string;
}

/** The one other view of a file of each format that has one. */
const OTHER_VIEWS: Partial<Record<Format, OtherView>> = {
  [Format.FormatScript]: {
    view: TabView.ViewSheet,
    label: "Sheet",
    icon: "i-lucide-table",
    text: "Script",
  },
  [Format.FormatMarkdown]: {
    view: TabView.ViewRichText,
    label: "Rich text",
    icon: "i-lucide-text",
    text: "Markdown",
  },
};

const { data: place } = useQuery(() => ({
  ...placeQuery(shownFile.value?.id ?? ""),
  enabled: shownFile.value !== undefined,
}));
const otherView = computed(() => OTHER_VIEWS[place.value?.format ?? Format.$zero]);
const sheetOptions = computed(() => {
  const tab = shownTab.value;
  if (tab === undefined || !showsSheet(tab)) {
    return undefined;
  }

  return tab.tabType === TabType.TabSheet
    ? { path: "", database: tab.id, origin: tab.origin }
    : { path: tab.id, database: "", origin: "" };
});

// The Sheet puts its controls at the end of the file's row, by this element's id.
const sheetControlsId = computed(() => `sheet-controls-${editorGroup.id}`);

function showView(view: TabView) {
  return showTabView({ editorGroupId: editorGroup.id, position: editorGroup.activeTab, view });
}

/** Shows the script that writes a site, in this editor group: its file's text, at the site. */
async function showScript(site: Site) {
  if (shownFile.value?.id === site.path) {
    await showView(TabView.$zero);
  }

  await workbenchStore.openTab(makeFileTab(site.path, false), {
    editorGroup: editorGroup.id,
    range: site.range,
  });
}

// Where the caret is in the file its editor shows, for the breadcrumbs to name the keys around it.
const caretPosition = ref<Omit<TextPosition, "version">>();

function makeActive() {
  if (!isActive && shownTab.value !== undefined) {
    showLayoutTab({ editorGroupId: editorGroup.id, position: editorGroup.activeTab });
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

/** Closes the tabs of the editor group at the positions a test passes. */
function closeWhere(passes: (position: number) => boolean) {
  void workbenchStore.closeTabs(
    editorGroup,
    tabs.value.flatMap((_, position) => (passes(position) ? [position] : [])),
  );
}

const { findCommand } = useCommands();
const menu = computed(() => [
  [
    {
      label: "Split right",
      icon: "i-lucide-columns-2",
      kbds: findCommand("editorGroup.split")?.kbds,
      disabled: shownTab.value === undefined,
      onSelect: () =>
        splitEditorGroup({ editorGroupId: editorGroup.id, side: SplitSide.SideRight }),
    },
    {
      label: "Close the others",
      onSelect: () => closeWhere((position) => position !== editorGroup.activeTab),
    },
    { label: "Close all", onSelect: () => closeWhere(() => true) },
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
  if (dragEvent.dataTransfer?.types.includes(PATHS_DRAG_TYPE)) {
    dragEvent.preventDefault();
  }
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
  const isPathsDrag = dragEvent.dataTransfer?.types.includes(PATHS_DRAG_TYPE);
  if (!isPathsDrag && !isTabDrag(dragEvent)) {
    return;
  }

  // Monaco takes what is dragged over it otherwise.
  dragEvent.preventDefault();
  dragEvent.stopPropagation();
  if (isPathsDrag) {
    return;
  }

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

/** Opens the explorer's files let go here, or moves the tab to where the drag showed it would go. */
async function moveDragged(dragEvent: DragEvent) {
  const draggedPaths = dragEvent.dataTransfer?.getData(PATHS_DRAG_TYPE);
  if (draggedPaths) {
    const paths: string[] = JSON.parse(draggedPaths);

    dragEvent.preventDefault();
    dragEvent.stopPropagation();
    for (const path of paths) {
      await workbenchStore.openTab(makeFileTab(path, false), { editorGroup: editorGroup.id });
    }

    return;
  }

  const dragged = dragEvent.dataTransfer?.getData(TAB_DRAG_TYPE);
  if (dragged) {
    // A dragged tab carries the first three fields of a tab move, as its tab wrote them.
    const from: Pick<TabMove, "appWindow" | "editorGroup" | "position"> = JSON.parse(dragged);

    dragEvent.preventDefault();
    dragEvent.stopPropagation();
    moveTab({
      ...from,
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
    <div class="flex h-9 shrink-0 items-stretch border-b border-default bg-muted">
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
          :is-group-active="isActive"
          :position="position"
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
      <UButton
        v-if="hasWikiButton"
        aria-label="Wiki"
        :aria-pressed="workbenchStore.isWikiShown"
        class="mx-1 self-center"
        :color="workbenchStore.isWikiShown ? 'primary' : 'neutral'"
        icon="i-lucide-book-open-text"
        size="xs"
        title="Wiki"
        :variant="workbenchStore.isWikiShown ? 'soft' : 'ghost'"
        @click="workbenchStore.toggleWiki()"
      />
    </div>
    <!-- A file's row ends in a Sheet's Columns and find, then the button of its other view. A
         compare names its two sides in its own header, and has no row. -->
    <WorkbenchEditorGroupBreadcrumbs
      v-if="shownFile"
      :caret-position="sheetOptions ? undefined : caretPosition"
      :editor-group-id="editorGroup.id"
      :path="shownFile.id"
    >
      <div class="ml-auto flex min-w-0 items-center gap-2 ps-2">
        <div v-if="sheetOptions" :id="sheetControlsId" class="flex min-w-0 items-center gap-2" />
        <UButton
          v-if="otherView"
          color="neutral"
          :icon="shownFile.view === TabView.$zero ? otherView.icon : 'i-lucide-code'"
          :label="shownFile.view === TabView.$zero ? otherView.label : otherView.text"
          size="xs"
          variant="ghost"
          @click="showView(shownFile.view === TabView.$zero ? otherView.view : TabView.$zero)"
        />
      </div>
    </WorkbenchEditorGroupBreadcrumbs>
    <div
      v-else-if="sheetOptions"
      :id="sheetControlsId"
      class="flex h-7.5 shrink-0 items-center justify-end gap-2 px-2.5 text-12 text-dimmed"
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
        v-if="shownTab?.tabType === TabType.TabCompare"
        :key="toTabKey(shownTab)"
        :tab="shownTab"
      />
      <WorkbenchEditorGroupSheet
        v-if="shownTab && sheetOptions"
        :key="toTabKey(shownTab)"
        :controls-target="`#${sheetControlsId}`"
        :options="sheetOptions"
        @show-script="showScript"
      />
      <WorkbenchEditorGroupRichText
        v-if="shownFile?.view === TabView.ViewRichText"
        :key="shownFile.id"
        :path="shownFile.id"
        @edit="keepShownTab"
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
