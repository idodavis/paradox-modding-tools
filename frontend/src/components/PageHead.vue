<script setup lang="ts">
const { summary = "", backTo = "" } = defineProps<{
  /** The page's title. */
  heading: string;
  /** One line that sums the page up, with a noun on every number. */
  summary?: string;
  /** The name of the route an arrow before the heading goes back to, and "" for no arrow. */
  backTo?: string;
}>();

defineSlots<{
  /** The page's tools, at the right. */
  default?: () => unknown;
}>();
</script>

<template>
  <header class="flex items-center gap-3">
    <UButton
      v-if="backTo"
      aria-label="Back"
      icon="i-lucide-arrow-left"
      square
      :to="{ name: backTo }"
      variant="ghost"
    />
    <div class="flex min-w-0 flex-col">
      <h1 class="truncate text-20 font-semibold text-highlighted">{{ heading }}</h1>
      <p v-if="summary" class="truncate text-13 text-dimmed">{{ summary }}</p>
    </div>
    <div class="ml-auto flex shrink-0 items-center gap-2">
      <slot />
    </div>
  </header>
</template>
