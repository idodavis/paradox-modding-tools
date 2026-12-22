<script setup lang="ts">
const { place = "items" } = defineProps<{
  /** Where in the status bar the items stand: after its own on the left, or at its right end. */
  place?: "items" | "end";
}>();
</script>

<template>
  <!-- A Teleport's content is outside the bar's own UTheme, so it is given the bar's look again. -->
  <Teleport defer :to="`#status-bar-${place}`">
    <UTheme :ui="{ button: { base: 'text-11 font-normal text-dimmed' } }">
      <slot />
    </UTheme>
  </Teleport>
</template>
