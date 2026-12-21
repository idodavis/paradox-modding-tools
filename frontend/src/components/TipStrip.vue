<script setup lang="ts">
import { computed } from "vue";

import { useSettings } from "@/app/useSettings";
import { useToasts } from "@/lib/useToasts";
import { SettingKey } from "@services/app";

defineSlots<{
  /** The tip, as one line. */
  default: () => unknown;
}>();

const { readSetting, writeSetting } = useSettings();
const { showToast } = useToasts();
const hasTips = computed(() => readSetting(SettingKey.TipsSetting, true));

function turnOff() {
  writeSetting(SettingKey.TipsSetting, false);
  showToast({
    title: "Tips are off",
    description: "The bulb in the status bar turns them on again.",
  });
}
</script>

<template>
  <aside
    v-if="hasTips"
    class="flex shrink-0 items-center gap-2.5 border-t border-default bg-elevated px-4 py-2 text-13 text-toned"
  >
    <UIcon class="size-4 shrink-0 text-primary" name="i-lucide-lightbulb" />
    <p class="min-w-0 flex-1"><slot /></p>
    <UButton
      aria-label="Turn the tips off"
      icon="i-lucide-x"
      size="xs"
      square
      variant="ghost"
      @click="turnOff"
    />
  </aside>
</template>
