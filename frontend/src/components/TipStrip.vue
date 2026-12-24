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
const hasTips = computed(() => readSetting<boolean>(SettingKey.TipsSetting));

/** Titles the tip with its whole text, which its one line may cut and which its slot alone knows. */
function titleTip(event: PointerEvent) {
  const tip = event.currentTarget as HTMLElement;

  tip.title = tip.textContent;
}

function turnOff() {
  writeSetting(SettingKey.TipsSetting, false);
  showToast({
    title: "Tips are off",
    description: "The bulb in the status bar turns them on again.",
  });
}
</script>

<template>
  <UAlert
    v-if="hasTips"
    close
    color="neutral"
    icon="i-lucide-lightbulb"
    orientation="horizontal"
    :ui="{
      root: 'shrink-0 rounded-none border-t border-default bg-muted px-3.5 py-3.25',
      icon: 'text-primary',
    }"
    variant="soft"
    @update:open="turnOff"
  >
    <template #description>
      <div class="truncate" @pointerover="titleTip"><slot /></div>
    </template>
  </UAlert>
</template>
