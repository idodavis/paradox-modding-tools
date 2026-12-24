<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import { appWindowsQuery, useCloseAppWindow, useShowAppWindow } from "@/queries/app";

const { name } = defineProps<{
  /** The name of the app window the part is shown in. */
  name: string;
}>();

const { data: appWindows } = useQuery(appWindowsQuery);
const title = computed(() => appWindows.value?.find((other) => other.name === name)?.title);
const { mutate: closeAppWindow } = useCloseAppWindow();
const { mutate: showAppWindow } = useShowAppWindow();
</script>

<template>
  <div class="flex items-center gap-2 px-3 py-2 text-12 text-dimmed">
    <span class="min-w-0">{{ title }} is in its own window.</span>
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
