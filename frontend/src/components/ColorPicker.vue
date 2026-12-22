<script setup lang="ts">
import { computed } from "vue";

import { ORIGIN_COLORS, writeCssColor } from "@/lib/color";

defineProps<{
  /** What is colored, as "Color of the agent folder". */
  heading: string;
}>();

/** An origin color: one of the app's own, o1 to o16, a CSS color picked by hand, or "" for none. */
const color = defineModel<string>({ required: true });

const isCustom = computed(() => color.value !== "" && !ORIGIN_COLORS.includes(color.value));
const customColor = computed(() => (isCustom.value ? color.value : "#808080"));

const HEX_COLOR = /^#[\da-f]{6}$/i;

function pickHex(typed: string) {
  if (HEX_COLOR.test(typed)) {
    color.value = typed;
  }
}

// The app's own colors stand under the picker, the one in use marked.
const SWATCHES = ORIGIN_COLORS.map((origin) => ({
  value: origin,
  label: `Color ${origin.slice(1)}`,
}));
const SWATCH_UI = {
  fieldset: "grid grid-cols-8 gap-1.5",
  item: "group/swatch",
  label: "block",
};
</script>

<template>
  <div class="flex w-68 flex-col gap-3 p-3.5">
    <p class="text-13 font-semibold text-highlighted">{{ heading }}</p>
    <UColorPicker :model-value="customColor" @update:model-value="color = $event ?? ''" />
    <div class="flex items-center gap-2">
      <span
        class="size-8 shrink-0 rounded-md border border-accented"
        :style="{ background: writeCssColor(color) }"
      />
      <UInput
        aria-label="Hex color"
        class="flex-1"
        :model-value="customColor"
        size="sm"
        :ui="{ base: 'font-mono' }"
        @update:model-value="pickHex"
      />
    </div>
    <URadioGroup v-model="color" indicator="hidden" :items="SWATCHES" :ui="SWATCH_UI">
      <template #label="{ item }">
        <span
          class="block size-6 rounded-md border border-accented outline-offset-1 group-has-data-[state=checked]/swatch:outline-2 group-has-data-[state=checked]/swatch:outline-primary"
          :style="{ background: writeCssColor(item.value) }"
          :title="item.label"
        />
      </template>
    </URadioGroup>
  </div>
</template>
