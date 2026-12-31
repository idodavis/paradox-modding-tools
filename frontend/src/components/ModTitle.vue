<script setup lang="ts">
import { computed } from "vue";

import { useWorkspaceStore } from "@/stores/workspace";

import ModAvatar from "./ModAvatar.vue";
import ModName from "./ModName.vue";

const { origin } = defineProps<{ origin: string }>();

const workspace = useWorkspaceStore();
const mod = computed(() => workspace.listMods().find((row) => row.id === origin));
</script>

<template>
  <span class="inline-flex min-w-0 items-center gap-1.5 font-semibold text-highlighted">
    <ModAvatar v-if="mod" :mod="mod" size="3xs" />
    <span
      v-else
      class="size-2 shrink-0 rounded-full"
      :style="{ background: workspace.markColor(origin) }"
    />
    <ModName
      :origin="origin"
      class="truncate"
      :style="{ color: workspace.originTextColor(origin) }"
    />
  </span>
</template>
