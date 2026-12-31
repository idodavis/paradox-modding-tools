<script setup lang="ts">
import { computed } from "vue";

const { install } = defineProps<{ install: { version: string; updatedSince?: boolean } }>();

const text = computed(() => {
  if (!install.version) return "version unknown";

  return install.updatedSince ? `${install.version}, updated since` : install.version;
});
</script>

<template>
  <UTooltip
    text="Start the game once so that PMT can read its version"
    :disabled="!!install.version && !install.updatedSince"
  >
    <span>{{ text }}</span>
  </UTooltip>
</template>
