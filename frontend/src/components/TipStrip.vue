<script setup lang="ts">
import { useSettingsStore } from "@/stores/settings";

const settings = useSettingsStore();
const toast = useToast();

function turnOff(): void {
  settings.write("general.tips", "false");
  toast.add({
    title: "Tips are off",
    description: "Turn them on again from the bulb in the status bar, or in Settings.",
    icon: "i-lucide-lightbulb",
  });
}
</script>

<template>
  <div
    v-if="settings.isOn('general.tips')"
    class="flex shrink-0 items-start gap-3 border-t border-default bg-muted py-3 pr-2.5 pl-4.5 text-13 text-toned"
  >
    <UIcon name="i-lucide-lightbulb" class="mt-0.5 size-4 shrink-0 text-primary" />
    <div class="min-w-0 grow leading-5"><slot /></div>
    <UTooltip text="Turn tips off">
      <UButton
        icon="i-lucide-x"
        variant="ghost"
        size="xs"
        square
        aria-label="Turn tips off"
        @click="turnOff()"
      />
    </UTooltip>
  </div>
</template>
