<script setup lang="ts">
import type { Mod } from "@services/workspace";

const { hasWords = false } = defineProps<{
  mod: Mod;
  /** Whether "made for" stands before the version. */
  hasWords?: boolean;
}>();
</script>

<template>
  <span
    class="shrink-0 text-12 tabular-nums"
    :class="mod.isForOtherVersion ? 'text-warning' : 'text-dimmed'"
    :title="mod.isForOtherVersion ? 'Made for another version of the game' : undefined"
  >
    <template v-if="hasWords && mod.descriptor.gameVersion">made for</template>
    {{ mod.descriptor.gameVersion || "no version" }}
  </span>
</template>
