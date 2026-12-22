<script setup lang="ts">
import { computed } from "vue";

const { count, shownPosition } = defineProps<{
  /** How many times the text was found. */
  count: number;
  /** Which of them is shown, counted from 0. */
  shownPosition: number;
}>();

const emit = defineEmits<{
  /** The user steps to the next one found, by 1, or the one before, by -1. */
  step: [by: number];
  close: [];
}>();

/** The text that is looked for. */
const sought = defineModel<string>({ required: true });

const tally = computed(() => {
  if (sought.value === "") {
    return "";
  }
  return count === 0 ? "No results" : `${shownPosition + 1} of ${count}`;
});
</script>

<template>
  <div
    class="flex items-center gap-1 rounded-lg bg-elevated p-1 shadow-(--shadow)"
    @keydown.enter.exact.prevent="emit('step', 1)"
    @keydown.shift.enter.prevent="emit('step', -1)"
    @keydown.esc.stop="emit('close')"
  >
    <UInput
      v-model="sought"
      autofocus
      class="w-56"
      icon="i-lucide-search"
      placeholder="Find"
      size="sm"
    >
      <template v-if="sought" #trailing>
        <UButton
          aria-label="Clear the text"
          class="-me-1.5"
          icon="i-lucide-x"
          size="xs"
          variant="ghost"
          @click="sought = ''"
        />
      </template>
    </UInput>
    <span class="w-16 text-center text-11 text-dimmed">{{ tally }}</span>
    <UButton
      aria-label="The one before"
      icon="i-lucide-chevron-up"
      size="xs"
      variant="ghost"
      @click="emit('step', -1)"
    />
    <UButton
      aria-label="The next one"
      icon="i-lucide-chevron-down"
      size="xs"
      variant="ghost"
      @click="emit('step', 1)"
    />
    <UButton
      aria-label="Close the find box"
      icon="i-lucide-x"
      size="xs"
      variant="ghost"
      @click="emit('close')"
    />
  </div>
</template>
