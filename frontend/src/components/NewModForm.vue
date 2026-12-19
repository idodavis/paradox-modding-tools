<script setup lang="ts">
import type { Dependency, Game, NewModOptions } from "@internal/install";

import PathPicker from "./PathPicker.vue";

const { game, dependencyChoices } = defineProps<{
  game: Game;
  /** The mods above it in the load order, each as a descriptor names a dependency. */
  dependencyChoices: Dependency[];
}>();

/** What the user says of the mod. Its language and its folders are its page's to fill. */
const options = defineModel<NewModOptions>("options", { required: true });

/** The path of an image to copy as the mod's thumbnail, and "" for none. */
const thumbnail = defineModel<string>("thumbnail", { required: true });

function setOptions(changed: Partial<NewModOptions>) {
  options.value = { ...options.value, ...changed };
}
</script>

<template>
  <div class="grid grid-cols-2 gap-x-4 gap-y-3">
    <UFormField label="Name" required>
      <UInput
        class="w-full"
        :model-value="options.name"
        placeholder="My first mod"
        @update:model-value="setOptions({ name: $event })"
      />
    </UFormField>
    <UFormField
      :help="
        game.fixedModFolder
          ? `${game.name} loads your own mods from its mod folder alone.`
          : undefined
      "
      label="Folder"
    >
      <span v-if="game.fixedModFolder" class="flex h-8 items-center font-mono text-12 text-toned">
        The game's mod folder
      </span>
      <PathPicker
        v-else
        class="h-8"
        :dialog-title="`The folder to make ${options.name || 'the mod'} in`"
        empty-label="The game's mod folder"
        :model-value="options.parentFolder"
        picked="folder"
        @update:model-value="setOptions({ parentFolder: $event })"
      />
    </UFormField>
    <UFormField
      v-if="game.descriptorDescription"
      help="It begins the mod's Workshop listing."
      hint="Optional"
      label="Description"
    >
      <UInput
        class="w-full"
        :model-value="options.description"
        @update:model-value="setOptions({ description: $event })"
      />
    </UFormField>
    <UFormField hint="Optional" label="Thumbnail">
      <PathPicker
        v-model="thumbnail"
        class="h-8"
        dialog-title="The mod's thumbnail"
        empty-label="No thumbnail"
        picked="file"
      />
    </UFormField>
    <UFormField
      class="col-span-2"
      help="Its descriptor names them, so the launcher and the Workshop load them first."
      hint="Optional"
      label="Depends on"
    >
      <USelectMenu
        by="name"
        class="w-full"
        :disabled="dependencyChoices.length === 0"
        :items="dependencyChoices"
        label-key="name"
        :model-value="options.dependencies ?? []"
        multiple
        :placeholder="
          dependencyChoices.length === 0 ? 'No mod is above it in the load order' : 'No mod'
        "
        @update:model-value="setOptions({ dependencies: $event })"
      />
    </UFormField>
  </div>
</template>
