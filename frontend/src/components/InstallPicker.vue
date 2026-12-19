<script setup lang="ts">
import { computed } from "vue";

import { pickPath } from "@/lib/dialog";
import { formatAgo, formatCount } from "@/lib/format";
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
  /** The open workspace, whose install's row says what the game's documentation lists. */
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

// An install that is not added is listed only where it can be.
const listed = computed(() => installs.filter((install) => canAdd || install.id !== ""));

// What a store says of an install's files, in words.
const INSTALL_STATE_LABELS: Record<string, string> = {
  [InstallState.InstallWhole]: "all files there",
  [InstallState.InstallMissingFiles]: "files missing",
  [InstallState.InstallUpdating]: "being updated",
};

function describeScan(install: Install) {
  return install.id === "" ? "not added" : `scanned ${formatAgo(install.scannedAt, Date.now())}`;
}

// The three counts are the open workspace's, so only the install it uses has them.
function describeCounts(install: Install) {
  const counts = openWorkspace?.definitionCounts;
  if (!counts || install.id === "" || install.id !== openWorkspace?.installId) {
    return "";
  }

  const effects = formatCount(counts.effects ?? 0, "effect");
  const triggers = formatCount(counts.triggers ?? 0, "trigger");
  const scopeTypes = formatCount(counts.scope_types ?? 0, "scope type");

  return `The game's documentation lists ${effects}, ${triggers} and ${scopeTypes}.`;
}

async function addFolder() {
  const folder = await pickPath("folder", `The folder ${game.name} is installed in`, "");
  if (folder !== "") {
    emit("save", { id: "", game: game.id, name: "", folder, version: "" });
  }
}

async function changeFolder(install: Install) {
  const folder = await pickPath("folder", `The folder of ${install.name}`, install.folder);
  if (folder !== "") {
    emit("save", { ...install, folder });
  }
}

function listMenu(install: Install) {
  return [
    {
      label: "Change folder…",
      icon: "i-lucide-folder-input",
      onSelect: () => void changeFolder(install),
    },
    {
      label: "Delete from PMT…",
      icon: "i-lucide-trash-2",
      color: "error" as const,
      onSelect: () => emit("remove", install),
    },
  ];
}
</script>

<template>
  <div class="flex flex-col gap-2">
    <p v-if="listed.length === 0" class="text-13 text-dimmed">
      PMT has no install of {{ game.name }}{{ canAdd ? ", and found none on this computer" : "" }}.
    </p>
    <ul
      v-else
      class="flex flex-col divide-y divide-default overflow-hidden rounded-tile ring ring-default"
      role="radiogroup"
    >
      <li
        v-for="install in listed"
        :key="install.id || install.folder"
        class="flex items-center gap-3 bg-muted px-3 py-2"
      >
        <button
          :aria-checked="install.id !== '' && install.id === pickedId"
          class="group flex min-w-0 flex-1 items-center gap-3 text-left"
          :disabled="!canPick || install.id === ''"
          role="radio"
          type="button"
          @click="pickedId = install.id"
        >
          <UIcon
            v-if="canPick"
            class="size-4 shrink-0 text-dimmed group-aria-checked:text-primary"
            :name="
              install.id === pickedId && install.id !== ''
                ? 'i-lucide-circle-check'
                : 'i-lucide-circle'
            "
          />
          <span class="flex min-w-0 flex-col gap-0.5">
            <span class="flex items-center gap-2 text-13 text-highlighted">
              <span class="truncate">{{ install.name }} {{ install.version }}</span>
              <UBadge v-if="install.isMissing" color="error" label="Folder not found" />
              <UBadge
                v-else-if="install.store"
                :color="install.installState === InstallState.InstallWhole ? 'neutral' : 'warning'"
                :label="`${install.store}: ${INSTALL_STATE_LABELS[install.installState]}`"
              />
              <span class="shrink-0 text-12 text-dimmed">{{ describeScan(install) }}</span>
            </span>
            <span class="truncate font-mono text-12 text-dimmed" :title="install.folder">
              {{ install.folder }}
            </span>
            <span v-if="describeCounts(install)" class="text-12 text-toned">
              {{ describeCounts(install) }}
            </span>
          </span>
        </button>
        <UButton v-if="install.id === ''" label="Add" size="sm" @click="emit('save', install)" />
        <UDropdownMenu v-else :content="{ align: 'end' }" :items="listMenu(install)">
          <UButton
            :aria-label="`More for ${install.name}`"
            icon="i-lucide-ellipsis"
            size="sm"
            square
            variant="ghost"
          />
        </UDropdownMenu>
      </li>
    </ul>
    <UButton
      v-if="canAdd"
      class="self-start"
      icon="i-lucide-folder-plus"
      label="Add another folder…"
      size="sm"
      @click="addFolder"
    />
  </div>
</template>
