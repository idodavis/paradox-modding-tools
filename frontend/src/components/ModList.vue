<script setup lang="ts" generic="Row extends { id: string; name: string; mod?: Mod }">
import { computed, nextTick, useTemplateRef } from "vue";
import { useSortable } from "@vueuse/integrations/useSortable";

import { matchQuery } from "@/lib/format";
import type { Mod } from "@services/workspace/models";

import ModAvatar from "./ModAvatar.vue";
import ModName from "./ModName.vue";

const {
  columns = "",
  filter = "",
  disabled = false,
} = defineProps<{
  /** The widths of the page's own columns as CSS grid tracks, such as "5rem 4.5rem". */
  columns?: string;
  /** Shows only the rows whose name has this text. They cannot be moved meanwhile. */
  filter?: string;
  /** Keeps the rows from being moved. */
  disabled?: boolean;
}>();
/** All the rows, in load order. */
const rows = defineModel<Row[]>({ required: true });
/** The id of the picked row, or "". */
const picked = defineModel<string>("picked", { default: "" });
defineSlots<{
  /** The headings of the page's columns, one element for each. */
  header?(): unknown;
  /** A row's cells, one element for each of the page's columns, an empty one too. */
  cells?(props: { row: Row; index: number }): unknown;
  /** What stands under a row, from its name on. */
  under?(props: { row: Row; index: number }): unknown;
}>();

const LINE = "col-span-full grid grid-cols-subgrid items-center border-b border-default ps-2 pe-3";
const PICKED =
  "bg-(--accent-soft) before:absolute before:inset-y-0 before:start-0 before:w-0.5 before:bg-primary";

const list = useTemplateRef<HTMLElement>("list");
const canMove = computed(() => !disabled && !filter.trim());
const shown = computed(() =>
  rows.value
    .map((row, index) => ({ row, index }))
    .filter(({ row }) => matchQuery(filter, row.name)),
);

// Without its grip a row cannot be dragged.
useSortable(list, rows, { handle: ".mod-grip", animation: 150, watchElement: true });

/** Gives the focus to a row by its place among the shown ones. */
function focusRow(place: number): void {
  (list.value?.children[place] as HTMLElement | undefined)?.focus();
}

async function moveRow(from: number, to: number): Promise<void> {
  const row = rows.value[from];
  if (!canMove.value || !row || !rows.value[to]) return;
  rows.value = rows.value.toSpliced(from, 1).toSpliced(to, 0, row);
  // A row that is moved in the page loses the focus.
  await nextTick();
  focusRow(to);
}
</script>

<template>
  <div
    class="grid content-start gap-x-2.5"
    :style="{ gridTemplateColumns: `0.875rem 1.25rem 1.5rem minmax(6rem, 1fr) ${columns}` }"
  >
    <div :class="LINE" class="sticky top-0 z-10 h-7.5 bg-default text-12 text-dimmed">
      <span />
      <span class="text-end">#</span>
      <span />
      <span>Mod</span>
      <slot name="header" />
    </div>
    <ol ref="list" class="col-span-full grid grid-cols-subgrid">
      <li
        v-for="({ row, index }, place) in shown"
        :key="row.id"
        :aria-current="picked === row.id"
        :aria-label="`${row.name}, ${index + 1} of ${rows.length}`"
        class="relative min-h-8 cursor-pointer content-center py-0.75 text-start text-13 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary"
        :class="[LINE, picked === row.id ? PICKED : 'hover:bg-accented']"
        tabindex="0"
        @click="picked = row.id"
        @keydown.enter.self="picked = row.id"
        @keydown.up.exact.self.prevent="focusRow(place - 1)"
        @keydown.down.exact.self.prevent="focusRow(place + 1)"
        @keydown.alt.up.exact.self.prevent="moveRow(index, index - 1)"
        @keydown.alt.down.exact.self.prevent="moveRow(index, index + 1)"
      >
        <UIcon
          v-if="canMove"
          class="mod-grip size-3.5 cursor-grab text-dimmed"
          name="i-lucide-grip-vertical"
        />
        <span v-else />
        <span class="text-end font-mono text-11 text-dimmed tabular-nums">{{ index + 1 }}</span>
        <ModAvatar v-if="row.mod" :mod="row.mod" size="xs" />
        <span v-else />
        <ModName v-if="row.mod" :mod="row.mod" class="truncate font-medium" />
        <span v-else class="truncate font-medium">{{ row.name }}</span>
        <slot :index="index" name="cells" :row="row" />
        <div v-if="$slots.under" class="col-start-4 -col-end-1 min-w-0">
          <slot :index="index" name="under" :row="row" />
        </div>
      </li>
    </ol>
  </div>
</template>
