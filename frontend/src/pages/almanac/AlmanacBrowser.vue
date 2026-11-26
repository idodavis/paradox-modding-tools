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
import NodePicture, { labelOf } from "./NodePicture.vue";

const { subject = undefined } = defineProps<{
  /** The subject's node, whose row is filled. */
  subject?: Node;
}>();
const emit = defineEmits<{ select: [id: string] }>();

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

/** A Line is one line of the list, a heading or a row, at its depth below the tab. */
type Line =
  | { section: CatalogSection; isOpen: boolean; depth: number; look: (typeof HEADING_LOOKS)["top"] }
  | { row: Node; depth: number };
/** How far a line stands in from the one above it, in rem, so it starts under its heading's picture. */
const INDENT_REM = 1.375;
/** The icon of an event's folder and namespace, drawn where none of its events has a picture. */
const GROUP_ICONS: Record<string, string> = { folder: "i-lucide-folder", namespace: "i-lucide-app-window" };

const router = useRouter();
const workspace = useWorkspaceStore();
const settings = useSettingsStore();
const list = useTemplateRef("list");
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
/** The keys of the open headings. */
const opened = shallowRef<ReadonlySet<string>>(new Set());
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
const lines = computed(() => (sections.value ?? []).flatMap((section) => listLines(section, 0)));
const virtualize = computed(() => ({
  estimateSize: (position: number) => {
    const line = lines.value[position];
    return settings.toPixels(line && "section" in line ? line.look.rem : ROW_REM);
  },
  skipMeasurement: true,
}));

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
// The headings down to the subject's row open, and the list brings the row to the middle, once for each subject.
let revealed = "";
watch([sections, () => subject?.id], async ([listed, id]) => {
  const path = id && id !== revealed && !isPlaceholderData.value ? listHolding(listed ?? []) : [];
  if (!id || !path.length) return;
  revealed = id;
  opened.value = new Set([...opened.value, ...path]);
  await nextTick();
  showRow(id);
});
// A page shown again comes back scrolled to its top, so the list brings the subject's row back.
onActivated(() => subject && showRow(subject.id));

/** showRow brings a row to the middle of the list, where the list holds it. */
function showRow(id: string): void {
  const position = lines.value.findIndex((line) => "row" in line && line.row.id === id);
  if (position >= 0) list.value?.virtualizer?.scrollToIndex(position, { align: "center" });
}

/** listLines returns a heading's lines: the heading, then while it is open, or a search opens all, what it holds. */
function listLines(section: CatalogSection, depth: number): Line[] {
  const isOpen = !!search.value || opened.value.has(section.key);
  const heading: Line = { section, isOpen, depth, look: depth ? HEADING_LOOKS.inner : HEADING_LOOKS.top };
  if (!isOpen) return [heading];
  return [
    heading,
    ...(section.sections ?? []).flatMap((inner) => listLines(inner, depth + 1)),
    ...(section.rows ?? []).map((row): Line => ({ row, depth: depth + 1 })),
  ];
}

/** listHolding returns the keys of the headings down to the subject's row. */
function listHolding(listed: CatalogSection[]): string[] {
  return listed.flatMap((section) => (section.holds ? [section.key, ...listHolding(section.sections ?? [])] : []));
}

function toggle(key: string): void {
  const next = new Set(opened.value);
  if (!next.delete(key)) next.add(key);
  opened.value = next;
}
</script>

<template>
  <aside class="flex h-full min-h-0 w-full flex-col border-e border-default bg-muted">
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
    <UTabs
      :items="tabs"
      :model-value="current?.label"
      :content="false"
      variant="pill"
      size="sm"
      color="neutral"
      class="tabs @container px-3 pb-3"
      :ui="{ list: 'w-full', trigger: 'min-w-0 grow gap-1 px-1.5 text-12' }"
      @update:model-value="picked = String($event)"
    >
      <template #leading="{ item }">
        <NodePicture :node="item.picture" class="size-4.5" />
      </template>
    </UTabs>
    <UScrollArea
      v-if="lines.length"
      ref="list"
      v-slot="{ item }"
      :items="lines"
      :virtualize="virtualize"
      class="min-h-0 flex-1 border-t border-default p-1.5"
    >
      <div
        v-if="'section' in item"
        class="flex items-center gap-1 rounded-md pe-1 font-semibold hover:bg-elevated/60"
        :class="item.look.text"
        :style="{ height: `${item.look.rem}rem`, paddingInlineStart: `${item.depth * INDENT_REM}rem` }"
      >
        <button
          type="button"
          class="flex h-full min-w-0 grow items-center gap-2 text-start"
          :aria-expanded="item.isOpen"
          @click="toggle(item.section.key)"
        >
          <UIcon
            :name="item.isOpen ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
            class="size-3.5 shrink-0 text-dimmed"
          />
          <NodePicture v-if="item.section.group.picture" :node="item.section.group" :class="item.look.picture" />
          <img
            v-else-if="item.section.group.painting"
            :src="fileUrl(item.section.group.painting, PICTURE_SIDES.icon)"
            alt=""
            class="shrink-0 rounded-sm object-cover"
            :class="item.look.picture"
          />
          <UIcon
            v-else
            :name="GROUP_ICONS[item.section.group.what] ?? 'i-lucide-folder'"
            class="shrink-0 text-dimmed"
            :class="item.look.picture"
          />
          <span class="truncate" :class="GROUP_ICONS[item.section.group.what] && 'font-mono text-12'">{{
            labelOf(item.section.group)
          }}</span>
          <span v-if="item.section.group.year" class="shrink-0 text-11 font-normal text-dimmed">{{
            item.section.group.year === "0" ? "from the start" : `from ${item.section.group.year}`
          }}</span>
          <span class="ms-auto flex shrink-0 items-center gap-0.5">
            <OriginChip v-for="origin in item.section.origins" :key="origin" :origin="origin" dot />
          </span>
          <span class="rounded-sm bg-muted/80 px-1 text-11 font-normal text-muted tabular-nums">
            {{ describeCount(item.section.group.count) }}
          </span>
        </button>
        <UTooltip v-if="item.section.group.canvas" text="Open its canvas">
          <UButton
            icon="i-lucide-locate-fixed"
            color="secondary"
            variant="ghost"
            size="xs"
            square
            aria-label="Open its canvas"
            @click="emit('select', item.section.group.id)"
          />
        </UTooltip>
      </div>
      <button
        v-else
        type="button"
        class="flex w-full items-center gap-2 rounded-sm pe-2 text-start text-12 hover:bg-elevated"
        :class="item.row.id === subject?.id ? 'bg-accented text-highlighted hover:bg-accented' : 'text-toned'"
        :style="{ height: `${ROW_REM}rem`, paddingInlineStart: `${item.depth * INDENT_REM}rem` }"
        :aria-current="item.row.id === subject?.id"
        :title="labelOf(item.row)"
        @click="emit('select', item.row.id)"
      >
        <span class="w-3.5 shrink-0" />
        <NodePicture :node="item.row" class="size-4.5" />
        <span class="truncate" :class="!item.row.title && 'font-mono'">{{ labelOf(item.row) }}</span>
        <code
          v-if="item.row.summary"
          class="ml-auto max-w-2/5 shrink-0 truncate font-mono text-11 text-dimmed [direction:rtl]"
        >
          <bdi>{{ item.row.summary }}</bdi>
        </code>
        <OriginChip
          v-if="item.row.origin !== VANILLA"
          :origin="item.row.origin"
          dot
          :class="!item.row.summary && 'ms-auto'"
        />
      </button>
    </UScrollArea>
    <p v-else-if="search && !isPending" class="border-t border-default px-3 py-3 text-12 text-dimmed">
      Nothing matches.
    </p>
  </aside>
</template>

<style scoped>
/* The tabs stand two by two where CK3's four, the widest of the three games', would not fit one row (23.2rem).
   Nuxt UI's sliding marker moves only along a row, so there the picked tab is filled itself. */
@container (width < 23.3rem) {
  .tabs :deep([data-slot="list"]) {
    display: grid;
    grid-template-columns: 1fr 1fr;
    height: auto;
  }

  .tabs :deep([data-slot="indicator"]) {
    display: none;
  }

  .tabs :deep([data-slot="trigger"][data-state="active"]) {
    background: var(--ui-bg-accented);
  }
}
</style>
