<script setup lang="ts">
import { xor } from "es-toolkit";
import { computed } from "vue";

import { formatCount, formatList } from "@/lib/format";
import { splitPath } from "@/lib/path";
import type { Game, ModFolder, NewMod, NewModOptions } from "@internal/install";

const { game, newMod, languageLabel, hasTips } = defineProps<{
  game: Game;
  /** What Go says the mod is made of, or why it cannot be made, and none until it has answered. */
  newMod: NewMod | undefined;
  /** The name of the language its first localization file is made for. */
  languageLabel: string;
  /** Whether each folder has a line on what it holds, as a new modder is shown. */
  hasTips: boolean;
}>();

/** What the user says of the mod. With no folders said, every one of the game's is made. */
const options = defineModel<NewModOptions>("options", { required: true });

const isNamed = computed(() => options.value.name.trim() !== "");
const made = computed(() => (isNamed.value && !newMod?.refusal ? newMod : undefined));
const folder = computed(() => splitPath(made.value?.folder ?? ""));
const launcherDescriptor = computed(() => splitPath(made.value?.launcherDescriptorPath ?? ""));
const isBesideFolder = computed(() => launcherDescriptor.value.parent === folder.value.parent);
const launcherDescriptorLine = computed(() =>
  isBesideFolder.value
    ? "Beside the mod's folder, not in it. The launcher finds your mod through this file, so it is always put here."
    : `Points the launcher at ${made.value?.folder}`,
);

// A folder is said by its last names alone, so that it reads whole in the narrow column; its
// whole path is its title.
const SHOWN_NAMES = 4;

function shortenPath(path: string) {
  const names = path.split(/[\\/]/);
  const separator = path.includes("\\") ? "\\" : "/";

  return names.length <= SHOWN_NAMES ? path : ["…", ...names.slice(-SHOWN_NAMES)].join(separator);
}

const folders = computed(
  () => options.value.folders ?? (game.modFolders ?? []).map((modFolder) => modFolder.folder),
);

function toggleFolder(toggled: string) {
  options.value = { ...options.value, folders: xor(folders.value, [toggled]) };
}

function describeFolder(modFolder: ModFolder) {
  const holds = hasTips ? modFolder.holds : "";
  if (modFolder.folder !== made.value?.localizationFolder) {
    return holds;
  }

  return holds
    ? `${holds}, with a first file in ${languageLabel}`
    : `With a first file in ${languageLabel}`;
}

const descriptorLine = computed(() => {
  const gameVersion = made.value?.gameVersion ?? "";
  const dependencyCount = options.value.dependencies?.length ?? 0;

  return formatList(
    [
      "Its name",
      `version ${made.value?.version}`,
      gameVersion === "" ? "" : `the game's version it is made for, ${gameVersion}`,
      dependencyCount === 0 ? "" : `the ${formatCount(dependencyCount, "mod")} it depends on`,
    ].filter((said) => said !== ""),
  );
});
</script>

<template>
  <div class="text-12">
    <p v-if="!isNamed" class="px-4.25 py-1.5 text-dimmed">Name the mod to see where it is made.</p>
    <p v-else-if="newMod === undefined" class="px-4.25 py-1.5 text-dimmed">Asking where it goes…</p>
    <template v-else-if="made">
      <p class="px-4.25 pb-1 break-words text-dimmed" :title="folder.parent">
        In {{ shortenPath(folder.parent) }}
      </p>
      <div class="flex items-start gap-2.25 px-4.25 py-1.5">
        <UIcon class="mt-0.5 size-3.5 shrink-0 text-dimmed" name="i-lucide-folder" />
        <span class="flex min-w-0 flex-col">
          <span class="font-mono text-highlighted">{{ folder.name }}</span>
          <span v-if="hasTips" class="text-dimmed">
            Your mod. Everything you write goes in here.
          </span>
        </span>
      </div>
    </template>

    <label
      v-for="modFolder in game.modFolders ?? []"
      :key="modFolder.folder"
      class="flex items-start gap-2.25 py-1.5 pr-4.25 pl-10"
    >
      <UCheckbox
        :model-value="folders.includes(modFolder.folder)"
        @update:model-value="toggleFolder(modFolder.folder)"
      />
      <span class="flex min-w-0 flex-col">
        <span class="font-mono text-highlighted">{{ modFolder.folder }}</span>
        <span class="text-dimmed">{{ describeFolder(modFolder) }}</span>
      </span>
    </label>

    <template v-if="made">
      <div class="flex items-start gap-2.25 py-1.5 pr-4.25 pl-10">
        <UIcon class="mt-0.5 size-3.5 shrink-0 text-dimmed" name="i-lucide-file-text" />
        <span class="flex min-w-0 flex-col">
          <span class="font-mono text-highlighted">{{ game.descriptor }}</span>
          <span class="text-dimmed">{{ descriptorLine }}</span>
        </span>
      </div>
      <template v-if="launcherDescriptor.name">
        <p
          v-if="!isBesideFolder"
          class="px-4.25 pt-2.5 pb-1 break-words text-dimmed"
          :title="launcherDescriptor.parent"
        >
          In {{ shortenPath(launcherDescriptor.parent) }}
        </p>
        <div class="flex items-start gap-2.25 px-4.25 py-1.5">
          <UIcon class="mt-0.5 size-3.5 shrink-0 text-dimmed" name="i-lucide-file-text" />
          <span class="flex min-w-0 flex-col">
            <span class="font-mono text-highlighted">{{ launcherDescriptor.name }}</span>
            <span class="wrap-anywhere text-dimmed">{{ launcherDescriptorLine }}</span>
          </span>
        </div>
      </template>
    </template>
  </div>
</template>
