<script setup lang="ts">
import { computed } from "vue";

import { useWorkspaceStore } from "@/stores/workspace";
import type { Mod } from "@services/workspace/models";

const { origin = "", mod = undefined } = defineProps<{
  /** A mod of the open workspace by its id, the game or the agent folder. */
  origin?: string;
  /** A mod of any workspace, in place of the origin. */
  mod?: Mod;
}>();

const workspace = useWorkspaceStore();
const isDisabled = computed(() => (mod ? mod.disabled : workspace.isDisabled(origin)));
</script>

<template>
  <span
    :class="isDisabled && 'text-dimmed line-through'"
    :title="isDisabled ? 'Disabled' : undefined"
    >{{ mod ? workspace.nameMod(mod) : workspace.originName(origin) }}</span
  >
</template>
