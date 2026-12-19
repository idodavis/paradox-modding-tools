<script setup lang="ts">
import { pickPath } from "@/lib/dialog";

const {
  picked,
  dialogTitle,
  emptyLabel = "None picked",
} = defineProps<{
  picked: "folder" | "file";
  /** The words of the system's dialog, as "The agent folder". */
  dialogTitle: string;
  /** The words shown where no path is picked. */
  emptyLabel?: string;
}>();

/** The path picked, and "" where none is. */
const path = defineModel<string>({ required: true });

async function changePath() {
  const newPath = await pickPath(picked, dialogTitle, path.value);
  if (newPath !== "") {
    path.value = newPath;
  }
}
</script>

<template>
  <div class="flex min-w-0 items-center gap-2">
    <span class="min-w-0 truncate font-mono text-12 text-toned" :title="path">
      {{ path || emptyLabel }}
    </span>
    <UButton class="shrink-0" label="Change…" size="sm" @click="changePath" />
  </div>
</template>
