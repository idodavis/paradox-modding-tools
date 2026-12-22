<script setup lang="ts">
import { onMounted, useTemplateRef } from "vue";

import MatchedText from "@/components/MatchedText.vue";
import type { Range } from "@internal/jomini";

const {
  label = "",
  description = "",
  labelRanges = [],
  descriptionRanges = [],
  isPath = false,
  isChanged = false,
  isLit = false,
} = defineProps<{
  /** The row's name, and "" where its page's title or its heading says it. */
  label?: string;
  description?: string;
  /** Where a search fits the label. */
  labelRanges?: Range[];
  /** Where a search fits the description. */
  descriptionRanges?: Range[];
  /** Whether the description is a path, which is written in the code's font and trimmed. */
  isPath?: boolean;
  /** Whether the user changed what the row sets, which a dot at its left edge says. */
  isChanged?: boolean;
  /** Whether the row is lit and scrolled to, as the one Settings was opened at. */
  isLit?: boolean;
}>();

defineSlots<{
  /** The row's controls, at its right. */
  default: () => unknown;
  /** A control too wide to stand beside the row's words. */
  under?: () => unknown;
}>();

const settingsRow = useTemplateRef("settingsRow");

onMounted(() => {
  if (isLit) {
    settingsRow.value?.scrollIntoView({ block: "start" });
  }
});
</script>

<template>
  <div
    ref="settingsRow"
    class="group relative scroll-mt-5 border-b border-default py-1.75 last:border-b-0"
    :class="isLit ? '-mx-2.5 rounded-md bg-elevated px-2.5 ring ring-secondary' : ''"
  >
    <span
      v-if="isChanged"
      class="absolute top-5.5 size-1.5 rounded-full bg-primary"
      :class="isLit ? '-left-1.25' : '-left-3.75'"
      title="Changed by you"
    />
    <div class="flex min-h-9 items-center gap-5">
      <div class="min-w-0 flex-1">
        <p v-if="label" class="text-13 font-medium text-highlighted">
          <MatchedText :ranges="labelRanges" :text="label" />
        </p>
        <p
          v-if="description"
          class="text-12 text-dimmed"
          :class="isPath ? 'truncate font-mono text-11.5' : ''"
        >
          <MatchedText :ranges="descriptionRanges" :text="description" />
        </p>
      </div>
      <div class="flex shrink-0 items-center gap-2">
        <slot />
      </div>
    </div>
    <slot name="under" />
  </div>
</template>
