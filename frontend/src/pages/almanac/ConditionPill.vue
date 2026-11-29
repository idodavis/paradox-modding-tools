<!-- A condition as a pill beside what it limits: a dot for which way it points, its word, and its box on hover. -->
<script setup lang="ts">
import type { Condition } from "@services/almanac/models";
import ConditionList from "./ConditionList.vue";

const {
  word,
  conditions,
  negated = false,
  refused = false,
  count = undefined,
} = defineProps<{
  word: string;
  conditions: Condition[];
  /** Whether the pill's word negates, as "only without" does, which turns the dot red. */
  negated?: boolean;
  /** Whether every condition the box lists must not hold, as under "must be false". */
  refused?: boolean;
  /** How many conditions the box holds, shown after the word. */
  count?: number;
}>();

/** How long the pointer rests on a pill before its box shows, in milliseconds. */
const OPEN_DELAY_MS = 150;
</script>

<template>
  <UPopover
    mode="hover"
    :open-delay="OPEN_DELAY_MS"
    :content="{ side: 'bottom', align: 'start', sideOffset: 4 }"
    :ui="{ content: 'bg-default' }"
  >
    <span
      class="inline-flex shrink-0 cursor-default items-center gap-1.25 rounded-full border border-accented px-2 text-11 leading-4.5 font-normal whitespace-nowrap text-[color-mix(in_srgb,var(--fg-2),var(--fg-3))]"
    >
      <span class="size-1.5 rounded-full" :class="negated ? 'bg-(--red)' : 'bg-(--green)'" />
      {{ word }}
      <span v-if="count" class="text-dimmed tabular-nums">{{ count }}</span>
    </span>
    <template #content>
      <div class="max-w-115 px-3 py-2 text-12 leading-5.5">
        <ConditionList :conditions="conditions" :refused="refused" />
      </div>
    </template>
  </UPopover>
</template>
