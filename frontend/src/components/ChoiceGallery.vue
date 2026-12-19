<script setup lang="ts" generic="Value">
defineProps<{
  choices: { value: Value; label: string }[];
}>();

/** The value of the choice that is picked. */
const picked = defineModel<Value>({ required: true });

defineSlots<{
  /** Draws a choice's tile above its label, at a fixed size. */
  default: (props: { choice: { value: Value; label: string } }) => unknown;
}>();
</script>

<template>
  <div class="flex flex-wrap gap-2" role="radiogroup">
    <button
      v-for="choice in choices"
      :key="choice.label"
      :aria-checked="choice.value === picked"
      class="flex w-36 flex-col gap-1.5 rounded-tile p-1.5 text-left ring ring-default ring-inset hover:bg-elevated aria-checked:ring-2 aria-checked:ring-primary"
      role="radio"
      type="button"
      @click="picked = choice.value"
    >
      <slot :choice="choice" />
      <span class="truncate px-0.5 text-12 text-highlighted">{{ choice.label }}</span>
    </button>
  </div>
</template>
