<script setup lang="ts">
import { computed } from "vue";

import OriginPicture from "@/components/OriginPicture.vue";
import { pickPath } from "@/lib/dialog";
import type { Game, NewModOptions } from "@internal/install";
import type { Mod } from "@services/workspace";

const {
  game,
  modsAbove,
  refusal = "",
} = defineProps<{
  game: Game;
  /**
   * The mods above it in the load order whose descriptor names them. With none, the form asks for
   * no dependency.
   */
  modsAbove: Mod[];
  /** Why Go cannot make the mod, said at its name, and "" where it can. */
  refusal?: string;
}>();

/** What the user says of the mod. Its language and its folders are its page's to fill. */
const options = defineModel<NewModOptions>("options", { required: true });

/** The path of an image to copy as the mod's thumbnail, and "" for none. */
const thumbnail = defineModel<string>("thumbnail", { required: true });

function setOptions(changed: Partial<NewModOptions>) {
  options.value = { ...options.value, ...changed };
}

const dependencies = computed(() =>
  modsAbove.filter((mod) =>
    (options.value.dependencies ?? []).some((needed) => needed.name === mod.descriptor.name),
  ),
);

function setDependencies(mods: Mod[]) {
  setOptions({
    dependencies: mods.map(({ descriptor }) => ({ id: descriptor.id, name: descriptor.name })),
  });
}

async function pickParentFolder() {
  const title = `The folder to make ${options.value.name || "the mod"} in`;
  const folder = await pickPath("folder", title, options.value.parentFolder);
  if (folder !== "") {
    setOptions({ parentFolder: folder });
  }
}

async function pickThumbnail() {
  const path = await pickPath("file", "The mod's thumbnail", thumbnail.value);
  if (path !== "") {
    thumbnail.value = path;
  }
}
</script>

<template>
  <div class="grid grid-cols-2 gap-x-4 gap-y-3">
    <UFormField :error="refusal || false" label="Name">
      <UInput
        autofocus
        class="w-full"
        :model-value="options.name"
        placeholder="My first mod"
        @update:model-value="setOptions({ name: $event })"
      />
    </UFormField>
    <UFormField
      :help="game.fixedModFolder ? `${game.name} loads your own mods from here alone.` : undefined"
      label="Folder"
    >
      <UInput
        v-if="game.fixedModFolder"
        class="w-full"
        disabled
        icon="i-lucide-folder"
        model-value="The game's mod folder"
      />
      <UInput
        v-else
        class="w-full"
        icon="i-lucide-folder"
        :model-value="options.parentFolder"
        placeholder="The game's mod folder"
        readonly
      >
        <template #trailing>
          <UButton
            aria-label="Pick a folder"
            icon="i-lucide-ellipsis"
            size="xs"
            square
            variant="ghost"
            @click="pickParentFolder"
          />
        </template>
      </UInput>
    </UFormField>
    <UFormField v-if="game.descriptorDescription" hint="Optional" label="Description">
      <UInput
        class="w-full"
        :model-value="options.description"
        placeholder="Starts the Workshop listing"
        @update:model-value="setOptions({ description: $event })"
      />
    </UFormField>
    <UFormField class="col-start-2" hint="Optional" label="Thumbnail">
      <UInput
        class="w-full"
        icon="i-lucide-image"
        :model-value="thumbnail"
        placeholder="Pick a picture"
        readonly
      >
        <template #trailing>
          <UButton
            aria-label="Pick a picture"
            icon="i-lucide-ellipsis"
            size="xs"
            square
            variant="ghost"
            @click="pickThumbnail"
          />
        </template>
      </UInput>
    </UFormField>
    <UFormField
      v-if="modsAbove.length > 0"
      class="col-span-2"
      help="The mods above that it needs. Publish lists them as required items on Steam."
      hint="Optional"
      label="Depends on"
    >
      <UInputMenu
        class="w-full"
        :items="modsAbove"
        label-key="name"
        :model-value="dependencies"
        multiple
        open-on-click
        @update:model-value="setDependencies"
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
