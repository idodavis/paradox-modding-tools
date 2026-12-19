<script setup lang="ts">
import { xor } from "es-toolkit";
import { computed } from "vue";

import { formatCount, formatError } from "@/lib/format";
import { splitPath } from "@/lib/path";
import type { Game, NewMod, NewModOptions } from "@internal/install";

const { game, newMod } = defineProps<{
  game: Game;
  /** What Go says the mod is made of, or why it cannot be made, and none until it has answered. */
  newMod: NewMod | undefined;
}>();

/** What the user says of the mod, whole: its language and its folders too. */
const options = defineModel<NewModOptions>("options", { required: true });

const isNamed = computed(() => options.value.name.trim() !== "");
const made = computed(() => (isNamed.value && !newMod?.refusal ? newMod : undefined));
const folder = computed(() => splitPath(made.value?.folder ?? ""));
const launcherDescriptor = computed(() => splitPath(made.value?.launcherDescriptorPath ?? ""));

const madeFiles = computed(() => {
  if (made.value === undefined) {
    return [];
  }

  const { folder: modFolder, localizationPath, gameVersion } = made.value;
  const dependencies = options.value.dependencies?.length ?? 0;
  const says = [
    gameVersion === "" ? "" : `made for ${gameVersion}`,
    dependencies === 0 ? "" : `needs ${formatCount(dependencies, "mod")}`,
  ].filter((said) => said !== "");

  return [
    {
      // Shown with the slashes the game's own folders are named with, above it.
      name: localizationPath.slice(modFolder.length + 1).replaceAll("\\", "/"),
      description: "Its first localization file",
    },
    {
      name: game.descriptor ?? "",
      description: says.length === 0 ? "Its descriptor" : `Its descriptor: ${says.join(", ")}`,
    },
  ].filter((file) => file.name !== "");
});

function toggleFolder(toggled: string) {
  options.value = { ...options.value, folders: xor(options.value.folders ?? [], [toggled]) };
}
</script>

<template>
  <section class="flex flex-col gap-2 rounded-tile bg-muted p-3 text-12 ring ring-default">
    <p v-if="!isNamed" class="text-dimmed">Name the mod to see where it is made.</p>
    <p v-else-if="newMod === undefined" class="text-dimmed">Asking where it goes…</p>
    <p v-else-if="newMod.refusal" class="text-error">{{ formatError(newMod.refusal) }}</p>
    <div v-else class="flex min-w-0 flex-col gap-0.5">
      <span class="truncate text-dimmed" :title="folder.parent">In {{ folder.parent }}</span>
      <span class="flex items-center gap-1.5 font-mono text-highlighted">
        <UIcon class="size-3.5 shrink-0 text-dimmed" name="i-lucide-folder" />
        {{ folder.name }}
      </span>
    </div>

    <ul class="flex flex-col gap-1.5 pl-5">
      <li v-for="modFolder in game.modFolders ?? []" :key="modFolder.folder">
        <label class="flex items-start gap-2">
          <UCheckbox
            :model-value="(options.folders ?? []).includes(modFolder.folder)"
            @update:model-value="toggleFolder(modFolder.folder)"
          />
          <span class="flex min-w-0 flex-col">
            <span class="font-mono text-highlighted">{{ modFolder.folder }}</span>
            <span class="text-dimmed">{{ modFolder.holds }}</span>
          </span>
        </label>
      </li>
      <li v-for="file in madeFiles" :key="file.name" class="flex items-start gap-2">
        <UIcon class="mt-0.5 size-4 shrink-0 text-dimmed" name="i-lucide-file-text" />
        <span class="flex min-w-0 flex-col">
          <span class="font-mono wrap-anywhere text-highlighted">{{ file.name }}</span>
          <span class="text-dimmed">{{ file.description }}</span>
        </span>
      </li>
    </ul>

    <div v-if="launcherDescriptor.name" class="flex items-start gap-2">
      <UIcon class="mt-0.5 size-3.5 shrink-0 text-dimmed" name="i-lucide-file-text" />
      <span class="flex min-w-0 flex-col">
        <span class="font-mono text-highlighted">{{ launcherDescriptor.name }}</span>
        <span class="wrap-anywhere text-dimmed">
          In {{ launcherDescriptor.parent }}, where the launcher finds the mod by it
        </span>
      </span>
    </div>
  </section>
</template>
