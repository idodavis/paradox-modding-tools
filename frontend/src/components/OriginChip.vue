<script setup lang="ts">
import { useWorkspaceStore } from "@/stores/workspace";

import ModName from "./ModName.vue";

const { origin, dot = false } = defineProps<{
  origin: string;
  /** Shows the dot alone, with the name on resting. */
  dot?: boolean;
}>();

const workspace = useWorkspaceStore();
</script>

<template>
  <span
    :title="`${workspace.originName(origin)}${workspace.isDisabled(origin) ? ', disabled' : ''}`"
    class="inline-flex shrink-0 items-center"
    :class="
      !dot &&
      'h-5 max-w-full gap-1.5 rounded-chip border border-default bg-elevated ps-1.5 pe-2 text-11 font-medium text-toned'
    "
  >
    <span
      class="size-1.5 shrink-0 rounded-full"
      :style="{ background: workspace.markColor(origin) }"
    />
    <ModName v-if="!dot" :origin="origin" class="truncate" />
  </span>
</template>
