<script setup lang="ts">
defineProps<{
  choices: { value: string; label: string }[];
}>();

/** The value of the choice that is picked. */
const picked = defineModel<string>({ required: true });

defineSlots<{
  /** Draws a choice's picture above its label, five to a line. */
  default: (props: { choice: { value: string; label: string } }) => unknown;
}>();

const GALLERY_UI = {
  fieldset: "grid grid-cols-5 gap-x-3 gap-y-2.75",
  item: "group/choice min-w-0",
  wrapper: "items-stretch text-left",
  label:
    "truncate text-12 font-normal text-muted group-has-data-[state=checked]/choice:text-highlighted",
};
</script>

<template>
  <URadioGroup v-model="picked" indicator="hidden" :items="choices" :ui="GALLERY_UI">
    <template #label="{ item }">
      <span
        class="mb-1.5 block overflow-hidden rounded-md ring ring-accented group-hover/choice:ring-(--fg-3) group-has-data-[state=checked]/choice:ring-2 group-has-data-[state=checked]/choice:ring-primary"
      >
        <slot :choice="item" />
      </span>
      {{ item.label }}
    </template>
  </URadioGroup>
</template>
