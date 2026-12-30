<!-- A definition as a pill: its picture and name, which show it in the detail, and a button that opens its canvas. -->
<script lang="ts">
import type { InjectionKey } from "vue";

/** An Opening is how the Almanac page shows a definition a pill names, and opens its canvas. */
export interface Opening {
  select: (id: string) => void;
  ask: (id: string) => void;
}
export const OPENING: InjectionKey<Opening> = Symbol("opening");
/** CANVAS is the button that makes a node the canvas's subject. */
export const CANVAS = { icon: "i-lucide-locate-fixed", label: "Open its canvas" };
</script>

<script setup lang="ts">
import { inject } from "vue";

import type { Node } from "@services/almanac/models";
import NodePicture, { labelOf } from "./NodePicture.vue";

const { shown } = defineProps<{ shown: Node }>();

const opening = inject(OPENING, undefined);
</script>

<template>
  <span
    class="inline-flex h-6 max-w-full items-stretch overflow-hidden rounded-chip bg-elevated text-12 leading-4"
  >
    <button
      type="button"
      class="inline-flex min-w-0 cursor-pointer items-center gap-1.5 ps-1 pe-2 hover:bg-accented"
      @click="opening?.select(shown.id)"
    >
      <NodePicture :node="shown" class="size-4" />
      <span class="truncate">{{ labelOf(shown) }}</span>
      <slot />
    </button>
    <UTooltip v-if="shown.canvas" :text="CANVAS.label">
      <button
        type="button"
        class="grid w-5.5 shrink-0 cursor-pointer place-items-center text-dimmed hover:bg-accented hover:text-highlighted"
        :aria-label="CANVAS.label"
        @click="opening?.ask(shown.id)"
      >
        <UIcon :name="CANVAS.icon" class="size-3" />
      </button>
    </UTooltip>
  </span>
</template>
