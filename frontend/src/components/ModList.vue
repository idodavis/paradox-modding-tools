<script
  setup
  lang="ts"
  generic="Row extends { id: string; name: string; thumbnail: string; color: string }"
>
import { useSortable } from "@vueuse/integrations/useSortable";
import { useTemplateRef } from "vue";

import OriginPicture from "./OriginPicture.vue";

const { canDrag = false } = defineProps<{
  /** Whether a row is dragged to another place, by its grip. */
  canDrag?: boolean;
}>();

/** The mods, in load order. */
const rows = defineModel<Row[]>({ required: true });

defineSlots<{
  /** A row's last columns, after its name. */
  default?: (props: { row: Row; position: number }) => unknown;
  /** What stands under a row, as the form of a new mod. */
  below?: (props: { row: Row; position: number }) => unknown;
}>();

// A row is dragged by its grip alone, which a list that cannot be dragged does not draw.
useSortable(useTemplateRef("list"), rows, { animation: 150, handle: ".mod-list-grip" });
</script>

<template>
  <ol
    ref="list"
    class="flex flex-col divide-y divide-default overflow-hidden rounded-tile ring ring-default"
  >
    <li v-for="(row, position) in rows" :key="row.id" class="flex flex-col bg-muted">
      <div class="flex h-10 items-center gap-2.5 px-2.5">
        <UIcon
          v-if="canDrag"
          class="mod-list-grip size-3.5 shrink-0 cursor-grab text-dimmed"
          name="i-lucide-grip-vertical"
        />
        <span class="w-5 shrink-0 text-end font-mono text-11 text-dimmed">{{ position + 1 }}</span>
        <OriginPicture
          class="flex-1 text-13 text-highlighted"
          :color="row.color"
          :name="row.name"
          :picture="row.thumbnail"
        />
        <slot :position="position" :row="row" />
      </div>
      <slot name="below" :position="position" :row="row" />
    </li>
  </ol>
</template>
