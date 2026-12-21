<script setup lang="ts">
defineProps<{
  /** Which step it stands before, counted from 1. */
  step: number;
}>();
</script>

<template>
  <span
    class="flex size-5 shrink-0 items-center justify-center rounded-full bg-accented text-11 text-highlighted"
  >
    {{ step }}
  </span>
</template>
