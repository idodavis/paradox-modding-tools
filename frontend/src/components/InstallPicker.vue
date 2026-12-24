<script setup lang="ts">
import { computed, ref } from "vue";

import { pickPath } from "@/lib/dialog";
import { formatCount, formatScan } from "@/lib/format";
import { InstallState } from "@internal/install";
import type { Game } from "@internal/install";
import type { Install, OpenWorkspace } from "@services/workspace";

const {
  game,
  installs,
  canPick = false,
  canAdd = false,
  openWorkspace = null,
} = defineProps<{
  game: Game;
  /** The game's installs: those added, and those a store knows that are not. */
  installs: Install[];
  /** Whether one of the added installs is picked here, where they are listed alone else. */
  canPick?: boolean;
  /** Whether an install is added here: one a store knows, or another folder. */
  canAdd?: boolean;
  /** The open workspace, whose install's line says what the game's documentation lists. */
  openWorkspace?: OpenWorkspace | null;
}>();

const emit = defineEmits<{
  /** The user added an install, which has no id, or picked another folder for one. */
  save: [install: Pick<Install, "id" | "game" | "name" | "folder" | "version">];
  /** The user asked to delete an install, which is theirs to confirm. */
  remove: [install: Install];
}>();

/** The id of the install that is picked, and "" where none is. */
const pickedId = defineModel<string>({ default: "" });

// The radio group gives an item an id of its own, so each install stands within its item.
const added = computed(() =>
  installs
    .filter((install) => install.id !== "")
    .map((install) => ({ value: install.id, install })),
);
const found = computed(() => installs.filter((install) => install.store !== ""));

// A card per added install, lit while picked. Where none is picked here the cards are shown alone,
// so the group is held back without looking it.
const ADDED_UI = {
  fieldset: "gap-2",
  item: "bg-elevated py-2.5 pe-2 opacity-100",
  container: "h-4.5",
  wrapper: "flex min-w-0 flex-col gap-0.5",
  label: "cursor-default",
  description: "cursor-default",
};

// What a store says of an install's files, in words.
const INSTALL_STATE_LABELS: Record<string, string> = {
  [InstallState.InstallWhole]: "all files there",
  [InstallState.InstallMissingFiles]: "files missing",
  [InstallState.InstallUpdating]: "being updated",
};

function describeStore(install: Install) {
  return `${install.store}: ${INSTALL_STATE_LABELS[install.installState]}`;
}

// The three counts are the open workspace's, so only the install it uses has them.
function describeInstall(install: Install) {
  const counts = openWorkspace?.definitionCounts;
  const scan = formatScan(install, Date.now());
  if (!counts || install.id !== openWorkspace?.installId) {
    return `${scan}.`;
  }

  const effects = formatCount(counts.effects ?? 0, "effect");
  const triggers = formatCount(counts.triggers ?? 0, "trigger");

  return `${scan}. ${effects}, ${triggers}, ${formatCount(counts.scope_types ?? 0, "scope type")}.`;
}

function listMenu(install: Install) {
  return [
    {
      label: "Change folder…",
      icon: "i-lucide-folder",
      onSelect: () => void changeFolder(install),
    },
    {
      label: "Delete install",
      icon: "i-lucide-trash-2",
      color: "error" as const,
      onSelect: () => emit("remove", install),
    },
  ];
}

async function changeFolder(install: Install) {
  const folder = await pickPath("folder", `The folder of ${install.name}`, install.folder);
  if (folder !== "") {
    emit("save", { ...install, folder });
  }
}

// Another folder, with the name and version the user gives it; Go fills in either left empty.
const folder = ref("");
const name = ref("");
const version = ref("");

async function browse() {
  const picked = await pickPath("folder", `The folder ${game.name} is installed in`, folder.value);
  if (picked !== "") {
    folder.value = picked;
  }
}

function addFolder() {
  emit("save", {
    id: "",
    game: game.id,
    name: name.value,
    folder: folder.value,
    version: version.value,
  });
  folder.value = name.value = version.value = "";
}
</script>

<template>
  <div class="grid gap-6" :class="{ 'grid-cols-2': canAdd }">
    <section class="flex min-w-0 flex-col gap-2">
      <h3 class="text-13 font-medium text-highlighted">Added installs</h3>
      <p v-if="added.length === 0" class="text-13 text-dimmed">
        PMT has no install of {{ game.name }} yet.
      </p>
      <URadioGroup
        v-else
        v-model="pickedId"
        :disabled="!canPick"
        :indicator="canPick ? 'start' : 'hidden'"
        :items="added"
        :ui="ADDED_UI"
        variant="card"
      >
        <template #label="{ item: { install } }">
          <span class="flex items-center gap-2">
            <span class="truncate text-13 font-medium text-highlighted">{{ install.name }}</span>
            <UBadge v-if="install.isMissing" color="error" label="Folder not found" size="md" />
            <UBadge
              v-else-if="install.store"
              :color="install.installState === InstallState.InstallWhole ? 'success' : 'warning'"
              :label="describeStore(install)"
              size="md"
            />
            <UDropdownMenu :content="{ align: 'end' }" :items="listMenu(install)">
              <UButton
                :aria-label="`More for ${install.name}`"
                class="ms-auto"
                icon="i-lucide-ellipsis"
                size="xs"
                square
                variant="ghost"
              />
            </UDropdownMenu>
          </span>
        </template>
        <template #description="{ item: { install } }">
          <span class="block truncate font-mono text-12 text-dimmed" :title="install.folder">
            {{ install.folder }}
          </span>
          <span class="block text-12 text-toned">{{ describeInstall(install) }}</span>
        </template>
      </URadioGroup>
    </section>

    <section v-if="canAdd" class="flex min-w-0 flex-col gap-3">
      <h3 class="text-13 font-medium text-highlighted">Add an install</h3>
      <UCard v-if="found.length > 0" :ui="{ body: 'flex flex-col gap-2' }">
        <p class="text-12 text-dimmed">Found on this computer</p>
        <div v-for="install in found" :key="install.folder" class="flex items-center gap-3">
          <span class="flex min-w-0 flex-1 flex-col">
            <span class="truncate text-13 font-medium text-highlighted">
              {{ install.name }} {{ install.version }}
            </span>
            <span class="truncate font-mono text-12 text-dimmed" :title="install.folder">
              {{ install.folder }}
            </span>
          </span>
          <UBadge v-if="install.id !== ''" label="Added" size="md" />
          <UButton v-else label="Add" size="sm" @click="emit('save', install)" />
        </div>
      </UCard>
      <UFormField label="Another folder">
        <div class="flex gap-2">
          <UInput v-model="folder" class="flex-1" />
          <UButton label="Browse" @click="browse" />
        </div>
      </UFormField>
      <UFormField label="Name">
        <UInput
          v-model="name"
          class="w-full"
          placeholder="Shown in the Library and the added installs"
        />
      </UFormField>
      <UFormField label="Version">
        <UInput
          v-model="version"
          class="w-full"
          placeholder="Read from the install when left empty"
        />
      </UFormField>
      <UButton
        class="self-end"
        :disabled="folder === ''"
        icon="i-lucide-plus"
        label="Add install"
        @click="addFolder"
      />
    </section>
  </div>
</template>
