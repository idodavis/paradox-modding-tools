<script setup lang="ts">
defineProps<{
  /** Which step it stands before, counted from 1. */
  step: number;
}>();
</script>

<template>
  <span
    class="flex size-5.5 shrink-0 items-center justify-center rounded-full bg-elevated text-11 font-semibold text-toned ring ring-accented"
  >
    {{ step }}
  </span>
</template>
