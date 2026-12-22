<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import OriginPicture from "@/components/OriginPicture.vue";
import { pickPath } from "@/lib/dialog";
import { formatCount } from "@/lib/format";
import { matchesQuery } from "@/queries/app";
import type { Playset } from "@internal/install";
import type { Mod } from "@services/workspace";

const { knownMods, playsets, listedFolders } = defineProps<{
  /** The mods of the game that this computer has. */
  knownMods: Mod[];
  /** The launcher's playsets, each mod by its folder as a known mod spells it. */
  playsets: Playset[];
  /** The folders of the mods listed already, none of which is added twice. */
  listedFolders: string[];
}>();

const emit = defineEmits<{
  /** The user added mods, by their folders in the order to list them, with the playsets ticked. */
  add: [folders: string[], playsets: Playset[]];
}>();

const isOpen = defineModel<boolean>("open", { required: true });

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

const filter = computed(() => ({
  icon: "i-lucide-search",
  placeholder: `Filter ${formatCount(knownMods.length, "mod")} and ${formatCount(playsets.length, "playset")}`,
  ui: { base: "h-11 ps-10 text-13", leading: "ps-4" },
}));
const emptyText = computed(() =>
  sought.value === ""
    ? "PMT found no mod of this game on this computer."
    : "Nothing fits the filter.",
);

// The list: its rows 38 high, a ticked one lit, and its own tick drawn in place of the listbox's.
const LIST_UI = {
  root: "rounded-none ring-0",
  content: "max-h-[60vh]",
  group: "p-1.5",
  label: "px-2.5 pt-2.5 pb-1 text-11.5 font-semibold text-dimmed",
  item: "min-h-9.5 items-center gap-2.75 px-2.5 py-0.5 text-13 data-[state=checked]:before:bg-primary/15",
  itemLabel: "font-medium text-highlighted",
  itemTrailing: "gap-3",
  itemTrailingIcon: "hidden",
  empty: "py-10 text-13 text-dimmed",
};

/** A row of the list: a playset or a mod. */
type Listed = Playset | Mod;

function isMod(listed: Listed | undefined): listed is Mod {
  return listed !== undefined && "descriptor" in listed;
}

function listGroup(heading: string, values: Listed[]) {
  const rows = values.map((value) => ({
    label: value.name,
    value,
    disabled: isMod(value) && listedFolders.includes(value.folder),
  }));

  return rows.length === 0
    ? []
    : [{ type: "label" as const, label: heading, value: undefined }, ...rows];
}

const listedRows = computed(() => {
  const mods = knownMods
    .filter((_, position) => isFound(playsets.length + position))
    .toSorted((one, other) => one.name.localeCompare(other.name));
  const own = mods.filter((mod) => !mod.isInWorkshop);
  const ofWorkshop = mods.filter((mod) => mod.isInWorkshop);

  return [
    listGroup(
      "Playsets from the game's launcher",
      playsets.filter((_, position) => isFound(position)),
    ),
    listGroup(`Your mod folder: ${formatCount(own.length, "mod")}, yours to edit and publish`, own),
    listGroup(
      `Workshop: ${formatCount(ofWorkshop.length, "mod")}, added as external mods, read only and never published`,
      ofWorkshop,
    ),
  ].filter((rows) => rows.length > 0);
});

// A ticked playset adds the mods it has switched on, in its order, before the mods ticked alone.
// The listbox types what it ticks as any row's value, a heading's undefined among them.
const ticked = ref<(Listed | undefined)[]>([]);
const tickedPlaysets = computed(() =>
  ticked.value.filter((listed): listed is Playset => listed !== undefined && !isMod(listed)),
);
const addedFolders = computed(() => {
  const folders = [
    ...tickedPlaysets.value.flatMap((playset) => playset.folders ?? []),
    ...ticked.value.filter(isMod).map((mod) => mod.folder),
  ];

  return [...new Set(folders)].filter((folder) => !listedFolders.includes(folder));
});
const addLabel = computed(() =>
  addedFolders.value.length === 0
    ? "Add mods"
    : `Add ${formatCount(addedFolders.value.length, "mod")}`,
);

function isTicked(listed: Listed | undefined) {
  return (
    listed !== undefined &&
    (ticked.value.includes(listed) || (isMod(listed) && listedFolders.includes(listed.folder)))
  );
}

function describePlayset(playset: Playset) {
  const inOrder = `${formatCount(playset.folders?.length ?? 0, "mod")} in its order`;
  const off = playset.offFolders?.length ?? 0;

  return off === 0 ? inOrder : `${inOrder}, ${off} more switched off`;
}

function describeMadeFor(mod: Mod) {
  return mod.descriptor.gameVersion ? `made for ${mod.descriptor.gameVersion}` : "no version";
}

function add(otherFolders: string[]) {
  emit("add", [...addedFolders.value, ...otherFolders], tickedPlaysets.value);
  isOpen.value = false;
}

async function browse() {
  const folder = await pickPath("folder", "The folder of a mod", "");
  if (folder !== "") {
    add([folder]);
  }
}

// The dialog opens again with nothing ticked and no filter.
function clear() {
  ticked.value = [];
  sought.value = "";
}
</script>

<template>
  <UModal
    v-model:open="isOpen"
    title="Add mods"
    :ui="{ content: 'sm:max-w-175', body: 'p-0 sm:p-0' }"
    @after:leave="clear"
  >
    <template #body>
      <UListbox
        v-model="ticked"
        v-model:search-term="sought"
        autofocus
        :filter="filter"
        ignore-filter
        :items="listedRows"
        multiple
        :ui="LIST_UI"
        value-key="value"
        :virtualize="{ estimateSize: 38 }"
      >
        <template #item-leading="{ item }">
          <UIcon
            class="size-4 shrink-0"
            :class="isTicked(item.value) ? 'text-primary' : 'text-dimmed'"
            :name="isTicked(item.value) ? 'i-lucide-square-check' : 'i-lucide-square'"
          />
          <OriginPicture
            v-if="isMod(item.value)"
            :has-name="false"
            :name="item.value.name"
            :picture="item.value.thumbnail"
          />
          <span
            v-else
            class="flex size-6 shrink-0 items-center justify-center rounded-chip bg-accented"
          >
            <UIcon class="size-3.5 text-dimmed" name="i-lucide-list" />
          </span>
        </template>
        <template #item-trailing="{ item }">
          <template v-if="isMod(item.value)">
            <span v-if="listedFolders.includes(item.value.folder)" class="text-12 text-dimmed">
              Listed already
            </span>
            <span class="w-29 truncate text-12 text-dimmed">
              {{ item.value.descriptor.version }}
            </span>
            <span class="w-31.5 truncate text-12 text-dimmed">
              {{ describeMadeFor(item.value) }}
            </span>
          </template>
          <span v-else-if="item.value" class="text-12 text-dimmed">
            {{ describePlayset(item.value) }}
          </span>
        </template>
        <template #empty>{{ emptyText }}</template>
      </UListbox>
    </template>
    <template #footer>
      <UButton
        class="me-auto"
        icon="i-lucide-folder"
        label="Browse for a folder…"
        @click="browse"
      />
      <UButton label="Cancel" variant="ghost" @click="isOpen = false" />
      <UButton
        color="primary"
        :disabled="addedFolders.length === 0"
        :label="addLabel"
        variant="solid"
        @click="add([])"
      />
    </template>
  </UModal>
</template>
