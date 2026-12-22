<script setup lang="ts">
import { computed } from "vue";

import { findFileIcon } from "@/lib/fileIcons";
import { listNamesWithin } from "@/lib/path";
import { GIT_LETTERS } from "@/queries/git";

const { path, folder, status } = defineProps<{
  path: string;
  /** The folder of the file's repository, which the file's own folders are shown below. */
  folder: string;
  /** git's letter for what changed of it, as GIT_LETTERS has it. */
  status: string;
}>();

const names = computed(() => listNamesWithin(folder, path) ?? [path]);
const words = computed(() => GIT_LETTERS[status]);
const fileIcon = computed(() => findFileIcon(path));
</script>

<template>
  <span class="flex min-w-0 flex-1 items-center gap-1.5">
    <img v-if="fileIcon" alt="" class="size-4 shrink-0" :src="fileIcon" />
    <UIcon v-else class="size-4 shrink-0 text-dimmed" name="i-lucide-file" />
    <span class="shrink-0 text-highlighted" :class="{ 'line-through': status === 'D' }">
      {{ names.at(-1) }}
    </span>
    <span class="min-w-0 flex-1 truncate text-start text-dimmed">
      {{ names.slice(0, -1).join("/") }}
    </span>
    <span
      class="w-3 shrink-0 text-center font-mono"
      :class="words?.textClass"
      :title="words?.label"
    >
      {{ words?.letter ?? status }}
    </span>
  </span>
</template>
