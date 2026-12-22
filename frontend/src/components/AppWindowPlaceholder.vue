<script setup lang="ts">
import { useCloseAppWindow, useShowAppWindow } from "@/queries/app";

const { name } = defineProps<{
  /** The name of the app window the part is shown in. */
  name: string;
}>();

const { mutate: closeAppWindow } = useCloseAppWindow();
const { mutate: showAppWindow } = useShowAppWindow();
</script>

<template>
  <div class="flex items-center gap-2 px-3 py-2 text-12 text-dimmed">
    <span class="min-w-0 flex-1">In its own window.</span>
    <UButton icon="i-lucide-undo-2" label="Bring back" size="xs" @click="closeAppWindow(name)" />
    <UButton
      color="neutral"
      icon="i-lucide-app-window"
      label="Show window"
      size="xs"
      variant="outline"
      @click="showAppWindow(name)"
    />
  </div>
</template>
