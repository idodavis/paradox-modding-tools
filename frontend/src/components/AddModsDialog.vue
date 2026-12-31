<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { partition, uniqBy } from "es-toolkit";
import { computed, shallowRef } from "vue";

import { describeError, matchQuery, plural, toSentence } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { knownModsQuery } from "@/queries/workspace";
import type { Playset } from "@internal/engine/game/models";
import type { Mod } from "@services/workspace/models";

import { pickPath } from "./FileSelector.vue";
import ModAvatar from "./ModAvatar.vue";

/** The mods the user picked, and what the picked playsets have that is not added with them. */
export interface PickedMods {
  mods: Mod[];
  /** The mods switched off in the playsets, and those that are not on this computer. */
  skipped: Mod[];
  /** The name of the first playset picked, or "". */
  playset: string;
}

interface Item {
  value: string;
  label: string;
  detail: string;
  disabled?: boolean;
  mod?: Mod;
}

const { installId, taken } = defineProps<{
  installId: string;
  /** The folders of the mods that are in the workspace already. */
  taken: string[];
}>();
const emit = defineEmits<{ close: [picked?: PickedMods] }>();

/** Lays a row out as its box, the picture, the name, and what is said of it, on one line. */
const ROW_UI = {
  legend: "mb-0 px-2 pt-3 pb-1 text-12 font-medium text-dimmed",
  fieldset: "gap-y-px",
  item: "items-center rounded-md px-2 py-1 hover:bg-accented",
  wrapper: "flex min-w-0 grow items-center",
  label: "flex min-w-0 grow items-center gap-2.5 text-13",
};
const PLAYSET = "playset:";

/** The folders browsed to, whose mods are listed beside the others. */
const dirs = shallowRef<string[]>([]);
const { data, error, isLoading } = useQuery(() => ({
  ...knownModsQuery({ installId, dirs: dirs.value }),
  placeholderData: (previous) => previous,
}));
const mods = computed(() => (data.value?.mods ?? []).filter((mod) => !mod.broken));
const playsets = computed(() => data.value?.playsets ?? []);

const filter = shallowRef("");
/** What is picked in all the groups: a mod by its folder, and a playset by its id after its mark. */
const picked = shallowRef<string[]>([]);
const groups = computed(() =>
  [
    { legend: "Playsets", items: playsets.value.map(toPlaysetItem) },
    { legend: "Local Mods", items: mods.value.filter((mod) => !mod.external).map(toItem) },
    {
      legend: "Steam Workshop",
      note: "Added as external mods, read-only.",
      items: mods.value.filter((mod) => mod.external).map(toItem),
    },
  ]
    .map((group) => ({
      ...group,
      items: group.items.filter(({ label }) => matchQuery(filter.value, label)),
    }))
    .filter(({ items }) => items.length),
);
const emptyText = computed(() => {
  if (error.value) return describeError(error.value);
  if (isLoading.value) return "Reading the mods on this computer.";

  return filter.value.trim() ? "Nothing matches." : "No mods for this game on this computer.";
});
/** The boxes that are ticked. The mods in the workspace already are, and cannot be picked. */
const ticked = computed({
  get: () => [...picked.value, ...taken],
  set: (values) => (picked.value = values.filter((value) => !taken.includes(value))),
});

const answer = computed((): PickedMods => {
  const lists = playsets.value.filter(({ id }) => picked.value.includes(PLAYSET + id));
  const wanted = uniqBy(
    [
      ...findMods(lists.flatMap(({ folders }) => folders ?? [])),
      ...mods.value.filter(({ dir }) => picked.value.includes(dir)),
    ],
    ({ dir }) => dir,
  ).filter(({ dir }) => !taken.includes(dir));
  const [missing, found] = partition(wanted, ({ broken }) => broken);
  const present = new Set([...wanted.map(({ dir }) => dir), ...taken]);
  const off = findMods(lists.flatMap(({ offFolders }) => offFolders ?? [])).filter(
    ({ dir }) => !present.has(dir),
  );

  return { mods: found, skipped: [...missing, ...off], playset: lists[0]?.name ?? "" };
});

const { mutate: browse, isLoading: isBrowsing } = useMutation({
  mutation: async () => {
    const path = await pickPath("", { CanChooseFiles: false, CanChooseDirectories: true });
    if (!path) return;
    const next = [...new Set([...dirs.value, path])];
    const known = await loadQuery(knownModsQuery({ installId, dirs: next }));
    dirs.value = next;
    // Go may have listed the folder already, in another case.
    const isPath = (dir: string) => dir.toLowerCase() === path.toLowerCase();
    const dir = known?.mods?.find((mod) => isPath(mod.dir))?.dir ?? path;
    if (!ticked.value.includes(dir)) picked.value = [...picked.value, dir];
  },
});

function findMods(folders: string[]): Mod[] {
  return folders.flatMap((folder) => data.value?.mods?.find(({ dir }) => dir === folder) ?? []);
}

function toItem(mod: Mod): Item {
  const isTaken = taken.includes(mod.dir);

  return {
    value: mod.dir,
    label: mod.descriptor.name || mod.dir,
    detail: isTaken ? "Already in the workspace" : mod.descriptor.version,
    disabled: isTaken,
    mod,
  };
}

function toPlaysetItem({ id, name, folders, offFolders }: Playset): Item {
  const missing = findMods(folders ?? []).filter(({ broken }) => broken).length;
  const parts = [
    plural(folders?.length ?? 0, "mod"),
    offFolders?.length && `${offFolders.length} off`,
    missing && `${missing} missing`,
  ];

  return { value: PLAYSET + id, label: name, detail: parts.filter(Boolean).join(", ") };
}
</script>

<template>
  <UModal
    title="Add Mods"
    :ui="{ content: 'sm:max-w-2xl', body: 'flex flex-col gap-1' }"
    @update:open="(open) => !open && emit('close')"
  >
    <template #body>
      <UInput
        v-model="filter"
        icon="i-lucide-search"
        :placeholder="`Filter ${plural(mods.length, 'mod')} and ${plural(playsets.length, 'playset')}`"
        class="w-full"
        autofocus
      />
      <div class="-mx-2 h-100 overflow-y-auto">
        <p v-if="data?.playsetsError" class="px-2 pt-3 text-12 text-warning">
          {{ toSentence(data.playsetsError) }}
        </p>
        <UCheckboxGroup
          v-for="group in groups"
          :key="group.legend"
          v-model="ticked"
          :items="group.items"
          :ui="ROW_UI"
        >
          <template #legend>
            {{ group.legend }}
            <span v-if="group.note" class="ms-1.5 font-normal">{{ group.note }}</span>
          </template>
          <template #label="{ item }">
            <ModAvatar v-if="item.mod" :mod="item.mod" size="xs" />
            <UIcon v-else name="i-lucide-list-ordered" class="mx-0.5 size-5 shrink-0 text-dimmed" />
            <span class="min-w-0 grow truncate text-highlighted" :title="item.label">{{
              item.label
            }}</span>
            <span class="max-w-52 shrink-0 truncate text-12 text-dimmed">{{ item.detail }}</span>
            <span
              v-if="item.mod"
              class="w-20 shrink-0 truncate text-12"
              :class="item.mod.otherVersion ? 'text-warning' : 'text-dimmed'"
              title="Game version"
              >{{ item.mod.descriptor.supportedVersion || "Not set" }}</span
            >
          </template>
        </UCheckboxGroup>
        <p v-if="!groups.length" class="px-2 pt-3 text-13 text-dimmed">{{ emptyText }}</p>
      </div>
    </template>
    <template #footer>
      <UButton
        label="Browse for a folder…"
        icon="i-lucide-folder"
        :loading="isBrowsing"
        @click="browse()"
      />
      <span class="grow" />
      <UButton label="Cancel" @click="emit('close')" />
      <UButton
        :label="answer.mods.length ? `Add ${plural(answer.mods.length, 'mod')}` : 'Add mods'"
        color="primary"
        variant="solid"
        :disabled="!answer.mods.length"
        @click="emit('close', answer)"
      />
    </template>
  </UModal>
</template>
