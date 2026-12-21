<script setup lang="ts">
import type { Site } from "@internal/document";

const { site, line } = defineProps<{
  site: Site;
  /** The line of code the site begins on. */
  line: string;
}>();
</script>

<template>
  <span class="flex min-w-0 flex-1 items-center gap-2">
    <slot />
    <code class="min-w-0 flex-1 truncate font-mono text-dimmed">{{ line }}</code>
    <slot name="trailing" />
    <span class="shrink-0 text-dimmed tabular-nums">
      {{ site.range.startLineNumber }}:{{ site.range.startColumn }}
    </span>
  </span>
</template>
