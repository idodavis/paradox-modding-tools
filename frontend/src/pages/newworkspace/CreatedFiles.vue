<script setup lang="ts">
import { computed } from "vue";

import { nameOf } from "@/lib/file";
import type { Game } from "@internal/engine/game/models";
import type { ModFolder } from "@services/workspace/models";

const { game, folder } = defineProps<{ game: Game; folder: ModFolder }>();
/** The game's folders that are made in the mod. */
const picked = defineModel<string[]>({ required: true });

const LINE = "flex items-start gap-2";

/** The files below the mod's folder, but for its descriptor. */
const paths = computed(() =>
  [folder.localization, folder.description, folder.thumbnail].filter(Boolean),
);

function toggle(name: string): void {
  picked.value = picked.value.includes(name)
    ? picked.value.filter((other) => other !== name)
    : [...picked.value, name];
}
</script>

<template>
  <div class="flex flex-col gap-2 text-12 text-dimmed">
    <p class="break-all">{{ folder.dir }}</p>
    <div :class="LINE">
      <UIcon name="i-lucide-folder" class="mt-0.5 size-3.5 shrink-0" />
      <span class="font-mono text-default">{{ nameOf(folder.path) }}</span>
    </div>
    <div class="flex flex-col gap-2 ps-5.5">
      <UCheckbox
        v-for="row in game.modFolders ?? []"
        :key="row.folder"
        :model-value="picked.includes(row.folder)"
        :label="row.folder"
        :description="row.holds"
        :ui="{ label: 'font-mono text-12 font-normal', description: 'text-12 text-dimmed' }"
        @update:model-value="toggle(row.folder)"
      />
      <div v-for="path in paths" :key="path" :class="LINE">
        <UIcon name="i-lucide-file" class="mt-0.5 size-3.5 shrink-0" />
        <span class="min-w-0 font-mono break-all text-default">{{ path }}</span>
      </div>
      <div :class="LINE">
        <UIcon name="i-lucide-file" class="mt-0.5 size-3.5 shrink-0" />
        <span class="flex flex-col">
          <span class="font-mono text-default">{{ game.descriptor }}</span>
          Version 1.0<template v-if="folder.supportedVersion"
            >, for game version {{ folder.supportedVersion }}</template
          >
        </span>
      </div>
    </div>
    <div v-if="folder.launcher" :class="LINE">
      <UIcon name="i-lucide-file" class="mt-0.5 size-3.5 shrink-0" />
      <span class="flex min-w-0 flex-col">
        <span class="font-mono break-all text-default">{{ folder.launcher }}</span>
        The launcher finds the mod by this file
      </span>
    </div>
  </div>
</template>
