<script setup lang="ts">
import { computed } from "vue";

import type { Dependency, Game, NewModOptions } from "@internal/install";

import OriginPicture from "./OriginPicture.vue";
import PathPicker from "./PathPicker.vue";

/** A mod a new one can depend on, as a descriptor names a dependency, with its origin color. */
interface DependencyChoice extends Dependency {
  color: string;
}

const { game, dependencyChoices } = defineProps<{
  game: Game;
  /** The mods above it in the load order. With none, the form asks for no dependency. */
  dependencyChoices: DependencyChoice[];
}>();

/** What the user says of the mod. Its language and its folders are its page's to fill. */
const options = defineModel<NewModOptions>("options", { required: true });

/** The path of an image to copy as the mod's thumbnail, and "" for none. */
const thumbnail = defineModel<string>("thumbnail", { required: true });

function setOptions(changed: Partial<NewModOptions>) {
  options.value = { ...options.value, ...changed };
}

const dependencies = computed(() =>
  dependencyChoices.filter((choice) =>
    (options.value.dependencies ?? []).some((needed) => needed.name === choice.name),
  ),
);
</script>

<template>
  <div class="grid grid-cols-2 gap-x-4 gap-y-3">
    <UFormField label="Name">
      <UInput
        class="w-full"
        :model-value="options.name"
        placeholder="My first mod"
        @update:model-value="setOptions({ name: $event })"
      />
    </UFormField>
    <UFormField>
      <template #label>
        Folder
        <span v-if="game.fixedModFolder" class="text-dimmed">
          {{ game.name }} loads your own mods from here alone
        </span>
      </template>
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
    <UFormField v-if="game.descriptorDescription">
      <template #label>Description <span class="text-dimmed">optional</span></template>
      <UInput
        class="w-full"
        :model-value="options.description"
        placeholder="Starts the Workshop listing"
        @update:model-value="setOptions({ description: $event })"
      />
    </UFormField>
    <UFormField>
      <template #label>Thumbnail <span class="text-dimmed">optional</span></template>
      <PathPicker
        v-model="thumbnail"
        class="h-8"
        dialog-title="The mod's thumbnail"
        empty-label="Pick a picture"
        picked="file"
      />
    </UFormField>
    <UFormField v-if="dependencyChoices.length > 0" class="col-span-2">
      <template #label>
        Depends on
        <span class="text-dimmed">
          optional, the mods above that it needs. Publish lists them as required items on Steam.
        </span>
      </template>
      <UInputMenu
        class="w-full"
        :items="dependencyChoices"
        label-key="name"
        :model-value="dependencies"
        multiple
        open-on-click
        @update:model-value="
          setOptions({ dependencies: $event.map(({ id, name }) => ({ id, name })) })
        "
      >
        <template #tags-item-text="{ item }">
          <OriginPicture :color="item.color" :name="item.name" size="sm" />
        </template>
        <template #item-leading="{ item }">
          <OriginPicture :color="item.color" :has-name="false" :name="item.name" size="sm" />
        </template>
      </UInputMenu>
    </UFormField>
  </div>
</template>
