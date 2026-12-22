<script setup lang="ts">
const { severity } = defineProps<{
  /** A severity's key, as the findings name it. */
  severity: string;
}>();

const SEVERITY_ICONS: Record<string, string> = {
  critical: "i-lucide-octagon-x",
  error: "i-lucide-circle-x",
  warning: "i-lucide-triangle-alert",
  info: "i-lucide-info",
};
</script>

<template>
  <UIcon
    class="size-[1.1em] shrink-0"
    :name="SEVERITY_ICONS[severity] ?? 'i-lucide-info'"
    :style="{ color: `var(--severity-${severity})` }"
  />
</template>
