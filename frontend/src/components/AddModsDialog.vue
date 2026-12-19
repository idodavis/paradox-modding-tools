<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { xor } from "es-toolkit";
import { computed, ref } from "vue";

import { pickPath } from "@/lib/dialog";
import { formatCount } from "@/lib/format";
import { matchesQuery } from "@/queries/app";
import type { Playset } from "@internal/install";
import type { Mod } from "@services/workspace";

import OriginPicture from "./OriginPicture.vue";

const { knownMods, playsets, listedFolders } = defineProps<{
  /** The mods of the game that this computer has. */
  knownMods: Mod[];
  /** The launcher's playsets, each mod by its folder as a known mod spells it. */
  playsets: Playset[];
  /** The folders of the mods listed already, none of which is added twice. */
  listedFolders: string[];
}>();

const emit = defineEmits<{
  /**
   * The user added mods, by their folders in the order to list them, with the playsets ticked.
   * Closed any other way, it gives nothing.
   */
  close: [added?: { folders: string[]; playsets: Playset[] }];
}>();

// The filter is Go's match on a playset's name and on a mod's name and folder.
const sought = ref("");
const choices = computed(() => [
  ...playsets.map((playset) => [playset.name]),
  ...knownMods.map((mod) => [mod.name, mod.folder]),
]);
const { data: hits } = useQuery(() => ({
  ...matchesQuery({ typed: sought.value, choices: choices.value, limit: choices.value.length }),
  enabled: sought.value !== "",
}));
const foundPositions = computed(() => new Set((hits.value ?? []).map((hit) => hit.choice)));

function isFound(position: number) {
  return sought.value === "" || foundPositions.value.has(position);
}

const shownPlaysets = computed(() => playsets.filter((_, position) => isFound(position)));
const modGroups = computed(() => {
  const shown = knownMods
    .filter((_, position) => isFound(playsets.length + position))
    .toSorted((one, other) => one.name.localeCompare(other.name));

  return [
    {
      heading: "Your mod folder",
      description: "yours to edit and publish",
      mods: shown.filter((mod) => !mod.isInWorkshop),
    },
    {
      heading: "Workshop",
      description: "added as external mods: read only, never published",
      mods: shown.filter((mod) => mod.isInWorkshop),
    },
  ].filter((modGroup) => modGroup.mods.length > 0);
});

// A ticked playset adds the mods it has switched on, in its order, before the mods ticked alone.
const tickedPlaysets = ref<Playset[]>([]);
const tickedFolders = ref<string[]>([]);
const addedFolders = computed(() => {
  const folders = [
    ...tickedPlaysets.value.flatMap((playset) => playset.folders ?? []),
    ...tickedFolders.value,
  ];

  return [...new Set(folders)].filter((folder) => !listedFolders.includes(folder));
});

function describePlayset(playset: Playset) {
  const inOrder = `${formatCount(playset.folders?.length ?? 0, "mod")} in its order`;
  const off = playset.offFolders?.length ?? 0;

  return off === 0 ? inOrder : `${inOrder}, ${off} more switched off`;
}

function add(otherFolders: string[]) {
  emit("close", {
    folders: [...addedFolders.value, ...otherFolders],
    playsets: tickedPlaysets.value,
  });
}

async function browse() {
  const folder = await pickPath("folder", "The folder of a mod", "");
  if (folder !== "") {
    add([folder]);
  }
}
</script>

<template>
  <UModal
    description="They go to the end of the load order, where you can drag them."
    title="Add mods"
    :ui="{ content: 'sm:max-w-2xl', body: 'p-0 sm:p-0', footer: 'justify-between' }"
  >
    <template #body>
      <div class="flex h-[60vh] flex-col">
        <UInput
          v-model="sought"
          autofocus
          class="m-3"
          icon="i-lucide-list-filter"
          :placeholder="`Filter ${formatCount(knownMods.length, 'mod')} and ${formatCount(playsets.length, 'playset')}`"
        />
        <div class="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-3 pb-3">
          <section v-if="shownPlaysets.length > 0" class="flex flex-col gap-1">
            <h3 class="text-11 font-medium text-dimmed">The launcher's playsets</h3>
            <label
              v-for="playset in shownPlaysets"
              :key="playset.name"
              class="flex h-9 items-center gap-2.5 rounded-md px-2 hover:bg-accented"
            >
              <UCheckbox
                :model-value="tickedPlaysets.includes(playset)"
                @update:model-value="tickedPlaysets = xor(tickedPlaysets, [playset])"
              />
              <UIcon class="size-4 shrink-0 text-dimmed" name="i-lucide-list-ordered" />
              <span class="min-w-0 flex-1 truncate text-13 text-highlighted">
                {{ playset.name }}
              </span>
              <span class="shrink-0 text-12 text-dimmed">{{ describePlayset(playset) }}</span>
            </label>
          </section>
          <section
            v-for="modGroup in modGroups"
            :key="modGroup.heading"
            class="flex flex-col gap-1"
          >
            <h3 class="text-11 font-medium text-dimmed">
              {{ modGroup.heading }}: {{ formatCount(modGroup.mods.length, "mod") }},
              {{ modGroup.description }}
            </h3>
            <label
              v-for="mod in modGroup.mods"
              :key="mod.folder"
              class="flex h-9 items-center gap-2.5 rounded-md px-2 hover:bg-accented"
              :title="mod.folder"
            >
              <UCheckbox
                :disabled="listedFolders.includes(mod.folder)"
                :model-value="
                  listedFolders.includes(mod.folder) || tickedFolders.includes(mod.folder)
                "
                @update:model-value="tickedFolders = xor(tickedFolders, [mod.folder])"
              />
              <OriginPicture
                class="flex-1 text-13 text-highlighted"
                :name="mod.name"
                :picture="mod.thumbnail"
              />
              <span v-if="listedFolders.includes(mod.folder)" class="shrink-0 text-12 text-dimmed">
                Listed already
              </span>
              <span
                class="shrink-0 font-mono text-12"
                :class="mod.isForOtherVersion ? 'text-warning' : 'text-dimmed'"
                :title="mod.isForOtherVersion ? 'Made for another version of the game' : undefined"
              >
                {{ mod.descriptor.gameVersion || "no version" }}
              </span>
            </label>
          </section>
          <p
            v-if="shownPlaysets.length === 0 && modGroups.length === 0"
            class="p-2 text-13 text-dimmed"
          >
            {{
              sought === ""
                ? "PMT found no mod of this game on this computer."
                : "Nothing fits the filter."
            }}
          </p>
        </div>
      </div>
    </template>
    <template #footer>
      <UButton icon="i-lucide-folder-search" label="Browse for a folder…" @click="browse" />
      <div class="flex gap-2">
        <UButton label="Cancel" @click="emit('close')" />
        <UButton
          color="primary"
          :disabled="addedFolders.length === 0"
          :label="`Add ${formatCount(addedFolders.length, 'mod')}`"
          variant="solid"
          @click="add([])"
        />
      </div>
    </template>
  </UModal>
</template>
