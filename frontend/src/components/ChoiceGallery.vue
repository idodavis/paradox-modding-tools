<script setup lang="ts" generic="Value">
defineProps<{
  choices: { value: Value; label: string }[];
}>();

/** The value of the choice that is picked. */
const picked = defineModel<Value>({ required: true });

defineSlots<{
  /** Draws a choice's picture above its label, five to a line. */
  default: (props: { choice: { value: Value; label: string } }) => unknown;
}>();
</script>

<template>
  <div class="grid grid-cols-5 gap-x-3 gap-y-2.75" role="radiogroup">
    <button
      v-for="choice in choices"
      :key="choice.label"
      :aria-checked="choice.value === picked"
      class="group/choice flex min-w-0 flex-col gap-1.5 text-left text-12 text-muted aria-checked:font-semibold aria-checked:text-highlighted"
      role="radio"
      type="button"
      @click="picked = choice.value"
    >
      <span
        class="block overflow-hidden rounded-md ring ring-accented group-hover/choice:ring-(--fg-3) group-aria-checked/choice:ring-2 group-aria-checked/choice:ring-primary"
      >
        <slot :choice="choice" />
      </span>
      <span class="truncate">{{ choice.label }}</span>
    </button>
  </div>
</template>
