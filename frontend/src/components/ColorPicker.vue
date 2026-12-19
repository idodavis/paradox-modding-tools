<script setup lang="ts">
import { computed } from "vue";

import { ORIGIN_COLORS, writeCssColor } from "@/lib/color";

/** An origin color: one of the app's own, o1 to o16, a CSS color picked by hand, or "" for none. */
const color = defineModel<string>({ required: true });

const isCustom = computed(() => color.value !== "" && !ORIGIN_COLORS.includes(color.value));
const customColor = computed(() => (isCustom.value ? color.value : "#808080"));
</script>

<template>
  <div class="flex flex-wrap items-center gap-1" role="radiogroup">
    <button
      v-for="origin in ORIGIN_COLORS"
      :key="origin"
      :aria-checked="origin === color"
      class="size-5 rounded-full ring-offset-2 ring-offset-(--ui-bg) aria-checked:ring-2 aria-checked:ring-primary"
      role="radio"
      :style="{ background: writeCssColor(origin) }"
      :title="`Color ${origin.slice(1)}`"
      type="button"
      @click="color = origin"
    />
    <UPopover>
      <UButton
        :color="isCustom ? 'primary' : 'neutral'"
        icon="i-lucide-pipette"
        :label="isCustom ? 'Picked by hand' : 'Custom color'"
        size="xs"
        variant="ghost"
      />
      <template #content>
        <UColorPicker
          class="p-2"
          :model-value="customColor"
          @update:model-value="color = $event ?? ''"
        />
      </template>
    </UPopover>
  </div>
</template>
