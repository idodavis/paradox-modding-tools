<script setup lang="ts">
import { computed } from "vue";

import { fileUrl } from "@/lib/file";
import { toSentence } from "@/lib/format";
import type { ModFields, ModRow } from "@/lib/modFields";
import type { Game } from "@internal/engine/game/models";
import type { ModFolder } from "@services/workspace/models";

import FileSelector, { IMAGES } from "./FileSelector.vue";

const {
  game,
  folder = undefined,
  rows,
} = defineProps<{
  game: Game;
  /** The folder the mod would get, or why it cannot. */
  folder?: ModFolder;
  /** The mods it may need. */
  rows: readonly ModRow[];
}>();
const fields = defineModel<ModFields>({ required: true });
defineSlots<{
  /** Fields of the host's own, after the others. */
  default?(): unknown;
}>();

const mods = computed(() => rows.map(({ id, name }) => ({ label: name, value: id })));

function change(changes: Partial<ModFields>): void {
  fields.value = { ...fields.value, ...changes };
}
</script>

<template>
  <div class="grid grid-cols-2 gap-4">
    <UFormField
      label="Name"
      :error="folder?.error ? toSentence(folder.error) : undefined"
      :class="game.fixedModFolder && 'col-span-2'"
    >
      <UInput
        :model-value="fields.name"
        placeholder="Shown in the launcher and on Steam"
        class="w-full"
        autofocus
        @update:model-value="change({ name: `${$event}` })"
      />
    </UFormField>
    <UFormField v-if="!game.fixedModFolder" label="Folder">
      <FileSelector
        :path="fields.dir || folder?.dir"
        folder
        :filter="[]"
        @update:path="change({ dir: $event })"
      />
    </UFormField>
    <UFormField label="Description" hint="Optional">
      <UTextarea
        :model-value="fields.description"
        placeholder="For the Workshop page"
        :rows="1"
        autoresize
        class="w-full"
        @update:model-value="change({ description: `${$event}` })"
      />
    </UFormField>
    <UFormField label="Thumbnail" hint="Optional">
      <div class="flex items-center gap-2">
        <UAvatar
          v-if="fields.thumbnail"
          :src="fileUrl(fields.thumbnail)"
          icon="i-lucide-image"
          class="rounded-md border border-accented"
        />
        <FileSelector
          :path="fields.thumbnail"
          :filter="IMAGES"
          class="flex-1"
          @update:path="change({ thumbnail: $event })"
        />
      </div>
    </UFormField>
    <UFormField v-if="mods.length" label="Dependencies" hint="Optional" class="col-span-2">
      <USelectMenu
        :model-value="fields.dependencies"
        :items="mods"
        value-key="value"
        multiple
        placeholder="The mods it needs"
        class="w-full"
        @update:model-value="change({ dependencies: $event })"
      />
    </UFormField>
    <slot />
  </div>
</template>
