<script setup lang="ts">
import { computed, useTemplateRef } from "vue";
import { useSortable } from "@vueuse/integrations/useSortable";

import { useWorkspaceStore, VANILLA } from "@/stores/workspace";

import ModAvatar from "./ModAvatar.vue";
import ModName from "./ModName.vue";
import ModSwitch from "./ModSwitch.vue";

const CHIP =
  "flex h-7 shrink-0 items-center gap-1.5 rounded-md border border-default bg-muted ps-1.5 pe-2.5 text-12 font-medium text-toned whitespace-nowrap";

const order = defineModel<string[]>("order", { required: true });
const { editable } = defineProps<{
  /** Whether the chips can be dragged, and each mod disabled. */
  editable: boolean;
}>();

const workspace = useWorkspaceStore();

useSortable(useTemplateRef<HTMLElement>("chips"), order, {
  animation: 150,
  handle: ".chip-handle",
  watchElement: true,
});

const chips = computed(() =>
  order.value.map((id) => ({ id, mod: workspace.listMods().find((mod) => mod.id === id) })),
);
</script>

<template>
  <div class="flex min-w-0 items-start gap-2">
    <span :class="CHIP">
      <span class="w-3 text-center font-mono text-11 text-dimmed">0</span>
      <span class="size-1.5 rounded-full" :style="{ background: workspace.originColor(VANILLA) }" />
      <ModName :origin="VANILLA" />
    </span>
    <ul ref="chips" class="flex min-w-0 flex-wrap items-center gap-2">
      <li v-for="(chip, i) in chips" :key="chip.id" class="flex shrink-0 items-center gap-2">
        <UIcon name="i-lucide-chevron-right" class="size-3.5 text-dimmed" />
        <span
          :class="[
            CHIP,
            {
              'chip-handle cursor-grab': editable,
              'border-dashed bg-transparent': chip.mod?.disabled,
            },
          ]"
        >
          <UIcon v-if="editable" name="i-lucide-grip-vertical" class="size-3.5 text-dimmed" />
          <span class="w-3 text-center font-mono text-11 text-dimmed">{{ i + 1 }}</span>
          <ModAvatar
            v-if="chip.mod"
            :mod="chip.mod"
            size="3xs"
            :class="{ 'opacity-45': chip.mod.disabled }"
          />
          <ModName :origin="chip.id" />
          <ModSwitch v-if="editable" :origin="chip.id" />
        </span>
      </li>
    </ul>
  </div>
</template>
