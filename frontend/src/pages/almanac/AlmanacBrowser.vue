<!-- The browser: the game's goods, buildings, technologies and events, a tab each, under the game's own headings. -->
<script setup lang="ts">
import { computed, nextTick, onActivated, shallowRef, useTemplateRef, watch } from "vue";
import { useQuery } from "@pinia/colada";
import { refDebounced } from "@vueuse/core";
import { useRouter } from "vue-router";

import type { CatalogSection, Node } from "@services/almanac/models";
import { describeCount } from "../../lib/format";
import { catalogQuery, catalogsQuery, fileUrl, PICTURE_SIDES } from "../../queries";
import { useSettingsStore } from "../../stores/settings";
import { useWorkspaceStore, VANILLA } from "../../stores/workspace";
import OriginChip from "../../ui/OriginChip.vue";
import SidePanel from "../../ui/SidePanel.vue";
import NodePicture, { labelOf } from "./NodePicture.vue";

/** A Line is a heading or a row with the name the tree's typing search reads, and a heading with what is under it. */
type Line = (CatalogSection & { label: string; children: Line[] }) | (Node & { label: string });

const SEARCH_DEBOUNCE_MS = 200;
/**
 * The look of a heading at the top and of one inside another: its height in rem, its text and its picture's size.
 * No line changes its height, so a resize never moves the list.
 */
const HEADING_LOOKS = {
  top: { rem: 2.125, text: "text-[0.78125rem] text-highlighted", picture: "size-5" },
  inner: { rem: 1.875, text: "text-12 text-[color-mix(in_srgb,var(--fg-1),var(--fg-2))]", picture: "size-4" },
};
const ROW_REM = 1.75;
/** The height in rem of the canvas's bar, which the row of tabs meets. */
const BAR_REM = 2.5;
/** How far a line stands in from the one above it, in rem, so it starts under its heading's picture. */
const INDENT_REM = 1.375;
/** The icon of an event's folder and namespace, drawn where none of its events has a picture. */
const GROUP_ICONS: Record<string, string> = { folder: "i-lucide-folder", namespace: "i-lucide-app-window" };

const { subject = undefined, collapsed = false } = defineProps<{
  /** The subject's node, whose row is filled. */
  subject?: Node;
  /** Whether the browser is folded to its rail of tabs. */
  collapsed?: boolean;
}>();
const emit = defineEmits<{ select: [id: string]; fold: []; unfold: [] }>();

const router = useRouter();
const workspace = useWorkspaceStore();
const settings = useSettingsStore();
const tree = useTemplateRef("tree");
const { data: catalogs } = useQuery(() => ({ ...catalogsQuery, enabled: workspace.isOpen() }));
/** The tab the user picked. It is "" while the list follows the subject. */
const picked = shallowRef("");
const current = computed(
  () =>
    catalogs.value?.find((catalog) => catalog.label === picked.value) ??
    catalogs.value?.find((catalog) => subject?.canvas && catalog.canvas === subject.canvas) ??
    catalogs.value?.[0],
);
const tabs = computed(() =>
  (catalogs.value ?? []).map((catalog) => ({
    label: catalog.label,
    value: catalog.label,
    picture: { picture: catalog.picture, silhouette: catalog.silhouette, type: catalog.types?.[0] },
  })),
);
const term = shallowRef("");
const search = refDebounced(term, SEARCH_DEBOUNCE_MS);
/** The keys of the headings the user opened. */
const opened = shallowRef<string[]>([]);
const {
  data: sections,
  isPending,
  isPlaceholderData,
} = useQuery(() => ({
  ...catalogQuery({
    types: current.value?.types ?? [],
    query: search.value,
    subject: subject?.id ?? "",
    open: [...opened.value].sort(),
  }),
  enabled: workspace.isOpen() && !!current.value,
}));
const headings = computed(() => (sections.value ?? []).map(makeHeading));
/** The keys of the open headings. A search opens every one. */
const expanded = computed(() => (search.value ? listKeys(sections.value ?? [], () => true) : opened.value));
/** The heights in rem of the lines the tree shows, in order, which place each line and the subject's row. */
const heights = computed(() => listHeights(headings.value, 1));
const virtualize = { estimateSize: (position: number) => settings.toPixels(heights.value[position]?.rem ?? ROW_REM) };

// The list follows the subject again from the next subject of another tab.
watch(
  () => subject?.database,
  () => (picked.value = ""),
);
// A search belongs to one tab, however the tab changes.
watch(
  () => current.value?.label,
  () => (term.value = ""),
);
// The headings down to the subject's row open, and the tree brings the row to the middle, once for each subject.
let revealed = "";
watch([sections, () => subject?.id], async ([listed, id]) => {
  const path =
    id && id !== revealed && !isPlaceholderData.value ? listKeys(listed ?? [], (section) => !!section.holds) : [];
  if (!id || !path.length) return;
  revealed = id;
  opened.value = [...new Set([...opened.value, ...path])];
  await nextTick();
  showRow(id);
});
// A page shown again comes back scrolled to its top, so the tree brings the subject's row back.
onActivated(() => subject && showRow(subject.id));

function makeHeading(section: CatalogSection): Line {
  const rows = (section.rows ?? []).map((row) => ({ ...row, label: labelOf(row) }));
  return {
    ...section,
    label: labelOf(section.group),
    children: [...(section.sections ?? []).map(makeHeading), ...rows],
  };
}

function listKeys(listed: CatalogSection[], predicate: (section: CatalogSection) => boolean): string[] {
  return listed.flatMap((section) =>
    predicate(section) ? [section.key, ...listKeys(section.sections ?? [], predicate)] : [],
  );
}

function listHeights(lines: Line[], level: number): { id: string; rem: number }[] {
  return lines.flatMap((line) => {
    if (!("children" in line)) return [{ id: line.id, rem: ROW_REM }];
    const heading = { id: line.key, rem: lookOf(level).rem };
    return expanded.value.includes(line.key) ? [heading, ...listHeights(line.children, level + 1)] : [heading];
  });
}

/** showRow brings a row to the middle of the tree. The tree cannot scroll to a line, so it adds the heights above. */
function showRow(id: string): void {
  const position = heights.value.findIndex((height) => height.id === id);
  const scroller = tree.value?.$el;
  if (position < 0 || !scroller) return;
  const above = heights.value.slice(0, position).reduce((total, height) => total + height.rem, 0);
  scroller.scrollTop = settings.toPixels(above + ROW_REM / 2) - scroller.clientHeight / 2;
}

/** choose shows a tab, unfolding the browser, or folds it when its open tab is chosen again. */
function choose(label: string): void {
  if (!collapsed && current.value?.label === label) return emit("fold");
  picked.value = label;
  if (collapsed) emit("unfold");
}

/** openHeadings keeps the headings the user opens and closes. While a search holds them all open, a click does nothing. */
function openHeadings(keys: string[]): void {
  if (!search.value) opened.value = keys;
}

/** select opens a row's canvas. The tree keeps no selection of its own: the subject's row is the one filled. */
function select(event: Event, line: Line): void {
  event.preventDefault();
  if (!("children" in line)) emit("select", line.id);
}

function lookOf(level: number): (typeof HEADING_LOOKS)["top"] {
  return level > 1 ? HEADING_LOOKS.inner : HEADING_LOOKS.top;
}
</script>

<template>
  <SidePanel
    :tabs="tabs"
    :shown="current?.label ?? ''"
    :collapsed="collapsed"
    :tabs-height="BAR_REM"
    class="h-full w-full"
    @choose="choose"
  >
    <template #icon="{ tab }"><NodePicture :node="tab.picture" class="size-4.5" /></template>
    <div class="flex items-center gap-1 p-3 pb-2">
      <UButton
        icon="i-lucide-arrow-left"
        variant="ghost"
        color="neutral"
        size="sm"
        square
        aria-label="Back"
        @click="router.back()"
      />
      <UButton
        icon="i-lucide-arrow-right"
        variant="ghost"
        color="neutral"
        size="sm"
        square
        aria-label="Forward"
        @click="router.forward()"
      />
      <UInput
        v-model.trim="term"
        icon="i-lucide-search"
        size="sm"
        :placeholder="`Search ${current?.label.toLowerCase() ?? ''}`"
        class="min-w-0 grow"
      />
    </div>
    <UTree
      v-if="headings.length"
      ref="tree"
      :items="headings"
      :expanded="expanded"
      :get-key="(line) => ('children' in line ? line.key : line.id)"
      :virtualize="virtualize"
      class="min-h-0 flex-1 border-t border-default p-1.5"
      @update:expanded="openHeadings"
      @select="select"
    >
      <template #item-wrapper="{ item: line, level, expanded: isOpen }">
        <div
          v-if="'children' in line"
          class="flex items-center gap-2 rounded-md pe-1 font-semibold hover:bg-elevated/60"
          :class="lookOf(level).text"
          :style="{ height: `${lookOf(level).rem}rem`, paddingInlineStart: `${(level - 1) * INDENT_REM}rem` }"
        >
          <UIcon
            :name="isOpen ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
            class="size-3.5 shrink-0 text-dimmed"
          />
          <NodePicture v-if="line.group.picture" :node="line.group" :class="lookOf(level).picture" />
          <img
            v-else-if="line.group.painting"
            :src="fileUrl(line.group.painting, PICTURE_SIDES.icon)"
            alt=""
            class="shrink-0 rounded-sm object-cover"
            :class="lookOf(level).picture"
          />
          <UIcon
            v-else
            :name="GROUP_ICONS[line.group.what] ?? 'i-lucide-folder'"
            class="shrink-0 text-dimmed"
            :class="lookOf(level).picture"
          />
          <span class="truncate" :class="GROUP_ICONS[line.group.what] && 'font-mono text-12'">{{ line.label }}</span>
          <span v-if="line.group.year" class="shrink-0 text-11 font-normal text-dimmed">{{
            line.group.year === "0" ? "from the start" : `from ${line.group.year}`
          }}</span>
          <span class="ms-auto flex shrink-0 items-center gap-0.5">
            <OriginChip v-for="origin in line.origins" :key="origin" :origin="origin" dot />
          </span>
          <span class="rounded-sm bg-muted/80 px-1 text-11 font-normal text-muted tabular-nums">
            {{ describeCount(line.group.count) }}
          </span>
          <UTooltip v-if="line.group.canvas" text="Open its canvas">
            <UButton
              icon="i-lucide-locate-fixed"
              color="secondary"
              variant="ghost"
              size="xs"
              square
              aria-label="Open its canvas"
              @click.stop="emit('select', line.group.id)"
            />
          </UTooltip>
        </div>
        <div
          v-else
          class="flex items-center gap-2 rounded-sm pe-2 text-12 hover:bg-elevated"
          :class="line.id === subject?.id ? 'bg-accented text-highlighted hover:bg-accented' : 'text-toned'"
          :style="{ height: `${ROW_REM}rem`, paddingInlineStart: `${(level - 1) * INDENT_REM}rem` }"
          :aria-current="line.id === subject?.id"
          :title="line.label"
        >
          <span class="w-3.5 shrink-0" />
          <NodePicture :node="line" class="size-4.5" />
          <span class="truncate" :class="!line.title && 'font-mono'">{{ line.label }}</span>
          <code
            v-if="line.summary"
            class="ml-auto max-w-2/5 shrink-0 truncate font-mono text-11 text-dimmed [direction:rtl]"
          >
            <bdi>{{ line.summary }}</bdi>
          </code>
          <OriginChip v-if="line.origin !== VANILLA" :origin="line.origin" dot :class="!line.summary && 'ms-auto'" />
        </div>
      </template>
    </UTree>
    <p v-else-if="search && !isPending" class="border-t border-default px-3 py-3 text-12 text-dimmed">
      Nothing matches.
    </p>
  </SidePanel>
</template>
